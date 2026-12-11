package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/secret"
)

// Claves de ajustes relacionadas con Gemini.
const (
	SettingGeminiKey   = "gemini_api_key"
	SettingGeminiModel = "gemini_model"
)

// MaxImagesPerImport límite de fotos por recibo.
const MaxImagesPerImport = 4

// geminiTotalBudget acota el tiempo total de la cadena de modelos.
const geminiTotalBudget = 150 * time.Second

// receiptPrompt instrucción estricta para que Gemini devuelva solo JSON.
const receiptPrompt = `Analiza la imagen de un recibo o factura de compra de equipos o insumos quirúrgicos y extrae los datos de la factura y sus productos.

Reglas estrictas:
1. Responde EXCLUSIVAMENTE con un objeto JSON válido: sin markdown, sin bloques de código, sin explicaciones ni texto adicional.
2. No inventes datos: si un campo no es legible o no existe en el recibo, usa null (para precios y totales) o cadena vacía.
3. unit_price_usd y line_total_usd SOLO se llenan si el precio está expresado explícitamente en dólares estadounidenses (USD, US$, $US). Si el precio está en otra moneda o es ilegible, usa null.
4. subtotal_usd, tax_usd y total_usd SOLO se llenan si están explícitamente en dólares estadounidenses; si no, usa null.
5. quantity debe ser un entero mayor que cero; si el recibo no lo indica, usa 1.
6. name es obligatorio y transcribe la descripción tal como aparece en el recibo.
7. item_code es el código, referencia o número de parte del producto tal como aparece en la factura; cadena vacía si no hay.
8. unit es la unidad de medida visible (unidad, caja, par, bolsa, etc.); cadena vacía si no hay.
9. notes: marca, modelo, presentación o cualquier referencia visible del ítem; cadena vacía si no hay.
10. vendor: nombre del comercio o proveedor; vendor_tax_id: RIF/CIF/NIT si aparece; vendor_contact: dirección o teléfono visible.
11. invoice_number: número de factura o recibo; cadena vacía si no es legible.
12. receipt_date: fecha del recibo en formato YYYY-MM-DD; cadena vacía si no es legible.
13. currency: código ISO de la moneda de la factura (USD, VES, EUR, etc.); si no es legible, usa USD.
14. notes de la factura: observaciones generales visibles; cadena vacía si no hay.

Formato exacto requerido:
{"vendor":"string","vendor_tax_id":"string","vendor_contact":"string","invoice_number":"string","receipt_date":"YYYY-MM-DD","currency":"USD","subtotal_usd":null,"tax_usd":null,"total_usd":null,"notes":"string","items":[{"name":"string","item_code":"string","quantity":1,"unit":"string","unit_price_usd":null,"line_total_usd":null,"notes":"string"}]}`

// geminiReceipt es el esquema que se le exige a Gemini.
type geminiReceipt struct {
	Vendor        string   `json:"vendor"`
	VendorTaxID   string   `json:"vendor_tax_id"`
	VendorContact string   `json:"vendor_contact"`
	InvoiceNumber string   `json:"invoice_number"`
	ReceiptDate   string   `json:"receipt_date"`
	Currency      string   `json:"currency"`
	SubtotalUSD   *float64 `json:"subtotal_usd"`
	TaxUSD        *float64 `json:"tax_usd"`
	TotalUSD      *float64 `json:"total_usd"`
	Notes         string   `json:"notes"`
	Items         []struct {
		Name         string   `json:"name"`
		ItemCode     string   `json:"item_code"`
		Quantity     int      `json:"quantity"`
		Unit         string   `json:"unit"`
		UnitPriceUSD *float64 `json:"unit_price_usd"`
		LineTotalUSD *float64 `json:"line_total_usd"`
		Notes        string   `json:"notes"`
	} `json:"items"`
}

// StartReceiptImport valida las fotos y la key, y registra la importación en
// estado "queued" para que el procesamiento pueda correr en segundo plano.
func (s *Service) StartReceiptImport(ctx context.Context, images []ReceiptImage) (domain.ReceiptImport, error) {
	images, err := validateReceiptImages(images)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	apiKey, err := s.geminiKey(ctx)
	if err != nil {
		return domain.ReceiptImport{}, FieldErrors{"gemini_api_key": err.Error()}
	}
	if apiKey == "" {
		return domain.ReceiptImport{}, FieldErrors{"gemini_api_key": "Configura tu API key de Gemini en la página de Ajustes antes de importar recibos."}
	}

	importID := domain.NewID("rimp")
	paths, err := json.Marshal(imageNames(images))
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if _, err := s.st.DB().ExecContext(ctx, `
		INSERT INTO receipt_imports (id, status, stage, progress, image_paths, created_at)
		VALUES (?, 'pendiente', 'queued', 5, ?, ?)`,
		importID, string(paths), formatTime(nowUTC())); err != nil {
		return domain.ReceiptImport{}, fmt.Errorf("registrar importación: %w", err)
	}
	s.log.Info("importación: solicitud registrada",
		"import", importID, "fotos", len(images))
	return s.st.GetReceiptImport(ctx, importID)
}

// ProcessReceiptImport ejecuta el análisis de una importación ya registrada.
// Está pensado para correr en una goroutine con un contexto propio.
func (s *Service) ProcessReceiptImport(ctx context.Context, importID string, images []ReceiptImage) {
	imp, err := s.processGemini(ctx, importID, images)
	if err != nil {
		s.log.Error("importación: análisis fallido",
			"import", importID, "error", err, "intentos", len(imp.Attempts))
		return
	}
	s.log.Info("importación: análisis completado",
		"import", importID, "estado", imp.Status, "items", imp.ProductCount,
		"modelo", imp.Model, "intentos", imp.AttemptCount())
}

// CreateReceiptImport ejecuta el flujo completo de forma síncrona (tests y
// usos puntuales). La web usa StartReceiptImport + ProcessReceiptImport para
// mostrar la barra de progreso.
func (s *Service) CreateReceiptImport(ctx context.Context, images []ReceiptImage) (domain.ReceiptImport, error) {
	imp, err := s.StartReceiptImport(ctx, images)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	imp, err = s.processGemini(ctx, imp.ID, images)
	// La auditoría registra también los intentos fallidos.
	if auditErr := s.auditRow(ctx, "receipt_import", imp.ID, "create",
		nil, map[string]any{"images": imageNames(images), "status": imp.Status, "model": imp.Model}); auditErr != nil {
		return imp, auditErr
	}
	if err != nil {
		return imp, err
	}
	return imp, nil
}

