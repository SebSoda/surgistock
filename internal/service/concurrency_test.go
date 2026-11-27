package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

// Dos salidas simultáneas del último ítem: exactamente una debe ganar.
func TestConcurrentStockOutLastUnit(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	cat, err := svc.CreateCategory(ctx, "General", "")
	if err != nil {
		t.Fatalf("categoría: %v", err)
	}
	product, err := svc.CreateProduct(ctx, service.CreateProductInput{
		Name: "Ítem único", CategoryID: cat.ID, Stock: 1,
	})
	if err != nil {
		t.Fatalf("producto: %v", err)
	}

	const workers = 4
	results := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.AdjustStock(ctx, product.ID, domain.MovementOut, 1, "concurrencia", "", nil)
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	success, insufficient := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, domain.ErrInsufficientStock):
			insufficient++
		default:
			t.Fatalf("error inesperado: %v", err)
		}
	}
	if success != 1 {
		t.Fatalf("salidas exitosas = %d, esperado 1", success)
	}
	if insufficient != workers-1 {
		t.Fatalf("rechazos por stock = %d, esperado %d", insufficient, workers-1)
	}
}
