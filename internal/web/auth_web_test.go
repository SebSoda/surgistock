package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"surgistock/internal/auth"
	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

func newServerWithRole(t *testing.T, role string) *testServer {
	t.Helper()
	ts := newTestServer(t)
	token, csrf, userID := loginTestUser(t, ts.svc, role)
	ts.token, ts.csrf, ts.role, ts.userID = token, csrf, role, userID
	return ts
}

func createTestUser(t *testing.T, svc *service.Service, role, password string) domain.User {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	now := time.Now().UTC()
	user := domain.User{
		ID:           domain.NewID("usr"),
		Username:     "login-" + role,
		DisplayName:  "Login " + role,
		Role:         role,
		PasswordHash: hash,
		IsActive:     true,
	}
	user.CreatedAt = now
	user.UpdatedAt = now
	if err := svc.Store().CreateUser(context.Background(), user); err != nil {
		t.Fatalf("crear usuario: %v", err)
	}
	return user
}

func postLoginForm(t *testing.T, ts *testServer, path string, values url.Values, anon bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if anon {
		return ts.doAnon(req)
	}
	return ts.do(req)
}

func TestLoginRequiredAndRedirect(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.doAnon(httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("GET / sin sesión => %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// La página de login sí es pública.
	rec = ts.doAnon(httptest.NewRequest(http.MethodGet, "/login", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Iniciar sesión") {
		t.Fatalf("GET /login => %d", rec.Code)
	}
}

func TestLoginWrongPasswordThenCorrect(t *testing.T) {
	ts := newTestServer(t)
	createTestUser(t, ts.svc, domain.RoleAlmacen, "clave-correcta-123")

	rec := postLoginForm(t, ts, "/login", url.Values{
		"username": {"login-almacen"}, "password": {"incorrecta"},
	}, true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "incorrectos") {
		t.Fatalf("login inválido => %d", rec.Code)
	}

	rec = postLoginForm(t, ts, "/login", url.Values{
		"username": {"login-almacen"}, "password": {"clave-correcta-123"},
	}, true)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("login válido => %d %q", rec.Code, rec.Header().Get("Location"))
	}
	var sessionCookie, csrfCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case "surgistock_session":
			sessionCookie = c
		case "surgistock_csrf":
			csrfCookie = c
		}
	}
	if sessionCookie == nil || csrfCookie == nil {
		t.Fatalf("faltan cookies de sesión: %v", rec.Result().Cookies())
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie de sesión insegura: %+v", sessionCookie)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(sessionCookie)
	req.AddCookie(csrfCookie)
	follow := ts.doAnon(req)
	if follow.Code != http.StatusOK {
		t.Fatalf("GET / con sesión => %d", follow.Code)
	}
}

func TestCSRFRejectsPostWithoutToken(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleAlmacen)

	req := httptest.NewRequest(http.MethodPost, "/categorias", strings.NewReader("name=Prueba"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "surgistock_session", Value: ts.token})
	rec := ts.doAnon(req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST sin CSRF => %d, esperado 403", rec.Code)
	}

	// Con el token de la sesión sí se acepta.
	rec = postLoginForm(t, ts, "/categorias", url.Values{"name": {"Prueba"}}, false)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST con CSRF => %d", rec.Code)
	}
}

