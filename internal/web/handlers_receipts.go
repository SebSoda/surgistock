package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

type receiptsPage struct {
	baseData
	Imports []domain.ReceiptImport
}

type receiptFormPage struct {
	baseData
	HasKey     bool
	MaxImages  int
	Prompt     string
	PastedJSON string
	PasteError string
}

type receiptDetailPage struct {
	baseData
	Import      domain.ReceiptImport
	Registered  []domain.ReceiptImportItem // coincidencias con el catálogo
	NewItems    []domain.ReceiptImportItem // sin coincidencia: se crearán
	Done        []domain.ReceiptImportItem // importados o descartados
	Categories  []service.CategoryOption
	Products    []domain.Product
	Payments    []domain.SupplierPayment
	HasKey      bool
	Prompt      string
	OpenPayment bool
}

// receipts — GET /importaciones — bandeja de importaciones.
func (s *Server) receipts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	imports, err := s.svc.ListReceiptImports(ctx, 50)
	if err != nil {
		s.log.Error("listar importaciones", "err", err)
		http.Error(w, "no se pudieron cargar las importaciones", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "receipts.html", receiptsPage{
		baseData: s.base(ctx, r, "Importaciones de recibos", "imports"),
		Imports:  imports,
	}, http.StatusOK)
}

// receiptNew — GET /importaciones/nuevo — formulario de fotos del recibo.
func (s *Server) receiptNew(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s.render(w, r, "receipt_form.html", receiptFormPage{
		baseData:  s.base(ctx, r, "Importar recibo", "imports"),
		HasKey:    s.svc.HasGeminiKey(ctx),
		MaxImages: service.MaxImagesPerImport,
		Prompt:    service.ReceiptPrompt(),
	}, http.StatusOK)
}

func (s *Server) renderReceiptForm(w http.ResponseWriter, r *http.Request, pasted, message string) {
	ctx := r.Context()
	s.render(w, r, "receipt_form.html", receiptFormPage{
		baseData:   s.base(ctx, r, "Importar recibo", "imports"),
		HasKey:     s.svc.HasGeminiKey(ctx),
		MaxImages:  service.MaxImagesPerImport,
		Prompt:     service.ReceiptPrompt(),
		PastedJSON: pasted,
		PasteError: message,
	}, http.StatusUnprocessableEntity)
}

// receiptCreate — POST /importaciones — guarda las fotos, registra la
// importación y lanza el análisis en segundo plano con progreso en vivo.
func (s *Server) receiptCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes*int64(service.MaxImagesPerImport)+1<<16)
	if err := r.ParseMultipartForm(maxImageBytes + 1<<16); err != nil {
		s.redirectWith(w, r, "/importaciones/nuevo",
			"Las fotos superan el tamaño permitido (máx. 5 MB cada una).", "err")
		return
	}

	files := r.MultipartForm.File["photos"]
	if len(files) == 0 {
		s.redirectWith(w, r, "/importaciones/nuevo", "Selecciona al menos una foto del recibo.", "err")
		return
	}
	if len(files) > service.MaxImagesPerImport {
		s.redirectWith(w, r, "/importaciones/nuevo",
			fmt.Sprintf("Máximo %d fotos por importación.", service.MaxImagesPerImport), "err")
		return
	}

	var (
		images  []service.ReceiptImage
		saved   []string
		problem string
	)
	for _, fh := range files {
		data, mimeType, err := s.readUpload(fh)
		if err != nil {
			problem = fmt.Sprintf("%s: %v", fh.Filename, err)
			break
		}
		filename, err := s.writeUpload(data, mimeType)
		if err != nil {
			problem = err.Error()
			break
		}
		saved = append(saved, filename)
		images = append(images, service.ReceiptImage{
			Filename: filename, Data: data, MimeType: mimeType,
		})
	}
	if problem != "" {
		// Limpieza de archivos parcialmente guardados.
		for _, name := range saved {
			_ = os.Remove(filepath.Join(s.uploadsDir, name))
		}
		s.redirectWith(w, r, "/importaciones/nuevo", problem, "err")
		return
	}

	imp, err := s.svc.StartReceiptImport(r.Context(), images)
	if err != nil {
		if fe := service.AsFieldErrors(err); fe != nil {
			for _, name := range saved {
				_ = os.Remove(filepath.Join(s.uploadsDir, name))
			}
			s.redirectWith(w, r, "/importaciones/nuevo", fe.Error(), "err")
			return
		}
		s.redirectWith(w, r, "/importaciones", "La importación falló: "+err.Error(), "err")
		return
	}
	s.startImportProcessing(imp.ID, images)
	s.log.Info("importación: análisis lanzado en segundo plano", "import", imp.ID, "fotos", len(images))
	s.redirectWith(w, r, "/importaciones/"+imp.ID,
		"Solicitud enviada a Gemini. Verás el progreso en vivo.", "ok")
}

