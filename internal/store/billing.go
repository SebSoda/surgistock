package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"surgistock/internal/domain"
)

// ---- Clientes ----

const customerSelect = `SELECT id, name, kind, tax_id, email, phone, address, notes,
	is_active, created_at, updated_at FROM customers`

func scanCustomer(row ScanRow) (domain.Customer, error) {
	var (
		c       domain.Customer
		active  int
		created string
		updated string
	)
	if err := row.Scan(&c.ID, &c.Name, &c.Kind, &c.TaxID, &c.Email, &c.Phone,
		&c.Address, &c.Notes, &active, &created, &updated); err != nil {
		return domain.Customer{}, err
	}
	c.IsActive = active == 1
	c.CreatedAt = parseTime(created)
	c.UpdatedAt = parseTime(updated)
	return c, nil
}

// CreateCustomer inserta un cliente.
func (s *Store) CreateCustomer(ctx context.Context, c domain.Customer) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO customers (id, name, kind, tax_id, email, phone, address, notes,
			is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.Kind, c.TaxID, c.Email, c.Phone, c.Address, c.Notes,
		boolToInt(c.IsActive), formatTime(c.CreatedAt), formatTime(c.UpdatedAt))
	return err
}

// UpdateCustomer actualiza los datos de un cliente.
func (s *Store) UpdateCustomer(ctx context.Context, c domain.Customer) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE customers SET name = ?, kind = ?, tax_id = ?, email = ?, phone = ?,
			address = ?, notes = ?, is_active = ?, updated_at = ?
		WHERE id = ?`,
		c.Name, c.Kind, c.TaxID, c.Email, c.Phone, c.Address, c.Notes,
		boolToInt(c.IsActive), formatTime(time.Now()), c.ID)
	return err
}

// CustomerByID busca un cliente.
func (s *Store) CustomerByID(ctx context.Context, id string) (domain.Customer, error) {
	c, err := scanCustomer(s.db.QueryRowContext(ctx, customerSelect+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Customer{}, ErrNotFound
	}
	return c, err
}

// ListCustomers devuelve clientes activos y, opcionalmente, inactivos.
func (s *Store) ListCustomers(ctx context.Context, includeInactive bool) ([]domain.Customer, error) {
	query := customerSelect
	if !includeInactive {
		query += ` WHERE is_active = 1`
	}
	query += ` ORDER BY name COLLATE NOCASE`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Customer
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- Documentos ----

const documentSelect = `
SELECT d.id, d.series_id, d.doc_type, d.status, COALESCE(d.customer_id, ''),
       d.customer_name, d.customer_kind, d.customer_tax_id, d.customer_phone,
       d.customer_email, d.customer_address,
       COALESCE(d.origin_id, ''), COALESCE(o.internal_number, ''),
       d.internal_number, d.fiscal_control, d.fiscal_status, d.currency,
       d.exchange_rate_micros, d.prices_include_tax,
       d.subtotal_net_usd_cents, d.tax_usd_cents, d.total_usd_cents,
       d.total_ves_cents, d.balance_usd_cents, d.notes, d.snapshot_json,
       d.operation_date, d.backorder_eta,
       d.issued_at, d.created_at, d.updated_at