// PrepareReceiptRetry valida y deja una importación fallida lista para
// reprocesarse (estado "queued"). El handler lanza ProcessReceiptImport.
func (s *Service) PrepareReceiptRetry(ctx context.Context, importID string, images []ReceiptImage) (domain.ReceiptImport, error) {
	imp, err := s.st.GetReceiptImport(ctx, importID)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if imp.Processing() {
		return domain.ReceiptImport{}, FieldErrors{"status": "El análisis de este recibo ya está en curso."}
	}
	if imp.Status != "fallido" {
		return domain.ReceiptImport{}, FieldErrors{"status": "Solo se pueden reintentar importaciones fallidas."}
	}
	images, err = validateReceiptImages(images)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	apiKey, err := s.geminiKey(ctx)
	if err != nil {
		return domain.ReceiptImport{}, FieldErrors{"gemini_api_key": err.Error()}
	}
	if apiKey == "" {
		return domain.ReceiptImport{}, FieldErrors{"gemini_api_key": "Falta configurar la API key de Gemini."}
	}
	if _, err := s.st.DB().ExecContext(ctx,
		`DELETE FROM receipt_import_items WHERE import_id = ? AND status = 'pendiente'`, importID); err != nil {
		return domain.ReceiptImport{}, err
	}
	if _, err := s.st.DB().ExecContext(ctx, `
		UPDATE receipt_imports
		SET status = 'pendiente', stage = 'queued', progress = 5, active_model = '',
		    vendor = '', vendor_tax_id = '', vendor_contact = '', invoice_number = '',
		    currency = 'USD', subtotal_usd_cents = NULL, tax_usd_cents = NULL,
		    total_usd_cents = NULL, notes = '', receipt_date = NULL,
		    error_message = NULL, attempts = '[]', raw_response = NULL, model = ''
		WHERE id = ?`, importID); err != nil {
		return domain.ReceiptImport{}, err
	}
	s.log.Info("importación: reintento solicitado", "import", importID)
	return s.st.GetReceiptImport(ctx, importID)
}

// RetryReceiptImport reintenta de forma síncrona (tests y compatibilidad).
func (s *Service) RetryReceiptImport(ctx context.Context, importID string, images []ReceiptImage) (domain.ReceiptImport, error) {
	if _, err := s.PrepareReceiptRetry(ctx, importID, images); err != nil {
		return domain.ReceiptImport{}, err
	}
	imp, err := s.processGemini(ctx, importID, images)
	if auditErr := s.auditRow(ctx, "receipt_import", importID, "retry",
		map[string]string{"status": "fallido"}, map[string]string{"status": imp.Status}); auditErr != nil {
		return imp, auditErr
	}
	if err != nil {
		return imp, err
	}
	return imp, nil
}

// progressStage traduce un evento del cliente Gemini a stage + porcentaje.
func progressStage(p GeminiProgress) (string, int) {
	var stage string
	var progress int
	switch p.Kind {
	case "request_start":
		stage = "requesting"
		progress = 15 + (p.Attempt-1)*20
	case "request_failed":
		stage = "requesting"
		progress = 15 + (p.Attempt-1)*20 + 8
	case "retry_wait":
		stage = "retrying"
		progress = 10 + (p.Attempt-1)*20
	case "request_ok":
		stage = "parsing"
		progress = 90
	default:
		stage = "requesting"
		progress = 10
	}
	if progress < 5 {
		progress = 5
	}
	if progress > 95 {
		progress = 95
	}
	return stage, progress
}

// reportProgress persiste el avance y lo registra en el log del terminal.
func (s *Service) reportProgress(ctx context.Context, importID string, p GeminiProgress) {
	stage, progress := progressStage(p)
	attemptsJSON, _ := json.Marshal(p.Attempts)
	active := p.Model
	if p.Kind == "retry_wait" && p.NextModel != "" {
		active = p.NextModel
	}
	if _, err := s.st.DB().ExecContext(ctx, `
		UPDATE receipt_imports
		SET stage = ?, active_model = ?, progress = ?, attempts = ?
		WHERE id = ?`, stage, active, progress, string(attemptsJSON), importID); err != nil {
		s.log.Warn("importación: no se pudo guardar el progreso", "import", importID, "err", err)
		return
	}

	switch p.Kind {
	case "request_start":
		s.log.Info("gemini: petición enviada",
			"import", importID, "modelo", p.Model,
			"intento", fmt.Sprintf("%d/%d", p.Attempt, p.Total), "progreso", progress)
	case "request_failed":
		last := domain.ReceiptAttempt{}
		if len(p.Attempts) > 0 {
			last = p.Attempts[len(p.Attempts)-1]
		}
		s.log.Warn("gemini: modelo falló; se probará otro si es reintentable",
			"import", importID, "modelo", p.Model,
			"intento", fmt.Sprintf("%d/%d", p.Attempt, p.Total),
			"codigo", last.Code, "estado", last.Status, "motivo", last.Message,
			"siguiente", p.NextModel)
	case "retry_wait":
		s.log.Info("gemini: reintentando con modelo alternativo",
			"import", importID, "siguiente", p.NextModel,
			"intento", fmt.Sprintf("%d/%d", p.Attempt, p.Total))
	case "request_ok":
		s.log.Info("gemini: respuesta recibida",
			"import", importID, "modelo", p.Model,
			"intento", fmt.Sprintf("%d/%d", p.Attempt, p.Total))
	}
}

