package web_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"surgistock/internal/service"
)

const reviewWebReceiptJSON = `{
  "vendor": "Distribuidora Quirúrgica",
  "vendor_tax_id": "J-12345678-9",
  "vendor_contact": "Av. Principal, Caracas",
  "invoice_number": "F-00042",
  "receipt_date": "2026-11-10",
  "currency": "USD",
  "subtotal_usd": 120.0,
  "tax_usd": 16.0,
  "total_usd": 136.0,
  "notes": "Entrega en quirófano central",
  "items": [
    {"name": "Guantes estériles talla 7", "item_code": "GX-700", "quantity": 3, "unit": "caja",
     "unit_price_usd": 12.5, "line_total_usd": 37.5, "notes": "Caja x50"},
    {"name": "Sutura seda 2-0", "item_code": "SU-20", "quantity": 2, "unit": "sobre",
     "unit_price_usd": 8.0, "line_total_usd": 16.0, "notes": ""}
  ]
}`

// uploadReviewReceipt sube una foto y devuelve el ID de la importación ya procesada.
func uploadReviewReceipt(t *testing.T, ts *testServer) string {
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
	id := strings.TrimPrefix(strings.SplitN(loc, "?", 2)[0], "/importaciones/")
	if !strings.HasPrefix(id, "rimp_") {
		t.Fatalf("redirección inesperada: %q", loc)
	}
	ts.waitForImport(t, id)
	return id
}

func postForm(ts *testServer, path string, values url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return ts.do(req)
}

// itemForm devuelve los campos editables de un ítem tal como los envía la UI.
func itemForm(values url.Values, it service.ReceiptItemInput) {
	values.Set("name_"+it.ID, it.Name)
	values.Set("code_"+it.ID, it.ItemCode)
	values.Set("qty_"+it.ID, fmt.Sprintf("%d", it.Quantity))
	values.Set("unit_"+it.ID, it.Unit)
	values.Set("notes_"+it.ID, it.Notes)
	if it.UnitPriceUSDCents != nil {
		values.Set("price_"+it.ID, fmt.Sprintf("%.2f", float64(*it.UnitPriceUSDCents)/100))
	}
	if it.LineTotalUSDCents != nil {
		values.Set("line_"+it.ID, fmt.Sprintf("%.2f", float64(*it.LineTotalUSDCents)/100))
	}
}

