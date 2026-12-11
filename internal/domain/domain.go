// Package domain contiene las entidades y reglas de negocio puras del sistema.
// No conoce base de datos, HTTP ni plantillas.
package domain

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"strings"
	"time"
)

// Errores de negocio. La capa HTTP los traduce a códigos de estado.
var (
	ErrNotFound          = errors.New("recurso no encontrado")
	ErrConflict          = errors.New("ya existe un registro con esos datos")
	ErrValidation        = errors.New("datos inválidos")
	ErrInsufficientStock = errors.New("stock insuficiente")
	ErrExpiredLot        = errors.New("lote vencido")
	ErrCategoryCycle     = errors.New("jerarquía de categorías inválida")
	ErrSelfReference     = errors.New("un producto no puede vincularse consigo mismo")
	ErrCategoryHasData   = errors.New("la categoría contiene productos o subcategorías")
)

// Tipos de movimiento de inventario.
const (
	MovementIn      = "entrada"
	MovementOut     = "salida"
	MovementAdjust  = "ajuste"
	MovementDiscard = "descarte"
)

// MovementTypes lista los tipos válidos para validación y selects.
var MovementTypes = []string{MovementIn, MovementOut, MovementAdjust, MovementDiscard}

// DefaultLocationID es el almacén central creado por la migración inicial.
const DefaultLocationID = "loc-central"