// processGemini ejecuta la cadena de modelos, persiste el progreso en vivo y
// guarda el resultado sobre la importación.
func (s *Service) processGemini(ctx context.Context, importID string, images []ReceiptImage) (domain.ReceiptImport, error) {
	apiKey, err := s.geminiKey(ctx)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	chain, err := s.GeminiModelChain(ctx)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	s.log.Info("importación: análisis iniciado",
		"import", importID, "fotos", len(images), "cadena", strings.Join(chain, " → "))

	callCtx, cancel := context.WithTimeout(ctx, geminiTotalBudget)
	defer cancel()
	onProgress := func(p GeminiProgress) { s.reportProgress(ctx, importID, p) }

	result, callErr := s.gemini.ExtractReceipt(callCtx, apiKey, receiptPrompt, images, chain, onProgress)
	attemptsJSON, _ := json.Marshal(result.Attempts)

	fail := func(e error) (domain.ReceiptImport, error) {
		// La escritura usa el contexto original (el de la llamada puede estar vencido).
		_, _ = s.st.DB().ExecContext(ctx, `
			UPDATE receipt_imports
			SET status = 'fallido', stage = 'done', progress = 100, active_model = '',
			    error_message = ?, raw_response = ?, model = ?, attempts = ?
			WHERE id = ?`, e.Error(), result.Raw, result.Model, string(attemptsJSON), importID)
		imp, getErr := s.st.GetReceiptImport(ctx, importID)
		if getErr != nil {
			return domain.ReceiptImport{ID: importID, Status: "fallido", Stage: "done", Progress: 100,
				Model: result.Model, Attempts: result.Attempts}, e
		}
		return imp, e
	}
	if callErr != nil {
		return fail(callErr)
	}
	// En fallos de parseo/semánticos, el texto devuelto es la evidencia cruda.
	result.Raw = result.Text

	var parsed geminiReceipt
	if err := json.Unmarshal([]byte(result.Text), &parsed); err != nil {
		return fail(fmt.Errorf("la respuesta de Gemini no es JSON válido: %v", err))
	}
	if len(parsed.Items) == 0 {
		return fail(fmt.Errorf("Gemini no detectó productos en el recibo"))
	}

	currency := normalizeCurrency(parsed.Currency)

	// La fecha del recibo se necesita antes de convertir: la tasa aplicable es
	// la vigente en esa fecha, no la de hoy.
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
			return fail(fmt.Errorf("no hay tasa de cambio configurada para convertir una factura en %s", currency))
		}
	}

	subtotal := centsFromCurrency(parsed.SubtotalUSD, currency, rateMicros, true)
	tax := centsFromCurrency(parsed.TaxUSD, currency, rateMicros, true)
	total := centsFromCurrency(parsed.TotalUSD, currency, rateMicros, true)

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
		return fail(fmt.Errorf("Gemini no devolvió ítems con nombre"))
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		UPDATE receipt_imports
		SET status = 'pendiente', stage = 'done', progress = 100, active_model = '',
		    vendor = ?, vendor_tax_id = ?, vendor_contact = ?, invoice_number = ?,
		    currency = ?, exchange_rate_micros = ?, receipt_date = ?, subtotal_usd_cents = ?, tax_usd_cents = ?,
		    total_usd_cents = ?, notes = ?, raw_response = ?, error_message = NULL,
		    product_count = ?, model = ?, attempts = ?
		WHERE id = ?`,
		strings.TrimSpace(parsed.Vendor), strings.TrimSpace(parsed.VendorTaxID),
		strings.TrimSpace(parsed.VendorContact), strings.TrimSpace(parsed.InvoiceNumber),
		currency, nullIfZero(rateMicros), receiptDate, subtotal, tax, total, strings.TrimSpace(parsed.Notes),
		result.Text, len(items), result.Model, string(attemptsJSON), importID); err != nil {
		return domain.ReceiptImport{}, err
	}
	for _, it := range items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO receipt_import_items
				(id, import_id, name, item_code, quantity, unit, unit_price_usd_cents,
				 line_total_usd_cents, notes, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pendiente', ?)`,
			domain.NewID("ritm"), importID, it.Name, it.ItemCode, it.Quantity, it.Unit,
			it.PriceCents, it.LineTotal, it.Notes, formatTime(nowUTC())); err != nil {
			return domain.ReceiptImport{}, fmt.Errorf("guardar ítem del recibo: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.ReceiptImport{}, err
	}
	return s.st.GetReceiptImport(ctx, importID)
}

// RecoverStaleImports marca como fallidas las importaciones que quedaron a
// medias por un reinicio del servidor, para que puedan reintentarse.
func (s *Service) RecoverStaleImports(ctx context.Context) (int, error) {
	res, err := s.st.DB().ExecContext(ctx, `
		UPDATE receipt_imports
		SET status = 'fallido', stage = 'done', progress = 100, active_model = '',
		    error_message = 'El análisis se interrumpió por un reinicio del servidor. Reintenta la importación.'
		WHERE stage <> 'done'`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.log.Warn("importaciones interrumpidas marcadas como fallidas", "cantidad", n)
	}
	return int(n), nil
}

type parsedReceiptItem struct {
	Name       string
	ItemCode   string
	Quantity   int
	Unit       string
	PriceCents *int64
	LineTotal  *int64
	Notes      string
}

// ReceiptHeaderInput es la cabecera editable de la factura digitalizada.
type ReceiptHeaderInput struct {
	SupplierID       string
	Vendor           string
	VendorTaxID      string
	VendorContact    string
	InvoiceNumber    string
	ReceiptDate      string // texto libre; se valida como fecha
	Currency         string
	SubtotalUSDCents *int64
	TaxUSDCents      *int64
	TotalUSDCents    *int64
	Notes            string
}

// ReceiptItemInput es la edición de un ítem en la bandeja.
type ReceiptItemInput struct {
	ID                string
	Name              string
	ItemCode          string
	Quantity          int
	Unit              string
	UnitPriceUSDCents *int64
	LineTotalUSDCents *int64
	Notes             string
	CategoryID        string
	LinkAction        string
	LinkProductID     string
	UpdateExisting    bool
	Discard           bool
}

// ReceiptDraft agrupa la edición completa de la factura.
type ReceiptDraft struct {
	Header ReceiptHeaderInput
	Items  []ReceiptItemInput
}

// ReceiptItemDecision es lo que el usuario eligió para un ítem en la bandeja.
type ReceiptItemDecision struct {
	CategoryID     string
	Discard        bool
	LinkAction     string
	LinkProductID  string
	UpdateExisting bool
}

// SaveReceiptDraft guarda la cabecera y los ítems editables de una importación
// pendiente. No crea productos: eso ocurre al confirmar.
func (s *Service) SaveReceiptDraft(ctx context.Context, importID string, draft ReceiptDraft) (domain.ReceiptImport, error) {
	imp, err := s.st.GetReceiptImport(ctx, importID)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if imp.Processing() {
		return domain.ReceiptImport{}, FieldErrors{"status": "Espera a que termine el análisis antes de editar."}
	}
	if imp.Status == "confirmado" {
		return domain.ReceiptImport{}, FieldErrors{"status": "La importación ya fue confirmada; solo puedes editar los datos de la factura."}
	}
	header, err := validateHeader(draft.Header)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if len(draft.Items) > 0 {
		if err := s.saveItems(ctx, importID, draft.Items); err != nil {
			return domain.ReceiptImport{}, err
		}
	}
	if err := s.saveHeader(ctx, importID, header, receiptHeaderSnapshot(imp), false); err != nil {
		return domain.ReceiptImport{}, err
	}
	return s.st.GetReceiptImport(ctx, importID)
}

// SaveReceiptHeader actualiza solo la cabecera. Se usa también cuando la
// importación ya está confirmada, para corregir datos de la factura. En ese
// caso la edición se conserva (requisito de producto) pero queda registrada
// con snapshot antes/después y una acción de auditoría distinguible.
func (s *Service) SaveReceiptHeader(ctx context.Context, importID string, in ReceiptHeaderInput) (domain.ReceiptImport, error) {
	imp, err := s.st.GetReceiptImport(ctx, importID)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if imp.Processing() {
		return domain.ReceiptImport{}, FieldErrors{"status": "Espera a que termine el análisis antes de editar la factura."}
	}
	header, err := validateHeader(in)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	postConfirm := imp.Status == "confirmado"
	if err := s.saveHeader(ctx, importID, header, receiptHeaderSnapshot(imp), postConfirm); err != nil {
		return domain.ReceiptImport{}, err
	}
	return s.st.GetReceiptImport(ctx, importID)
}

