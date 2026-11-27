package web

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

const (
	sessionCookieName = "surgistock_session"
	csrfCookieName    = "surgistock_csrf"
)

type ctxKey int

const (
	ctxSessionKey ctxKey = iota
	ctxUserKey
)

// authData alimenta la pantalla de inicio de sesión.
type authData struct {
	Title    string
	Username string
	Error    string
	Flash    string
}

// passwordPageData cubre el cambio de contraseña.
type passwordPageData struct {
	baseData
	CSRF  string
	Error string
}

// sessionFrom recupera la sesión y el usuario inyectados por el middleware.
func sessionFrom(ctx context.Context) (domain.Session, domain.User, bool) {
	sess, ok1 := ctx.Value(ctxSessionKey).(domain.Session)
	user, ok2 := ctx.Value(ctxUserKey).(domain.User)
	return sess, user, ok1 && ok2
}

func isPublicPath(path string) bool {
	switch {
	case path == "/login", path == "/healthz":
		return true
	case strings.HasPrefix(path, "/static/"):
		return true
	}
	return false
}

func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if first := strings.TrimSpace(strings.Split(forwarded, ",")[0]); first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func cookieSecure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   maxAge,
	})
}

// setCSRFCookie publica el token CSRF de la sesión. Compararlo contra el valor
// guardado en la base evita exigir campos ocultos en cada formulario, de modo
// que los flujos siguen funcionando sin JavaScript.
func (s *Server) setCSRFCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   maxAge,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{sessionCookieName, csrfCookieName} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   cookieSecure(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
		})
	}
}

// redirectLogin responde a navegación normal con 303.
func (s *Server) redirectLogin(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// authenticate exige sesión y valida CSRF en peticiones mutables.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			s.redirectLogin(w, r)
			return
		}
		sess, user, err := s.svc.SessionAuth(r.Context(), cookie.Value)
		if err != nil {
			s.clearSessionCookie(w, r)
			s.redirectLogin(w, r)
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !s.sameOrigin(r) {
				http.Error(w, "origen no permitido", http.StatusForbidden)
				return
			}
			token := r.Header.Get("X-CSRF-Token")
			if token == "" {
				if c, err := r.Cookie(csrfCookieName); err == nil {
					token = c.Value
				}
			}
			if subtle.ConstantTimeCompare([]byte(token), []byte(sess.CSRFToken)) != 1 {
				http.Error(w, "token CSRF inválido", http.StatusForbidden)
				return
			}
		}

		ctx := context.WithValue(r.Context(), ctxSessionKey, sess)
		ctx = context.WithValue(ctx, ctxUserKey, user)
		ctx = service.WithActor(ctx, service.Actor{
			ID: user.ID, IP: clientIP(r), UserAgent: r.UserAgent(),
		})
		r = r.WithContext(ctx)

		next.ServeHTTP(w, r)
	})
}

// sameOrigin valida el encabezado Origin. Es deliberadamente tolerante con el
// puerto y el esquema (para proxies y TLS terminado fuera), pero estricto con
// el host. Sec-Fetch-Site resuelve el caso normal de navegadores modernos.
func (s *Server) sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "cross-site", "same-site":
		return false
	}

	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		s.log.Warn("origen rechazado: valor inválido", "origin", origin, "host", r.Host)
		return false
	}

	candidates := []string{r.Host}
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
		candidates = append(candidates, strings.Split(forwarded, ",")...)
	}
	for _, candidate := range candidates {
		if sameHost(parsed, strings.TrimSpace(candidate)) {
			return true
		}
	}
	for _, allowed := range s.allowedOrigins {
		allowed = strings.TrimSpace(allowed)
		if allowed == "" {
			continue
		}
		if strings.EqualFold(origin, allowed) {
			return true
		}
		if u, err := url.Parse(allowed); err == nil && sameHost(parsed, u.Host) {
			return true
		}
	}

	s.log.Warn("origen rechazado",
		"origin", origin, "host", r.Host,
		"x_forwarded_host", r.Header.Get("X-Forwarded-Host"),
		"sec_fetch_site", r.Header.Get("Sec-Fetch-Site"))
	return false
}

func sameHost(origin *url.URL, candidate string) bool {
	if candidate == "" {
		return false
	}
	host := candidate
	if h, _, err := net.SplitHostPort(candidate); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return strings.EqualFold(origin.Hostname(), host)
}

