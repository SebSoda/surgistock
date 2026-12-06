package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

func TestSuppliersDirectoryAndManualImportFlow(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	price := int64(5000)
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Guante de nitrilo", CategoryID: cat, PriceUSDCents: &price, Stock: 3,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	form := ts.get(t, "/importaciones/manual").Body.String()
	for _, marker := range []string{`data-manual-wizard`, "¿A quién le compraste?", "Ya comprados a este proveedor", "manual-line-modal"} {
		if !strings.Contains(form, marker) {
			t.Fatalf("el wizard manual no contiene %q", marker)
		}
	}

	values := url.Values{}
	values.Set("supplier_mode", "new")
	values.Set("vendor", "Proveedor Manual")
	values.Set("vendor_tax_id", "J-90000000-1")
	values.Set("invoice_number", "FM-001")
	values.Set("receipt_date", "2026-12-01")
	values.Set("subtotal", "100.00")
	values.Set("tax", "16.00")
	values.Set("total", "116.00")
	values.Set("action", "confirm")
	values.Add("item_kind", "existing")
	values.Add("product_id", product.ID)
	values.Add("name", "Guante de nitrilo")
	values.Add("item_code", "PM-100")
	values.Add("qty", "2")
	values.Add("unit", "caja")
	values.Add("price", "50.00")
	values.Add("line_total", "100.00")
	values.Add("category_id", "")
	values.Add("notes", "caja de 100")
	rec := postForm(ts, "/importaciones/manual", values)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear factura manual => %d (%s)", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	if !strings.HasPrefix(location, "/proveedores/sup_") {
		t.Fatalf("redirección inesperada: %q", location)
	}
	supplierID := strings.TrimPrefix(strings.SplitN(location, "?", 2)[0], "/proveedores/")

	after, err := ts.svc.Store().GetProduct(ctx, product.ID)
	if err != nil {
		t.Fatalf("releer producto: %v", err)
	}
	if after.Stock != 5 {
		t.Fatalf("stock tras confirmar = %d, esperado 5", after.Stock)
	}

	detail := ts.get(t, "/proveedores/"+supplierID).Body.String()
	for _, marker := range []string{"Proveedor Manual", "FM-001", "Guante de nitrilo", "PM-100", "Productos en común"} {
		if !strings.Contains(detail, marker) {
			t.Fatalf("la ficha del proveedor no contiene %q", marker)
		}
	}
	list := ts.get(t, "/proveedores").Body.String()
	if !strings.Contains(list, "Proveedor Manual") {
		t.Fatal("el listado de proveedores no muestra el proveedor creado")
	}
}

