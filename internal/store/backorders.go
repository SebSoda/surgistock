package store

import (
	"context"
	"database/sql"
	"errors"

	"surgistock/internal/domain"
)

// ListDocumentBackorders devuelve los bajo pedido de un documento, incluidos
// los ya cumplidos o anulados, para conservar el historial.
func (s *Store) ListDocumentBackorders(ctx context.Context, documentID string) ([]domain.DocumentBackorder, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.id, b.document_id, b.document_line_id, b.product_id,
		       COALESCE(p.sku, ''), COALESCE(p.name, ''),
		       b.quantity, b.fulfilled_quantity, b.expected_at, b.status,
		       b.created_at, b.updated_at
		FROM document_backorders b
		LEFT JOIN products p ON p.id = b.product_id
		WHERE b.document_id = ?
		ORDER BY b.created_at, b.rowid`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.DocumentBackorder
	for rows.Next() {
		var (
			b        domain.DocumentBackorder
			expected sql.NullString
			created  string
			updated  string
		)
		if err := rows.Scan(&b.ID, &b.DocumentID, &b.DocumentLineID, &b.ProductID,
			&b.ProductSKU, &b.ProductName, &b.Quantity, &b.FulfilledQuantity,
			&expected, &b.Status, &created, &updated); err != nil {
			return nil, err
		}
		b.ExpectedAt = nullableTime(expected)
		b.CreatedAt = parseTime(created)
		b.UpdatedAt = parseTime(updated)
		out = append(out, b)
	}
	return out, rows.Err()
}

// ListPendingBackorders devuelve todas las unidades facturadas bajo pedido que
// todavía no se han entregado.
func (s *Store) ListPendingBackorders(ctx context.Context) ([]domain.PendingBackorder, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.id, b.document_id, b.document_line_id, d.internal_number,
		       COALESCE(c.name, ''), b.product_id, COALESCE(p.sku, ''), COALESCE(p.name, ''),
		       b.quantity, b.fulfilled_quantity, b.expected_at, d.operation_date,
		       b.status, b.created_at
		FROM document_backorders b
		JOIN documents d ON d.id = b.document_id
		LEFT JOIN customers c ON c.id = d.customer_id
		LEFT JOIN products p ON p.id = b.product_id
		WHERE b.status = 'pendiente'
		ORDER BY (b.expected_at IS NULL), b.expected_at, b.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.PendingBackorder
	for rows.Next() {
		var (
			b         domain.PendingBackorder
			expected  sql.NullString
			operation sql.NullString
			created   string
		)
		if err := rows.Scan(&b.ID, &b.DocumentID, &b.DocumentLineID, &b.DocumentNumber,
			&b.CustomerName, &b.ProductID, &b.ProductSKU, &b.ProductName,
			&b.Quantity, &b.FulfilledQuantity, &expected, &operation,
			&b.Status, &created); err != nil {
			return nil, err
		}
		b.ExpectedAt = nullableTime(expected)
		b.OperationDate = nullableTime(operation)
		b.CreatedAt = parseTime(created)
		out = append(out, b)
	}
	return out, rows.Err()
}

// GetBackorder devuelve un bajo pedido por ID.
func (s *Store) GetBackorder(ctx context.Context, id string) (domain.PendingBackorder, error) {
	var (
		b         domain.PendingBackorder
		expected  sql.NullString
		operation sql.NullString
		created   string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT b.id, b.document_id, b.document_line_id, d.internal_number,
		       COALESCE(c.name, ''), b.product_id, COALESCE(p.sku, ''), COALESCE(p.name, ''),
		       b.quantity, b.fulfilled_quantity, b.expected_at, d.operation_date,
		       b.status, b.created_at
		FROM document_backorders b
		JOIN documents d ON d.id = b.document_id
		LEFT JOIN customers c ON c.id = d.customer_id
		LEFT JOIN products p ON p.id = b.product_id
		WHERE b.id = ?`, id).
		Scan(&b.ID, &b.DocumentID, &b.DocumentLineID, &b.DocumentNumber,
			&b.CustomerName, &b.ProductID, &b.ProductSKU, &b.ProductName,
			&b.Quantity, &b.FulfilledQuantity, &expected, &operation,
			&b.Status, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PendingBackorder{}, ErrNotFound
	}
	if err != nil {
		return domain.PendingBackorder{}, err
	}
	b.ExpectedAt = nullableTime(expected)
	b.OperationDate = nullableTime(operation)
	b.CreatedAt = parseTime(created)
	return b, nil
}