// receiptHeaderSnapshot captura la cabecera antes de un cambio. Se guarda en
// audit_log para poder reconstruir quién cambió qué y en qué orden.
func receiptHeaderSnapshot(imp domain.ReceiptImport) map[string]any {
	var date any
	if imp.ReceiptDate != nil {
		date = formatTime(*imp.ReceiptDate)
	}
	return map[string]any{
		"vendor":             imp.Vendor,
		"vendor_tax_id":      imp.VendorTaxID,
		"vendor_contact":     imp.VendorContact,
		"invoice_number":     imp.InvoiceNumber,
		"currency":           imp.Currency,
		"receipt_date":       date,
		"subtotal_usd_cents": imp.SubtotalUSDCents,
		"tax_usd_cents":      imp.TaxUSDCents,
		"total_usd_cents":    imp.TotalUSDCents,
		"notes":              imp.Notes,
	}
}

func (s *Service) saveHeader(ctx context.Context, importID string, header ReceiptHeaderInput, before map[string]any, postConfirm bool) error {
	var dateValue any
	if header.ReceiptDate != "" {
		t, err := parseReceiptDate(header.ReceiptDate)
		if err != nil {
			return err
		}
		if t != nil {
			dateValue = formatTime(*t)
		}
	}

	supplierID := strings.TrimSpace(header.SupplierID)
	if supplierID != "" {
		sup, err := s.st.GetSupplier(ctx, supplierID)
		if err != nil {
			return FieldErrors{"supplier_id": "El proveedor seleccionado no existe."}
		}
		header.Vendor = sup.Name
		header.VendorTaxID = sup.TaxID
		header.VendorContact = sup.Contact
	} else if strings.TrimSpace(header.Vendor) != "" {
		id, err := s.EnsureSupplier(ctx, header.Vendor, header.VendorTaxID, header.VendorContact)
		if err != nil {
			return err
		}
		supplierID = id
	}

	if _, err := s.st.DB().ExecContext(ctx, `
		UPDATE receipt_imports
		SET supplier_id = ?, vendor = ?, vendor_tax_id = ?, vendor_contact = ?, invoice_number = ?,
		    currency = ?, receipt_date = ?, subtotal_usd_cents = ?, tax_usd_cents = ?,
		    total_usd_cents = ?, notes = ?, edited_at = ?
		WHERE id = ?`,
		nullString(supplierID), header.Vendor, header.VendorTaxID, header.VendorContact, header.InvoiceNumber,
		header.Currency, dateValue, header.SubtotalUSDCents, header.TaxUSDCents,
		header.TotalUSDCents, header.Notes, formatTime(nowUTC()), importID); err != nil {
		return fmt.Errorf("guardar cabecera del recibo: %w", err)
	}
	if postConfirm {
		if err := s.refreshReceiptPayable(ctx, importID); err != nil {
			return fmt.Errorf("recalcular costo de la factura: %w", err)
		}
	}
	after := map[string]any{
		"vendor":             header.Vendor,
		"vendor_tax_id":      header.VendorTaxID,
		"vendor_contact":     header.VendorContact,
		"invoice_number":     header.InvoiceNumber,
		"currency":           header.Currency,
		"receipt_date":       header.ReceiptDate,
		"subtotal_usd_cents": header.SubtotalUSDCents,
		"tax_usd_cents":      header.TaxUSDCents,
		"total_usd_cents":    header.TotalUSDCents,
		"notes":              header.Notes,
	}
	action := "update_header"
	if postConfirm {
		action = "update_header_post_confirm"
	}
	if err := s.auditRow(ctx, "receipt_import", importID, action, before, after); err != nil {
		return err
	}
	s.log.Info("importación: cabecera actualizada", "import", importID,
		"proveedor", header.Vendor, "factura", header.InvoiceNumber, "post_confirmado", postConfirm)
	return nil
}

