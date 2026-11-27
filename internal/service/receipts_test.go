package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
)

// fakeGemini implementa service.GeminiClient para pruebas sin red.
type fakeGemini struct {
	response   string
	err        error
	calls      int
	lastKey    string
	lastImgs   int
	lastModels []string
}

func (f *fakeGemini) ExtractReceipt(ctx context.Context, apiKey, prompt string, images []service.ReceiptImage, models []string, onProgress func(service.GeminiProgress)) (service.GeminiResult, error) {
	f.calls++
	f.lastKey = apiKey
	f.lastImgs = len(images)
	f.lastModels = models
	if onProgress != nil {
		onProgress(service.GeminiProgress{
			Kind: "request_start", Model: models[0], Attempt: 1, Total: len(models),
		})
	}
	res := service.GeminiResult{
		Text:  f.response,
		Model: "fake-model",
		Attempts: []domain.ReceiptAttempt{{
			Model: "fake-model", Outcome: "ok",
		}},
	}
	if f.err != nil {
		res.Attempts[0].Outcome = "error"
		res.Attempts[0].Message = f.err.Error()
		res.Raw = f.response
		return res, f.err
	}
	if onProgress != nil {
		onProgress(service.GeminiProgress{
			Kind: "request_ok", Model: "fake-model", Attempt: 1, Total: len(models),
			Attempts: res.Attempts,
		})
	}
	return res, nil
}

func newReceiptService(t *testing.T, fake *fakeGemini) *service.Service {
	t.Helper()
	svc := setupTestDB(t)
	if err := svc.SetGeminiKey(context.Background(), "test-key-0123456789abcdef"); err != nil {
		t.Fatalf("no se pudo configurar la key de prueba: %v", err)
	}
	return svc.WithGemini(fake)
}

func sampleImages() []service.ReceiptImage {
	return []service.ReceiptImage{{
		Filename: "img_aaaa.png",
		Data:     []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
		MimeType: "image/png",
	}}
}

const validReceiptJSON = `{
  "vendor": "Distribuidora Quirúrgica",
  "receipt_date": "2026-11-10",
  "items": [
    {"name": "Guantes estériles talla 7", "quantity": 3, "unit_price_usd": 12.5, "notes": "Caja x50"},
    {"name": "Sutura seda 2-0", "quantity": 2, "unit_price_usd": null, "notes": ""}
  ]
}`

func TestReceiptImportValidJSON(t *testing.T) {
	ctx := context.Background()
	fake := &fakeGemini{response: validReceiptJSON}
	svc := newReceiptService(t, fake)

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("error creando importación: %v", err)
	}
	if imp.Status != "pendiente" {
		t.Errorf("estado esperado pendiente, obtenido %q", imp.Status)
	}
	if imp.Vendor != "Distribuidora Quirúrgica" {
		t.Errorf("proveedor esperado 'Distribuidora Quirúrgica', obtenido %q", imp.Vendor)
	}
	if imp.ProductCount != 2 {
		t.Errorf("esperados 2 productos, obtenidos %d", imp.ProductCount)
	}
	if imp.Raw() != validReceiptJSON {
		t.Errorf("la respuesta cruda de Gemini no se conservó como evidencia")
	}
	if len(imp.ImagePaths) != 1 || imp.ImagePaths[0] != "img_aaaa.png" {
		t.Errorf("rutas de imágenes esperadas [img_aaaa.png], obtenidas %v", imp.ImagePaths)
	}
	if fake.lastKey != "test-key-0123456789abcdef" {
		t.Errorf("la key enviada a Gemini no coincide con la configurada")
	}
	if fake.lastImgs != 1 {
		t.Errorf("esperada 1 imagen enviada a Gemini, obtenidas %d", fake.lastImgs)
	}
	if imp.Model != "fake-model" {
		t.Errorf("el modelo usado debía persistirse, obtenido %q", imp.Model)
	}
	if imp.AttemptCount() != 1 || imp.Attempts[0].Outcome != "ok" {
		t.Errorf("la traza de intentos no se guardó correctamente: %+v", imp.Attempts)
	}
	if len(fake.lastModels) == 0 || fake.lastModels[0] != service.DefaultGeminiModel {
		t.Errorf("la cadena debía empezar por el modelo por defecto, obtenida %v", fake.lastModels)
	}
	if len(fake.lastModels) > service.MaxModelAttempts {
		t.Errorf("la cadena supera el máximo de intentos: %v", fake.lastModels)
	}

	items, err := svc.ListReceiptItems(ctx, imp.ID)
	if err != nil {
		t.Fatalf("error listando ítems: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("esperados 2 ítems, obtenidos %d", len(items))
	}
	if items[0].UnitPriceUSDCents == nil || *items[0].UnitPriceUSDCents != 1250 {
		t.Errorf("precio del primer ítem esperado 1250 centavos, obtenido %v", items[0].UnitPriceUSDCents)
	}
	if items[1].UnitPriceUSDCents != nil {
		t.Errorf("el segundo ítem no debía tener precio USD")
	}
}

