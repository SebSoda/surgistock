package service

import (
	"context"
	"sort"
	"strings"

	"surgistock/internal/domain"
	"surgistock/internal/store"
)

// matchStopwords son palabras que no aportan al comparar nombres de productos.
var matchStopwords = map[string]bool{
	"de": true, "del": true, "la": true, "el": true, "los": true, "las": true,
	"y": true, "e": true, "en": true, "para": true, "por": true, "con": true,
	"sin": true, "un": true, "una": true, "unos": true, "unas": true, "al": true,
}

var matchAccentReplacer = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	"Á", "A", "É", "E", "Í", "I", "Ó", "O", "Ú", "U", "Ü", "U", "Ñ", "N",
)

// NormalizeMatchText deja solo letras minúsculas, números y espacios simples.
// Sirve para comparar nombres y códigos sin acentos, mayúsculas ni puntuación.
func NormalizeMatchText(s string) string {
	s = matchAccentReplacer.Replace(strings.ToLower(strings.TrimSpace(s)))
	var b strings.Builder
	lastSpace := true
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastSpace = false
		case !lastSpace:
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// normalizeVendor quita sufijos societarios habituales para comparar proveedores.
func normalizeVendor(s string) string {
	n := NormalizeMatchText(s)
	for _, suffix := range []string{" c a", " ca", " s a", " sa", " r l", " rl", " cia"} {
		n = strings.TrimSuffix(n, suffix)
	}
	return strings.TrimSpace(n)
}

// matchTokens convierte un nombre en tokens significativos.
func matchTokens(s string) []string {
	fields := strings.Fields(NormalizeMatchText(s))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if matchStopwords[f] {
			continue
		}
		if len(f) == 1 && (f < "0" || f > "9") {
			continue
		}
		out = append(out, f)
	}
	return out
}

func tokenSet(tokens []string) map[string]bool {
	set := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		set[t] = true
	}
	return set
}