func (s *Service) saveItems(ctx context.Context, importID string, inputs []ReceiptItemInput) error {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	type resolvedItem struct {
		input      ReceiptItemInput
		categoryID *string
		linkID     *string
	}
	resolved := make([]resolvedItem, 0, len(inputs))
	discarded := make([]string, 0, len(inputs))
	errs := FieldErrors{}

	for _, in := range inputs {
		name := strings.TrimSpace(in.Name)
		linkAction := normalizeLinkAction(in.LinkAction)
		var linkID *string
		var categoryID *string

		var status string
		err := tx.QueryRowContext(ctx,
			`SELECT status FROM receipt_import_items WHERE id = ? AND import_id = ?`,
			in.ID, importID).Scan(&status)
		if err == sql.ErrNoRows {
			errs["item_"+in.ID] = "El ítem ya no pertenece a esta importación."
			continue
		}
		if err != nil {
			return err
		}
		if status != "pendiente" {
			errs["item_"+in.ID] = "El ítem ya fue procesado y no se puede editar."
			continue
		}

		// Un ítem descartado no necesita datos válidos: no se creará nada.
		if in.Discard {
			discarded = append(discarded, in.ID)
			continue
		}

		if name == "" {
			errs["name_"+in.ID] = "El nombre es obligatorio."
		}
		if in.Quantity <= 0 {
			errs["quantity_"+in.ID] = "La cantidad debe ser mayor que cero."
		}

		if linkAction == "existing" {
			productID := strings.TrimSpace(in.LinkProductID)
			if productID == "" {
				errs["link_"+in.ID] = "Selecciona el producto existente al que se sumará el stock."
			} else {
				var productCategory string
				err := tx.QueryRowContext(ctx,
					`SELECT category_id FROM products WHERE id = ? AND deleted_at IS NULL AND is_active = 1`,
					productID).Scan(&productCategory)
				if err == sql.ErrNoRows {
					errs["link_"+in.ID] = "El producto elegido ya no está disponible."
				} else if err != nil {
					return err
				} else {
					linkID = &productID
					categoryID = &productCategory
				}
			}
		} else if categoryIDValue := strings.TrimSpace(in.CategoryID); categoryIDValue != "" {
			var found string
			err := tx.QueryRowContext(ctx,
				`SELECT id FROM categories WHERE id = ? AND is_active = 1`, categoryIDValue).Scan(&found)
			if err == sql.ErrNoRows {
				errs["category_"+in.ID] = "La categoría seleccionada no existe."
			} else if err != nil {
				return err
			} else {
				categoryID = &categoryIDValue
			}
		}

		resolved = append(resolved, resolvedItem{
			input: ReceiptItemInput{
				ID:                in.ID,
				Name:              name,
				ItemCode:          strings.TrimSpace(in.ItemCode),
				Quantity:          in.Quantity,
				Unit:              strings.TrimSpace(in.Unit),
				UnitPriceUSDCents: in.UnitPriceUSDCents,
				LineTotalUSDCents: in.LineTotalUSDCents,
				Notes:             strings.TrimSpace(in.Notes),
				CategoryID:        in.CategoryID,
				LinkAction:        linkAction,
				LinkProductID:     strings.TrimSpace(in.LinkProductID),
				UpdateExisting:    in.UpdateExisting,
			},
			categoryID: categoryID,
			linkID:     linkID,
		})
	}
	if len(errs) > 0 {
		return errs
	}

	for _, r := range resolved {
		if _, err := tx.ExecContext(ctx, `
			UPDATE receipt_import_items
			SET name = ?, item_code = ?, quantity = ?, unit = ?, unit_price_usd_cents = ?,
			    line_total_usd_cents = ?, notes = ?, category_id = ?, link_action = ?,
			    link_product_id = ?, update_existing = ?
			WHERE id = ? AND import_id = ? AND status = 'pendiente'`,
			r.input.Name, r.input.ItemCode, r.input.Quantity, r.input.Unit,
			r.input.UnitPriceUSDCents, r.input.LineTotalUSDCents, r.input.Notes,
			r.categoryID, r.input.LinkAction, r.linkID, boolToInt(r.input.UpdateExisting),
			r.input.ID, importID); err != nil {
			return fmt.Errorf("guardar ítem del recibo: %w", err)
		}
	}
	for _, itemID := range discarded {
		if _, err := tx.ExecContext(ctx, `
			UPDATE receipt_import_items
			SET status = 'descartado', error_message = NULL
			WHERE id = ? AND import_id = ? AND status = 'pendiente'`,
			itemID, importID); err != nil {
			return fmt.Errorf("descartar ítem del recibo: %w", err)
		}
	}
	if err := insertAudit(ctx, tx, "receipt_import", importID, "update_items", nil, map[string]any{
		"items": len(resolved), "discarded": len(discarded),
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.log.Info("importación: ítems actualizados", "import", importID,
		"items", len(resolved), "descartados", len(discarded))
	return nil
}

// AssignReceiptCategories asigna una categoría (existente o nueva) a los ítems
// seleccionados. Devuelve el nombre de la categoría aplicada.
func (s *Service) AssignReceiptCategories(ctx context.Context, importID string, itemIDs []string, categoryID, newCategoryName, parentID string) (string, error) {
	imp, err := s.st.GetReceiptImport(ctx, importID)
	if err != nil {
		return "", err
	}
	if imp.Processing() {
		return "", FieldErrors{"status": "Espera a que termine el análisis antes de asignar categorías."}
	}
	if imp.Status != "pendiente" {
		return "", FieldErrors{"status": "Solo se pueden clasificar importaciones pendientes."}
	}
	ids := uniqueNonEmpty(itemIDs)
	if len(ids) == 0 {
		return "", FieldErrors{"items": "Selecciona al menos un producto."}
	}

	newCategoryName = strings.TrimSpace(newCategoryName)
	categoryID = strings.TrimSpace(categoryID)
	label := ""
	if newCategoryName != "" {
		cat, err := s.CreateCategory(ctx, newCategoryName, strings.TrimSpace(parentID))
		if err != nil {
			return "", err
		}
		categoryID = cat.ID
		label = cat.Name
	} else {
		if categoryID == "" {
			return "", FieldErrors{"category": "Selecciona una categoría o escribe una nueva."}
		}
		cat, err := s.st.GetCategory(ctx, categoryID)
		if err != nil {
			if err == sql.ErrNoRows {
				return "", FieldErrors{"category": "La categoría seleccionada no existe."}
			}
			return "", err
		}
		label = cat.Name
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+2)
	args = append(args, categoryID, importID)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	var found int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM receipt_import_items
		WHERE import_id = ? AND status = 'pendiente' AND id IN (`+strings.Join(placeholders, ",")+`)`,
		append([]any{importID}, stringArgs(ids)...)...).Scan(&found); err != nil {
		return "", err
	}
	if found != len(ids) {
		return "", FieldErrors{"items": "Algunos productos ya no están pendientes de clasificar."}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE receipt_import_items SET category_id = ?
		WHERE import_id = ? AND status = 'pendiente' AND id IN (`+strings.Join(placeholders, ",")+`)`,
		args...); err != nil {
		return "", err
	}
	if err := insertAudit(ctx, tx, "receipt_import", importID, "assign_categories", nil, map[string]any{
		"category_id": categoryID, "items": len(ids),
	}); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	s.log.Info("importación: categoría asignada", "import", importID,
		"categoria", label, "items", len(ids))
	return label, nil
}

// receiptLot crea el lote de una entrada importada cuando el producto exige
// control por lotes. Nace con qty_remaining 0: AdjustStock la incrementa en la
// misma operación que registra el movimiento.
func (s *Service) receiptLot(ctx context.Context, product domain.Product, item domain.ReceiptImportItem, imp domain.ReceiptImport, supplierID string) (*string, error) {
	code := receiptLotCode(imp, item)
	id := domain.NewID("lot")
	var supplier any
	if supplierID != "" {
		supplier = supplierID
	}
	now := formatTime(nowUTC())
	if _, err := s.st.DB().ExecContext(ctx, `
		INSERT INTO lots (id, product_id, lot_code, expires_at, received_at, supplier_id,
			qty_received, qty_remaining, unit_cost_usd_cents, sterilization_cycle, status, created_at)
		VALUES (?, ?, ?, NULL, ?, ?, ?, 0, ?, '', 'disponible', ?)`,
		id, product.ID, code, now, supplier, item.Quantity,
		item.UnitPriceUSDCents, now); err != nil {
		return nil, err
	}
	return &id, nil
}

func receiptLotCode(imp domain.ReceiptImport, item domain.ReceiptImportItem) string {
	base := strings.TrimSpace(imp.InvoiceNumber)
	if base == "" {
		base = imp.ID
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(base) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		b.WriteString("REC")
	}
	suffix := strings.ToUpper(item.ID)
	if len(suffix) > 4 {
		suffix = suffix[len(suffix)-4:]
	}
	return b.String() + "-" + suffix
}

// ConfirmReceiptImport crea los productos de una importación pendiente según
// las decisiones de la bandeja. Los ítems sin categoría explícita van a la
// categoría "General". El product_id generado queda grabado en el ítem.
func (s *Service) ConfirmReceiptImport(ctx context.Context, importID string, decisions map[string]ReceiptItemDecision) (domain.ReceiptImport, error) {
	imp, err := s.st.GetReceiptImport(ctx, importID)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	if imp.Processing() {
		return domain.ReceiptImport{}, FieldErrors{"status": "Espera a que termine el análisis antes de confirmar."}
	}
	if imp.Status != "pendiente" {
		return domain.ReceiptImport{}, FieldErrors{"status": "Solo se pueden confirmar importaciones pendientes."}
	}
	items, err := s.st.ListReceiptItems(ctx, importID)
	if err != nil {
		return domain.ReceiptImport{}, err
	}
	// El vínculo automático usa la misma detección que la bandeja: si el ítem
	// coincide con el catálogo y el usuario no eligió otra cosa, se vincula.
	if matched, mErr := s.MatchReceiptItems(ctx, imp, items); mErr != nil {
		s.log.Warn("importación: no se pudieron recalcular las coincidencias",
			"import", importID, "err", mErr)
	} else {
		items = matched
	}

	generalID, err := s.EnsureGeneralCategory(ctx)
	if err != nil {
		return domain.ReceiptImport{}, fmt.Errorf("preparar categoría General: %w", err)
	}

	supplierID := ""
	if strings.TrimSpace(imp.SupplierID) != "" {
		supplierID = imp.SupplierID
	} else if strings.TrimSpace(imp.Vendor) != "" {
		id, err := s.EnsureSupplier(ctx, imp.Vendor, imp.VendorTaxID, imp.VendorContact)
		if err != nil {
			s.log.Warn("importación: no se pudo registrar el proveedor",
				"import", importID, "proveedor", imp.Vendor, "err", err)
		} else {
			supplierID = id
		}
	}
	if supplierID != "" {
		if _, err := s.st.DB().ExecContext(ctx,
			`UPDATE receipt_imports SET supplier_id = ? WHERE id = ?`, supplierID, importID); err != nil {
			return domain.ReceiptImport{}, err
		}
	}
	reference := "Importación " + imp.ID
	if strings.TrimSpace(imp.InvoiceNumber) != "" {
		reference += " · Factura " + strings.TrimSpace(imp.InvoiceNumber)
	}

	created, linked := 0, 0
	for _, it := range items {
		if it.Status != "pendiente" {
			continue
		}
		decision := decisions[it.ID]
		if decision.Discard {
			if _, err := s.st.DB().ExecContext(ctx,
				`UPDATE receipt_import_items SET status = 'descartado', error_message = NULL WHERE id = ?`, it.ID); err != nil {
				return domain.ReceiptImport{}, err
			}
			continue
		}

		linkAction := normalizeLinkAction(decision.LinkAction)
		linkProductID := strings.TrimSpace(decision.LinkProductID)
		if linkAction == "" {
			linkAction = normalizeLinkAction(it.LinkAction)
		}
		if linkProductID == "" {
			linkProductID = it.LinkProductIDValue()
		}
		// Modo automático: vincular cuando hay una coincidencia suficiente.
		if linkAction == "" && linkProductID == "" && it.Match != nil &&
			it.Match.Score >= domain.MatchThreshold {
			linkAction = "existing"
			linkProductID = it.Match.ProductID
		}
		updateExisting := decision.UpdateExisting || it.UpdateExisting

		if linkAction == "existing" {
			if linkProductID == "" {
				if err := s.setItemError(ctx, it.ID, "Selecciona un producto existente o crea uno nuevo."); err != nil {
					return domain.ReceiptImport{}, err
				}
				continue
			}
			product, err := s.st.GetProduct(ctx, linkProductID)
			if err != nil {
				if err := s.setItemError(ctx, it.ID, "El producto existente ya no está disponible."); err != nil {
					return domain.ReceiptImport{}, err
				}
				continue
			}
			var lotID *string
			if product.TrackLots {
				lotID, err = s.receiptLot(ctx, product, it, imp, supplierID)
				if err != nil {
					if setErr := s.setItemError(ctx, it.ID, "No se pudo crear el lote de la entrada: "+err.Error()); setErr != nil {
						return domain.ReceiptImport{}, setErr
					}
					continue
				}
			}
			if _, err := s.AdjustStock(ctx, linkProductID, domain.MovementIn, it.Quantity,
				"Entrada por importación de recibo", reference, lotID); err != nil {
				if lotID != nil {
					_, _ = s.st.DB().ExecContext(ctx, `DELETE FROM lots WHERE id = ? AND qty_remaining = 0`, *lotID)
				}
				if err := s.setItemError(ctx, it.ID, err.Error()); err != nil {
					return domain.ReceiptImport{}, err
				}
				continue
			}
			if updateExisting {
				if err := s.UpdateProductFromReceipt(ctx, linkProductID, it.UnitPriceUSDCents, it.Notes); err != nil {
					s.log.Warn("importación: no se pudo actualizar la ficha del producto existente",
						"import", importID, "producto", linkProductID, "err", err)
				}
			}
			if supplierID != "" {
				if err := s.linkProductSupplier(ctx, linkProductID, supplierID, it.ItemCode, it.UnitPriceUSDCents); err != nil {
					s.log.Warn("importación: no se pudo vincular el proveedor",
						"import", importID, "producto", linkProductID, "err", err)
				}
			}
			if _, err := s.st.DB().ExecContext(ctx, `
				UPDATE receipt_import_items
				SET product_id = ?, category_id = ?, status = 'importado', error_message = NULL,
				    link_action = 'existing', link_product_id = ?
				WHERE id = ?`, product.ID, product.CategoryID, product.ID, it.ID); err != nil {
				return domain.ReceiptImport{}, err
			}
			linked++
			s.log.Info("importación: ítem vinculado a producto existente",
				"import", importID, "item", it.ID, "producto", product.SKU, "cantidad", it.Quantity)
			continue
		}

		categoryID := generalID
		if strings.TrimSpace(decision.CategoryID) != "" {
			categoryID = strings.TrimSpace(decision.CategoryID)
		} else if it.CategoryIDValue() != "" {
			categoryID = it.CategoryIDValue()
		}
		product, err := s.CreateProduct(ctx, CreateProductInput{
			Name:         it.Name,
			CategoryID:   categoryID,
			Notes:        it.Notes,
			CostUSDCents: it.UnitPriceUSDCents,
			TaxKind:      domain.TaxGravado,
			Stock:        it.Quantity,
			MinStock:     1,
			ReorderPoint: 2,
		})
		if err != nil {
			msg := err.Error()
			if fe := AsFieldErrors(err); fe != nil {
				msg = fe.Error()
			}
			if err := s.setItemError(ctx, it.ID, msg); err != nil {
				return domain.ReceiptImport{}, err
			}
			continue
		}
		if supplierID != "" {
			if err := s.linkProductSupplier(ctx, product.ID, supplierID, it.ItemCode, it.UnitPriceUSDCents); err != nil {
				s.log.Warn("importación: no se pudo vincular el proveedor",
					"import", importID, "producto", product.ID, "err", err)
			}
		}
		if _, err := s.st.DB().ExecContext(ctx, `
			UPDATE receipt_import_items
			SET product_id = ?, category_id = ?, status = 'importado', error_message = NULL,
			    link_action = 'new', link_product_id = NULL
			WHERE id = ?`, product.ID, categoryID, it.ID); err != nil {
			return domain.ReceiptImport{}, err
		}
		created++
	}

	// ¿Quedan ítems sin procesar (con error)? Si no, la importación se cierra.
	var remaining int
	if err := s.st.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM receipt_import_items WHERE import_id = ? AND status = 'pendiente'`, importID).Scan(&remaining); err != nil {
		return domain.ReceiptImport{}, err
	}
	status := "pendiente"
	if remaining == 0 {
		status = "confirmado"
		if _, err := s.st.DB().ExecContext(ctx,
			`UPDATE receipt_imports SET status = 'confirmado', confirmed_at = ? WHERE id = ?`,
			formatTime(nowUTC()), importID); err != nil {
			return domain.ReceiptImport{}, err
		}
		if err := s.refreshReceiptPayable(ctx, importID); err != nil {
			return domain.ReceiptImport{}, err
		}
	}
	if err := s.auditRow(ctx, "receipt_import", importID, "confirm",
		map[string]string{"status": "pendiente"}, map[string]any{
			"status": status, "decisions": len(decisions), "created": created, "linked": linked,
		}); err != nil {
		return domain.ReceiptImport{}, err
	}
	s.log.Info("importación: confirmada", "import", importID, "estado", status,
		"creados", created, "vinculados", linked, "decisiones", len(decisions))
	return s.st.GetReceiptImport(ctx, importID)
}

func (s *Service) setItemError(ctx context.Context, itemID, msg string) error {
	_, err := s.st.DB().ExecContext(ctx,
		`UPDATE receipt_import_items SET error_message = ? WHERE id = ?`, msg, itemID)
	return err
}

// DiscardReceiptItem marca un ítem como descartado (no se creará producto).
func (s *Service) DiscardReceiptItem(ctx context.Context, importID, itemID string) error {
	var belongs string
	err := s.st.DB().QueryRowContext(ctx,
		`SELECT import_id FROM receipt_import_items WHERE id = ? AND import_id = ?`, itemID, importID).Scan(&belongs)
	if err == sql.ErrNoRows {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.st.DB().ExecContext(ctx,
		`UPDATE receipt_import_items SET status = 'descartado', error_message = NULL WHERE id = ?`, itemID); err != nil {
		return err
	}
	// Si ya no queda nada pendiente, cerrar la importación.
	var remaining int
	if err := s.st.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM receipt_import_items WHERE import_id = ? AND status = 'pendiente'`, importID).Scan(&remaining); err != nil {
		return err
	}
	if remaining == 0 {
		if _, err := s.st.DB().ExecContext(ctx,
			`UPDATE receipt_imports SET status = 'confirmado', confirmed_at = ? WHERE id = ? AND status = 'pendiente'`,
			formatTime(nowUTC()), importID); err != nil {
			return err
		}
		if err := s.refreshReceiptPayable(ctx, importID); err != nil {
			return err
		}
	}
	return s.auditRow(ctx, "receipt_import", importID, "item_discard",
		nil, map[string]string{"item_id": itemID})
}

