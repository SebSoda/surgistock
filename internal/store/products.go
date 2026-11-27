package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"surgistock/internal/domain"
)

// ProductFilter define los filtros del catálogo (búsqueda y estado).
type ProductFilter struct {
	Query           string
	CategoryIDs     []string
	Stock           string // "", "out", "low", "available"
	Sale            string // "", "for_sale", "not_for_sale"
	IncludeInactive bool
	Limit           int
	Offset          int
}

const productSelect = `
SELECT p.id, p.sku, p.name, p.category_id, p.notes,
       p.price_usd_cents, p.cost_usd_cents, p.min_stock, p.reorder_point,
       p.track_lots, p.requires_sterilization, p.is_active,
       p.tax_kind, p.tax_note,
       p.created_at, p.updated_at,
       COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0),
       (SELECT COUNT(*) FROM compatibility WHERE product_id = p.id),
       COALESCE((SELECT filename FROM product_images pi WHERE pi.product_id = p.id
                 ORDER BY pi.is_primary DESC, pi.sort_order ASC, pi.created_at ASC LIMIT 1), ''),
       c.name, COALESCE(pc.name, '')
FROM products p
JOIN categories c ON c.id = p.category_id
LEFT JOIN categories pc ON pc.id = c.parent_id`

const stockExpr = `COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0)`