// startImportProcessing ejecuta el análisis en una goroutine con contexto
// propio, porque el contexto HTTP se cancela al responder el redirect.
func (s *Server) startImportProcessing(importID string, images []service.ReceiptImage) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		s.svc.ProcessReceiptImport(ctx, importID, images)
	}()
}

// receiptStatus — GET /importaciones/{id}/estado — progreso en vivo en JSON.
func (s *Server) receiptStatus(w http.ResponseWriter, r *http.Request) {
	imp, err := s.svc.GetReceiptImport(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "no se pudo leer el estado", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":            imp.ID,
		"status":        imp.Status,
		"stage":         imp.Stage,
		"progress":      imp.Progress,
		"active_model":  imp.ActiveModel,
		"model":         imp.Model,
		"attempts":      imp.Attempts,
		"product_count": imp.ProductCount,
		"error_message": imp.ErrorMessage,
		"done":          !imp.Processing(),
	})
}

// receiptDetail — GET /importaciones/{id} — bandeja de revisión de un recibo.
func (s *Server) receiptDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	imp, err := s.svc.GetReceiptImport(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "no se pudo cargar la importación", http.StatusInternalServerError)
		return
	}
	items, err := s.svc.ListReceiptItems(ctx, id)
	if err != nil {
		http.Error(w, "no se pudieron cargar los ítems", http.StatusInternalServerError)
		return
	}
	categories, err := s.svc.CategoryOptions(ctx)
	if err != nil {
		http.Error(w, "no se pudieron cargar las categorías", http.StatusInternalServerError)
		return
	}
	products, err := s.svc.Store().ListProducts(ctx, store.ProductFilter{Limit: 500})
	if err != nil {
		s.log.Error("listar productos para la revisión del recibo", "err", err)
	}
	payments, err := s.svc.Store().ListSupplierPayments(ctx, id)
	if err != nil {
		s.log.Error("listar pagos del recibo", "err", err)
	}

	page := receiptDetailPage{
		baseData:    s.base(ctx, r, "Recibo "+imp.ID, "imports"),
		Import:      imp,
		Categories:  categories,
		Products:    products,
		Payments:    payments,
		HasKey:      s.svc.HasGeminiKey(ctx),
		Prompt:      service.ReceiptPrompt(),
		OpenPayment: r.URL.Query().Get("pago") == "1",
	}
	if imp.Status == "pendiente" && !imp.Processing() {
		matched, err := s.svc.MatchReceiptItems(ctx, imp, items)
		if err != nil {
			s.log.Error("detectar productos ya registrados", "import", id, "err", err)
			matched = items
		}
		for _, it := range matched {
			if it.Status != "pendiente" {
				page.Done = append(page.Done, it)
				continue
			}
			if it.Match != nil || it.LinkAction == "existing" {
				page.Registered = append(page.Registered, it)
				continue
			}
			page.NewItems = append(page.NewItems, it)
		}
	} else {
		page.Done = items
	}

	s.render(w, r, "receipt_detail.html", page, http.StatusOK)
}

// receiptSave — POST /importaciones/{id}/guardar — guarda la revisión editable
// y, según action, asigna categorías en lote o confirma la importación.
func (s *Server) receiptSave(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	action := strings.ToLower(formString(r, "action"))
	if action == "" {
		action = "save"
	}
	s.applyReceiptForm(w, r, action)
}

// receiptConfirm — POST /importaciones/{id}/confirmar — alias compatible que
// aplica el mismo flujo que el botón de confirmación de la bandeja.
func (s *Server) receiptConfirm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	s.applyReceiptForm(w, r, "confirm")
}

