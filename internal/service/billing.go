package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/store"
)

// ---- Clientes ----

// CustomerInput datos editables de un cliente.
type CustomerInput struct {
	Name    string
	Kind    string
	TaxID   string
	Email   string
	Phone   string
	Address string
	Notes   string
}

func validateCustomer(in CustomerInput) (CustomerInput, error) {
	errs := FieldErrors{}
	in.Name = strings.TrimSpace(in.Name)
	in.Kind = strings.TrimSpace(in.Kind)
	in.TaxID = domain.NormalizeRIF(in.TaxID)
	in.Email = strings.TrimSpace(in.Email)
	in.Phone = strings.TrimSpace(in.Phone)
	in.Address = strings.TrimSpace(in.Address)
	in.Notes = strings.TrimSpace(in.Notes)
	if in.Name == "" {
		errs["name"] = "El nombre es obligatorio."
	}
	switch in.Kind {
	case "paciente", "clinica", "aseguradora":
	default:
		errs["kind"] = "Selecciona un tipo de cliente."
	}
	if in.TaxID != "" && !domain.RIFWellFormed(in.TaxID) {
		errs["tax_id"] = "El número de cédula o RIF debe tener entre 6 y 9 dígitos."
	}
	if len(errs) > 0 {
		return in, errs
	}
	return in, nil
}

// CreateCustomer da de alta un cliente.
func (s *Service) CreateCustomer(ctx context.Context, in CustomerInput) (domain.Customer, error) {
	in, err := validateCustomer(in)
	if err != nil {
		return domain.Customer{}, err
	}
	now := nowUTC()
	customer := domain.Customer{
		ID: domain.NewID("cus"), Name: in.Name, Kind: in.Kind, TaxID: in.TaxID,
		Email: in.Email, Phone: in.Phone, Address: in.Address, Notes: in.Notes,
		IsActive: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.st.CreateCustomer(ctx, customer); err != nil {
		return domain.Customer{}, err
	}
	_ = s.auditRow(ctx, "customer", customer.ID, "create", nil, map[string]string{"name": customer.Name})
	return customer, nil
}

// UpdateCustomer actualiza un cliente.
func (s *Service) UpdateCustomer(ctx context.Context, id string, in CustomerInput) (domain.Customer, error) {
	before, err := s.st.CustomerByID(ctx, id)
	if err != nil {
		return domain.Customer{}, err
	}
	in, err = validateCustomer(in)
	if err != nil {
		return domain.Customer{}, err
	}
	before.Name, before.Kind, before.TaxID = in.Name, in.Kind, in.TaxID
	before.Email, before.Phone, before.Address, before.Notes = in.Email, in.Phone, in.Address, in.Notes
	if err := s.st.UpdateCustomer(ctx, before); err != nil {
		return domain.Customer{}, err
	}
	_ = s.auditRow(ctx, "customer", id, "update", nil, map[string]string{"name": before.Name})
	return before, nil
}

// Customers lista clientes.
func (s *Service) Customers(ctx context.Context, includeInactive bool) ([]domain.Customer, error) {
	return s.st.ListCustomers(ctx, includeInactive)
}

// Customer devuelve un cliente.
func (s *Service) Customer(ctx context.Context, id string) (domain.Customer, error) {
	return s.st.CustomerByID(ctx, id)
}

// ---- Documentos ----

// DocumentLineInput es una línea capturada en el formulario.
type DocumentLineInput struct {
	ProductID   string
	Description string
	Quantity    int
	UnitPrice   *int64
	Discount    *int64
	ItemKind    string
	TaxKind     string
	Fulfillment string
}

// DocumentInput es el alta de un documento.
type DocumentInput struct {
	DocType          string
	CustomerID       string
	Notes            string
	PricesIncludeTax bool
	OperationDate    *time.Time
	BackorderETA     *time.Time
	Lines            []DocumentLineInput
}

// StockIssue describe una línea de producto que no tiene existencias
// suficientes para emitir una factura o nota de entrega.
type StockIssue struct {
	LineID      string
	ProductID   string
	ProductSKU  string
	Description string
	Requested   int
	Available   int
}

// StockIssueText arma el mensaje que se muestra al usuario.
func StockIssueText(issues []StockIssue) string {
	if len(issues) == 0 {
		return ""
	}
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		label := issue.Description
		if issue.ProductSKU != "" {
			label = issue.ProductSKU + " · " + label
		}
		parts = append(parts, fmt.Sprintf("%s — disponible %d, solicitado %d",
			label, issue.Available, issue.Requested))
	}
	return "No se puede emitir: " + strings.Join(parts, "; ") +
		". Marca los faltantes como «bajo pedido» o repón el stock."
}

