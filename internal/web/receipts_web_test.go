package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"surgistock/internal/auth"
	"surgistock/internal/domain"
	"surgistock/internal/secret"
	"surgistock/internal/service"
	"surgistock/internal/store"
	"surgistock/internal/web"
)

const testMasterKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// fakeGemini devuelve un recibo fijo sin llamar a la red.
type fakeGemini struct{ response string }

func (f *fakeGemini) ExtractReceipt(ctx context.Context, apiKey, prompt string, images []service.ReceiptImage, models []string, onProgress func(service.GeminiProgress)) (service.GeminiResult, error) {
	model := service.DefaultGeminiModel
	if len(models) > 0 {
		model = models[0]
	}
	attempts := []domain.ReceiptAttempt{{Model: model, Outcome: "ok"}}
	if onProgress != nil {
		onProgress(service.GeminiProgress{Kind: "request_start", Model: model, Attempt: 1, Total: len(models)})
		onProgress(service.GeminiProgress{Kind: "request_ok", Model: model, Attempt: 1, Total: len(models), Attempts: attempts})
	}
	return service.GeminiResult{
		Text:     f.response,
		Model:    model,
		Attempts: attempts,
	}, nil
}

const testReceiptJSON = `{
  "vendor": "Distribuidora Quirúrgica",
  "receipt_date": "2026-11-10",
  "items": [
    {"name": "Guantes estériles talla 7", "quantity": 3, "unit_price_usd": 12.5, "notes": "Caja x50"},
    {"name": "Sutura seda 2-0", "quantity": 2, "unit_price_usd": null, "notes": ""}
  ]
}`

// 1x1 PNG válido (firma + IHDR/IEND mínimos) para el sniffing de contenido.
var tinyPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

type testServer struct {
	svc    *service.Service
	http   http.Handler
	token  string
	csrf   string
	role   string
	userID string
}

func newTestServer(t *testing.T) *testServer {
	return newTestServerWith(t, &fakeGemini{response: testReceiptJSON})
}

