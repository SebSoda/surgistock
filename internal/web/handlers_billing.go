package web

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

// ---- Clientes ----

type customersPageData struct {
	baseData
	Customers []domain.Customer
	Editing   *domain.Customer
	Form      clientFormValues
	Error     string
	Warning   string
	OpenModal bool
}

type clientFormValues struct {
	Name      string
	Kind      string
	TaxPrefix string
	TaxNumber string
	Email     string
	Phone     string
	Address   string
	Notes     string
}

func defaultTaxPrefix(kind string) string {
	if kind == "paciente" {
		return "V"
	}
	return "J"
}

func splitTaxID(taxID string) (string, string) {
	normalized := domain.NormalizeRIF(taxID)
	if len(normalized) >= 2 && normalized[1] == '-' {
		return strings.ToUpper(normalized[:1]), normalized[2:]
	}
	return "", strings.TrimSpace(taxID)
}

func clientFormFromCustomer(c domain.Customer) clientFormValues {
	prefix, number := splitTaxID(c.TaxID)
	if prefix == "" {
		prefix = defaultTaxPrefix(c.Kind)
	}
	return clientFormValues{
		Name: c.Name, Kind: c.Kind, TaxPrefix: prefix, TaxNumber: number,
		Email: c.Email, Phone: c.Phone, Address: c.Address, Notes: c.Notes,
	}
}

func clientFormFromRequest(r *http.Request) clientFormValues {
	kind := formString(r, "kind")
	if kind == "" {
		kind = "paciente"
	}
	prefix := strings.ToUpper(formString(r, "tax_prefix"))
	number := formString(r, "tax_id_number")
	if number == "" {
		if legacy := formString(r, "tax_id"); legacy != "" {
			legacyPrefix, legacyNumber := splitTaxID(legacy)
			if prefix == "" {
				prefix = legacyPrefix
			}
			number = legacyNumber
		}
	}
	if prefix == "" {
		prefix = defaultTaxPrefix(kind)
	}
	return clientFormValues{
		Name: formString(r, "name"), Kind: kind, TaxPrefix: prefix, TaxNumber: number,
		Email: formString(r, "email"), Phone: formString(r, "phone"),
		Address: formString(r, "address"), Notes: formString(r, "notes"),
	}
}

func (f clientFormValues) fullTaxID() string {
	number := strings.TrimSpace(f.TaxNumber)
	if number == "" {
		return ""
	}
	prefix := strings.TrimSpace(f.TaxPrefix)
	if prefix == "" {
		prefix = defaultTaxPrefix(f.Kind)
	}
	return prefix + "-" + number
}

func (f clientFormValues) input() service.CustomerInput {
	return service.CustomerInput{
		Name: f.Name, Kind: f.Kind, TaxID: f.fullTaxID(),
		Email: f.Email, Phone: f.Phone, Address: f.Address, Notes: f.Notes,
	}
}

func (s *Server) customersPage(w http.ResponseWriter, r *http.Request) {
	s.renderCustomers(w, r, customersPageData{
		Form: clientFormValues{Kind: "paciente", TaxPrefix: "V"},
	})
}

func (s *Server) customerEditPage(w http.ResponseWriter, r *http.Request) {
	customer, err := s.svc.Customer(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.renderCustomers(w, r, customersPageData{
		Editing: &customer,
		Form:    clientFormFromCustomer(customer),
	})
}

func (s *Server) renderCustomers(w http.ResponseWriter, r *http.Request, data customersPageData) {
	customers, err := s.svc.Customers(r.Context(), true)
	if err != nil {
		http.Error(w, "no se pudieron listar los clientes", http.StatusInternalServerError)
		return
	}
	data.baseData = s.base(r.Context(), r, "Clientes", "customers")
	data.Customers = customers
	s.render(w, r, "customers.html", data, http.StatusOK)
}

func (s *Server) customerCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	form := clientFormFromRequest(r)
	customer, err := s.svc.CreateCustomer(r.Context(), form.input())
	if err != nil {
		s.renderCustomers(w, r, customersPageData{Form: form, Error: fieldErrorText(err), OpenModal: true})
		return
	}
	warning := ""
	if customer.TaxID != "" && !domain.RIFValid(customer.TaxID) {
		warning = "El RIF " + customer.TaxID + " no supera la verificación del dígito; revísalo antes de facturar."
	}
	s.redirectWith(w, r, "/clientes", "Cliente «"+customer.Name+"» creado. "+warning, "ok")
}