// applyReceiptForm guarda la cabecera y los ítems editados y luego ejecuta la
// acción solicitada: save (solo guardar), assign (categoría en lote) o confirm.
func (s *Server) applyReceiptForm(w http.ResponseWriter, r *http.Request, action string) {
	ctx := r.Context()
	id := r.PathValue("id")
	imp, err := s.svc.GetReceiptImport(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.redirectWith(w, r, "/importaciones", "No se pudo leer la importación.", "err")
		return
	}
	if imp.Status != "pendiente" {
		s.redirectWith(w, r, "/importaciones/"+id,
			"Esta importación ya fue confirmada; solo puedes editar los datos de la factura.", "err")
		return
	}
	items, err := s.svc.ListReceiptItems(ctx, id)
	if err != nil {
		s.redirectWith(w, r, "/importaciones/"+id, "No se pudieron leer los ítems del recibo.", "err")
		return
	}

	// El formulario completo marca review_form=1. Los envíos parciales (por
	// ejemplo el alias /confirmar) no deben borrar la cabecera ni los ítems.
	fullForm := r.PostForm.Has("review_form")
	var (
		header service.ReceiptHeaderInput
		inputs []service.ReceiptItemInput
	)
	if fullForm {
		header, err = s.receiptHeaderFromForm(r)
		if err != nil {
			s.redirectWith(w, r, "/importaciones/"+id, err.Error(), "err")
			return
		}
		inputs = make([]service.ReceiptItemInput, 0, len(items))
		for _, it := range items {
			if it.Status != "pendiente" {
				continue
			}
			in := service.ReceiptItemInput{
				ID:       it.ID,
				Name:     formString(r, "name_"+it.ID),
				ItemCode: formString(r, "code_"+it.ID),
				Quantity: formInt(r, "qty_"+it.ID, it.Quantity),
				Unit:     formString(r, "unit_"+it.ID),
				Notes:    formString(r, "notes_"+it.ID),
			}
			if in.Name == "" {
				in.Name = strings.TrimSpace(it.Name)
			}
			price, err := parseMoneyToCents(r.FormValue("price_" + it.ID))
			if err != nil {
				s.redirectWith(w, r, "/importaciones/"+id,
					"Precio inválido en «"+it.Name+"». Usa un número, por ejemplo 12.50.", "err")
				return
			}
			line, err := parseMoneyToCents(r.FormValue("line_" + it.ID))
			if err != nil {
				s.redirectWith(w, r, "/importaciones/"+id,
					"Total de línea inválido en «"+it.Name+"».", "err")
				return
			}
			in.UnitPriceUSDCents = price
			in.LineTotalUSDCents = line

			categoryID := formString(r, "category_"+it.ID)
			if categoryID == "" {
				// Compatibilidad con el formulario anterior (cat_<id>).
				categoryID = formString(r, "cat_"+it.ID)
			}
			in.CategoryID = categoryID
			in.LinkAction = formString(r, "link_action_"+it.ID)
			in.LinkProductID = formString(r, "link_product_"+it.ID)
			in.UpdateExisting = formBool(r, "update_existing_"+it.ID)
			in.Discard = formBool(r, "discard_"+it.ID)
			inputs = append(inputs, in)
		}
	}

	if action == "assign" {
		picked := make([]string, 0, len(items))
		for _, it := range items {
			if it.Status != "pendiente" {
				continue
			}
			if formBool(r, "pick_"+it.ID) {
				picked = append(picked, it.ID)
			}
		}
		if len(picked) == 0 {
			s.redirectWith(w, r, "/importaciones/"+id,
				"Marca al menos un producto para asignarle la categoría.", "err")
			return
		}
		if fullForm {
			if _, err := s.svc.SaveReceiptDraft(ctx, id, service.ReceiptDraft{Header: header, Items: inputs}); err != nil {
				s.redirectWith(w, r, "/importaciones/"+id, fieldErrorText(err), "err")
				return
			}
		}
		label, err := s.svc.AssignReceiptCategories(ctx, id, picked,
			formString(r, "bulk_category"), formString(r, "bulk_new_category"), "")
		if err != nil {
			s.redirectWith(w, r, "/importaciones/"+id, fieldErrorText(err), "err")
			return
		}
		s.redirectWith(w, r, "/importaciones/"+id,
			fmt.Sprintf("Categoría «%s» asignada a %d producto(s).", label, len(picked)), "ok")
		return
	}

	if fullForm {
		if _, err := s.svc.SaveReceiptDraft(ctx, id, service.ReceiptDraft{Header: header, Items: inputs}); err != nil {
			s.redirectWith(w, r, "/importaciones/"+id, fieldErrorText(err), "err")
			return
		}
	}
	if action != "confirm" {
		s.redirectWith(w, r, "/importaciones/"+id,
			"Cambios guardados. Revisa la factura y confirma cuando esté lista.", "ok")
		return
	}

	decisions := map[string]service.ReceiptItemDecision{}
	for _, it := range items {
		if it.Status != "pendiente" {
			continue
		}
		categoryID := formString(r, "category_"+it.ID)
		if categoryID == "" {
			categoryID = formString(r, "cat_"+it.ID)
		}
		decisions[it.ID] = service.ReceiptItemDecision{
			CategoryID:     categoryID,
			Discard:        formBool(r, "discard_"+it.ID),
			LinkAction:     formString(r, "link_action_"+it.ID),
			LinkProductID:  formString(r, "link_product_"+it.ID),
			UpdateExisting: formBool(r, "update_existing_"+it.ID),
		}
	}
	result, err := s.svc.ConfirmReceiptImport(ctx, id, decisions)
	if err != nil {
		s.redirectWith(w, r, "/importaciones/"+id, fieldErrorText(err), "err")
		return
	}
	msg := "Importación confirmada: los productos quedaron registrados y con su entrada de stock."
	if result.Status == "pendiente" {
		msg = "Algunos ítems no pudieron crearse; revisa los errores e inténtalo de nuevo."
	}
	s.redirectWith(w, r, "/importaciones/"+id, msg, "ok")
}