func TestReceiptImportMalformedJSON(t *testing.T) {
	ctx := context.Background()
	fake := &fakeGemini{response: "esto no es JSON"}
	svc := newReceiptService(t, fake)

	if _, err := svc.CreateReceiptImport(ctx, sampleImages()); err == nil {
		t.Fatal("se esperaba error con JSON inválido")
	}

	imports, err := svc.ListReceiptImports(ctx, 10)
	if err != nil {
		t.Fatalf("error listando importaciones: %v", err)
	}
	if len(imports) != 1 {
		t.Fatalf("la importación fallida debió quedar registrada, encontradas %d", len(imports))
	}
	imp := imports[0]
	if imp.Status != "fallido" {
		t.Errorf("estado esperado fallido, obtenido %q", imp.Status)
	}
	if imp.ErrorMessage == "" {
		t.Error("la importación fallida debía guardar el error")
	}
	if imp.Raw() != "esto no es JSON" {
		t.Errorf("la respuesta cruda debía conservarse aun fallando, obtenida %q", imp.Raw())
	}
	if imp.Model != "fake-model" {
		t.Errorf("el modelo que respondió debía quedar registrado, obtenido %q", imp.Model)
	}
	if imp.AttemptCount() != 1 {
		t.Errorf("la traza de intentos debía persistirse, obtenida %d", imp.AttemptCount())
	}
}

// retryGemini falla la primera llamada y acierta en la segunda.
type retryGemini struct{ calls int }

func (f *retryGemini) ExtractReceipt(ctx context.Context, apiKey, prompt string, images []service.ReceiptImage, models []string, onProgress func(service.GeminiProgress)) (service.GeminiResult, error) {
	f.calls++
	if f.calls == 1 {
		res := service.GeminiResult{
			Attempts: []domain.ReceiptAttempt{{Model: models[0], Outcome: "error", Message: "fallo temporal de red"}},
			Raw:      `{"error":"temporal"}`,
		}
		return res, errors.New("fallo temporal de red")
	}
	return service.GeminiResult{
		Text:     validReceiptJSON,
		Model:    models[0],
		Attempts: []domain.ReceiptAttempt{{Model: models[0], Outcome: "ok"}},
	}, nil
}

func TestRetryReceiptImport(t *testing.T) {
	ctx := context.Background()
	fake := &retryGemini{}
	svc := setupTestDB(t)
	if err := svc.SetGeminiKey(ctx, "test-key-0123456789abcdef"); err != nil {
		t.Fatalf("configurar key: %v", err)
	}
	svc = svc.WithGemini(fake)

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err == nil {
		t.Fatal("el primer intento debía fallar")
	}
	if imp.ID == "" {
		t.Fatal("la importación fallida debía devolver su ID para poder reintentar")
	}
	if imp.Status != "fallido" {
		t.Errorf("estado esperado fallido, obtenido %q", imp.Status)
	}

	retried, err := svc.RetryReceiptImport(ctx, imp.ID, sampleImages())
	if err != nil {
		t.Fatalf("el reintento debía funcionar: %v", err)
	}
	if retried.Status != "pendiente" {
		t.Errorf("estado esperado pendiente tras reintentar, obtenido %q", retried.Status)
	}
	if retried.ProductCount != 2 {
		t.Errorf("esperados 2 productos tras el reintento, obtenidos %d", retried.ProductCount)
	}
	if fake.calls != 2 {
		t.Errorf("esperadas 2 llamadas a Gemini, realizadas %d", fake.calls)
	}
}

