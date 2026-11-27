package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"surgistock/internal/auth"
	"surgistock/internal/domain"
	"surgistock/internal/store"
)

// SessionTTL es la vigencia absoluta de una sesión.
const SessionTTL = 12 * time.Hour

// Credenciales del administrador inicial. Solo se usan cuando la base no
// tiene ninguna cuenta; después se administran desde /usuarios.
const (
	DefaultAdminUsername = "admin"
	DefaultAdminPassword = "admin"
)

// Errores de autenticación que la capa web traduce a mensajes.
var (
	ErrInvalidCredentials = errors.New("usuario o contraseña incorrectos")
	ErrAccountDisabled    = errors.New("la cuenta está desactivada")
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// EnsureInitialAdmin crea el primer Socio si no hay cuentas. Si no se indica
// contraseña, usa admin/admin: es una credencial de arranque para LAN/VPN y
// debe cambiarse en el primer uso.
func (s *Service) EnsureInitialAdmin(ctx context.Context, username, password string) (bool, error) {
	count, err := s.st.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		username = DefaultAdminUsername
	}
	password = strings.TrimSpace(password)
	if password == "" {
		password = DefaultAdminPassword
	}
	if password != DefaultAdminPassword {
		if err := auth.ValidatePassword(password); err != nil {
			return false, fmt.Errorf("contraseña inicial: %w", err)
		}
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return false, err
	}
	now := nowUTC()
	user := domain.User{
		ID:           domain.NewID("usr"),
		Username:     username,
		DisplayName:  "Administrador",
		Role:         domain.RoleSocio,
		PasswordHash: hash,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.st.CreateUser(ctx, user); err != nil {
		return false, fmt.Errorf("crear administrador inicial: %w", err)
	}
	_ = s.auditRow(ctx, "user", user.ID, "bootstrap_admin", nil,
		map[string]string{"username": username})
	return true, nil
}

// Authenticate valida credenciales de una cuenta activa.
func (s *Service) Authenticate(ctx context.Context, username, password string) (domain.User, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return domain.User{}, ErrInvalidCredentials
	}

	user, err := s.st.UserByUsername(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		// Igualar el costo de la verificación evita enumerar usuarios por tiempo.
		_ = auth.VerifyPassword(dummyPasswordHash, password)
		return domain.User{}, ErrInvalidCredentials
	}
	if err != nil {
		return domain.User{}, err
	}
	if !user.IsActive {
		return domain.User{}, ErrAccountDisabled
	}
	if !auth.VerifyPassword(user.PasswordHash, password) {
		return domain.User{}, ErrInvalidCredentials
	}

	_ = s.st.RegisterLoginSuccess(ctx, user.ID)
	now := nowUTC()
	user.LastLoginAt = &now
	return user, nil
}

// CreateSession emite un token de sesión y guarda solo su hash.
func (s *Service) CreateSession(ctx context.Context, user domain.User, ip, userAgent string) (string, domain.Session, error) {
	token, err := auth.RandomToken(32)
	if err != nil {
		return "", domain.Session{}, err
	}
	csrf, err := auth.RandomToken(24)
	if err != nil {
		return "", domain.Session{}, err
	}
	now := nowUTC()
	sess := domain.Session{
		ID:        auth.HashToken(token),
		UserID:    user.ID,
		CSRFToken: csrf,
		IP:        ip,
		UserAgent: truncate(userAgent, 300),
		CreatedAt: now,
		ExpiresAt: now.Add(SessionTTL),
	}
	if err := s.st.CreateSession(ctx, sess); err != nil {
		return "", domain.Session{}, err
	}
	return token, sess, nil
}

// SessionAuth resuelve una cookie a sesión y usuario, validando vigencia.
func (s *Service) SessionAuth(ctx context.Context, token string) (domain.Session, domain.User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return domain.Session{}, domain.User{}, domain.ErrNotFound
	}
	sess, user, err := s.st.SessionByID(ctx, auth.HashToken(token))
	if err != nil {
		return domain.Session{}, domain.User{}, err
	}
	if !sess.ExpiresAt.After(nowUTC()) {
		_ = s.st.RevokeSession(ctx, sess.ID)
		return domain.Session{}, domain.User{}, domain.ErrNotFound
	}
	if !user.IsActive {
		_ = s.st.RevokeSession(ctx, sess.ID)
		return domain.Session{}, domain.User{}, ErrAccountDisabled
	}
	return sess, user, nil
}

// Logout revoca la sesión indicada.
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	return s.st.RevokeSession(ctx, sessionID)
}