// CreateDocument crea el documento como borrador con sus totales calculados.
func (s *Service) CreateDocument(ctx context.Context, in DocumentInput) (domain.Document, error) {
	switch in.DocType {
	case domain.DocPresupuesto, domain.DocNotaEntrega, domain.DocFactura:
	default:
		return domain.Document{}, FieldErrors{"doc_type": "Tipo de documento no válido."}
	}
	if len(in.Lines) == 0 {
		return domain.Document{}, FieldErrors{"lines": "Agrega al menos una línea."}
	}

	customer := domain.Customer{Name: "Consumidor final"}
	if strings.TrimSpace(in.CustomerID) != "" {
		loaded, err := s.st.CustomerByID(ctx, in.CustomerID)
		if err != nil {
			return domain.Document{}, FieldErrors{"customer_id": "El cliente seleccionado no existe."}
		}
		customer = loaded
	}

	taxRate := s.taxRateBP(ctx, domain.TaxGravado)
	lines := make([]domain.DocumentLine, 0, len(in.Lines))
	var subtotal, taxTotal, total int64
	for i, raw := range in.Lines {
		line, err := s.prepareLine(ctx, raw, i, in.PricesIncludeTax, taxRate)
		if err != nil {
			return domain.Document{}, err
		}
		lines = append(lines, line)
		subtotal += line.LineNetUSD
		taxTotal += line.TaxUSD
		total += line.LineTotalUSD
	}
	if total <= 0 {
		return domain.Document{}, FieldErrors{"lines": "El documento no puede tener total cero."}
	}

	rate := s.currentRateMicros(ctx)
	totalVES := vesCents(total, rate)

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.Document{}, err
	}
	defer tx.Rollback()

	var seriesID, prefix string
	var next int
	if err := tx.QueryRowContext(ctx,
		`SELECT id, prefix, next_number FROM document_series WHERE doc_type = ? AND is_active = 1 LIMIT 1`,
		in.DocType).Scan(&seriesID, &prefix, &next); err != nil {
		return domain.Document{}, fmt.Errorf("serie de documento: %w", err)
	}
	number := fmt.Sprintf("%s-%06d", prefix, next)
	if _, err := tx.ExecContext(ctx,
		`UPDATE document_series SET next_number = ? WHERE id = ?`, next+1, seriesID); err != nil {
		return domain.Document{}, err
	}

	docID := domain.NewID("doc")
	now := formatTime(nowUTC())
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO documents (id, series_id, doc_type, status, customer_id,
			customer_name, customer_kind, customer_tax_id, customer_phone, customer_email,
			customer_address, internal_number,
			fiscal_control, fiscal_status, currency, exchange_rate_micros,
			prices_include_tax, subtotal_net_usd_cents, tax_usd_cents, total_usd_cents,
			total_ves_cents, balance_usd_cents, notes, snapshot_json,
			operation_date, backorder_eta, created_at, updated_at)
		VALUES (?, ?, ?, 'borrador', ?, ?, ?, ?, ?, ?, ?, ?, '', 'no_fiscal', 'USD', ?,
			?, ?, ?, ?, ?, 0, ?, '', ?, ?, ?, ?)`,
		docID, seriesID, in.DocType, nullString(in.CustomerID),
		customer.Name, customer.Kind, customer.TaxID, customer.Phone, customer.Email,
		customer.Address, number,
		nullMicros(rate), boolToInt(in.PricesIncludeTax), subtotal, taxTotal, total,
		nullVES(totalVES), strings.TrimSpace(in.Notes),
		nullDate(in.OperationDate), nullDate(in.BackorderETA), now, now); err != nil {
		return domain.Document{}, fmt.Errorf("insertar documento: %w", err)
	}

	for i, line := range lines {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO document_lines (id, document_id, product_id, description, quantity,
				unit_price_usd_cents, discount_usd_cents, line_net_usd_cents,
				tax_kind, tax_rate_bp, tax_note, tax_usd_cents, line_total_usd_cents,
				cost_snapshot_usd_cents, sort_order, item_kind, fulfillment)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			domain.NewID("dln"), docID, nullString(line.ProductID), line.Description,
			line.Quantity, line.UnitPriceUSD, line.DiscountUSD, line.LineNetUSD,
			line.TaxKind, line.TaxRateBP, line.TaxNote, line.TaxUSD,
			line.LineTotalUSD, line.CostSnapshot, i, line.ItemKind, line.Fulfillment); err != nil {
			return domain.Document{}, fmt.Errorf("insertar línea: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.Document{}, err
	}
	return s.st.GetDocument(ctx, docID)
}

func (s *Service) prepareLine(ctx context.Context, raw DocumentLineInput, order int, includeTax bool, defaultRate int) (domain.DocumentLine, error) {
	if raw.Quantity <= 0 {
		return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("qty_%d", order): "La cantidad debe ser mayor que cero."}
	}
	price := int64(0)
	if raw.UnitPrice != nil {
		price = *raw.UnitPrice
	}
	if price < 0 {
		return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("price_%d", order): "El precio no puede ser negativo."}
	}
	discount := int64(0)
	if raw.Discount != nil {
		discount = *raw.Discount
	}

	itemKind := strings.TrimSpace(raw.ItemKind)
	productID := strings.TrimSpace(raw.ProductID)
	if itemKind == "" {
		if productID != "" {
			itemKind = domain.ItemProduct
		} else {
			itemKind = domain.ItemService
		}
	}
	if !domain.ValidItemKind(itemKind) {
		return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("kind_%d", order): "Tipo de línea no válido."}
	}

	kind := domain.TaxGravado
	note := ""
	description := strings.TrimSpace(raw.Description)
	var cost *int64
	var fulfillment = domain.FulfillmentStock
	if itemKind == domain.ItemProduct {
		if productID == "" {
			return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("product_%d", order): "Selecciona un producto o marca la línea como servicio."}
		}
		product, err := s.st.GetProduct(ctx, productID)
		if err != nil {
			return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("product_%d", order): "El producto no existe."}
		}
		if domain.ValidTaxKind(product.TaxKind) {
			kind = product.TaxKind
		}
		note = product.TaxNote
		cost = product.CostUSDCents
		if raw.UnitPrice == nil && product.PriceUSDCents != nil {
			price = *product.PriceUSDCents
		}
		if description == "" {
			description = product.Name
		}
		if raw.Fulfillment != "" {
			if !domain.ValidFulfillment(raw.Fulfillment) {
				return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("fulfillment_%d", order): "Forma de entrega no válida."}
			}
			fulfillment = raw.Fulfillment
		}
	} else {
		if productID != "" {
			return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("product_%d", order): "Una línea de servicio no lleva producto."}
		}
		if raw.TaxKind != "" {
			if !domain.ValidTaxKind(raw.TaxKind) {
				return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("tax_%d", order): "Tratamiento de IVA no válido."}
			}
			kind = raw.TaxKind
		}
	}
	if description == "" {
		return domain.DocumentLine{}, FieldErrors{fmt.Sprintf("desc_%d", order): "La descripción es obligatoria."}
	}

	rate := 0
	if kind == domain.TaxGravado {
		rate = s.taxRateBP(ctx, kind)
		if rate <= 0 {
			rate = defaultRate
		}
	}
	gross := int64(raw.Quantity)*price - discount
	if gross < 0 {
		gross = 0
	}
	var net, tax int64
	if includeTax && rate > 0 {
		net = roundDiv(gross*10000, 10000+int64(rate))
		tax = gross - net
	} else {
		net = gross
		tax = roundDiv(net*int64(rate), 10000)
	}

	line := domain.DocumentLine{
		Description:  description,
		ProductID:    productID,
		Quantity:     raw.Quantity,
		UnitPriceUSD: price,
		DiscountUSD:  discount,
		LineNetUSD:   net,
		TaxKind:      kind,
		TaxRateBP:    rate,
		TaxNote:      note,
		TaxUSD:       tax,
		LineTotalUSD: net + tax,
		CostSnapshot: cost,
		SortOrder:    order,
		ItemKind:     itemKind,
		Fulfillment:  fulfillment,
	}
	return line, nil
}

// IssueDocument emite un borrador: asigna fecha, congela snapshot y, si
// corresponde, descuenta stock con FEFO dentro de la misma transacción.
func (s *Service) IssueDocument(ctx context.Context, id string) (domain.Document, error) {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.Document{}, err
	}
	defer tx.Rollback()

	var (
		status, docType, number                       string
		total                                         int64
		includeTax                                    int
		rate                                          sql.NullInt64
		operationDate, backorderETA                   sql.NullString
		customerName, customerKind, customerRIF       string
		customerPhone, customerEmail, customerAddress string
		customerID                                    sql.NullString
	)
	err = tx.QueryRowContext(ctx, `
		SELECT status, doc_type, internal_number, total_usd_cents, prices_include_tax,
		       exchange_rate_micros, customer_id, customer_name, customer_kind,
		       customer_tax_id, customer_phone, customer_email, customer_address,
		       operation_date, backorder_eta
		FROM documents WHERE id = ?`, id).
		Scan(&status, &docType, &number, &total, &includeTax, &rate,
			&customerID, &customerName, &customerKind, &customerRIF, &customerPhone,
			&customerEmail, &customerAddress, &operationDate, &backorderETA)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Document{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Document{}, err
	}
	if status != domain.DocBorrador {
		return domain.Document{}, FieldErrors{"status": "Solo se pueden emitir documentos en borrador."}
	}

	movesStock := docType == domain.DocNotaEntrega || docType == domain.DocFactura
	if movesStock {
		lines, err := loadLinesTx(ctx, tx, id)
		if err != nil {
			return domain.Document{}, err
		}
		plan, issues, err := s.planStockTx(ctx, tx, lines)
		if err != nil {
			return domain.Document{}, err
		}
		if len(issues) > 0 {
			return domain.Document{}, FieldErrors{"stock": StockIssueText(issues)}
		}

		docCtx := WithDocument(ctx, id)
		for _, item := range plan {
			if item.FromStock <= 0 {
				continue
			}
			if item.TrackLots {
				if _, err := applyFEFOTx(docCtx, tx, item.Line.ProductID, item.FromStock,
					domain.MovementOut, "Despacho "+number, number); err != nil {
					return domain.Document{}, fmt.Errorf("línea «%s»: %w", item.Line.Description, err)
				}
			} else {
				if _, err := applyMovementTx(docCtx, tx, item.Line.ProductID, domain.MovementOut,
					-item.FromStock, "Despacho "+number, number, nil); err != nil {
					return domain.Document{}, fmt.Errorf("línea «%s»: %w", item.Line.Description, err)
				}
			}
			if item.Pending == 0 && item.Line.Fulfillment == domain.FulfillmentBackorder {
				if _, err := tx.ExecContext(ctx,
					`UPDATE document_lines SET fulfillment = 'stock' WHERE id = ?`, item.Line.ID); err != nil {
					return domain.Document{}, err
				}
			}
		}
		var expected any
		if backorderETA.Valid && backorderETA.String != "" {
			expected = backorderETA.String
		}
		for _, item := range plan {
			if item.Pending <= 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO document_backorders (id, document_id, document_line_id, product_id,
					quantity, fulfilled_quantity, expected_at, status, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, 0, ?, 'pendiente', ?, ?)`,
				domain.NewID("bck"), id, item.Line.ID, item.Line.ProductID,
				item.Pending, expected, formatTime(nowUTC()), formatTime(nowUTC())); err != nil {
				return domain.Document{}, fmt.Errorf("registrar bajo pedido: %w", err)
			}
		}
	}

	now := nowUTC()
	rateMicros := int64(0)
	if rate.Valid {
		rateMicros = rate.Int64
	}
	if rateMicros <= 0 {
		rateMicros = s.currentRateMicros(ctx)
	}
	balance := total
	if !movesStock {
		balance = 0
	}
	snapshot, _ := json.Marshal(map[string]any{
		"document_id": id,
		"number":      number,
		"doc_type":    docType,
		"customer": map[string]string{
			"name": customerName, "kind": customerKind, "tax_id": customerRIF,
			"phone": customerPhone, "email": customerEmail, "address": customerAddress,
		},
		"total_usd_cents":    total,
		"total_ves_cents":    vesCents(total, rateMicros),
		"prices_include_tax": includeTax == 1,
		"operation_date":     operationDate.String,
		"backorder_eta":      backorderETA.String,
		"issued_at":          formatTime(now),
		"fiscal_status":      domain.FiscalNoFiscal,
	})

	if _, err := tx.ExecContext(ctx, `
		UPDATE documents SET status = 'emitida', issued_at = ?, balance_usd_cents = ?,
			total_ves_cents = ?, exchange_rate_micros = ?, snapshot_json = ?, updated_at = ?
		WHERE id = ?`,
		formatTime(now), balance, nullVES(vesCents(total, rateMicros)), nullMicros(rateMicros),
		string(snapshot), formatTime(now), id); err != nil {
		return domain.Document{}, err
	}
	if err := insertAudit(ctx, tx, "document", id, "issue", nil, map[string]any{
		"number": number, "total_usd_cents": total, "stock": movesStock,
	}); err != nil {
		return domain.Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Document{}, err
	}
	return s.st.GetDocument(ctx, id)
}

