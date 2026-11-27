package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"surgistock/internal/domain"
)

const (
	// geminiAttemptTimeout es el límite por cada modelo probado.
	geminiAttemptTimeout = 35 * time.Second
	// geminiFallbackDelay es la pausa breve antes de cambiar de modelo.
	geminiFallbackDelay = 1500 * time.Millisecond
)

// ReceiptImage es una foto del recibo ya validada por la capa web.
type ReceiptImage struct {
	Filename string
	Data     []byte
	MimeType string
}

// GeminiResult es el resultado de una extracción, incluya o no éxito.
// Attempts conserva la traza completa de la cadena de fallback.
type GeminiResult struct {
	Text     string
	Model    string
	Attempts []domain.ReceiptAttempt
	Raw      string // último cuerpo de error (evidencia si todos fallan)
}

// GeminiProgress es un evento de progreso emitido durante la cadena de modelos.
type GeminiProgress struct {
	Kind      string // request_start | request_failed | retry_wait | request_ok
	Model     string
	NextModel string
	Attempt   int
	Total     int
	Attempts  []domain.ReceiptAttempt
}

// GeminiClient extrae los productos de un recibo probando los modelos dados
// en orden. onProgress permite reflejar el avance en vivo (puede ser nil).
type GeminiClient interface {
	ExtractReceipt(ctx context.Context, apiKey string, prompt string, images []ReceiptImage, models []string, onProgress func(GeminiProgress)) (GeminiResult, error)
}

// geminiREST llama a la API REST oficial de Gemini (generateContent).
type geminiREST struct {
	baseURL       string
	client        *http.Client
	fallbackDelay time.Duration
}

// NewGeminiClient construye el cliente REST por defecto.
func NewGeminiClient() GeminiClient {
	return &geminiREST{
		baseURL:       "https://generativelanguage.googleapis.com/v1beta",
		client:        &http.Client{Timeout: geminiAttemptTimeout},
		fallbackDelay: geminiFallbackDelay,
	}
}

type geminiPart struct {
	Text       string        `json:"text,omitempty"`
	InlineData *geminiInline `json:"inline_data,omitempty"`
}

type geminiInline struct {
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	Contents         []geminiContent `json:"contents"`
	GenerationConfig struct {
		ResponseMimeType string  `json:"responseMimeType"`
		Temperature      float64 `json:"temperature"`
	} `json:"generationConfig"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback,omitempty"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error,omitempty"`
}

// geminiFailure describe un fallo de la API con su clasificación de reintento.
type geminiFailure struct {
	HTTPCode  int
	APIStatus string
	Message   string
	Body      string
	Retryable bool
}

func (e *geminiFailure) Error() string {
	if e.APIStatus != "" {
		return fmt.Sprintf("Gemini HTTP %d (%s): %s", e.HTTPCode, e.APIStatus, e.Message)
	}
	if e.HTTPCode > 0 {
		return fmt.Sprintf("Gemini HTTP %d: %s", e.HTTPCode, e.Message)
	}
	return e.Message
}

// geminiChainError agrupa los fallos de todos los modelos probados.
type geminiChainError struct{ failures []string }

func (e *geminiChainError) Error() string {
	return "ningún modelo de Gemini respondió: " + strings.Join(e.failures, " | ")
}

// ExtractReceipt prueba los modelos en orden. Cambia al siguiente cuando el
// fallo es reintentable (saturación 503, cuota 429, 5xx, modelo no disponible
// o red). Un 400/401/403 (key inválida o sin permisos) aborta de inmediato.
func (g *geminiREST) ExtractReceipt(ctx context.Context, apiKey, prompt string, images []ReceiptImage, models []string, onProgress func(GeminiProgress)) (GeminiResult, error) {
	var result GeminiResult
	if strings.TrimSpace(apiKey) == "" {
		return result, fmt.Errorf("la API key de Gemini no está configurada")
	}
	if len(models) == 0 {
		models = []string{DefaultGeminiModel}
	}
	if len(models) > MaxModelAttempts {
		models = models[:MaxModelAttempts]
	}
	emit := func(p GeminiProgress) {
		if onProgress != nil {
			p.Attempts = append([]domain.ReceiptAttempt(nil), p.Attempts...)
			onProgress(p)
		}
	}

	parts := []geminiPart{{Text: prompt}}
	for _, img := range images {
		if len(img.Data) == 0 {
			continue
		}
		parts = append(parts, geminiPart{
			InlineData: &geminiInline{
				MimeType: img.MimeType,
				Data:     base64.StdEncoding.EncodeToString(img.Data),
			},
		})
	}

	delay := g.fallbackDelay
	if delay <= 0 {
		delay = geminiFallbackDelay
	}

	var failures []string
	for i, model := range models {
		if i > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return result, &geminiChainError{failures: failures}
			case <-timer.C:
			}
		}

		started := time.Now()
		emit(GeminiProgress{
			Kind: "request_start", Model: model, Attempt: i + 1, Total: len(models),
			Attempts: result.Attempts,
		})
		text, body, err := g.call(ctx, apiKey, model, parts)
		attempt := domain.ReceiptAttempt{
			Model:      model,
			At:         started.UTC(),
			DurationMS: time.Since(started).Milliseconds(),
		}
		if err == nil {
			attempt.Outcome = "ok"
			result.Text = text
			result.Model = model
			result.Attempts = append(result.Attempts, attempt)
			emit(GeminiProgress{
				Kind: "request_ok", Model: model, Attempt: i + 1, Total: len(models),
				Attempts: result.Attempts,
			})
			return result, nil
		}

		attempt.Outcome = "error"
		attempt.Message = truncateText(err.Error(), 300)
		var gf *geminiFailure
		if errors.As(err, &gf) {
			attempt.Code = gf.HTTPCode
			attempt.Status = gf.APIStatus
			if gf.Body != "" {
				result.Raw = gf.Body
			}
		} else if body != "" {
			result.Raw = body
		}
		result.Attempts = append(result.Attempts, attempt)
		failures = append(failures, fmt.Sprintf("%s: %s", model, attempt.Message))
		emit(GeminiProgress{
			Kind: "request_failed", Model: model, Attempt: i + 1, Total: len(models),
			Attempts: result.Attempts,
		})

		if ctx.Err() != nil {
			return result, err
		}
		if !isRetryableGeminiError(err) {
			return result, err
		}
		if i+1 < len(models) {
			emit(GeminiProgress{
				Kind: "retry_wait", Model: model, NextModel: models[i+1],
				Attempt: i + 2, Total: len(models), Attempts: result.Attempts,
			})
		}
	}

	return result, &geminiChainError{failures: failures}
}

