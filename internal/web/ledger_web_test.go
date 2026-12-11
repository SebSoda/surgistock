package web_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

func createConfirmedPurchase(t *testing.T, ts *testServer, vendor string, total int64) string {
	t.Helper()
	ctx := context.Background()
	price := total
	imp, err := ts.svc.CreateManualReceipt(ctx, service.ManualReceiptInput{
		Header: service.ReceiptHeaderInput{
			Vendor: vendor, InvoiceNumber: "F-" + vendor, ReceiptDate: "2026-12-01",
			Currency: "USD", TotalUSDCents: &total,
		},
		Items: []service.ReceiptItemInput{{
			Name: "Sutura de prueba", Quantity: 1, Unit: "caja",
			UnitPriceUSDCents: &price, LineTotalUSDCents: &total,
		}},
	})
	if err != nil {
		t.Fatalf("crear factura manual: %v", err)
	}
	confirmed, err := ts.svc.ConfirmReceiptByStoredDecisions(ctx, imp.ID)
	if err != nil {
		t.Fatalf("confirmar factura: %v", err)
	}
	if confirmed.Status != "confirmado" {
		t.Fatalf("factura no confirmada: %s", confirmed.Status)
	}
	return confirmed.ID
}

func TestLedgerShowsSupplierPaymentsAndPayables(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	total := int64(11600)
	importID := createConfirmedPurchase(t, ts, "Proveedor Ledger", total)

	imp, err := ts.svc.GetReceiptImport(ctx, importID)
	if err != nil {
		t.Fatalf("leer factura: %v", err)
	}
	if imp.PayableTotalUSDCents != total {
		t.Fatalf("costo total = %d, esperado %d", imp.PayableTotalUSDCents, total)
	}
	if imp.PaymentStatus != "pendiente" {
		t.Fatalf("estado de pago = %q, esperado pendiente", imp.PaymentStatus)
	}

	payment, err := ts.svc.AddSupplierPayment(ctx, importID, service.SupplierPaymentInput{
		Amount: 5000, Currency: "USD", Method: "transferencia", Reference: "OP-1",
	})
	if err != nil {
		t.Fatalf("registrar pago: %v", err)
	}
	if payment.AmountUSDCents != 5000 {
		t.Fatalf("pago USD = %d", payment.AmountUSDCents)
	}

	imp, err = ts.svc.GetReceiptImport(ctx, importID)
	if err != nil {
		t.Fatalf("releer factura: %v", err)
	}
	if imp.PaidUSDCents != 5000 || imp.PaymentStatus != "parcial" || imp.PayableBalance() != 6600 {
		t.Fatalf("saldo inesperado: pagado=%d estado=%s saldo=%d",
			imp.PaidUSDCents, imp.PaymentStatus, imp.PayableBalance())
	}
	if _, err := ts.svc.AddSupplierPayment(ctx, importID, service.SupplierPaymentInput{
		Amount: 7000, Currency: "USD", Method: "transferencia",
	}); err == nil {
		t.Fatal("el pago que supera el saldo debía rechazarse")
	}

	body := ts.get(t, "/libro-contable").Body.String()
	for _, marker := range []string{
		"Libro contable", "Proveedor Ledger", "Pago a proveedor", "$50.00", "$66.00",
	} {
		if !strings.Contains(body, marker) {
			t.Fatalf("el libro no contiene %q", marker)
		}
	}

	detail := ts.get(t, "/importaciones/"+importID).Body.String()
	for _, marker := range []string{
		"Costo y pago de la factura", "Registrar pago", "$66.00",
	} {
		if !strings.Contains(detail, marker) {
			t.Fatalf("la ficha de la factura no contiene %q", marker)
		}
	}

	imp, err = ts.svc.GetReceiptImport(ctx, importID)
	if err != nil {
		t.Fatalf("leer factura para proveedor: %v", err)
	}
	if imp.SupplierID == "" {
		t.Fatal("la factura no quedó asociada a un proveedor")
	}
	supplierBody := ts.get(t, "/proveedores/"+imp.SupplierID).Body.String()
	for _, marker := range []string{"Saldo por pagar", "$66.00", "Pago parcial", "Pagar"} {
		if !strings.Contains(supplierBody, marker) {
			t.Fatalf("la ficha del proveedor no contiene %q", marker)
		}
	}

	csvRec := ts.do(httptest.NewRequest(http.MethodGet, "/libro-contable.csv", nil))
	if csvRec.Code != http.StatusOK {
		t.Fatalf("libro CSV => %d", csvRec.Code)
	}
	for _, marker := range []string{"Pago a proveedor", "50.00", "Saldo final"} {
		if !strings.Contains(csvRec.Body.String(), marker) {
			t.Fatalf("el CSV no contiene %q", marker)
		}
	}
}

