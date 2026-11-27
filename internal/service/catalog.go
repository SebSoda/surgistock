package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"surgistock/internal/domain"
)

// CreateProductInput payload de alta de producto (precio en centavos de USD).
type CreateProductInput struct {
	Name                  string
	SKU                   string
	CategoryID            string
	NewCategoryName       string
	NewSubcategoryName    string
	Notes                 string
	PriceUSDCents         *int64
	CostUSDCents          *int64
	TaxKind               string
	TaxNote               string
	Stock                 int
	MinStock              int
	ReorderPoint          int
	TrackLots             bool
	RequiresSterilization bool
	CompatibleIDs         []string
	LotCode               string
	LotExpiresAt          *time.Time
	SterilizationCycle    string
}

// UpdateProductInput payload de edición (SKU vacío = conservar el actual).
type UpdateProductInput struct {
	Name                  string
	SKU                   string
	CategoryID            string
	Notes                 string
	PriceUSDCents         *int64
	CostUSDCents          *int64
	TaxKind               string
	TaxNote               string
	MinStock              int
	ReorderPoint          int
	TrackLots             bool
	RequiresSterilization bool
}

// CreateProduct da de alta un producto, su stock inicial, lote y compatibilidad
// dentro de una única transacción.
func (s *Service) CreateProduct(ctx context.Context, in CreateProductInput) (domain.Product, error) {
	in.Name = trimOrEmpty(in.Name)
	in.SKU = normalizeSKU(in.SKU)
	in.Notes = trimOrEmpty(in.Notes)
	in.NewCategoryName = trimOrEmpty(in.NewCategoryName)
	in.NewSubcategoryName = trimOrEmpty(in.NewSubcategoryName)
	in.LotCode = trimOrEmpty(in.LotCode)
	in.SterilizationCycle = trimOrEmpty(in.SterilizationCycle)

	errs := FieldErrors{}
	if in.Name == "" {
		errs["name"] = "El nombre o descripción del producto es obligatorio."
	}
	if in.Stock < 0 {
		errs["stock"] = "El stock inicial no puede ser negativo."
	}
	if in.MinStock < 0 {
		errs["min_stock"] = "El stock mínimo no puede ser negativo."
	}
	if in.ReorderPoint < 0 {
		errs["reorder_point"] = "El punto de reorden no puede ser negativo."
	}
	if in.PriceUSDCents != nil && *in.PriceUSDCents < 0 {
		errs["price"] = "El precio no puede ser negativo."
	}
	if in.TrackLots && in.Stock > 0 && in.LotCode == "" {
		errs["lot_code"] = "Si controlas por lotes, indica el código del lote para el stock inicial."
	}
	if in.CategoryID == "" && in.NewCategoryName == "" {
		errs["category"] = "Selecciona una categoría o escribe una nueva."
	}
	if len(errs) > 0 {
		return domain.Product{}, errs
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.Product{}, err
	}
	defer tx.Rollback()

	categoryID, err := resolveCategoryTx(ctx, tx, in.CategoryID, in.NewCategoryName, in.NewSubcategoryName)
	if err != nil {
		return domain.Product{}, err
	}

	sku := in.SKU
	if sku == "" {
		sku, _, err = nextSKU(ctx, tx, categoryID)
		if err != nil {
			return domain.Product{}, fmt.Errorf("generar SKU: %w", err)
		}
	} else if err := ensureUniqueSKU(ctx, tx, sku, ""); err != nil {
		return domain.Product{}, err
	}

	productID := domain.NewID("prd")
	now := formatTime(nowUTC())
	taxKind, taxNote, err := normalizeTax(in.TaxKind, in.TaxNote)
	if err != nil {
		return domain.Product{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO products (
			id, sku, name, category_id, notes, price_usd_cents, cost_usd_cents,
			tax_kind, tax_note,
			min_stock, reorder_point, track_lots, requires_sterilization,
			is_active, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		productID, sku, in.Name, categoryID, in.Notes, in.PriceUSDCents, in.CostUSDCents,
		taxKind, taxNote,
		in.MinStock, in.ReorderPoint, boolToInt(in.TrackLots), boolToInt(in.RequiresSterilization),
		now, now); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.Product{}, FieldErrors{"sku": "El SKU " + sku + " ya está registrado."}
		}
		return domain.Product{}, fmt.Errorf("insertar producto: %w", err)
	}

	var lotID *string
	if in.LotCode != "" {
		lot := domain.NewID("lot")
		var expires any
		if in.LotExpiresAt != nil {
			expires = formatTime(*in.LotExpiresAt)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO lots (id, product_id, lot_code, expires_at, received_at, qty_received,
			                  qty_remaining, unit_cost_usd_cents, sterilization_cycle, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, 'disponible', ?)`,
			lot, productID, in.LotCode, expires, now, in.Stock, in.CostUSDCents, in.SterilizationCycle, now); err != nil {
			return domain.Product{}, fmt.Errorf("crear lote: %w", err)
		}
		lotID = &lot
	}

	if in.Stock > 0 {
		if _, err := applyMovementTx(ctx, tx, productID, domain.MovementIn, in.Stock,
			"Stock inicial", "Alta de producto", lotID); err != nil {
			return domain.Product{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO stock_levels (product_id, location_id, quantity) VALUES (?, ?, 0)
			ON CONFLICT(product_id, location_id) DO NOTHING`,
			productID, domain.DefaultLocationID); err != nil {
			return domain.Product{}, err
		}
	}

	for _, otherID := range in.CompatibleIDs {
		if otherID == "" || otherID == productID {
			continue
		}
		if _, err := s.productForUpdate(ctx, tx, otherID); err != nil {
			return domain.Product{}, FieldErrors{"compatible_ids": "Uno de los productos compatibles no existe."}
		}
		for _, pair := range [][2]string{{productID, otherID}, {otherID, productID}} {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO compatibility (product_id, compatible_product_id, kind, created_at)
				VALUES (?, ?, 'compatible', ?)
				ON CONFLICT(product_id, compatible_product_id) DO NOTHING`,
				pair[0], pair[1], now); err != nil {
				return domain.Product{}, err
			}
		}
	}

	if err := insertAudit(ctx, tx, "product", productID, "create", nil, map[string]any{
		"sku": sku, "name": in.Name, "category_id": categoryID, "stock": in.Stock,
	}); err != nil {
		return domain.Product{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Product{}, err
	}
	return s.st.GetProduct(ctx, productID)
}

// UpdateProduct actualiza los datos maestros del producto.
func (s *Service) UpdateProduct(ctx context.Context, id string, in UpdateProductInput) (domain.Product, error) {
	before, err := s.st.GetProduct(ctx, id)
	if err != nil {
		return domain.Product{}, err
	}
	in.Name = trimOrEmpty(in.Name)
	in.Notes = trimOrEmpty(in.Notes)
	in.SKU = normalizeSKU(in.SKU)
	in.CategoryID = trimOrEmpty(in.CategoryID)

	errs := FieldErrors{}
	if in.Name == "" {
		errs["name"] = "El nombre es obligatorio."
	}
	if in.MinStock < 0 {
		errs["min_stock"] = "El stock mínimo no puede ser negativo."
	}
	if in.ReorderPoint < 0 {
		errs["reorder_point"] = "El punto de reorden no puede ser negativo."
	}
	if in.PriceUSDCents != nil && *in.PriceUSDCents < 0 {
		errs["price"] = "El precio no puede ser negativo."
	}
	if in.CategoryID == "" {
		errs["category"] = "Selecciona una categoría."
	}
	if len(errs) > 0 {
		return domain.Product{}, errs
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.Product{}, err
	}
	defer tx.Rollback()

	if _, err := s.productForUpdate(ctx, tx, id); err != nil {
		return domain.Product{}, err
	}
	if _, err := getCategoryTx(ctx, tx, in.CategoryID); err != nil {
		return domain.Product{}, FieldErrors{"category": "La categoría seleccionada no existe."}
	}

	sku := in.SKU
	if sku == "" {
		sku = before.SKU
	} else if err := ensureUniqueSKU(ctx, tx, sku, id); err != nil {
		return domain.Product{}, err
	}

	now := formatTime(nowUTC())
	taxKind, taxNote, err := normalizeTax(in.TaxKind, in.TaxNote)
	if err != nil {
		return domain.Product{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE products SET sku = ?, name = ?, category_id = ?, notes = ?,
			price_usd_cents = ?, cost_usd_cents = ?, tax_kind = ?, tax_note = ?,
			min_stock = ?, reorder_point = ?,
			track_lots = ?, requires_sterilization = ?, updated_at = ?
		WHERE id = ?`,
		sku, in.Name, in.CategoryID, in.Notes, in.PriceUSDCents, in.CostUSDCents,
		taxKind, taxNote,
		in.MinStock, in.ReorderPoint, boolToInt(in.TrackLots), boolToInt(in.RequiresSterilization),
		now, id); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.Product{}, FieldErrors{"sku": "El SKU " + sku + " ya está registrado."}
		}
		return domain.Product{}, err
	}
	if err := insertAudit(ctx, tx, "product", id, "update", before, map[string]any{
		"sku": sku, "name": in.Name, "category_id": in.CategoryID,
		"price_usd_cents": in.PriceUSDCents, "cost_usd_cents": in.CostUSDCents,
		"tax_kind": taxKind, "min_stock": in.MinStock,
		"reorder_point": in.ReorderPoint,
	}); err != nil {
		return domain.Product{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Product{}, err
	}
	return s.st.GetProduct(ctx, id)
}

