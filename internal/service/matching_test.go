package service_test

import (
	"context"
	"strings"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

func TestNormalizeMatchText(t *testing.T) {
	cases := map[string]string{
		"  Guantes  ESTÉRILES talla 7 ": "guantes esteriles talla 7",
		"Sutura seda 2-0 (caja x12)":    "sutura seda 2 0 caja x12",
		"Aguja #18G":                    "aguja 18g",
	}
	for input, want := range cases {
		if got := service.NormalizeMatchText(input); got != want {
			t.Errorf("NormalizeMatchText(%q) = %q, esperado %q", input, got, want)
		}
	}
}

func TestMatchReceiptItemsByNameAndSKU(t *testing.T) {
	ctx := context.Background()
	svc := setupTestDB(t)

	cat, _ := svc.CreateCategory(ctx, "Insumos", "")
	gloves, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Guantes estériles talla 7", CategoryID: cat.ID, Stock: 4,
	})
	if err != nil {
		t.Fatalf("crear producto: %v", err)
	}
	suture, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Sutura seda 2-0", CategoryID: cat.ID, Stock: 2,
	})
	if err != nil {
		t.Fatalf("crear producto: %v", err)
	}

	imp := domain.ReceiptImport{Vendor: "Distribuidora Quirúrgica"}
	items := []domain.ReceiptImportItem{
		{ID: "ritm_1", Name: "GUANTES ESTERILES TALLA 7"},          // nombre idéntico normalizado
		{ID: "ritm_2", ItemCode: suture.SKU},                       // SKU en el código de factura
		{ID: "ritm_3", Name: "Guantes de látex sin polvo talla M"}, // sin coincidencia
		{ID: "ritm_4", Name: "Sutura seda 2 0"},                    // equivalente por tokens
	}

	matched, err := svc.MatchReceiptItems(ctx, imp, items)
	if err != nil {
		t.Fatalf("detectar coincidencias: %v", err)
	}

	if matched[0].Match == nil || matched[0].Match.ProductID != gloves.ID {
		t.Errorf("el nombre idéntico debía coincidir con los guantes: %+v", matched[0].Match)
	}
	if matched[0].Match != nil && matched[0].Match.Score < 90 {
		t.Errorf("una coincidencia por nombre debía puntuar ≥ 90, obtuvo %d", matched[0].Match.Score)
	}
	if matched[1].Match == nil || matched[1].Match.ProductID != suture.ID {
		t.Errorf("el SKU del catálogo debía coincidir por código de factura: %+v", matched[1].Match)
	}
	if matched[1].Match != nil && matched[1].Match.Score < 95 {
		t.Errorf("una coincidencia por SKU debía puntuar ≥ 95, obtuvo %d", matched[1].Match.Score)
	}
	if matched[2].Match != nil {
		t.Errorf("un producto distinto no debía marcarse como ya registrado: %+v", matched[2].Match)
	}
	if matched[3].Match == nil || matched[3].Match.ProductID != suture.ID {
		t.Errorf("el nombre equivalente debía coincidir con la sutura: %+v", matched[3].Match)
	}
	if len(matched[0].Candidates) == 0 {
		t.Error("las coincidencias debían exponer candidatos para elegir en la UI")
	}
	if !matched[0].LinksExisting() {
		t.Error("una coincidencia automática debía proponer vincular el producto")
	}
	if matched[0].SelectedLinkProductID() != gloves.ID {
		t.Errorf("el producto preseleccionado debía ser %q, obtuvo %q",
			gloves.ID, matched[0].SelectedLinkProductID())
	}
}

func TestMatchReceiptItemsRespectsManualChoice(t *testing.T) {
	ctx := context.Background()
	svc := setupTestDB(t)
	cat, _ := svc.CreateCategory(ctx, "General", "")
	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Guantes estériles talla 7", CategoryID: cat.ID, Stock: 1,
	})
	if err != nil {
		t.Fatalf("crear producto: %v", err)
	}
	imp := domain.ReceiptImport{Vendor: "Distribuidora Quirúrgica"}
	items := []domain.ReceiptImportItem{{ID: "ritm_1", Name: "Guantes estériles talla 7"}}
	matched, err := svc.MatchReceiptItems(ctx, imp, items)
	if err != nil {
		t.Fatalf("detectar coincidencias: %v", err)
	}

	// Al elegir "crear nuevo", deja de vincularse aunque exista coincidencia.
	matched[0].LinkAction = "new"
	if matched[0].LinksExisting() {
		t.Error("con link_action=new el ítem no debía vincularse")
	}
	if matched[0].SelectedLinkProductID() != "" {
		t.Error("con link_action=new no debía preseleccionarse un producto existente")
	}

	// Una coincidencia con puntuación baja no basta para vincular.
	matched[0].LinkAction = ""
	low := domain.ProductMatch{ProductID: product.ID, Score: domain.MatchThreshold - 1}
	matched[0].Match = &low
	if matched[0].LinksExisting() {
		t.Error("una coincidencia por debajo del umbral no debía vincularse automáticamente")
	}
}

func TestSupplierScoringReforcesCodeMatch(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: reviewReceiptJSON})

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("crear importación: %v", err)
	}

	// Crear los productos desde la factura registra el código de proveedor.
	if _, err := svc.ConfirmReceiptImport(ctx, imp.ID, nil); err != nil {
		t.Fatalf("confirmar: %v", err)
	}
	created, _ := svc.ListReceiptItems(ctx, imp.ID)
	var glovesID string
	for _, it := range created {
		if strings.Contains(it.Name, "Guantes") {
			glovesID = it.ProductIDValue()
		}
	}
	if glovesID == "" {
		t.Fatal("no se creó el producto de guantes")
	}

	// Una segunda factura del mismo proveedor con el mismo código de ítem
	// debe detectar el producto aunque el nombre haya cambiado.
	imp2 := domain.ReceiptImport{Vendor: "Distribuidora Quirúrgica"}
	found, err := svc.MatchReceiptItems(ctx, imp2, []domain.ReceiptImportItem{
		{ID: "ritm_x", Name: "Guante quirúrgico desechable", ItemCode: "gx-700"},
	})
	if err != nil {
		t.Fatalf("detectar coincidencias: %v", err)
	}
	if found[0].Match == nil || found[0].Match.ProductID != glovesID {
		t.Errorf("el código de proveedor debía reconocer el producto: %+v", found[0].Match)
	}
	if found[0].Match != nil && found[0].Match.Score != 100 {
		t.Errorf("con proveedor coincidente la puntuación debía ser 100, obtuvo %d", found[0].Match.Score)
	}
}