func TestReceiptImportEmptyItems(t *testing.T) {
	ctx := context.Background()
	fake := &fakeGemini{response: `{"vendor":"X","receipt_date":"","items":[]}`}
	svc := newReceiptService(t, fake)

	if _, err := svc.CreateReceiptImport(ctx, sampleImages()); err == nil {
		t.Fatal("se esperaba error cuando Gemini no detecta productos")
	}
	imports, _ := svc.ListReceiptImports(ctx, 10)
	if len(imports) != 1 || imports[0].Status != "fallido" {
		t.Fatalf("la importación vacía debía quedar como fallida")
	}
}

func TestReceiptImportRequiresApiKey(t *testing.T) {
	ctx := context.Background()
	svc := setupTestDB(t).WithGemini(&fakeGemini{response: validReceiptJSON})

	if _, err := svc.CreateReceiptImport(ctx, sampleImages()); err == nil {
		t.Fatal("se esperaba error por falta de API key")
	}
	if svc.HasGeminiKey(ctx) {
		t.Error("HasGeminiKey debía ser falso sin key configurada")
	}
}

func TestConfirmReceiptImportCreatesProductsAndStock(t *testing.T) {
	ctx := context.Background()
	fake := &fakeGemini{response: validReceiptJSON}
	svc := newReceiptService(t, fake)

	imp, err := svc.CreateReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("error creando importación: %v", err)
	}
	items, err := svc.ListReceiptItems(ctx, imp.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("esperados 2 ítems, obtenidos %d (err=%v)", len(items), err)
	}

	cat, err := svc.CreateCategory(ctx, "Insumos de Quirófano", "")
	if err != nil {
		t.Fatalf("error creando categoría: %v", err)
	}

	// El primer ítem va a la categoría elegida; el segundo no se decide → General.
	decisions := map[string]service.ReceiptItemDecision{
		items[0].ID: {CategoryID: cat.ID},
	}
	confirmed, err := svc.ConfirmReceiptImport(ctx, imp.ID, decisions)
	if err != nil {
		t.Fatalf("error confirmando importación: %v", err)
	}
	if confirmed.Status != "confirmado" {
		t.Errorf("estado esperado confirmado, obtenido %q", confirmed.Status)
	}
	if confirmed.ConfirmedAt == nil {
		t.Error("la importación confirmada debía registrar fecha de confirmación")
	}

	after, err := svc.ListReceiptItems(ctx, imp.ID)
	if err != nil {
		t.Fatalf("error releyendo ítems: %v", err)
	}
	for _, it := range after {
		if it.Status != "importado" {
			t.Errorf("el ítem %q debía quedar importado, estado %q (error: %s)", it.Name, it.Status, it.ErrorMessage)
			continue
		}
		if it.ProductIDValue() == "" {
			t.Errorf("el ítem %q debía guardar el product_id generado", it.Name)
			continue
		}
		product, err := svc.Store().GetProduct(ctx, it.ProductIDValue())
		if err != nil {
			t.Fatalf("el producto %q referenciado en el ítem no existe: %v", it.ProductIDValue(), err)
		}
		if product.Stock != it.Quantity {
			t.Errorf("producto %q: stock esperado %d (cantidad del recibo), obtenido %d",
				product.Name, it.Quantity, product.Stock)
		}
		if strings.TrimSpace(it.ProductSKU) != product.SKU {
			t.Errorf("SKU del join %q no coincide con el producto %q", it.ProductSKU, product.SKU)
		}
	}

	// El ítem sin decisión debió caer en General.
	generalID, err := svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("error asegurando General: %v", err)
	}
	general, err := svc.Store().GetProduct(ctx, after[1].ProductIDValue())
	if err != nil {
		t.Fatalf("error leyendo producto General: %v", err)
	}
	if general.CategoryID != generalID {
		t.Errorf("el ítem sin categoría debía ir a General (%s), fue a %s", generalID, general.CategoryID)
	}

	// El costo se toma de la factura; el precio de venta NO se inventa.
	priced, _ := svc.Store().GetProduct(ctx, after[0].ProductIDValue())
	if priced.CostUSDCents == nil || *priced.CostUSDCents != 1250 {
		t.Errorf("costo esperado 1250 centavos, obtenido %v", priced.CostUSDCents)
	}
	if priced.PriceUSDCents != nil {
		t.Errorf("el precio de venta no debe llenarse desde la factura: %v", priced.PriceUSDCents)
	}
	if priced.ForSale() {
		t.Error("un producto sin precio de venta no debe estar disponible para venta")
	}
	unpriced, _ := svc.Store().GetProduct(ctx, after[1].ProductIDValue())
	if unpriced.ForSale() {
		t.Error("el producto sin precio USD no debía estar disponible para venta")
	}

	// El vínculo con el recibo sobrevive a un cambio de categoría.
	moved, err := svc.CreateCategory(ctx, "Otra categoría", "")
	if err != nil {
		t.Fatalf("error creando categoría destino: %v", err)
	}
	if err := svc.MoveProduct(ctx, priced.ID, moved.ID); err != nil {
		t.Fatalf("error moviendo producto: %v", err)
	}
	finalItems, _ := svc.ListReceiptItems(ctx, imp.ID)
	if finalItems[0].ProductIDValue() != priced.ID {
		t.Errorf("el product_id del recibo debía sobrevivir al cambio de categoría")
	}
}

