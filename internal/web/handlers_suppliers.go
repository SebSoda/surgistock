package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

type supplierFormValues struct {
	Name    string
	TaxID   string
	Contact string
}

type suppliersPage struct {
	baseData
	Suppliers []domain.SupplierSummary
	Form      supplierFormValues
	Errors    service.FieldErrors
	OpenModal bool
}

type supplierDetailPage struct {
	baseData
	Supplier     domain.Supplier
	Invoices     []domain.ReceiptImport
	Products     []domain.SupplierProduct
	Form         supplierFormValues
	Errors       service.FieldErrors
	OpenModal    bool
	PayableTotal int64
	PaidTotal    int64
	BalanceTotal int64
}

func (s *Server) suppliersPage(w http.ResponseWriter, r *http.Request) {
	s.renderSuppliers(w, r, suppliersPage{}, http.StatusOK)
}

func (s *Server) supplierDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sup, err := s.svc.Supplier(ctx, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "no se pudo cargar el proveedor", http.StatusInternalServerError)
		return
	}
	invoices, err := s.svc.Store().ListReceiptImportsBySupplier(ctx, sup.ID, 100)
	if err != nil {
		http.Error(w, "no se pudieron cargar las facturas del proveedor", http.StatusInternalServerError)
		return
	}
	products, err := s.svc.SupplierProducts(ctx, sup.ID)
	if err != nil {
		http.Error(w, "no se pudieron cargar los productos del proveedor", http.StatusInternalServerError)
		return
	}
	page := supplierDetailPage{
		baseData: s.base(ctx, r, sup.Name, "suppliers"),
		Supplier: sup,
		Invoices: invoices,
		Products: products,
		Form: supplierFormValues{
			Name: sup.Name, TaxID: sup.TaxID, Contact: sup.Contact,
		},
	}
	for _, invoice := range invoices {
		if invoice.Status != "confirmado" {
			continue
		}
		page.PayableTotal += invoice.PayableTotalUSDCents
		page.PaidTotal += invoice.PaidUSDCents
	}
	page.BalanceTotal = page.PayableTotal - page.PaidTotal
	s.render(w, r, "supplier_detail.html", page, http.StatusOK)
}

func (s *Server) renderSuppliers(w http.ResponseWriter, r *http.Request, data suppliersPage, status int) {
	ctx := r.Context()
	suppliers, err := s.svc.Suppliers(ctx)
	if err != nil {
		http.Error(w, "no se pudieron cargar los proveedores", http.StatusInternalServerError)
		return
	}
	data.baseData = s.base(ctx, r, "Proveedores", "suppliers")
	data.Suppliers = suppliers
	s.render(w, r, "suppliers.html", data, status)
}

func (s *Server) supplierCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	form := supplierFormValues{
		Name: formString(r, "name"), TaxID: formString(r, "tax_id"), Contact: formString(r, "contact"),
	}
	sup, err := s.svc.CreateSupplier(r.Context(), form.Name, form.TaxID, form.Contact)
	if err != nil {
		data := suppliersPage{Form: form, OpenModal: true}
		if fe := service.AsFieldErrors(err); fe != nil {
			data.Errors = fe
		} else {
			data.Errors = service.FieldErrors{"general": fieldErrorText(err)}
		}
		s.renderSuppliers(w, r, data, http.StatusUnprocessableEntity)
		return
	}
	s.redirectWith(w, r, "/proveedores/"+sup.ID, "Proveedor «"+sup.Name+"» creado.", "ok")
}

func (s *Server) supplierUpdate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	form := supplierFormValues{
		Name: formString(r, "name"), TaxID: formString(r, "tax_id"), Contact: formString(r, "contact"),
	}
	if _, err := s.svc.UpdateSupplier(r.Context(), id, form.Name, form.TaxID, form.Contact); err != nil {
		sup, getErr := s.svc.Supplier(r.Context(), id)
		if getErr != nil {
			http.NotFound(w, r)
			return
		}
		invoices, _ := s.svc.Store().ListReceiptImportsBySupplier(r.Context(), id, 100)
		products, _ := s.svc.SupplierProducts(r.Context(), id)
		data := supplierDetailPage{
			baseData:  s.base(r.Context(), r, sup.Name, "suppliers"),
			Supplier:  sup,
			Invoices:  invoices,
			Products:  products,
			Form:      form,
			OpenModal: true,
		}
		if fe := service.AsFieldErrors(err); fe != nil {
			data.Errors = fe
		} else {
			data.Errors = service.FieldErrors{"general": fieldErrorText(err)}
		}
		s.render(w, r, "supplier_detail.html", data, http.StatusUnprocessableEntity)
		return
	}
	s.redirectWith(w, r, "/proveedores/"+id, "Proveedor actualizado.", "ok")
}

