package service_test

import (
	"context"
	"strings"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

const reviewReceiptJSON = `{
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
     "unit_price_usd": null, "line_total_usd": null, "notes": ""}
  ]
}`

func TestReceiptHeaderAndItemsAreEditable(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: reviewReceiptJSON})

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("error creando importación: %v", err)
	}
	if imp.InvoiceNumber != "F-00042" || imp.VendorTaxID != "J-12345678-9" {
		t.Errorf("cabecera extraída incompleta: %+v", imp)
	}
	if imp.TotalUSDCents == nil || *imp.TotalUSDCents != 13600 {
		t.Errorf("total esperado 13600 centavos, obtenido %v", imp.TotalUSDCents)
	}

	items, err := svc.ListReceiptItems(ctx, imp.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("esperados 2 ítems, obtenidos %d (err=%v)", len(items), err)
	}
	if items[0].ItemCode != "GX-700" || items[0].Unit != "caja" {
		t.Errorf("código/unidad no extraídos: %+v", items[0])
	}

	newPrice := int64(1300)
	newLine := int64(2600)
	draft := service.ReceiptDraft{
		Header: service.ReceiptHeaderInput{
			Vendor:           "Distribuidora Quirúrgica C.A.",
			VendorTaxID:      "J-99999999-1",
			VendorContact:    "Nueva dirección",
			InvoiceNumber:    "F-00099",
			ReceiptDate:      "2026-11-12",
			Currency:         "USD",
			SubtotalUSDCents: &newLine,
			TotalUSDCents:    &newLine,
			Notes:            "Corregido a mano",
		},
		Items: []service.ReceiptItemInput{{
			ID:                items[0].ID,
			Name:              "Guantes estériles talla 7.5",
			ItemCode:          "GX-750",
			Quantity:          2,
			Unit:              "par",
			UnitPriceUSDCents: &newPrice,
			LineTotalUSDCents: &newLine,
			Notes:             "Corregido",
		}},
	}
	updated, err := svc.SaveReceiptDraft(ctx, imp.ID, draft)
	if err != nil {
		t.Fatalf("guardar borrador: %v", err)
	}
	if updated.InvoiceNumber != "F-00099" || updated.VendorTaxID != "J-99999999-1" ||
		updated.Notes != "Corregido a mano" || updated.EditedAt == nil {
		t.Errorf("la cabecera editada no se guardó: %+v", updated)
	}
	if updated.ReceiptDate == nil || updated.ReceiptDate.Format("2006-01-02") != "2026-11-12" {
		t.Errorf("fecha editada inesperada: %v", updated.ReceiptDate)
	}

	edited, err := svc.ListReceiptItems(ctx, imp.ID)
	if err != nil {
		t.Fatalf("releer ítems: %v", err)
	}
	if edited[0].Name != "Guantes estériles talla 7.5" || edited[0].Quantity != 2 ||
		edited[0].Unit != "par" || edited[0].ItemCode != "GX-750" {
		t.Errorf("el ítem editado no se guardó: %+v", edited[0])
	}
	if edited[0].LineTotalUSDCents == nil || *edited[0].LineTotalUSDCents != 2600 {
		t.Errorf("total de línea esperado 2600, obtenido %v", edited[0].LineTotalUSDCents)
	}
	// El segundo ítem no venía en el borrador y debe conservarse intacto.
	if edited[1].Name != "Sutura seda 2-0" {
		t.Errorf("el ítem no editado no debía cambiar: %q", edited[1].Name)
	}

	// La cabecera sigue siendo corregible sin tocar los ítems.
	onlyHeader := service.ReceiptHeaderInput{
		Vendor:        "Proveedor final",
		InvoiceNumber: "F-00099",
		Currency:      "USD",
	}
	if _, err := svc.SaveReceiptHeader(ctx, imp.ID, onlyHeader); err != nil {
		t.Fatalf("guardar solo cabecera: %v", err)
	}
	final, _ := svc.GetReceiptImport(ctx, imp.ID)
	if final.Vendor != "Proveedor final" || final.InvoiceNumber != "F-00099" {
		t.Errorf("la cabecera actualizada se perdió: %+v", final)
	}
	untouched, _ := svc.ListReceiptItems(ctx, imp.ID)
	if untouched[0].Name != "Guantes estériles talla 7.5" {
		t.Errorf("guardar la cabecera no debía tocar los ítems: %q", untouched[0].Name)
	}
}