// EnsureGeneralCategory crea (o devuelve) la categoría raíz "General",
// destino por defecto de los productos sin categoría.
func (s *Service) EnsureGeneralCategory(ctx context.Context) (string, error) {
	var id string
	err := s.st.DB().QueryRowContext(ctx, `
		SELECT id FROM categories WHERE parent_id IS NULL AND name = 'General' COLLATE NOCASE`).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	cat, err := s.CreateCategory(ctx, "General", "")
	if err != nil {
		return "", err
	}
	return cat.ID, nil
}

// geminiKey devuelve la API key descifrada. Si el valor almacenado no está
// cifrado, falla en lugar de usarlo: así se fuerza la migración y nunca se
// opera con secretos en texto plano.
func (s *Service) geminiKey(ctx context.Context) (string, error) {
	raw, err := s.st.GetSetting(ctx, SettingGeminiKey)
	if err != nil {
		return "", err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !secret.IsEncrypted(raw) {
		return "", errors.New("la API key guardada no está cifrada; define SURGISTOCK_MASTER_KEY y reinicia para migrarla")
	}
	if s.cipher == nil {
		return "", secret.ErrNoCipher
	}
	return s.cipher.DecryptString(raw)
}

// SetGeminiKey cifra y guarda la API key de Gemini en la tabla de ajustes.
func (s *Service) SetGeminiKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return FieldErrors{"gemini_api_key": "La API key no puede estar vacía."}
	}
	if len(key) < 20 || len(key) > 512 {
		return FieldErrors{"gemini_api_key": "La API key no parece válida."}
	}
	if s.cipher == nil {
		return FieldErrors{"gemini_api_key": secret.ErrNoCipher.Error()}
	}
	encrypted, err := s.cipher.EncryptString(key)
	if err != nil {
		return fmt.Errorf("cifrar API key: %w", err)
	}
	if err := s.st.SetSetting(ctx, SettingGeminiKey, encrypted); err != nil {
		return err
	}
	if err := s.auditRow(ctx, "settings", SettingGeminiKey, "update_secret", nil,
		map[string]string{"format": secret.TokenPrefix}); err != nil {
		return err
	}
	s.log.Info("ajustes: API key de Gemini actualizada y cifrada")
	return nil
}