// DeleteProduct aplica baja lógica y limpia vínculos de compatibilidad.
func (s *Service) DeleteProduct(ctx context.Context, id string) error {
	before, err := s.st.GetProduct(ctx, id)
	if err != nil {
		return err
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := formatTime(nowUTC())
	if _, err := tx.ExecContext(ctx,
		`UPDATE products SET is_active = 0, deleted_at = ?, updated_at = ? WHERE id = ?`,
		now, now, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM compatibility WHERE product_id = ? OR compatible_product_id = ?`, id, id); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, "product", id, "delete", before, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// resolveCategoryTx decide la categoría destino, creando nodos si el usuario
// escribió nombres nuevos en el formulario (creación diferida).
func resolveCategoryTx(ctx context.Context, tx *sql.Tx, categoryID, newCategory, newSubcategory string) (string, error) {
	resolved := ""
	if newCategory != "" {
		id, err := findOrCreateCategoryTx(ctx, tx, nil, newCategory)
		if err != nil {
			return "", err
		}
		resolved = id
	} else {
		if _, err := getCategoryTx(ctx, tx, categoryID); err != nil {
			return "", FieldErrors{"category": "La categoría seleccionada no existe."}
		}
		resolved = categoryID
	}
	if newSubcategory != "" {
		parent := resolved
		id, err := findOrCreateCategoryTx(ctx, tx, &parent, newSubcategory)
		if err != nil {
			return "", err
		}
		resolved = id
	}
	return resolved, nil
}

// ensureProductExists valida existencia dentro de una transacción.
func ensureProductExists(ctx context.Context, tx *sql.Tx, id string) error {
	var found string
	err := tx.QueryRowContext(ctx, `SELECT id FROM products WHERE id = ? AND deleted_at IS NULL`, id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

// normalizeTax valida el tratamiento de IVA y normaliza la nota (decreto).
func normalizeTax(kind, note string) (string, string, error) {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		kind = domain.TaxGravado
	}
	if !domain.ValidTaxKind(kind) {
		return "", "", FieldErrors{"tax_kind": "Selecciona un tratamiento de IVA válido."}
	}
	return kind, strings.TrimSpace(note), nil
}
