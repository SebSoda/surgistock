package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"surgistock/internal/domain"
)

// ListReceiptImports devuelve las importaciones más recientes.
func (s *Store) ListReceiptImports(ctx context.Context, limit int) ([]domain.ReceiptImport, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, status, COALESCE(supplier_id, ''), vendor, vendor_tax_id, vendor_contact, invoice_number,
		       currency, exchange_rate_micros, receipt_date, subtotal_usd_cents, tax_usd_cents, total_usd_cents,
		       notes, image_paths, raw_response, error_message, product_count, model,
		       stage, active_model, progress, attempts, created_at, edited_at, confirmed_at,
		       COALESCE(lines_total_usd_cents, 0), COALESCE(payable_total_usd_cents, 0),
		       COALESCE(paid_usd_cents, 0), payment_status
		FROM receipt_imports
		ORDER BY created_at DESC, rowid DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("listar importaciones: %w", err)
	}
	defer rows.Close()

	var out []domain.ReceiptImport
	for rows.Next() {
		imp, err := scanReceiptImport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, imp)
	}
	return out, rows.Err()
}

// GetReceiptImport busca una importación por ID.
func (s *Store) GetReceiptImport(ctx context.Context, id string) (domain.ReceiptImport, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, status, COALESCE(supplier_id, ''), vendor, vendor_tax_id, vendor_contact, invoice_number,
		       currency, exchange_rate_micros, receipt_date, subtotal_usd_cents, tax_usd_cents, total_usd_cents,
		       notes, image_paths, raw_response, error_message, product_count, model,
		       stage, active_model, progress, attempts, created_at, edited_at, confirmed_at,
		       COALESCE(lines_total_usd_cents, 0), COALESCE(payable_total_usd_cents, 0),
		       COALESCE(paid_usd_cents, 0), payment_status
		FROM receipt_imports WHERE id = ?`, id)
	imp, err := scanReceiptImport(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ReceiptImport{}, ErrNotFound
	}
	return imp, err
}

// ListReceiptItems devuelve los ítems de una importación con los joins para
// mostrar SKU del producto y nombre de la categoría asignada.
func (s *Store) ListReceiptItems(ctx context.Context, importID string) ([]domain.ReceiptImportItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.import_id, i.product_id, i.category_id, i.name, i.item_code,
		       i.quantity, i.unit, i.unit_price_usd_cents, i.line_total_usd_cents,
		       i.notes, i.error_message, i.status, i.link_action, i.link_product_id,
		       i.update_existing, i.created_at,
		       COALESCE(p.sku, ''), COALESCE(c.name, ''),
		       COALESCE(lp.sku, ''), COALESCE(lp.name, '')
		FROM receipt_import_items i
		LEFT JOIN products p ON p.id = i.product_id
		LEFT JOIN categories c ON c.id = i.category_id
		LEFT JOIN products lp ON lp.id = i.link_product_id
		WHERE i.import_id = ?
		ORDER BY i.rowid ASC`, importID)
	if err != nil {
		return nil, fmt.Errorf("listar ítems de importación: %w", err)
	}
	defer rows.Close()

	var out []domain.ReceiptImportItem
	for rows.Next() {
		var (
			it             domain.ReceiptImportItem
			product        sql.NullString
			category       sql.NullString
			price          sql.NullInt64
			lineTotal      sql.NullInt64
			errMsg         sql.NullString
			linkProduct    sql.NullString
			updateExisting int
			created        string
		)
		if err := rows.Scan(&it.ID, &it.ImportID, &product, &category, &it.Name, &it.ItemCode,
			&it.Quantity, &it.Unit, &price, &lineTotal, &it.Notes, &errMsg, &it.Status,
			&it.LinkAction, &linkProduct, &updateExisting, &created,
			&it.ProductSKU, &it.CategoryName, &it.LinkProductSKU, &it.LinkProductName); err != nil {
			return nil, err
		}
		it.ErrorMessage = errMsg.String
		it.UpdateExisting = updateExisting != 0
		if product.Valid {
			id := product.String
			it.ProductID = &id
		}
		if category.Valid {
			id := category.String
			it.CategoryID = &id
		}
		if linkProduct.Valid {
			id := linkProduct.String
			it.LinkProductID = &id
		}
		if price.Valid {
			v := price.Int64
			it.UnitPriceUSDCents = &v
		}
		if lineTotal.Valid {
			v := lineTotal.Int64
			it.LineTotalUSDCents = &v
		}
		it.CreatedAt = parseTime(created)
		out = append(out, it)
	}
	return out, rows.Err()
}