func (s *Server) customerUpdate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	form := clientFormFromRequest(r)
	if _, err := s.svc.UpdateCustomer(r.Context(), id, form.input()); err != nil {
		customer, _ := s.svc.Customer(r.Context(), id)
		s.renderCustomers(w, r, customersPageData{Editing: &customer, Form: form, Error: fieldErrorText(err), OpenModal: true})
		return
	}
	s.redirectWith(w, r, "/clientes", "Cliente actualizado.", "ok")
}

func clientInput(r *http.Request) service.CustomerInput {
	return clientFormFromRequest(r).input()
}

// ---- Documentos ----

type documentsPageData struct {
	baseData
	Documents []domain.Document
	Filter    store.DocumentFilter
	Total     int
}

func (s *Server) documentsPage(w http.ResponseWriter, r *http.Request) {
	filter := store.DocumentFilter{
		DocType: r.URL.Query().Get("tipo"),
		Status:  r.URL.Query().Get("estado"),
		Query:   r.URL.Query().Get("q"),
		Limit:   100,
	}
	docs, err := s.svc.Documents(r.Context(), filter)
	if err != nil {
		http.Error(w, "no se pudieron listar los documentos", http.StatusInternalServerError)
		return
	}
	total, _ := s.svc.CountDocuments(r.Context(), filter)
	s.render(w, r, "documents.html", documentsPageData{
		baseData:  s.base(r.Context(), r, "Documentos", "documents"),
		Documents: docs,
		Filter:    filter,
		Total:     total,
	}, http.StatusOK)
}

type documentFormValues struct {
	DocType       string
	CustomerID    string
	Notes         string
	IncludeTax    bool
	OperationDate string
	BackorderETA  string
}

type documentLineRow struct {
	ProductID   string
	Description string
	Quantity    string
	Price       string
	Discount    string
	ItemKind    string
	TaxKind     string
	Fulfillment string
}

type documentNewPageData struct {
	baseData
	Customers []domain.Customer
	Products  []domain.Product
	Error     string
	Step      int
	Form      documentFormValues
	Rows      []documentLineRow
}

const documentDefaultRows = 8

func emptyDocumentRows(count int) []documentLineRow {
	rows := make([]documentLineRow, count)
	for i := range rows {
		rows[i] = documentLineRow{
			Quantity:    "1",
			ItemKind:    domain.ItemProduct,
			TaxKind:     domain.TaxGravado,
			Fulfillment: domain.FulfillmentStock,
		}
	}
	return rows
}

func documentFormFromRequest(r *http.Request) documentFormValues {
	return documentFormValues{
		DocType:       formString(r, "doc_type"),
		CustomerID:    formString(r, "customer_id"),
		Notes:         formString(r, "notes"),
		IncludeTax:    formBool(r, "include_tax"),
		OperationDate: formString(r, "operation_date"),
		BackorderETA:  formString(r, "backorder_eta"),
	}
}