func TestEnsureGeneralCategoryIdempotent(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	first, err := svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("error creando General: %v", err)
	}
	second, err := svc.EnsureGeneralCategory(ctx)
	if err != nil {
		t.Fatalf("error re-asegurando General: %v", err)
	}
	if first != second {
		t.Errorf("EnsureGeneralCategory debía ser idempotente: %q != %q", first, second)
	}
}

func TestStartAndProcessReceiptImportAsync(t *testing.T) {
	ctx := context.Background()
	fake := &fakeGemini{response: validReceiptJSON}
	svc := newReceiptService(t, fake)

	imp, err := svc.StartReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("error registrando importación: %v", err)
	}
	if !imp.Processing() {
		t.Error("la importación recién creada debía estar en proceso")
	}
	if imp.Stage != "queued" || imp.Progress != 5 {
		t.Errorf("etapa inicial inesperada: stage=%q progress=%d", imp.Stage, imp.Progress)
	}

	svc.ProcessReceiptImport(ctx, imp.ID, sampleImages())

	done, err := svc.GetReceiptImport(ctx, imp.ID)
	if err != nil {
		t.Fatalf("error releyendo importación: %v", err)
	}
	if done.Processing() {
		t.Error("el procesamiento debía haber terminado")
	}
	if done.Progress != 100 || done.Stage != "done" {
		t.Errorf("progreso final esperado 100/done, obtenido %d/%q", done.Progress, done.Stage)
	}
	if done.Status != "pendiente" || done.ProductCount != 2 {
		t.Errorf("resultado inesperado: status=%q items=%d", done.Status, done.ProductCount)
	}
	if done.Model != "fake-model" || done.AttemptCount() != 1 {
		t.Errorf("modelo/intentos inesperados: %q / %d", done.Model, done.AttemptCount())
	}
}

func TestRecoverStaleImports(t *testing.T) {
	ctx := context.Background()
	svc := newReceiptService(t, &fakeGemini{response: validReceiptJSON})

	imp, err := svc.StartReceiptImport(ctx, sampleImages())
	if err != nil {
		t.Fatalf("error registrando importación: %v", err)
	}
	n, err := svc.RecoverStaleImports(ctx)
	if err != nil {
		t.Fatalf("error recuperando importaciones: %v", err)
	}
	if n != 1 {
		t.Errorf("esperada 1 importación recuperada, obtenidas %d", n)
	}
	stale, err := svc.GetReceiptImport(ctx, imp.ID)
	if err != nil {
		t.Fatalf("error releyendo importación: %v", err)
	}
	if stale.Status != "fallido" || stale.Processing() {
		t.Errorf("la importación interrumpida debía quedar fallida y cerrada: %+v", stale)
	}
	if !strings.Contains(stale.ErrorMessage, "reinicio") {
		t.Errorf("el error debía explicar la interrupción, obtenido %q", stale.ErrorMessage)
	}
}

