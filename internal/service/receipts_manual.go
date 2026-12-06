package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/store"
)

// ManualReceiptInput es la factura capturada a mano, sin pasar por Gemini.
type ManualReceiptInput struct {
	Header ReceiptHeaderInput
	Items  []ReceiptItemInput
}

type manualReceiptItem struct {
	ProductID  string
	CategoryID string
	Name       string
	ItemCode   string
	Quantity   int
	Unit       string
	Price      *int64
	LineTotal  *int64
	Notes      string
	LinkAction string
}

// CreateManualReceipt registra una factura capturada manualmente como
// importación pendiente, lista para revisar o confirmar.
func (s *Service) CreateManualReceipt(ctx context.Context, in ManualReceiptInput) (domain.ReceiptImport, error) {
	header, err := validateHeader(in.Header)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	header.Currency = normalizeCurrency(header.Currency)
	if header.Currency == "" {
		header.Currency = "USD"
	}
	if header.Currency != "USD" {
		return domain.ReceiptImport{}, FieldErrors{"currency": "El modo manual registra los montos en USD. Convierte la factura antes de guardarla."}
	}

	var supplier domain.Supplier
	if strings.TrimSpace(header.SupplierID) != "" {
		supplier, err = s.Supplier(ctx, header.SupplierID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return domain.ReceiptImport{}, FieldErrors{"supplier_id": "El proveedor seleccionado no existe."}
			}
			return domain.ReceiptImport{}, err
		}
	} else {
		if strings.TrimSpace(header.Vendor) == "" {
			return domain.ReceiptImport{}, FieldErrors{"vendor": "Selecciona un proveedor o escribe su nombre."}
		}
		id, err := s.EnsureSupplier(ctx, header.Vendor, header.VendorTaxID, header.VendorContact)
		if err != nil {
			return domain.ReceiptImport{}, err
		}
		supplier, err = s.Supplier(ctx, id)
		if err != nil {
			return domain.ReceiptImport{}, err
		}
	}
	header.SupplierID = supplier.ID
	header.Vendor = supplier.Name
	header.VendorTaxID = supplier.TaxID
	header.VendorContact = supplier.Contact

	items, err := s.prepareManualItems(ctx, in.Items)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if len(items) == 0 {
		return domain.ReceiptImport{}, FieldErrors{"items": "Agrega al menos un producto a la factura."}
	}

	var dateValue any
	if header.ReceiptDate != "" {
		t, err := parseReceiptDate(header.ReceiptDate)
		if err != nil {
			return domain.ReceiptImport{}, err
		}
		if t != nil {
			dateValue = formatTime(*t)
		}
	}

	importID := domain.NewID("rimp")
	now := formatTime(nowUTC())
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO receipt_imports
			(id, status, stage, progress, supplier_id, vendor, vendor_tax_id, vendor_contact,
			 invoice_number, currency, receipt_date, subtotal_usd_cents, tax_usd_cents,
			 total_usd_cents, notes, image_paths, product_count, model, created_at)
		VALUES (?, 'pendiente', 'done', 100, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, 'manual', ?)`,
		importID, supplier.ID, header.Vendor, header.VendorTaxID, header.VendorContact,
		header.InvoiceNumber, header.Currency, dateValue, header.SubtotalUSDCents,
		header.TaxUSDCents, header.TotalUSDCents, header.Notes, len(items), now); err != nil {
		return domain.ReceiptImport{}, fmt.Errorf("registrar factura manual: %w", err)
	}

	for _, it := range items {
		var category any
		if it.CategoryID != "" {
			category = it.CategoryID
		}
		var product any
		if it.ProductID != "" {
			product = it.ProductID
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO receipt_import_items
				(id, import_id, product_id, category_id, name, item_code, quantity, unit,
				 unit_price_usd_cents, line_total_usd_cents, notes, status, link_action,
				 link_product_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pendiente', ?, ?, ?)`,
			domain.NewID("ritm"), importID, product, category, it.Name, it.ItemCode,
			it.Quantity, it.Unit, it.Price, it.LineTotal, it.Notes, it.LinkAction,
			product, now); err != nil {
			return domain.ReceiptImport{}, fmt.Errorf("guardar ítem manual: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.ReceiptImport{}, err
	}

	if err := s.auditRow(ctx, "receipt_import", importID, "create_manual", nil, map[string]any{
		"supplier_id": supplier.ID, "invoice": header.InvoiceNumber, "items": len(items),
	}); err != nil {
		return domain.ReceiptImport{}, err
	}
	s.log.Info("importación manual registrada", "import", importID,
		"proveedor", supplier.Name, "items", len(items))
	return s.st.GetReceiptImport(ctx, importID)
}

