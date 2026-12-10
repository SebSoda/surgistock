package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"surgistock/internal/domain"
)

// DashboardStats resume los indicadores globales del panel.
type DashboardStats struct {
	InventoryValueCents int64
	TotalSKUs           int
	TotalUnits          int
	LowStock            int
	OutOfStock          int
	ReserveUnits        int
	ReserveOrders       int
	ConfirmedReceipts   int
	IncomingUnitsMonth  int
	OutgoingUnitsMonth  int
}

// DashboardPoint es un punto del gráfico de entradas y salidas.
type DashboardPoint struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	In    int    `json:"in"`
	Out   int    `json:"out"`
}

// DashboardMovement es una fila de la tabla de movimientos recientes.
type DashboardMovement struct {
	ID           string    `json:"id"`
	ProductID    string    `json:"product_id"`
	SKU          string    `json:"sku"`
	Name         string    `json:"name"`
	CategoryName string    `json:"category"`
	Image        string    `json:"image"`
	Type         string    `json:"type"`
	TypeLabel    string    `json:"type_label"`
	Tone         string    `json:"tone"`
	Quantity     int       `json:"quantity"`
	Date         time.Time `json:"-"`
	DateLabel    string    `json:"date"`
	Reason       string    `json:"reason"`
	Reference    string    `json:"reference"`
	LotCode      string    `json:"lot"`
	Destination  string    `json:"destination"`
}

// DashboardTop es el insumo con más salidas en el período.
type DashboardTop struct {
	ProductID     string `json:"product_id"`
	SKU           string `json:"sku"`
	Name          string `json:"name"`
	CategoryName  string `json:"category"`
	Image         string `json:"image"`
	Outgoing      int    `json:"outgoing"`
	Stock         int    `json:"stock"`
	PriceUSDCents *int64 `json:"-"`
	PriceLabel    string `json:"price"`
	TrendPct      int    `json:"trend"`
	HasTrend      bool   `json:"has_trend"`
}

// DashboardStats calcula los KPI globales y los del mes en curso.
func (s *Store) DashboardStats(ctx context.Context, monthStart time.Time) (DashboardStats, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(p.cost_usd_cents, 0), p.min_stock, p.reorder_point,
		       COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0)
		FROM products p
		WHERE p.deleted_at IS NULL AND p.is_active = 1`)
	if err != nil {
		return DashboardStats{}, fmt.Errorf("calcular indicadores del panel: %w", err)
	}
	defer rows.Close()

	var stats DashboardStats
	for rows.Next() {
		var (
			cost    int64
			min     int
			reorder int
			stock   int
		)
		if err := rows.Scan(&cost, &min, &reorder, &stock); err != nil {
			return DashboardStats{}, err
		}
		stats.TotalSKUs++
		stats.TotalUnits += stock
		if stock > 0 {
			stats.InventoryValueCents += cost * int64(stock)
		}
		switch {
		case stock <= 0:
			stats.OutOfStock++
		case stock <= min || stock <= reorder:
			stats.LowStock++
		}
	}
	if err := rows.Err(); err != nil {
		return DashboardStats{}, err
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(quantity - fulfilled_quantity), 0), COUNT(DISTINCT document_id)
		FROM document_backorders WHERE status = 'pendiente'`).
		Scan(&stats.ReserveUnits, &stats.ReserveOrders); err != nil {
		return DashboardStats{}, err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM receipt_imports WHERE status = 'confirmado'`).
		Scan(&stats.ConfirmedReceipts); err != nil {
		return DashboardStats{}, err
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(CASE WHEN type = 'entrada' THEN quantity ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN type = 'salida' THEN -quantity ELSE 0 END), 0)
		FROM stock_movements WHERE created_at >= ?`, formatTime(monthStart)).
		Scan(&stats.IncomingUnitsMonth, &stats.OutgoingUnitsMonth); err != nil {
		return DashboardStats{}, err
	}
	return stats, nil
}

// MovementSeries agrupa entradas y salidas por día o por mes desde start.
func (s *Store) MovementSeries(ctx context.Context, start time.Time, monthly bool) ([]DashboardPoint, error) {
	start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	var (
		expr   = "substr(created_at, 1, 10)"
		keys   []string
		labels []string
	)
	if monthly {
		start = time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
		for i := 0; i < 12; i++ {
			t := start.AddDate(0, i, 0)
			keys = append(keys, t.Format("2006-01"))
			labels = append(labels, monthShort(t.Month()))
		}
		expr = "substr(created_at, 1, 7)"
	} else {
		today := time.Now().UTC()
		end := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
		days := int(end.Sub(start)/(24*time.Hour)) + 1
		if days < 1 {
			days = 1
		}
		for i := 0; i < days; i++ {
			t := start.AddDate(0, 0, i)
			keys = append(keys, t.Format("2006-01-02"))
			labels = append(labels, t.Format("02/01"))
		}
	}

	agg := map[string][2]int{}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+expr+` AS bucket,
		       COALESCE(SUM(CASE WHEN type = 'entrada' THEN quantity ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN type = 'salida' THEN -quantity ELSE 0 END), 0)
		FROM stock_movements
		WHERE created_at >= ?
		GROUP BY bucket
		ORDER BY bucket`, formatTime(start))
	if err != nil {
		return nil, fmt.Errorf("serie de movimientos: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			bucket string
			in     int
			out    int
		)
		if err := rows.Scan(&bucket, &in, &out); err != nil {
			return nil, err
		}
		agg[bucket] = [2]int{in, out}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	points := make([]DashboardPoint, 0, len(keys))
	for i, key := range keys {
		value := agg[key]
		points = append(points, DashboardPoint{
			Key:   key,
			Label: labels[i],
			In:    value[0],
			Out:   value[1],
		})
	}
	return points, nil
}