func TestRBACByRoute(t *testing.T) {
	doctor := newServerWithRole(t, domain.RoleDoctor)
	if rec := doctor.do(httptest.NewRequest(http.MethodGet, "/ajustes", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("doctor GET /ajustes => %d, esperado 403", rec.Code)
	}
	if rec := doctor.do(httptest.NewRequest(http.MethodGet, "/usuarios", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("doctor GET /usuarios => %d, esperado 403", rec.Code)
	}
	if rec := doctor.do(httptest.NewRequest(http.MethodGet, "/documentos", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("doctor GET /documentos => %d, esperado 403", rec.Code)
	}
	if rec := doctor.do(httptest.NewRequest(http.MethodGet, "/importaciones", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("doctor GET /importaciones => %d, esperado 403", rec.Code)
	}
	if rec := doctor.do(httptest.NewRequest(http.MethodPost, "/categorias", strings.NewReader("name=X"))); rec.Code != http.StatusForbidden {
		t.Fatalf("doctor POST /categorias => %d, esperado 403", rec.Code)
	}
	if rec := doctor.do(httptest.NewRequest(http.MethodGet, "/", nil)); rec.Code != http.StatusOK {
		t.Fatalf("doctor GET / => %d", rec.Code)
	}

	almacen := newServerWithRole(t, domain.RoleAlmacen)
	if rec := almacen.do(httptest.NewRequest(http.MethodGet, "/documentos", nil)); rec.Code != http.StatusOK {
		t.Fatalf("almacén GET /documentos => %d, esperado 200", rec.Code)
	}
	if rec := almacen.do(httptest.NewRequest(http.MethodPost, "/documentos", strings.NewReader("x=1"))); rec.Code != http.StatusForbidden {
		t.Fatalf("almacén POST /documentos => %d, esperado 403", rec.Code)
	}
}

func TestAuditRecordsActor(t *testing.T) {
	ts := newTestServer(t)
	rec := postLoginForm(t, ts, "/categorias", url.Values{"name": {"Categoría auditada"}}, false)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear categoría => %d", rec.Code)
	}
	entries, err := ts.svc.ListAudit(context.Background(), store.AuditFilter{Entity: "category"})
	if err != nil {
		t.Fatalf("ListAudit: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no se registró auditoría de la categoría")
	}
	if entries[0].UserID != ts.userID {
		t.Fatalf("user_id = %q, esperado %q", entries[0].UserID, ts.userID)
	}
	if entries[0].UserName == "" {
		t.Fatal("la auditoría no resolvió el nombre del usuario")
	}
	if entries[0].IP == "" {
		t.Fatal("la auditoría no registró la IP")
	}

	// El visor requiere Socio.
	doctor := newServerWithRole(t, domain.RoleDoctor)
	if rec := doctor.do(httptest.NewRequest(http.MethodGet, "/auditoria", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("doctor GET /auditoria => %d", rec.Code)
	}
}

func TestLoginOriginHandling(t *testing.T) {
	ts := newTestServer(t)
	createTestUser(t, ts.svc, domain.RoleAlmacen, "clave-correcta-123")

	// Host y Origin con el mismo nombre pero distinto puerto (proxy/TLS) se
	// aceptan: el chequeo compara el host, no el puerto.
	req := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader(url.Values{
			"username": {"login-almacen"}, "password": {"clave-correcta-123"},
		}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = "surgistock.lan:8080"
	req.Header.Set("Origin", "https://surgistock.lan:8443")
	rec := ts.doAnon(req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("origen con mismo host debía aceptarse: %d", rec.Code)
	}

	// Host distinto sí se rechaza, con mensaje comprensible.
	req = httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader(url.Values{
			"username": {"login-almacen"}, "password": {"clave-correcta-123"},
		}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = "surgistock.lan:8080"
	req.Header.Set("Origin", "http://otro-sitio.example")
	rec = ts.doAnon(req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No se pudo verificar el origen") {
		t.Fatalf("origen ajeno => %d", rec.Code)
	}
}

func TestBackupDownloadRequiresSocio(t *testing.T) {
	doctor := newServerWithRole(t, domain.RoleDoctor)
	if rec := doctor.do(httptest.NewRequest(http.MethodGet, "/respaldo", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("doctor GET /respaldo => %d", rec.Code)
	}

	socio := newTestServer(t)
	rec := socio.do(httptest.NewRequest(http.MethodGet, "/respaldo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("socio GET /respaldo => %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), ".db.enc") {
		t.Fatalf("nombre de respaldo inesperado: %q", rec.Header().Get("Content-Disposition"))
	}
}