FROM documents d
LEFT JOIN customers c ON c.id = d.customer_id
LEFT JOIN documents o ON o.id = d.origin_id`

func scanDocument(row ScanRow) (domain.Document, error) {
	var (
		d           domain.Document
		rate        sql.NullInt64
		includeTax  int
		totalVES    sql.NullInt64
		operation   sql.NullString
		backorderAt sql.NullString
		issued      sql.NullString
		created     string
		updated     string
	)
	err := row.Scan(&d.ID, &d.SeriesID, &d.DocType, &d.Status, &d.CustomerID,
		&d.CustomerName, &d.CustomerKind, &d.CustomerRIF, &d.CustomerPhone,
		&d.CustomerEmail, &d.CustomerAddress,
		&d.OriginID, &d.OriginNumber, &d.InternalNumber,
		&d.FiscalControl, &d.FiscalStatus, &d.Currency, &rate, &includeTax,
		&d.SubtotalNetUSD, &d.TaxUSD, &d.TotalUSD, &totalVES, &d.BalanceUSD,
		&d.Notes, &d.SnapshotJSON, &operation, &backorderAt, &issued, &created, &updated)
	if err != nil {
		return domain.Document{}, err
	}
	if rate.Valid {
		v := rate.Int64
		d.ExchangeRateMicros = &v
	}
	if totalVES.Valid {
		v := totalVES.Int64
		d.TotalVES = &v
	}
	d.PricesIncludeTax = includeTax == 1
	d.OperationDate = nullableTime(operation)
	d.BackorderETA = nullableTime(backorderAt)
	d.IssuedAt = nullableTime(issued)
	d.CreatedAt = parseTime(created)
	d.UpdatedAt = parseTime(updated)
	return d, nil
}

// DocumentFilter acota el listado de documentos.
type DocumentFilter struct {
	DocType string
	Status  string
	Query   string
	Limit   int
	Offset  int
}

func (f DocumentFilter) where() (string, []any) {
	clauses := []string{"1=1"}
	args := []any{}
	if f.DocType != "" {
		clauses = append(clauses, "d.doc_type = ?")
		args = append(args, f.DocType)
	}
	if f.Status != "" {
		clauses = append(clauses, "d.status = ?")
		args = append(args, f.Status)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		clauses = append(clauses, "(d.internal_number LIKE ? OR c.name LIKE ? OR d.notes LIKE ?)")
		args = append(args, like, like, like)
	}
	return strings.Join(clauses, " AND "), args
}

// ListDocuments devuelve documentos paginados.
func (s *Store) ListDocuments(ctx context.Context, f DocumentFilter) ([]domain.Document, error) {
	where, args := f.where()
	query := documentSelect + " WHERE " + where + " ORDER BY d.created_at DESC, d.rowid DESC"
	if f.Limit > 0 {
		query += " LIMIT ? OFFSET ?"
		args = append(args, f.Limit, f.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listar documentos: %w", err)
	}
	defer rows.Close()
	var out []domain.Document
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// CountDocuments cuenta documentos con el filtro.
func (s *Store) CountDocuments(ctx context.Context, f DocumentFilter) (int, error) {
	where, args := f.where()
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM documents d
		LEFT JOIN customers c ON c.id = d.customer_id
		WHERE `+where, args...).Scan(&n)
	return n, err
}

