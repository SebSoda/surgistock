package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"surgistock/internal/domain"
)

// ListSupplierPayments devuelve los pagos registrados a una factura de compra.
func (s *Store) ListSupplierPayments(ctx context.Context, importID string) ([]domain.SupplierPayment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, import_id, amount_cents, currency, exchange_rate_micros, amount_usd_cents,
		       method, reference, receipt_filename, receipt_mime, paid_at, created_at,
		       COALESCE(user_id, '')
		FROM supplier_payments
		WHERE import_id = ?
		ORDER BY paid_at, rowid`, importID)
	if err != nil {
		return nil, fmt.Errorf("listar pagos a proveedor: %w", err)
	}
	defer rows.Close()

	var out []domain.SupplierPayment
	for rows.Next() {
		payment, err := scanSupplierPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, payment)
	}
	return out, rows.Err()
}

// GetSupplierPayment busca un pago por ID.
func (s *Store) GetSupplierPayment(ctx context.Context, id string) (domain.SupplierPayment, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, import_id, amount_cents, currency, exchange_rate_micros, amount_usd_cents,
		       method, reference, receipt_filename, receipt_mime, paid_at, created_at,
		       COALESCE(user_id, '')
		FROM supplier_payments WHERE id = ?`, id)
	payment, err := scanSupplierPayment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SupplierPayment{}, ErrNotFound
	}
	return payment, err
}

// SupplierPayable es una factura de compra con saldo pendiente.
type SupplierPayable struct {
	ImportID      string
	SupplierID    string
	Vendor        string
	InvoiceNumber string
	ReceiptDate   *time.Time
	ConfirmedAt   *time.Time
	PayableTotal  int64
	Paid          int64
	Balance       int64
	Status        string
}

// ListSupplierPayables devuelve las facturas confirmadas con saldo.
func (s *Store) ListSupplierPayables(ctx context.Context) ([]SupplierPayable, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(supplier_id, ''), vendor, invoice_number, receipt_date, confirmed_at,
		       COALESCE(payable_total_usd_cents, 0), COALESCE(paid_usd_cents, 0), payment_status
		FROM receipt_imports
		WHERE status = 'confirmado'
		  AND COALESCE(payable_total_usd_cents, 0) > COALESCE(paid_usd_cents, 0)
		ORDER BY COALESCE(receipt_date, confirmed_at) ASC, created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("listar cuentas por pagar: %w", err)
	}
	defer rows.Close()

	var out []SupplierPayable
	for rows.Next() {
		var (
			p           SupplierPayable
			receiptDate sql.NullString
			confirmed   sql.NullString
		)
		if err := rows.Scan(&p.ImportID, &p.SupplierID, &p.Vendor, &p.InvoiceNumber,
			&receiptDate, &confirmed, &p.PayableTotal, &p.Paid, &p.Status); err != nil {
			return nil, err
		}
		p.Balance = p.PayableTotal - p.Paid
		if p.Balance < 0 {
			p.Balance = 0
		}
		if receiptDate.Valid && receiptDate.String != "" {
			t := parseTime(receiptDate.String)
			if !t.IsZero() {
				p.ReceiptDate = &t
			}
		}
		if confirmed.Valid && confirmed.String != "" {
			t := parseTime(confirmed.String)
			if !t.IsZero() {
				p.ConfirmedAt = &t
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanSupplierPayment(row ScanRow) (domain.SupplierPayment, error) {
	var (
		p       domain.SupplierPayment
		rate    sql.NullInt64
		paidAt  string
		created string
	)
	if err := row.Scan(&p.ID, &p.ImportID, &p.AmountCents, &p.Currency, &rate,
		&p.AmountUSDCents, &p.Method, &p.Reference, &p.ReceiptFilename, &p.ReceiptMime,
		&paidAt, &created, &p.UserID); err != nil {
		return domain.SupplierPayment{}, err
	}
	if rate.Valid {
		v := rate.Int64
		p.ExchangeRateMicros = &v
	}
	p.PaidAt = parseTime(paidAt)
	p.CreatedAt = parseTime(created)
	return p, nil
}
