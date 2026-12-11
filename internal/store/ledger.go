package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// LedgerEntry es un movimiento de caja del libro contable.
type LedgerEntry struct {
	ID         string
	Date       time.Time
	Kind       string // cobro | pago_proveedor
	Party      string
	Reference  string
	Method     string
	DocumentID string
	ImportID   string
	InUSD      int64
	OutUSD     int64
	BalanceUSD int64
}

// CashTotals resume entradas y salidas de un período.
type CashTotals struct {
	In  int64
	Out int64
}

// ProductResult es el resultado neto por producto o servicio.
type ProductResult struct {
	ProductID    string
	SKU          string
	Name         string
	CategoryName string
	Units        int
	RevenueUSD   int64
	CostUSD      int64
}

// MarginUSD devuelve el margen bruto en centavos.
func (p ProductResult) MarginUSD() int64 { return p.RevenueUSD - p.CostUSD }

// ExpectedPurchase es una reposición estimada a partir del stock y los
// pedidos pendientes. No representa una factura real.
type ExpectedPurchase struct {
	ProductID string
	SKU       string
	Name      string
	Quantity  int
	UnitCost  int64
	Total     int64
	Reason    string
}

// LedgerEntries devuelve cobros y pagos a proveedores del rango.
func (s *Store) LedgerEntries(ctx context.Context, from, to time.Time) ([]LedgerEntry, error) {
	var out []LedgerEntry

	paymentRows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.paid_at, p.method, p.currency, p.amount_cents,
		       p.exchange_rate_micros, d.exchange_rate_micros,
		       d.id, d.internal_number, d.customer_name
		FROM payments p
		JOIN documents d ON d.id = p.document_id
		WHERE p.paid_at >= ? AND p.paid_at < ?
		ORDER BY p.paid_at`, formatTime(from), formatTime(to))
	if err != nil {
		return nil, fmt.Errorf("cobros del libro: %w", err)
	}
	for paymentRows.Next() {
		var (
			entry    LedgerEntry
			paidAt   string
			currency string
			amount   int64
			payRate  sql.NullInt64
			docRate  sql.NullInt64
		)
		if err := paymentRows.Scan(&entry.ID, &paidAt, &entry.Method, &currency, &amount,
			&payRate, &docRate, &entry.DocumentID, &entry.Reference, &entry.Party); err != nil {
			paymentRows.Close()
			return nil, err
		}
		var rate *int64
		if payRate.Valid {
			v := payRate.Int64
			rate = &v
		} else if docRate.Valid {
			v := docRate.Int64
			rate = &v
		}
		entry.Date = parseTime(paidAt)
		entry.Kind = "cobro"
		entry.InUSD = paymentUSD(amount, currency, rate)
		out = append(out, entry)
	}
	if err := paymentRows.Err(); err != nil {
		paymentRows.Close()
		return nil, err
	}
	paymentRows.Close()

	supplierRows, err := s.db.QueryContext(ctx, `
		SELECT sp.id, sp.paid_at, sp.method, sp.amount_usd_cents,
		       r.id, COALESCE(NULLIF(r.invoice_number, ''), r.id), r.vendor
		FROM supplier_payments sp
		JOIN receipt_imports r ON r.id = sp.import_id
		WHERE sp.paid_at >= ? AND sp.paid_at < ?
		ORDER BY sp.paid_at`, formatTime(from), formatTime(to))
	if err != nil {
		return nil, fmt.Errorf("pagos a proveedores del libro: %w", err)
	}
	defer supplierRows.Close()
	for supplierRows.Next() {
		var (
			entry  LedgerEntry
			paidAt string
		)
		if err := supplierRows.Scan(&entry.ID, &paidAt, &entry.Method, &entry.OutUSD,
			&entry.ImportID, &entry.Reference, &entry.Party); err != nil {
			return nil, err
		}
		entry.Date = parseTime(paidAt)
		entry.Kind = "pago_proveedor"
		out = append(out, entry)
	}
	if err := supplierRows.Err(); err != nil {
		return nil, err
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date.Equal(out[j].Date) {
			return out[i].ID < out[j].ID
		}
		return out[i].Date.Before(out[j].Date)
	})
	return out, nil
}

// CashTotalsBefore calcula el saldo de caja anterior a una fecha.
func (s *Store) CashTotalsBefore(ctx context.Context, before time.Time) (CashTotals, error) {
	entries, err := s.LedgerEntries(ctx, time.Time{}, before)
	if err != nil {
		return CashTotals{}, err
	}
	var totals CashTotals
	for _, entry := range entries {
		totals.In += entry.InUSD
		totals.Out += entry.OutUSD
	}
	return totals, nil
}

// ProductResults calcula ingresos, costo y unidades por producto o servicio.
func (s *Store) ProductResults(ctx context.Context, from, to time.Time) ([]ProductResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(p.id, ''), COALESCE(p.sku, ''), COALESCE(p.name, l.description),
		       COALESCE(c.name, ''),
		       SUM(CASE WHEN d.doc_type = 'nota_credito' THEN -l.quantity ELSE l.quantity END),
		       SUM(CASE WHEN d.doc_type = 'nota_credito' THEN -l.line_net_usd_cents ELSE l.line_net_usd_cents END),
		       SUM(CASE WHEN d.doc_type = 'nota_credito'
		                THEN -COALESCE(l.cost_snapshot_usd_cents, 0) * l.quantity
		                ELSE COALESCE(l.cost_snapshot_usd_cents, 0) * l.quantity END)
		FROM document_lines l
		JOIN documents d ON d.id = l.document_id
		LEFT JOIN products p ON p.id = l.product_id
		LEFT JOIN categories c ON c.id = p.category_id
		WHERE d.status IN ('emitida', 'pagada')
		  AND d.doc_type IN ('factura', 'nota_entrega', 'nota_credito')
		  AND d.issued_at >= ? AND d.issued_at < ?
		GROUP BY COALESCE(p.id, l.description)
		ORDER BY 6 DESC, 3 COLLATE NOCASE`, formatTime(from), formatTime(to))
	if err != nil {
		return nil, fmt.Errorf("resultado por producto: %w", err)
	}
	defer rows.Close()

	var out []ProductResult
	for rows.Next() {
		var result ProductResult
		if err := rows.Scan(&result.ProductID, &result.SKU, &result.Name, &result.CategoryName,
			&result.Units, &result.RevenueUSD, &result.CostUSD); err != nil {
			return nil, err
		}
		out = append(out, result)
	}
	return out, rows.Err()
}

