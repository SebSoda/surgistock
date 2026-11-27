package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testReceiptImages() []ReceiptImage {
	return []ReceiptImage{{
		Filename: "img_test.png",
		Data:     []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
		MimeType: "image/png",
	}}
}

func modelFromPath(path string) string {
	path = strings.TrimPrefix(path, "/models/")
	return strings.TrimSuffix(path, ":generateContent")
}

func geminiOKBody(text string) string {
	payload := map[string]any{
		"candidates": []any{map[string]any{
			"content": map[string]any{
				"parts": []any{map[string]any{"text": text}},
			},
		}},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func geminiErrorBody(code int, status, message string) string {
	payload := map[string]any{
		"error": map[string]any{"code": code, "message": message, "status": status},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func writeGeminiError(w http.ResponseWriter, code int, status, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(geminiErrorBody(code, status, message)))
}

func newFallbackClient(t *testing.T, handler http.HandlerFunc) *geminiREST {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &geminiREST{baseURL: srv.URL, client: srv.Client(), fallbackDelay: time.Millisecond}
}

func TestGeminiFallbackOn503(t *testing.T) {
	var seenKey string
	client := newFallbackClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.Header.Get("x-goog-api-key")
		model := modelFromPath(r.URL.Path)
		if model == "model-a" {
			writeGeminiError(w, http.StatusServiceUnavailable, "UNAVAILABLE",
				"This model is currently experiencing high demand.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(geminiOKBody(`{"ok":true}`)))
	})

	result, err := client.ExtractReceipt(context.Background(), "secret-key", "prompt",
		testReceiptImages(), []string{"model-a", "model-b"}, nil)
	if err != nil {
		t.Fatalf("el fallback debía tener éxito: %v", err)
	}
	if result.Model != "model-b" {
		t.Errorf("modelo esperado model-b, obtenido %q", result.Model)
	}
	if result.Text != `{"ok":true}` {
		t.Errorf("texto esperado de Gemini, obtenido %q", result.Text)
	}
	if seenKey != "secret-key" {
		t.Errorf("la key debía enviarse en x-goog-api-key, obtenido %q", seenKey)
	}
	if len(result.Attempts) != 2 {
		t.Fatalf("esperados 2 intentos, obtenidos %d", len(result.Attempts))
	}
	first := result.Attempts[0]
	if first.Model != "model-a" || first.Outcome != "error" || first.Code != 503 || first.Status != "UNAVAILABLE" {
		t.Errorf("primer intento mal registrado: %+v", first)
	}
	if !strings.Contains(first.Message, "high demand") {
		t.Errorf("el mensaje del 503 debía conservarse: %q", first.Message)
	}
	if result.Attempts[1].Outcome != "ok" {
		t.Errorf("segundo intento debía ser OK: %+v", result.Attempts[1])
	}
	if result.Attempts[0].Model == result.Model {
		t.Error("el resultado debía marcar que se usó un modelo alternativo")
	}
}

func TestGeminiInvalidKeyAbortsWithoutFallback(t *testing.T) {
	var calls int
	client := newFallbackClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeGeminiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "API key not valid. Please pass a valid API key.")
	})

	_, err := client.ExtractReceipt(context.Background(), "bad-key", "prompt",
		testReceiptImages(), []string{"model-a", "model-b", "model-c"}, nil)
	if err == nil {
		t.Fatal("se esperaba error con key inválida")
	}
	if calls != 1 {
		t.Errorf("una key inválida no debía probar más modelos, llamadas: %d", calls)
	}
	if !strings.Contains(err.Error(), "API key not valid") {
		t.Errorf("el error debía ser claro sobre la key: %v", err)
	}
}

func TestGeminiRetryableStatusesFallBack(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		status string
	}{
		{"cuota agotada", 429, "RESOURCE_EXHAUSTED"},
		{"modelo no disponible", 404, "NOT_FOUND"},
		{"error interno", 500, "INTERNAL"},
		{"bad gateway", 502, ""},
		{"gateway timeout", 504, "DEADLINE_EXCEEDED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newFallbackClient(t, func(w http.ResponseWriter, r *http.Request) {
				if modelFromPath(r.URL.Path) == "model-a" {
					writeGeminiError(w, tc.code, tc.status, "fallo temporal")
					return
				}
				_, _ = w.Write([]byte(geminiOKBody(`{"ok":true}`)))
			})
			result, err := client.ExtractReceipt(context.Background(), "key", "prompt",
				testReceiptImages(), []string{"model-a", "model-b"}, nil)
			if err != nil {
				t.Fatalf("debía recuperarse con el segundo modelo: %v", err)
			}
			if result.Model != "model-b" {
				t.Errorf("modelo esperado model-b, obtenido %q", result.Model)
			}
		})
	}
}

func TestGeminiNonRetryableStatusesDoNotFallBack(t *testing.T) {
	for _, code := range []int{400, 401, 403} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var calls int
			client := newFallbackClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				writeGeminiError(w, code, "PERMISSION_DENIED", "sin permisos")
			})
			if _, err := client.ExtractReceipt(context.Background(), "key", "prompt",
				testReceiptImages(), []string{"model-a", "model-b"}, nil); err == nil {
				t.Fatal("se esperaba error")
			}
			if calls != 1 {
				t.Errorf("HTTP %d no debía reintentar, llamadas: %d", code, calls)
			}
		})
	}
}