// ChangePassword cambia la contraseña verificando la actual. Conserva la
// sesión indicada y revoca las demás.
func (s *Service) ChangePassword(ctx context.Context, userID, currentPassword, newPassword, keepSessionID string) error {
	user, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !auth.VerifyPassword(user.PasswordHash, currentPassword) {
		return FieldErrors{"current_password": "La contraseña actual no es correcta."}
	}
	if auth.VerifyPassword(user.PasswordHash, newPassword) {
		return FieldErrors{"new_password": "La nueva contraseña debe ser distinta de la actual."}
	}
	if err := auth.ValidatePassword(newPassword); err != nil {
		return FieldErrors{"new_password": err.Error()}
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.st.SetUserPassword(ctx, userID, hash); err != nil {
		return err
	}
	if err := s.st.RevokeUserSessions(ctx, userID); err != nil {
		return err
	}
	// La sesión actual se conserva: revocarla obligaría a un login inmediato
	// tras un cambio que el usuario acaba de confirmar.
	if keepSessionID != "" {
		if _, err := s.st.DB().ExecContext(ctx,
			`UPDATE sessions SET revoked_at = NULL WHERE id = ? AND user_id = ?`,
			keepSessionID, userID); err != nil {
			return err
		}
	}
	_ = s.auditRow(ctx, "user", userID, "change_password", nil, nil)
	s.log.Info("seguridad: contraseña actualizada", "user", userID)
	return nil
}

// ---- Usuarios (solo Socio) ----

// CreateUserInput son los datos del alta de una cuenta.
type CreateUserInput struct {
	Username    string
	DisplayName string
	Email       string
	Role        string
	Password    string
}

// CreateUser crea una cuenta. Si no se indica contraseña, genera una y la
// devuelve para mostrarla una sola vez.
func (s *Service) CreateUser(ctx context.Context, in CreateUserInput) (domain.User, string, error) {
	errs := FieldErrors{}
	username := strings.ToLower(strings.TrimSpace(in.Username))
	if !usernamePattern.MatchString(username) {
		errs["username"] = "Usa de 3 a 32 caracteres: letras minúsculas, números, punto, guion o guion bajo."
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		errs["display_name"] = "El nombre es obligatorio."
	}
	role := strings.TrimSpace(in.Role)
	if !domain.ValidRole(role) {
		errs["role"] = "Selecciona un rol válido."
	}
	if len(errs) > 0 {
		return domain.User{}, "", errs
	}
	if _, err := s.st.UserByUsername(ctx, username); err == nil {
		return domain.User{}, "", FieldErrors{"username": "Ese usuario ya existe."}
	}

	generated := ""
	password := in.Password
	if strings.TrimSpace(password) == "" {
		var err error
		password, err = auth.RandomToken(12)
		if err != nil {
			return domain.User{}, "", err
		}
		generated = password
	}
	if err := auth.ValidatePassword(password); err != nil {
		return domain.User{}, "", FieldErrors{"password": err.Error()}
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return domain.User{}, "", err
	}
	now := nowUTC()
	user := domain.User{
		ID:           domain.NewID("usr"),
		Username:     username,
		DisplayName:  display,
		Email:        strings.TrimSpace(in.Email),
		Role:         role,
		PasswordHash: hash,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.st.CreateUser(ctx, user); err != nil {
		return domain.User{}, "", err
	}
	_ = s.auditRow(ctx, "user", user.ID, "create", nil, map[string]string{
		"username": user.Username, "role": user.Role,
	})
	return user, generated, nil
}

// ResetUserPassword genera una nueva contraseña temporal y revoca sesiones.
func (s *Service) ResetUserPassword(ctx context.Context, targetID, password string) (string, error) {
	user, err := s.st.UserByID(ctx, targetID)
	if err != nil {
		return "", err
	}
	generated := ""
	if strings.TrimSpace(password) == "" {
		password, err = auth.RandomToken(12)
		if err != nil {
			return "", err
		}
		generated = password
	}
	if err := auth.ValidatePassword(password); err != nil {
		return "", FieldErrors{"password": err.Error()}
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return "", err
	}
	if err := s.st.SetUserPassword(ctx, targetID, hash); err != nil {
		return "", err
	}
	if err := s.st.RevokeUserSessions(ctx, targetID); err != nil {
		return "", err
	}
	_ = s.auditRow(ctx, "user", targetID, "reset_password", nil,
		map[string]string{"username": user.Username})
	return generated, nil
}

// SetUserActive activa o desactiva una cuenta y revoca sus sesiones.
func (s *Service) SetUserActive(ctx context.Context, actorID, targetID string, active bool) error {
	if actorID == targetID && !active {
		return FieldErrors{"user": "No puedes desactivar tu propia cuenta."}
	}
	if err := s.st.SetUserActive(ctx, targetID, active); err != nil {
		return err
	}
	if !active {
		if err := s.st.RevokeUserSessions(ctx, targetID); err != nil {
			return err
		}
	}
	action := "deactivate"
	if active {
		action = "activate"
	}
	_ = s.auditRow(ctx, "user", targetID, action, nil, nil)
	return nil
}

// ListUsers devuelve las cuentas.
func (s *Service) ListUsers(ctx context.Context) ([]domain.User, error) { return s.st.ListUsers(ctx) }

// UserByID devuelve una cuenta.
func (s *Service) UserByID(ctx context.Context, id string) (domain.User, error) {
	return s.st.UserByID(ctx, id)
}

// PurgeExpiredSessions limpia sesiones vencidas al arrancar.
func (s *Service) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	return s.st.DeleteExpiredSessions(ctx, nowUTC().Add(-7*24*time.Hour))
}

// ListAudit devuelve eventos de auditoría.
func (s *Service) ListAudit(ctx context.Context, f store.AuditFilter) ([]domain.AuditEntry, error) {
	return s.st.ListAudit(ctx, f)
}

// RecordAudit deja un evento de auditoría atribuido al actor del contexto.
func (s *Service) RecordAudit(ctx context.Context, entity, entityID, action string) error {
	return s.auditRow(ctx, entity, entityID, action, nil, nil)
}

// ---- helpers ----

// dummyPasswordHash se calcula una vez para igualar el tiempo de respuesta
// cuando el usuario no existe.
var dummyPasswordHash = func() string {
	hash, _ := auth.HashPassword("dummy-password-for-timing")
	return hash
}()

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
