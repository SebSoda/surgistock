package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Tipos y estados de documento.
const (
	DocPresupuesto = "presupuesto"
	DocNotaEntrega = "nota_entrega"
	DocFactura     = "factura"
	DocNotaCredito = "nota_credito"

	DocBorrador = "borrador"
	DocEmitida  = "emitida"
	DocPagada   = "pagada"
	DocAnulada  = "anulada"

	FiscalNoFiscal = "no_fiscal"

	// Tipo de línea. Los servicios no mueven inventario.
	ItemProduct = "product"
	ItemService = "service"
	ItemOther   = "other"

	// Forma de entrega de una línea de producto.
	FulfillmentStock     = "stock"
	FulfillmentBackorder = "backorder"

	// Estados de un pedido pendiente.
	BackorderPending   = "pendiente"
	BackorderFulfilled = "cumplido"
	BackorderCancelled = "anulado"
)

// ItemKindLabel nombre legible del tipo de línea.
func ItemKindLabel(kind string) string {
	switch kind {
	case ItemProduct:
		return "Producto"
	case ItemService:
		return "Servicio"
	case ItemOther:
		return "Otro"
	default:
		return kind
	}
}

// FulfillmentLabel nombre legible de la forma de entrega.
func FulfillmentLabel(value string) string {
	switch value {
	case FulfillmentBackorder:
		return "Bajo pedido"
	default:
		return "Stock"
	}
}

// BackorderStatusLabel nombre legible del estado de un bajo pedido.
func BackorderStatusLabel(status string) string {
	switch status {
	case BackorderPending:
		return "Pendiente"
	case BackorderFulfilled:
		return "Cumplido"
	case BackorderCancelled:
		return "Anulado"
	default:
		return status
	}
}

// ValidItemKind informa si el tipo de línea es conocido.
func ValidItemKind(kind string) bool {
	switch kind {
	case ItemProduct, ItemService, ItemOther:
		return true
	}
	return false
}

// ValidFulfillment informa si la forma de entrega es conocida.
func ValidFulfillment(value string) bool {
	switch value {
	case FulfillmentStock, FulfillmentBackorder:
		return true
	}
	return false
}

// DocTypeLabel nombre legible del tipo.
func DocTypeLabel(t string) string {
	switch t {
	case DocPresupuesto:
		return "Cotización"
	case DocNotaEntrega:
		return "Nota de entrega"
	case DocFactura:
		return "Factura interna"
	case DocNotaCredito:
		return "Nota de crédito"
	default:
		return t
	}
}

// DocStatusLabel nombre legible del estado.
func DocStatusLabel(s string) string {
	switch s {
	case DocBorrador:
		return "Borrador"
	case DocEmitida:
		return "Emitida"
	case DocPagada:
		return "Pagada"
	case DocAnulada:
		return "Anulada"
	default:
		return s
	}
}