type stockPlanItem struct {
	Line      domain.DocumentLine
	TrackLots bool
	FromStock int
	Pending   int
}

// planStockTx calcula, sin tocar nada, cuánto sale de stock y cuánto queda
// bajo pedido. Las líneas normales deben tener existencias completas; las
// líneas bajo pedido usan lo disponible y dejan el resto pendiente.
func (s *Service) planStockTx(ctx context.Context, tx *sql.Tx, lines []domain.DocumentLine) ([]stockPlanItem, []StockIssue, error) {
	remaining := map[string]int{}
	trackLots := map[string]bool{}
	var plan []stockPlanItem
	var issues []StockIssue

	for _, line := range lines {
		if line.ItemKind != domain.ItemProduct || line.ProductID == "" {
			continue
		}
		if _, ok := remaining[line.ProductID]; !ok {
			var track int
			if err := tx.QueryRowContext(ctx,
				`SELECT track_lots FROM products WHERE id = ? AND deleted_at IS NULL`,
				line.ProductID).Scan(&track); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, nil, FieldErrors{"stock": "Un producto del documento ya no existe."}
				}
				return nil, nil, err
			}
			trackLots[line.ProductID] = track == 1
			available, err := availableStockTx(ctx, tx, line.ProductID, track == 1)
			if err != nil {
				return nil, nil, err
			}
			remaining[line.ProductID] = available
		}

		available := remaining[line.ProductID]
		item := stockPlanItem{Line: line, TrackLots: trackLots[line.ProductID]}
		if line.Fulfillment == domain.FulfillmentBackorder {
			take := line.Quantity
			if take > available {
				take = available
			}
			if take < 0 {
				take = 0
			}
			item.FromStock = take
			item.Pending = line.Quantity - take
			remaining[line.ProductID] = available - take
			plan = append(plan, item)
			continue
		}

		if available < line.Quantity {
			issues = append(issues, StockIssue{
				LineID:      line.ID,
				ProductID:   line.ProductID,
				ProductSKU:  line.ProductSKU,
				Description: line.Description,
				Requested:   line.Quantity,
				Available:   available,
			})
			remaining[line.ProductID] = 0
			continue
		}
		item.FromStock = line.Quantity
		remaining[line.ProductID] = available - line.Quantity
		plan = append(plan, item)
	}
	return plan, issues, nil
}