func TestManualImportCanSaveForReview(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	cat, err := ts.svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Insumo manual", CategoryID: cat, Stock: 0,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	values := url.Values{}
	values.Set("supplier_mode", "new")
	values.Set("vendor", "Proveedor Pendiente")
	values.Set("invoice_number", "FM-002")
	values.Set("subtotal", "25.00")
	values.Set("total", "25.00")
	values.Set("action", "save")
	values.Add("item_kind", "existing")
	values.Add("product_id", product.ID)
	values.Add("qty", "1")
	values.Add("price", "25.00")
	rec := postForm(ts, "/importaciones/manual", values)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("guardar factura manual => %d (%s)", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	if !strings.HasPrefix(location, "/importaciones/rimp_") {
		t.Fatalf("redirección inesperada: %q", location)
	}
	id := strings.TrimPrefix(strings.SplitN(location, "?", 2)[0], "/importaciones/")
	imp, err := ts.svc.GetReceiptImport(ctx, id)
	if err != nil {
		t.Fatalf("leer importación: %v", err)
	}
	if imp.Status != "pendiente" || imp.Vendor != "Proveedor Pendiente" {
		t.Fatalf("importación pendiente inesperada: %+v", imp)
	}
	if _, err := ts.svc.Store().GetProduct(ctx, product.ID); err != nil {
		t.Fatalf("producto: %v", err)
	}
}

func TestPasteAIResponseCreatesPendingImport(t *testing.T) {
	ts := newTestServer(t)
	raw := "```json\n" + `{
		"vendor":"Proveedor Pegado",
		"vendor_tax_id":"J-1",
		"invoice_number":"P-001",
		"receipt_date":"2026-12-01",
		"currency":"USD",
		"subtotal_usd":20,
		"tax_usd":3.2,
		"total_usd":23.2,
		"notes":"pegado",
		"items":[{"name":"Gasa estéril","item_code":"G-1","quantity":2,"unit":"paquete","unit_price_usd":10,"line_total_usd":20,"notes":""}]
	}` + "\n```"
	rec := postForm(ts, "/importaciones/pegar", url.Values{"raw_response": {raw}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("pegar respuesta => %d (%s)", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	if !strings.HasPrefix(location, "/importaciones/rimp_") {
		t.Fatalf("redirección inesperada: %q", location)
	}
	id := strings.TrimPrefix(strings.SplitN(location, "?", 2)[0], "/importaciones/")
	imp, err := ts.svc.GetReceiptImport(context.Background(), id)
	if err != nil {
		t.Fatalf("leer importación: %v", err)
	}
	if imp.Status != "pendiente" || imp.Vendor != "Proveedor Pegado" || imp.InvoiceNumber != "P-001" {
		t.Fatalf("importación pegada inesperada: %+v", imp)
	}
	items, err := ts.svc.ListReceiptItems(context.Background(), id)
	if err != nil || len(items) != 1 || items[0].Name != "Gasa estéril" {
		t.Fatalf("ítems pegados inesperados: %+v (%v)", items, err)
	}
}

func TestPasteInvalidAIResponseShowsError(t *testing.T) {
	ts := newTestServer(t)
	rec := postForm(ts, "/importaciones/pegar", url.Values{"raw_response": {"esto no es json"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("respuesta inválida => %d, esperado 422", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "no es JSON válido") && !strings.Contains(body, "No se encontró") {
		t.Fatal("falta el mensaje de error de la respuesta pegada")
	}
}

func TestSupplierCreateAndUpdate(t *testing.T) {
	ts := newTestServer(t)
	rec := postForm(ts, "/proveedores", url.Values{
		"name": {"Proveedor Editado"}, "tax_id": {"J-2"}, "contact": {"contacto@proveedor.test"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear proveedor => %d (%s)", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	id := strings.TrimPrefix(strings.SplitN(location, "?", 2)[0], "/proveedores/")

	rec = postForm(ts, "/proveedores/"+id, url.Values{
		"name": {"Proveedor Renombrado"}, "tax_id": {"J-3"}, "contact": {"nuevo contacto"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("editar proveedor => %d (%s)", rec.Code, rec.Body.String())
	}
	detail := ts.get(t, "/proveedores/"+id).Body.String()
	if !strings.Contains(detail, "Proveedor Renombrado") || !strings.Contains(detail, "J-3") {
		t.Fatal("la ficha no refleja los datos editados")
	}

	// Duplicado: el modal se vuelve a abrir con el error.
	rec = postForm(ts, "/proveedores", url.Values{"name": {"Proveedor Renombrado"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("proveedor duplicado => %d, esperado 422", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Ya existe un proveedor") || !strings.Contains(body, `data-dialog-autopen`) {
		t.Fatal("el alta duplicada debía mostrar el error dentro del modal")
	}
}

func TestSupplierPermissions(t *testing.T) {
	facturacion := newServerWithRole(t, domain.RoleFacturacion)
	if rec := facturacion.get(t, "/proveedores"); rec.Code != http.StatusOK {
		t.Fatalf("facturación GET /proveedores => %d", rec.Code)
	}
	rec := postForm(facturacion, "/proveedores", url.Values{"name": {"No permitido"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("facturación POST /proveedores => %d, esperado 403", rec.Code)
	}
}

func TestSupplierNotFound(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(httptest.NewRequest(http.MethodGet, "/proveedores/sup_inexistente", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("proveedor inexistente => %d, esperado 404", rec.Code)
	}
}