// Customer es un paciente, clínica o aseguradora.
type Customer struct {
	ID        string
	Name      string
	Kind      string
	TaxID     string
	Email     string
	Phone     string
	Address   string
	Notes     string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CustomerKindLabel nombre legible del tipo de cliente.
func CustomerKindLabel(kind string) string {
	switch kind {
	case "paciente":
		return "Paciente"
	case "clinica":
		return "Clínica"
	case "aseguradora":
		return "Aseguradora"
	default:
		return kind
	}
}

// Document es un presupuesto, nota de entrega, factura interna o nota de crédito.
type Document struct {
	ID                 string
	SeriesID           string
	DocType            string
	Status             string
	CustomerID         string
	CustomerName       string
	CustomerKind       string
	CustomerRIF        string
	CustomerPhone      string
	CustomerEmail      string
	CustomerAddress    string
	OriginID           string
	OriginNumber       string
	InternalNumber     string
	FiscalControl      string
	FiscalStatus       string
	Currency           string
	ExchangeRateMicros *int64
	PricesIncludeTax   bool
	SubtotalNetUSD     int64
	TaxUSD             int64
	TotalUSD           int64
	TotalVES           *int64
	BalanceUSD         int64
	Notes              string
	SnapshotJSON       string
	OperationDate      *time.Time
	BackorderETA       *time.Time
	IssuedAt           *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	Lines              []DocumentLine
	Payments           []Payment
	Backorders         []DocumentBackorder
}

// MovesStock indica si emitir el documento descuenta inventario.
func (d Document) MovesStock() bool {
	return d.DocType == DocNotaEntrega || d.DocType == DocFactura
}

// IsFiscal indica si el documento ya fue sellado por un proveedor fiscal.
func (d Document) IsFiscal() bool { return d.FiscalStatus != FiscalNoFiscal }

// HasPendingBackorders indica si aún hay unidades bajo pedido sin entregar.
func (d Document) HasPendingBackorders() bool {
	for _, backorder := range d.Backorders {
		if backorder.Status == BackorderPending && backorder.Pending() > 0 {
			return true
		}
	}
	return false
}

// DocumentLine es una línea con snapshot fiscal y de costo.
type DocumentLine struct {
	ID           string
	DocumentID   string
	ProductID    string
	ProductSKU   string
	Description  string
	Quantity     int
	UnitPriceUSD int64
	DiscountUSD  int64
	LineNetUSD   int64
	TaxKind      string
	TaxRateBP    int
	TaxNote      string
	TaxUSD       int64
	LineTotalUSD int64
	CostSnapshot *int64
	SortOrder    int
	ItemKind     string
	Fulfillment  string
	// BackorderPending es la cantidad aún no entregada de esta línea. No se
	// persiste en document_lines: se calcula al cargar el documento.
	BackorderPending int
}

// DocumentBackorder es una cantidad de un producto que se facturó pero aún no
// se ha entregado porque estaba bajo pedido.
type DocumentBackorder struct {
	ID                string
	DocumentID        string
	DocumentLineID    string
	ProductID         string
	ProductSKU        string
	ProductName       string
	Quantity          int
	FulfilledQuantity int
	ExpectedAt        *time.Time
	Status            string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Pending devuelve las unidades que faltan por entregar.
func (b DocumentBackorder) Pending() int {
	pending := b.Quantity - b.FulfilledQuantity
	if pending < 0 {
		return 0
	}
	return pending
}

// PendingBackorder es una fila de la vista "Por pedir", con datos del
// documento y del cliente para no obligar a abrir cada ficha.
type PendingBackorder struct {
	ID                string
	DocumentID        string
	DocumentLineID    string
	DocumentNumber    string
	CustomerName      string
	ProductID         string
	ProductSKU        string
	ProductName       string
	Quantity          int
	FulfilledQuantity int
	ExpectedAt        *time.Time
	OperationDate     *time.Time
	Status            string
	CreatedAt         time.Time
}

// Pending devuelve las unidades que faltan por entregar.
func (b PendingBackorder) Pending() int {
	pending := b.Quantity - b.FulfilledQuantity
	if pending < 0 {
		return 0
	}
	return pending
}

// Payment es un abono al documento, con tasa e IGTF congelados.
type Payment struct {
	ID                 string
	DocumentID         string
	Method             string
	Currency           string
	AmountCents        int64
	ExchangeRateMicros *int64
	IGTFRateBP         int
	IGTFVES            int64
	Reference          string
	PaidAt             time.Time
	CreatedAt          time.Time
}

// PaymentMethodLabel nombre legible del método de pago.
func PaymentMethodLabel(method string) string {
	switch method {
	case "efectivo_usd":
		return "Efectivo USD"
	case "efectivo_ves":
		return "Efectivo Bs."
	case "zelle":
		return "Zelle"
	case "transferencia":
		return "Transferencia"
	case "pago_movil":
		return "Pago móvil"
	case "tarjeta":
		return "Tarjeta"
	case "conciliacion":
		return "Conciliación histórica"
	default:
		return method
	}
}

// NormalizeRIF deja el documento en formato J-12345678-9 para RIF de 9
// dígitos, o V-30120382 para cédulas de 6 a 8 dígitos.
func NormalizeRIF(raw string) string {
	letter, digits := rifParts(raw)
	if letter == 0 || len(digits) < 6 || len(digits) > 9 {
		return strings.ToUpper(strings.TrimSpace(raw))
	}
	if len(digits) == 9 {
		return fmt.Sprintf("%c-%s-%c", letter, digits[:8], digits[8])
	}
	return fmt.Sprintf("%c-%s", letter, digits)
}

// rifParts extrae la primera letra y todos los dígitos de una cédula o RIF.
func rifParts(raw string) (rune, string) {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	raw = strings.ReplaceAll(raw, " ", "")
	raw = strings.ReplaceAll(raw, ".", "")
	digits := make([]rune, 0, 9)
	letter := rune(0)
	for _, r := range raw {
		switch {
		case r >= 'A' && r <= 'Z':
			if letter == 0 {
				letter = r
			}
		case r >= '0' && r <= '9':
			digits = append(digits, r)
		}
	}
	return letter, string(digits)
}

// RIFValid comprueba estructura y, cuando existe, el dígito verificador.
// Las cédulas de 6 a 8 dígitos no llevan dígito verificador.
func RIFValid(rif string) bool {
	letter, digits := rifParts(rif)
	switch letter {
	case 'J', 'V', 'E', 'P', 'G':
	default:
		return false
	}
	if len(digits) >= 6 && len(digits) <= 8 {
		return true
	}
	if len(digits) != 9 {
		return false
	}
	sum := 0
	weights := []int{3, 2, 7, 6, 5, 4, 3, 2}
	for i := 0; i < 8; i++ {
		d, err := strconv.Atoi(string(digits[i]))
		if err != nil {
			return false
		}
		sum += d * weights[i]
	}
	check := 11 - (sum % 11)
	if check >= 10 {
		check -= 10
	}
	expected, err := strconv.Atoi(string(digits[8]))
	return err == nil && check == expected
}

// RIFWellFormed valida solo la estructura (no el dígito verificador), para
// avisar sin bloquear cuando el dígito no cuadra. Acepta cédulas de 6 a 8
// dígitos y RIF de 9.
func RIFWellFormed(rif string) bool {
	letter, digits := rifParts(rif)
	switch letter {
	case 'J', 'V', 'E', 'P', 'G':
	default:
		return false
	}
	return len(digits) >= 6 && len(digits) <= 9
}