func TestGeminiModelSelectionAndChain(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	selected, err := svc.GeminiModel(ctx)
	if err != nil {
		t.Fatalf("error leyendo modelo: %v", err)
	}
	if selected != service.DefaultGeminiModel {
		t.Errorf("modelo por defecto esperado %q, obtenido %q", service.DefaultGeminiModel, selected)
	}
	chain, err := svc.GeminiModelChain(ctx)
	if err != nil {
		t.Fatalf("error leyendo cadena: %v", err)
	}
	if len(chain) != service.MaxModelAttempts {
		t.Errorf("cadena esperada de %d modelos, obtenida %d: %v", service.MaxModelAttempts, len(chain), chain)
	}
	if chain[0] != service.DefaultGeminiModel {
		t.Errorf("la cadena debía empezar por el modelo por defecto: %v", chain)
	}
	seen := map[string]bool{}
	for _, id := range chain {
		if seen[id] {
			t.Errorf("modelo duplicado en la cadena: %q", id)
		}
		seen[id] = true
		if _, ok := service.FindGeminiModel(id); !ok {
			t.Errorf("modelo fuera del catálogo gratuito: %q", id)
		}
	}

	// Cambiar a otro gratuito: debe pasar al frente de la cadena.
	if err := svc.SetGeminiModel(ctx, "gemini-4-hydrogen"); err != nil {
		t.Fatalf("error guardando modelo: %v", err)
	}
	chain, _ = svc.GeminiModelChain(ctx)
	if chain[0] != "gemini-4-hydrogen" {
		t.Errorf("el modelo elegido debía encabezar la cadena: %v", chain)
	}
	for _, id := range chain[1:] {
		if id == "gemini-4-hydrogen" {
			t.Errorf("el modelo elegido no debía repetirse: %v", chain)
		}
	}

	// Rechazo de modelos de pago o inexistentes.
	for _, bad := range []string{"gemini-4-carbon", "gemini-3.1-pro-preview", "no-existe"} {
		if err := svc.SetGeminiModel(ctx, bad); err == nil {
			t.Errorf("se esperaba rechazo para el modelo %q", bad)
		}
	}
	if err := svc.SetGeminiModel(ctx, ""); err == nil {
		t.Error("se esperaba rechazo para modelo vacío")
	}
}

func TestBuildGeminiChain(t *testing.T) {
	// Un modelo preferido desconocido cae al default.
	chain := service.BuildGeminiChain("modelo-inventado")
	if chain[0] != service.DefaultGeminiModel {
		t.Errorf("con preferido inválido la cadena debía empezar por el default: %v", chain)
	}
	if len(chain) > service.MaxModelAttempts {
		t.Errorf("la cadena excede el máximo: %v", chain)
	}
	// Preferido válido: primero y sin duplicados.
	chain = service.BuildGeminiChain("gemini-3.8-flash")
	if chain[0] != "gemini-3.8-flash" {
		t.Errorf("el preferido debía ir primero: %v", chain)
	}
	seen := map[string]bool{}
	for _, id := range chain {
		if seen[id] {
			t.Errorf("duplicado en la cadena: %q", id)
		}
		seen[id] = true
	}
}

func TestMaskedGeminiKey(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	masked, has, err := svc.MaskedGeminiKey(ctx)
	if err != nil {
		t.Fatalf("error leyendo key: %v", err)
	}
	if has || masked != "" {
		t.Errorf("sin key configurada no debía haber valor enmascarado")
	}

	if err := svc.SetGeminiKey(ctx, "AQ.Ab8RN6LAWKLtLeh_140yx_yNnVo6"); err != nil {
		t.Fatalf("error guardando key: %v", err)
	}
	masked, has, err = svc.MaskedGeminiKey(ctx)
	if err != nil || !has {
		t.Fatalf("la key debía estar configurada (err=%v, has=%v)", err, has)
	}
	if strings.Contains(masked, "140yx_yNnVo6") {
		t.Errorf("la key enmascarada no debía exponer el secreto: %q", masked)
	}
	if !strings.HasPrefix(masked, "AQ.Ab8RN") {
		t.Errorf("la key enmascarada debía mostrar solo el prefijo: %q", masked)
	}
}