// GetDocument devuelve el documento con líneas y pagos.
func (s *Store) GetDocument(ctx context.Context, id string) (domain.Document, error) {
	doc, err := scanDocument(s.db.QueryRowContext(ctx, documentSelect+` WHERE d.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Document{}, ErrNotFound
	}
	if err != nil {
		return domain.Document{}, err
	}
	lines, err := s.ListDocumentLines(ctx, id)
	if err != nil {
		return domain.Document{}, err
	}
	doc.Lines = lines
	payments, err := s.ListPayments(ctx, id)
	if err != nil {
		return domain.Document{}, err
	}
	doc.Payments = payments
	backorders, err := s.ListDocumentBackorders(ctx, id)
	if err != nil {
		return domain.Document{}, err
	}
	doc.Backorders = backorders
	for i := range doc.Lines {
		for _, b := range backorders {
			if b.DocumentLineID == doc.Lines[i].ID && b.Status == domain.BackorderPending {
				doc.Lines[i].BackorderPending += b.Pending()
			}
		}
	}
	return doc, nil
}

// ListDocumentLines devuelve las líneas con SKU del producto.
func (s *Store) ListDocumentLines(ctx context.Context, documentID string) ([]domain.DocumentLine, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.id, l.document_id, COALESCE(l.product_id, ''), COALESCE(p.sku, ''),
		       l.description, l.quantity, l.unit_price_usd_cents, l.discount_usd_cents,
		       l.line_net_usd_cents, l.tax_kind, l.tax_rate_bp, l.tax_note,
		       l.tax_usd_cents, l.line_total_usd_cents, l.cost_snapshot_usd_cents, l.sort_order,
		       l.item_kind, l.fulfillment
		FROM document_lines l
		LEFT JOIN products p ON p.id = l.product_id
		WHERE l.document_id = ?
		ORDER BY l.sort_order, l.rowid`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DocumentLine
	for rows.Next() {
		var (
			l    domain.DocumentLine
			cost sql.NullInt64
		)
		if err := rows.Scan(&l.ID, &l.DocumentID, &l.ProductID, &l.ProductSKU,
			&l.Description, &l.Quantity, &l.UnitPriceUSD, &l.DiscountUSD,
			&l.LineNetUSD, &l.TaxKind, &l.TaxRateBP, &l.TaxNote,
			&l.TaxUSD, &l.LineTotalUSD, &cost, &l.SortOrder,
			&l.ItemKind, &l.Fulfillment); err != nil {
			return nil, err
		}
		if cost.Valid {
			v := cost.Int64
			l.CostSnapshot = &v
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListPayments devuelve los abonos de un documento.
func (s *Store) ListPayments(ctx context.Context, documentID string) ([]domain.Payment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, document_id, method, currency, amount_cents,
		       exchange_rate_micros, igtf_rate_bp, igtf_ves_cents, reference,
		       paid_at, created_at
		FROM payments WHERE document_id = ? ORDER BY paid_at, rowid`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Payment
	for rows.Next() {
		var (
			p       domain.Payment
			rate    sql.NullInt64
			paidAt  string
			created string
		)
		if err := rows.Scan(&p.ID, &p.DocumentID, &p.Method, &p.Currency,
			&p.AmountCents, &rate, &p.IGTFRateBP, &p.IGTFVES, &p.Reference,
			&paidAt, &created); err != nil {
			return nil, err
		}
		if rate.Valid {
			v := rate.Int64
			p.ExchangeRateMicros = &v
		}
		p.PaidAt = parseTime(paidAt)
		p.CreatedAt = parseTime(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

// Receivables devuelve documentos emitidos con saldo pendiente.
func (s *Store) Receivables(ctx context.Context) ([]domain.Document, error) {
	rows, err := s.db.QueryContext(ctx, documentSelect+`
		WHERE d.status IN ('emitida', 'pagada') AND d.balance_usd_cents > 0
		  AND d.doc_type IN ('factura', 'nota_entrega')
		ORDER BY d.issued_at, d.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Document
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ---- Libros ----

// SalesBookRow es una línea del Libro de Ventas mensual.
type SalesBookRow struct {
	Number      string
	IssuedAt    time.Time
	Customer    string
	CustomerRIF string
	DocType     string
	Status      string
	Fiscal      string
	NetUSD      int64
	TaxUSD      int64
	TotalUSD    int64
	TotalVES    *int64
}

// SalesBook devuelve los documentos emitidos en un mes (YYYY-MM).
func (s *Store) SalesBook(ctx context.Context, month string) ([]SalesBookRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.internal_number, d.issued_at, COALESCE(c.name, ''), COALESCE(c.tax_id, ''),
		       d.doc_type, d.status, d.fiscal_status,
		       d.subtotal_net_usd_cents, d.tax_usd_cents, d.total_usd_cents, d.total_ves_cents
		FROM documents d
		LEFT JOIN customers c ON c.id = d.customer_id
		WHERE d.issued_at >= ? AND d.issued_at < ?
		  AND d.doc_type IN ('factura', 'nota_entrega', 'nota_credito')
		  AND d.status <> 'borrador'
		ORDER BY d.issued_at, d.internal_number`,
		month+"-01", nextMonth(month))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SalesBookRow
	for rows.Next() {
		var (
			r      SalesBookRow
			issued sql.NullString
			ves    sql.NullInt64
		)
		if err := rows.Scan(&r.Number, &issued, &r.Customer, &r.CustomerRIF,
			&r.DocType, &r.Status, &r.Fiscal, &r.NetUSD, &r.TaxUSD, &r.TotalUSD, &ves); err != nil {
			return nil, err
		}
		r.IssuedAt = parseTime(issued.String)
		if ves.Valid {
			v := ves.Int64
			r.TotalVES = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PurchaseBookRow es una línea del Libro de Compras mensual.
type PurchaseBookRow struct {
	ImportID      string
	Vendor        string
	VendorRIF     string
	InvoiceNumber string
	ReceiptDate   string
	Currency      string
	Subtotal      *int64
	Tax           *int64
	Total         *int64
}

// PurchasesBook devuelve los recibos confirmados en un mes.
func (s *Store) PurchasesBook(ctx context.Context, month string) ([]PurchaseBookRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, vendor, vendor_tax_id, invoice_number, COALESCE(receipt_date, ''),
		       currency, subtotal_usd_cents, tax_usd_cents, total_usd_cents
		FROM receipt_imports
		WHERE confirmed_at >= ? AND confirmed_at < ?
		ORDER BY confirmed_at, rowid`,
		month+"-01", nextMonth(month))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PurchaseBookRow
	for rows.Next() {
		var (
			r             PurchaseBookRow
			sub, tax, tot sql.NullInt64
		)
		if err := rows.Scan(&r.ImportID, &r.Vendor, &r.VendorRIF, &r.InvoiceNumber,
			&r.ReceiptDate, &r.Currency, &sub, &tax, &tot); err != nil {
			return nil, err
		}
		r.Subtotal = nullIntPtr(sub)
		r.Tax = nullIntPtr(tax)
		r.Total = nullIntPtr(tot)
		out = append(out, r)
	}
	return out, rows.Err()
}

func nullIntPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func nextMonth(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return "9999-12"
	}
	return t.AddDate(0, 1, 0).Format("2006-01")
}
