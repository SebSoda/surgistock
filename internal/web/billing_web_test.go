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

func TestBillingPagesRequireBillingRole(t *testing.T) {
	doctor := newServerWithRole(t, domain.RoleDoctor)
	for _, path := range []string{"/documentos", "/clientes", "/cuentas-por-cobrar", "/por-pedir"} {
		if rec := doctor.do(httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusForbidden {
			t.Errorf("doctor GET %s => %d, esperado 403", path, rec.Code)
		}
	}
	facturacion := newServerWithRole(t, domain.RoleFacturacion)
	for _, path := range []string{"/documentos", "/clientes", "/cuentas-por-cobrar", "/por-pedir"} {
		if rec := facturacion.do(httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusOK {
			t.Errorf("facturación GET %s => %d", path, rec.Code)
		}
	}
	almacen := newServerWithRole(t, domain.RoleAlmacen)
	if rec := almacen.do(httptest.NewRequest(http.MethodGet, "/por-pedir", nil)); rec.Code != http.StatusOK {
		t.Errorf("almacén GET /por-pedir => %d", rec.Code)
	}
}

func TestBillingFlowCreateIssueAndBook(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleFacturacion)
	ctx := context.Background()

	cat, err := ts.svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	price := int64(10000)
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Insumo web", CategoryID: cat, PriceUSDCents: &price, Stock: 5,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	rec := postForm(ts, "/clientes", url.Values{
		"name": {"Clínica Web"}, "kind": {"clinica"}, "tax_id": {"J-12345678-5"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear cliente => %d (%s)", rec.Code, rec.Body.String())
	}
	customers, _ := ts.svc.Customers(ctx, true)
	if len(customers) != 1 || customers[0].Name != "Clínica Web" {
		t.Fatalf("cliente no creado: %+v", customers)
	}
	if customers[0].TaxID != "J-12345678-5" {
		t.Fatalf("RIF no normalizado: %q", customers[0].TaxID)
	}
	if form := ts.get(t, "/documentos/nuevo").Body.String(); !strings.Contains(form, "Nueva cotización / factura") {
		t.Fatal("el formulario de documento no renderizó")
	}

	values := url.Values{}
	values.Set("doc_type", "factura")
	values.Set("customer_id", customers[0].ID)
	values.Add("product_id", product.ID)
	values.Add("description", "")
	values.Add("qty", "2")
	values.Add("price", "100.00")
	values.Add("discount", "")
	rec = postForm(ts, "/documentos", values)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear documento => %d (%s)", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	if !strings.HasPrefix(location, "/documentos/doc_") {
		t.Fatalf("redirección inesperada: %q", location)
	}
	docID := strings.TrimPrefix(strings.SplitN(location, "?", 2)[0], "/documentos/")

	detail := ts.get(t, "/documentos/"+docID).Body.String()
	if !strings.Contains(detail, "no fiscal") || !strings.Contains(detail, "Clínica Web") {
		t.Fatalf("el detalle no muestra cliente/estado fiscal: %s", detail[:min(400, len(detail))])
	}

	if rec := postForm(ts, "/documentos/"+docID+"/emitir", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("emitir => %d", rec.Code)
	}
	doc, err := ts.svc.Document(ctx, docID)
	if err != nil {
		t.Fatalf("documento: %v", err)
	}
	if doc.Status != domain.DocEmitida || doc.BalanceUSD != 23200 {
		t.Fatalf("documento emitido inesperado: %s saldo %d", doc.Status, doc.BalanceUSD)
	}
	after, _ := ts.svc.Store().GetProduct(ctx, product.ID)
	if after.Stock != 3 {
		t.Fatalf("stock tras emitir = %d, esperado 3", after.Stock)
	}

	receivables := ts.get(t, "/cuentas-por-cobrar").Body.String()
	if !strings.Contains(receivables, doc.InternalNumber) {
		t.Fatal("el documento no aparece en cuentas por cobrar")
	}

	rec = ts.do(httptest.NewRequest(http.MethodGet, "/libros/ventas.csv", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("libro de ventas => %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), doc.InternalNumber) {
		t.Fatal("el libro de ventas no incluye el documento emitido")
	}
}

func TestDocumentWizardRendersAndPreservesLinesOnError(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleFacturacion)
	form := ts.get(t, "/documentos/nuevo").Body.String()
	for _, marker := range []string{`data-wizard`, `data-step="1"`, `data-step="2"`, `data-line-list`, `id="line-modal"`, "Agregar producto", "Paso 1 de 4"} {
		if !strings.Contains(form, marker) {
			t.Fatalf("el wizard no contiene %q", marker)
		}
	}

	values := url.Values{}
	values.Set("doc_type", "factura")
	values.Add("item_kind", "product")
	values.Add("product_id", "")
	values.Add("description", "Línea conservada")
	values.Add("qty", "1")
	values.Add("price", "25.00")
	values.Add("discount", "")
	rec := postForm(ts, "/documentos", values)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("documento inválido => %d, esperado 422", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Línea conservada") {
		t.Fatal("el error no conservó la descripción de la línea")
	}
	if !strings.Contains(body, `data-start-step="2"`) {
		t.Fatal("el error debía reabrir el wizard en el paso de artículos")
	}
}

func TestDocumentBackorderRequiresETABeforeSaving(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleFacturacion)
	ctx := context.Background()
	cat, err := ts.svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	price := int64(10000)
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Producto bajo pedido", CategoryID: cat, PriceUSDCents: &price, Stock: 0,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	values := url.Values{}
	values.Set("doc_type", "factura")
	values.Add("item_kind", "product")
	values.Add("product_id", product.ID)
	values.Add("description", "")
	values.Add("qty", "1")
	values.Add("price", "100.00")
	values.Add("fulfillment", "backorder")
	rec := postForm(ts, "/documentos", values)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bajo pedido sin fecha => %d, esperado 422", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "fecha estimada de entrega") {
		t.Fatal("falta el aviso de fecha obligatoria para bajo pedido")
	}
}