// NewID genera identificadores opacos con prefijo legible (ej. "prd_9f3a...").
func NewID(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return prefix + "_" + time.Now().UTC().Format("20060102150405.000000000")
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

// CategoryHash deriva 4 caracteres base36 deterministas a partir del ID de una
// categoría. Sirve de discriminante en los SKUs: dos categorías distintas
// comparten prefijo solo si colisiona el hash (1 entre 1.679.616).
func CategoryHash(id string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	// 4 dígitos base36: 36^4 = 1.679.616 valores posibles.
	n := h.Sum64() % (36 * 36 * 36 * 36)
	const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var out [4]byte
	for i := 3; i >= 0; i-- {
		out[i] = digits[n%36]
		n /= 36
	}
	return string(out[:])
}

// Category es un nodo del árbol de clasificación. ParentID nil = categoría raíz.
type Category struct {
	ID           string
	ParentID     *string
	Name         string
	SortOrder    int
	IsActive     bool
	ProductCount int // productos asignados a este nodo (no incluye descendientes)
	TotalCount   int // productos del nodo y todo su subárbol
	Children     []Category
}

// Product es un SKU del inventario quirúrgico.
type Product struct {
	ID                    string
	SKU                   string
	Name                  string
	CategoryID            string
	CategoryName          string
	ParentCategoryName    string
	Notes                 string
	PriceUSDCents         *int64
	CostUSDCents          *int64
	TaxKind               string
	TaxNote               string
	MinStock              int
	ReorderPoint          int
	TrackLots             bool
	RequiresSterilization bool
	IsActive              bool
	Stock                 int
	CompatibleCount       int
	PrimaryImage          string // filename de la imagen principal ("" si no tiene)
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// ProductImage es una fotografía asociada a un producto. El archivo vive en
// disco (directorio de subidas) y aquí solo se guardan los metadatos.
type ProductImage struct {
	ID        string
	ProductID string
	Filename  string
	IsPrimary bool
	SortOrder int
	CreatedAt time.Time
}

// ReceiptAttempt registra un intento de extracción con un modelo concreto.
// Se conserva como evidencia de la cadena de fallback (saturación, cuota, etc.).
type ReceiptAttempt struct {
	Model      string    `json:"model"`
	Outcome    string    `json:"outcome"` // ok | error
	Code       int       `json:"code,omitempty"`
	Status     string    `json:"status,omitempty"`
	Message    string    `json:"message,omitempty"`
	DurationMS int64     `json:"duration_ms"`
	At         time.Time `json:"at"`
}

// ReceiptImport es una importación de recibo vía Gemini, con su bandeja.
// La cabecera representa la factura digitalizada y es editable por el usuario.
type ReceiptImport struct {
	ID                   string
	Status               string // pendiente | confirmado | fallido
	Stage                string // queued | requesting | retrying | parsing | done
	Progress             int    // 0..100
	ActiveModel          string // modelo que se está probando ahora mismo
	SupplierID           string
	Vendor               string
	VendorTaxID          string
	VendorContact        string
	InvoiceNumber        string
	Currency             string
	ExchangeRateMicros   *int64
	ReceiptDate          *time.Time
	SubtotalUSDCents     *int64
	TaxUSDCents          *int64
	TotalUSDCents        *int64
	Notes                string
	ImagePaths           []string
	RawResponse          *string
	ErrorMessage         string
	ProductCount         int
	Model                string
	Attempts             []ReceiptAttempt
	CreatedAt            time.Time
	EditedAt             *time.Time
	ConfirmedAt          *time.Time
	LinesTotalUSDCents   int64
	PayableTotalUSDCents int64
	PaidUSDCents         int64
	PaymentStatus        string
	Payments             []SupplierPayment
}

// SupplierPayment es un pago total o parcial a una factura de compra.
type SupplierPayment struct {
	ID                 string
	ImportID           string
	AmountCents        int64
	Currency           string
	ExchangeRateMicros *int64
	AmountUSDCents     int64
	Method             string
	Reference          string
	ReceiptFilename    string
	ReceiptMime        string
	PaidAt             time.Time
	CreatedAt          time.Time
	UserID             string
}

// PayableBalance devuelve lo que falta pagar de una factura de compra.
func (r ReceiptImport) PayableBalance() int64 {
	balance := r.PayableTotalUSDCents - r.PaidUSDCents
	if balance < 0 {
		return 0
	}
	return balance
}

// SupplierPaymentStatusLabel nombre legible del estado de pago de una compra.
func SupplierPaymentStatusLabel(status string) string {
	switch status {
	case "pendiente":
		return "Pendiente"
	case "parcial":
		return "Pago parcial"
	case "pagado":
		return "Pagada"
	case "por_conciliar":
		return "Por conciliar"
	default:
		return status
	}
}

// Processing indica si el análisis sigue en curso.
func (r ReceiptImport) Processing() bool { return r.Stage != "" && r.Stage != "done" }

// AttemptCount devuelve cuántos modelos se probaron.
func (r ReceiptImport) AttemptCount() int { return len(r.Attempts) }

// UsedFallback indica si el modelo que respondió no fue el primero de la cadena.
func (r ReceiptImport) UsedFallback() bool {
	if len(r.Attempts) == 0 {
		return false
	}
	for _, a := range r.Attempts {
		if a.Outcome == "ok" {
			return a.Model != r.Attempts[0].Model
		}
	}
	return false
}

// Raw devuelve el JSON crudo de Gemini como cadena ("" si no existe).
func (r ReceiptImport) Raw() string {
	if r.RawResponse == nil {
		return ""
	}
	return *r.RawResponse
}

// ProductMatch es una coincidencia detectada entre un ítem del recibo y un
// producto del catálogo. Se calcula al renderizar la bandeja y no se persiste.
type ProductMatch struct {
	ProductID     string
	SKU           string
	Name          string
	CategoryName  string
	Stock         int
	PriceUSDCents *int64
	Score         int
	Reason        string
}

// ProductSupplierRef vincula un producto con el código que usa un proveedor.
type ProductSupplierRef struct {
	ProductID     string
	SupplierID    string
	SupplierName  string
	ProductSKU    string
	ProductName   string
	Ref           string
	PriceUSDCents *int64
}

// Supplier es un proveedor del directorio, creado al registrar sus facturas.
type Supplier struct {
	ID        string
	Name      string
	TaxID     string
	Contact   string
	CreatedAt time.Time
}

// SupplierSummary agrega los conteos que se muestran en el listado.
type SupplierSummary struct {
	Supplier
	InvoiceCount  int
	ProductCount  int
	LastInvoiceAt *time.Time
}

// SupplierProduct es un producto comprado a un proveedor, con el código que
// usa ese proveedor y el último precio de compra conocido.
type SupplierProduct struct {
	ProductID         string
	SKU               string
	Name              string
	CategoryName      string
	SupplierRef       string
	LastPriceUSDCents *int64
	LastPurchaseAt    *time.Time
	InvoiceCount      int
	Stock             int
}

// ReceiptImportItem es un producto depurado por Gemini dentro de una importación.
// ProductID queda grabado al confirmar y sobrevive a cualquier cambio de categoría.
// Match y Candidates son datos calculados para la revisión de duplicados.
type ReceiptImportItem struct {
	ID                string
	ImportID          string
	ProductID         *string
	CategoryID        *string
	Name              string
	ItemCode          string
	Quantity          int
	Unit              string
	UnitPriceUSDCents *int64
	LineTotalUSDCents *int64
	Notes             string
	ErrorMessage      string
	Status            string // pendiente | importado | descartado
	LinkAction        string // "" = automático | new | existing
	LinkProductID     *string
	UpdateExisting    bool
	CreatedAt         time.Time
	ProductSKU        string // join para la bandeja
	CategoryName      string // join para la bandeja
	LinkProductSKU    string // join del producto elegido manualmente
	LinkProductName   string
	Match             *ProductMatch
	Candidates        []ProductMatch
}

// CategoryIDValue devuelve la categoría asignada como cadena ("" si no hay).
func (i ReceiptImportItem) CategoryIDValue() string {
	if i.CategoryID == nil {
		return ""
	}
	return *i.CategoryID
}

// ProductIDValue devuelve el ID del producto creado como cadena ("" si no hay).
func (i ReceiptImportItem) ProductIDValue() string {
	if i.ProductID == nil {
		return ""
	}
	return *i.ProductID
}

// LinkProductIDValue devuelve el producto existente elegido ("" si no hay).
func (i ReceiptImportItem) LinkProductIDValue() string {
	if i.LinkProductID == nil {
		return ""
	}
	return *i.LinkProductID
}

// LinksExisting indica si el ítem se vinculará a un producto existente.
// Con link_action vacío se usa la coincidencia detectada (automático).
func (i ReceiptImportItem) LinksExisting() bool {
	if i.LinkAction == "existing" {
		return true
	}
	return i.LinkAction == "" && i.Match != nil && i.Match.Score >= MatchThreshold
}

// SelectedLinkProductID devuelve el producto que debe aparecer seleccionado:
// el elegido por el usuario o, en modo automático, la mejor coincidencia.
func (i ReceiptImportItem) SelectedLinkProductID() string {
	if id := i.LinkProductIDValue(); id != "" {
		return id
	}
	if i.LinkAction != "new" && i.Match != nil {
		return i.Match.ProductID
	}
	return ""
}

// MatchThreshold es la puntuación mínima para considerar un producto "ya registrado".
const MatchThreshold = 70

// ForSale indica si el producto tiene precio de venta definido.
func (p Product) ForSale() bool {
	return p.PriceUSDCents != nil && *p.PriceUSDCents > 0
}

// StockLabel clasifica el stock usando los umbrales del propio producto.
func (p Product) StockLabel() string {
	switch {
	case p.Stock <= 0:
		return "agotado"
	case p.Stock <= p.MinStock:
		return "bajo"
	default:
		return "disponible"
	}
}

// LowStock indica si el producto requiere reposición (agotado o <= punto de reorden).
func (p Product) LowStock() bool {
	return p.Stock <= p.ReorderPoint
}

// Lot es un lote físico con trazabilidad y vencimiento (insumos estériles).
type Lot struct {
	ID                 string
	ProductID          string
	ProductName        string
	ProductSKU         string
	LotCode            string
	ExpiresAt          *time.Time
	ReceivedAt         time.Time
	SupplierID         *string
	QtyReceived        int
	QtyRemaining       int
	UnitCostUSDCents   *int64
	SterilizationCycle string
	Status             string
}

// Expired informa si el lote ya venció a la fecha dada.
func (l Lot) Expired(now time.Time) bool {
	return l.ExpiresAt != nil && l.ExpiresAt.Before(now)
}

// StockMovement es una entrada del libro mayor inmutable de inventario.
type StockMovement struct {
	ID                string
	ProductID         string
	ProductSKU        string
	LotID             *string
	LocationID        *string
	Type              string
	Quantity          int // delta aplicado (positivo entra, negativo sale)
	Reason            string
	Reference         string
	UnitCostUSDCents  *int64
	UnitPriceUSDCents *int64
	CreatedAt         time.Time
}

// ExchangeRate representa la tasa USD -> moneda local vigente.
type ExchangeRate struct {
	Rate        float64
	EffectiveAt time.Time
}

// Settings agrupa la configuración editable del sistema.
type Settings struct {
	USDExchangeRate   float64
	CurrencySymbol    string
	LowStockThreshold int
	IVARateBP         int
	PricesIncludeTax  bool
	IGTFEnabled       bool
	IGTFRateBP        int
}

// TwoLetterCode replica la regla original del bosquejo React:
// iniciales de palabras significativas, o las dos primeras letras.
func TwoLetterCode(name string) string {
	if strings.TrimSpace(name) == "" {
		return "XX"
	}
	ignored := map[string]bool{
		"de": true, "del": true, "y": true, "e": true, "en": true,
		"para": true, "la": true, "el": true, "los": true, "las": true, "con": true,
	}
	normalized := normalizeASCII(name)
	raw := strings.FieldsFunc(normalized, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9')
	})
	words := make([]string, 0, len(raw))
	for _, w := range raw {
		if w != "" && !ignored[strings.ToLower(w)] {
			words = append(words, w)
		}
	}
	switch {
	case len(words) >= 2:
		return strings.ToUpper(string(words[0][0]) + string(words[1][0]))
	case len(words) == 1 && len(words[0]) >= 2:
		return strings.ToUpper(words[0][:2])
	case len(words) == 1:
		return strings.ToUpper(words[0] + "X")
	}
	if len(name) >= 2 {
		return strings.ToUpper(name[:2])
	}
	return "XX"
}

func normalizeASCII(s string) string {
	replacer := strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
		"Á", "A", "É", "E", "Í", "I", "Ó", "O", "Ú", "U", "Ü", "U", "Ñ", "N",
	)
	return replacer.Replace(strings.TrimSpace(s))
}
