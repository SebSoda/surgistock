package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

func TestDashboardIsCompact(t *testing.T) {
	ts := newTestServer(t)
	body := ts.get(t, "/").Body.String()

	if !strings.Contains(body, "Catálogo") {
		t.Fatal("el catálogo no se renderizó")
	}
	if strings.Contains(body, "welcome-banner") || strings.Contains(body, "stat-grid") {
		t.Fatal("el panel conserva bloques decorativos que debían eliminarse")
	}
	if !strings.Contains(body, "<table") && !strings.Contains(body, "No se encontraron productos") {
		t.Fatal("falta la tabla o el estado vacío del catálogo")
	}
}

func TestTablesShowProductCodeColumn(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.CreateCategory(ctx, "Instrumental de prueba", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	if _, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Pinza de prueba", CategoryID: cat.ID, Stock: 2,
	}); err != nil {
		t.Fatalf("producto: %v", err)
	}

	for _, path := range []string{"/", "/por-pedir", "/documentos/nuevo"} {
		body := ts.get(t, path).Body.String()
		if !strings.Contains(body, ">Código</th>") {
			t.Fatalf("%s no muestra la columna Código", path)
		}
	}
}

func TestDashboardHidesWriteActionsForDoctor(t *testing.T) {
	doctor := newServerWithRole(t, domain.RoleDoctor)
	body := doctor.get(t, "/").Body.String()

	if strings.Contains(body, "Nuevo producto") || strings.Contains(body, "+ Producto") {
		t.Fatal("Doctor no debe ver acciones de alta de producto")
	}
	if strings.Contains(body, "Importar recibo") {
		t.Fatal("Doctor no debe ver la acción de importar recibos")
	}
}