// ---- Importación manual ----

type manualReceiptForm struct {
	SupplierMode  string
	SupplierID    string
	Vendor        string
	VendorTaxID   string
	VendorContact string
	InvoiceNumber string
	ReceiptDate   string
	Subtotal      string
	Tax           string
	Total         string
	Notes         string
}

type manualReceiptRow struct {
	Kind       string
	ProductID  string
	Name       string
	ItemCode   string
	Quantity   string
	Unit       string
	Price      string
	LineTotal  string
	CategoryID string
	Notes      string
}

type receiptManualPage struct {
	baseData
	Suppliers    []domain.SupplierSummary
	Products     []domain.Product
	Categories   []service.CategoryOption
	SupplierRefs []domain.ProductSupplierRef
	Error        string
	Step         int
	Form         manualReceiptForm
	Rows         []manualReceiptRow
}

const manualDefaultRows = 6

func emptyManualRows(count int) []manualReceiptRow {
	rows := make([]manualReceiptRow, count)
	for i := range rows {
		rows[i] = manualReceiptRow{Kind: "existing", Quantity: "1"}
	}
	return rows
}

func (s *Server) receiptManualNew(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	suppliers, err := s.svc.Suppliers(ctx)
	if err != nil {
		http.Error(w, "no se pudieron cargar los proveedores", http.StatusInternalServerError)
		return
	}
	products, err := s.svc.Store().ListProducts(ctx, store.ProductFilter{Limit: 500})
	if err != nil {
		http.Error(w, "no se pudieron cargar los productos", http.StatusInternalServerError)
		return
	}
	categories, err := s.svc.CategoryOptions(ctx)
	if err != nil {
		http.Error(w, "no se pudieron cargar las categorías", http.StatusInternalServerError)
		return
	}
	refs, err := s.svc.Store().ListProductSupplierRefs(ctx)
	if err != nil {
		s.log.Warn("importación manual: no se pudieron cargar los códigos de proveedor", "err", err)
	}
	s.render(w, r, "receipt_manual.html", receiptManualPage{
		baseData:     s.base(ctx, r, "Importación manual", "imports"),
		Suppliers:    suppliers,
		Products:     products,
		Categories:   categories,
		SupplierRefs: refs,
		Step:         1,
		Form:         manualReceiptForm{SupplierMode: "existing"},
		Rows:         emptyManualRows(manualDefaultRows),
	}, http.StatusOK)
}

func (s *Server) receiptManualCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	form, header, err := manualHeaderFromForm(r)
	if err != nil {
		s.renderManualError(w, r, err.Error(), manualErrorStep(err.Error()), form, documentManualRows(r))
		return
	}
	items, err := manualItemsFromForm(r)
	if err != nil {
		s.renderManualError(w, r, err.Error(), 3, form, documentManualRows(r))
		return
	}
	imp, err := s.svc.CreateManualReceipt(r.Context(), service.ManualReceiptInput{
		Header: header,
		Items:  items,
	})
	if err != nil {
		message := fieldErrorText(err)
		s.renderManualError(w, r, message, manualErrorStep(message), form, documentManualRows(r))
		return
	}
	if strings.EqualFold(formString(r, "action"), "save") {
		s.redirectWith(w, r, "/importaciones/"+imp.ID,
			"Factura guardada. Revisa los productos y confirma cuando esté lista.", "ok")
		return
	}
	result, err := s.svc.ConfirmReceiptByStoredDecisions(r.Context(), imp.ID)
	if err != nil {
		s.redirectWith(w, r, "/importaciones/"+imp.ID,
			"No se pudo confirmar todavía: "+fieldErrorText(err), "err")
		return
	}
	if result.Status != "confirmado" {
		s.redirectWith(w, r, "/importaciones/"+imp.ID,
			"La factura quedó pendiente: revisa los ítems con error e inténtalo de nuevo.", "err")
		return
	}
	target := "/proveedores/" + result.SupplierID
	if result.SupplierID == "" {
		target = "/importaciones/" + result.ID
	}
	s.redirectWith(w, r, target,
		"Factura confirmada: productos creados o vinculados y stock actualizado.", "ok")
}

