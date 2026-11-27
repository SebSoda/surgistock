package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"surgistock/internal/service"
	"surgistock/internal/store"
)

// legacyExport representa la estructura exportada por el localStorage del React original.
type legacyExport struct {
	Products []struct {
		ID                    string   `json:"id"`
		SKU                   string   `json:"sku"`
		Name                  string   `json:"name"`
		Category              string   `json:"category"`
		Subcategory           string   `json:"subcategory"`
		Notes                 string   `json:"notes"`
		PriceUSD              *float64 `json:"priceUSD"`
		CostUSD               *float64 `json:"costUSD"`
		Stock                 int      `json:"stock"`
		MinStock              int      `json:"minStock"`
		ReorderPoint          int      `json:"reorderPoint"`
		TrackLots             bool     `json:"trackLots"`
		RequiresSterilization bool     `json:"requiresSterilization"`
		CompatibleIDs         []string `json:"compatibleIDs"`
		CreatedAt             string   `json:"createdAt"`
	} `json:"products"`
	Categories []struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		ParentID *string  `json:"parentId"`
		Children []string `json:"children"`
	} `json:"categories"`
}

func main() {
	dbPath := flag.String("db", "data/surgistock.db", "Ruta de la base de datos SQLite")
	jsonPath := flag.String("file", "legacy-export.json", "Ruta al archivo JSON exportado del React")
	flag.Parse()

	if _, err := os.Stat(*jsonPath); err != nil {
		log.Fatalf("No se encuentra el archivo JSON legacy en %q: %v", *jsonPath, err)
	}

	raw, err := os.ReadFile(*jsonPath)
	if err != nil {
		log.Fatalf("Error leyendo JSON legacy: %v", err)
	}

	var data legacyExport
	if err := json.Unmarshal(raw, &data); err != nil {
		log.Fatalf("Error parseando JSON legacy: %v", err)
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("Error abriendo SQLite: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		log.Fatalf("Error en migraciones: %v", err)
	}

	svc := service.New(st)

	log.Printf("Iniciando importación: %d productos, %d categorías en JSON...", len(data.Products), len(data.Categories))

	// Mapa para traducir IDs antiguos de categoría a nuevos IDs generados
	catMap := map[string]string{}

	// Primero crear categorías principales (sin parent)
	for _, c := range data.Categories {
		if c.ParentID == nil || *c.ParentID == "" {
			cat, err := svc.CreateCategory(ctx, c.Name, "")
			if err != nil {
				log.Printf("Aviso: categoría principal %q ya existe o error: %v", c.Name, err)
				// Buscar ID existente
				if existing, err := st.ListCategories(ctx); err == nil {
					for _, ex := range existing {
						if ex.Name == c.Name && ex.ParentID == nil {
							catMap[c.ID] = ex.ID
						}
					}
				}
				continue
			}
			catMap[c.ID] = cat.ID
		}
	}

	// Luego subcategorías
	for _, c := range data.Categories {
		if c.ParentID != nil && *c.ParentID != "" {
			parentNewID := catMap[*c.ParentID]
			cat, err := svc.CreateCategory(ctx, c.Name, parentNewID)
			if err != nil {
				log.Printf("Aviso: subcategoría %q ya existe o error: %v", c.Name, err)
				if existing, err := st.ListCategories(ctx); err == nil {
					for _, ex := range existing {
						if ex.Name == c.Name && ex.ParentID != nil && *ex.ParentID == parentNewID {
							catMap[c.ID] = ex.ID
						}
					}
				}
				continue
			}
			catMap[c.ID] = cat.ID
		}
	}

	// Mapeo de ID antiguo de producto a nuevo ID y SKU
	productMap := map[string]struct{ id, sku string }{}

	for _, p := range data.Products {
		newCatID := catMap[p.Category]
		if newCatID == "" {
			// Si no venía en el mapeo de categorías, buscar por nombre o usar una por defecto
			categories, _ := st.ListCategories(ctx)
			if len(categories) > 0 {
				newCatID = categories[0].ID
			}
		}

		var priceCents *int64
		if p.PriceUSD != nil {
			c := int64(*p.PriceUSD*100 + 0.5)
			priceCents = &c
		}
		var costCents *int64
		if p.CostUSD != nil {
			c := int64(*p.CostUSD*100 + 0.5)
			costCents = &c
		}

		created, err := svc.CreateProduct(ctx, service.CreateProductInput{
			Name:                  p.Name,
			SKU:                   p.SKU,
			CategoryID:            newCatID,
			Notes:                 p.Notes,
			PriceUSDCents:         priceCents,
			CostUSDCents:          costCents,
			Stock:                 p.Stock,
			MinStock:              p.MinStock,
			ReorderPoint:          p.ReorderPoint,
			TrackLots:             p.TrackLots,
			RequiresSterilization: p.RequiresSterilization,
		})
		if err != nil {
			log.Printf("Aviso importando producto %q (%s): %v", p.Name, p.SKU, err)
			// Intentar buscar por SKU si ya existía
			if existing, err := st.GetProductBySKU(ctx, p.SKU); err == nil {
				productMap[p.ID] = struct{ id, sku string }{existing.ID, existing.SKU}
			}
			continue
		}
		productMap[p.ID] = struct{ id, sku string }{created.ID, created.SKU}
	}

	// Segunda pasada para compatibilidades
	for _, p := range data.Products {
		sourceMapped, ok := productMap[p.ID]
		if !ok {
			continue
		}
		for _, oldCompatID := range p.CompatibleIDs {
			targetMapped, ok := productMap[oldCompatID]
			if !ok {
				continue
			}
			_ = svc.AddCompatible(ctx, sourceMapped.id, targetMapped.id)
		}
	}

	fmt.Println("¡Importación desde legacy completada con éxito!")
}