func TestAssignReceiptCategoriesInBulk(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: reviewReceiptJSON})

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("error creando importación: %v", err)
	}
	items, _ := svc.ListReceiptItems(ctx, imp.ID)

	// Categoría existente.
	cat, err := svc.CreateCategory(ctx, "Insumos", "")
	if err != nil {
		t.Fatalf("crear categoría: %v", err)
	}
	label, err := svc.AssignReceiptCategories(ctx, imp.ID, []string{items[0].ID}, cat.ID, "", "")
	if err != nil {
		t.Fatalf("asignar categoría existente: %v", err)
	}
	if label != "Insumos" {
		t.Errorf("etiqueta esperada Insumos, obtenida %q", label)
	}

	// Categoría nueva para el resto.
	label, err = svc.AssignReceiptCategories(ctx, imp.ID, []string{items[1].ID}, "", "Instrumental de corte", "")
	if err != nil {
		t.Fatalf("asignar categoría nueva: %v", err)
	}
	if label != "Instrumental de corte" {
		t.Errorf("etiqueta esperada Instrumental de corte, obtenida %q", label)
	}

	after, _ := svc.ListReceiptItems(ctx, imp.ID)
	if after[0].CategoryName != "Insumos" {
		t.Errorf("categoría del primer ítem esperada Insumos, obtenida %q", after[0].CategoryName)
	}
	if after[1].CategoryName != "Instrumental de corte" {
		t.Errorf("categoría del segundo ítem esperada Instrumental de corte, obtenida %q", after[1].CategoryName)
	}

	// Sin selección es un error de validación legible.
	if _, err := svc.AssignReceiptCategories(ctx, imp.ID, nil, cat.ID, "", ""); err == nil {
		t.Error("se esperaba error al asignar sin productos seleccionados")
	}
}

func TestConfirmReceiptLinksExistingProductAndSupplier(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: reviewReceiptJSON})

	cat, _ := svc.CreateCategory(ctx, "General", "")
	price := int64(1000)
	existing, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name:          "Guantes estériles talla 7",
		CategoryID:    cat.ID,
		Notes:         "Ficha original",
		PriceUSDCents: &price,
		Stock:         5,
	})
	if err != nil {
		t.Fatalf("crear producto existente: %v", err)
	}

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("error creando importación: %v", err)
	}
	items, _ := svc.ListReceiptItems(ctx, imp.ID)

	matched, err := svc.MatchReceiptItems(ctx, imp, items)
	if err != nil {
		t.Fatalf("detectar coincidencias: %v", err)
	}
	if matched[0].Match == nil || matched[0].Match.ProductID != existing.ID {
		t.Fatalf("el primer ítem debía coincidir con el producto existente: %+v", matched[0].Match)
	}
	if matched[0].Match.Score < domain.MatchThreshold {
		t.Errorf("puntuación %d por debajo del umbral %d", matched[0].Match.Score, domain.MatchThreshold)
	}
	if matched[1].Match != nil {
		t.Errorf("el segundo ítem no debía coincidir con nada: %+v", matched[1].Match)
	}

	// El usuario confirma el vínculo y pide actualizar precio y notas.
	updated, err := svc.ConfirmReceiptImport(ctx, imp.ID, map[string]service.ReceiptItemDecision{
		matched[0].ID: {
			LinkAction:     "existing",
			LinkProductID:  existing.ID,
			UpdateExisting: true,
		},
	})
	if err != nil {
		t.Fatalf("confirmar importación: %v", err)
	}
	if updated.Status != "confirmado" {
		t.Fatalf("la importación debía quedar confirmada, estado %q (%s)", updated.Status, updated.ErrorMessage)
	}

	// El stock se sumó al producto existente y no se creó un duplicado.
	product, err := svc.Store().GetProduct(ctx, existing.ID)
	if err != nil {
		t.Fatalf("releer producto: %v", err)
	}
	if product.Stock != 8 {
		t.Errorf("stock esperado 8 (5 + 3), obtenido %d", product.Stock)
	}
	if product.Name != existing.Name || product.SKU != existing.SKU || product.CategoryID != cat.ID {
		t.Error("el vínculo no debe cambiar nombre, SKU ni categoría del producto")
	}
	all, _ := svc.Store().ListProducts(ctx, store.ProductFilter{})
	if len(all) != 2 {
		t.Errorf("solo debía crearse el producto sin coincidencia; hay %d productos", len(all))
	}
	if product.PriceUSDCents != nil && *product.PriceUSDCents != 1000 {
		t.Errorf("el precio de venta no debe cambiar al importar: %v", product.PriceUSDCents)
	}
	if product.CostUSDCents == nil || *product.CostUSDCents != 1250 {
		t.Errorf("el costo debía actualizarse desde el recibo (1250), obtenido %v", product.CostUSDCents)
	}
	if !strings.Contains(product.Notes, "Caja x50") || !strings.Contains(product.Notes, "Ficha original") {
		t.Errorf("las notas debían conservar ambas referencias, obtenidas %q", product.Notes)
	}

	// El ítem queda importado apuntando al producto vinculado.
	final, _ := svc.ListReceiptItems(ctx, imp.ID)
	if final[0].Status != "importado" || final[0].LinkProductIDValue() != existing.ID {
		t.Errorf("el ítem debía quedar importado y vinculado: %+v", final[0])
	}
	if final[0].ProductSKU != existing.SKU {
		t.Errorf("el SKU del producto vinculado debía aparecer en el ítem: %q", final[0].ProductSKU)
	}

	// Se registró el proveedor y su código de factura para futuras facturas.
	refs, err := svc.Store().ListProductSupplierRefs(ctx)
	if err != nil {
		t.Fatalf("listar vínculos de proveedor: %v", err)
	}
	found := false
	for _, ref := range refs {
		if ref.ProductID == existing.ID && ref.Ref == "GX-700" && ref.SupplierName == "Distribuidora Quirúrgica" {
			found = true
			if ref.PriceUSDCents == nil || *ref.PriceUSDCents != 1250 {
				t.Errorf("precio de proveedor esperado 1250, obtenido %v", ref.PriceUSDCents)
			}
		}
	}
	if !found {
		t.Errorf("no se registró el código de proveedor GX-700 para el producto: %+v", refs)
	}

	// El segundo ítem se creó como producto nuevo en la categoría General.
	if final[1].Status != "importado" || final[1].ProductIDValue() == "" {
		t.Errorf("el segundo ítem debía crear producto: %+v", final[1])
	}
	if final[1].CategoryName != "General" {
		t.Errorf("el producto nuevo sin categoría debía ir a General, obtuvo %q", final[1].CategoryName)
	}
}