// MaskedGeminiKey devuelve la key enmascarada para mostrar en la UI. Si no se
// puede descifrar, lo indica en lugar de fingir que está vacía.
func (s *Service) MaskedGeminiKey(ctx context.Context) (string, bool, error) {
	raw, err := s.st.GetSetting(ctx, SettingGeminiKey)
	if err != nil {
		return "", false, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false, nil
	}
	if !secret.IsEncrypted(raw) {
		return "configurada sin cifrar", true, nil
	}
	if s.cipher == nil {
		return "cifrada (falta clave maestra)", true, nil
	}
	plain, err := s.cipher.DecryptString(raw)
	if err != nil {
		s.log.Warn("ajustes: no se pudo descifrar la API key", "err", err)
		return "cifrada (no descifrable)", true, nil
	}
	prefix := plain
	if len(prefix) > 8 {
		prefix = plain[:8]
	}
	return prefix + "…", true, nil
}

// HasGeminiKey informa si la key ya está configurada.
func (s *Service) HasGeminiKey(ctx context.Context) bool {
	raw, err := s.st.GetSetting(ctx, SettingGeminiKey)
	return err == nil && strings.TrimSpace(raw) != ""
}

// EncryptLegacySecrets migra una sola vez los secretos que quedaron en texto
// plano de versiones anteriores. Devuelve true si hubo algo que cifrar.
func (s *Service) EncryptLegacySecrets(ctx context.Context) (bool, error) {
	raw, err := s.st.GetSetting(ctx, SettingGeminiKey)
	if err != nil {
		return false, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || secret.IsEncrypted(raw) {
		return false, nil
	}
	if s.cipher == nil {
		return false, secret.ErrNoCipher
	}
	encrypted, err := s.cipher.EncryptString(raw)
	if err != nil {
		return false, fmt.Errorf("cifrar secreto heredado: %w", err)
	}
	if err := s.st.SetSetting(ctx, SettingGeminiKey, encrypted); err != nil {
		return false, err
	}
	if err := s.auditRow(ctx, "settings", SettingGeminiKey, "encrypt_at_rest", nil,
		map[string]string{"format": secret.TokenPrefix}); err != nil {
		return true, err
	}
	// VACUUM reescribe la base para que el texto plano no sobreviva en páginas
	// libres, y el checkpoint vacía el WAL con las páginas antiguas.
	if _, err := s.st.DB().ExecContext(ctx, `VACUUM`); err != nil {
		return true, fmt.Errorf("compactar tras cifrar: %w", err)
	}
	if _, err := s.st.DB().ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return true, fmt.Errorf("vaciar WAL tras cifrar: %w", err)
	}
	s.log.Info("ajustes: secreto heredado cifrado en reposo")
	return true, nil
}

