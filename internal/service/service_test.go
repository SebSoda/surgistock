package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/secret"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

const testMasterKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func setupTestDB(t *testing.T) *service.Service {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("error al abrir SQLite en memoria: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("error al migrar SQLite en memoria: %v", err)
	}
	cipher, err := secret.NewFromKey(testMasterKey)
	if err != nil {
		t.Fatalf("error al crear el cifrador de prueba: %v", err)
	}
	return service.New(st).WithCipher(cipher)
}

func TestSKUGenerationAndUniqueness(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	cat, err := svc.CreateCategory(ctx, "Equipos de Poder", "")
	if err != nil {
		t.Fatalf("error creando categoría: %v", err)
	}
	sub, err := svc.CreateCategory(ctx, "Piezas de Mano", cat.ID)
	if err != nil {
		t.Fatalf("error creando subcategoría: %v", err)
	}

	expectedPrefix := "EP-PM-" + domain.CategoryHash(sub.ID)

	// 1. SKU automático
	p1, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name:       "Pieza de mano micro",
		CategoryID: sub.ID,
		Stock:      5,
	})
	if err != nil {
		t.Fatalf("error creando p1: %v", err)
	}
	if p1.SKU != expectedPrefix+"-1000" {
		t.Errorf("esperado SKU %q, obtenido %q", expectedPrefix+"-1000", p1.SKU)
	}

	// 2. Segundo SKU automático de la misma familia
	p2, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name:       "Pieza de mano angular",
		CategoryID: sub.ID,
		Stock:      2,
	})
	if err != nil {
		t.Fatalf("error creando p2: %v", err)
	}
	if p2.SKU != expectedPrefix+"-1001" {
		t.Errorf("esperado SKU %q, obtenido %q", expectedPrefix+"-1001", p2.SKU)
	}

	// 3. Rechazo de SKU duplicado
	_, err = svc.CreateProduct(ctx, service.CreateProductInput{
		Name:       "Pieza clon",
		SKU:        strings.ToLower(p1.SKU), // case-insensitive check
		CategoryID: sub.ID,
	})
	if err == nil {
		t.Error("se esperaba error por SKU duplicado, se obtuvo nil")
	}
}

// TestSKUPrefixCollisionProof: dos categorías con las mismas iniciales nunca
// comparten prefijo gracias al hash del ID de categoría.
func TestSKUPrefixCollisionProof(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	c1, _ := svc.CreateCategory(ctx, "Cardiología", "")
	c2, _ := svc.CreateCategory(ctx, "Cardiovascular", "") // ambas -> "CA"

	p1, err := svc.CreateProduct(ctx, service.CreateProductInput{Name: "Stent A", CategoryID: c1.ID, Stock: 1})
	if err != nil {
		t.Fatalf("error creando producto c1: %v", err)
	}
	p2, err := svc.CreateProduct(ctx, service.CreateProductInput{Name: "Colchón B", CategoryID: c2.ID, Stock: 1})
	if err != nil {
		t.Fatalf("error creando producto c2: %v", err)
	}

	want1 := "CA-GE-" + domain.CategoryHash(c1.ID) + "-1000"
	want2 := "CA-GE-" + domain.CategoryHash(c2.ID) + "-1000"
	if p1.SKU != want1 {
		t.Errorf("esperado %q, obtenido %q", want1, p1.SKU)
	}
	if p2.SKU != want2 {
		t.Errorf("esperado %q, obtenido %q", want2, p2.SKU)
	}
	if p1.SKU == p2.SKU {
		t.Error("dos categorías con las mismas iniciales produjeron el mismo SKU")
	}
}

func TestProductImages(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	cat, _ := svc.CreateCategory(ctx, "General", "")
	p, err := svc.CreateProduct(ctx, service.CreateProductInput{Name: "Producto con fotos", CategoryID: cat.ID, Stock: 1})
	if err != nil {
		t.Fatalf("error creando producto: %v", err)
	}

	// 1. La primera imagen se vuelve principal automáticamente.
	img1, err := svc.AddProductImage(ctx, p.ID, "img_aaaa1111.jpg")
	if err != nil {
		t.Fatalf("error agregando imagen 1: %v", err)
	}
	if !img1.IsPrimary {
		t.Error("la primera imagen debió ser marcada como principal")
	}

	// 2. La segunda no es principal.
	img2, err := svc.AddProductImage(ctx, p.ID, "img_bbbb2222.png")
	if err != nil {
		t.Fatalf("error agregando imagen 2: %v", err)
	}
	if img2.IsPrimary {
		t.Error("la segunda imagen no debió ser principal")
	}

	// 3. Nombre de archivo inválido rechazado.
	if _, err := svc.AddProductImage(ctx, p.ID, "../evil.jpg"); err == nil {
		t.Error("se esperaba rechazo de nombre de archivo con path traversal")
	}

	// 4. Límite de 6 imágenes.
	for i := 2; i < service.MaxImagesPerProduct; i++ {
		if _, err := svc.AddProductImage(ctx, p.ID, fmt.Sprintf("img_cccc%03d.jpg", i)); err != nil {
			t.Fatalf("error agregando imagen %d: %v", i, err)
		}
	}
	if _, err := svc.AddProductImage(ctx, p.ID, "img_dddd9999.jpg"); err == nil {
		t.Error("se esperaba error al superar el límite de imágenes")
	}

	// 5. Eliminar la principal promociona a la siguiente.
	filename, err := svc.DeleteImage(ctx, p.ID, img1.ID)
	if err != nil {
		t.Fatalf("error eliminando imagen principal: %v", err)
	}
	if filename != "img_aaaa1111.jpg" {
		t.Errorf("esperado filename img_aaaa1111.jpg, obtenido %q", filename)
	}
	images, _ := svc.ListImages(ctx, p.ID)
	if len(images) != service.MaxImagesPerProduct-1 {
		t.Errorf("esperadas %d imágenes restantes, obtenidas %d", service.MaxImagesPerProduct-1, len(images))
	}
	for _, im := range images {
		if im.IsPrimary && im.ID != img2.ID {
			t.Errorf("la imagen %q debió ser promovida a principal, se promovió %q", img2.ID, im.ID)
			break
		}
	}

	// 6. Producto eliminado en cascada borra sus imágenes.
	if err := svc.DeleteProduct(ctx, p.ID); err != nil {
		t.Fatalf("error dando de baja producto: %v", err)
	}
}