func documentRowsFromRequest(r *http.Request) []documentLineRow {
	products := r.Form["product_id"]
	descriptions := r.Form["description"]
	quantities := r.Form["qty"]
	prices := r.Form["price"]
	discounts := r.Form["discount"]
	kinds := r.Form["item_kind"]
	taxKinds := r.Form["tax_kind"]
	fulfillments := r.Form["fulfillment"]

	max := len(products)
	for _, values := range [][]string{descriptions, quantities, prices, discounts, kinds, taxKinds, fulfillments} {
		if len(values) > max {
			max = len(values)
		}
	}

	rows := make([]documentLineRow, 0, max)
	for i := 0; i < max; i++ {
		kind := strings.TrimSpace(at(kinds, i))
		if kind == "" {
			kind = domain.ItemProduct
		}
		tax := strings.TrimSpace(at(taxKinds, i))
		if tax == "" {
			tax = domain.TaxGravado
		}
		fulfillment := strings.TrimSpace(at(fulfillments, i))
		if fulfillment == "" {
			fulfillment = domain.FulfillmentStock
		}
		qty := at(quantities, i)
		if strings.TrimSpace(qty) == "" {
			qty = "1"
		}
		rows = append(rows, documentLineRow{
			ProductID:   strings.TrimSpace(at(products, i)),
			Description: at(descriptions, i),
			Quantity:    qty,
			Price:       at(prices, i),
			Discount:    at(discounts, i),
			ItemKind:    kind,
			TaxKind:     tax,
			Fulfillment: fulfillment,
		})
	}
	if len(rows) < documentDefaultRows {
		rows = append(rows, emptyDocumentRows(documentDefaultRows-len(rows))...)
	}
	return rows
}

func documentErrorStep(message string) int {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "fecha"):
		return 3
	case strings.Contains(lower, "línea"), strings.Contains(lower, "linea"),
		strings.Contains(lower, "cantidad"), strings.Contains(lower, "precio"),
		strings.Contains(lower, "descuento"), strings.Contains(lower, "producto"),
		strings.Contains(lower, "servicio"), strings.Contains(lower, "descripción"),
		strings.Contains(lower, "descripcion"), strings.Contains(lower, "total"):
		return 2
	case strings.Contains(lower, "cliente"), strings.Contains(lower, "tipo de documento"):
		return 1
	}
	return 1
}

