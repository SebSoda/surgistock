package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"surgistock/internal/domain"
)

// SupplierPaymentInput captura un pago a una factura de compra.
type SupplierPaymentInput struct {
	Amount          int64 // centavos de la moneda indicada
	Currency        string
	Rate            *int64
	Method          string
	Reference       string
	PaidAt          *time.Time
	ReceiptFilename string
	ReceiptMime     string
}

// AddSupplierPayment registra un pago total o parcial y actualiza el saldo.
func (s *Service) AddSupplierPayment(ctx context.Context, importID string, in SupplierPaymentInput) (domain.SupplierPayment, error) {
	importID = strings.TrimSpace(importID)
	if importID == "" {
		return domain.SupplierPayment{}, domain.ErrNotFound
	}
	if in.Amount <= 0 {
		return domain.SupplierPayment{}, FieldErrors{"amount": "El monto debe ser mayor que cero."}
	}
	if in.ReceiptFilename != "" && !validPaymentReceipt(in.ReceiptFilename) {
		return domain.SupplierPayment{}, FieldErrors{"receipt": "El comprobante no tiene un nombre válido."}
	}

	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "USD"
	}
	if currency != "USD" && currency != "VES" {
		return domain.SupplierPayment{}, FieldErrors{"currency": "Moneda de pago no soportada."}
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.SupplierPayment{}, err
	}
	defer tx.Rollback()

	var (
		status     string
		payable    int64
		paid       int64
		importRate sql.NullInt64
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT status, COALESCE(payable_total_usd_cents, 0), COALESCE(paid_usd_cents, 0),
		       exchange_rate_micros
		FROM receipt_imports WHERE id = ?`, importID).
		Scan(&status, &payable, &paid, &importRate); err != nil {
		if err == sql.ErrNoRows {
			return domain.SupplierPayment{}, domain.ErrNotFound
		}
		return domain.SupplierPayment{}, err
	}
	if status != "confirmado" {
		return domain.SupplierPayment{}, FieldErrors{"status": "Confirma la factura antes de registrar pagos."}
	}
	if payable <= 0 {
		return domain.SupplierPayment{}, FieldErrors{"amount": "La factura no tiene un costo total registrado."}
	}
	balance := payable - paid
	if balance <= 0 {
		return domain.SupplierPayment{}, FieldErrors{"amount": "La factura ya está pagada."}
	}

	rateMicros := int64(0)
	if in.Rate != nil {
		rateMicros = *in.Rate
	}
	if rateMicros <= 0 && importRate.Valid {
		rateMicros = importRate.Int64
	}
	amountUSD := in.Amount
	if currency == "VES" {
		if rateMicros <= 0 {
			rateMicros = s.currentRateMicros(ctx)
		}
		if rateMicros <= 0 {
			return domain.SupplierPayment{}, FieldErrors{"currency": "Falta la tasa para pagos en bolívares."}
		}
		amountUSD = roundDiv(in.Amount*1_000_000, rateMicros)
	}
	if amountUSD <= 0 {
		return domain.SupplierPayment{}, FieldErrors{"amount": "El monto equivale a cero en USD."}
	}
	if amountUSD > balance {
		return domain.SupplierPayment{}, FieldErrors{"amount": "El pago supera el saldo pendiente."}
	}

	paidAt := nowUTC()
	if in.PaidAt != nil {
		paidAt = in.PaidAt.UTC()
	}
	paymentID := domain.NewID("spay")
	actor := ActorFrom(ctx)
	var userID any
	if actor.ID != "" {
		userID = actor.ID
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO supplier_payments (id, import_id, amount_cents, currency, exchange_rate_micros,
			amount_usd_cents, method, reference, receipt_filename, receipt_mime, paid_at, created_at, user_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		paymentID, importID, in.Amount, currency, nullMicros(rateMicros), amountUSD,
		strings.TrimSpace(in.Method), strings.TrimSpace(in.Reference),
		strings.TrimSpace(in.ReceiptFilename), strings.TrimSpace(in.ReceiptMime),
		formatTime(paidAt), formatTime(nowUTC()), userID); err != nil {
		return domain.SupplierPayment{}, fmt.Errorf("registrar pago a proveedor: %w", err)
	}

	newPaid := paid + amountUSD
	newStatus := "parcial"
	if newPaid >= payable {
		newPaid = payable
		newStatus = "pagado"
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE receipt_imports SET paid_usd_cents = ?, payment_status = ? WHERE id = ?`,
		newPaid, newStatus, importID); err != nil {
		return domain.SupplierPayment{}, fmt.Errorf("actualizar saldo del proveedor: %w", err)
	}
	if err := insertAudit(ctx, tx, "receipt_import", importID, "supplier_payment", nil, map[string]any{
		"payment_id": paymentID, "amount_usd_cents": amountUSD, "currency": currency,
		"method": in.Method, "reference": in.Reference, "paid_at": formatTime(paidAt),
	}); err != nil {
		return domain.SupplierPayment{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.SupplierPayment{}, err
	}
	return s.st.GetSupplierPayment(ctx, paymentID)
}