// receiptHeader — POST /importaciones/{id}/factura — corrige solo los datos de
// la factura, incluso después de confirmar la importación.
func (s *Server) receiptHeader(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	header, err := s.receiptHeaderFromForm(r)
	if err != nil {
		s.redirectWith(w, r, "/importaciones/"+id, err.Error(), "err")
		return
	}
	if _, err := s.svc.SaveReceiptHeader(r.Context(), id, header); err != nil {
		s.redirectWith(w, r, "/importaciones/"+id, fieldErrorText(err), "err")
		return
	}
	s.redirectWith(w, r, "/importaciones/"+id, "Datos de la factura actualizados.", "ok")
}

// receiptHeaderFromForm lee la cabecera editable de la factura digitalizada.
func (s *Server) receiptHeaderFromForm(r *http.Request) (service.ReceiptHeaderInput, error) {
	header := service.ReceiptHeaderInput{
		SupplierID:    formString(r, "supplier_id"),
		Vendor:        formString(r, "vendor"),
		VendorTaxID:   formString(r, "vendor_tax_id"),
		VendorContact: formString(r, "vendor_contact"),
		InvoiceNumber: formString(r, "invoice_number"),
		ReceiptDate:   formString(r, "receipt_date"),
		Currency:      formString(r, "currency"),
		Notes:         formString(r, "invoice_notes"),
	}
	var err error
	if header.SubtotalUSDCents, err = parseMoneyToCents(r.FormValue("subtotal")); err != nil {
		return header, fmt.Errorf("subtotal inválido: usa un número, por ejemplo 120.00")
	}
	if header.TaxUSDCents, err = parseMoneyToCents(r.FormValue("tax")); err != nil {
		return header, fmt.Errorf("impuesto inválido: usa un número, por ejemplo 16.00")
	}
	if header.TotalUSDCents, err = parseMoneyToCents(r.FormValue("total")); err != nil {
		return header, fmt.Errorf("total inválido: usa un número, por ejemplo 136.00")
	}
	return header, nil
}

// receiptRetry — POST /importaciones/{id}/reintentar — vuelve a llamar a
// Gemini leyendo las fotos originales del disco.
func (s *Server) receiptRetry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	imp, err := s.svc.GetReceiptImport(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "no se pudo cargar la importación", http.StatusInternalServerError)
		return
	}
	images := make([]service.ReceiptImage, 0, len(imp.ImagePaths))
	for _, name := range imp.ImagePaths {
		data, err := os.ReadFile(filepath.Join(s.uploadsDir, name))
		if err != nil {
			s.redirectWith(w, r, "/importaciones/"+id,
				"No se pudo releer la foto "+name+" del disco.", "err")
			return
		}
		images = append(images, service.ReceiptImage{
			Filename: name, Data: data, MimeType: mimeFromFilename(name),
		})
	}
	if _, err := s.svc.PrepareReceiptRetry(r.Context(), id, images); err != nil {
		s.redirectWith(w, r, "/importaciones/"+id, err.Error(), "err")
		return
	}
	s.startImportProcessing(id, images)
	s.log.Info("importación: reintento lanzado en segundo plano", "import", id, "fotos", len(images))
	s.redirectWith(w, r, "/importaciones/"+id, "Reintento en curso. Verás el progreso en vivo.", "ok")
}

