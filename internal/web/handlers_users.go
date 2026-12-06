package web

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

type usersPageData struct {
	baseData
	Users       []domain.User
	NewUsername string
	NewPassword string
	Error       string
	OpenModal   bool
}

func (s *Server) usersPage(w http.ResponseWriter, r *http.Request) {
	s.renderUsers(w, r, usersPageData{})
}

func (s *Server) renderUsers(w http.ResponseWriter, r *http.Request, data usersPageData) {
	users, err := s.svc.ListUsers(r.Context())
	if err != nil {
		http.Error(w, "no se pudieron listar los usuarios", http.StatusInternalServerError)
		return
	}
	data.baseData = s.base(r.Context(), r, "Usuarios y roles", "users")
	data.Users = users
	s.render(w, r, "users.html", data, http.StatusOK)
}

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	user, generated, err := s.svc.CreateUser(r.Context(), service.CreateUserInput{
		Username:    r.FormValue("username"),
		DisplayName: r.FormValue("display_name"),
		Email:       r.FormValue("email"),
		Role:        r.FormValue("role"),
		Password:    r.FormValue("password"),
	})
	if err != nil {
		s.renderUsers(w, r, usersPageData{Error: fieldErrorText(err), OpenModal: true})
		return
	}
	data := usersPageData{}
	if generated != "" {
		data.NewUsername = user.Username
		data.NewPassword = generated
	}
	s.renderUsers(w, r, data)
}

func (s *Server) userReset(w http.ResponseWriter, r *http.Request) {
	_, actor, _ := sessionFrom(r.Context())
	targetID := r.PathValue("id")
	if actor.ID == targetID {
		s.redirectWith(w, r, "/seguridad/password", "Para tu propia cuenta usa «Cambiar contraseña».", "err")
		return
	}
	target, err := s.svc.UserByID(r.Context(), targetID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	generated, err := s.svc.ResetUserPassword(r.Context(), targetID, "")
	if err != nil {
		s.renderUsers(w, r, usersPageData{Error: fieldErrorText(err)})
		return
	}
	s.renderUsers(w, r, usersPageData{NewUsername: target.Username, NewPassword: generated})
}

func (s *Server) userToggle(w http.ResponseWriter, r *http.Request) {
	_, actor, _ := sessionFrom(r.Context())
	targetID := r.PathValue("id")
	active := r.FormValue("active") == "1"
	if err := s.svc.SetUserActive(r.Context(), actor.ID, targetID, active); err != nil {
		s.redirectWith(w, r, "/usuarios", fieldErrorText(err), "err")
		return
	}
	message := "Usuario desactivado y sesiones revocadas."
	if active {
		message = "Usuario activado."
	}
	s.redirectWith(w, r, "/usuarios", message, "ok")
}

type auditPageData struct {
	baseData
	Entries []domain.AuditEntry
	Users   []domain.User
	Filter  store.AuditFilter
}

func (s *Server) auditPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := store.AuditFilter{
		UserID: strings.TrimSpace(q.Get("user")),
		Entity: strings.TrimSpace(q.Get("entity")),
		Action: strings.TrimSpace(q.Get("action")),
		From:   strings.TrimSpace(q.Get("from")),
		To:     strings.TrimSpace(q.Get("to")),
		Limit:  200,
	}
	entries, err := s.svc.ListAudit(r.Context(), filter)
	if err != nil {
		http.Error(w, "no se pudo leer la auditoría", http.StatusInternalServerError)
		return
	}
	users, _ := s.svc.ListUsers(r.Context())
	s.render(w, r, "audit.html", auditPageData{
		baseData: s.base(r.Context(), r, "Auditoría", "audit"),
		Entries:  entries,
		Users:    users,
		Filter:   filter,
	}, http.StatusOK)
}

func (s *Server) backupDownload(w http.ResponseWriter, r *http.Request) {
	path, err := s.svc.BackupNow(r.Context(), s.backupsDir)
	if err != nil {
		s.log.Error("respaldo manual", "err", err)
		s.redirectWith(w, r, "/ajustes", "No se pudo generar el respaldo: "+err.Error(), "err")
		return
	}
	_ = s.svc.RecordAudit(r.Context(), "backup", filepath.Base(path), "download")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(path)))
	http.ServeFile(w, r, path)
}
