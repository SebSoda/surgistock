package service_test

import (
	"context"
	"testing"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

func billingFixture(t *testing.T) (*service.Service, domain.Product) {
	t.Helper()
	svc := setupTestDB(t)
	ctx := context.Background()
	cat, err := svc.CreateCategory(ctx, "General", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	price := int64(10000) // $100
	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Insumo facturable", CategoryID: cat.ID, PriceUSDCents: &price, Stock: 10,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}
	return svc, product
}

func TestDocumentTaxExclusiveAndInclusive(t *testing.T) {
	svc, product := billingFixture(t)
	ctx := context.Background()
	unit := int64(10000)

	exclusive, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines:   []service.DocumentLineInput{{ProductID: product.ID, Quantity: 2, UnitPrice: &unit}},
	})
	if err != nil {
		t.Fatalf("documento exclusivo: %v", err)
	}
	if exclusive.SubtotalNetUSD != 20000 || exclusive.TaxUSD != 3200 || exclusive.TotalUSD != 23200 {
		t.Fatalf("totales exclusivos: net=%d tax=%d total=%d",
			exclusive.SubtotalNetUSD, exclusive.TaxUSD, exclusive.TotalUSD)
	}

	unitWithTax := int64(11600)
	inclusive, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType:          domain.DocFactura,
		PricesIncludeTax: true,
		Lines:            []service.DocumentLineInput{{ProductID: product.ID, Quantity: 1, UnitPrice: &unitWithTax}},
	})
	if err != nil {
		t.Fatalf("documento inclusivo: %v", err)
	}
	if inclusive.SubtotalNetUSD != 10000 || inclusive.TaxUSD != 1600 || inclusive.TotalUSD != 11600 {
		t.Fatalf("totales inclusivos: net=%d tax=%d total=%d",
			inclusive.SubtotalNetUSD, inclusive.TaxUSD, inclusive.TotalUSD)
	}
}

func TestQuoteDoesNotMoveStock(t *testing.T) {
	svc, product := billingFixture(t)
	ctx := context.Background()
	unit := int64(10000)

	quote, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocPresupuesto,
		Lines:   []service.DocumentLineInput{{ProductID: product.ID, Quantity: 2, UnitPrice: &unit}},
	})
	if err != nil {
		t.Fatalf("presupuesto: %v", err)
	}
	if _, err := svc.IssueDocument(ctx, quote.ID); err != nil {
		t.Fatalf("emitir presupuesto: %v", err)
	}
	after, _ := svc.Store().GetProduct(ctx, product.ID)
	if after.Stock != 10 {
		t.Fatalf("el presupuesto no debe tocar stock: %d", after.Stock)
	}
}

func TestIssueAndCancelRestoreStock(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	cat, _ := svc.CreateCategory(ctx, "General", "")
	price := int64(10000)
	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Implante", CategoryID: cat.ID, PriceUSDCents: &price,
		TrackLots: true, Stock: 5, LotCode: "L-FAC",
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	unit := int64(10000)
	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines:   []service.DocumentLineInput{{ProductID: product.ID, Quantity: 2, UnitPrice: &unit}},
	})
	if err != nil {
		t.Fatalf("documento: %v", err)
	}
	if _, err := svc.IssueDocument(ctx, doc.ID); err != nil {
		t.Fatalf("emitir: %v", err)
	}

	afterIssue, _ := svc.Store().GetProduct(ctx, product.ID)
	if afterIssue.Stock != 3 {
		t.Fatalf("stock tras emitir = %d, esperado 3", afterIssue.Stock)
	}
	lots, _ := svc.Store().ListLotsByProduct(ctx, product.ID)
	if len(lots) != 1 || lots[0].QtyRemaining != 3 {
		t.Fatalf("lote tras emitir: %+v", lots)
	}

	credit, err := svc.CancelDocument(ctx, doc.ID, "prueba")
	if err != nil {
		t.Fatalf("anular: %v", err)
	}
	if credit.DocType != domain.DocNotaCredito || credit.TotalUSD != doc.TotalUSD {
		t.Fatalf("nota de crédito inesperada: %+v", credit)
	}

	afterCancel, _ := svc.Store().GetProduct(ctx, product.ID)
	if afterCancel.Stock != 5 {
		t.Fatalf("stock tras anular = %d, esperado 5", afterCancel.Stock)
	}
	lots, _ = svc.Store().ListLotsByProduct(ctx, product.ID)
	if len(lots) != 1 || lots[0].QtyRemaining != 5 {
		t.Fatalf("el stock no volvió al lote original: %+v", lots)
	}

	origin, _ := svc.Document(ctx, doc.ID)
	if origin.Status != domain.DocAnulada {
		t.Fatalf("el documento original debía quedar anulado: %q", origin.Status)
	}
}