func TestMainFormsRenderInsideDialogs(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.CreateCategory(ctx, "Categoría visual", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Producto visual", CategoryID: cat.ID, Stock: 2,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}
	checks := []struct {
		path   string
		marker string
	}{
		{"/clientes", `id="customer-modal"`},
		{"/categorias", `id="category-create-modal"`},
		{"/categorias", `id="category-rename-modal"`},
		{"/usuarios", `id="user-create-modal"`},
		{"/productos/" + product.ID, `id="product-edit-modal"`},
	}
	for _, check := range checks {
		body := ts.get(t, check.path).Body.String()
		if !strings.Contains(body, check.marker) {
			t.Fatalf("%s no contiene %q", check.path, check.marker)
		}
	}
}

func TestInventoryFlowsUseProgressiveDialogs(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.CreateCategory(ctx, "Categoría con modal", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Producto con modal", CategoryID: cat.ID, Stock: 3,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	checks := []struct {
		path   string
		marker string
	}{
		{"/", `id="quick-product-modal"`},
		{"/", `data-dialog-open="#quick-product-modal"`},
		{"/productos/" + product.ID, `id="stock-modal"`},
		{"/productos/" + product.ID, `data-inline-fallback`},
		{"/categorias", `id="transfer-modal"`},
	}
	for _, check := range checks {
		body := ts.get(t, check.path).Body.String()
		if !strings.Contains(body, check.marker) {
			t.Fatalf("%s no contiene %q", check.path, check.marker)
		}
	}
	if body := ts.get(t, "/").Body.String(); !strings.Contains(body, `id="confirm-modal"`) {
		t.Fatal("el modal de confirmación no se renderiza en el layout")
	}
}

func TestProductFormKeepsAdvancedFieldsCollapsed(t *testing.T) {
	ts := newTestServer(t)
	body := ts.get(t, "/productos/nuevo").Body.String()

	if !strings.Contains(body, "Más opciones") {
		t.Fatal("falta la sección colapsable de opciones avanzadas")
	}
	if strings.Contains(body, `name="compatible_ids"`) {
		t.Fatal("la compatibilidad no debe estar en el alta simplificada")
	}
	if strings.Contains(body, "Cómo funciona") {
		t.Fatal("el panel lateral explicativo debía eliminarse")
	}
}

func TestPanelRendersRealMetrics(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.CreateCategory(ctx, "Suturas y mallas", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	cost := int64(1250)
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Malla quirúrgica", CategoryID: cat.ID, Stock: 8, CostUSDCents: &cost,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}
	if _, err := ts.svc.AdjustStock(ctx, product.ID, domain.MovementOut, 3,
		"Consumo en cirugía", "QX-001", nil); err != nil {
		t.Fatalf("salida de prueba: %v", err)
	}

	body := ts.get(t, "/panel").Body.String()
	for _, marker := range []string{
		"Dashboard", "Valor del inventario", "Reserva / uso",
		"Movimientos de inventario", `id="panel-chart"`, `id="panel-data"`,
		"Últimas salidas y órdenes", "Mayor rotación", product.Name,
		`href="/panel"`,
	} {
		if !strings.Contains(body, marker) {
			t.Fatalf("/panel no contiene %q", marker)
		}
	}
	if !strings.Contains(body, "$") {
		t.Fatal("el panel no muestra el valor del inventario")
	}
}

func TestProductImagesUsePrimaryPhoto(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.CreateCategory(ctx, "Prótesis", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Prótesis de rodilla", CategoryID: cat.ID, Stock: 1,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	first, err := ts.svc.AddProductImage(ctx, product.ID, "img_aaaa.jpg")
	if err != nil {
		t.Fatalf("primera imagen: %v", err)
	}
	second, err := ts.svc.AddProductImage(ctx, product.ID, "img_bbbb.jpg")
	if err != nil {
		t.Fatalf("segunda imagen: %v", err)
	}
	if !first.IsPrimary || second.IsPrimary {
		t.Fatal("la primera imagen anexada debe ser la foto de perfil")
	}

	req := httptest.NewRequest(http.MethodPost,
		"/productos/"+product.ID+"/imagenes/"+second.ID+"/principal", nil)
	req.Header.Set("X-CSRF-Token", ts.csrf)
	if rec := ts.do(req); rec.Code != http.StatusSeeOther {
		t.Fatalf("cambiar foto de perfil => %d", rec.Code)
	}

	catalog := ts.get(t, "/").Body.String()
	if !strings.Contains(catalog, "/uploads/img_bbbb.jpg") {
		t.Fatal("el catálogo no muestra la foto de perfil elegida")
	}
	detail := ts.get(t, "/productos/"+product.ID).Body.String()
	if !strings.Contains(detail, `src="/uploads/img_bbbb.jpg"`) {
		t.Fatal("el encabezado de la ficha no muestra la foto de perfil")
	}
	if !strings.Contains(detail, "Usar como foto de perfil") {
		t.Fatal("la galería debe permitir elegir la foto de perfil")
	}
}

func TestProductWithoutImageShowsInitialLetter(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.CreateCategory(ctx, "Catéteres", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Catéter venoso", CategoryID: cat.ID, Stock: 2,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	catalog := ts.get(t, "/").Body.String()
	if !strings.Contains(catalog, `class="product-thumb"`) || !strings.Contains(catalog, ">C</span>") {
		t.Fatal("el catálogo debe mostrar la inicial cuando falta la foto")
	}
	detail := ts.get(t, "/productos/"+product.ID).Body.String()
	if !strings.Contains(detail, `class="product-avatar"`) || !strings.Contains(detail, ">C</span>") {
		t.Fatal("la ficha debe mostrar la inicial cuando falta la foto")
	}
}

func TestHeaderSearchAndSelfHostedFonts(t *testing.T) {
	ts := newTestServer(t)
	body := ts.get(t, "/").Body.String()
	for _, marker := range []string{
		"header-search", "header-search-icon", "sidebar-section",
		"/static/fonts/plus-jakarta-sans-latin-700-normal.woff2",
	} {
		if !strings.Contains(body, marker) {
			t.Fatalf("el layout no contiene %q", marker)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/static/fonts/inter-latin-400-normal.woff2", nil)
	rec := ts.do(req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fuente autoalojada => %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "font/woff2") {
		t.Fatalf("MIME de la fuente inesperado: %q", ct)
	}
}

func TestPanelShowsDesignSystemUnitsAndBadges(t *testing.T) {
	ts := newTestServer(t)
	body := ts.get(t, "/panel").Body.String()
	for _, marker := range []string{
		"bento-kpi-unit", "kpi-badge", "top-empty-icon", "Dashboard",
	} {
		if !strings.Contains(body, marker) {
			t.Fatalf("el panel no contiene %q", marker)
		}
	}
}

func TestUIStandardizationAndCategoriesExpansion(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.CreateCategory(ctx, "Instrumental visual", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Pinza visual", CategoryID: cat.ID, Stock: 1,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}
	child, err := ts.svc.CreateCategory(ctx, "Subcategoría visual", cat.ID)
	if err != nil {
		t.Fatalf("subcategoría: %v", err)
	}
	grandchild, err := ts.svc.CreateCategory(ctx, "Nieta visual", child.ID)
	if err != nil {
		t.Fatalf("categoría anidada: %v", err)
	}
	if _, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Producto anidado", CategoryID: grandchild.ID, Stock: 1,
	}); err != nil {
		t.Fatalf("producto anidado: %v", err)
	}
	total := int64(1000)
	if _, err := ts.svc.CreateManualReceipt(ctx, service.ManualReceiptInput{
		Header: service.ReceiptHeaderInput{
			Vendor: "Proveedor visual", Currency: "USD", TotalUSDCents: &total,
		},
		Items: []service.ReceiptItemInput{{
			Name: "Insumo visual", Quantity: 1, UnitPriceUSDCents: &total, LineTotalUSDCents: &total,
		}},
	}); err != nil {
		t.Fatalf("importación de prueba: %v", err)
	}
	if imports, err := ts.svc.ListReceiptImports(ctx, 50); err != nil || len(imports) == 0 {
		t.Fatalf("la importación de prueba no quedó en la bandeja: %v %d", err, len(imports))
	}

	checks := []struct {
		path   string
		marker string
	}{
		{"/", `data-row-href="/productos/`},
		{"/categorias", `category-products`},
		{"/categorias", product.Name},
		{"/categorias", "Producto anidado"},
		{"/documentos", `<th>Nro. control</th>`},
		{"/importaciones", `<th>Factura</th>`},
		{"/importaciones", `Progreso`},
		{"/importaciones", `data-row-href="/importaciones/`},
		{"/usuarios", `<th>Correo</th>`},
		{"/usuarios", `<th>Funciones</th>`},
		{"/auditoria", `<th>ID entidad</th>`},
		{"/panel", `<th>Lote</th>`},
	}
	for _, check := range checks {
		body := ts.get(t, check.path).Body.String()
		if !strings.Contains(body, check.marker) {
			t.Fatalf("%s no contiene %q", check.path, check.marker)
		}
	}

	if body := ts.get(t, "/categorias").Body.String(); !strings.Contains(body, "floating-back") {
		t.Fatal("las vistas internas deben mostrar el botón flotante de volver")
	}
	if body := ts.get(t, "/").Body.String(); strings.Contains(body, "floating-back") {
		t.Fatal("el catálogo principal no debe mostrar el botón de volver")
	}
}