func TestReceiptReviewEditableFlow(t *testing.T) {
	ts := newTestServerWith(t, &fakeGemini{response: reviewWebReceiptJSON})
	ctx := context.Background()

	// Un producto existente para que la bandeja tenga un box "Ya registrados".
	general, err := ts.svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría General: %v", err)
	}
	existing, err := ts.svc.CreateProduct(ctx, service.CreateProductInput{
		Name:       "Guantes estériles talla 7",
		CategoryID: general,
		Stock:      4,
	})
	if err != nil {
		t.Fatalf("producto existente: %v", err)
	}

	id := uploadReviewReceipt(t, ts)
	items, err := ts.svc.ListReceiptItems(ctx, id)
	if err != nil || len(items) != 2 {
		t.Fatalf("esperados 2 ítems, obtenidos %d (err=%v)", len(items), err)
	}

	// 1. La bandeja muestra la revisión editable completa.
	body := ts.get(t, "/importaciones/"+id).Body.String()
	for _, want := range []string{
		"Datos de la factura", "Categorías en lote", "Ya registrados (1)", "Productos nuevos (1)",
		"Guardar cambios", "Confirmar importación", "bulk_new_category", "link_action_",
		"name_" + items[0].ID, "F-00042", "J-12345678-9",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("el detalle no contenía %q", want)
		}
	}
	if strings.Contains(body, "review_form") && !strings.Contains(body, `name="review_form"`) {
		t.Error("el formulario de revisión debía marcar review_form")
	}

	// 2. Guardar cambios: cabecera e ítems editados.
	values := url.Values{}
	values.Set("review_form", "1")
	values.Set("action", "save")
	values.Set("vendor", "Distribuidora Quirúrgica C.A.")
	values.Set("vendor_tax_id", "J-99999999-1")
	values.Set("vendor_contact", "Nueva dirección")
	values.Set("invoice_number", "F-00099")
	values.Set("receipt_date", "2026-11-12")
	values.Set("currency", "USD")
	values.Set("subtotal", "120.00")
	values.Set("tax", "16.00")
	values.Set("total", "136.00")
	values.Set("invoice_notes", "Corregido en la bandeja")
	for _, it := range items {
		itemForm(values, service.ReceiptItemInput{
			ID: it.ID, Name: it.Name, ItemCode: it.ItemCode, Quantity: it.Quantity,
			Unit: it.Unit, UnitPriceUSDCents: it.UnitPriceUSDCents,
			LineTotalUSDCents: it.LineTotalUSDCents, Notes: it.Notes,
		})
	}
	values.Set("name_"+items[0].ID, "Guantes estériles talla 7.5")
	values.Set("qty_"+items[0].ID, "5")
	values.Set("unit_"+items[0].ID, "par")
	values.Set("price_"+items[0].ID, "13.00")

	if rec := postForm(ts, "/importaciones/"+id+"/guardar", values); rec.Code != http.StatusSeeOther {
		t.Fatalf("guardar => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}
	saved, _ := ts.svc.GetReceiptImport(ctx, id)
	if saved.Vendor != "Distribuidora Quirúrgica C.A." || saved.InvoiceNumber != "F-00099" ||
		saved.Notes != "Corregido en la bandeja" {
		t.Errorf("la cabecera editada no se guardó: %+v", saved)
	}
	if saved.TotalUSDCents == nil || *saved.TotalUSDCents != 13600 {
		t.Errorf("total editado esperado 13600, obtenido %v", saved.TotalUSDCents)
	}
	edited, _ := ts.svc.ListReceiptItems(ctx, id)
	if edited[0].Name != "Guantes estériles talla 7.5" || edited[0].Quantity != 5 ||
		edited[0].Unit != "par" || edited[0].UnitPriceUSDCents == nil || *edited[0].UnitPriceUSDCents != 1300 {
		t.Errorf("el ítem editado no se guardó: %+v", edited[0])
	}

	// 3. Categoría masiva para los productos seleccionados.
	assign := url.Values{}
	assign.Set("action", "assign")
	assign.Set("bulk_new_category", "Material de sutura")
	for _, it := range edited {
		assign.Set("pick_"+it.ID, "1")
	}
	if rec := postForm(ts, "/importaciones/"+id+"/guardar", assign); rec.Code != http.StatusSeeOther {
		t.Fatalf("asignar => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}
	assigned, _ := ts.svc.ListReceiptItems(ctx, id)
	if assigned[0].CategoryName != "Material de sutura" || assigned[1].CategoryName != "Material de sutura" {
		t.Errorf("la categoría masiva no se aplicó: %q / %q",
			assigned[0].CategoryName, assigned[1].CategoryName)
	}

	// 4. Confirmar: el ítem con coincidencia se vincula y suma stock.
	confirm := url.Values{}
	confirm.Set("review_form", "1")
	confirm.Set("action", "confirm")
	confirm.Set("vendor", saved.Vendor)
	confirm.Set("invoice_number", saved.InvoiceNumber)
	confirm.Set("currency", "USD")
	for _, it := range assigned {
		itemForm(confirm, service.ReceiptItemInput{
			ID: it.ID, Name: it.Name, ItemCode: it.ItemCode, Quantity: it.Quantity,
			Unit: it.Unit, UnitPriceUSDCents: it.UnitPriceUSDCents,
			LineTotalUSDCents: it.LineTotalUSDCents, Notes: it.Notes,
		})
		confirm.Set("category_"+it.ID, it.CategoryIDValue())
		if strings.Contains(it.Name, "Guantes") {
			confirm.Set("link_action_"+it.ID, "existing")
			confirm.Set("link_product_"+it.ID, existing.ID)
		}
	}
	if rec := postForm(ts, "/importaciones/"+id+"/guardar", confirm); rec.Code != http.StatusSeeOther {
		t.Fatalf("confirmar => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}
	done, _ := ts.svc.GetReceiptImport(ctx, id)
	if done.Status != "confirmado" {
		t.Fatalf("la importación debía quedar confirmada, estado %q (%s)", done.Status, done.ErrorMessage)
	}
	linked, err := ts.svc.Store().GetProduct(ctx, existing.ID)
	if err != nil {
		t.Fatalf("releer producto: %v", err)
	}
	if linked.Stock != 9 {
		t.Errorf("el stock del producto vinculado debía ser 9 (4+5), obtenido %d", linked.Stock)
	}

	// 5. Tras confirmar, la cabecera sigue editable y los ítems quedan de solo lectura.
	body = ts.get(t, "/importaciones/"+id).Body.String()
	if strings.Contains(body, "Confirmar importación") {
		t.Error("una importación confirmada no debía seguir mostrando el botón de confirmar")
	}
	if !strings.Contains(body, "Guardar datos de la factura") {
		t.Error("la factura confirmada debía seguir siendo editable")
	}
	if !strings.Contains(body, linked.SKU) || !strings.Contains(body, "Vinculado a") {
		t.Error("el detalle confirmado debía mostrar el SKU y el vínculo del producto")
	}

	factura := url.Values{
		"vendor":         {"Proveedor final"},
		"invoice_number": {"F-00100"},
		"currency":       {"USD"},
		"receipt_date":   {"2026-11-13"},
	}
	if rec := postForm(ts, "/importaciones/"+id+"/factura", factura); rec.Code != http.StatusSeeOther {
		t.Fatalf("factura => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}
	final, _ := ts.svc.GetReceiptImport(ctx, id)
	if final.Vendor != "Proveedor final" || final.InvoiceNumber != "F-00100" {
		t.Errorf("los datos de la factura no se actualizaron: %+v", final)
	}
	if final.ReceiptDate == nil || final.ReceiptDate.Format("2006-01-02") != "2026-11-13" {
		t.Errorf("la fecha de la factura no se actualizó: %v", final.ReceiptDate)
	}
}

func TestReceiptReviewRejectsInvalidPrice(t *testing.T) {
	ts := newTestServerWith(t, &fakeGemini{response: reviewWebReceiptJSON})
	ctx := context.Background()
	id := uploadReviewReceipt(t, ts)
	items, _ := ts.svc.ListReceiptItems(ctx, id)

	values := url.Values{}
	values.Set("review_form", "1")
	values.Set("action", "save")
	values.Set("vendor", "Distribuidora Quirúrgica")
	values.Set("currency", "USD")
	for _, it := range items {
		itemForm(values, service.ReceiptItemInput{
			ID: it.ID, Name: it.Name, Quantity: it.Quantity, Unit: it.Unit,
			UnitPriceUSDCents: it.UnitPriceUSDCents, LineTotalUSDCents: it.LineTotalUSDCents,
		})
	}
	values.Set("price_"+items[0].ID, "doce dólares")

	rec := postForm(ts, "/importaciones/"+id+"/guardar", values)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("guardar => %d, cuerpo: %s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "kind=err") {
		t.Errorf("un precio inválido debía redirigir con error, fue %q", loc)
	}
	imp, _ := ts.svc.GetReceiptImport(ctx, id)
	if imp.Status != "pendiente" {
		t.Errorf("la importación debía seguir pendiente, estado %q", imp.Status)
	}
}