func manualHeaderFromForm(r *http.Request) (manualReceiptForm, service.ReceiptHeaderInput, error) {
	form := manualReceiptForm{
		SupplierMode:  formString(r, "supplier_mode"),
		SupplierID:    formString(r, "supplier_id"),
		Vendor:        formString(r, "vendor"),
		VendorTaxID:   formString(r, "vendor_tax_id"),
		VendorContact: formString(r, "vendor_contact"),
		InvoiceNumber: formString(r, "invoice_number"),
		ReceiptDate:   formString(r, "receipt_date"),
		Subtotal:      formString(r, "subtotal"),
		Tax:           formString(r, "tax"),
		Total:         formString(r, "total"),
		Notes:         formString(r, "notes"),
	}
	if form.SupplierMode == "" {
		form.SupplierMode = "existing"
	}
	header := service.ReceiptHeaderInput{
		SupplierID:    form.SupplierID,
		Vendor:        form.Vendor,
		VendorTaxID:   form.VendorTaxID,
		VendorContact: form.VendorContact,
		InvoiceNumber: form.InvoiceNumber,
		ReceiptDate:   form.ReceiptDate,
		Currency:      "USD",
		Notes:         form.Notes,
	}
	if form.SupplierMode == "existing" && form.SupplierID == "" {
		return form, header, errors.New("Selecciona un proveedor existente o crea uno nuevo.")
	}
	if form.SupplierMode == "new" {
		header.SupplierID = ""
		if strings.TrimSpace(form.Vendor) == "" {
			return form, header, errors.New("Escribe el nombre del proveedor nuevo.")
		}
	}
	var err error
	if header.SubtotalUSDCents, err = parseMoneyToCents(form.Subtotal); err != nil {
		return form, header, errors.New("El subtotal no es válido.")
	}
	if header.TaxUSDCents, err = parseMoneyToCents(form.Tax); err != nil {
		return form, header, errors.New("El impuesto no es válido.")
	}
	if header.TotalUSDCents, err = parseMoneyToCents(form.Total); err != nil {
		return form, header, errors.New("El total no es válido.")
	}
	return form, header, nil
}

func manualItemsFromForm(r *http.Request) ([]service.ReceiptItemInput, error) {
	products := r.Form["product_id"]
	names := r.Form["name"]
	codes := r.Form["item_code"]
	quantities := r.Form["qty"]
	units := r.Form["unit"]
	prices := r.Form["price"]
	lineTotals := r.Form["line_total"]
	categories := r.Form["category_id"]
	notes := r.Form["notes"]
	kinds := r.Form["item_kind"]

	max := len(products)
	for _, values := range [][]string{names, codes, quantities, units, prices, lineTotals, categories, notes, kinds} {
		if len(values) > max {
			max = len(values)
		}
	}
	items := make([]service.ReceiptItemInput, 0, max)
	for i := 0; i < max; i++ {
		productID := strings.TrimSpace(at(products, i))
		name := strings.TrimSpace(at(names, i))
		priceRaw := at(prices, i)
		notesValue := at(notes, i)
		if productID == "" && name == "" && strings.TrimSpace(priceRaw) == "" && strings.TrimSpace(notesValue) == "" {
			continue
		}
		price, err := parseMoneyToCents(priceRaw)
		if err != nil {
			return nil, errors.New("Precio inválido en la línea " + strconv.Itoa(i+1) + ".")
		}
		lineTotal, err := parseMoneyToCents(at(lineTotals, i))
		if err != nil {
			return nil, errors.New("Total inválido en la línea " + strconv.Itoa(i+1) + ".")
		}
		qty := formIntFromString(at(quantities, i), 1)
		if qty < 1 {
			qty = 1
		}
		kind := strings.TrimSpace(at(kinds, i))
		linkAction := "new"
		if kind == "" || kind == "existing" {
			linkAction = "existing"
		} else {
			productID = ""
		}
		items = append(items, service.ReceiptItemInput{
			Name:              name,
			ItemCode:          strings.TrimSpace(at(codes, i)),
			Quantity:          qty,
			Unit:              strings.TrimSpace(at(units, i)),
			UnitPriceUSDCents: price,
			LineTotalUSDCents: lineTotal,
			Notes:             strings.TrimSpace(notesValue),
			CategoryID:        strings.TrimSpace(at(categories, i)),
			LinkAction:        linkAction,
			LinkProductID:     productID,
		})
	}
	if len(items) == 0 {
		return nil, errors.New("Agrega al menos un producto a la factura.")
	}
	return items, nil
}

