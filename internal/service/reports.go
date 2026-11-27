package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"surgistock/internal/store"
)

// ExportCSV genera el reporte de inventario en CSV (UTF-8 con BOM).
// Escapa correctamente comas, comillas y saltos de línea mediante encoding/csv
// y neutraliza fórmulas para evitar inyección en hojas de cálculo.
func (s *Service) ExportCSV(ctx context.Context, filter store.ProductFilter) ([]byte, error) {
	cfg, err := s.st.Settings(ctx)
	if err != nil {
		return nil, err
	}
	products, err := s.st.ListProducts(ctx, filter)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.UseCRLF = true

	headers := []string{
		"SKU", "Nombre", "Categoría", "Subcategoría", "Stock",
		"Precio USD", "Precio Local (" + cfg.CurrencySymbol + ")", "Estado Venta",
		"Compatibilidad SKUs", "Notas Técnicas", "Stock Mínimo", "Punto de Reorden",
		"Requiere Esterilización", "Fecha de Alta",
	}
	if err := w.Write(headers); err != nil {
		return nil, err
	}

	for _, p := range products {
		compatibles, err := s.st.ListCompatible(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		skus := make([]string, 0, len(compatibles))
		for _, c := range compatibles {
			skus = append(skus, c.SKU)
		}

		price := "No especificado"
		local := "N/A"
		status := "No disponible para venta"
		if p.ForSale() {
			usd := float64(*p.PriceUSDCents) / 100
			price = strconv.FormatFloat(usd, 'f', 2, 64)
			local = strconv.FormatFloat(usd*cfg.USDExchangeRate, 'f', 2, 64)
			status = "Disponible para venta"
		}
		subcategory := p.CategoryName
		if p.ParentCategoryName != "" {
			subcategory = p.CategoryName
		}
		category := p.ParentCategoryName
		if category == "" {
			category = p.CategoryName
			subcategory = ""
		}
		row := []string{
			p.SKU,
			p.Name,
			category,
			subcategory,
			strconv.Itoa(p.Stock),
			price,
			local,
			status,
			strings.Join(skus, "; "),
			p.Notes,
			strconv.Itoa(p.MinStock),
			strconv.Itoa(p.ReorderPoint),
			boolLabel(p.RequiresSterilization, "Sí", "No"),
			p.CreatedAt.Format("2006-01-02"),
		}
		for i := range row {
			row[i] = sanitizeCSVCell(row[i])
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("serializar CSV: %w", err)
	}
	return buf.Bytes(), nil
}

func sanitizeCSVCell(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	}
	return v
}

func boolLabel(v bool, yes, no string) string {
	if v {
		return yes
	}
	return no
}