func TestSaveReceiptDraftDiscardsItems(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: reviewReceiptJSON})
	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("crear importación: %v", err)
	}
	items, _ := svc.ListReceiptItems(ctx, imp.ID)

	// Un ítem descartado no exige nombre/cantidad válidos.
	if _, err := svc.SaveReceiptDraft(ctx, imp.ID, service.ReceiptDraft{
		Header: service.ReceiptHeaderInput{Vendor: "Proveedor", Currency: "USD"},
		Items: []service.ReceiptItemInput{
			{ID: items[1].ID, Discard: true},
		},
	}); err != nil {
		t.Fatalf("guardar con descarte: %v", err)
	}
	after, _ := svc.ListReceiptItems(ctx, imp.ID)
	if after[1].Status != "descartado" {
		t.Errorf("el ítem descartado debía quedar en estado descartado, obtuvo %q", after[1].Status)
	}
	if after[0].Status != "pendiente" {
		t.Errorf("el otro ítem debía seguir pendiente, obtuvo %q", after[0].Status)
	}
}

func TestConfirmReceiptDoesNotTouchExistingProductByDefault(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: validReceiptJSON})

	cat, _ := svc.CreateCategory(ctx, "General", "")
	price := int64(1000)
	existing, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name:          "Guantes estériles talla 7",
		CategoryID:    cat.ID,
		Notes:         "Ficha original",
		PriceUSDCents: &price,
		Stock:         1,
	})
	if err != nil {
		t.Fatalf("crear producto existente: %v", err)
	}
	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("crear importación: %v", err)
	}
	items, _ := svc.ListReceiptItems(ctx, imp.ID)

	if _, err := svc.ConfirmReceiptImport(ctx, imp.ID, map[string]service.ReceiptItemDecision{
		items[0].ID: {LinkAction: "existing", LinkProductID: existing.ID},
	}); err != nil {
		t.Fatalf("confirmar: %v", err)
	}

	product, _ := svc.Store().GetProduct(ctx, existing.ID)
	if product.Stock != 4 {
		t.Errorf("stock esperado 4, obtenido %d", product.Stock)
	}
	if product.PriceUSDCents == nil || *product.PriceUSDCents != price {
		t.Errorf("sin marcar la casilla, el precio no debía cambiar: %v", product.PriceUSDCents)
	}
	if product.Notes != "Ficha original" {
		t.Errorf("sin marcar la casilla, las notas no debían cambiar: %q", product.Notes)
	}
}

func TestDiscardReceiptItemCreatesNothing(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: validReceiptJSON})

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("crear importación: %v", err)
	}
	items, _ := svc.ListReceiptItems(ctx, imp.ID)
	decisions := map[string]service.ReceiptItemDecision{}
	for _, it := range items {
		decisions[it.ID] = service.ReceiptItemDecision{Discard: true}
	}
	done, err := svc.ConfirmReceiptImport(ctx, imp.ID, decisions)
	if err != nil {
		t.Fatalf("confirmar: %v", err)
	}
	if done.Status != "confirmado" {
		t.Errorf("la importación debía cerrarse al descartar todo, estado %q", done.Status)
	}
	products, _ := svc.Store().ListProducts(ctx, store.ProductFilter{})
	if len(products) != 0 {
		t.Errorf("no debía crearse ningún producto, hay %d", len(products))
	}
}
