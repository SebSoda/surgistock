package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"surgistock/internal/domain"
)

// AdjustStock aplica un movimiento al libro mayor y actualiza el saldo.
//
// Para salidas o descartes de productos con control por lotes y sin lote
// explícito, reparte automáticamente por FEFO (primero lo que vence antes).
// Las salidas comerciales nunca tocan lotes vencidos.
func (s *Service) AdjustStock(ctx context.Context, productID, movementType string, quantity int, reason, reference string, lotID *string) (int, error) {
	delta, err := signedDelta(movementType, quantity)
	if err != nil {
		return 0, err
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := s.productForUpdate(ctx, tx, productID); err != nil {
		return 0, err
	}
	var trackLots int
	if err := tx.QueryRowContext(ctx,
		`SELECT track_lots FROM products WHERE id = ?`, productID).Scan(&trackLots); err != nil {
		return 0, err
	}

	var balance int
	if delta < 0 && (lotID == nil || *lotID == "") && trackLots == 1 {
		balance, err = applyFEFOTx(ctx, tx, productID, -delta, movementType, reason, reference)
	} else {
		balance, err = applyMovementTx(ctx, tx, productID, movementType, delta, reason, reference, lotID)
	}
	if err != nil {
		return 0, err
	}

	if err := insertAudit(ctx, tx, "product", productID, "stock_"+movementType,
		nil, map[string]any{"delta": delta, "balance": balance}); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return balance, nil
}

func signedDelta(movementType string, quantity int) (int, error) {
	switch movementType {
	case domain.MovementIn:
		if quantity <= 0 {
			return 0, FieldErrors{"quantity": "La cantidad de entrada debe ser mayor que cero."}
		}
		return quantity, nil
	case domain.MovementOut, domain.MovementDiscard:
		if quantity <= 0 {
			return 0, FieldErrors{"quantity": "La cantidad debe ser mayor que cero."}
		}
		return -quantity, nil
	case domain.MovementAdjust:
		if quantity == 0 {
			return 0, FieldErrors{"quantity": "El ajuste no puede ser cero."}
		}
		return quantity, nil
	default:
		return 0, FieldErrors{"type": "Tipo de movimiento no válido."}
	}
}

// applyMovementTx inserta un movimiento y actualiza saldo/lote en la misma tx.
func applyMovementTx(ctx context.Context, tx *sql.Tx, productID, movementType string, delta int, reason, reference string, lotID *string) (int, error) {
	balance, err := currentBalanceTx(ctx, tx, productID)
	if err != nil {
		return 0, err
	}
	balance += delta
	if balance < 0 {
		return 0, fmt.Errorf("%w: disponible %d, solicitado %d", domain.ErrInsufficientStock, balance-delta, -delta)
	}
	if err := setBalanceTx(ctx, tx, productID, delta); err != nil {
		return 0, err
	}

	if lotID != nil && *lotID != "" {
		var expires sql.NullString
		var status string
		if err := tx.QueryRowContext(ctx,
			`SELECT expires_at, status FROM lots WHERE id = ? AND product_id = ?`, *lotID, productID).
			Scan(&expires, &status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, FieldErrors{"lot_id": "El lote no pertenece a este producto."}
			}
			return 0, err
		}
		if movementType == domain.MovementOut && (status == "vencido" ||
			(expires.Valid && parseStoreTime(expires.String).Before(nowUTC()))) {
			return 0, fmt.Errorf("%w: el lote está vencido", domain.ErrExpiredLot)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE lots SET qty_remaining = qty_remaining + ? WHERE id = ?`, delta, *lotID); err != nil {
			return 0, fmt.Errorf("actualizar lote: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE lots SET status = 'consumido' WHERE id = ? AND qty_remaining <= 0`, *lotID); err != nil {
			return 0, err
		}
	}

	if err := insertMovementTx(ctx, tx, productID, lotID, movementType, delta, reason, reference); err != nil {
		return 0, err
	}
	return balance, nil
}