func TestPaymentsApplyBalanceAndIGTF(t *testing.T) {
	svc, product := billingFixture(t)
	ctx := context.Background()
	unit := int64(10000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines:   []service.DocumentLineInput{{ProductID: product.ID, Quantity: 2, UnitPrice: &unit}},
	})
	if err != nil {
		t.Fatalf("documento: %v", err)
	}
	if _, err := svc.IssueDocument(ctx, doc.ID); err != nil {
		t.Fatalf("emitir: %v", err)
	}

	if err := svc.SetFiscalSettings(ctx, false, true, 300); err != nil {
		t.Fatalf("activar IGTF: %v", err)
	}
	payment := int64(10000) // $100
	rate := int64(40_000_000)
	if err := svc.AddPayment(ctx, doc.ID, service.PaymentInput{
		Method: "zelle", Currency: "USD", Amount: payment, Rate: &rate,
	}); err != nil {
		t.Fatalf("pago: %v", err)
	}
	current, _ := svc.Document(ctx, doc.ID)
	if current.BalanceUSD != 13200 {
		t.Fatalf("saldo = %d, esperado 13200", current.BalanceUSD)
	}
	if len(current.Payments) != 1 {
		t.Fatalf("pagos = %d", len(current.Payments))
	}
	// $100 × 40 Bs × 3% = 120 Bs = 12000 céntimos.
	if current.Payments[0].IGTFVES != 12000 {
		t.Fatalf("IGTF = %d, esperado 12000", current.Payments[0].IGTFVES)
	}

	rest := int64(13200)
	if err := svc.AddPayment(ctx, doc.ID, service.PaymentInput{
		Method: "efectivo_usd", Currency: "USD", Amount: rest, Rate: &rate,
	}); err != nil {
		t.Fatalf("segundo pago: %v", err)
	}
	final, _ := svc.Document(ctx, doc.ID)
	if final.Status != domain.DocPagada || final.BalanceUSD != 0 {
		t.Fatalf("estado final: %s saldo %d", final.Status, final.BalanceUSD)
	}

	if err := svc.AddPayment(ctx, doc.ID, service.PaymentInput{
		Method: "efectivo_usd", Currency: "USD", Amount: 100,
	}); err == nil {
		t.Fatal("no se debe aceptar un pago sobre un documento pagado")
	}
}

func TestDocumentRejectsUnknownProduct(t *testing.T) {
	svc, _ := billingFixture(t)
	unit := int64(10000)
	_, err := svc.CreateDocument(context.Background(), service.DocumentInput{
		DocType: domain.DocFactura,
		Lines:   []service.DocumentLineInput{{ProductID: "prd_inexistente", Quantity: 1, UnitPrice: &unit}},
	})
	if err == nil {
		t.Fatal("se esperaba error con producto inexistente")
	}
}