func availableStockTx(ctx context.Context, tx *sql.Tx, productID string, trackLots bool) (int, error) {
	if !trackLots {
		return currentBalanceTx(ctx, tx, productID)
	}
	var total int
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(qty_remaining), 0)
		FROM lots
		WHERE product_id = ? AND qty_remaining > 0 AND status = 'disponible'
		  AND (expires_at IS NULL OR expires_at = '' OR expires_at >= ?)`,
		productID, formatTime(nowUTC())).Scan(&total)
	return total, err
}

// availableStock devuelve la existencia vendible, excluyendo lotes vencidos.
func (s *Service) availableStock(ctx context.Context, productID string) (int, error) {
	product, err := s.st.GetProduct(ctx, productID)
	if err != nil {
		return 0, err
	}
	if !product.TrackLots {
		return product.Stock, nil
	}
	var total int
	err = s.st.DB().QueryRowContext(ctx, `
		SELECT COALESCE(SUM(qty_remaining), 0)
		FROM lots
		WHERE product_id = ? AND qty_remaining > 0 AND status = 'disponible'
		  AND (expires_at IS NULL OR expires_at = '' OR expires_at >= ?)`,
		productID, formatTime(nowUTC())).Scan(&total)
	return total, err
}

// DocumentStockIssues lista las líneas que impiden emitir una factura o nota.
// Las líneas bajo pedido no bloquean la emisión y las cotizaciones no mueven
// inventario. Cuenta la demanda acumulada si un producto aparece varias veces.
func (s *Service) DocumentStockIssues(ctx context.Context, doc domain.Document) ([]StockIssue, error) {
	if doc.Status != domain.DocBorrador || !doc.MovesStock() {
		return nil, nil
	}
	remaining := map[string]int{}
	var issues []StockIssue
	for _, line := range doc.Lines {
		if line.ItemKind != domain.ItemProduct || line.ProductID == "" {
			continue
		}
		available, ok := remaining[line.ProductID]
		if !ok {
			value, err := s.availableStock(ctx, line.ProductID)
			if err != nil {
				return nil, err
			}
			available = value
			remaining[line.ProductID] = value
		}
		if line.Fulfillment == domain.FulfillmentBackorder {
			take := line.Quantity
			if take > available {
				take = available
			}
			remaining[line.ProductID] = available - take
			continue
		}
		if available < line.Quantity {
			issues = append(issues, StockIssue{
				LineID:      line.ID,
				ProductID:   line.ProductID,
				ProductSKU:  line.ProductSKU,
				Description: line.Description,
				Requested:   line.Quantity,
				Available:   available,
			})
			remaining[line.ProductID] = 0
			continue
		}
		remaining[line.ProductID] = available - line.Quantity
	}
	return issues, nil
}

// BackorderSelection actualiza qué líneas de un borrador quedan bajo pedido.
type BackorderSelection struct {
	LineIDs      []string
	BackorderETA *time.Time
}

// SetDocumentBackorders marca o desmarca líneas de un borrador como bajo
// pedido. Primero limpia la selección anterior y luego aplica las líneas
// indicadas, para que desmarcar una casilla también funcione.
func (s *Service) SetDocumentBackorders(ctx context.Context, id string, in BackorderSelection) (domain.Document, error) {
	doc, err := s.st.GetDocument(ctx, id)
	if err != nil {
		return domain.Document{}, err
	}
	if doc.Status != domain.DocBorrador {
		return domain.Document{}, FieldErrors{"status": "Solo se editan las líneas bajo pedido de un borrador."}
	}

	selected := map[string]bool{}
	for _, lineID := range in.LineIDs {
		selected[strings.TrimSpace(lineID)] = true
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.Document{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`UPDATE document_lines SET fulfillment = 'stock'
		 WHERE document_id = ? AND item_kind = 'product'`, id); err != nil {
		return domain.Document{}, err
	}
	for lineID := range selected {
		if lineID == "" {
			continue
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE document_lines SET fulfillment = 'backorder'
			 WHERE id = ? AND document_id = ? AND item_kind = 'product'`, lineID, id)
		if err != nil {
			return domain.Document{}, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.Document{}, FieldErrors{"lines": "Una de las líneas no pertenece al documento o no es un producto."}
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE documents SET backorder_eta = ?, updated_at = ? WHERE id = ?`,
		nullDate(in.BackorderETA), formatTime(nowUTC()), id); err != nil {
		return domain.Document{}, err
	}
	if err := insertAudit(ctx, tx, "document", id, "backorder", nil, map[string]any{
		"lines": len(selected), "eta": formatDatePtr(in.BackorderETA),
	}); err != nil {
		return domain.Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Document{}, err
	}
	return s.st.GetDocument(ctx, id)
}

// FulfillBackorder descuenta stock de una unidad pendiente de entrega.
func (s *Service) FulfillBackorder(ctx context.Context, backorderID string, quantity int) (domain.PendingBackorder, error) {
	if quantity <= 0 {
		return domain.PendingBackorder{}, FieldErrors{"quantity": "La cantidad debe ser mayor que cero."}
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.PendingBackorder{}, err
	}
	defer tx.Rollback()

	var (
		documentID, documentNumber string
		productID                  string
		backorderStatus            string
		documentStatus             string
		total, fulfilled           int
	)
	err = tx.QueryRowContext(ctx, `
		SELECT b.document_id, d.internal_number, b.product_id, b.quantity,
		       b.fulfilled_quantity, b.status, d.status
		FROM document_backorders b
		JOIN documents d ON d.id = b.document_id
		WHERE b.id = ?`, backorderID).
		Scan(&documentID, &documentNumber, &productID, &total, &fulfilled,
			&backorderStatus, &documentStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PendingBackorder{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.PendingBackorder{}, err
	}
	if backorderStatus != domain.BackorderPending {
		return domain.PendingBackorder{}, FieldErrors{"status": "Este bajo pedido ya no está pendiente."}
	}
	if documentStatus == domain.DocAnulada || documentStatus == domain.DocBorrador {
		return domain.PendingBackorder{}, FieldErrors{"status": "El documento no admite entregas."}
	}
	remaining := total - fulfilled
	if quantity > remaining {
		return domain.PendingBackorder{}, FieldErrors{"quantity": "La cantidad supera lo pendiente."}
	}

	var trackLots int
	if err := tx.QueryRowContext(ctx,
		`SELECT track_lots FROM products WHERE id = ? AND deleted_at IS NULL`,
		productID).Scan(&trackLots); err != nil {
		return domain.PendingBackorder{}, err
	}
	docCtx := WithDocument(ctx, documentID)
	if trackLots == 1 {
		if _, err := applyFEFOTx(docCtx, tx, productID, quantity,
			domain.MovementOut, "Bajo pedido "+documentNumber, documentNumber); err != nil {
			return domain.PendingBackorder{}, err
		}
	} else {
		if _, err := applyMovementTx(docCtx, tx, productID, domain.MovementOut,
			-quantity, "Bajo pedido "+documentNumber, documentNumber, nil); err != nil {
			return domain.PendingBackorder{}, err
		}
	}

	now := formatTime(nowUTC())
	newFulfilled := fulfilled + quantity
	newStatus := domain.BackorderPending
	if newFulfilled >= total {
		newStatus = domain.BackorderFulfilled
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE document_backorders
		SET fulfilled_quantity = ?, status = ?, updated_at = ?
		WHERE id = ?`, newFulfilled, newStatus, now, backorderID); err != nil {
		return domain.PendingBackorder{}, err
	}
	if newStatus == domain.BackorderFulfilled {
		if _, err := tx.ExecContext(ctx, `
			UPDATE document_lines SET fulfillment = 'stock'
			WHERE id = (SELECT document_line_id FROM document_backorders WHERE id = ?)`,
			backorderID); err != nil {
			return domain.PendingBackorder{}, err
		}
	}
	if err := insertAudit(ctx, tx, "document", documentID, "backorder_fulfilled", nil,
		map[string]any{"backorder": backorderID, "quantity": quantity}); err != nil {
		return domain.PendingBackorder{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.PendingBackorder{}, err
	}
	return s.st.GetBackorder(ctx, backorderID)
}