// applyFEFOTx reparte una salida entre los lotes con existencia, del
// vencimiento más próximo al más lejano. Los vencidos se marcan y se excluyen.
func applyFEFOTx(ctx context.Context, tx *sql.Tx, productID string, quantity int, movementType, reason, reference string) (int, error) {
	type lotRow struct {
		ID        string
		Remaining int
		Expires   *time.Time
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, qty_remaining, expires_at
		FROM lots
		WHERE product_id = ? AND qty_remaining > 0 AND status = 'disponible'
		ORDER BY (expires_at IS NULL), expires_at ASC, received_at ASC, created_at ASC`, productID)
	if err != nil {
		return 0, err
	}
	var available, expiredLots []lotRow
	for rows.Next() {
		var (
			lot     lotRow
			expires sql.NullString
		)
		if err := rows.Scan(&lot.ID, &lot.Remaining, &expires); err != nil {
			rows.Close()
			return 0, err
		}
		lot.Expires = nullableStoreTime(expires)
		if lot.Expires != nil && lot.Expires.Before(nowUTC()) {
			expiredLots = append(expiredLots, lot)
			continue
		}
		available = append(available, lot)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	// Los lotes vencidos no entran en el reparto. No se marcan aquí porque la
	// transacción puede revertirse; la UI los distingue por su fecha y el
	// bloqueo se aplica en cada salida.
	var total int
	for _, lot := range available {
		total += lot.Remaining
	}
	if total < quantity {
		if movementType == domain.MovementOut && len(expiredLots) > 0 {
			return 0, fmt.Errorf("%w: hay %d unidades vencidas que no se pueden despachar",
				domain.ErrExpiredLot, len(expiredLots))
		}
		return 0, fmt.Errorf("%w: lotes disponibles %d, solicitado %d",
			domain.ErrInsufficientStock, total, quantity)
	}

	balance, err := currentBalanceTx(ctx, tx, productID)
	if err != nil {
		return 0, err
	}
	balance -= quantity
	if balance < 0 {
		return 0, fmt.Errorf("%w: disponible %d, solicitado %d", domain.ErrInsufficientStock, balance+quantity, quantity)
	}
	if err := setBalanceTx(ctx, tx, productID, -quantity); err != nil {
		return 0, err
	}

	needed := quantity
	for _, lot := range available {
		if needed == 0 {
			break
		}
		take := lot.Remaining
		if take > needed {
			take = needed
		}
		id := lot.ID
		if _, err := tx.ExecContext(ctx,
			`UPDATE lots SET qty_remaining = qty_remaining - ? WHERE id = ?`, take, id); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE lots SET status = 'consumido' WHERE id = ? AND qty_remaining <= 0`, id); err != nil {
			return 0, err
		}
		if err := insertMovementTx(ctx, tx, productID, &id, movementType, -take, reason, reference); err != nil {
			return 0, err
		}
		needed -= take
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE products SET updated_at = ? WHERE id = ?`, formatTime(time.Now()), productID); err != nil {
		return 0, err
	}
	return balance, nil
}

func currentBalanceTx(ctx context.Context, tx *sql.Tx, productID string) (int, error) {
	var current int
	err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(quantity), 0) FROM stock_levels WHERE product_id = ?`, productID).Scan(&current)
	return current, err
}

func setBalanceTx(ctx context.Context, tx *sql.Tx, productID string, delta int) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE stock_levels SET quantity = quantity + ? WHERE product_id = ? AND location_id = ?`,
		delta, productID, domain.DefaultLocationID)
	if err != nil {
		return fmt.Errorf("actualizar saldo: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO stock_levels (product_id, location_id, quantity) VALUES (?, ?, ?)`,
			productID, domain.DefaultLocationID, delta); err != nil {
			return fmt.Errorf("crear saldo: %w", err)
		}
	}
	return nil
}

// insertMovementTx registra el movimiento con snapshot de costo y precio.
func insertMovementTx(ctx context.Context, tx *sql.Tx, productID string, lotID *string, movementType string, delta int, reason, reference string) error {
	var cost, price sql.NullInt64
	if err := tx.QueryRowContext(ctx,
		`SELECT cost_usd_cents, price_usd_cents FROM products WHERE id = ?`, productID).
		Scan(&cost, &price); err != nil {
		return err
	}
	actor := ActorFrom(ctx)
	var userID any
	if actor.ID != "" {
		userID = actor.ID
	}
	var documentID any
	if docID := DocumentFrom(ctx); docID != "" {
		documentID = docID
	}
	now := formatTime(time.Now())
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO stock_movements (id, product_id, lot_id, location_id, type, quantity,
			reason, reference, user_id, unit_cost_usd_cents, unit_price_usd_cents,
			document_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		domain.NewID("mov"), productID, lotID, domain.DefaultLocationID, movementType,
		delta, reason, reference, userID, cost, price, documentID, now); err != nil {
		return fmt.Errorf("registrar movimiento: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE products SET updated_at = ? WHERE id = ?`, now, productID); err != nil {
		return err
	}
	return nil
}

// productForUpdate bloquea lógicamente el producto dentro de la transacción.
func (s *Service) productForUpdate(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var sku string
	err := tx.QueryRowContext(ctx,
		`SELECT sku FROM products WHERE id = ? AND deleted_at IS NULL`, id).Scan(&sku)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return sku, err
}

func parseStoreTime(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func nullableStoreTime(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t := parseStoreTime(v.String)
	return &t
}