func billingProductStock(t *testing.T, svc *service.Service, stock int) domain.Product {
	t.Helper()
	ctx := context.Background()
	cat, err := svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	price := int64(10000)
	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Cranial drill attachment", CategoryID: cat,
		PriceUSDCents: &price, Stock: stock,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}
	return product
}

func TestIssueBlocksInsufficientStockAndKeepsDraft(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 1)
	unit := int64(10000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 4, UnitPrice: &unit, ItemKind: domain.ItemProduct,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	if _, err := svc.IssueDocument(ctx, doc.ID); err == nil {
		t.Fatal("no se debe emitir una factura sin stock suficiente")
	}
	after, _ := svc.Document(ctx, doc.ID)
	if after.Status != domain.DocBorrador {
		t.Fatalf("estado = %s, esperado borrador", after.Status)
	}
	current, _ := svc.Store().GetProduct(ctx, product.ID)
	if current.Stock != 1 {
		t.Fatalf("stock = %d, esperado 1", current.Stock)
	}
	issues, err := svc.DocumentStockIssues(ctx, after)
	if err != nil || len(issues) != 1 {
		t.Fatalf("faltantes = %+v, err=%v", issues, err)
	}
	if issues[0].Available != 1 || issues[0].Requested != 4 {
		t.Fatalf("faltante inesperado: %+v", issues[0])
	}
}

func TestBackorderIssueUsesAvailableAndLeavesPending(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 1)
	unit := int64(10000)
	eta := time.Now().AddDate(0, 0, 7)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType:      domain.DocFactura,
		BackorderETA: &eta,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 4, UnitPrice: &unit,
			ItemKind: domain.ItemProduct, Fulfillment: domain.FulfillmentBackorder,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	issued, err := svc.IssueDocument(ctx, doc.ID)
	if err != nil {
		t.Fatalf("emitir con bajo pedido: %v", err)
	}
	if issued.Status != domain.DocEmitida {
		t.Fatalf("estado = %s, esperado emitida", issued.Status)
	}
	current, _ := svc.Store().GetProduct(ctx, product.ID)
	if current.Stock != 0 {
		t.Fatalf("stock = %d, esperado 0", current.Stock)
	}
	if len(issued.Backorders) != 1 || issued.Backorders[0].Pending() != 3 {
		t.Fatalf("bajo pedido inesperado: %+v", issued.Backorders)
	}
	pending, err := svc.PendingBackorders(ctx)
	if err != nil || len(pending) != 1 || pending[0].Pending() != 3 {
		t.Fatalf("pendientes = %+v, err=%v", pending, err)
	}
}

func TestRetryIssueAfterStockRestored(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 1)
	unit := int64(10000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 4, UnitPrice: &unit, ItemKind: domain.ItemProduct,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	if _, err := svc.IssueDocument(ctx, doc.ID); err == nil {
		t.Fatal("el primer intento debía fallar")
	}
	if _, err := svc.AdjustStock(ctx, product.ID, domain.MovementIn, 3, "reposición", "test", nil); err != nil {
		t.Fatalf("reponer stock: %v", err)
	}
	issued, err := svc.IssueDocument(ctx, doc.ID)
	if err != nil {
		t.Fatalf("reintentar emisión: %v", err)
	}
	if issued.Status != domain.DocEmitida {
		t.Fatalf("estado = %s", issued.Status)
	}
	current, _ := svc.Store().GetProduct(ctx, product.ID)
	if current.Stock != 0 {
		t.Fatalf("stock = %d, esperado 0", current.Stock)
	}
}