// receiptItemDiscard — POST /importaciones/{id}/items/{itemId}/descartar.
func (s *Server) receiptItemDiscard(w http.ResponseWriter, r *http.Request) {
	id, itemID := r.PathValue("id"), r.PathValue("itemId")
	if err := s.svc.DiscardReceiptItem(r.Context(), id, itemID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.redirectWith(w, r, "/importaciones/"+id, err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/importaciones/"+id, "Ítem descartado.", "ok")
}

// settingsPage — GET /ajustes.
func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	masked, hasKey, err := s.svc.MaskedGeminiKey(ctx)
	if err != nil {
		http.Error(w, "no se pudo leer el ajuste", http.StatusInternalServerError)
		return
	}
	selected, err := s.svc.GeminiModel(ctx)
	if err != nil {
		http.Error(w, "no se pudo leer el modelo configurado", http.StatusInternalServerError)
		return
	}
	chain, err := s.svc.GeminiModelChain(ctx)
	if err != nil {
		http.Error(w, "no se pudo calcular la cadena de modelos", http.StatusInternalServerError)
		return
	}
	type settingsPageData struct {
		baseData
		MaskedKey     string
		HasKey        bool
		Models        []service.GeminiModel
		SelectedModel string
		FallbackChain []string
	}
	s.render(w, r, "settings.html", settingsPageData{
		baseData:      s.base(ctx, r, "Ajustes", "settings"),
		MaskedKey:     masked,
		HasKey:        hasKey,
		Models:        service.GeminiModels,
		SelectedModel: selected,
		FallbackChain: chain,
	}, http.StatusOK)
}

// settingsGeminiModel — POST /ajustes/gemini-model — guarda el modelo primario
// entre los gratuitos del catálogo.
func (s *Server) settingsGeminiModel(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	modelID := formString(r, "gemini_model")
	if err := s.svc.SetGeminiModel(r.Context(), modelID); err != nil {
		s.redirectWith(w, r, "/ajustes", err.Error(), "err")
		return
	}
	label := modelID
	if m, ok := service.FindGeminiModel(modelID); ok {
		label = m.Label
	}
	s.redirectWith(w, r, "/ajustes", "Modelo de Gemini actualizado: "+label+".", "ok")
}

// settingsGeminiKey — POST /ajustes/gemini-key — guarda la API key en la BD.
func (s *Server) settingsGeminiKey(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	if err := s.svc.SetGeminiKey(r.Context(), formString(r, "gemini_api_key")); err != nil {
		s.redirectWith(w, r, "/ajustes", err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/ajustes", "API key de Gemini guardada en la base de datos.", "ok")
}

// settingsFiscal — POST /ajustes/fiscal — IVA e IGTF.
func (s *Server) settingsFiscal(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	pct, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("igtf_rate_pct")), 64)
	if err != nil {
		s.redirectWith(w, r, "/ajustes", "La tasa de IGTF no es válida.", "err")
		return
	}
	rateBP := int(pct*100 + 0.5)
	pricesIncludeTax := formBool(r, "prices_include_tax")
	igtfEnabled := formBool(r, "igtf_agent_enabled")
	if err := s.svc.SetFiscalSettings(r.Context(), pricesIncludeTax, igtfEnabled, rateBP); err != nil {
		s.redirectWith(w, r, "/ajustes", fieldErrorText(err), "err")
		return
	}
	msg := "Preferencias fiscales actualizadas."
	if igtfEnabled {
		msg += " IGTF activo: confirma que el negocio es sujeto pasivo especial."
	}
	s.redirectWith(w, r, "/ajustes", msg, "ok")
}

// fieldErrorText convierte un error de validación en un mensaje legible: las
// claves internas (name_ritm_xxx) no deben llegar al usuario.
func fieldErrorText(err error) string {
	fe := service.AsFieldErrors(err)
	if fe == nil {
		return err.Error()
	}
	seen := map[string]bool{}
	msgs := make([]string, 0, len(fe))
	for _, msg := range fe {
		if msg == "" || seen[msg] {
			continue
		}
		seen[msg] = true
		msgs = append(msgs, msg)
	}
	if len(msgs) == 0 {
		return "Revisa los datos del recibo."
	}
	sort.Strings(msgs)
	return strings.Join(msgs, " ")
}

// mimeFromFilename deduce el MIME desde la extensión de los nombres que
// este propio servidor genera (img_<hex>.<ext>).
func mimeFromFilename(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	return "image/jpeg"
}