func TestFacturacionCanRegisterSupplierPayment(t *testing.T) {
	ts := newServerWithRole(t, domain.RoleFacturacion)
	total := int64(3000)
	importID := createConfirmedPurchase(t, ts, "Proveedor Facturación", total)

	rec := postForm(ts, "/importaciones/"+importID+"/pagos", url.Values{
		"amount": {"10.00"}, "currency": {"USD"}, "method": {"transferencia"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("pago desde facturación => %d (%s)", rec.Code, rec.Body.String())
	}
	imp, err := ts.svc.GetReceiptImport(context.Background(), importID)
	if err != nil {
		t.Fatalf("leer factura: %v", err)
	}
	if imp.PaidUSDCents != 1000 || imp.PaymentStatus != "parcial" {
		t.Fatalf("pago de facturación no aplicado: %+v", imp)
	}
	if body := ts.get(t, "/libro-contable").Body.String(); !strings.Contains(body, "Libro contable") {
		t.Fatal("facturación debe poder consultar el libro contable")
	}
}

func TestSupplierPaymentReceiptUploadAndServing(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	total := int64(8000)
	importID := createConfirmedPurchase(t, ts, "Proveedor Comprobante", total)
	payment, err := ts.svc.AddSupplierPayment(ctx, importID, service.SupplierPaymentInput{
		Amount: 8000, Currency: "USD", Method: "transferencia",
	})
	if err != nil {
		t.Fatalf("pago: %v", err)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("receipt", "comprobante.png")
	_, _ = fw.Write(tinyPNG)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/proveedores/pagos/"+payment.ID+"/comprobante", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if rec := ts.do(req); rec.Code != http.StatusSeeOther {
		t.Fatalf("subir comprobante => %d (%s)", rec.Code, rec.Body.String())
	}

	updated, err := ts.svc.Store().GetSupplierPayment(ctx, payment.ID)
	if err != nil {
		t.Fatalf("leer pago: %v", err)
	}
	if updated.ReceiptFilename == "" {
		t.Fatal("el comprobante no quedó asociado al pago")
	}

	rec := ts.do(httptest.NewRequest(http.MethodGet, "/proveedores/pagos/"+payment.ID+"/comprobante", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ver comprobante => %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "image/png") {
		t.Fatalf("MIME del comprobante = %q", ct)
	}
}

func TestReconcileHistoricalSupplierPayments(t *testing.T) {
	ts := newTestServer(t)
	ctx := context.Background()
	total := int64(4200)
	importID := createConfirmedPurchase(t, ts, "Proveedor Histórico", total)
	if _, err := ts.svc.Store().DB().ExecContext(ctx,
		`UPDATE receipt_imports SET payment_status = 'por_conciliar', paid_usd_cents = 0 WHERE id = ?`,
		importID); err != nil {
		t.Fatalf("marcar histórica: %v", err)
	}

	count, err := ts.svc.ReconcileSupplierPayments(ctx, []string{importID}, nil, "")
	if err != nil {
		t.Fatalf("conciliar: %v", err)
	}
	if count != 1 {
		t.Fatalf("conciliadas = %d", count)
	}
	imp, err := ts.svc.GetReceiptImport(ctx, importID)
	if err != nil {
		t.Fatalf("leer conciliada: %v", err)
	}
	if imp.PaymentStatus != "pagado" || imp.PayableBalance() != 0 {
		t.Fatalf("estado tras conciliar: %s saldo %d", imp.PaymentStatus, imp.PayableBalance())
	}
}