func documentManualRows(r *http.Request) []manualReceiptRow {
	products := r.Form["product_id"]
	names := r.Form["name"]
	codes := r.Form["item_code"]
	quantities := r.Form["qty"]
	units := r.Form["unit"]
	prices := r.Form["price"]
	lineTotals := r.Form["line_total"]
	categories := r.Form["category_id"]
	notes := r.Form["notes"]
	kinds := r.Form["item_kind"]

	max := len(products)
	for _, values := range [][]string{names, codes, quantities, units, prices, lineTotals, categories, notes, kinds} {
		if len(values) > max {
			max = len(values)
		}
	}
	rows := make([]manualReceiptRow, 0, max)
	for i := 0; i < max; i++ {
		kind := strings.TrimSpace(at(kinds, i))
		if kind == "" {
			kind = "existing"
		}
		qty := at(quantities, i)
		if strings.TrimSpace(qty) == "" {
			qty = "1"
		}
		rows = append(rows, manualReceiptRow{
			Kind:       kind,
			ProductID:  strings.TrimSpace(at(products, i)),
			Name:       at(names, i),
			ItemCode:   at(codes, i),
			Quantity:   qty,
			Unit:       at(units, i),
			Price:      at(prices, i),
			LineTotal:  at(lineTotals, i),
			CategoryID: strings.TrimSpace(at(categories, i)),
			Notes:      at(notes, i),
		})
	}
	if len(rows) < manualDefaultRows {
		rows = append(rows, emptyManualRows(manualDefaultRows-len(rows))...)
	}
	return rows
}

func manualErrorStep(message string) int {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "proveedor"):
		return 1
	case strings.Contains(lower, "fecha"), strings.Contains(lower, "subtotal"),
		strings.Contains(lower, "impuesto"), strings.Contains(lower, "total"),
		strings.Contains(lower, "moneda"):
		return 2
	}
	return 3
}

func (s *Server) renderManualError(w http.ResponseWriter, r *http.Request, message string, step int, form manualReceiptForm, rows []manualReceiptRow) {
	ctx := r.Context()
	suppliers, _ := s.svc.Suppliers(ctx)
	products, _ := s.svc.Store().ListProducts(ctx, store.ProductFilter{Limit: 500})
	categories, _ := s.svc.CategoryOptions(ctx)
	refs, _ := s.svc.Store().ListProductSupplierRefs(ctx)
	if step < 1 || step > 4 {
		step = 1
	}
	s.render(w, r, "receipt_manual.html", receiptManualPage{
		baseData:     s.base(ctx, r, "Importación manual", "imports"),
		Suppliers:    suppliers,
		Products:     products,
		Categories:   categories,
		SupplierRefs: refs,
		Error:        message,
		Step:         step,
		Form:         form,
		Rows:         rows,
	}, http.StatusUnprocessableEntity)
}

// ---- Respuesta JSON pegada manualmente ----

func (s *Server) receiptPaste(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	raw := r.FormValue("raw_response")
	imp, err := s.svc.CreateReceiptFromJSON(r.Context(), raw)
	if err != nil {
		s.renderReceiptForm(w, r, raw, fieldErrorText(err))
		return
	}
	s.redirectWith(w, r, "/importaciones/"+imp.ID,
		"Respuesta importada. Revisa los productos y confirma cuando esté lista.", "ok")
}

func (s *Server) receiptPasteExisting(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	if _, err := s.svc.FillReceiptFromJSON(r.Context(), id, r.FormValue("raw_response")); err != nil {
		s.redirectWith(w, r, "/importaciones/"+id, fieldErrorText(err), "err")
		return
	}
	s.redirectWith(w, r, "/importaciones/"+id,
		"Respuesta aplicada. Revisa los productos y confirma cuando esté lista.", "ok")
}

func formIntFromString(raw string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return n
}