// loginTestUser crea una cuenta y una sesión ya verificada (sin pasar por el
// formulario), para que el resto de pruebas se concentre en su dominio.
func loginTestUser(t *testing.T, svc *service.Service, role string) (string, string, string) {
	t.Helper()
	ctx := context.Background()
	hash, err := auth.HashPassword("test-password-123")
	if err != nil {
		t.Fatalf("hash de prueba: %v", err)
	}
	now := time.Now().UTC()
	user := domain.User{
		ID:           domain.NewID("usr"),
		Username:     "tester-" + role,
		DisplayName:  "Usuario " + role,
		Role:         role,
		PasswordHash: hash,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := svc.Store().CreateUser(ctx, user); err != nil {
		t.Fatalf("crear usuario de prueba: %v", err)
	}
	token, sess, err := svc.CreateSession(ctx, user, "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("crear sesión de prueba: %v", err)
	}
	return token, sess.CSRFToken, user.ID
}

func newTestServerWith(t *testing.T, gemini service.GeminiClient) *testServer {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("abrir SQLite: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrar: %v", err)
	}
	cipher, err := secret.NewFromKey(testMasterKey)
	if err != nil {
		t.Fatalf("crear cifrador: %v", err)
	}
	svc := service.New(st).WithGemini(gemini).WithCipher(cipher)
	if err := svc.SetGeminiKey(ctx, "test-key-0123456789abcdef"); err != nil {
		t.Fatalf("configurar key: %v", err)
	}
	if _, err := svc.EnsureGeneralCategory(ctx); err != nil {
		t.Fatalf("crear General: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := web.NewServer(svc, t.TempDir(), t.TempDir(), logger)
	if err != nil {
		t.Fatalf("compilar servidor/plantillas: %v", err)
	}
	token, csrf, userID := loginTestUser(t, svc, domain.RoleSocio)
	return &testServer{svc: svc, http: srv.Handler(), token: token, csrf: csrf, role: domain.RoleSocio, userID: userID}
}

func (ts *testServer) do(req *http.Request) *httptest.ResponseRecorder {
	if ts.token != "" {
		req.AddCookie(&http.Cookie{Name: "surgistock_session", Value: ts.token})
		req.AddCookie(&http.Cookie{Name: "surgistock_csrf", Value: ts.csrf})
	}
	rec := httptest.NewRecorder()
	ts.http.ServeHTTP(rec, req)
	return rec
}

// doAnon ejecuta sin cookies, para probar login y accesos no autenticados.
func (ts *testServer) doAnon(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	ts.http.ServeHTTP(rec, req)
	return rec
}

func (ts *testServer) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := ts.do(httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s => %d, cuerpo: %s", path, rec.Code, rec.Body.String()[:min(300, rec.Body.Len())])
	}
	return rec
}

// waitForImport espera a que el procesamiento asíncrono termine.
func (ts *testServer) waitForImport(t *testing.T, id string) domain.ReceiptImport {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		imp, err := ts.svc.GetReceiptImport(context.Background(), id)
		if err == nil && !imp.Processing() {
			return imp
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("la importación %s no terminó a tiempo", id)
	return domain.ReceiptImport{}
}

func TestReceiptFlowEndToEnd(t *testing.T) {
	ts := newTestServer(t)

	// 1. Páginas base y formulario de importación.
	if body := ts.get(t, "/").Body.String(); !strings.Contains(body, "Importaciones") {
		t.Error("el catálogo debía incluir el enlace a Importaciones en la navegación")
	}
	if body := ts.get(t, "/importaciones/nuevo").Body.String(); !strings.Contains(body, "Analizar recibo con Gemini") {
		t.Error("el formulario de importación no se renderizó")
	}
	settingsBody := ts.get(t, "/ajustes").Body.String()
	if !strings.Contains(settingsBody, "test-key") && !strings.Contains(settingsBody, "test-key-") {
		t.Error("la página de ajustes debía mostrar la key enmascarada")
	}
	for _, want := range []string{"gemini-3.5-flash-lite", "gemini-4-hydrogen", "Cadena de fallback efectiva"} {
		if !strings.Contains(settingsBody, want) {
			t.Errorf("ajustes no contenía %q", want)
		}
	}

	// 2. Subir una foto (multipart) → 303 al detalle de la importación.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("photos", "recibo.png")
	_, _ = fw.Write(tinyPNG)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/importaciones", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := ts.do(req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /importaciones => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/importaciones/rimp_") {
		t.Fatalf("redirección inesperada: %q", loc)
	}
	importID := strings.TrimPrefix(strings.SplitN(loc, "?", 2)[0], "/importaciones/")

	// El análisis corre en segundo plano: se espera a que termine.
	finished := ts.waitForImport(t, importID)
	if finished.Processing() {
		t.Fatal("la importación debía haber terminado")
	}

	// El endpoint de estado expone progreso, etapa e intentos.
	statusRec := ts.get(t, "/importaciones/"+importID+"/estado")
	var status struct {
		Status   string                  `json:"status"`
		Stage    string                  `json:"stage"`
		Progress int                     `json:"progress"`
		Done     bool                    `json:"done"`
		Attempts []domain.ReceiptAttempt `json:"attempts"`
	}
	if err := json.Unmarshal(statusRec.Body.Bytes(), &status); err != nil {
		t.Fatalf("estado ilegible: %v", err)
	}
	if !status.Done || status.Stage != "done" || status.Progress != 100 {
		t.Errorf("estado final inesperado: %+v", status)
	}
	if status.Status != "pendiente" {
		t.Errorf("estado esperado pendiente, obtenido %q", status.Status)
	}
	if len(status.Attempts) != 1 || status.Attempts[0].Outcome != "ok" {
		t.Errorf("la traza de intentos no llegó al endpoint de estado: %+v", status.Attempts)
	}

	// 3. La bandeja lista la importación con proveedor y estado pendiente.
	body := ts.get(t, "/importaciones").Body.String()
	if !strings.Contains(body, "Distribuidora Quirúrgica") || !strings.Contains(body, "pendiente") {
		t.Error("la bandeja no mostraba el proveedor o el estado pendiente")
	}
	if body := ts.get(t, "/").Body.String(); !strings.Contains(body, "nav-badge") {
		t.Error("la navegación debía mostrar el badge con la importación pendiente")
	}

	// 4. El detalle muestra ítems, fotos y controles de confirmación.
	body = ts.get(t, "/importaciones/"+importID).Body.String()
	for _, want := range []string{"Guantes estériles talla 7", "Sutura seda 2-0", "Confirmar importación",
		"Sin precio", "Respuesta cruda de Gemini"} {
		if !strings.Contains(body, want) {
			t.Errorf("el detalle no contenía %q", want)
		}
	}

	// 5. Confirmar con categoría para el primer ítem; el segundo va a General.
	items, err := ts.svc.ListReceiptItems(context.Background(), importID)
	if err != nil || len(items) != 2 {
		t.Fatalf("esperados 2 ítems, obtenidos %d (err=%v)", len(items), err)
	}
	cat, err := ts.svc.CreateCategory(context.Background(), "Insumos de Quirófano", "")
	if err != nil {
		t.Fatalf("crear categoría: %v", err)
	}
	form := url.Values{"cat_" + items[0].ID: {cat.ID}}
	req = httptest.NewRequest(http.MethodPost, "/importaciones/"+importID+"/confirmar", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := ts.do(req); rec.Code != http.StatusSeeOther {
		t.Fatalf("confirmar => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}

	confirmado, err := ts.svc.GetReceiptImport(context.Background(), importID)
	if err != nil || confirmado.Status != "confirmado" {
		t.Fatalf("la importación debía quedar confirmada (err=%v, estado=%q)", err, confirmado.Status)
	}
	finalItems, _ := ts.svc.ListReceiptItems(context.Background(), importID)
	for _, it := range finalItems {
		if it.Status != "importado" || it.ProductIDValue() == "" {
			t.Errorf("el ítem %q debía estar importado con product_id", it.Name)
		}
	}

	// 6. El detalle confirmado muestra los SKU creados y ya no el formulario.
	body = ts.get(t, "/importaciones/"+importID).Body.String()
	if strings.Contains(body, "Confirmar importación") {
		t.Error("una importación confirmada no debía seguir mostrando el botón de confirmar")
	}
	if !strings.Contains(body, finalItems[0].ProductSKU) {
		t.Error("el detalle confirmado debía mostrar el SKU del producto creado")
	}

	// 7. Guardar una key nueva desde ajustes.
	req = httptest.NewRequest(http.MethodPost, "/ajustes/gemini-key",
		strings.NewReader(url.Values{"gemini_api_key": {"new-key-abcdef0123456789"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := ts.do(req); rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /ajustes/gemini-key => %d", rec.Code)
	}
	masked, has, err := ts.svc.MaskedGeminiKey(context.Background())
	if err != nil || !has || !strings.HasPrefix(masked, "new-key-") {
		t.Errorf("la key nueva debía guardarse y enmascararse (masked=%q, err=%v)", masked, err)
	}

	// 8. La respuesta cruda sigue almacenada como evidencia.
	if confirmado.Raw() == "" {
		t.Error("la importación confirmada debía conservar la respuesta cruda de Gemini")
	}

	// 9. El detalle indica el modelo usado y la traza de intentos.
	body = ts.get(t, "/importaciones/"+importID).Body.String()
	if !strings.Contains(body, "Analizado con "+service.DefaultGeminiModel) {
		t.Error("el detalle debía indicar el modelo que analizó el recibo")
	}
	if !strings.Contains(body, "Intentos de modelos") {
		t.Error("el detalle debía mostrar la traza de intentos")
	}

	// 10. Cambiar el modelo desde ajustes y rechazar los de pago.
	modelForm := url.Values{"gemini_model": {"gemini-3.6-flash"}}.Encode()
	req = httptest.NewRequest(http.MethodPost, "/ajustes/gemini-model", strings.NewReader(modelForm))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := ts.do(req); rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /ajustes/gemini-model => %d", rec.Code)
	}
	model, err := ts.svc.GeminiModel(context.Background())
	if err != nil || model != "gemini-3.6-flash" {
		t.Errorf("el modelo elegido debía guardarse (model=%q, err=%v)", model, err)
	}
	badForm := url.Values{"gemini_model": {"gemini-4-carbon"}}.Encode()
	req = httptest.NewRequest(http.MethodPost, "/ajustes/gemini-model", strings.NewReader(badForm))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := ts.do(req); rec.Code != http.StatusSeeOther {
		t.Fatalf("POST modelo de pago => %d", rec.Code)
	}
	if model, _ := ts.svc.GeminiModel(context.Background()); model != "gemini-3.6-flash" {
		t.Errorf("un modelo de pago no debía reemplazar al elegido, quedó %q", model)
	}
}

// blockingGemini mantiene la llamada abierta hasta que el test la libera.
type blockingGemini struct {
	release chan struct{}
	started chan struct{}
	once    sync.Once
}

func (b *blockingGemini) ExtractReceipt(ctx context.Context, apiKey, prompt string, images []service.ReceiptImage, models []string, onProgress func(service.GeminiProgress)) (service.GeminiResult, error) {
	model := models[0]
	if onProgress != nil {
		onProgress(service.GeminiProgress{Kind: "request_start", Model: model, Attempt: 1, Total: len(models)})
	}
	b.once.Do(func() { close(b.started) })
	<-b.release
	attempts := []domain.ReceiptAttempt{{Model: model, Outcome: "ok"}}
	if onProgress != nil {
		onProgress(service.GeminiProgress{
			Kind: "request_ok", Model: model, Attempt: 1, Total: len(models), Attempts: attempts,
		})
	}
	return service.GeminiResult{Text: testReceiptJSON, Model: model, Attempts: attempts}, nil
}

func postImportPhotos(t *testing.T, ts *testServer) string {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("photos", "recibo.png")
	_, _ = fw.Write(tinyPNG)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/importaciones", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := ts.do(req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /importaciones => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/importaciones/rimp_") {
		t.Fatalf("redirección inesperada: %q", loc)
	}
	return strings.TrimPrefix(strings.SplitN(loc, "?", 2)[0], "/importaciones/")
}

func TestReceiptProgressWhileProcessing(t *testing.T) {
	gemini := &blockingGemini{release: make(chan struct{}), started: make(chan struct{})}
	ts := newTestServerWith(t, gemini)

	importID := postImportPhotos(t, ts)
	<-gemini.started

	// Con la llamada en curso, el detalle muestra la barra de progreso.
	body := ts.get(t, "/importaciones/"+importID).Body.String()
	if !strings.Contains(body, "data-import-progress") {
		t.Error("el detalle debía incluir el panel de progreso")
	}
	if !strings.Contains(body, "Procesando recibo") {
		t.Error("el panel debía indicar que el recibo se está procesando")
	}
	if !strings.Contains(body, "Petición enviada a Gemini") {
		t.Error("debía mostrarse que la petición ya fue enviada")
	}

	// El endpoint de estado refleja el avance en vivo.
	statusRec := ts.get(t, "/importaciones/"+importID+"/estado")
	var status struct {
		Stage       string `json:"stage"`
		Progress    int    `json:"progress"`
		Done        bool   `json:"done"`
		ActiveModel string `json:"active_model"`
	}
	if err := json.Unmarshal(statusRec.Body.Bytes(), &status); err != nil {
		t.Fatalf("estado ilegible: %v", err)
	}
	if status.Done {
		t.Error("el estado no debía estar terminado con la llamada en curso")
	}
	if status.Stage != "requesting" {
		t.Errorf("etapa esperada requesting, obtenida %q", status.Stage)
	}
	if status.Progress < 5 || status.Progress >= 100 {
		t.Errorf("progreso intermedio fuera de rango: %d", status.Progress)
	}
	if status.ActiveModel == "" {
		t.Error("debía indicarse el modelo que se está probando")
	}

	close(gemini.release)
	ts.waitForImport(t, importID)

	statusRec = ts.get(t, "/importaciones/"+importID+"/estado")
	if err := json.Unmarshal(statusRec.Body.Bytes(), &status); err != nil {
		t.Fatalf("estado final ilegible: %v", err)
	}
	if !status.Done || status.Progress != 100 {
		t.Errorf("estado final inesperado: %+v", status)
	}
}