func (f ProductFilter) where() (string, []any) {
	clauses := []string{"p.deleted_at IS NULL"}
	args := []any{}

	if !f.IncludeInactive {
		clauses = append(clauses, "p.is_active = 1")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		clauses = append(clauses,
			"(p.sku LIKE ? OR p.name LIKE ? OR p.notes LIKE ? OR c.name LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if len(f.CategoryIDs) > 0 {
		placeholders := make([]string, len(f.CategoryIDs))
		for i, id := range f.CategoryIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		clauses = append(clauses, "p.category_id IN ("+strings.Join(placeholders, ",")+")")
	}
	switch f.Stock {
	case "out":
		clauses = append(clauses, stockExpr+" = 0")
	case "low":
		clauses = append(clauses, stockExpr+" BETWEEN 1 AND p.reorder_point")
	case "available":
		clauses = append(clauses, stockExpr+" > p.reorder_point")
	}
	switch f.Sale {
	case "for_sale":
		clauses = append(clauses, "p.price_usd_cents IS NOT NULL AND p.price_usd_cents > 0")
	case "not_for_sale":
		clauses = append(clauses, "(p.price_usd_cents IS NULL OR p.price_usd_cents <= 0)")
	}
	return strings.Join(clauses, " AND "), args
}

// ListProducts devuelve el catálogo filtrado y paginado.
func (s *Store) ListProducts(ctx context.Context, f ProductFilter) ([]domain.Product, error) {
	where, args := f.where()
	query := productSelect + " WHERE " + where + " ORDER BY p.name COLLATE NOCASE, p.sku"
	if f.Limit > 0 {
		query += " LIMIT ? OFFSET ?"
		args = append(args, f.Limit, f.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listar productos: %w", err)
	}
	defer rows.Close()

	var out []domain.Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountProducts cuenta los productos que cumplen el filtro.
func (s *Store) CountProducts(ctx context.Context, f ProductFilter) (int, error) {
	where, args := f.where()
	query := `SELECT COUNT(*) FROM products p JOIN categories c ON c.id = p.category_id WHERE ` + where
	var total int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("contar productos: %w", err)
	}
	return total, nil
}

// GetProduct busca un producto activo por ID.
func (s *Store) GetProduct(ctx context.Context, id string) (domain.Product, error) {
	row := s.db.QueryRowContext(ctx, productSelect+" WHERE p.id = ? AND p.deleted_at IS NULL", id)
	p, err := scanProduct(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Product{}, ErrNotFound
	}
	return p, err
}

// GetProductBySKU busca por SKU (case-insensitive).
func (s *Store) GetProductBySKU(ctx context.Context, sku string) (domain.Product, error) {
	row := s.db.QueryRowContext(ctx, productSelect+" WHERE p.sku = ? COLLATE NOCASE AND p.deleted_at IS NULL", sku)
	p, err := scanProduct(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Product{}, ErrNotFound
	}
	return p, err
}

func scanProduct(row ScanRow) (domain.Product, error) {
	var (
		p                                        domain.Product
		price, cost                              sql.NullInt64
		trackLots, requiresSterilization, active int
		created, updated                         string
	)
	err := row.Scan(
		&p.ID, &p.SKU, &p.Name, &p.CategoryID, &p.Notes,
		&price, &cost, &p.MinStock, &p.ReorderPoint,
		&trackLots, &requiresSterilization, &active,
		&p.TaxKind, &p.TaxNote,
		&created, &updated, &p.Stock, &p.CompatibleCount, &p.PrimaryImage,
		&p.CategoryName, &p.ParentCategoryName,
	)
	if err != nil {
		return domain.Product{}, err
	}
	if price.Valid {
		v := price.Int64
		p.PriceUSDCents = &v
	}
	if cost.Valid {
		v := cost.Int64
		p.CostUSDCents = &v
	}
	p.TrackLots = trackLots != 0
	p.RequiresSterilization = requiresSterilization != 0
	p.IsActive = active != 0
	p.CreatedAt = parseTime(created)
	p.UpdatedAt = parseTime(updated)
	return p, nil
}

// ListCategories devuelve todos los nodos del árbol sin anidar.
func (s *Store) ListCategories(ctx context.Context) ([]domain.Category, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.parent_id, c.name, c.sort_order, c.is_active,
		       (SELECT COUNT(*) FROM products p
		         WHERE p.category_id = c.id AND p.deleted_at IS NULL)
		FROM categories c
		ORDER BY c.sort_order, c.name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("listar categorías: %w", err)
	}
	defer rows.Close()

	var out []domain.Category
	for rows.Next() {
		var (
			c        domain.Category
			parent   sql.NullString
			isActive int
		)
		if err := rows.Scan(&c.ID, &parent, &c.Name, &c.SortOrder, &isActive, &c.ProductCount); err != nil {
			return nil, err
		}
		if parent.Valid {
			id := parent.String
			c.ParentID = &id
		}
		c.IsActive = isActive != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCategory busca una categoría por ID.
func (s *Store) GetCategory(ctx context.Context, id string) (domain.Category, error) {
	var (
		c        domain.Category
		parent   sql.NullString
		isActive int
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, parent_id, name, sort_order, is_active FROM categories WHERE id = ?`, id).
		Scan(&c.ID, &parent, &c.Name, &c.SortOrder, &isActive)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Category{}, ErrNotFound
	}
	if err != nil {
		return domain.Category{}, err
	}
	if parent.Valid {
		id := parent.String
		c.ParentID = &id
	}
	c.IsActive = isActive != 0
	return c, nil
}

// ListProductsForPicker devuelve productos activos con datos mínimos para selects.
func (s *Store) ListProductsForPicker(ctx context.Context, excludeID string) ([]domain.Product, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.sku, p.name, p.category_id, c.name, COALESCE(pc.name, ''),
		       COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0)
		FROM products p
		JOIN categories c ON c.id = p.category_id
		LEFT JOIN categories pc ON pc.id = c.parent_id
		WHERE p.deleted_at IS NULL AND p.is_active = 1 AND p.id <> ?
		ORDER BY p.name COLLATE NOCASE`, excludeID)
	if err != nil {
		return nil, fmt.Errorf("listar productos para selector: %w", err)
	}
	defer rows.Close()

	var out []domain.Product
	for rows.Next() {
		var p domain.Product
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.CategoryID, &p.CategoryName, &p.ParentCategoryName, &p.Stock); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListCompatible devuelve las fichas vinculadas como compatibles.
func (s *Store) ListCompatible(ctx context.Context, productID string) ([]domain.Product, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.sku, p.name, p.category_id, c.name, COALESCE(pc.name, ''),
		       COALESCE((SELECT SUM(quantity) FROM stock_levels WHERE product_id = p.id), 0)
		FROM compatibility k
		JOIN products p ON p.id = k.compatible_product_id
		JOIN categories c ON c.id = p.category_id
		LEFT JOIN categories pc ON pc.id = c.parent_id
		WHERE k.product_id = ? AND p.deleted_at IS NULL
		ORDER BY p.name COLLATE NOCASE`, productID)
	if err != nil {
		return nil, fmt.Errorf("listar compatibles: %w", err)
	}
	defer rows.Close()

	var out []domain.Product
	for rows.Next() {
		var p domain.Product
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.CategoryID, &p.CategoryName, &p.ParentCategoryName, &p.Stock); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListLotsByProduct devuelve los lotes ordenados por vencimiento (FEFO).
func (s *Store) ListLotsByProduct(ctx context.Context, productID string) ([]domain.Lot, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.id, l.product_id, p.name, p.sku, l.lot_code, l.expires_at, l.received_at,
		       l.supplier_id, l.qty_received, l.qty_remaining, l.unit_cost_usd_cents,
		       l.sterilization_cycle, l.status
		FROM lots l
		JOIN products p ON p.id = l.product_id
		WHERE l.product_id = ?
		ORDER BY COALESCE(l.expires_at, '9999-12-31') ASC, l.received_at ASC`, productID)
	if err != nil {
		return nil, fmt.Errorf("listar lotes: %w", err)
	}
	defer rows.Close()

	var out []domain.Lot
	for rows.Next() {
		var (
			l        domain.Lot
			expires  sql.NullString
			supplier sql.NullString
			unitCost sql.NullInt64
			received string
		)
		if err := rows.Scan(&l.ID, &l.ProductID, &l.ProductName, &l.ProductSKU, &l.LotCode,
			&expires, &received, &supplier, &l.QtyReceived, &l.QtyRemaining, &unitCost,
			&l.SterilizationCycle, &l.Status); err != nil {
			return nil, err
		}
		if unitCost.Valid {
			v := unitCost.Int64
			l.UnitCostUSDCents = &v
		}
		l.ExpiresAt = nullableTime(expires)
		l.ReceivedAt = parseTime(received)
		if supplier.Valid {
			id := supplier.String
			l.SupplierID = &id
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListMovementsByProduct devuelve el historial reciente (libro mayor).
func (s *Store) ListMovementsByProduct(ctx context.Context, productID string, limit int) ([]domain.StockMovement, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.product_id, p.sku, m.lot_id, m.location_id, m.type,
		       m.quantity, m.reason, m.reference, m.created_at
		FROM stock_movements m
		JOIN products p ON p.id = m.product_id
		WHERE m.product_id = ?
		ORDER BY m.created_at DESC, m.rowid DESC
		LIMIT ?`, productID, limit)
	if err != nil {
		return nil, fmt.Errorf("listar movimientos: %w", err)
	}
	defer rows.Close()

	var out []domain.StockMovement
	for rows.Next() {
		var (
			m        domain.StockMovement
			lot      sql.NullString
			location sql.NullString
			created  string
		)
		if err := rows.Scan(&m.ID, &m.ProductID, &m.ProductSKU, &lot, &location, &m.Type,
			&m.Quantity, &m.Reason, &m.Reference, &created); err != nil {
			return nil, err
		}
		if lot.Valid {
			id := lot.String
			m.LotID = &id
		}
		if location.Valid {
			id := location.String
			m.LocationID = &id
		}
		m.CreatedAt = parseTime(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Metrics agrega los KPI del tablero.
type Metrics struct {
	TotalSKUs        int
	TotalUnits       int
	ForSale          int
	ActiveCategories int
	LowStock         int
	OutOfStock       int
}

// Metrics calcula los indicadores en una sola lectura.
func (s *Store) Metrics(ctx context.Context) (Metrics, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.price_usd_cents, p.min_stock, p.reorder_point, `+stockExpr+`
		FROM products p
		WHERE p.deleted_at IS NULL AND p.is_active = 1`)
	if err != nil {
		return Metrics{}, fmt.Errorf("calcular métricas: %w", err)
	}
	defer rows.Close()

	var m Metrics
	for rows.Next() {
		var (
			price   sql.NullInt64
			min     int
			reorder int
			stock   int
		)
		if err := rows.Scan(&price, &min, &reorder, &stock); err != nil {
			return Metrics{}, err
		}
		m.TotalSKUs++
		m.TotalUnits += stock
		if price.Valid && price.Int64 > 0 {
			m.ForSale++
		}
		switch {
		case stock <= 0:
			m.OutOfStock++
		case stock <= min || stock <= reorder:
			m.LowStock++
		}
	}
	if err := rows.Err(); err != nil {
		return Metrics{}, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM categories WHERE is_active = 1`).Scan(&m.ActiveCategories); err != nil {
		return Metrics{}, err
	}
	return m, nil
}

// Settings lee la configuración tipada del sistema.
func (s *Store) Settings(ctx context.Context) (domain.Settings, error) {
	values, err := s.readSettings(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	cfg := domain.Settings{USDExchangeRate: 0, CurrencySymbol: "$", LowStockThreshold: 2}
	if raw, ok := values["usd_exchange_rate"]; ok {
		if rate, err := strconv.ParseFloat(raw, 64); err == nil && rate > 0 {
			cfg.USDExchangeRate = rate
		}
	}
	if raw, ok := values["currency_symbol"]; ok && strings.TrimSpace(raw) != "" {
		cfg.CurrencySymbol = raw
	}
	if raw, ok := values["low_stock_threshold"]; ok {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			cfg.LowStockThreshold = n
		}
	}
	if raw, ok := values["iva_rate_bp"]; ok {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			cfg.IVARateBP = n
		}
	}
	if cfg.IVARateBP == 0 {
		cfg.IVARateBP = 1600
	}
	if raw, ok := values["prices_include_tax"]; ok {
		cfg.PricesIncludeTax, _ = strconv.ParseBool(raw)
	}
	if raw, ok := values["igtf_agent_enabled"]; ok {
		cfg.IGTFEnabled, _ = strconv.ParseBool(raw)
	}
	if raw, ok := values["igtf_rate_bp"]; ok {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			cfg.IGTFRateBP = n
		}
	}
	if cfg.IGTFRateBP == 0 {
		cfg.IGTFRateBP = 300
	}
	return cfg, nil
}

func (s *Store) readSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, fmt.Errorf("leer ajustes: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// ExpiryCounts resume el estado de vencimiento de los lotes con existencia.
type ExpiryCounts struct {
	Expired int
	In30    int
	In60    int
	In90    int
}

// ExpiryCounts cuenta lotes vencidos y próximos a vencer.
func (s *Store) ExpiryCounts(ctx context.Context, now time.Time) (ExpiryCounts, error) {
	d30 := now.AddDate(0, 0, 30)
	d60 := now.AddDate(0, 0, 60)
	d90 := now.AddDate(0, 0, 90)
	var c ExpiryCounts
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN expires_at < ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN expires_at >= ? AND expires_at < ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN expires_at >= ? AND expires_at < ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN expires_at >= ? AND expires_at < ? THEN 1 ELSE 0 END), 0)
		FROM lots
		WHERE qty_remaining > 0 AND expires_at IS NOT NULL AND status = 'disponible'`,
		formatTime(now), formatTime(now), formatTime(d30),
		formatTime(d30), formatTime(d60),
		formatTime(d60), formatTime(d90)).Scan(&c.Expired, &c.In30, &c.In60, &c.In90)
	return c, err
}

// CurrentRate devuelve la tasa de cambio más reciente.
func (s *Store) CurrentRate(ctx context.Context) (domain.ExchangeRate, error) {
	var (
		micros int64
		eff    string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT rate_micros, effective_at FROM exchange_rates ORDER BY julianday(effective_at) DESC, rowid DESC LIMIT 1`).
		Scan(&micros, &eff)
	if errors.Is(err, sql.ErrNoRows) {
		rate, _ := s.Settings(ctx)
		return domain.ExchangeRate{Rate: rate.USDExchangeRate}, nil
	}
	if err != nil {
		return domain.ExchangeRate{}, err
	}
	return domain.ExchangeRate{Rate: float64(micros) / 1_000_000, EffectiveAt: parseTime(eff)}, nil
}

// RateMicrosAt devuelve la tasa vigente en un instante (la última registrada
// hasta esa fecha). Cero si no hay histórico.
func (s *Store) RateMicrosAt(ctx context.Context, at time.Time) (int64, error) {
	var micros int64
	err := s.db.QueryRowContext(ctx, `
		SELECT rate_micros FROM exchange_rates
		WHERE julianday(effective_at) <= julianday(?)
		ORDER BY julianday(effective_at) DESC, rowid DESC LIMIT 1`,
		formatTime(at)).Scan(&micros)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return micros, err
}

// RateHistory devuelve las últimas N tasas registradas.
func (s *Store) RateHistory(ctx context.Context, limit int) ([]domain.ExchangeRate, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT rate_micros, effective_at FROM exchange_rates ORDER BY julianday(effective_at) DESC, rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ExchangeRate
	for rows.Next() {
		var (
			micros int64
			eff    string
		)
		if err := rows.Scan(&micros, &eff); err != nil {
			return nil, err
		}
		out = append(out, domain.ExchangeRate{Rate: float64(micros) / 1_000_000, EffectiveAt: parseTime(eff)})
	}
	return out, rows.Err()
}

// CountCategories cuenta los nodos existentes (usado por el seed).
func (s *Store) CountCategories(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM categories`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// CountProductsTotal cuenta todos los productos no eliminados (usado por el seed).
func (s *Store) CountProductsTotal(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE deleted_at IS NULL`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
