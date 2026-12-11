package web

import (
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/store"
)

type ledgerAging struct {
	Label string
	Count int
	Total int64
}

type ledgerPageData struct {
	baseData
	Month           string
	RangeLabel      string
	All             bool
	Entries         []store.LedgerEntry
	Opening         int64
	Closing         int64
	Totals          store.CashTotals
	Receivables     []domain.Document
	ReceivableTotal int64
	Aging           []ledgerAging
	Payables        []store.SupplierPayable
	PayableTotal    int64
	Reconcile       []store.SupplierPayable
	ReconcileTotal  int64
	Expected        []store.ExpectedPurchase
	ExpectedTotal   int64
	OpenQuotesTotal int64
	Products        []store.ProductResult
	ProductUnits    int
	ProductRevenue  int64
	ProductCost     int64
	ProductMargin   int64
	CanSeeCosts     bool
}

func (s *Server) ledgerPage(w http.ResponseWriter, r *http.Request) {
	data, err := s.ledgerView(r)
	if err != nil {
		s.log.Error("libro contable", "err", err)
		http.Error(w, "no se pudo cargar el libro contable", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "ledger.html", data, http.StatusOK)
}

func (s *Server) ledgerView(r *http.Request) (ledgerPageData, error) {
	ctx := r.Context()
	from, to, month, all := ledgerRange(r)
	entries, err := s.svc.Store().LedgerEntries(ctx, from, to)
	if err != nil {
		return ledgerPageData{}, err
	}
	openingTotals, err := s.svc.Store().CashTotalsBefore(ctx, from)
	if err != nil {
		return ledgerPageData{}, err
	}
	receivables, err := s.svc.Receivables(ctx)
	if err != nil {
		return ledgerPageData{}, err
	}
	payables, err := s.svc.Store().ListSupplierPayables(ctx)
	if err != nil {
		return ledgerPageData{}, err
	}
	expected, err := s.svc.Store().ExpectedPurchases(ctx)
	if err != nil {
		return ledgerPageData{}, err
	}
	quotes, err := s.svc.Store().OpenQuotesTotal(ctx)
	if err != nil {
		return ledgerPageData{}, err
	}
	products, err := s.svc.Store().ProductResults(ctx, from, to)
	if err != nil {
		return ledgerPageData{}, err
	}

	data := ledgerPageData{
		baseData:        s.base(ctx, r, "Libro contable", "ledger"),
		Month:           month,
		RangeLabel:      ledgerRangeLabel(month, all),
		All:             all,
		Entries:         entries,
		Opening:         openingTotals.In - openingTotals.Out,
		Receivables:     receivables,
		Payables:        payables,
		Expected:        expected,
		OpenQuotesTotal: quotes,
	}
	data.CanSeeCosts = data.baseData.CanSeeCosts

	now := time.Now()
	balance := data.Opening
	for i := range entries {
		data.Totals.In += entries[i].InUSD
		data.Totals.Out += entries[i].OutUSD
		balance += entries[i].InUSD - entries[i].OutUSD
		entries[i].BalanceUSD = balance
	}
	data.Entries = entries
	data.Closing = balance

	buckets := []ledgerAging{
		{Label: "0–30 días"},
		{Label: "31–60 días"},
		{Label: "Más de 60 días"},
	}
	for _, doc := range receivables {
		data.ReceivableTotal += doc.BalanceUSD
		issued := doc.CreatedAt
		if doc.IssuedAt != nil {
			issued = *doc.IssuedAt
		}
		days := int(now.Sub(issued).Hours() / 24)
		switch {
		case days <= 30:
			buckets[0].Count++
			buckets[0].Total += doc.BalanceUSD
		case days <= 60:
			buckets[1].Count++
			buckets[1].Total += doc.BalanceUSD
		default:
			buckets[2].Count++
			buckets[2].Total += doc.BalanceUSD
		}
	}
	data.Aging = buckets

	for _, payable := range payables {
		data.PayableTotal += payable.Balance
		if payable.Status == "por_conciliar" {
			data.Reconcile = append(data.Reconcile, payable)
			data.ReconcileTotal += payable.Balance
		}
	}
	for _, item := range expected {
		data.ExpectedTotal += item.Total
	}
	for _, product := range products {
		data.ProductUnits += product.Units
		data.ProductRevenue += product.RevenueUSD
		data.ProductCost += product.CostUSD
	}
	data.ProductMargin = data.ProductRevenue - data.ProductCost
	if len(products) > 60 {
		products = products[:60]
	}
	data.Products = products
	return data, nil
}

func (s *Server) ledgerCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from, to, month, all := ledgerRange(r)
	entries, err := s.svc.Store().LedgerEntries(ctx, from, to)
	if err != nil {
		http.Error(w, "no se pudo exportar el libro", http.StatusInternalServerError)
		return
	}
	openingTotals, err := s.svc.Store().CashTotalsBefore(ctx, from)
	if err != nil {
		http.Error(w, "no se pudo exportar el libro", http.StatusInternalServerError)
		return
	}
	balance := openingTotals.In - openingTotals.Out
	filename := "libro_contable_" + month + ".csv"
	if all {
		filename = "libro_contable_todo.csv"
	}
	s.writeCSV(w, filename, func(cw *csv.Writer) {
		_ = cw.Write([]string{"Fecha", "Tipo", "Contraparte", "Referencia", "Método", "Entrada USD", "Salida USD", "Saldo USD"})
		_ = cw.Write([]string{"", "Saldo inicial", "", "", "", "", "", money(balance)})
		for _, entry := range entries {
			balance += entry.InUSD - entry.OutUSD
			kind := "Cobro"
			if entry.Kind == "pago_proveedor" {
				kind = "Pago a proveedor"
			}
			_ = cw.Write([]string{
				entry.Date.Local().Format("02/01/2006"),
				kind,
				csvCell(entry.Party),
				csvCell(entry.Reference),
				csvCell(entry.Method),
				money(entry.InUSD),
				money(entry.OutUSD),
				money(balance),
			})
		}
		_ = cw.Write([]string{"", "Saldo final", "", "", "", "", "", money(balance)})
	})
}

func ledgerRange(r *http.Request) (from, to time.Time, month string, all bool) {
	all = r.URL.Query().Get("todo") == "1"
	month = strings.TrimSpace(r.URL.Query().Get("mes"))
	if all {
		return time.Time{}, time.Now().AddDate(0, 0, 1), "todo", true
	}
	month = validMonth(month)
	start, _ := time.Parse("2006-01", month)
	return start, start.AddDate(0, 1, 0), month, false
}

func ledgerRangeLabel(month string, all bool) string {
	if all {
		return "Todo el historial"
	}
	parsed, err := time.Parse("2006-01", month)
	if err != nil {
		return month
	}
	names := []string{"enero", "febrero", "marzo", "abril", "mayo", "junio",
		"julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
	return names[int(parsed.Month())-1] + " " + parsed.Format("2006")
}
