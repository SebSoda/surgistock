package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

const pageSize = 20

type filtersView struct {
	Q          string
	CategoryID string
	Stock      string
}

type dashboardPage struct {
	baseData
	Products   []domain.Product
	Categories []service.CategoryOption
	Metrics    store.Metrics
	Expiry     store.ExpiryCounts
	Filter     filtersView
	Page       int
	TotalPages int
	Total      int
	PrevHref   string
	NextHref   string
	ExportHref string
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	data, err := s.dashboardView(r)
	if err != nil {
		s.log.Error("dashboard", "err", err)
		http.Error(w, "no se pudo cargar el catálogo", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "dashboard.html", data, http.StatusOK)
}

func (s *Server) dashboardView(r *http.Request) (dashboardPage, error) {
	ctx := r.Context()
	filter, err := s.productFilter(ctx, r)
	if err != nil {
		return dashboardPage{}, err
	}

	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			page = n
		}
	}
	filter.Limit = pageSize
	filter.Offset = (page - 1) * pageSize

	products, err := s.svc.Store().ListProducts(ctx, filter)
	if err != nil {
		return dashboardPage{}, err
	}
	total, err := s.svc.Store().CountProducts(ctx, filter)
	if err != nil {
		return dashboardPage{}, err
	}
	metrics, err := s.svc.Store().Metrics(ctx)
	if err != nil {
		return dashboardPage{}, err
	}
	options, err := s.svc.CategoryOptions(ctx)
	if err != nil {
		return dashboardPage{}, err
	}
	expiry, err := s.svc.Store().ExpiryCounts(ctx, time.Now().UTC())
	if err != nil {
		return dashboardPage{}, err
	}

	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}

	data := dashboardPage{
		baseData:   s.base(ctx, r, "Catálogo quirúrgico", "dashboard"),
		Products:   products,
		Categories: options,
		Metrics:    metrics,
		Expiry:     expiry,
		Filter: filtersView{
			Q:          r.URL.Query().Get("q"),
			CategoryID: r.URL.Query().Get("cat"),
			Stock:      r.URL.Query().Get("stock"),
		},
		Page:       page,
		TotalPages: totalPages,
		Total:      total,
	}
	data.PrevHref = pageHref(r.URL.Query(), page-1)
	data.NextHref = pageHref(r.URL.Query(), page+1)
	data.ExportHref = exportHref(r.URL.Query())
	return data, nil
}

func exportHref(values url.Values) string {
	clone := url.Values{}
	for _, key := range []string{"q", "cat", "sub", "stock", "sale"} {
		if v := values.Get(key); v != "" {
			clone.Set(key, v)
		}
	}
	if enc := clone.Encode(); enc != "" {
		return "/export.csv?" + enc
	}
	return "/export.csv"
}

func pageHref(values url.Values, page int) string {
	clone := url.Values{}
	for k, v := range values {
		clone[k] = v
	}
	if page <= 1 {
		clone.Del("page")
	} else {
		clone.Set("page", strconv.Itoa(page))
	}
	if enc := clone.Encode(); enc != "" {
		return "/?" + enc
	}
	return "/"
}

// productFilterForExport reutiliza los filtros del catálogo sin paginar.
func (s *Server) productFilterForExport(ctx context.Context, r *http.Request) (store.ProductFilter, error) {
	filter, err := s.productFilter(ctx, r)
	if err != nil {
		return filter, err
	}
	filter.Limit = 0
	filter.Offset = 0
	return filter, nil
}