func (s *Server) documentNewPage(w http.ResponseWriter, r *http.Request) {
	customers, err := s.svc.Customers(r.Context(), false)
	if err != nil {
		http.Error(w, "no se pudieron cargar los clientes", http.StatusInternalServerError)
		return
	}
	products, err := s.svc.Store().ListProducts(r.Context(), store.ProductFilter{Limit: 500})
	if err != nil {
		http.Error(w, "no se pudieron cargar los productos", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "document_new.html", documentNewPageData{
		baseData:  s.base(r.Context(), r, "Nueva cotización / factura", "documents"),
		Customers: customers,
		Products:  products,
		Step:      1,
		Form:      documentFormValues{DocType: domain.DocPresupuesto},
		Rows:      emptyDocumentRows(documentDefaultRows),
	}, http.StatusOK)
}

func (s *Server) documentCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	operationDate, err := parseDate(formString(r, "operation_date"))
	if err != nil {
		s.renderDocumentError(w, r, "La fecha de operación no es válida.", 3)
		return
	}
	backorderETA, err := parseDate(formString(r, "backorder_eta"))
	if err != nil {
		s.renderDocumentError(w, r, "La fecha estimada de entrega no es válida.", 3)
		return
	}

	products := r.Form["product_id"]
	descriptions := r.Form["description"]
	quantities := r.Form["qty"]
	prices := r.Form["price"]
	discounts := r.Form["discount"]
	kinds := r.Form["item_kind"]
	taxKinds := r.Form["tax_kind"]
	fulfillments := r.Form["fulfillment"]

	var lines []service.DocumentLineInput
	hasBackorder := false
	max := len(products)
	for _, values := range [][]string{descriptions, quantities, prices, discounts, kinds, taxKinds, fulfillments} {
		if len(values) > max {
			max = len(values)
		}
	}
	for i := 0; i < max; i++ {
		productID := strings.TrimSpace(at(products, i))
		description := at(descriptions, i)
		itemKind := strings.TrimSpace(at(kinds, i))
		if itemKind == "" {
			if productID != "" {
				itemKind = domain.ItemProduct
			} else {
				itemKind = domain.ItemService
			}
		}
		if productID == "" && strings.TrimSpace(description) == "" && strings.TrimSpace(at(prices, i)) == "" {
			continue
		}
		if itemKind == domain.ItemProduct && productID == "" {
			s.renderDocumentError(w, r, "La línea "+strconv.Itoa(i+1)+" está marcada como producto pero no tiene un producto seleccionado. Elige uno o cámbiala a servicio.", 2)
			return
		}
		if itemKind != domain.ItemProduct && productID != "" {
			s.renderDocumentError(w, r, "La línea "+strconv.Itoa(i+1)+" es un servicio y no debe llevar producto.", 2)
			return
		}
		qty, _ := strconv.Atoi(strings.TrimSpace(at(quantities, i)))
		if qty <= 0 {
			qty = 1
		}
		price, err := parseMoneyToCents(at(prices, i))
		if err != nil {
			s.renderDocumentError(w, r, "Precio inválido en la línea "+strconv.Itoa(i+1)+".", 2)
			return
		}
		discount, err := parseMoneyToCents(at(discounts, i))
		if err != nil {
			s.renderDocumentError(w, r, "Descuento inválido en la línea "+strconv.Itoa(i+1)+".", 2)
			return
		}
		fulfillment := strings.TrimSpace(at(fulfillments, i))
		if fulfillment == "" {
			fulfillment = domain.FulfillmentStock
		}
		if fulfillment == domain.FulfillmentBackorder && itemKind == domain.ItemProduct {
			hasBackorder = true
		}
		lines = append(lines, service.DocumentLineInput{
			ProductID: productID, Description: description, Quantity: qty,
			UnitPrice: price, Discount: discount,
			ItemKind: itemKind, TaxKind: at(taxKinds, i), Fulfillment: fulfillment,
		})
	}
	if hasBackorder && backorderETA == nil {
		s.renderDocumentError(w, r, "Indica la fecha estimada de entrega para las líneas bajo pedido.", 3)
		return
	}

	doc, err := s.svc.CreateDocument(r.Context(), service.DocumentInput{
		DocType:          formString(r, "doc_type"),
		CustomerID:       formString(r, "customer_id"),
		Notes:            formString(r, "notes"),
		PricesIncludeTax: formBool(r, "include_tax"),
		OperationDate:    operationDate,
		BackorderETA:     backorderETA,
		Lines:            lines,
	})
	if err != nil {
		message := fieldErrorText(err)
		s.renderDocumentError(w, r, message, documentErrorStep(message))
		return
	}
	issues, _ := s.svc.DocumentStockIssues(r.Context(), doc)
	if len(issues) > 0 {
		s.redirectWith(w, r, "/documentos/"+doc.ID,
			"Documento "+doc.InternalNumber+" guardado como borrador. "+service.StockIssueText(issues), "err")
		return
	}
	s.redirectWith(w, r, "/documentos/"+doc.ID, "Documento "+doc.InternalNumber+" creado.", "ok")
}

func (s *Server) renderDocumentError(w http.ResponseWriter, r *http.Request, message string, step int) {
	customers, _ := s.svc.Customers(r.Context(), false)
	products, _ := s.svc.Store().ListProducts(r.Context(), store.ProductFilter{Limit: 500})
	form := documentFormFromRequest(r)
	if form.DocType == "" {
		form.DocType = domain.DocPresupuesto
	}
	if step < 1 || step > 4 {
		step = 1
	}
	s.render(w, r, "document_new.html", documentNewPageData{
		baseData:  s.base(r.Context(), r, "Nueva cotización / factura", "documents"),
		Customers: customers,
		Products:  products,
		Error:     message,
		Step:      step,
		Form:      form,
		Rows:      documentRowsFromRequest(r),
	}, http.StatusUnprocessableEntity)
}

type documentDetailData struct {
	baseData
	Document    domain.Document
	StockIssues []service.StockIssue
	HasProducts bool
	Error       string
}

