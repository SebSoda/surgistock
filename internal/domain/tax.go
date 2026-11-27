package domain

// Tratamientos de IVA por producto. La tasa no se codifica aquí: vive en la
// tabla tax_kinds para poder ajustarla cuando cambie la normativa.
const (
	TaxGravado   = "gravado"
	TaxExento    = "exento"
	TaxExonerado = "exonerado"
)

// TaxKinds lista los tratamientos válidos.
var TaxKinds = []string{TaxGravado, TaxExento, TaxExonerado}

// ValidTaxKind informa si el tratamiento es conocido.
func ValidTaxKind(kind string) bool {
	for _, k := range TaxKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// TaxKindLabel es el nombre que se muestra dentro del sistema.
func TaxKindLabel(kind string) string {
	switch kind {
	case TaxGravado:
		return "Gravado 16%"
	case TaxExento:
		return "Exento"
	case TaxExonerado:
		return "Exonerado"
	default:
		return kind
	}
}

// TaxKindInvoiceMark es la marca que se imprime en el documento. Exento y
// exonerado llevan "(E)"; la distinción queda en la referencia del decreto.
func TaxKindInvoiceMark(kind string) string {
	switch kind {
	case TaxExento, TaxExonerado:
		return "(E)"
	default:
		return ""
	}
}
