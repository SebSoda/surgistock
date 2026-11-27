package domain_test

import (
	"testing"

	"surgistock/internal/domain"
)

// TestCategoryHashDistribution evita la regresión que reducía el hash a 36
// valores posibles (000X) y provocaba colisiones frecuentes de SKU.
func TestCategoryHashDistribution(t *testing.T) {
	const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	seen := make(map[string]struct{}, 5000)

	for i := 0; i < 5000; i++ {
		id := domain.NewID("cat")
		h := domain.CategoryHash(id)

		if len(h) != 4 {
			t.Fatalf("hash esperado de 4 caracteres, obtenido %q", h)
		}
		for _, r := range h {
			if !containsRune(digits, r) {
				t.Fatalf("hash con carácter fuera de base36: %q", h)
			}
		}
		if again := domain.CategoryHash(id); again != h {
			t.Fatalf("el hash debe ser determinista: %q != %q", h, again)
		}
		seen[h] = struct{}{}
	}

	// Con 5000 muestras sobre 36^4 valores se esperan ~7 colisiones; un umbral
	// de 4980 detecta con holgura el bug de los 36 valores.
	if len(seen) < 4980 {
		t.Errorf("distribución del hash demasiado pobre: %d valores distintos de 5000", len(seen))
	}
}

func containsRune(s string, target rune) bool {
	for _, r := range s {
		if r == target {
			return true
		}
	}
	return false
}
