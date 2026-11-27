package web

import (
	"errors"
	"net/http"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

type productFormValues struct {
	Name                  string
	SKU                   string
	CategoryID            string
	NewCategory           string
	NewSubcategory        string
	Notes                 string
	Price                 string
	Cost                  string
	TaxKind               string
	TaxNote               string
	Stock                 int
	MinStock              int
	ReorderPoint          int
	TrackLots             bool
	RequiresSterilization bool
	LotCode               string
	LotExpires            string
	SterilizationCycle    string
}

type productFormPage struct {
	baseData
	Categories []service.CategoryOption
	Errors     service.FieldErrors
	Form       productFormValues
}

type productDetailPage struct {
	baseData
	Product    domain.Product
	Compatible []domain.Product
	Picker     []domain.Product
	Lots       []domain.Lot
	Movements  []domain.StockMovement
	Categories []service.CategoryOption
	Images     []domain.ProductImage
}

func readProductForm(r *http.Request) productFormValues {
	minStock := formInt(r, "min_stock", 1)
	reorder := formInt(r, "reorder_point", 2)
	stock := formInt(r, "stock", 0)
	return productFormValues{
		Name:                  formString(r, "name"),
		SKU:                   formString(r, "sku"),
		CategoryID:            formString(r, "category_id"),
		NewCategory:           formString(r, "new_category"),
		NewSubcategory:        formString(r, "new_subcategory"),
		Notes:                 formString(r, "notes"),
		Price:                 formString(r, "price"),
		Cost:                  formString(r, "cost"),
		TaxKind:               formString(r, "tax_kind"),
		TaxNote:               formString(r, "tax_note"),
		Stock:                 stock,
		MinStock:              minStock,
		ReorderPoint:          reorder,
		TrackLots:             formBool(r, "track_lots"),
		RequiresSterilization: formBool(r, "requires_sterilization"),
		LotCode:               formString(r, "lot_code"),
		LotExpires:            formString(r, "lot_expires"),
		SterilizationCycle:    formString(r, "sterilization_cycle"),
	}
}

func (s *Server) productNew(w http.ResponseWriter, r *http.Request) {
	page, err := s.productFormPage(r, productFormValues{MinStock: 1, ReorderPoint: 2}, nil)
	if err != nil {
		http.Error(w, "no se pudo cargar el formulario", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "product_form.html", page, http.StatusOK)
}

func (s *Server) productFormPage(r *http.Request, form productFormValues, fieldErrs service.FieldErrors) (productFormPage, error) {
	ctx := r.Context()
	options, err := s.svc.CategoryOptions(ctx)
	if err != nil {
		return productFormPage{}, err
	}
	return productFormPage{
		baseData:   s.base(ctx, r, "Registrar producto", "create"),
		Categories: options,
		Errors:     fieldErrs,
		Form:       form,
	}, nil
}

func (s *Server) productCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	form := readProductForm(r)
	fieldErrs := service.FieldErrors{}

	price, err := parseMoneyToCents(form.Price)
	if err != nil {
		fieldErrs["price"] = "El precio debe ser un número válido o dejarse vacío."
	}
	cost, err := parseMoneyToCents(form.Cost)
	if err != nil {
		fieldErrs["cost"] = "El costo debe ser un número válido o dejarse vacío."
	}
	expires, err := parseDate(form.LotExpires)
	if err != nil {
		fieldErrs["lot_expires"] = "La fecha de vencimiento no es válida."
	}
	if form.Stock < 0 {
		fieldErrs["stock"] = "El stock inicial no puede ser negativo."
	}
	if len(fieldErrs) > 0 {
		page, pageErr := s.productFormPage(r, form, fieldErrs)
		if pageErr != nil {
			http.Error(w, "no se pudo cargar el formulario", http.StatusInternalServerError)
			return
		}
		s.render(w, r, "product_form.html", page, http.StatusUnprocessableEntity)
		return
	}

	product, err := s.svc.CreateProduct(r.Context(), service.CreateProductInput{
		Name:                  form.Name,
		SKU:                   form.SKU,
		CategoryID:            form.CategoryID,
		NewCategoryName:       form.NewCategory,
		NewSubcategoryName:    form.NewSubcategory,
		Notes:                 form.Notes,
		PriceUSDCents:         price,
		CostUSDCents:          cost,
		TaxKind:               form.TaxKind,
		TaxNote:               form.TaxNote,
		Stock:                 form.Stock,
		MinStock:              form.MinStock,
		ReorderPoint:          form.ReorderPoint,
		TrackLots:             form.TrackLots,
		RequiresSterilization: form.RequiresSterilization,
		LotCode:               form.LotCode,
		LotExpiresAt:          expires,
		SterilizationCycle:    form.SterilizationCycle,
	})
	if err != nil {
		if fe := service.AsFieldErrors(err); fe != nil {
			page, pageErr := s.productFormPage(r, form, fe)
			if pageErr != nil {
				http.Error(w, "no se pudo cargar el formulario", http.StatusInternalServerError)
				return
			}
			s.render(w, r, "product_form.html", page, http.StatusUnprocessableEntity)
			return
		}
		s.log.Error("crear producto", "err", err)
		page, pageErr := s.productFormPage(r, form, service.FieldErrors{"general": "No se pudo guardar el producto."})
		if pageErr != nil {
			http.Error(w, "error al guardar", http.StatusInternalServerError)
			return
		}
		s.render(w, r, "product_form.html", page, http.StatusInternalServerError)
		return
	}
	s.redirectWith(w, r, "/", "Producto "+product.SKU+" («"+product.Name+"») registrado.", "ok")
}

func (s *Server) productDetail(w http.ResponseWriter, r *http.Request) {
	page, err := s.productDetailPage(r)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.log.Error("detalle producto", "err", err)
		http.Error(w, "no se pudo cargar la ficha", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "product_detail.html", page, http.StatusOK)
}

func (s *Server) productDetailPage(r *http.Request) (productDetailPage, error) {
	ctx := r.Context()
	id := r.PathValue("id")
	product, err := s.svc.Store().GetProduct(ctx, id)
	if err != nil {
		return productDetailPage{}, err
	}
	compatible, err := s.svc.Store().ListCompatible(ctx, id)
	if err != nil {
		return productDetailPage{}, err
	}
	picker, err := s.svc.Store().ListProductsForPicker(ctx, id)
	if err != nil {
		return productDetailPage{}, err
	}
	lots, err := s.svc.Store().ListLotsByProduct(ctx, id)
	if err != nil {
		return productDetailPage{}, err
	}
	movements, err := s.svc.Store().ListMovementsByProduct(ctx, id, 40)
	if err != nil {
		return productDetailPage{}, err
	}
	images, err := s.svc.ListImages(ctx, id)
	if err != nil {
		return productDetailPage{}, err
	}
	options, err := s.svc.CategoryOptions(ctx)
	if err != nil {
		return productDetailPage{}, err
	}
	return productDetailPage{
		baseData:   s.base(ctx, r, product.SKU+" · "+product.Name, "dashboard"),
		Product:    product,
		Compatible: compatible,
		Picker:     picker,
		Lots:       lots,
		Movements:  movements,
		Categories: options,
		Images:     images,
	}, nil
}

func (s *Server) productUpdate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	price, err := parseMoneyToCents(formString(r, "price"))
	if err != nil {
		s.redirectWith(w, r, "/productos/"+id, "El precio no es válido.", "err")
		return
	}
	cost, err := parseMoneyToCents(formString(r, "cost"))
	if err != nil {
		s.redirectWith(w, r, "/productos/"+id, "El costo no es válido.", "err")
		return
	}
	_, err = s.svc.UpdateProduct(r.Context(), id, service.UpdateProductInput{
		Name:                  formString(r, "name"),
		SKU:                   formString(r, "sku"),
		CategoryID:            formString(r, "category_id"),
		Notes:                 formString(r, "notes"),
		PriceUSDCents:         price,
		CostUSDCents:          cost,
		TaxKind:               formString(r, "tax_kind"),
		TaxNote:               formString(r, "tax_note"),
		MinStock:              formInt(r, "min_stock", 1),
		ReorderPoint:          formInt(r, "reorder_point", 2),
		TrackLots:             formBool(r, "track_lots"),
		RequiresSterilization: formBool(r, "requires_sterilization"),
	})
	if err != nil {
		if fe := service.AsFieldErrors(err); fe != nil {
			s.redirectWith(w, r, "/productos/"+id, fe.Error(), "err")
			return
		}
		s.log.Error("actualizar producto", "err", err)
		s.redirectWith(w, r, "/productos/"+id, "No se pudo actualizar el producto.", "err")
		return
	}
	s.redirectWith(w, r, "/productos/"+id, "Ficha actualizada correctamente.", "ok")
}