// RecentMovements devuelve los últimos movimientos del período con los datos
// del insumo, su lote y la referencia operativa.
func (s *Store) RecentMovements(ctx context.Context, start time.Time, limit int) ([]DashboardMovement, error) {
	if limit <= 0 {
		limit = 8
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.product_id, p.sku, p.name, c.name, COALESCE(pc.name, ''),
		       COALESCE((SELECT filename FROM product_images pi WHERE pi.product_id = p.id
		                 ORDER BY pi.is_primary DESC, pi.sort_order ASC, pi.created_at ASC LIMIT 1), ''),
		       m.type, m.quantity, m.reason, m.reference, COALESCE(l.lot_code, ''), m.created_at
		FROM stock_movements m
		JOIN products p ON p.id = m.product_id
		JOIN categories c ON c.id = p.category_id
		LEFT JOIN categories pc ON pc.id = c.parent_id
		LEFT JOIN lots l ON l.id = m.lot_id
		WHERE m.created_at >= ?
		ORDER BY m.created_at DESC, m.rowid DESC
		LIMIT ?`, formatTime(start), limit)
	if err != nil {
		return nil, fmt.Errorf("movimientos recientes: %w", err)
	}
	defer rows.Close()

	var out []DashboardMovement
	for rows.Next() {
		var (
			m       DashboardMovement
			parent  string
			qty     int
			created string
		)
		if err := rows.Scan(&m.ID, &m.ProductID, &m.SKU, &m.Name, &m.CategoryName, &parent,
			&m.Image, &m.Type, &qty, &m.Reason, &m.Reference, &m.LotCode, &created); err != nil {
			return nil, err
		}
		m.CategoryName = joinCategory(parent, m.CategoryName)
		m.Quantity = absInt(qty)
		m.Date = parseTime(created)
		m.DateLabel = m.Date.Local().Format("02/01/2006")
		m.TypeLabel, m.Tone = movementTone(m.Type)
		m.Destination = m.Reference
		if m.Destination == "" {
			m.Destination = m.Reason
		}
		if m.Destination == "" {
			m.Destination = "—"
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// TopMovingProduct devuelve el insumo con más unidades de salida en el rango.
func (s *Store) TopMovingProduct(ctx context.Context, start, end time.Time) (DashboardTop, error) {
	var (
		top    DashboardTop
		parent string
		price  sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.sku, p.name, c.name, COALESCE(pc.name, ''),
		       COALESCE((SELECT filename FROM product_images pi WHERE pi.product_id = p.id
		                 ORDER BY pi.is_primary DESC, pi.sort_order ASC, pi.created_at ASC LIMIT 1), ''),
		       COALESCE(SUM(-m.quantity), 0),
		       COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0),
		       p.price_usd_cents
		FROM stock_movements m
		JOIN products p ON p.id = m.product_id
		JOIN categories c ON c.id = p.category_id
		LEFT JOIN categories pc ON pc.id = c.parent_id
		WHERE m.type = 'salida' AND m.created_at >= ? AND m.created_at < ?
		GROUP BY p.id
		ORDER BY SUM(-m.quantity) DESC
		LIMIT 1`, formatTime(start), formatTime(end)).
		Scan(&top.ProductID, &top.SKU, &top.Name, &top.CategoryName, &parent,
			&top.Image, &top.Outgoing, &top.Stock, &price)
	if errors.Is(err, sql.ErrNoRows) {
		return DashboardTop{}, nil
	}
	if err != nil {
		return DashboardTop{}, fmt.Errorf("insumo de mayor rotación: %w", err)
	}
	top.CategoryName = joinCategory(parent, top.CategoryName)
	if price.Valid {
		value := price.Int64
		top.PriceUSDCents = &value
		top.PriceLabel = moneyLabel(value)
	}
	return top, nil
}

// ProductOutgoing suma las unidades de salida de un producto en un rango.
func (s *Store) ProductOutgoing(ctx context.Context, productID string, start, end time.Time) (int, error) {
	var units int
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(-quantity), 0)
		FROM stock_movements
		WHERE product_id = ? AND type = 'salida' AND created_at >= ? AND created_at < ?`,
		productID, formatTime(start), formatTime(end)).Scan(&units)
	if err != nil {
		return 0, fmt.Errorf("rotación del producto: %w", err)
	}
	return units, nil
}

func movementTone(movementType string) (string, string) {
	switch movementType {
	case domain.MovementIn:
		return "Entrada", "ok"
	case domain.MovementOut:
		return "Salida", "primary"
	case domain.MovementDiscard:
		return "Descarte", "danger"
	case domain.MovementAdjust:
		return "Ajuste", "warn"
	default:
		return movementType, "gray"
	}
}

func joinCategory(parent, name string) string {
	if parent == "" {
		return name
	}
	if name == "" {
		return parent
	}
	return parent + " / " + name
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func moneyLabel(cents int64) string {
	return fmt.Sprintf("%.2f", float64(cents)/100)
}

func monthShort(month time.Month) string {
	names := []string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
	if int(month) < 1 || int(month) > 12 {
		return ""
	}
	return names[int(month)-1]
}