func TestFulfillBackorderDeductsStock(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 1)
	unit := int64(10000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 4, UnitPrice: &unit,
			ItemKind: domain.ItemProduct, Fulfillment: domain.FulfillmentBackorder,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	issued, err := svc.IssueDocument(ctx, doc.ID)
	if err != nil {
		t.Fatalf("emitir: %v", err)
	}
	if len(issued.Backorders) != 1 {
		t.Fatalf("bajo pedido no creado: %+v", issued.Backorders)
	}
	backorderID := issued.Backorders[0].ID

	if _, err := svc.AdjustStock(ctx, product.ID, domain.MovementIn, 5, "recepción", "test", nil); err != nil {
		t.Fatalf("reponer stock: %v", err)
	}
	fulfilled, err := svc.FulfillBackorder(ctx, backorderID, 3)
	if err != nil {
		t.Fatalf("completar bajo pedido: %v", err)
	}
	if fulfilled.Status != domain.BackorderFulfilled || fulfilled.Pending() != 0 {
		t.Fatalf("bajo pedido inesperado: %+v", fulfilled)
	}
	current, _ := svc.Store().GetProduct(ctx, product.ID)
	if current.Stock != 2 {
		t.Fatalf("stock = %d, esperado 2", current.Stock)
	}
	pending, _ := svc.PendingBackorders(ctx)
	if len(pending) != 0 {
		t.Fatalf("quedaron pendientes: %+v", pending)
	}
}

func TestServiceLineDoesNotMoveStock(t *testing.T) {
	svc, product := billingFixture(t)
	ctx := context.Background()
	unit := int64(50000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{{
			ItemKind: domain.ItemService, Description: "Honorarios del cirujano",
			Quantity: 1, UnitPrice: &unit, TaxKind: domain.TaxExento,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	issued, err := svc.IssueDocument(ctx, doc.ID)
	if err != nil {
		t.Fatalf("emitir servicio: %v", err)
	}
	current, _ := svc.Store().GetProduct(ctx, product.ID)
	if current.Stock != 10 {
		t.Fatalf("el servicio no debe tocar stock: %d", current.Stock)
	}
	if len(issued.Lines) != 1 || issued.Lines[0].TaxKind != domain.TaxExento ||
		issued.Lines[0].ItemKind != domain.ItemService {
		t.Fatalf("línea de servicio inesperada: %+v", issued.Lines)
	}
	if issued.TotalUSD != 50000 || issued.TaxUSD != 0 {
		t.Fatalf("totales del servicio: total=%d iva=%d", issued.TotalUSD, issued.TaxUSD)
	}
}

func TestQuoteBackorderDoesNotMoveStock(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 1)
	unit := int64(10000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocPresupuesto,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 4, UnitPrice: &unit,
			ItemKind: domain.ItemProduct, Fulfillment: domain.FulfillmentBackorder,
		}},
	})
	if err != nil {
		t.Fatalf("crear cotización: %v", err)
	}
	issued, err := svc.IssueDocument(ctx, doc.ID)
	if err != nil {
		t.Fatalf("emitir cotización: %v", err)
	}
	current, _ := svc.Store().GetProduct(ctx, product.ID)
	if current.Stock != 1 {
		t.Fatalf("la cotización no debe tocar stock: %d", current.Stock)
	}
	if len(issued.Backorders) != 0 {
		t.Fatalf("la cotización no debe crear bajo pedido: %+v", issued.Backorders)
	}
}

func TestSetDocumentBackordersAllowsIssue(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 1)
	unit := int64(10000)
	eta := time.Now().AddDate(0, 0, 3)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 4, UnitPrice: &unit, ItemKind: domain.ItemProduct,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	updated, err := svc.SetDocumentBackorders(ctx, doc.ID, service.BackorderSelection{
		LineIDs: []string{doc.Lines[0].ID}, BackorderETA: &eta,
	})
	if err != nil {
		t.Fatalf("marcar bajo pedido: %v", err)
	}
	if updated.Lines[0].Fulfillment != domain.FulfillmentBackorder {
		t.Fatalf("la línea no quedó bajo pedido: %+v", updated.Lines[0])
	}
	issued, err := svc.IssueDocument(ctx, doc.ID)
	if err != nil {
		t.Fatalf("emitir tras marcar bajo pedido: %v", err)
	}
	if len(issued.Backorders) != 1 || issued.Backorders[0].Pending() != 3 {
		t.Fatalf("bajo pedido inesperado: %+v", issued.Backorders)
	}
}

