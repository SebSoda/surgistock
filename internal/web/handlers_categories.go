package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

type categoriesPage struct {
	baseData
	Tree               []domain.Category
	Categories         []service.CategoryOption
	Products           []domain.Product
	ProductsByCategory map[string][]domain.Product
}

func (s *Server) categories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tree, err := s.svc.CategoryTree(ctx)
	if err != nil {
		s.log.Error("árbol de categorías", "err", err)
		http.Error(w, "no se pudieron cargar las categorías", http.StatusInternalServerError)
		return
	}
	options, err := s.svc.CategoryOptions(ctx)
	if err != nil {
		http.Error(w, "no se pudieron cargar las categorías", http.StatusInternalServerError)
		return
	}
	products, err := s.svc.Store().ListProductsForPicker(ctx, "")
	if err != nil {
		http.Error(w, "no se pudieron cargar los productos", http.StatusInternalServerError)
		return
	}
	byCategory := make(map[string][]domain.Product, len(options))
	for _, product := range products {
		byCategory[product.CategoryID] = append(byCategory[product.CategoryID], product)
	}
	s.render(w, r, "categories.html", categoriesPage{
		baseData:           s.base(ctx, r, "Gestión de categorías", "categories"),
		Tree:               tree,
		Categories:         options,
		Products:           products,
		ProductsByCategory: byCategory,
	}, http.StatusOK)
}

func (s *Server) categoryCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	_, err := s.svc.CreateCategory(r.Context(), formString(r, "name"), formString(r, "parent_id"))
	if err != nil {
		s.redirectWith(w, r, "/categorias", err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/categorias", "Categoría creada.", "ok")
}

func (s *Server) categoryRename(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	if err := s.svc.RenameCategory(r.Context(), r.PathValue("id"), formString(r, "name")); err != nil {
		s.redirectWith(w, r, "/categorias", err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/categorias", "Categoría renombrada. Los productos se actualizan por referencia.", "ok")
}

func (s *Server) categoryDelete(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	if err := s.svc.DeleteCategory(r.Context(), r.PathValue("id"), formString(r, "destination_id")); err != nil {
		s.redirectWith(w, r, "/categorias", err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/categorias", "Categoría eliminada y productos reasignados.", "ok")
}

func (s *Server) setRate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	rate, err := strconv.ParseFloat(formString(r, "rate"), 64)
	if err != nil {
		s.redirectWith(w, r, backPath(r, "/"), "La tasa debe ser un número válido.", "err")
		return
	}
	if err := s.svc.SetExchangeRate(r.Context(), rate); err != nil {
		s.redirectWith(w, r, backPath(r, "/"), err.Error(), "err")
		return
	}
	s.redirectWith(w, r, backPath(r, "/"), fmt.Sprintf("Tasa actualizada: 1 USD = %.2f", rate), "ok")
}

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := s.productFilterForExport(r.Context(), r)
	if err != nil {
		http.Error(w, "filtros inválidos", http.StatusBadRequest)
		return
	}
	payload, err := s.svc.ExportCSV(r.Context(), filter)
	if err != nil {
		s.log.Error("exportar CSV", "err", err)
		http.Error(w, "no se pudo generar el reporte", http.StatusInternalServerError)
		return
	}
	filename := fmt.Sprintf("inventario_quirurgico_%s.csv", time.Now().UTC().Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	_, _ = w.Write(payload)
}