// call ejecuta una petición generateContent para un modelo concreto y
// devuelve el texto extraído y el cuerpo crudo de la respuesta.
func (g *geminiREST) call(ctx context.Context, apiKey, model string, parts []geminiPart) (string, string, error) {
	req := geminiRequest{Contents: []geminiContent{{Parts: parts}}}
	req.GenerationConfig.ResponseMimeType = "application/json"
	req.GenerationConfig.Temperature = 0.1

	body, err := json.Marshal(req)
	if err != nil {
		return "", "", &geminiFailure{Message: fmt.Sprintf("serializar petición: %v", err)}
	}

	url := g.baseURL + "/models/" + model + ":generateContent"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", "", &geminiFailure{Message: fmt.Sprintf("crear petición: %v", err)}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", apiKey)

	resp, err := g.client.Do(httpReq)
	if err != nil {
		return "", "", &geminiFailure{Message: "fallo de red: " + err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", string(respBody), &geminiFailure{
			Message: "respuesta ilegible: " + err.Error(), Retryable: true,
		}
	}

	if resp.StatusCode != http.StatusOK {
		return "", string(respBody), newGeminiHTTPFailure(resp.StatusCode, respBody)
	}

	var parsed geminiResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", string(respBody), &geminiFailure{
			HTTPCode: resp.StatusCode, Message: "respuesta ilegible: " + err.Error(), Retryable: true,
		}
	}
	if parsed.Error != nil {
		return "", string(respBody), &geminiFailure{
			HTTPCode:  parsed.Error.Code,
			APIStatus: parsed.Error.Status,
			Message:   parsed.Error.Message,
			Body:      string(respBody),
			Retryable: classifyGeminiStatus(parsed.Error.Code, parsed.Error.Status),
		}
	}
	if parsed.PromptFeedback != nil && parsed.PromptFeedback.BlockReason != "" {
		return "", string(respBody), &geminiFailure{
			HTTPCode: resp.StatusCode,
			Message:  "Gemini bloqueó la solicitud: " + parsed.PromptFeedback.BlockReason,
		}
	}

	var sb strings.Builder
	for _, cand := range parsed.Candidates {
		for _, part := range cand.Content.Parts {
			sb.WriteString(part.Text)
		}
	}
	if sb.Len() == 0 {
		return "", string(respBody), &geminiFailure{
			HTTPCode: resp.StatusCode, Message: "Gemini no devolvió contenido",
		}
	}
	return sb.String(), string(respBody), nil
}

// newGeminiHTTPFailure traduce una respuesta HTTP no-200 al error tipado.
func newGeminiHTTPFailure(statusCode int, body []byte) *geminiFailure {
	f := &geminiFailure{
		HTTPCode: statusCode,
		Body:     string(body),
		Message:  truncateText(string(body), 300),
	}
	var envelope geminiResponse
	if json.Unmarshal(body, &envelope) == nil && envelope.Error != nil {
		if envelope.Error.Code > 0 {
			f.HTTPCode = envelope.Error.Code
		}
		f.APIStatus = envelope.Error.Status
		f.Message = envelope.Error.Message
	}
	f.Retryable = classifyGeminiStatus(f.HTTPCode, f.APIStatus)
	return f
}

// classifyGeminiStatus decide si conviene probar otro modelo.
func classifyGeminiStatus(httpCode int, apiStatus string) bool {
	switch apiStatus {
	case "UNAVAILABLE", "RESOURCE_EXHAUSTED", "INTERNAL", "DEADLINE_EXCEEDED", "ABORTED", "NOT_FOUND":
		return true
	}
	switch httpCode {
	case http.StatusNotFound, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func isRetryableGeminiError(err error) bool {
	var gf *geminiFailure
	if errors.As(err, &gf) {
		return gf.Retryable
	}
	return false
}

func truncateText(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