func (s *Service) prepareManualItems(ctx context.Context, inputs []ReceiptItemInput) ([]manualReceiptItem, error) {
	errs := FieldErrors{}
	out := make([]manualReceiptItem, 0, len(inputs))
	for i, in := range inputs {
		name := strings.TrimSpace(in.Name)
		productID := strings.TrimSpace(in.LinkProductID)
		if name == "" && productID == "" && strings.TrimSpace(in.Notes) == "" {
			continue
		}
		quantity := in.Quantity
		if quantity <= 0 {
			errs[fmt.Sprintf("qty_%d", i)] = "La cantidad debe ser mayor que cero."
			continue
		}
		price := in.UnitPriceUSDCents
		lineTotal := in.LineTotalUSDCents
		if lineTotal == nil && price != nil {
			v := int64(quantity) * *price
			lineTotal = &v
		}

		linkAction := normalizeLinkAction(in.LinkAction)
		item := manualReceiptItem{
			Name:       name,
			ItemCode:   strings.TrimSpace(in.ItemCode),
			Quantity:   quantity,
			Unit:       strings.TrimSpace(in.Unit),
			Price:      price,
			LineTotal:  lineTotal,
			Notes:      strings.TrimSpace(in.Notes),
			LinkAction: linkAction,
		}
		if linkAction == "existing" || productID != "" {
			if productID == "" {
				errs[fmt.Sprintf("product_%d", i)] = "Selecciona el producto existente."
				continue
			}
			product, err := s.st.GetProduct(ctx, productID)
			if err != nil {
				errs[fmt.Sprintf("product_%d", i)] = "El producto seleccionado ya no está disponible."
				continue
			}
			item.ProductID = product.ID
			item.LinkAction = "existing"
			item.CategoryID = product.CategoryID
			if item.Name == "" {
				item.Name = product.Name
			}
		} else {
			item.LinkAction = "new"
			if item.Name == "" {
				errs[fmt.Sprintf("name_%d", i)] = "Escribe el nombre del producto nuevo."
				continue
			}
			categoryID := strings.TrimSpace(in.CategoryID)
			if categoryID != "" {
				if _, err := s.st.GetCategory(ctx, categoryID); err != nil {
					if errors.Is(err, store.ErrNotFound) {
						errs[fmt.Sprintf("category_%d", i)] = "La categoría seleccionada no existe."
						continue
					}
					return nil, err
				}
				item.CategoryID = categoryID
			}
		}
		out = append(out, item)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// ConfirmReceiptByStoredDecisions confirma una importación usando las
// decisiones que ya quedaron guardadas en sus ítems.
func (s *Service) ConfirmReceiptByStoredDecisions(ctx context.Context, importID string) (domain.ReceiptImport, error) {
	items, err := s.st.ListReceiptItems(ctx, importID)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	decisions := make(map[string]ReceiptItemDecision, len(items))
	for _, it := range items {
		if it.Status != "pendiente" {
			continue
		}
		decisions[it.ID] = ReceiptItemDecision{
			CategoryID:    it.CategoryIDValue(),
			LinkAction:    it.LinkAction,
			LinkProductID: it.LinkProductIDValue(),
		}
	}
	return s.ConfirmReceiptImport(ctx, importID, decisions)
}

// ReceiptPrompt expone el prompt de extracción para copiarlo desde la web.
func ReceiptPrompt() string { return receiptPrompt }

type parsedReceiptData struct {
	Vendor        string
	VendorTaxID   string
	VendorContact string
	InvoiceNumber string
	Currency      string
	Notes         string
	ReceiptDate   any
	RateMicros    int64
	Subtotal      *int64
	Tax           *int64
	Total         *int64
	Items         []parsedReceiptItem
}

func (s *Service) normalizeParsedReceipt(ctx context.Context, parsed geminiReceipt) (parsedReceiptData, error) {
	currency := normalizeCurrency(parsed.Currency)
	var receiptDate any
	var receiptTime *time.Time
	if parsed.ReceiptDate != "" {
		if t, err := parseReceiptDate(parsed.ReceiptDate); err == nil && t != nil {
			receiptTime = t
			receiptDate = formatTime(*t)
		}
	}
	var rateMicros int64
	if currency != "USD" {
		rateMicros = s.rateMicrosForDate(ctx, receiptTime)
		if rateMicros <= 0 {
			return parsedReceiptData{}, fmt.Errorf("no hay tasa de cambio configurada para convertir una factura en %s", currency)
		}
	}
	items := make([]parsedReceiptItem, 0, len(parsed.Items))
	for _, it := range parsed.Items {
		name := strings.TrimSpace(it.Name)
		if name == "" {
			continue
		}
		qty := it.Quantity
		if qty <= 0 {
			qty = 1
		}
		price := centsFromCurrency(it.UnitPriceUSD, currency, rateMicros, false)
		lineTotal := centsFromCurrency(it.LineTotalUSD, currency, rateMicros, true)
		if lineTotal == nil && price != nil {
			v := int64(qty) * *price
			lineTotal = &v
		}
		items = append(items, parsedReceiptItem{
			Name:       name,
			ItemCode:   strings.TrimSpace(it.ItemCode),
			Quantity:   qty,
			Unit:       strings.TrimSpace(it.Unit),
			PriceCents: price,
			LineTotal:  lineTotal,
			Notes:      strings.TrimSpace(it.Notes),
		})
	}
	if len(items) == 0 {
		return parsedReceiptData{}, fmt.Errorf("la respuesta no contiene ítems con nombre")
	}
	return parsedReceiptData{
		Vendor:        strings.TrimSpace(parsed.Vendor),
		VendorTaxID:   strings.TrimSpace(parsed.VendorTaxID),
		VendorContact: strings.TrimSpace(parsed.VendorContact),
		InvoiceNumber: strings.TrimSpace(parsed.InvoiceNumber),
		Currency:      currency,
		Notes:         strings.TrimSpace(parsed.Notes),
		ReceiptDate:   receiptDate,
		RateMicros:    rateMicros,
		Subtotal:      centsFromCurrency(parsed.SubtotalUSD, currency, rateMicros, true),
		Tax:           centsFromCurrency(parsed.TaxUSD, currency, rateMicros, true),
		Total:         centsFromCurrency(parsed.TotalUSD, currency, rateMicros, true),
		Items:         items,
	}, nil
}

func (s *Service) saveParsedReceipt(ctx context.Context, importID string, data parsedReceiptData, raw, model, attemptsJSON string) (domain.ReceiptImport, error) {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM receipt_import_items WHERE import_id = ? AND status = 'pendiente'`, importID); err != nil {
		return domain.ReceiptImport{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE receipt_imports
		SET status = 'pendiente', stage = 'done', progress = 100, active_model = '',
		    vendor = ?, vendor_tax_id = ?, vendor_contact = ?, invoice_number = ?,
		    currency = ?, exchange_rate_micros = ?, receipt_date = ?, subtotal_usd_cents = ?,
		    tax_usd_cents = ?, total_usd_cents = ?, notes = ?, raw_response = ?,
		    error_message = NULL, product_count = ?, model = ?, attempts = ?
		WHERE id = ?`,
		data.Vendor, data.VendorTaxID, data.VendorContact, data.InvoiceNumber,
		data.Currency, nullIfZero(data.RateMicros), data.ReceiptDate, data.Subtotal,
		data.Tax, data.Total, data.Notes, raw, len(data.Items), model, attemptsJSON, importID); err != nil {
		return domain.ReceiptImport{}, err
	}
	now := formatTime(nowUTC())
	for _, it := range data.Items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO receipt_import_items
				(id, import_id, name, item_code, quantity, unit, unit_price_usd_cents,
				 line_total_usd_cents, notes, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pendiente', ?)`,
			domain.NewID("ritm"), importID, it.Name, it.ItemCode, it.Quantity, it.Unit,
			it.PriceCents, it.LineTotal, it.Notes, now); err != nil {
			return domain.ReceiptImport{}, fmt.Errorf("guardar ítem del recibo: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.ReceiptImport{}, err
	}
	return s.st.GetReceiptImport(ctx, importID)
}

// CreateReceiptFromJSON crea una importación pendiente a partir de una
// respuesta JSON pegada manualmente.
func (s *Service) CreateReceiptFromJSON(ctx context.Context, raw string) (domain.ReceiptImport, error) {
	parsed, err := decodeReceiptJSON(raw)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	data, err := s.normalizeParsedReceipt(ctx, parsed)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	importID := domain.NewID("rimp")
	if _, err := s.st.DB().ExecContext(ctx, `
		INSERT INTO receipt_imports (id, status, stage, progress, image_paths, created_at)
		VALUES (?, 'pendiente', 'done', 100, '[]', ?)`,
		importID, formatTime(nowUTC())); err != nil {
		return domain.ReceiptImport{}, fmt.Errorf("registrar respuesta manual: %w", err)
	}
	imp, err := s.saveParsedReceipt(ctx, importID, data, strings.TrimSpace(raw), "pegado manual", "[]")
	if err != nil {
		_, _ = s.st.DB().ExecContext(ctx, `DELETE FROM receipt_imports WHERE id = ?`, importID)
		return domain.ReceiptImport{}, err
	}
	return imp, nil
}

// FillReceiptFromJSON rellena una importación fallida con una respuesta JSON
// pegada manualmente, conservando sus fotos y su evidencia previa.
func (s *Service) FillReceiptFromJSON(ctx context.Context, importID, raw string) (domain.ReceiptImport, error) {
	imp, err := s.st.GetReceiptImport(ctx, importID)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if imp.Processing() {
		return domain.ReceiptImport{}, FieldErrors{"status": "Espera a que termine el análisis antes de pegar una respuesta."}
	}
	if imp.Status == "confirmado" {
		return domain.ReceiptImport{}, FieldErrors{"status": "La importación ya fue confirmada."}
	}
	parsed, err := decodeReceiptJSON(raw)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	data, err := s.normalizeParsedReceipt(ctx, parsed)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	return s.saveParsedReceipt(ctx, importID, data, strings.TrimSpace(raw), "pegado manual", "[]")
}

func decodeReceiptJSON(raw string) (geminiReceipt, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return geminiReceipt{}, FieldErrors{"raw_response": "Pega la respuesta JSON del chat."}
	}
	if strings.HasPrefix(text, "```") {
		text = strings.TrimPrefix(text, "```json")
		text = strings.TrimPrefix(text, "```")
		text = strings.TrimSuffix(text, "```")
		text = strings.TrimSpace(text)
	}
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return geminiReceipt{}, FieldErrors{"raw_response": "No se encontró un objeto JSON en la respuesta pegada."}
	}
	text = text[start : end+1]
	var parsed geminiReceipt
	if err := jsonUnmarshal(text, &parsed); err != nil {
		return geminiReceipt{}, FieldErrors{"raw_response": "La respuesta pegada no es JSON válido."}
	}
	if len(parsed.Items) == 0 {
		return geminiReceipt{}, FieldErrors{"raw_response": "La respuesta no contiene productos."}
	}
	return parsed, nil
}

// jsonUnmarshal se mantiene en una función para poder probar el mensaje
// amigable sin exponer detalles del decodificador.
func jsonUnmarshal(text string, target any) error {
	return json.Unmarshal([]byte(text), target)
}
