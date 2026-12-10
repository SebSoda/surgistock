package web

import (
	"encoding/json"
	"html/template"
	"net/http"
	"time"

	"surgistock/internal/store"
)

// panelPeriod es el bloque de datos que el JavaScript del panel alterna
// cuando se elige Semana, Mes o Año.
type panelPeriod struct {
	Key       string                    `json:"key"`
	Label     string                    `json:"label"`
	Series    []store.DashboardPoint    `json:"series"`
	Movements []store.DashboardMovement `json:"movements"`
	Top       store.DashboardTop        `json:"top"`
}

type panelPage struct {
	baseData
	Stats       store.DashboardStats
	Periods     []panelPeriod
	Initial     panelPeriod
	PeriodsJSON template.JS
}

func (s *Server) panel(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()

	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	stats, err := s.svc.Store().DashboardStats(ctx, monthStart)
	if err != nil {
		s.log.Error("panel: indicadores", "err", err)
		http.Error(w, "no se pudo cargar el panel", http.StatusInternalServerError)
		return
	}

	specs := []struct {
		key     string
		label   string
		start   time.Time
		monthly bool
		prev    time.Time
	}{
		{"week", "Semana", startOfDay(now.AddDate(0, 0, -6)), false, startOfDay(now.AddDate(0, 0, -13))},
		{"month", "Mes", startOfDay(now.AddDate(0, 0, -29)), false, startOfDay(now.AddDate(0, 0, -59))},
		{"year", "Año", firstOfMonth(now).AddDate(0, -11, 0), true, firstOfMonth(now).AddDate(-1, -11, 0)},
	}

	periods := make([]panelPeriod, 0, len(specs))
	for _, spec := range specs {
		series, err := s.svc.Store().MovementSeries(ctx, spec.start, spec.monthly)
		if err != nil {
			s.log.Error("panel: serie", "err", err)
			http.Error(w, "no se pudo cargar el panel", http.StatusInternalServerError)
			return
		}
		movements, err := s.svc.Store().RecentMovements(ctx, spec.start, 10)
		if err != nil {
			s.log.Error("panel: movimientos", "err", err)
			http.Error(w, "no se pudo cargar el panel", http.StatusInternalServerError)
			return
		}
		top, err := s.svc.Store().TopMovingProduct(ctx, spec.start, now)
		if err != nil {
			s.log.Error("panel: rotación", "err", err)
			http.Error(w, "no se pudo cargar el panel", http.StatusInternalServerError)
			return
		}
		if top.ProductID != "" {
			previous, err := s.svc.Store().ProductOutgoing(ctx, top.ProductID, spec.prev, spec.start)
			if err != nil {
				s.log.Error("panel: rotación anterior", "err", err)
				http.Error(w, "no se pudo cargar el panel", http.StatusInternalServerError)
				return
			}
			if previous > 0 {
				top.HasTrend = true
				top.TrendPct = (top.Outgoing - previous) * 100 / previous
			}
		}
		periods = append(periods, panelPeriod{
			Key:       spec.key,
			Label:     spec.label,
			Series:    series,
			Movements: movements,
			Top:       top,
		})
	}

	raw, err := json.Marshal(periods)
	if err != nil {
		s.log.Error("panel: json", "err", err)
		http.Error(w, "no se pudo cargar el panel", http.StatusInternalServerError)
		return
	}

	data := panelPage{
		baseData:    s.base(ctx, r, "Panel de control", "panel"),
		Stats:       stats,
		Periods:     periods,
		Initial:     periods[0],
		PeriodsJSON: template.JS(raw),
	}
	s.render(w, r, "dashboard_panel.html", data, http.StatusOK)
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func firstOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
}