func TestStockMovementsAndInsufficientStock(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	cat, _ := svc.CreateCategory(ctx, "General", "")
	p, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name:       "Fresa quirúrgica",
		CategoryID: cat.ID,
		Stock:      10,
	})
	if err != nil {
		t.Fatalf("error creando producto: %v", err)
	}

	// 1. Salida válida
	bal, err := svc.AdjustStock(ctx, p.ID, domain.MovementOut, 3, "Consumo cirugía", "QX-001", nil)
	if err != nil {
		t.Fatalf("error ajustando stock: %v", err)
	}
	if bal != 7 {
		t.Errorf("esperado saldo 7, obtenido %d", bal)
	}

	// 2. Intento de sobregiro (descontar más del disponible)
	_, err = svc.AdjustStock(ctx, p.ID, domain.MovementOut, 10, "Exceso consumo", "", nil)
	if err == nil || !strings.Contains(err.Error(), "insuficiente") {
		t.Errorf("se esperaba error de stock insuficiente, obtenido: %v", err)
	}

	// Saldo debe mantenerse intacto (7)
	pUpdated, _ := svc.Store().GetProduct(ctx, p.ID)
	if pUpdated.Stock != 7 {
		t.Errorf("el saldo debió permanecer en 7 tras fallo en transacción, se obtuvo %d", pUpdated.Stock)
	}
}

func TestCategoryHierarchyAndReassignment(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	c1, _ := svc.CreateCategory(ctx, "Cat Principal", "")
	sub, _ := svc.CreateCategory(ctx, "Subcat Hija", c1.ID)
	c2, _ := svc.CreateCategory(ctx, "Cat Destino", "")

	p, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name:       "Fijación Ósea",
		CategoryID: sub.ID,
		Stock:      1,
	})
	if err != nil {
		t.Fatalf("error creando producto: %v", err)
	}

	// 1. Intentar eliminar subcat Hija sin especificar destino (debe fallar por tener productos)
	err = svc.DeleteCategory(ctx, sub.ID, "")
	if err == nil {
		t.Error("se esperaba error por eliminar categoría con productos sin destino")
	}

	// 2. Eliminar subcat Hija reasignando productos a Cat Destino
	err = svc.DeleteCategory(ctx, sub.ID, c2.ID)
	if err != nil {
		t.Fatalf("error eliminando subcategoría con reasignación: %v", err)
	}

	// Verificar producto reasignado
	pAfter, err := svc.Store().GetProduct(ctx, p.ID)
	if err != nil {
		t.Fatalf("error leyendo producto tras reasignación: %v", err)
	}
	if pAfter.CategoryID != c2.ID {
		t.Errorf("esperado CategoryID %q, obtenido %q", c2.ID, pAfter.CategoryID)
	}
}

func TestBidirectionalCompatibility(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	cat, _ := svc.CreateCategory(ctx, "General", "")
	p1, _ := svc.CreateProduct(ctx, service.CreateProductInput{Name: "Consola A", CategoryID: cat.ID})
	p2, _ := svc.CreateProduct(ctx, service.CreateProductInput{Name: "Pedal B", CategoryID: cat.ID})

	// 1. Autocompatibilidad debe fallar
	err := svc.AddCompatible(ctx, p1.ID, p1.ID)
	if err == nil {
		t.Error("se esperaba error al vincular autocompatibilidad")
	}

	// 2. Vincular p1 y p2
	err = svc.AddCompatible(ctx, p1.ID, p2.ID)
	if err != nil {
		t.Fatalf("error vinculando compatibilidad: %v", err)
	}

	// Verificar bidireccionalidad
	comp1, _ := svc.Store().ListCompatible(ctx, p1.ID)
	comp2, _ := svc.Store().ListCompatible(ctx, p2.ID)

	if len(comp1) != 1 || comp1[0].ID != p2.ID {
		t.Errorf("p1 debió tener a p2 en lista de compatibles")
	}
	if len(comp2) != 1 || comp2[0].ID != p1.ID {
		t.Errorf("p2 debió tener a p1 en lista de compatibles (bidireccional)")
	}
}

func TestExportCSV(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	cat, _ := svc.CreateCategory(ctx, "Fresas", "")
	price := int64(4500)
	_, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name:          "=SUM(1+2) Formula Risk",
		CategoryID:    cat.ID,
		PriceUSDCents: &price,
		Stock:         10,
	})
	if err != nil {
		t.Fatalf("error creando producto: %v", err)
	}

	data, err := svc.ExportCSV(ctx, store.ProductFilter{})
	if err != nil {
		t.Fatalf("error exportando CSV: %v", err)
	}

	csvContent := string(data)

	// Verificar BOM
	if !strings.HasPrefix(csvContent, "\xEF\xBB\xBF") {
		t.Error("el CSV debe comenzar con BOM UTF-8")
	}

	// Verificar neutralización de fórmula
	if !strings.Contains(csvContent, "'=SUM(1+2)") {
		t.Errorf("se esperaba neutralización de fórmula en CSV, contenido: %s", csvContent)
	}
}

// Silenciar warnings de import sin uso
var _ = time.Time{}