func (s *Server) productDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.svc.DeleteProduct(r.Context(), id); err != nil {
		s.redirectWith(w, r, "/", "No se pudo dar de baja el producto.", "err")
		return
	}
	s.redirectWith(w, r, "/", "Producto dado de baja del inventario.", "ok")
}

func (s *Server) stockAdjust(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	movementType := formString(r, "type")
	if movementType == "" {
		movementType = domain.MovementAdjust
	}
	quantity := formInt(r, "quantity", 0)
	lotID := formString(r, "lot_id")
	var lot *string
	if lotID != "" {
		lot = &lotID
	}

	_, err := s.svc.AdjustStock(r.Context(), id, movementType, quantity,
		formString(r, "reason"), formString(r, "reference"), lot)
	if err != nil {
		s.redirectWith(w, r, backPath(r, "/productos/"+id), err.Error(), "err")
		return
	}
	s.redirectWith(w, r, backPath(r, "/productos/"+id), "Movimiento de stock registrado.", "ok")
}

func (s *Server) compatibilityAdd(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	other := formString(r, "compatible_id")
	if other == "" {
		s.redirectWith(w, r, "/productos/"+id, "Selecciona un producto para vincular.", "err")
		return
	}
	if err := s.svc.AddCompatible(r.Context(), id, other); err != nil {
		s.redirectWith(w, r, "/productos/"+id, err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/productos/"+id, "Compatibilidad vinculada en ambos sentidos.", "ok")
}

func (s *Server) compatibilityRemove(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	other := formString(r, "compatible_id")
	if err := s.svc.RemoveCompatible(r.Context(), id, other); err != nil {
		s.redirectWith(w, r, "/productos/"+id, "No se pudo desvincular.", "err")
		return
	}
	s.redirectWith(w, r, "/productos/"+id, "Compatibilidad desvinculada.", "ok")
}

func (s *Server) productMove(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	if err := s.svc.MoveProduct(r.Context(), id, formString(r, "category_id")); err != nil {
		s.redirectWith(w, r, "/categorias", err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/categorias", "Producto trasladado de categoría.", "ok")
}

// productMoveForm atiende el formulario de traslado donde el producto llega
// como campo (no como segmento de ruta).
func (s *Server) productMoveForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	id := formString(r, "product_id")
	if id == "" {
		s.redirectWith(w, r, "/categorias", "Selecciona un producto para trasladar.", "err")
		return
	}
	if err := s.svc.MoveProduct(r.Context(), id, formString(r, "category_id")); err != nil {
		s.redirectWith(w, r, "/categorias", err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/categorias", "Producto trasladado de categoría.", "ok")
}
