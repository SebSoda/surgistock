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