// ExpectedPurchases estima la reposición de productos con stock bajo y
// pedidos pendientes, valorizada al costo actual.
func (s *Store) ExpectedPurchases(ctx context.Context) ([]ExpectedPurchase, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.sku, p.name,
		       COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0),
		       p.min_stock, p.reorder_point, COALESCE(p.cost_usd_cents, 0),
		       COALESCE((SELECT SUM(quantity - fulfilled_quantity)
		                 FROM document_backorders
		                 WHERE product_id = p.id AND status = 'pendiente'), 0)
		FROM products p
		WHERE p.deleted_at IS NULL AND p.is_active = 1
		ORDER BY p.name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("compras previstas: %w", err)
	}
	defer rows.Close()

	var out []ExpectedPurchase
	for rows.Next() {
		var (
			item     ExpectedPurchase
			stock    int
			minStock int
			reorder  int
			pending  int
		)
		if err := rows.Scan(&item.ProductID, &item.SKU, &item.Name, &stock,
			&minStock, &reorder, &item.UnitCost, &pending); err != nil {
			return nil, err
		}
		target := reorder
		if target < minStock {
			target = minStock
		}
		needed := 0
		if pending > 0 {
			needed = pending
			item.Reason = "Bajo pedido pendiente"
		}
		if target > stock {
			replenish := target - stock
			if replenish > needed {
				needed = replenish
				item.Reason = "Reposición de stock"
			}
		}
		if needed <= 0 {
			continue
		}
		item.Quantity = needed
		item.Total = item.UnitCost * int64(needed)
		out = append(out, item)
	}
	return out, rows.Err()
}

// OpenQuotesTotal suma las cotizaciones abiertas.
func (s *Store) OpenQuotesTotal(ctx context.Context) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(total_usd_cents), 0)
		FROM documents
		WHERE doc_type = 'presupuesto' AND status IN ('borrador', 'emitida')`).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("cotizaciones abiertas: %w", err)
	}
	return total, nil
}

func paymentUSD(amount int64, currency string, rateMicros *int64) int64 {
	if !strings.EqualFold(strings.TrimSpace(currency), "VES") {
		return amount
	}
	if rateMicros == nil || *rateMicros <= 0 {
		return 0
	}
	rate := *rateMicros
	return (amount*1_000_000 + rate/2) / rate
}