// requirePermission restringe una ruta a los roles que traen la capacidad por
// defecto. Es la única comprobación de autorización de las rutas.
func (s *Server) requirePermission(permission domain.Permission, h http.HandlerFunc) http.HandlerFunc {
	return s.requireAnyPermission(h, permission)
}

// requireAnyPermission permite la ruta si el rol tiene al menos una de las
// capacidades indicadas. Se usa para acciones que pertenecen a dos áreas,
// como recibir un bajo pedido (inventario o facturación).
func (s *Server) requireAnyPermission(h http.HandlerFunc, permissions ...domain.Permission) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, user, ok := sessionFrom(r.Context())
		if !ok {
			s.redirectLogin(w, r)
			return
		}
		for _, permission := range permissions {
			if domain.Can(user.Role, permission) {
				h(w, r)
				return
			}
		}
		http.Error(w, "No autorizado para esta sección.", http.StatusForbidden)
	}
}

// ---- Handlers de sesión ----

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.loginSubmit(w, r)
		return
	}
	if _, _, ok := s.currentSession(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.renderAuth(w, "login.html", authData{Title: "Iniciar sesión"})
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		_ = r.ParseForm()
		s.renderAuth(w, "login.html", authData{
			Title:    "Iniciar sesión",
			Username: r.FormValue("username"),
			Error:    "No se pudo verificar el origen de la petición. Abre la app con el mismo nombre y puerto del navegador, o define SURGISTOCK_ALLOWED_ORIGINS.",
		})
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderAuth(w, "login.html", authData{Title: "Iniciar sesión", Error: "Formulario inválido."})
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	ip := clientIP(r)

	user, err := s.svc.Authenticate(r.Context(), username, password)
	if err != nil {
		message := "Usuario o contraseña incorrectos."
		if errors.Is(err, service.ErrAccountDisabled) {
			message = service.ErrAccountDisabled.Error()
		}
		s.renderAuth(w, "login.html", authData{
			Title: "Iniciar sesión", Username: username, Error: message,
		})
		return
	}

	token, sess, err := s.svc.CreateSession(r.Context(), user, ip, r.UserAgent())
	if err != nil {
		s.log.Error("crear sesión", "err", err)
		s.renderAuth(w, "login.html", authData{Title: "Iniciar sesión", Error: "No se pudo iniciar la sesión."})
		return
	}
	s.setSessionCookie(w, r, token, sess.ExpiresAt)
	s.setCSRFCookie(w, r, sess.CSRFToken, sess.ExpiresAt)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if sess, _, ok := sessionFrom(r.Context()); ok {
		_ = s.svc.Logout(r.Context(), sess.ID)
	}
	s.clearSessionCookie(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// currentSession lee la cookie directamente; útil en rutas públicas que
// necesitan conocer la sesión.
func (s *Server) currentSession(r *http.Request) (domain.Session, domain.User, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return domain.Session{}, domain.User{}, false
	}
	sess, user, err := s.svc.SessionAuth(r.Context(), cookie.Value)
	if err != nil {
		return domain.Session{}, domain.User{}, false
	}
	return sess, user, true
}

// ---- Contraseña ----

func (s *Server) passwordPage(w http.ResponseWriter, r *http.Request) {
	sess, _, _ := sessionFrom(r.Context())
	s.render(w, r, "password.html", passwordPageData{
		baseData: s.base(r.Context(), r, "Cambiar contraseña", "security"),
		CSRF:     sess.CSRFToken,
	}, http.StatusOK)
}

func (s *Server) passwordSubmit(w http.ResponseWriter, r *http.Request) {
	sess, user, _ := sessionFrom(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	current := r.FormValue("current_password")
	next := r.FormValue("new_password")
	confirm := r.FormValue("confirm_password")
	if next != confirm {
		s.render(w, r, "password.html", passwordPageData{
			baseData: s.base(r.Context(), r, "Cambiar contraseña", "security"),
			CSRF:     sess.CSRFToken,
			Error:    "La confirmación no coincide.",
		}, http.StatusOK)
		return
	}
	if err := s.svc.ChangePassword(r.Context(), user.ID, current, next, sess.ID); err != nil {
		s.render(w, r, "password.html", passwordPageData{
			baseData: s.base(r.Context(), r, "Cambiar contraseña", "security"),
			CSRF:     sess.CSRFToken,
			Error:    fieldErrorText(err),
		}, http.StatusOK)
		return
	}
	s.redirectWith(w, r, "/", "Contraseña actualizada.", "ok")
}
