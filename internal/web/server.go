// Package web expone la interfaz HTTP y las plantillas server-side.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

//go:embed templates/*.html templates/partials/*.html static/*
var assets embed.FS

// init registra el MIME de las fuentes autoalojadas. El paquete mime de Go no
// incluye .woff2 en todas las plataformas y algunos navegadores rechazan la
// fuente si se sirve como application/octet-stream.
func init() {
	_ = mime.AddExtensionType(".woff2", "font/woff2")
}

// Server agrupa servicio, plantillas y rutas.
type Server struct {
	svc            *service.Service
	uploadsDir     string
	backupsDir     string
	templates      map[string]*template.Template
	authTemplates  map[string]*template.Template
	allowedOrigins []string
	log            *slog.Logger
}

// NewServer construye el servidor con las plantillas ya compiladas.
func NewServer(svc *service.Service, uploadsDir, backupsDir string, log *slog.Logger) (*Server, error) {
	if log == nil {
		log = slog.Default()
	}
	if uploadsDir == "" {
		uploadsDir = "data/uploads"
	}
	if backupsDir == "" {
		backupsDir = "data/backups"
	}
	s := &Server{
		svc:           svc,
		uploadsDir:    uploadsDir,
		backupsDir:    backupsDir,
		log:           log,
		templates:     map[string]*template.Template{},
		authTemplates: map[string]*template.Template{},
	}

	pages := []string{"dashboard.html", "dashboard_panel.html", "product_form.html", "product_detail.html", "categories.html",
		"receipts.html", "receipt_form.html", "receipt_detail.html", "receipt_manual.html",
		"suppliers.html", "supplier_detail.html", "settings.html",
		"password.html", "users.html", "audit.html",
		"customers.html", "documents.html", "document_new.html", "document_detail.html",
		"receivables.html", "backorders.html", "ledger.html"}
	for _, page := range pages {
		t, err := template.New("layout").Funcs(templateFuncs()).ParseFS(assets,
			"templates/layout.html", "templates/partials/*.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("compilar plantilla %s: %w", page, err)
		}
		s.templates[page] = t
	}
	for _, page := range []string{"login.html"} {
		t, err := template.New("auth").Funcs(templateFuncs()).ParseFS(assets,
			"templates/auth_layout.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("compilar plantilla de acceso %s: %w", page, err)
		}
		s.authTemplates[page] = t
	}
	return s, nil
}

// WithAllowedOrigins añade orígenes explícitos para el chequeo CSRF, útil
// detrás de un proxy que reescribe Host o cuando se accede por un nombre
// alternativo de la LAN.
func (s *Server) WithAllowedOrigins(origins []string) *Server {
	s.allowedOrigins = origins
	return s
}