func TestCustomerTaxIDPrefixDefaultsAndComposition(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleFacturacion)
	form := ts.get(t, "/clientes").Body.String()
	for _, marker := range []string{`name="tax_prefix"`, `value="V" selected`, `value="J"`, "Paciente usa V- por defecto"} {
		if !strings.Contains(form, marker) {
			t.Fatalf("el formulario de clientes no contiene %q", marker)
		}
	}

	rec := postForm(ts, "/clientes", url.Values{
		"name": {"Clínica con RIF"}, "kind": {"clinica"},
		"tax_prefix": {"J"}, "tax_id_number": {"12345678-5"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear cliente => %d (%s)", rec.Code, rec.Body.String())
	}
	customers, err := ts.svc.Customers(context.Background(), true)
	if err != nil || len(customers) != 1 {
		t.Fatalf("clientes: %+v (%v)", customers, err)
	}
	if customers[0].TaxID != "J-12345678-5" {
		t.Fatalf("RIF compuesto inesperado: %q", customers[0].TaxID)
	}

	// Si el prefijo no llega, se usa J- para un ente y V- para paciente.
	rec = postForm(ts, "/clientes", url.Values{
		"name": {"Aseguradora sin prefijo"}, "kind": {"aseguradora"},
		"tax_id_number": {"87654321-0"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear aseguradora => %d (%s)", rec.Code, rec.Body.String())
	}
	rec = postForm(ts, "/clientes", url.Values{
		"name": {"Paciente sin prefijo"}, "kind": {"paciente"},
		"tax_id_number": {"11111111-1"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear paciente => %d (%s)", rec.Code, rec.Body.String())
	}
	rec = postForm(ts, "/clientes", url.Values{
		"name": {"Paciente cédula"}, "kind": {"paciente"},
		"tax_prefix": {"V"}, "tax_id_number": {"30120382"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear paciente con cédula => %d (%s)", rec.Code, rec.Body.String())
	}
	customers, _ = ts.svc.Customers(context.Background(), true)
	byName := map[string]string{}
	for _, c := range customers {
		byName[c.Name] = c.TaxID
	}
	if byName["Aseguradora sin prefijo"] != "J-87654321-0" {
		t.Fatalf("prefijo por defecto de ente: %q", byName["Aseguradora sin prefijo"])
	}
	if byName["Paciente sin prefijo"] != "V-11111111-1" {
		t.Fatalf("prefijo por defecto de paciente: %q", byName["Paciente sin prefijo"])
	}
	if byName["Paciente cédula"] != "V-30120382" {
		t.Fatalf("cédula de 8 dígitos: %q", byName["Paciente cédula"])
	}
}

func TestBillingServiceLineAndProductValidation(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleFacturacion)
	ctx := context.Background()

	cat, err := ts.svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	price := int64(10000)
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Insumo", CategoryID: cat, PriceUSDCents: &price, Stock: 5,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	// Una línea marcada como producto sin producto debe rechazarse.
	bad := url.Values{}
	bad.Set("doc_type", "factura")
	bad.Add("item_kind", "product")
	bad.Add("product_id", "")
	bad.Add("description", "Cranial drill attachment")
	bad.Add("qty", "1")
	bad.Add("price", "100.00")
	rec := postForm(ts, "/documentos", bad)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("línea de producto vacía => %d, esperado 422", rec.Code)
	}

	values := url.Values{}
	values.Set("doc_type", "factura")
	values.Add("item_kind", "service")
	values.Add("product_id", "")
	values.Add("description", "Honorarios del cirujano")
	values.Add("qty", "1")
	values.Add("price", "500.00")
	values.Add("tax_kind", "exento")
	values.Add("fulfillment", "stock")
	rec = postForm(ts, "/documentos", values)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear servicio => %d (%s)", rec.Code, rec.Body.String())
	}
	docID := strings.TrimPrefix(strings.SplitN(rec.Header().Get("Location"), "?", 2)[0], "/documentos/")
	doc, _ := ts.svc.Document(ctx, docID)
	if len(doc.Lines) != 1 || doc.Lines[0].ItemKind != domain.ItemService ||
		doc.Lines[0].TaxKind != domain.TaxExento || doc.TotalUSD != 50000 {
		t.Fatalf("línea de servicio inesperada: %+v", doc.Lines)
	}
	if rec := postForm(ts, "/documentos/"+docID+"/emitir", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("emitir servicio => %d", rec.Code)
	}
	after, _ := ts.svc.Store().GetProduct(ctx, product.ID)
	if after.Stock != 5 {
		t.Fatalf("el servicio no debe tocar stock: %d", after.Stock)
	}
}

func TestBillingBackorderFlow(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleFacturacion)
	ctx := context.Background()

	cat, err := ts.svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	price := int64(10000)
	product, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Cranial drill attachment", CategoryID: cat,
		PriceUSDCents: &price, Stock: 1,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	values := url.Values{}
	values.Set("doc_type", "factura")
	values.Add("item_kind", "product")
	values.Add("product_id", product.ID)
	values.Add("description", "")
	values.Add("qty", "4")
	values.Add("price", "100.00")
	values.Add("discount", "")
	values.Add("tax_kind", "gravado")
	values.Add("fulfillment", "stock")
	rec := postForm(ts, "/documentos", values)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("crear documento => %d (%s)", rec.Code, rec.Body.String())
	}
	docID := strings.TrimPrefix(strings.SplitN(rec.Header().Get("Location"), "?", 2)[0], "/documentos/")

	doc, _ := ts.svc.Document(ctx, docID)
	if doc.Status != domain.DocBorrador {
		t.Fatalf("estado = %s, esperado borrador", doc.Status)
	}
	detail := ts.get(t, "/documentos/"+docID).Body.String()
	if !strings.Contains(detail, "No se puede emitir todavía") {
		t.Fatal("el detalle no avisa del faltante de stock")
	}
	if rec := postForm(ts, "/documentos/"+docID+"/emitir", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("emitir sin stock => %d", rec.Code)
	}
	if blocked, _ := ts.svc.Document(ctx, docID); blocked.Status != domain.DocBorrador {
		t.Fatalf("la factura sin stock cambió de estado: %s", blocked.Status)
	}

	// Marcarlo bajo pedido habilita la emisión.
	rec = postForm(ts, "/documentos/"+docID+"/bajo-pedido", url.Values{
		"backorder_line": {doc.Lines[0].ID},
		"backorder_eta":  {"2026-12-05"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("marcar bajo pedido => %d", rec.Code)
	}
	if rec := postForm(ts, "/documentos/"+docID+"/emitir", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("emitir => %d", rec.Code)
	}
	issued, _ := ts.svc.Document(ctx, docID)
	if issued.Status != domain.DocEmitida || len(issued.Backorders) != 1 || issued.Backorders[0].Pending() != 3 {
		t.Fatalf("documento emitido inesperado: %+v", issued)
	}

	pending := ts.get(t, "/por-pedir").Body.String()
	if !strings.Contains(pending, "Cranial drill attachment") || !strings.Contains(pending, issued.InternalNumber) {
		t.Fatal("la vista por pedir no muestra el pendiente")
	}

	if _, err := ts.svc.AdjustStock(ctx, product.ID, domain.MovementIn, 5, "recepción", "test", nil); err != nil {
		t.Fatalf("reponer stock: %v", err)
	}
	backorderID := issued.Backorders[0].ID
	if rec := postForm(ts, "/por-pedir/"+backorderID+"/completar", url.Values{"quantity": {"3"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("completar bajo pedido => %d", rec.Code)
	}
	after, _ := ts.svc.Store().GetProduct(ctx, product.ID)
	if after.Stock != 2 {
		t.Fatalf("stock tras recibir = %d, esperado 2", after.Stock)
	}
	if rest, _ := ts.svc.PendingBackorders(ctx); len(rest) != 0 {
		t.Fatalf("quedaron pendientes: %+v", rest)
	}
}