// jaccard mide el parecido entre dos conjuntos de tokens (0..1).
func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for t := range a {
		if b[t] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

type matchIndex struct {
	products        []domain.Product
	productsByID    map[string]domain.Product
	byName          map[string][]domain.Product
	bySKU           map[string][]domain.Product
	bySupplierRef   map[string][]domain.ProductSupplierRef
	suppliersByProd map[string]map[string]bool
	vendorNorm      string
}

func buildMatchIndex(products []domain.Product, refs []domain.ProductSupplierRef, vendor string) *matchIndex {
	idx := &matchIndex{
		products:        products,
		productsByID:    make(map[string]domain.Product, len(products)),
		byName:          map[string][]domain.Product{},
		bySKU:           map[string][]domain.Product{},
		bySupplierRef:   map[string][]domain.ProductSupplierRef{},
		suppliersByProd: map[string]map[string]bool{},
		vendorNorm:      normalizeVendor(vendor),
	}
	for _, p := range products {
		idx.productsByID[p.ID] = p
		if name := NormalizeMatchText(p.Name); name != "" {
			idx.byName[name] = append(idx.byName[name], p)
		}
		if sku := NormalizeMatchText(p.SKU); sku != "" {
			idx.bySKU[sku] = append(idx.bySKU[sku], p)
		}
	}
	for _, ref := range refs {
		if r := NormalizeMatchText(ref.Ref); r != "" {
			idx.bySupplierRef[r] = append(idx.bySupplierRef[r], ref)
		}
		if idx.suppliersByProd[ref.ProductID] == nil {
			idx.suppliersByProd[ref.ProductID] = map[string]bool{}
		}
		if name := normalizeVendor(ref.SupplierName); name != "" {
			idx.suppliersByProd[ref.ProductID][name] = true
		}
	}
	return idx
}

type scoredMatch struct {
	product domain.Product
	score   int
	reasons []string
}

func (s scoredMatch) reason() string {
	seen := map[string]bool{}
	var parts []string
	for _, r := range s.reasons {
		if r == "" || seen[r] {
			continue
		}
		seen[r] = true
		parts = append(parts, r)
	}
	return strings.Join(parts, " · ")
}

// MatchReceiptItems calcula, sin persistir, qué productos del catálogo se
// parecen a cada ítem del recibo. El resultado se usa para separar la bandeja
// en "Ya registrados" y "Productos nuevos".
func (s *Service) MatchReceiptItems(ctx context.Context, imp domain.ReceiptImport, items []domain.ReceiptImportItem) ([]domain.ReceiptImportItem, error) {
	products, err := s.st.ListProducts(ctx, store.ProductFilter{})
	if err != nil {
		return nil, err
	}
	refs, err := s.st.ListProductSupplierRefs(ctx)
	if err != nil {
		return nil, err
	}
	idx := buildMatchIndex(products, refs, imp.Vendor)

	for i := range items {
		candidates := matchItem(idx, items[i])
		items[i].Candidates = candidates
		items[i].Match = nil
		if len(candidates) > 0 && candidates[0].Score >= domain.MatchThreshold {
			best := candidates[0]
			items[i].Match = &best
		}
	}
	return items, nil
}

func matchItem(idx *matchIndex, item domain.ReceiptImportItem) []domain.ProductMatch {
	scores := map[string]*scoredMatch{}
	add := func(p domain.Product, score int, reason string) {
		if score <= 0 {
			return
		}
		current, ok := scores[p.ID]
		if !ok {
			current = &scoredMatch{product: p}
			scores[p.ID] = current
		}
		if score > current.score {
			current.score = score
			current.reasons = []string{reason}
		} else if score == current.score {
			current.reasons = append(current.reasons, reason)
		}
	}

	code := NormalizeMatchText(item.ItemCode)
	name := NormalizeMatchText(item.Name)
	tokens := matchTokens(item.Name)
	tokenSetItem := tokenSet(tokens)

	// 1) Código de factura contra el código del proveedor y el SKU.
	if code != "" {
		for _, ref := range idx.bySupplierRef[code] {
			score := 95
			if idx.vendorNorm != "" && idx.suppliersByProd[ref.ProductID][idx.vendorNorm] {
				score = 100
			}
			if p, ok := idx.productsByID[ref.ProductID]; ok {
				add(p, score, "código de proveedor")
			}
		}
		for _, p := range idx.bySKU[code] {
			add(p, 95, "SKU coincide con el código de factura")
		}
		if len(code) >= 3 {
			for _, p := range idx.products {
				notes := NormalizeMatchText(p.Notes)
				if notes != "" && strings.Contains(" "+notes+" ", " "+code+" ") {
					add(p, 80, "código en las notas")
					continue
				}
				if sku := NormalizeMatchText(p.SKU); len(code) >= 4 && strings.Contains(sku, code) {
					add(p, 85, "código en el SKU")
				}
			}
		}
	}

	// 2) Nombre exacto.
	if name != "" {
		for _, p := range idx.byName[name] {
			add(p, 90, "nombre idéntico")
		}
	}

	// 3) Nombre similar por tokens.
	if len(tokens) > 0 {
		for _, p := range idx.products {
			other := tokenSet(matchTokens(p.Name))
			if len(other) == 0 {
				continue
			}
			ratio := jaccard(tokenSetItem, other)
			switch {
			case ratio >= 0.999:
				add(p, 85, "nombre equivalente")
			case ratio >= 0.85:
				add(p, 75, "nombre muy similar")
			case ratio >= 0.7:
				add(p, 60, "nombre similar")
			}
		}
	}

	// 4) El proveedor refuerza, nunca decide por sí solo.
	for id, match := range scores {
		if idx.vendorNorm != "" && idx.suppliersByProd[id][idx.vendorNorm] {
			if match.score+10 > 100 {
				match.score = 100
			} else {
				match.score += 10
			}
			match.reasons = append(match.reasons, "proveedor")
		}
	}

	candidates := make([]domain.ProductMatch, 0, len(scores))
	for _, match := range scores {
		if match.score < 50 {
			continue
		}
		candidates = append(candidates, domain.ProductMatch{
			ProductID:     match.product.ID,
			SKU:           match.product.SKU,
			Name:          match.product.Name,
			CategoryName:  match.product.CategoryName,
			Stock:         match.product.Stock,
			PriceUSDCents: match.product.PriceUSDCents,
			Score:         match.score,
			Reason:        match.reason(),
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return strings.ToLower(candidates[i].Name) < strings.ToLower(candidates[j].Name)
	})
	if len(candidates) > 3 {
		candidates = candidates[:3]
	}
	return candidates
}