// GeminiModel devuelve el modelo primario configurado (o el de por defecto).
func (s *Service) GeminiModel(ctx context.Context) (string, error) {
	preferred, err := s.st.GetSetting(ctx, SettingGeminiModel)
	if err != nil {
		return "", err
	}
	preferred = strings.TrimSpace(preferred)
	if _, ok := FindGeminiModel(preferred); !ok {
		return DefaultGeminiModel, nil
	}
	return preferred, nil
}

// GeminiModelChain devuelve la cadena efectiva de modelos a intentar.
func (s *Service) GeminiModelChain(ctx context.Context) ([]string, error) {
	preferred, err := s.GeminiModel(ctx)
	if err != nil {
		return nil, err
	}
	return BuildGeminiChain(preferred), nil
}

// SetGeminiModel guarda el modelo primario elegido y valida que sea gratuito
// y esté en el catálogo.
func (s *Service) SetGeminiModel(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if _, ok := FindGeminiModel(id); !ok {
		return FieldErrors{"gemini_model": "Selecciona un modelo de la lista de modelos gratuitos."}
	}
	return s.st.SetSetting(ctx, SettingGeminiModel, id)
}

// ListReceiptImports / GetReceiptImport / ListReceiptItems delegan al store.
func (s *Service) ListReceiptImports(ctx context.Context, limit int) ([]domain.ReceiptImport, error) {
	return s.st.ListReceiptImports(ctx, limit)
}

func (s *Service) GetReceiptImport(ctx context.Context, id string) (domain.ReceiptImport, error) {
	return s.st.GetReceiptImport(ctx, id)
}

func (s *Service) ListReceiptItems(ctx context.Context, importID string) ([]domain.ReceiptImportItem, error) {
	return s.st.ListReceiptItems(ctx, importID)
}

func (s *Service) PendingImportsCount(ctx context.Context) int {
	n, err := s.st.PendingImportsCount(ctx)
	if err != nil {
		return 0
	}
	return n
}

func validateHeader(in ReceiptHeaderInput) (ReceiptHeaderInput, error) {
	in.Vendor = strings.TrimSpace(in.Vendor)
	in.VendorTaxID = strings.TrimSpace(in.VendorTaxID)
	in.VendorContact = strings.TrimSpace(in.VendorContact)
	in.InvoiceNumber = strings.TrimSpace(in.InvoiceNumber)
	in.Notes = strings.TrimSpace(in.Notes)
	in.Currency = normalizeCurrency(in.Currency)
	in.ReceiptDate = strings.TrimSpace(in.ReceiptDate)
	errs := FieldErrors{}
	if in.ReceiptDate != "" {
		if _, err := parseReceiptDate(in.ReceiptDate); err != nil {
			errs["receipt_date"] = "La fecha no es válida. Usa el formato AAAA-MM-DD."
		}
	}
	if in.SubtotalUSDCents != nil && *in.SubtotalUSDCents < 0 {
		errs["subtotal"] = "El subtotal no puede ser negativo."
	}
	if in.TaxUSDCents != nil && *in.TaxUSDCents < 0 {
		errs["tax"] = "El impuesto no puede ser negativo."
	}
	if in.TotalUSDCents != nil && *in.TotalUSDCents < 0 {
		errs["total"] = "El total no puede ser negativo."
	}
	if len(errs) > 0 {
		return in, errs
	}
	return in, nil
}

func validateReceiptImages(images []ReceiptImage) ([]ReceiptImage, error) {
	valid := make([]ReceiptImage, 0, len(images))
	for _, img := range images {
		if len(img.Data) == 0 {
			continue
		}
		switch img.MimeType {
		case "image/jpeg", "image/png", "image/webp", "image/gif":
			valid = append(valid, img)
		}
	}
	if len(valid) == 0 {
		return nil, FieldErrors{"images": "Sube al menos una foto legible del recibo (JPG, PNG, WebP o GIF)."}
	}
	if len(valid) > MaxImagesPerImport {
		return nil, FieldErrors{"images": fmt.Sprintf("Máximo %d fotos por importación.", MaxImagesPerImport)}
	}
	return valid, nil
}

func imageNames(images []ReceiptImage) []string {
	names := make([]string, 0, len(images))
	for _, img := range images {
		names = append(names, img.Filename)
	}
	return names
}

// centsFromCurrency convierte un importe de la factura a centavos de USD.
// Para VES usa la tasa congelada del recibo (bolívares por dólar).
func centsFromCurrency(v *float64, currency string, rateMicros int64, allowZero bool) *int64 {
	if v == nil {
		return nil
	}
	amount := *v
	switch currency {
	case "USD":
		// Sin conversión.
	case "VES":
		if rateMicros <= 0 {
			return nil
		}
		amount = amount / (float64(rateMicros) / 1_000_000)
	default:
		return nil
	}
	if amount < 0 || (!allowZero && amount == 0) {
		return nil
	}
	cents := int64(math.Round(amount * 100))
	if cents == 0 && !allowZero {
		return nil
	}
	return &cents
}

// rateMicrosForDate devuelve la tasa Bs/USD vigente en la fecha indicada y,
// si no hay histórico, la más reciente.
func (s *Service) rateMicrosForDate(ctx context.Context, at *time.Time) int64 {
	if at != nil {
		if micros, err := s.st.RateMicrosAt(ctx, *at); err == nil && micros > 0 {
			return micros
		}
	}
	if current, err := s.st.CurrentRate(ctx); err == nil && current.Rate > 0 {
		return int64(current.Rate*1_000_000 + 0.5)
	}
	return 0
}

func nullIfZero(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func normalizeCurrency(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	switch s {
	case "", "USD", "US$", "US $", "$US", "$", "DOLAR", "DÓLAR", "DOLARES", "DÓLARES":
		return "USD"
	case "BS", "BS.", "VES", "BOLIVAR", "BOLÍVAR", "BOLIVARES", "BOLÍVARES":
		return "VES"
	}
	s = strings.Trim(s, " .")
	if len(s) == 3 {
		ok := true
		for _, r := range s {
			if r < 'A' || r > 'Z' {
				ok = false
				break
			}
		}
		if ok {
			return s
		}
	}
	return "USD"
}

func parseReceiptDate(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	layouts := []string{"2006-01-02", "2006/01/02", "02/01/2006", "02-01-2006", "01/02/2006"}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return &t, nil
		}
	}
	return nil, fmt.Errorf("fecha inválida: %s", raw)
}

func normalizeLinkAction(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "existing":
		return "existing"
	case "new":
		return "new"
	default:
		return ""
	}
}

func uniqueNonEmpty(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func stringArgs(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}