// renderAuth compila y ejecuta el layout sin sesión.
func (s *Server) renderAuth(w http.ResponseWriter, page string, data any) {
	t, ok := s.authTemplates[page]
	if !ok {
		http.Error(w, "plantilla de acceso no encontrada", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "auth", data); err != nil {
		s.log.Error("render auth", "page", page, "err", err)
		http.Error(w, "error de plantilla", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// Handler devuelve el mux con todas las rutas y middlewares.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	staticFS, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))

	mux.HandleFunc("GET /healthz", s.health)

	// Acceso
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginPage)
	mux.HandleFunc("POST /logout", s.logout)

	// Catálogo (lectura para todos los roles)
	mux.HandleFunc("GET /", s.requirePermission(domain.PermInventoryView, s.dashboard))
	mux.HandleFunc("GET /panel", s.requirePermission(domain.PermInventoryView, s.panel))
	mux.HandleFunc("GET /productos/{id}", s.requirePermission(domain.PermInventoryView, s.productDetail))
	mux.HandleFunc("GET /export.csv", s.requirePermission(domain.PermInventoryView, s.exportCSV))
	mux.HandleFunc("GET /uploads/{file}", s.requirePermission(domain.PermInventoryView, s.serveUploads))

	// Catálogo (escritura: Socio y Almacén)
	mux.HandleFunc("GET /productos/nuevo", s.requirePermission(domain.PermInventoryManage, s.productNew))
	mux.HandleFunc("POST /productos", s.requirePermission(domain.PermInventoryManage, s.productCreate))
	mux.HandleFunc("POST /productos/{id}", s.requirePermission(domain.PermInventoryManage, s.productUpdate))
	mux.HandleFunc("POST /productos/{id}/eliminar", s.requirePermission(domain.PermInventoryManage, s.productDelete))
	mux.HandleFunc("POST /productos/{id}/stock", s.requirePermission(domain.PermInventoryManage, s.stockAdjust))
	mux.HandleFunc("POST /productos/{id}/imagenes", s.requirePermission(domain.PermInventoryManage, s.imageUpload))
	mux.HandleFunc("POST /productos/{id}/imagenes/{imgId}/eliminar", s.requirePermission(domain.PermInventoryManage, s.imageDelete))
	mux.HandleFunc("POST /productos/{id}/imagenes/{imgId}/principal", s.requirePermission(domain.PermInventoryManage, s.imageSetPrimary))
	mux.HandleFunc("POST /productos/{id}/compatibilidad", s.requirePermission(domain.PermInventoryManage, s.compatibilityAdd))
	mux.HandleFunc("POST /productos/{id}/compatibilidad/eliminar", s.requirePermission(domain.PermInventoryManage, s.compatibilityRemove))
	mux.HandleFunc("POST /productos/{id}/mover", s.requirePermission(domain.PermInventoryManage, s.productMove))
	mux.HandleFunc("POST /productos/mover", s.requirePermission(domain.PermInventoryManage, s.productMoveForm))

	mux.HandleFunc("GET /categorias", s.requirePermission(domain.PermInventoryManage, s.categories))
	mux.HandleFunc("POST /categorias", s.requirePermission(domain.PermInventoryManage, s.categoryCreate))
	mux.HandleFunc("POST /categorias/{id}/renombrar", s.requirePermission(domain.PermInventoryManage, s.categoryRename))
	mux.HandleFunc("POST /categorias/{id}/eliminar", s.requirePermission(domain.PermInventoryManage, s.categoryDelete))

	// Importaciones
	mux.HandleFunc("GET /importaciones", s.requirePermission(domain.PermReceiptsView, s.receipts))
	mux.HandleFunc("GET /importaciones/nuevo", s.requirePermission(domain.PermReceiptsManage, s.receiptNew))
	mux.HandleFunc("GET /importaciones/manual", s.requirePermission(domain.PermReceiptsManage, s.receiptManualNew))
	mux.HandleFunc("POST /importaciones/manual", s.requirePermission(domain.PermReceiptsManage, s.receiptManualCreate))
	mux.HandleFunc("POST /importaciones/pegar", s.requirePermission(domain.PermReceiptsManage, s.receiptPaste))
	mux.HandleFunc("GET /importaciones/{id}", s.requirePermission(domain.PermReceiptsView, s.receiptDetail))
	mux.HandleFunc("GET /importaciones/{id}/estado", s.requirePermission(domain.PermReceiptsView, s.receiptStatus))
	mux.HandleFunc("POST /importaciones", s.requirePermission(domain.PermReceiptsManage, s.receiptCreate))
	mux.HandleFunc("POST /importaciones/{id}/guardar", s.requirePermission(domain.PermReceiptsManage, s.receiptSave))
	mux.HandleFunc("POST /importaciones/{id}/factura", s.requirePermission(domain.PermReceiptsManage, s.receiptHeader))
	mux.HandleFunc("POST /importaciones/{id}/confirmar", s.requirePermission(domain.PermReceiptsManage, s.receiptConfirm))
	mux.HandleFunc("POST /importaciones/{id}/pegar", s.requirePermission(domain.PermReceiptsManage, s.receiptPasteExisting))
	mux.HandleFunc("POST /importaciones/{id}/reintentar", s.requirePermission(domain.PermReceiptsManage, s.receiptRetry))
	mux.HandleFunc("POST /importaciones/{id}/items/{itemId}/descartar", s.requirePermission(domain.PermReceiptsManage, s.receiptItemDiscard))

	// Proveedores: directorio alimentado por las facturas de compra.
	mux.HandleFunc("GET /proveedores", s.requirePermission(domain.PermReceiptsView, s.suppliersPage))
	mux.HandleFunc("GET /proveedores/{id}", s.requirePermission(domain.PermReceiptsView, s.supplierDetail))
	mux.HandleFunc("POST /proveedores", s.requirePermission(domain.PermReceiptsManage, s.supplierCreate))
	mux.HandleFunc("POST /proveedores/{id}", s.requirePermission(domain.PermReceiptsManage, s.supplierUpdate))
	mux.HandleFunc("POST /proveedores/conciliar", s.requireAnyPermission(s.supplierReconcile,
		domain.PermReceiptsManage, domain.PermBillingManage))
	mux.HandleFunc("GET /proveedores/pagos/{id}/comprobante", s.requireAnyPermission(s.supplierPaymentReceipt,
		domain.PermReceiptsView, domain.PermBillingView))
	mux.HandleFunc("POST /proveedores/pagos/{id}/comprobante", s.requireAnyPermission(s.supplierPaymentReceiptUpload,
		domain.PermReceiptsManage, domain.PermBillingManage))
	mux.HandleFunc("POST /importaciones/{id}/pagos", s.requireAnyPermission(s.supplierPaymentCreate,
		domain.PermReceiptsManage, domain.PermBillingManage))

	// Seguridad personal
	mux.HandleFunc("GET /seguridad/password", s.passwordPage)
	mux.HandleFunc("POST /seguridad/password", s.passwordSubmit)

	// Administración (Socio)
	mux.HandleFunc("GET /ajustes", s.requirePermission(domain.PermSettingsManage, s.settingsPage))
	mux.HandleFunc("POST /ajustes/gemini-key", s.requirePermission(domain.PermSettingsManage, s.settingsGeminiKey))
	mux.HandleFunc("POST /ajustes/gemini-model", s.requirePermission(domain.PermSettingsManage, s.settingsGeminiModel))
	mux.HandleFunc("POST /ajustes/tasa", s.requirePermission(domain.PermSettingsManage, s.setRate))
	mux.HandleFunc("POST /ajustes/fiscal", s.requirePermission(domain.PermSettingsManage, s.settingsFiscal))
	mux.HandleFunc("GET /usuarios", s.requirePermission(domain.PermUsersManage, s.usersPage))
	mux.HandleFunc("POST /usuarios", s.requirePermission(domain.PermUsersManage, s.userCreate))
	mux.HandleFunc("POST /usuarios/{id}/reset", s.requirePermission(domain.PermUsersManage, s.userReset))
	mux.HandleFunc("POST /usuarios/{id}/estado", s.requirePermission(domain.PermUsersManage, s.userToggle))
	mux.HandleFunc("GET /auditoria", s.requirePermission(domain.PermAuditView, s.auditPage))
	mux.HandleFunc("GET /respaldo", s.requirePermission(domain.PermSettingsManage, s.backupDownload))

	// Facturación interna
	mux.HandleFunc("GET /clientes", s.requirePermission(domain.PermBillingView, s.customersPage))
	mux.HandleFunc("POST /clientes", s.requirePermission(domain.PermBillingManage, s.customerCreate))
	mux.HandleFunc("GET /clientes/{id}", s.requirePermission(domain.PermBillingManage, s.customerEditPage))
	mux.HandleFunc("POST /clientes/{id}", s.requirePermission(domain.PermBillingManage, s.customerUpdate))
	mux.HandleFunc("GET /documentos", s.requirePermission(domain.PermBillingView, s.documentsPage))
	mux.HandleFunc("GET /documentos/nuevo", s.requirePermission(domain.PermBillingManage, s.documentNewPage))
	mux.HandleFunc("POST /documentos", s.requirePermission(domain.PermBillingManage, s.documentCreate))
	mux.HandleFunc("GET /documentos/{id}", s.requirePermission(domain.PermBillingView, s.documentDetail))
	mux.HandleFunc("POST /documentos/{id}/emitir", s.requirePermission(domain.PermBillingManage, s.documentIssue))
	mux.HandleFunc("POST /documentos/{id}/anular", s.requirePermission(domain.PermBillingManage, s.documentCancel))
	mux.HandleFunc("POST /documentos/{id}/pagos", s.requirePermission(domain.PermBillingManage, s.documentPayment))
	mux.HandleFunc("POST /documentos/{id}/bajo-pedido", s.requirePermission(domain.PermBillingManage, s.documentSetBackorders))
	mux.HandleFunc("GET /por-pedir", s.requirePermission(domain.PermBillingView, s.backordersPage))
	mux.HandleFunc("POST /por-pedir/{id}/completar", s.requireAnyPermission(s.backorderFulfill,
		domain.PermBillingManage, domain.PermInventoryManage))
	mux.HandleFunc("GET /cuentas-por-cobrar", s.requirePermission(domain.PermBillingView, s.receivablesPage))
	mux.HandleFunc("GET /libro-contable", s.requirePermission(domain.PermBillingView, s.ledgerPage))
	mux.HandleFunc("GET /libro-contable.csv", s.requirePermission(domain.PermBillingView, s.ledgerCSV))
	mux.HandleFunc("GET /libros/ventas.csv", s.requirePermission(domain.PermBillingView, s.salesBookCSV))
	mux.HandleFunc("GET /libros/compras.csv", s.requirePermission(domain.PermBillingView, s.purchasesBookCSV))

	return s.recover(s.logRequests(s.securityHeaders(limitBody(s.authenticate(mux)))))
}

// contentSecurityPolicy no permite scripts inline: el tema vive en
// /static/theme.js. Los estilos inline se aceptan porque las plantillas usan
// atributos style para barras y anchos calculados.
const contentSecurityPolicy = "default-src 'self'; base-uri 'self'; " +
	"form-action 'self'; frame-ancestors 'none'; object-src 'none'; " +
	"script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; font-src 'self'; connect-src 'self'"

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// limitBody acota el tamaño de cada petición antes de que llegue al handler.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, requestLimit(r))
		}
		next.ServeHTTP(w, r)
	})
}