func (s *Server) documentDetail(w http.ResponseWriter, r *http.Request) {
	doc, err := s.svc.Document(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	issues, _ := s.svc.DocumentStockIssues(r.Context(), doc)
	hasProducts := false
	for _, line := range doc.Lines {
		if line.ItemKind == domain.ItemProduct {
			hasProducts = true
			break
		}
	}
	s.render(w, r, "document_detail.html", documentDetailData{
		baseData:    s.base(r.Context(), r, doc.InternalNumber, "documents"),
		Document:    doc,
		StockIssues: issues,
		HasProducts: hasProducts,
	}, http.StatusOK)
}

func (s *Server) documentSetBackorders(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	eta, err := parseDate(formString(r, "backorder_eta"))
	if err != nil {
		s.redirectWith(w, r, "/documentos/"+id, "La fecha de entrega no es válida.", "err")
		return
	}
	doc, err := s.svc.SetDocumentBackorders(r.Context(), id, service.BackorderSelection{
		LineIDs:      r.Form["backorder_line"],
		BackorderETA: eta,
	})
	if err != nil {
		s.redirectWith(w, r, "/documentos/"+id, fieldErrorText(err), "err")
		return
	}
	issues, _ := s.svc.DocumentStockIssues(r.Context(), doc)
	if len(issues) > 0 {
		s.redirectWith(w, r, "/documentos/"+id,
			"Se actualizaron las líneas. Aún hay faltantes: "+service.StockIssueText(issues), "err")
		return
	}
	s.redirectWith(w, r, "/documentos/"+id, "Líneas bajo pedido actualizadas. Ya puedes emitir.", "ok")
}

func (s *Server) backordersPage(w http.ResponseWriter, r *http.Request) {
	backorders, err := s.svc.PendingBackorders(r.Context())
	if err != nil {
		http.Error(w, "no se pudieron listar los productos bajo pedido", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "backorders.html", struct {
		baseData
		Backorders []domain.PendingBackorder
	}{
		baseData:   s.base(r.Context(), r, "Por pedir", "backorders"),
		Backorders: backorders,
	}, http.StatusOK)
}

func (s *Server) backorderFulfill(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	quantity := formInt(r, "quantity", 0)
	if _, err := s.svc.FulfillBackorder(r.Context(), id, quantity); err != nil {
		s.redirectWith(w, r, "/por-pedir", "No se pudo recibir: "+fieldErrorText(err), "err")
		return
	}
	s.redirectWith(w, r, "/por-pedir", "Entrega registrada y stock descontado.", "ok")
}

func (s *Server) documentIssue(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	doc, err := s.svc.IssueDocument(r.Context(), id)
	if err != nil {
		msg := fieldErrorText(err)
		if !strings.HasPrefix(msg, "No se puede emitir") {
			msg = "No se pudo emitir: " + msg
		}
		s.redirectWith(w, r, "/documentos/"+id, msg, "err")
		return
	}
	s.redirectWith(w, r, "/documentos/"+id, "Documento "+doc.InternalNumber+" emitido.", "ok")
}

func (s *Server) documentCancel(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	credit, err := s.svc.CancelDocument(r.Context(), id, formString(r, "reason"))
	if err != nil {
		s.redirectWith(w, r, "/documentos/"+id, "No se pudo anular: "+fieldErrorText(err), "err")
		return
	}
	s.redirectWith(w, r, "/documentos/"+credit.ID, "Documento anulado. Nota de crédito "+credit.InternalNumber+".", "ok")
}

func (s *Server) documentPayment(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	amount, err := parseMoneyToCents(formString(r, "amount"))
	if err != nil || amount == nil {
		s.redirectWith(w, r, "/documentos/"+id, "Monto de pago inválido.", "err")
		return
	}
	var rate *int64
	if raw := strings.TrimSpace(formString(r, "rate")); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || value <= 0 {
			s.redirectWith(w, r, "/documentos/"+id, "Tasa de pago inválida.", "err")
			return
		}
		micros := int64(value*1_000_000 + 0.5)
		rate = &micros
	}
	if err := s.svc.AddPayment(r.Context(), id, service.PaymentInput{
		Method:    formString(r, "method"),
		Currency:  formString(r, "currency"),
		Amount:    *amount,
		Rate:      rate,
		Reference: formString(r, "reference"),
	}); err != nil {
		s.redirectWith(w, r, "/documentos/"+id, "No se pudo registrar el pago: "+fieldErrorText(err), "err")
		return
	}
	s.redirectWith(w, r, "/documentos/"+id, "Pago registrado.", "ok")
}

func (s *Server) receivablesPage(w http.ResponseWriter, r *http.Request) {
	docs, err := s.svc.Receivables(r.Context())
	if err != nil {
		http.Error(w, "no se pudo calcular la cartera", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "receivables.html", documentsPageData{
		baseData:  s.base(r.Context(), r, "Cuentas por cobrar", "receivables"),
		Documents: docs,
		Total:     len(docs),
	}, http.StatusOK)
}

// ---- Libros ----

func (s *Server) salesBookCSV(w http.ResponseWriter, r *http.Request) {
	month := validMonth(r.URL.Query().Get("mes"))
	rows, err := s.svc.Store().SalesBook(r.Context(), month)
	if err != nil {
		http.Error(w, "no se pudo generar el libro", http.StatusInternalServerError)
		return
	}
	s.writeCSV(w, "libro_ventas_"+month+".csv", func(cw *csv.Writer) {
		_ = cw.Write([]string{"Documento", "Fecha", "Cliente", "RIF", "Tipo", "Estado", "Fiscal",
			"Base USD", "IVA USD", "Total USD", "Total Bs"})
		for _, row := range rows {
			_ = cw.Write([]string{
				csvCell(row.Number), row.IssuedAt.Format("02/01/2006"),
				csvCell(row.Customer), csvCell(row.CustomerRIF),
				domain.DocTypeLabel(row.DocType), domain.DocStatusLabel(row.Status),
				row.Fiscal, money(row.NetUSD), money(row.TaxUSD), money(row.TotalUSD),
				optMoney(row.TotalVES),
			})
		}
	})
}

func (s *Server) purchasesBookCSV(w http.ResponseWriter, r *http.Request) {
	month := validMonth(r.URL.Query().Get("mes"))
	rows, err := s.svc.Store().PurchasesBook(r.Context(), month)
	if err != nil {
		http.Error(w, "no se pudo generar el libro", http.StatusInternalServerError)
		return
	}
	s.writeCSV(w, "libro_compras_"+month+".csv", func(cw *csv.Writer) {
		_ = cw.Write([]string{"Recibo", "Proveedor", "RIF", "Factura", "Fecha", "Moneda",
			"Base USD", "IVA USD", "Total USD"})
		for _, row := range rows {
			_ = cw.Write([]string{
				row.ImportID, csvCell(row.Vendor), csvCell(row.VendorRIF),
				csvCell(row.InvoiceNumber), row.ReceiptDate, row.Currency,
				optMoney(row.Subtotal), optMoney(row.Tax), optMoney(row.Total),
			})
		}
	})
}

func (s *Server) writeCSV(w http.ResponseWriter, filename string, fill func(*csv.Writer)) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	fill(cw)
	cw.Flush()
}

func csvCell(v string) string {
	v = strings.TrimSpace(v)
	if v != "" && strings.ContainsRune("=+-@", rune(v[0])) {
		return "'" + v
	}
	return v
}

func money(cents int64) string { return fmt.Sprintf("%.2f", float64(cents)/100) }

func optMoney(cents *int64) string {
	if cents == nil {
		return ""
	}
	return money(*cents)
}

func validMonth(raw string) string {
	t, err := time.Parse("2006-01", strings.TrimSpace(raw))
	if err != nil {
		return time.Now().UTC().Format("2006-01")
	}
	return t.Format("2006-01")
}

func at(values []string, i int) string {
	if i < 0 || i >= len(values) {
		return ""
	}
	return values[i]
}