// UpdateSupplierPaymentReceipt adjunta o reemplaza el comprobante de un pago.
// Devuelve el nombre anterior para que la capa HTTP elimine el archivo viejo.
func (s *Service) UpdateSupplierPaymentReceipt(ctx context.Context, paymentID, filename, mime string) (string, error) {
	filename = strings.TrimSpace(filename)
	if !validPaymentReceipt(filename) {
		return "", FieldErrors{"receipt": "El comprobante no tiene un nombre válido."}
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var (
		oldFilename string
		importID    string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT receipt_filename, import_id FROM supplier_payments WHERE id = ?`, paymentID).
		Scan(&oldFilename, &importID); err != nil {
		if err == sql.ErrNoRows {
			return "", domain.ErrNotFound
		}
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE supplier_payments SET receipt_filename = ?, receipt_mime = ? WHERE id = ?`,
		filename, strings.TrimSpace(mime), paymentID); err != nil {
		return "", err
	}
	if err := insertAudit(ctx, tx, "receipt_import", importID, "supplier_payment_receipt", nil, map[string]string{
		"payment_id": paymentID, "filename": filename,
	}); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return oldFilename, nil
}

// ReconcileSupplierPayments marca como pagadas varias facturas históricas.
// Se usa para las facturas confirmadas antes de habilitar los pagos, cuando
// el usuario ya sabe que fueron pagadas. No adjunta comprobante: cada pago
// puede recibir su imagen después.
func (s *Service) ReconcileSupplierPayments(ctx context.Context, importIDs []string, paidAt *time.Time, method string) (int, error) {
	if len(importIDs) == 0 {
		return 0, FieldErrors{"imports": "Selecciona al menos una factura."}
	}
	if len(importIDs) > 200 {
		return 0, FieldErrors{"imports": "Selecciona como máximo 200 facturas por vez."}
	}
	method = strings.TrimSpace(method)
	if method == "" {
		method = "conciliacion"
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	actor := ActorFrom(ctx)
	var userID any
	if actor.ID != "" {
		userID = actor.ID
	}
	reconciled := 0
	for _, importID := range importIDs {
		importID = strings.TrimSpace(importID)
		if importID == "" {
			continue
		}
		var (
			status      string
			payable     int64
			paid        int64
			receiptDate sql.NullString
			confirmed   sql.NullString
		)
		if err := tx.QueryRowContext(ctx, `
			SELECT payment_status, COALESCE(payable_total_usd_cents, 0), COALESCE(paid_usd_cents, 0),
			       receipt_date, confirmed_at
			FROM receipt_imports WHERE id = ? AND status = 'confirmado'`, importID).
			Scan(&status, &payable, &paid, &receiptDate, &confirmed); err != nil {
			if err == sql.ErrNoRows {
				continue
			}
			return reconciled, err
		}
		if status != "por_conciliar" {
			continue
		}
		balance := payable - paid
		if balance <= 0 {
			continue
		}
		paymentDate := nowUTC()
		if paidAt != nil {
			paymentDate = paidAt.UTC()
		} else if receiptDate.Valid && receiptDate.String != "" {
			if t := parseStoreTime(receiptDate.String); !t.IsZero() {
				paymentDate = t
			}
		} else if confirmed.Valid && confirmed.String != "" {
			if t := parseStoreTime(confirmed.String); !t.IsZero() {
				paymentDate = t
			}
		}
		paymentID := domain.NewID("spay")
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO supplier_payments (id, import_id, amount_cents, currency, exchange_rate_micros,
				amount_usd_cents, method, reference, receipt_filename, receipt_mime, paid_at, created_at, user_id)
			VALUES (?, ?, ?, 'USD', NULL, ?, ?, 'Conciliación histórica', '', '', ?, ?, ?)`,
			paymentID, importID, balance, balance, method, formatTime(paymentDate),
			formatTime(nowUTC()), userID); err != nil {
			return reconciled, fmt.Errorf("conciliar pago histórico: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE receipt_imports SET paid_usd_cents = payable_total_usd_cents, payment_status = 'pagado'
			WHERE id = ?`, importID); err != nil {
			return reconciled, fmt.Errorf("actualizar factura conciliada: %w", err)
		}
		if err := insertAudit(ctx, tx, "receipt_import", importID, "supplier_payment_reconcile", nil, map[string]any{
			"payment_id": paymentID, "amount_usd_cents": balance,
		}); err != nil {
			return reconciled, err
		}
		reconciled++
	}
	if err := tx.Commit(); err != nil {
		return reconciled, err
	}
	return reconciled, nil
}

// refreshReceiptPayable recalcula el costo total de una factura confirmada.
func (s *Service) refreshReceiptPayable(ctx context.Context, importID string) error {
	var (
		linesTotal int64
		invoice    sql.NullInt64
		paid       int64
		status     string
	)
	if err := s.st.DB().QueryRowContext(ctx, `
		SELECT COALESCE((
			SELECT SUM(COALESCE(line_total_usd_cents, 0))
			FROM receipt_import_items WHERE import_id = ? AND status = 'importado'
		), 0), total_usd_cents, COALESCE(paid_usd_cents, 0), payment_status
		FROM receipt_imports WHERE id = ?`, importID, importID).
		Scan(&linesTotal, &invoice, &paid, &status); err != nil {
		return err
	}
	payable := linesTotal
	if invoice.Valid && invoice.Int64 > 0 {
		payable = invoice.Int64
	}
	newStatus := status
	if payable <= 0 {
		newStatus = "pagado"
		paid = 0
	} else if paid >= payable {
		paid = payable
		newStatus = "pagado"
	} else if paid > 0 {
		newStatus = "parcial"
	} else if status != "por_conciliar" {
		newStatus = "pendiente"
	}
	if _, err := s.st.DB().ExecContext(ctx, `
		UPDATE receipt_imports
		SET lines_total_usd_cents = ?, payable_total_usd_cents = ?, paid_usd_cents = ?, payment_status = ?
		WHERE id = ?`, linesTotal, payable, paid, newStatus, importID); err != nil {
		return err
	}
	return nil
}

var paymentReceiptPrefix = "pay_"

func validPaymentReceipt(filename string) bool {
	if !strings.HasPrefix(filename, paymentReceiptPrefix) || strings.ContainsAny(filename, `/\`) {
		return false
	}
	return true
}