func requestLimit(r *http.Request) int64 {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return 1 << 20
	}
	switch {
	case r.URL.Path == "/importaciones":
		// Hasta 4 fotos de 5 MB más el sobre multipart.
		return 24 << 20
	case strings.HasSuffix(r.URL.Path, "/imagenes"):
		return 8 << 20
	default:
		return 1 << 20
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "time": time.Now().UTC().Format(time.RFC3339)})
}

// ---- Infraestructura de render ----

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, data any, status int) {
	t, ok := s.templates[page]
	if !ok {
		http.Error(w, "plantilla no encontrada", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		s.log.Error("render", "page", page, "err", err)
		http.Error(w, "error de plantilla", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// baseData es el contexto común a todas las páginas.
type baseData struct {
	Title             string
	Active            string
	Flash             string
	FlashKind         string
	Settings          domain.Settings
	Rate              float64
	Symbol            string
	Year              int
	PendingImports    int
	User              *domain.User
	CSRF              string
	RoleLabel         string
	CanSeeCosts       bool
	CanManageUsers    bool
	CanWriteInventory bool
	SearchQuery       string
	ShowBack          bool
}

func (s *Server) base(ctx context.Context, r *http.Request, title, active string) baseData {
	cfg, err := s.svc.Settings(ctx)
	if err != nil {
		s.log.Error("leer ajustes", "err", err)
		cfg = domain.Settings{USDExchangeRate: 0, CurrencySymbol: "$", LowStockThreshold: 2}
	}
	rate := cfg.USDExchangeRate
	if current, err := s.svc.CurrentRate(ctx); err == nil && current.Rate > 0 {
		rate = current.Rate
	}
	flash, kind := r.URL.Query().Get("msg"), r.URL.Query().Get("kind")
	if kind != "err" {
		kind = "ok"
	}
	data := baseData{
		Title:          title,
		Active:         active,
		Flash:          flash,
		FlashKind:      kind,
		Settings:       cfg,
		Rate:           rate,
		Symbol:         cfg.CurrencySymbol,
		Year:           time.Now().Year(),
		PendingImports: s.svc.PendingImportsCount(ctx),
		SearchQuery:    strings.TrimSpace(r.URL.Query().Get("q")),
		ShowBack:       r.URL.Path != "/" && r.URL.Path != "/panel",
	}
	if sess, user, ok := sessionFrom(ctx); ok {
		data.User = &user
		data.CSRF = sess.CSRFToken
		data.RoleLabel = domain.RoleLabel(user.Role)
		data.CanSeeCosts = user.CanSeeCosts()
		data.CanManageUsers = user.CanManageUsers()
		data.CanWriteInventory = user.CanWriteInventory()
	}
	return data
}

func (s *Server) redirectWith(w http.ResponseWriter, r *http.Request, path, msg, kind string) {
	if path == "" {
		path = "/"
	}
	q := url.Values{}
	if msg != "" {
		q.Set("msg", msg)
		q.Set("kind", kind)
	}
	target := path
	if len(q) > 0 {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		target = path + sep + q.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// backPath devuelve una ruta local segura para volver tras un POST.
func backPath(r *http.Request, fallback string) string {
	ref := r.Header.Get("Referer")
	if ref == "" {
		return fallback
	}
	u, err := url.Parse(ref)
	if err != nil || u.Path == "" {
		return fallback
	}
	target := u.Path
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	return target
}

// ---- Helpers de formularios ----

func formString(r *http.Request, key string) string {
	return strings.TrimSpace(r.FormValue(key))
}

func formInt(r *http.Request, key string, fallback int) int {
	raw := strings.TrimSpace(r.FormValue(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func formBool(r *http.Request, key string) bool {
	switch strings.ToLower(strings.TrimSpace(r.FormValue(key))) {
	case "on", "true", "1", "si", "sí", "yes":
		return true
	}
	return false
}

// parseMoneyToCents convierte "1.234,56", "1234.56" o "" a centavos.
func parseMoneyToCents(raw string) (*int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	raw = strings.ReplaceAll(raw, " ", "")
	if strings.Contains(raw, ",") {
		raw = strings.ReplaceAll(raw, ".", "")
		raw = strings.ReplaceAll(raw, ",", ".")
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value < 0 {
		return nil, fmt.Errorf("precio inválido")
	}
	cents := int64(value*100 + 0.5)
	return &cents, nil
}

func parseDate(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil, fmt.Errorf("fecha inválida")
	}
	return &t, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := writeJSONBody(w, payload); err != nil {
		_ = err
	}
}

func writeJSONBody(w http.ResponseWriter, payload any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(payload)
}

// ---- Template funcs ----

func templateFuncs() template.FuncMap {
	usd := func(cents *int64) string {
		if cents == nil {
			return "—"
		}
		return fmt.Sprintf("%.2f", float64(*cents)/100)
	}
	local := func(cents *int64, rate float64) string {
		if cents == nil {
			return "N/A"
		}
		return fmt.Sprintf("%.2f", float64(*cents)/100*rate)
	}
	priceInput := func(cents *int64) string {
		if cents == nil {
			return ""
		}
		return fmt.Sprintf("%.2f", float64(*cents)/100)
	}
	return template.FuncMap{
		"usd":     usd,
		"local":   local,
		"priceIn": priceInput,
		"expiredAt": func(t *time.Time) bool {
			return t != nil && t.Before(time.Now())
		},
		"contains": func(list []string, value string) bool {
			for _, item := range list {
				if item == value {
					return true
				}
			}
			return false
		},
		"date": func(t time.Time) string { return t.Local().Format("02/01/2006") },
		"dateOnly": func(t *time.Time) string {
			if t == nil {
				return "—"
			}
			return t.Format("02/01/2006")
		},
		"datetime": func(t time.Time) string { return t.Local().Format("02/01/2006 15:04") },
		"datetimePtr": func(t *time.Time) string {
			if t == nil {
				return "—"
			}
			return t.Local().Format("02/01/2006 15:04")
		},
		"roleLabel":         domain.RoleLabel,
		"taxLabel":          domain.TaxKindLabel,
		"docLabel":          domain.DocTypeLabel,
		"docStatus":         domain.DocStatusLabel,
		"payMethod":         domain.PaymentMethodLabel,
		"customerKind":      domain.CustomerKindLabel,
		"itemKindLabel":     domain.ItemKindLabel,
		"fulfillment":       domain.FulfillmentLabel,
		"backorderStatus":   domain.BackorderStatusLabel,
		"supplierPayStatus": domain.SupplierPaymentStatusLabel,
		"rifOK":             domain.RIFValid,
		"money": func(cents int64) string {
			return fmt.Sprintf("%.2f", float64(cents)/100)
		},
		"moneyPtr": func(cents *int64) string {
			if cents == nil {
				return "—"
			}
			return fmt.Sprintf("%.2f", float64(*cents)/100)
		},
		"seq": func(n int) []int {
			out := make([]int, n)
			for i := range out {
				out[i] = i
			}
			return out
		},
		"rateMicros": func(micros *int64) string {
			if micros == nil || *micros <= 0 {
				return "—"
			}
			return fmt.Sprintf("%.2f", float64(*micros)/1_000_000)
		},
		"igtfPct": func(bp int) string {
			return fmt.Sprintf("%.2f", float64(bp)/100)
		},
		"margin": func(price, cost *int64) string {
			if price == nil || cost == nil || *price <= 0 {
				return "—"
			}
			return fmt.Sprintf("%.1f%%", float64(*price-*cost)/float64(*price)*100)
		},
		"roleSummary": domain.RoleSummary,
		"initials": func(name string) string {
			fields := strings.Fields(name)
			if len(fields) == 0 {
				return "?"
			}
			out := strings.ToUpper(string([]rune(fields[0])[:1]))
			if len(fields) > 1 {
				out += strings.ToUpper(string([]rune(fields[len(fields)-1])[:1]))
			}
			return out
		},
		"firstLetter": func(name string) string {
			name = strings.TrimSpace(name)
			if name == "" {
				return "?"
			}
			return strings.ToUpper(string([]rune(name)[0]))
		},
		"dateInput": func(t *time.Time) string {
			if t == nil {
				return ""
			}
			return t.Format("2006-01-02")
		},
		"today": func() string { return time.Now().Format("2006-01-02") },
		"dict": func(values ...any) (map[string]any, error) {
			if len(values)%2 != 0 {
				return nil, fmt.Errorf("dict requiere pares clave/valor")
			}
			out := make(map[string]any, len(values)/2)
			for i := 0; i < len(values); i += 2 {
				key, ok := values[i].(string)
				if !ok {
					return nil, fmt.Errorf("dict: la clave debe ser texto")
				}
				out[key] = values[i+1]
			}
			return out, nil
		},
		"excludeProducts": func(products []domain.Product, matches []domain.ProductMatch) []domain.Product {
			if len(matches) == 0 {
				return products
			}
			skip := make(map[string]bool, len(matches))
			for _, m := range matches {
				skip[m.ProductID] = true
			}
			out := make([]domain.Product, 0, len(products))
			for _, p := range products {
				if !skip[p.ID] {
					out = append(out, p)
				}
			}
			return out
		},
		"stockWord": func(p domain.Product) string {
			switch p.StockLabel() {
			case "agotado":
				return "Agotado"
			case "bajo":
				return "Stock bajo"
			default:
				return "Disponible"
			}
		},
		"stockClass": func(p domain.Product) string {
			switch p.StockLabel() {
			case "agotado":
				return "is-out"
			case "bajo":
				return "is-low"
			default:
				return "is-ok"
			}
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"pct": func(part, total int) int {
			if total <= 0 {
				return 0
			}
			v := part * 100 / total
			if v < 0 {
				return 0
			}
			if v > 100 {
				return 100
			}
			return v
		},
		"absQty": func(n int) int {
			if n < 0 {
				return -n
			}
			return n
		},
		"movementLabel": func(t string) string {
			switch t {
			case domain.MovementIn:
				return "Entrada"
			case domain.MovementOut:
				return "Salida"
			case domain.MovementAdjust:
				return "Ajuste"
			case domain.MovementDiscard:
				return "Descarte"
			case "traslado":
				return "Traslado"
			default:
				return t
			}
		},
		"q": url.QueryEscape,
	}
}

// ---- Middlewares ----

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// El sondeo de progreso ocurre cada pocos segundos: no inunda el log.
		if strings.HasPrefix(r.URL.Path, "/importaciones/") && strings.HasSuffix(r.URL.Path, "/estado") {
			return
		}
		s.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "dur", time.Since(start))
	})
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "err", rec, "path", r.URL.Path)
				http.Error(w, "error interno del servidor", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap permite que http.ResponseController llegue al writer real
// (por ejemplo, para extender el deadline durante llamadas a Gemini).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// ProductFilterFromRequest traduce query params a filtros del store.
func (s *Server) productFilter(ctx context.Context, r *http.Request) (store.ProductFilter, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	categoryID := strings.TrimSpace(r.URL.Query().Get("cat"))
	subID := strings.TrimSpace(r.URL.Query().Get("sub"))

	filter := store.ProductFilter{
		Query: strings.TrimSpace(q),
		Stock: r.URL.Query().Get("stock"),
		Sale:  r.URL.Query().Get("sale"),
	}
	target := categoryID
	if target == "" {
		target = subID
	}
	if target != "" {
		ids, err := s.svc.ResolveCategoryIDs(ctx, target)
		if err != nil {
			return filter, err
		}
		filter.CategoryIDs = ids
	}
	return filter, nil
}
