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
		SELECT ps.product_id, ps.supplier_id, su.name, ps.supplier_ref,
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
			&ref.Ref, &price); err != nil {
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