// PendingBackorders lista todos los productos facturados bajo pedido.
func (s *Service) PendingBackorders(ctx context.Context) ([]domain.PendingBackorder, error) {
	return s.st.ListPendingBackorders(ctx)
}

// CancelDocument anula un documento. Las notas y facturas generan una nota de
// crédito que devuelve el stock a sus lotes originales.
func (s *Service) CancelDocument(ctx context.Context, id, reason string) (domain.Document, error) {
	doc, err := s.st.GetDocument(ctx, id)
	if err != nil {
		return domain.Document{}, err
	}
	if doc.Status == domain.DocAnulada {
		return domain.Document{}, FieldErrors{"status": "El documento ya está anulado."}
	}
	if doc.DocType == domain.DocPresupuesto {
		if _, err := s.st.DB().ExecContext(ctx,
			`UPDATE documents SET status = 'anulada', updated_at = ? WHERE id = ?`,
			formatTime(nowUTC()), id); err != nil {
			return domain.Document{}, err
		}
		return s.st.GetDocument(ctx, id)
	}
	if !doc.MovesStock() {
		return domain.Document{}, FieldErrors{"status": "Este documento no genera nota de crédito."}
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.Document{}, err
	}
	defer tx.Rollback()

	var prefix string
	var next int
	if err := tx.QueryRowContext(ctx,
		`SELECT prefix, next_number FROM document_series WHERE doc_type = 'nota_credito' LIMIT 1`).
		Scan(&prefix, &next); err != nil {
		return domain.Document{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE document_series SET next_number = ? WHERE doc_type = 'nota_credito'`, next+1); err != nil {
		return domain.Document{}, err
	}
	creditID := domain.NewID("doc")
	number := fmt.Sprintf("%s-%06d", prefix, next)
	now := formatTime(nowUTC())
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO documents (id, series_id, doc_type, status, customer_id,
			customer_name, customer_kind, customer_tax_id, customer_phone, customer_email,
			customer_address, origin_id, internal_number,
			fiscal_control, fiscal_status, currency, exchange_rate_micros, prices_include_tax,
			subtotal_net_usd_cents, tax_usd_cents, total_usd_cents, total_ves_cents,
			balance_usd_cents, notes, snapshot_json, issued_at, created_at, updated_at)
		VALUES (?, 'ser-nc', 'nota_credito', 'emitida', ?, ?, ?, ?, ?, ?, ?, ?, ?, '', 'no_fiscal',
			'USD', ?, ?, ?, ?, ?, ?, 0, ?, '', ?, ?, ?)`,
		creditID, nullString(doc.CustomerID), doc.CustomerName, doc.CustomerKind,
		doc.CustomerRIF, doc.CustomerPhone, doc.CustomerEmail, doc.CustomerAddress,
		id, number, nullMicrosPtr(doc.ExchangeRateMicros),
		boolToInt(doc.PricesIncludeTax), doc.SubtotalNetUSD, doc.TaxUSD, doc.TotalUSD,
		nullVESPtr(doc.TotalVES), strings.TrimSpace(reason), now, now, now); err != nil {
		return domain.Document{}, err
	}
	for i, line := range doc.Lines {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO document_lines (id, document_id, product_id, description, quantity,
				unit_price_usd_cents, discount_usd_cents, line_net_usd_cents,
				tax_kind, tax_rate_bp, tax_note, tax_usd_cents, line_total_usd_cents,
				cost_snapshot_usd_cents, sort_order, item_kind, fulfillment)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			domain.NewID("dln"), creditID, nullString(line.ProductID), line.Description,
			line.Quantity, line.UnitPriceUSD, line.DiscountUSD, line.LineNetUSD,
			line.TaxKind, line.TaxRateBP, line.TaxNote, line.TaxUSD,
			line.LineTotalUSD, line.CostSnapshot, i, line.ItemKind, domain.FulfillmentStock); err != nil {
			return domain.Document{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO document_relations (origin_id, target_id, relation_type, created_at)
		VALUES (?, ?, 'nota_credito', ?)`, id, creditID, now); err != nil {
		return domain.Document{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE documents SET status = 'anulada', balance_usd_cents = 0, updated_at = ? WHERE id = ?`,
		now, id); err != nil {
		return domain.Document{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE document_backorders SET status = 'anulado', updated_at = ?
		WHERE document_id = ? AND status <> 'anulado'`, now, id); err != nil {
		return domain.Document{}, err
	}

	// Devolver el stock exactamente a los lotes de donde salió.
	rows, err := tx.QueryContext(ctx, `
		SELECT product_id, lot_id, quantity FROM stock_movements
		WHERE document_id = ? AND quantity < 0`, id)
	if err != nil {
		return domain.Document{}, err
	}
	type reversal struct {
		productID string
		lotID     sql.NullString
		qty       int
	}
	var reversals []reversal
	for rows.Next() {
		var r reversal
		if err := rows.Scan(&r.productID, &r.lotID, &r.qty); err != nil {
			rows.Close()
			return domain.Document{}, err
		}
		reversals = append(reversals, r)
	}
	rows.Close()

	creditCtx := WithDocument(ctx, creditID)
	for _, r := range reversals {
		var lotID *string
		if r.lotID.Valid && r.lotID.String != "" {
			id := r.lotID.String
			lotID = &id
		}
		if _, err := applyMovementTx(creditCtx, tx, r.productID, domain.MovementIn,
			-r.qty, "Anulación "+doc.InternalNumber, number, lotID); err != nil {
			return domain.Document{}, err
		}
	}
	if err := insertAudit(ctx, tx, "document", id, "cancel", nil,
		map[string]any{"credit_note": number, "reason": reason}); err != nil {
		return domain.Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Document{}, err
	}
	return s.st.GetDocument(ctx, creditID)
}

// PaymentInput captura un abono.
type PaymentInput struct {
	Method    string
	Currency  string
	Amount    int64 // centavos de la moneda indicada
	Rate      *int64
	Reference string
}

// AddPayment registra un abono, calcula IGTF si está activo y actualiza saldo.
func (s *Service) AddPayment(ctx context.Context, documentID string, in PaymentInput) error {
	doc, err := s.st.GetDocument(ctx, documentID)
	if err != nil {
		return err
	}
	if doc.Status == domain.DocBorrador {
		return FieldErrors{"document": "Emite el documento antes de registrar pagos."}
	}
	if !doc.MovesStock() || doc.Status == domain.DocAnulada {
		return FieldErrors{"document": "Este documento no admite pagos."}
	}
	if doc.BalanceUSD <= 0 {
		return FieldErrors{"document": "El documento ya está pagado."}
	}
	if in.Amount <= 0 {
		return FieldErrors{"amount": "El monto debe ser mayor que cero."}
	}

	rateMicros := int64(0)
	if in.Rate != nil {
		rateMicros = *in.Rate
	}
	if rateMicros <= 0 {
		rateMicros = s.currentRateMicros(ctx)
	}
	usdApplied := in.Amount
	switch strings.ToUpper(strings.TrimSpace(in.Currency)) {
	case "USD":
	case "VES":
		if rateMicros <= 0 {
			return FieldErrors{"currency": "Falta la tasa para pagos en bolívares."}
		}
		usdApplied = roundDiv(in.Amount*1_000_000, rateMicros)
	default:
		return FieldErrors{"currency": "Moneda de pago no soportada."}
	}
	if usdApplied <= 0 {
		return FieldErrors{"amount": "El monto equivale a cero en USD."}
	}
	if usdApplied > doc.BalanceUSD {
		return FieldErrors{"amount": "El abono supera el saldo pendiente."}
	}

	settings, _ := s.Settings(ctx)
	igtfBP := 0
	igtfVES := int64(0)
	if settings.IGTFEnabled && !strings.EqualFold(in.Currency, "VES") {
		igtfBP = settings.IGTFRateBP
		amountVES := roundDiv(usdApplied*rateMicros, 1_000_000)
		igtfVES = roundDiv(amountVES*int64(igtfBP), 10000)
	}

	now := nowUTC()
	if _, err := s.st.DB().ExecContext(ctx, `
		INSERT INTO payments (id, document_id, method, currency, amount_cents,
			exchange_rate_micros, igtf_rate_bp, igtf_ves_cents, reference, paid_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		domain.NewID("pay"), documentID, strings.TrimSpace(in.Method),
		strings.ToUpper(strings.TrimSpace(in.Currency)), in.Amount, nullMicros(rateMicros),
		igtfBP, igtfVES, strings.TrimSpace(in.Reference), formatTime(now), formatTime(now)); err != nil {
		return err
	}
	balance := doc.BalanceUSD - usdApplied
	status := doc.Status
	if balance <= 0 {
		balance = 0
		status = domain.DocPagada
	}
	if _, err := s.st.DB().ExecContext(ctx,
		`UPDATE documents SET balance_usd_cents = ?, status = ?, updated_at = ? WHERE id = ?`,
		balance, status, formatTime(now), documentID); err != nil {
		return err
	}
	_ = s.auditRow(ctx, "document", documentID, "payment", nil, map[string]any{
		"amount_usd_cents": usdApplied, "currency": in.Currency, "igtf_ves_cents": igtfVES,
	})
	return nil
}

// Documents / GetDocument / Receivables delegan al store.
func (s *Service) Documents(ctx context.Context, f store.DocumentFilter) ([]domain.Document, error) {
	return s.st.ListDocuments(ctx, f)
}

func (s *Service) CountDocuments(ctx context.Context, f store.DocumentFilter) (int, error) {
	return s.st.CountDocuments(ctx, f)
}

func (s *Service) Document(ctx context.Context, id string) (domain.Document, error) {
	return s.st.GetDocument(ctx, id)
}

func (s *Service) Receivables(ctx context.Context) ([]domain.Document, error) {
	return s.st.Receivables(ctx)
}

// ---- helpers ----

func (s *Service) taxRateBP(ctx context.Context, kind string) int {
	var bp int
	if err := s.st.DB().QueryRowContext(ctx,
		`SELECT rate_bp FROM tax_kinds WHERE code = ?`, kind).Scan(&bp); err == nil {
		return bp
	}
	settings, _ := s.Settings(ctx)
	return settings.IVARateBP
}

func (s *Service) currentRateMicros(ctx context.Context) int64 {
	if current, err := s.st.CurrentRate(ctx); err == nil && current.Rate > 0 {
		return int64(current.Rate*1_000_000 + 0.5)
	}
	return 0
}

func vesCents(usdCents, rateMicros int64) int64 {
	if rateMicros <= 0 {
		return 0
	}
	return roundDiv(usdCents*rateMicros, 1_000_000)
}

func roundDiv(a, b int64) int64 {
	if b <= 0 {
		return 0
	}
	if a >= 0 {
		return (a + b/2) / b
	}
	return -((-a + b/2) / b)
}

func nullString(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return strings.TrimSpace(v)
}

func nullDate(v *time.Time) any {
	if v == nil || v.IsZero() {
		return nil
	}
	return v.Format("2006-01-02")
}

func formatDatePtr(v *time.Time) string {
	if v == nil || v.IsZero() {
		return ""
	}
	return v.Format("2006-01-02")
}

func nullMicros(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

func nullMicrosPtr(v *int64) any {
	if v == nil || *v <= 0 {
		return nil
	}
	return *v
}

func nullVES(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

func nullVESPtr(v *int64) any {
	if v == nil || *v <= 0 {
		return nil
	}
	return *v
}

func loadLinesTx(ctx context.Context, tx *sql.Tx, documentID string) ([]domain.DocumentLine, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, document_id, COALESCE(product_id, ''), description, quantity,
		       unit_price_usd_cents, discount_usd_cents, line_net_usd_cents,
		       tax_kind, tax_rate_bp, tax_note, tax_usd_cents, line_total_usd_cents,
		       cost_snapshot_usd_cents, sort_order, item_kind, fulfillment
		FROM document_lines WHERE document_id = ? ORDER BY sort_order`, documentID)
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
		if err := rows.Scan(&l.ID, &l.DocumentID, &l.ProductID, &l.Description, &l.Quantity,
			&l.UnitPriceUSD, &l.DiscountUSD, &l.LineNetUSD, &l.TaxKind, &l.TaxRateBP,
			&l.TaxNote, &l.TaxUSD, &l.LineTotalUSD, &cost, &l.SortOrder,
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
