package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"surgistock/internal/domain"
)

const userSelect = `
SELECT id, username, display_name, email, role, password_hash, is_active,
       last_login_at, created_at, updated_at
FROM users`

func scanUser(row ScanRow) (domain.User, error) {
	var (
		u         domain.User
		active    int
		lastLogin sql.NullString
		created   string
		updated   string
	)
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role,
		&u.PasswordHash, &active, &lastLogin, &created, &updated)
	if err != nil {
		return domain.User{}, err
	}
	u.IsActive = active == 1
	u.LastLoginAt = nullableTime(lastLogin)
	u.CreatedAt = parseTime(created)
	u.UpdatedAt = parseTime(updated)
	return u, nil
}

// CountUsers devuelve cuántas cuentas existen.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser inserta una cuenta.
func (s *Store) CreateUser(ctx context.Context, u domain.User) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, username, display_name, email, role, password_hash,
			is_active, last_login_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.DisplayName, u.Email, u.Role, u.PasswordHash,
		boolToInt(u.IsActive), nullTimeValue(u.LastLoginAt),
		formatTime(u.CreatedAt), formatTime(u.UpdatedAt))
	return err
}

// UpdateUser actualiza nombre, correo, rol y estado.
func (s *Store) UpdateUser(ctx context.Context, u domain.User) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users
		SET display_name = ?, email = ?, role = ?, is_active = ?, updated_at = ?
		WHERE id = ?`,
		u.DisplayName, u.Email, u.Role, boolToInt(u.IsActive), formatTime(time.Now()), u.ID)
	return err
}

// UserByUsername busca por nombre de usuario.
func (s *Store) UserByUsername(ctx context.Context, username string) (domain.User, error) {
	row := s.db.QueryRowContext(ctx, userSelect+` WHERE username = ? COLLATE NOCASE`, strings.TrimSpace(username))
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, ErrNotFound
	}
	return u, err
}

// UserByID busca por identificador.
func (s *Store) UserByID(ctx context.Context, id string) (domain.User, error) {
	row := s.db.QueryRowContext(ctx, userSelect+` WHERE id = ?`, id)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, ErrNotFound
	}
	return u, err
}

// ListUsers devuelve todas las cuentas ordenadas por rol y nombre.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.db.QueryContext(ctx, userSelect+` ORDER BY role, display_name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetUserPassword actualiza el hash de la contraseña.
func (s *Store) SetUserPassword(ctx context.Context, id, hash string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET password_hash = ?, updated_at = ?
		WHERE id = ?`, hash, formatTime(time.Now()), id)
	return err
}

// SetUserActive activa o desactiva una cuenta.
func (s *Store) SetUserActive(ctx context.Context, id string, active bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET is_active = ?, updated_at = ? WHERE id = ?`,
		boolToInt(active), formatTime(time.Now()), id)
	return err
}

// RegisterLoginSuccess registra el último acceso correcto.
func (s *Store) RegisterLoginSuccess(ctx context.Context, id string) error {
	now := formatTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`, now, now, id)
	return err
}

// CreateSession inserta una sesión (el ID ya viene hasheado).
func (s *Store) CreateSession(ctx context.Context, sess domain.Session) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, csrf_token, ip, user_agent,
			created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sess.ID, sess.UserID, sess.CSRFToken, sess.IP,
		sess.UserAgent, formatTime(sess.CreatedAt), formatTime(sess.ExpiresAt))
	return err
}

// SessionByID devuelve la sesión y su usuario si sigue vigente.
func (s *Store) SessionByID(ctx context.Context, id string) (domain.Session, domain.User, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT s.id, s.user_id, s.csrf_token, s.ip, s.user_agent,
		       s.created_at, s.expires_at,
		       u.id, u.username, u.display_name, u.email, u.role, u.password_hash,
		       u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.revoked_at IS NULL`, id)

	var (
		sess      domain.Session
		u         domain.User
		active    int
		lastLogin sql.NullString
		createdAt string
		expiresAt string
		uCreated  string
		uUpdated  string
	)
	err := row.Scan(&sess.ID, &sess.UserID, &sess.CSRFToken, &sess.IP,
		&sess.UserAgent, &createdAt, &expiresAt,
		&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash,
		&active, &lastLogin, &uCreated, &uUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Session{}, domain.User{}, ErrNotFound
	}
	if err != nil {
		return domain.Session{}, domain.User{}, err
	}
	sess.CreatedAt = parseTime(createdAt)
	sess.ExpiresAt = parseTime(expiresAt)
	u.IsActive = active == 1
	u.LastLoginAt = nullableTime(lastLogin)
	u.CreatedAt = parseTime(uCreated)
	u.UpdatedAt = parseTime(uUpdated)
	return sess, u, nil
}

// RevokeSession invalida una sesión.
func (s *Store) RevokeSession(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
		formatTime(time.Now()), id)
	return err
}

// RevokeUserSessions invalida todas las sesiones de una cuenta.
func (s *Store) RevokeUserSessions(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE sessions SET revoked_at = ?
		WHERE user_id = ? AND revoked_at IS NULL`, formatTime(time.Now()), userID)
	return err
}

// DeleteExpiredSessions limpia sesiones vencidas y revocadas antiguas.
func (s *Store) DeleteExpiredSessions(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM sessions
		WHERE expires_at < ? OR (revoked_at IS NOT NULL AND revoked_at < ?)`,
		formatTime(time.Now()), formatTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// AuditFilter acota el visor de auditoría.
type AuditFilter struct {
	UserID string
	Entity string
	Action string
	From   string
	To     string
	Limit  int
}

// ListAudit devuelve eventos con el nombre del usuario que los provocó.
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]domain.AuditEntry, error) {
	var (
		where []string
		args  []any
	)
	if f.UserID != "" {
		where = append(where, "a.user_id = ?")
		args = append(args, f.UserID)
	}
	if f.Entity != "" {
		where = append(where, "a.entity = ?")
		args = append(args, f.Entity)
	}
	if f.Action != "" {
		where = append(where, "a.action = ?")
		args = append(args, f.Action)
	}
	if f.From != "" {
		where = append(where, "a.created_at >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "a.created_at <= ?")
		args = append(args, f.To+"T23:59:59Z")
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	query := `
		SELECT a.id, a.entity, a.entity_id, a.action,
		       COALESCE(a.before_json, ''), COALESCE(a.after_json, ''),
		       COALESCE(a.user_id, ''), COALESCE(u.display_name, ''),
		       a.ip, a.user_agent, a.created_at
		FROM audit_log a
		LEFT JOIN users u ON u.id = a.user_id`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY a.created_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listar auditoría: %w", err)
	}
	defer rows.Close()

	var out []domain.AuditEntry
	for rows.Next() {
		var (
			e       domain.AuditEntry
			created string
		)
		if err := rows.Scan(&e.ID, &e.Entity, &e.EntityID, &e.Action,
			&e.BeforeJSON, &e.AfterJSON, &e.UserID, &e.UserName,
			&e.IP, &e.UserAgent, &created); err != nil {
			return nil, err
		}
		e.CreatedAt = parseTime(created)
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullTimeValue(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}