// ListReceiptImportsBySupplier devuelve las facturas de un proveedor.
func (s *Store) ListReceiptImportsBySupplier(ctx context.Context, supplierID string, limit int) ([]domain.ReceiptImport, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, status, COALESCE(supplier_id, ''), vendor, vendor_tax_id, vendor_contact, invoice_number,
		       currency, exchange_rate_micros, receipt_date, subtotal_usd_cents, tax_usd_cents, total_usd_cents,
		       notes, image_paths, raw_response, error_message, product_count, model,
		       stage, active_model, progress, attempts, created_at, edited_at, confirmed_at,
		       COALESCE(lines_total_usd_cents, 0), COALESCE(payable_total_usd_cents, 0),
		       COALESCE(paid_usd_cents, 0), payment_status
		FROM receipt_imports
		WHERE supplier_id = ?
		ORDER BY COALESCE(receipt_date, created_at) DESC, created_at DESC
		LIMIT ?`, supplierID, limit)
	if err != nil {
		return nil, fmt.Errorf("listar facturas del proveedor: %w", err)
	}
	defer rows.Close()

	var out []domain.ReceiptImport
	for rows.Next() {
		imp, err := scanReceiptImport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, imp)
	}
	return out, rows.Err()
}

// PendingImportsCount cuenta las importaciones esperando confirmación.
func (s *Store) PendingImportsCount(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM receipt_imports WHERE status = 'pendiente'`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func scanReceiptImport(row ScanRow) (domain.ReceiptImport, error) {
	var (
		imp         domain.ReceiptImport
		imagesJSON  string
		receiptDate sql.NullString
		subtotal    sql.NullInt64
		tax         sql.NullInt64
		total       sql.NullInt64
		rate        sql.NullInt64
		raw         sql.NullString
		errMsg      sql.NullString
		attemptsRaw string
		edited      sql.NullString
		confirmed   sql.NullString
		created     string
	)
	if err := row.Scan(&imp.ID, &imp.Status, &imp.SupplierID, &imp.Vendor, &imp.VendorTaxID, &imp.VendorContact,
		&imp.InvoiceNumber, &imp.Currency, &rate, &receiptDate, &subtotal, &tax, &total, &imp.Notes,
		&imagesJSON, &raw, &errMsg, &imp.ProductCount, &imp.Model, &imp.Stage, &imp.ActiveModel,
		&imp.Progress, &attemptsRaw, &created, &edited, &confirmed,
		&imp.LinesTotalUSDCents, &imp.PayableTotalUSDCents, &imp.PaidUSDCents, &imp.PaymentStatus); err != nil {
		return domain.ReceiptImport{}, err
	}
	if rate.Valid {
		v := rate.Int64
		imp.ExchangeRateMicros = &v
	}
	if imp.Currency == "" {
		imp.Currency = "USD"
	}
	imp.ErrorMessage = errMsg.String
	imp.ImagePaths = []string{}
	_ = json.Unmarshal([]byte(imagesJSON), &imp.ImagePaths)
	imp.Attempts = []domain.ReceiptAttempt{}
	if attemptsRaw != "" {
		_ = json.Unmarshal([]byte(attemptsRaw), &imp.Attempts)
	}
	if raw.Valid && raw.String != "" {
		v := raw.String
		imp.RawResponse = &v
	}
	if subtotal.Valid {
		v := subtotal.Int64
		imp.SubtotalUSDCents = &v
	}
	if tax.Valid {
		v := tax.Int64
		imp.TaxUSDCents = &v
	}
	if total.Valid {
		v := total.Int64
		imp.TotalUSDCents = &v
	}
	if receiptDate.Valid && receiptDate.String != "" {
		t := parseTime(receiptDate.String)
		if !t.IsZero() {
			imp.ReceiptDate = &t
		}
	}
	if edited.Valid && edited.String != "" {
		t := parseTime(edited.String)
		if !t.IsZero() {
			imp.EditedAt = &t
		}
	}
	if confirmed.Valid && confirmed.String != "" {
		t := parseTime(confirmed.String)
		if !t.IsZero() {
			imp.ConfirmedAt = &t
		}
	}
	imp.CreatedAt = parseTime(created)
	return imp, nil
}
