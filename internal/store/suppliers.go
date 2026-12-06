package store

import (
	"context"
	"database/sql"
	"fmt"

	"surgistock/internal/domain"
)

// ListProductSupplierRefs devuelve los vínculos producto ↔ proveedor activos,
// usados por el detector de duplicados de la importación de recibos.
func (s *Store) ListProductSupplierRefs(ctx context.Context) ([]domain.ProductSupplierRef, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ps.product_id, ps.supplier_id, su.name, p.sku, p.name, ps.supplier_ref,
		       ps.last_unit_price_usd_cents
		FROM product_suppliers ps
		JOIN suppliers su ON su.id = ps.supplier_id
		JOIN products p ON p.id = ps.product_id
		WHERE p.deleted_at IS NULL AND p.is_active = 1
		ORDER BY ps.supplier_ref COLLATE NOCASE ASC`)
	if err != nil {
		return nil, fmt.Errorf("listar códigos de proveedor: %w", err)
	}
	defer rows.Close()

	var out []domain.ProductSupplierRef
	for rows.Next() {
		var (
			ref   domain.ProductSupplierRef
			price sql.NullInt64
		)
		if err := rows.Scan(&ref.ProductID, &ref.SupplierID, &ref.SupplierName,
			&ref.ProductSKU, &ref.ProductName, &ref.Ref, &price); err != nil {
			return nil, err
		}
		if price.Valid {
			v := price.Int64
			ref.PriceUSDCents = &v
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// ListSuppliers devuelve el directorio con los conteos de facturas y productos.
func (s *Store) ListSuppliers(ctx context.Context) ([]domain.SupplierSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.id, s.name, s.tax_id, s.contact, s.created_at,
		       (SELECT COUNT(*) FROM receipt_imports r WHERE r.supplier_id = s.id),
		       (SELECT COUNT(*) FROM product_suppliers ps WHERE ps.supplier_id = s.id),
		       (SELECT MAX(r.created_at) FROM receipt_imports r WHERE r.supplier_id = s.id)
		FROM suppliers s
		ORDER BY s.name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, fmt.Errorf("listar proveedores: %w", err)
	}
	defer rows.Close()

	var out []domain.SupplierSummary
	for rows.Next() {
		var (
			item        domain.SupplierSummary
			created     string
			lastInvoice sql.NullString
		)
		if err := rows.Scan(&item.ID, &item.Name, &item.TaxID, &item.Contact, &created,
			&item.InvoiceCount, &item.ProductCount, &lastInvoice); err != nil {
			return nil, err
		}
		item.CreatedAt = parseTime(created)
		if lastInvoice.Valid && lastInvoice.String != "" {
			t := parseTime(lastInvoice.String)
			if !t.IsZero() {
				item.LastInvoiceAt = &t
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetSupplier carga un proveedor por ID.
func (s *Store) GetSupplier(ctx context.Context, id string) (domain.Supplier, error) {
	var (
		sup     domain.Supplier
		created string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, tax_id, contact, created_at
		FROM suppliers WHERE id = ?`, id).
		Scan(&sup.ID, &sup.Name, &sup.TaxID, &sup.Contact, &created)
	if err != nil {
		if err == sql.ErrNoRows {
			return domain.Supplier{}, ErrNotFound
		}
		return domain.Supplier{}, fmt.Errorf("cargar proveedor: %w", err)
	}
	sup.CreatedAt = parseTime(created)
	return sup, nil
}

// SupplierByName busca un proveedor sin distinguir mayúsculas.
func (s *Store) SupplierByName(ctx context.Context, name string) (domain.Supplier, error) {
	var (
		sup     domain.Supplier
		created string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, tax_id, contact, created_at
		FROM suppliers WHERE name = ? COLLATE NOCASE`, name).
		Scan(&sup.ID, &sup.Name, &sup.TaxID, &sup.Contact, &created)
	if err != nil {
		if err == sql.ErrNoRows {
			return domain.Supplier{}, ErrNotFound
		}
		return domain.Supplier{}, fmt.Errorf("buscar proveedor: %w", err)
	}
	sup.CreatedAt = parseTime(created)
	return sup, nil
}

// CreateSupplier inserta un proveedor del directorio.
func (s *Store) CreateSupplier(ctx context.Context, sup domain.Supplier) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO suppliers (id, name, contact, tax_id, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		sup.ID, sup.Name, sup.Contact, sup.TaxID, formatTime(sup.CreatedAt))
	if err != nil {
		return fmt.Errorf("crear proveedor: %w", err)
	}
	return nil
}

// UpdateSupplier actualiza los datos editables del proveedor.
func (s *Store) UpdateSupplier(ctx context.Context, sup domain.Supplier) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE suppliers SET name = ?, contact = ?, tax_id = ? WHERE id = ?`,
		sup.Name, sup.Contact, sup.TaxID, sup.ID)
	if err != nil {
		return fmt.Errorf("actualizar proveedor: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListSupplierProducts devuelve los productos comprados a un proveedor.
func (s *Store) ListSupplierProducts(ctx context.Context, supplierID string) ([]domain.SupplierProduct, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.sku, p.name, COALESCE(c.name, ''), ps.supplier_ref,
		       ps.last_unit_price_usd_cents, ps.last_purchase_at,
		       COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0),
		       (SELECT COUNT(DISTINCT r.id)
		          FROM receipt_import_items ri
		          JOIN receipt_imports r ON r.id = ri.import_id
		         WHERE r.supplier_id = ps.supplier_id AND ri.product_id = p.id)
		FROM product_suppliers ps
		JOIN products p ON p.id = ps.product_id
		LEFT JOIN categories c ON c.id = p.category_id
		WHERE ps.supplier_id = ? AND p.deleted_at IS NULL AND p.is_active = 1
		ORDER BY p.name COLLATE NOCASE ASC`, supplierID)
	if err != nil {
		return nil, fmt.Errorf("listar productos del proveedor: %w", err)
	}
	defer rows.Close()

	var out []domain.SupplierProduct
	for rows.Next() {
		var (
			item      domain.SupplierProduct
			price     sql.NullInt64
			purchased sql.NullString
		)
		if err := rows.Scan(&item.ProductID, &item.SKU, &item.Name, &item.CategoryName,
			&item.SupplierRef, &price, &purchased, &item.Stock, &item.InvoiceCount); err != nil {
			return nil, err
		}
		if price.Valid {
			v := price.Int64
			item.LastPriceUSDCents = &v
		}
		if purchased.Valid && purchased.String != "" {
			t := parseTime(purchased.String)
			if !t.IsZero() {
				item.LastPurchaseAt = &t
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