func TestGeminiNetworkErrorFallsBack(t *testing.T) {
	client := newFallbackClient(t, func(w http.ResponseWriter, r *http.Request) {
		if modelFromPath(r.URL.Path) == "model-a" {
			panic(http.ErrAbortHandler) // corta la conexión
		}
		_, _ = w.Write([]byte(geminiOKBody(`{"ok":true}`)))
	})
	result, err := client.ExtractReceipt(context.Background(), "key", "prompt",
		testReceiptImages(), []string{"model-a", "model-b"}, nil)
	if err != nil {
		t.Fatalf("un error de red debía permitir el fallback: %v", err)
	}
	if result.Model != "model-b" {
		t.Errorf("modelo esperado model-b, obtenido %q", result.Model)
	}
	if len(result.Attempts) != 2 || result.Attempts[0].Outcome != "error" {
		t.Errorf("el error de red debía registrarse en la traza: %+v", result.Attempts)
	}
}

func TestGeminiAllModelsSaturated(t *testing.T) {
	client := newFallbackClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeGeminiError(w, http.StatusServiceUnavailable, "UNAVAILABLE", "high demand")
	})
	models := []string{"m1", "m2", "m3", "m4", "m5", "m6"}
	result, err := client.ExtractReceipt(context.Background(), "key", "prompt", testReceiptImages(), models, nil)
	if err == nil {
		t.Fatal("se esperaba error cuando todos los modelos fallan")
	}
	if len(result.Attempts) != MaxModelAttempts {
		t.Errorf("esperados %d intentos (tope), obtenidos %d", MaxModelAttempts, len(result.Attempts))
	}
	if !strings.Contains(err.Error(), "ningún modelo de Gemini") {
		t.Errorf("mensaje de error poco claro: %v", err)
	}
	for _, attempt := range result.Attempts {
		if attempt.Code != 503 || attempt.Status != "UNAVAILABLE" {
			t.Errorf("intento mal clasificado: %+v", attempt)
		}
	}
	if result.Raw == "" {
		t.Error("debía conservarse el último cuerpo de error como evidencia")
	}
}

func TestGeminiEmptyModelsUsesDefault(t *testing.T) {
	var requested string
	client := newFallbackClient(t, func(w http.ResponseWriter, r *http.Request) {
		requested = modelFromPath(r.URL.Path)
		_, _ = w.Write([]byte(geminiOKBody(`{"ok":true}`)))
	})
	if _, err := client.ExtractReceipt(context.Background(), "key", "prompt", testReceiptImages(), nil, nil); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if requested != DefaultGeminiModel {
		t.Errorf("sin modelos debía usarse %q, se pidió %q", DefaultGeminiModel, requested)
	}
}

func TestProgressStageMapping(t *testing.T) {
	cases := []struct {
		name     string
		event    GeminiProgress
		stage    string
		progress int
	}{
		{"primer intento", GeminiProgress{Kind: "request_start", Attempt: 1}, "requesting", 15},
		{"segundo intento", GeminiProgress{Kind: "request_start", Attempt: 2}, "requesting", 35},
		{"fallo del intento", GeminiProgress{Kind: "request_failed", Attempt: 1}, "requesting", 23},
		{"espera de reintento", GeminiProgress{Kind: "retry_wait", Attempt: 2}, "retrying", 30},
		{"respuesta recibida", GeminiProgress{Kind: "request_ok", Attempt: 1}, "parsing", 90},
		{"último intento", GeminiProgress{Kind: "request_start", Attempt: 4}, "requesting", 75},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stage, progress := progressStage(tc.event)
			if stage != tc.stage || progress != tc.progress {
				t.Errorf("esperado %s/%d, obtenido %s/%d", tc.stage, tc.progress, stage, progress)
			}
		})
	}
}

func TestClassifyGeminiStatus(t *testing.T) {
	retryable := []struct {
		code   int
		status string
	}{
		{503, "UNAVAILABLE"},
		{429, "RESOURCE_EXHAUSTED"},
		{500, "INTERNAL"},
		{504, "DEADLINE_EXCEEDED"},
		{404, "NOT_FOUND"},
		{500, ""},
		{429, ""},
	}
	for _, tc := range retryable {
		if !classifyGeminiStatus(tc.code, tc.status) {
			t.Errorf("HTTP %d/%s debía ser reintentable", tc.code, tc.status)
		}
	}
	notRetryable := []struct {
		code   int
		status string
	}{
		{400, "INVALID_ARGUMENT"},
		{401, "UNAUTHENTICATED"},
		{403, "PERMISSION_DENIED"},
		{200, "OK"},
	}
	for _, tc := range notRetryable {
		if classifyGeminiStatus(tc.code, tc.status) {
			t.Errorf("HTTP %d/%s no debía ser reintentable", tc.code, tc.status)
		}
	}
}
