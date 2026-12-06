package web_test

import (
	"context"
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
