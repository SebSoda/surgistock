package service

import (
	"context"
	"fmt"
	"time"
)

// SeedDemo carga el catálogo inicial del bosquejo si la base está vacía.
// Es idempotente: si ya existen categorías, no hace nada.
func (s *Service) SeedDemo(ctx context.Context) error {
	count, err := s.st.CountCategories(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	created := map[string]string{} // nombre de categoría -> ID

	roots := map[string][]string{
		"Equipos de Poder": {"Consolas", "Piezas de Mano", "Aditamentos de Corte"},
		"Fresas y Brocas":  {"Corte Estándar", "Corte Largo", "Diamante"},
		"Esterilización":   {"Cajas Autoclavables"},
	}
	for root, children := range roots {
		rootCat, err := s.CreateCategory(ctx, root, "")
		if err != nil {
			return fmt.Errorf("seed categoría %s: %w", root, err)
		}
		created[root] = rootCat.ID
		for _, child := range children {
			childCat, err := s.CreateCategory(ctx, child, rootCat.ID)
			if err != nil {
				return fmt.Errorf("seed subcategoría %s: %w", child, err)
			}
			created[root+"/"+child] = childCat.ID
		}
	}

	expiry := func(days int) *time.Time {
		t := time.Now().UTC().AddDate(0, 0, days)
		return &t
	}
	cents := func(v int64) *int64 { return &v }

	type seedProduct struct {
		name       string
		category   string
		notes      string
		price      *int64
		stock      int
		trackLots  bool
		sterile    bool
		lotCode    string
		expiration *time.Time
	}

	seeds := []seedProduct{
		{
			name: "Power console", category: "Equipos de Poder/Consolas",
			notes: "Consola principal de poder con pedal multifunción de control dual",
			price: cents(385000), stock: 1,
		},
		{
			name: "Electric handpiece", category: "Equipos de Poder/Piezas de Mano",
			notes: "Pieza de mano micro-quirúrgica de alta velocidad (40.000 RPM)",
			price: cents(142000), stock: 1,
		},
		{
			name: "Cranial drill attachment", category: "Equipos de Poder/Aditamentos de Corte",
			notes: "Aditamento de perforación y craneotomía con tope de seguridad",
			price: cents(89000), stock: 1,
		},
		{
			name: "Cutting burs", category: "Fresas y Brocas/Corte Estándar",
			notes: "FOR BJ3602-B-90",
			price: cents(4500), stock: 1,
		},
		{
			name: "Diamond burs", category: "Fresas y Brocas/Diamante",
			notes: "Fresa de diamante de 3.0mm para desbaste óseo preciso",
			price: nil, stock: 2, trackLots: true,
			lotCode: "DIA-2026-01", expiration: expiry(180),
		},
		{
			name: "Sterilization case", category: "Esterilización/Cajas Autoclavables",
			notes: "Caja perforada para esterilización por vapor con alfombrilla de silicona",
			price: nil, stock: 1, trackLots: true, sterile: true,
			lotCode: "EST-2026-01", expiration: expiry(365),
		},
	}

	ids := map[string]string{} // SKU -> ID
	for _, seed := range seeds {
		categoryID, ok := created[seed.category]
		if !ok {
			return fmt.Errorf("seed: categoría no encontrada %s", seed.category)
		}
		product, err := s.CreateProduct(ctx, CreateProductInput{
			Name:                  seed.name,
			CategoryID:            categoryID,
			Notes:                 seed.notes,
			PriceUSDCents:         seed.price,
			Stock:                 seed.stock,
			MinStock:              1,
			ReorderPoint:          2,
			TrackLots:             seed.trackLots,
			RequiresSterilization: seed.sterile,
			LotCode:               seed.lotCode,
			LotExpiresAt:          seed.expiration,
			SterilizationCycle:    "Ciclo 134°C / 4 min",
		})
		if err != nil {
			return fmt.Errorf("seed producto %s: %w", seed.name, err)
		}
		ids[seed.name] = product.ID
	}

	pairs := [][2]string{
		{"Power console", "Electric handpiece"},
		{"Power console", "Cranial drill attachment"},
		{"Electric handpiece", "Cranial drill attachment"},
		{"Electric handpiece", "Cutting burs"},
		{"Electric handpiece", "Diamond burs"},
		{"Sterilization case", "Power console"},
		{"Sterilization case", "Electric handpiece"},
		{"Sterilization case", "Cranial drill attachment"},
		{"Sterilization case", "Cutting burs"},
		{"Sterilization case", "Diamond burs"},
	}
	for _, pair := range pairs {
		if err := s.AddCompatible(ctx, ids[pair[0]], ids[pair[1]]); err != nil {
			return fmt.Errorf("seed compatibilidad %v: %w", pair, err)
		}
	}
	return nil
}
