package service

// GeminiModel describe un modelo disponible en la capa gratuita de la API
// básica de Gemini, apto para leer recibos (entrada de imagen + JSON).
type GeminiModel struct {
	ID              string
	Label           string
	Description     string
	Channel         string // Estable | Preview
	BestForReceipts bool
}

// DefaultGeminiModel es el modelo primario recomendado: Flash-Lite está
// optimizado por Google para parsing de documentos y extracción de datos.
const DefaultGeminiModel = "gemini-3.5-flash-lite"

// MaxModelAttempts limita cuántos modelos se prueban por importación para
// acotar la latencia total cuando hay saturación generalizada.
const MaxModelAttempts = 4

// GeminiModels es el catálogo de modelos gratuitos y el orden de escalada:
// primero los ligeros (más cuota y velocidad), luego los Flash y Hydrogen.
var GeminiModels = []GeminiModel{
	{
		ID:              "gemini-3.5-flash-lite",
		Label:           "Gemini 3.5 Flash-Lite",
		Description:     "Optimizado para parsing de documentos y extracción. El más rápido y con mejor rendimiento de cuota.",
		Channel:         "Estable",
		BestForReceipts: true,
	},
	{
		ID:          "gemini-3.6-flash",
		Label:       "Gemini 3.6 Flash",
		Description: "Flash estable de generación anterior; buen equilibrio entre calidad y velocidad.",
		Channel:     "Estable",
	},
	{
		ID:          "gemini-3.8-flash",
		Label:       "Gemini 3.8 Flash",
		Description: "El Flash estable más capaz; útil con recibos de letra difícil.",
		Channel:     "Estable",
	},
	{
		ID:          "gemini-4-hydrogen",
		Label:       "Gemini 4 Hydrogen",
		Description: "El modelo gratuito más nuevo y potente; mayor latencia y consumo de cuota.",
		Channel:     "Estable",
	},
	{
		ID:          "gemini-3.1-flash-lite",
		Label:       "Gemini 3.1 Flash-Lite",
		Description: "Lite estable de generación anterior, también orientado a extracción de datos.",
		Channel:     "Estable",
	},
	{
		ID:          "gemini-3-flash-preview",
		Label:       "Gemini 3 Flash",
		Description: "Modelo preview; puede tener límites más estrictos y desaparecer sin aviso prolongado.",
		Channel:     "Preview",
	},
}

// FindGeminiModel busca un modelo del catálogo por ID.
func FindGeminiModel(id string) (GeminiModel, bool) {
	for _, m := range GeminiModels {
		if m.ID == id {
			return m, true
		}
	}
	return GeminiModel{}, false
}

// BuildGeminiChain arma la cadena de intentos: primero el modelo elegido y
// luego el resto del catálogo en su orden de escalada, sin duplicados y con
// un máximo de MaxModelAttempts. Un ID desconocido cae al modelo por defecto.
func BuildGeminiChain(preferred string) []string {
	if _, ok := FindGeminiModel(preferred); !ok {
		preferred = DefaultGeminiModel
	}
	chain := make([]string, 0, MaxModelAttempts)
	chain = append(chain, preferred)
	for _, m := range GeminiModels {
		if len(chain) >= MaxModelAttempts {
			break
		}
		if m.ID == preferred {
			continue
		}
		chain = append(chain, m.ID)
	}
	return chain
}