func TestCancelBackorderRestoresDeliveredStock(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 1)
	unit := int64(10000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 4, UnitPrice: &unit,
			ItemKind: domain.ItemProduct, Fulfillment: domain.FulfillmentBackorder,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	issued, err := svc.IssueDocument(ctx, doc.ID)
	if err != nil {
		t.Fatalf("emitir: %v", err)
	}
	if _, err := svc.AdjustStock(ctx, product.ID, domain.MovementIn, 3, "recepción", "test", nil); err != nil {
		t.Fatalf("reponer: %v", err)
	}
	if _, err := svc.FulfillBackorder(ctx, issued.Backorders[0].ID, 3); err != nil {
		t.Fatalf("completar: %v", err)
	}
	current, _ := svc.Store().GetProduct(ctx, product.ID)
	if current.Stock != 0 {
		t.Fatalf("stock antes de anular = %d, esperado 0", current.Stock)
	}

	if _, err := svc.CancelDocument(ctx, doc.ID, "devolución"); err != nil {
		t.Fatalf("anular: %v", err)
	}
	after, _ := svc.Store().GetProduct(ctx, product.ID)
	if after.Stock != 4 {
		t.Fatalf("stock tras anular = %d, esperado 4", after.Stock)
	}
	pending, _ := svc.PendingBackorders(ctx)
	if len(pending) != 0 {
		t.Fatalf("quedaron pendientes tras anular: %+v", pending)
	}
}

func TestStockIssuesAccountForBackorderLines(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	product := billingProductStock(t, svc, 5)
	unit := int64(10000)

	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{
			{ProductID: product.ID, Quantity: 4, UnitPrice: &unit,
				ItemKind: domain.ItemProduct, Fulfillment: domain.FulfillmentBackorder},
			{ProductID: product.ID, Quantity: 2, UnitPrice: &unit,
				ItemKind: domain.ItemProduct, Fulfillment: domain.FulfillmentStock},
		},
	})
	if err != nil {
		t.Fatalf("crear documento: %v", err)
	}
	issues, err := svc.DocumentStockIssues(ctx, doc)
	if err != nil || len(issues) != 1 {
		t.Fatalf("faltantes = %+v, err=%v", issues, err)
	}
	if issues[0].Available != 1 || issues[0].Requested != 2 {
		t.Fatalf("el bajo pedido no descontó disponibilidad: %+v", issues[0])
	}
}

func TestProductLineUsesListPriceWhenBlank(t *testing.T) {
	svc, product := billingFixture(t)
	ctx := context.Background()
	doc, err := svc.CreateDocument(ctx, service.DocumentInput{
		DocType: domain.DocPresupuesto,
		Lines: []service.DocumentLineInput{{
			ProductID: product.ID, Quantity: 2, ItemKind: domain.ItemProduct,
		}},
	})
	if err != nil {
		t.Fatalf("crear documento sin precio: %v", err)
	}
	if len(doc.Lines) != 1 || doc.Lines[0].UnitPriceUSD != 10000 ||
		doc.SubtotalNetUSD != 20000 {
		t.Fatalf("no se usó el precio de lista: %+v", doc.Lines)
	}
}

func TestProductLineWithoutProductIsRejected(t *testing.T) {
	svc, _ := billingFixture(t)
	unit := int64(10000)
	_, err := svc.CreateDocument(context.Background(), service.DocumentInput{
		DocType: domain.DocFactura,
		Lines: []service.DocumentLineInput{{
			ItemKind: domain.ItemProduct, Description: "Cranial drill attachment",
			Quantity: 4, UnitPrice: &unit,
		}},
	})
	if err == nil {
		t.Fatal("una línea de producto sin producto debe rechazarse")
	}
}
