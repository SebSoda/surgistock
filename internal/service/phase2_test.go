package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

const vesReceiptJSON = `{
  "vendor": "Proveedor Local",
  "invoice_number": "F-900",
  "receipt_date": "2026-11-10",
  "currency": "Bs.",
  "subtotal_usd": 4000.0,
  "tax_usd": 640.0,
  "total_usd": 4640.0,
  "notes": "",
  "items": [
    {"name": "Insumo en bolívares", "item_code": "VES-1", "quantity": 2, "unit": "caja",
     "unit_price_usd": 1000.0, "line_total_usd": 2000.0, "notes": ""}
  ]
}`

func TestReceiptConvertsLocalCurrencyUsingRate(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: vesReceiptJSON})
	if err := svc.SetExchangeRate(ctx, 40); err != nil {
		t.Fatalf("fijar tasa: %v", err)
	}

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("crear importación: %v", err)
	}
	if imp.Currency != "VES" {
		t.Fatalf("moneda = %q, esperado VES", imp.Currency)
	}
	if imp.TotalUSDCents == nil {
		t.Fatal("total convertido ausente")
	}
	// 4640 Bs / 40 = 116 USD = 11600 centavos.
	if *imp.TotalUSDCents != 11600 {
		t.Errorf("total convertido = %d, esperado 11600", *imp.TotalUSDCents)
	}

	items, err := svc.ListReceiptItems(ctx, imp.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("ítems: %d (err=%v)", len(items), err)
	}
	// 1000 Bs / 40 = 25 USD = 2500 centavos.
	if items[0].UnitPriceUSDCents == nil {
		t.Fatal("costo unitario ausente")
	}
	if *items[0].UnitPriceUSDCents != 2500 {
		t.Errorf("costo unitario = %d, esperado 2500", *items[0].UnitPriceUSDCents)
	}
}

func TestTaxKindPersists(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	cat, _ := svc.CreateCategory(ctx, "General", "")

	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Guantes exentos", CategoryID: cat.ID, TaxKind: domain.TaxExento,
	})
	if err != nil {
		t.Fatalf("crear producto: %v", err)
	}
	got, err := svc.Store().GetProduct(ctx, product.ID)
	if err != nil {
		t.Fatalf("leer producto: %v", err)
	}
	if got.TaxKind != domain.TaxExento {
		t.Fatalf("tax_kind = %q, esperado exento", got.TaxKind)
	}
	if domain.TaxKindInvoiceMark(got.TaxKind) != "(E)" {
		t.Fatalf("la marca de documento debía ser (E)")
	}
}

func TestInitialStockRequiresLotWhenTracking(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	cat, _ := svc.CreateCategory(ctx, "General", "")

	_, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Implante", CategoryID: cat.ID, TrackLots: true, Stock: 2,
	})
	if err == nil {
		t.Fatal("se esperaba error: control por lotes sin código de lote")
	}
	if fe := service.AsFieldErrors(err); fe["lot_code"] == "" {
		t.Fatalf("error inesperado: %v", err)
	}
}

func TestFEFOAllocatesOldestLotFirst(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	cat, _ := svc.CreateCategory(ctx, "General", "")
	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Tornillo", CategoryID: cat.ID, TrackLots: true,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	soon := time.Now().UTC().AddDate(0, 1, 0)
	later := time.Now().UTC().AddDate(0, 6, 0)
	lotSoon := insertTestLot(t, svc, product.ID, "L-SOON", soon)
	lotLater := insertTestLot(t, svc, product.ID, "L-LATER", later)

	if _, err := svc.AdjustStock(ctx, product.ID, domain.MovementIn, 2, "entrada", "", &lotSoon); err != nil {
		t.Fatalf("entrada lote pronto: %v", err)
	}
	if _, err := svc.AdjustStock(ctx, product.ID, domain.MovementIn, 5, "entrada", "", &lotLater); err != nil {
		t.Fatalf("entrada lote tardío: %v", err)
	}
	if _, err := svc.AdjustStock(ctx, product.ID, domain.MovementOut, 3, "salida", "", nil); err != nil {
		t.Fatalf("salida FEFO: %v", err)
	}

	lots, err := svc.Store().ListLotsByProduct(ctx, product.ID)
	if err != nil {
		t.Fatalf("listar lotes: %v", err)
	}
	byCode := map[string]domain.Lot{}
	for _, lot := range lots {
		byCode[lot.LotCode] = lot
	}
	if byCode["L-SOON"].QtyRemaining != 0 {
		t.Errorf("el lote que vence antes debía quedar en 0, tiene %d", byCode["L-SOON"].QtyRemaining)
	}
	if byCode["L-LATER"].QtyRemaining != 4 {
		t.Errorf("el lote tardío debía quedar en 4, tiene %d", byCode["L-LATER"].QtyRemaining)
	}
	if byCode["L-SOON"].Status != "consumido" {
		t.Errorf("el lote agotado debía quedar consumido, está %q", byCode["L-SOON"].Status)
	}
}

func TestFEFOBlocksExpiredLots(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	cat, _ := svc.CreateCategory(ctx, "General", "")
	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Sutura", CategoryID: cat.ID, TrackLots: true,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	expired := insertTestLot(t, svc, product.ID, "L-OLD", time.Now().UTC().AddDate(0, 0, -1))
	if _, err := svc.AdjustStock(ctx, product.ID, domain.MovementIn, 2, "entrada", "", &expired); err != nil {
		t.Fatalf("entrada: %v", err)
	}
	_, err = svc.AdjustStock(ctx, product.ID, domain.MovementOut, 1, "salida", "", nil)
	if !errors.Is(err, domain.ErrExpiredLot) {
		t.Fatalf("se esperaba ErrExpiredLot, se obtuvo %v", err)
	}

	lots, _ := svc.Store().ListLotsByProduct(ctx, product.ID)
	if len(lots) != 1 || lots[0].QtyRemaining != 2 {
		t.Fatalf("el stock no debía cambiar tras el rechazo: %+v", lots)
	}
}

func insertTestLot(t *testing.T, svc *service.Service, productID, code string, expires time.Time) string {
	t.Helper()
	id := domain.NewID("lot")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := svc.Store().DB().ExecContext(context.Background(), `
		INSERT INTO lots (id, product_id, lot_code, expires_at, received_at, qty_received,
			qty_remaining, sterilization_cycle, status, created_at)
		VALUES (?, ?, ?, ?, ?, 0, 0, '', 'disponible', ?)`,
		id, productID, code, expires.Format(time.RFC3339Nano), now, now); err != nil {
		t.Fatalf("insertar lote: %v", err)
	}
	return id
}
