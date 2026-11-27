// Package service contiene la lógica de negocio y orquesta transacciones.
package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/secret"
	"surgistock/internal/store"
)

// Service agrupa los casos de uso del sistema.
type Service struct {
	st     *store.Store
	gemini GeminiClient
	cipher *secret.Cipher
	log    *slog.Logger
}

// New construye el servicio sobre un store ya migrado.
func New(st *store.Store) *Service {
	return &Service{st: st, gemini: NewGeminiClient(), log: slog.Default()}
}

// WithGemini inyecta un cliente Gemini alternativo (útil en tests).
func (s *Service) WithGemini(c GeminiClient) *Service { s.gemini = c; return s }

// WithCipher inyecta el cifrador de secretos en reposo. Sin él, guardar o leer
// la API key de Gemini falla con un error explícito: nunca se usa texto plano.
func (s *Service) WithCipher(c *secret.Cipher) *Service { s.cipher = c; return s }

// WithLogger inyecta el logger estructurado de la aplicación.
func (s *Service) WithLogger(log *slog.Logger) *Service {
	if log != nil {
		s.log = log
	}
	return s
}

// Store expone el store para lecturas paginadas y utilidades de la capa web.
func (s *Service) Store() *store.Store { return s.st }

// FieldErrors acumula errores por campo para re-renderizar formularios.
type FieldErrors map[string]string

func (e FieldErrors) Error() string {
	if len(e) == 0 {
		return "datos inválidos"
	}
	parts := make([]string, 0, len(e))
	for k, v := range e {
		parts = append(parts, k+": "+v)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

// AsFieldErrors extrae FieldErrors del error (nil si no aplica).
func AsFieldErrors(err error) FieldErrors {
	if fe, ok := err.(FieldErrors); ok {
		return fe
	}
	return nil
}

// CategoryOption es una entrada plana para selects, con jerarquía legible.
type CategoryOption struct {
	ID    string
	Name  string
	Label string
	Depth int
}

// Settings devuelve la configuración vigente.
func (s *Service) Settings(ctx context.Context) (domain.Settings, error) {
	return s.st.Settings(ctx)
}

// CurrentRate devuelve la tasa vigente.
func (s *Service) CurrentRate(ctx context.Context) (domain.ExchangeRate, error) {
	return s.st.CurrentRate(ctx)
}

// SetExchangeRate registra una nueva tasa y actualiza el ajuste vigente.
func (s *Service) SetExchangeRate(ctx context.Context, rate float64) error {
	if rate <= 0 || rate > 1_000_000 {
		return FieldErrors{"rate": "La tasa debe ser un número positivo."}
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := formatTime(time.Now())
	micros := int64(rate*1_000_000 + 0.5)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO exchange_rates (id, rate_micros, effective_at, note) VALUES (?, ?, ?, ?)`,
		domain.NewID("rate"), micros, now, "Actualización manual"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO settings (key, value, updated_at) VALUES ('usd_exchange_rate', ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		formatRate(rate), now); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, "settings", "usd_exchange_rate", "update", nil, map[string]float64{"rate": rate}); err != nil {
		return err
	}
	return tx.Commit()
}

// RateHistory devuelve las últimas tasas registradas.
func (s *Service) RateHistory(ctx context.Context, limit int) ([]domain.ExchangeRate, error) {
	return s.st.RateHistory(ctx, limit)
}

// CategoryTree devuelve el árbol completo con conteos por nodo.
func (s *Service) CategoryTree(ctx context.Context) ([]domain.Category, error) {
	flat, err := s.st.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	byParent := map[string][]domain.Category{}
	for _, c := range flat {
		key := ""
		if c.ParentID != nil {
			key = *c.ParentID
		}
		byParent[key] = append(byParent[key], c)
	}
	var attach func(nodes []domain.Category) []domain.Category
	attach = func(nodes []domain.Category) []domain.Category {
		out := make([]domain.Category, len(nodes))
		for i, n := range nodes {
			children := attach(byParent[n.ID])
			n.Children = children
			n.TotalCount = n.ProductCount
			for _, child := range children {
				n.TotalCount += child.TotalCount
			}
			out[i] = n
		}
		return out
	}
	return attach(byParent[""]), nil
}

// CategoryOptions aplana el árbol para los <select>.
func (s *Service) CategoryOptions(ctx context.Context) ([]CategoryOption, error) {
	tree, err := s.CategoryTree(ctx)
	if err != nil {
		return nil, err
	}
	var out []CategoryOption
	var walk func(nodes []domain.Category, prefix string, depth int)
	walk = func(nodes []domain.Category, prefix string, depth int) {
		for _, n := range nodes {
			label := n.Name
			if prefix != "" {
				label = prefix + " / " + n.Name
			}
			out = append(out, CategoryOption{ID: n.ID, Name: n.Name, Label: label, Depth: depth})
			walk(n.Children, label, depth+1)
		}
	}
	walk(tree, "", 0)
	return out, nil
}

// SubtreeIDs devuelve el nodo y todos sus descendientes.
func (s *Service) SubtreeIDs(ctx context.Context, rootID string) ([]string, error) {
	flat, err := s.st.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	children := map[string][]string{}
	for _, c := range flat {
		if c.ParentID != nil {
			children[*c.ParentID] = append(children[*c.ParentID], c.ID)
		}
	}
	ids := []string{rootID}
	queue := []string{rootID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, child := range children[id] {
			ids = append(ids, child)
			queue = append(queue, child)
		}
	}
	return ids, nil
}

// ResolveCategoryIDs traduce un filtro de categoría a su subárbol.
func (s *Service) ResolveCategoryIDs(ctx context.Context, categoryID string) ([]string, error) {
	if strings.TrimSpace(categoryID) == "" {
		return nil, nil
	}
	return s.SubtreeIDs(ctx, categoryID)
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func nowUTC() time.Time { return time.Now().UTC() }

func formatRate(rate float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.6f", rate), "0"), ".")
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func insertAudit(ctx context.Context, tx *sql.Tx, entity, entityID, action string, before, after any) error {
	return writeAudit(ctx, tx, entity, entityID, action, before, after)
}

// auditRow escribe auditoría fuera de una transacción (sentencia única).
func (s *Service) auditRow(ctx context.Context, entity, entityID, action string, before, after any) error {
	return writeAudit(ctx, s.st.DB(), entity, entityID, action, before, after)
}

// auditWriter acepta *sql.DB, *sql.Tx o cualquier ejecutor con la misma firma.
type auditWriter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func writeAudit(ctx context.Context, w auditWriter, entity, entityID, action string, before, after any) error {
	var beforeJSON, afterJSON sql.NullString
	if before != nil {
		if raw, err := json.Marshal(before); err == nil {
			beforeJSON = sql.NullString{String: string(raw), Valid: true}
		}
	}
	if after != nil {
		if raw, err := json.Marshal(after); err == nil {
			afterJSON = sql.NullString{String: string(raw), Valid: true}
		}
	}
	actor := ActorFrom(ctx)
	var userID any
	if actor.ID != "" {
		userID = actor.ID
	}
	_, err := w.ExecContext(ctx, `
		INSERT INTO audit_log (id, entity, entity_id, action, before_json, after_json,
			user_id, ip, user_agent, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		domain.NewID("aud"), entity, entityID, action, beforeJSON, afterJSON,
		userID, actor.IP, actor.UserAgent, formatTime(nowUTC()))
	return err
}

func trimOrEmpty(s string) string { return strings.TrimSpace(s) }
