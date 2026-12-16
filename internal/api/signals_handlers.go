package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"custos/internal/metrics"
	"custos/internal/store"
)

// SignalStore es lo que los handlers de señales necesitan de la base de datos.
type SignalStore interface {
	Targets(ctx context.Context) ([]metrics.Target, error)
	Target(ctx context.Context, id int64) (metrics.Target, error)
	SaveTarget(ctx context.Context, t metrics.Target) (metrics.Target, error)
	DeleteTarget(ctx context.Context, id int64) error
	SignalSeries(ctx context.Context, id int64, r store.Range, now time.Time) ([]store.SignalPoint, error)
}

// SignalScraper es lo que los handlers necesitan del scraper.
type SignalScraper interface {
	Upsert(t metrics.Target)
	Remove(id int64)
	Latest(id int64) metrics.ScrapeState
	Test(ctx context.Context, t metrics.Target) metrics.ScrapeState
}

type targetView struct {
	metrics.Target
	At        *time.Time      `json:"at"` // nil = aún sin leer
	LastError string          `json:"last_error"`
	Effective metrics.Mapping `json:"effective"` // lo configurado más lo detectado
	Signals   metrics.Signals `json:"signals"`
	// "percent" si la saturación sale del contenedor, "value" si sale de un gauge, "" si no hay.
	SaturationUnit string `json:"saturation_unit"`
}

func saturationUnit(t metrics.Target, m metrics.Mapping) string {
	switch {
	case m.Saturation != "":
		return "value"
	case t.Container != "":
		return "percent"
	}
	return ""
}

func (s *server) targetViewOf(t metrics.Target) targetView {
	st := s.Scraper.Latest(t.ID)
	v := targetView{Target: t, LastError: st.Err, Effective: st.Mapping, Signals: st.Signals, SaturationUnit: saturationUnit(t, st.Mapping)}
	if !st.At.IsZero() {
		v.At = &st.At
	}
	return v
}

type seriesRaw struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels,omitempty"`
	Value  *float64          `json:"value"` // null si es NaN o infinito
}

type rawView struct {
	Total  int         `json:"total"` // puede ser mayor que len(series)
	Series []seriesRaw `json:"series"`
}

func newRawView(st metrics.ScrapeState) rawView {
	v := rawView{Total: st.Total, Series: []seriesRaw{}}
	for _, s := range st.Raw {
		v.Series = append(v.Series, seriesRaw{Name: s.Name, Labels: s.Labels, Value: finite(s.Value)})
	}
	return v
}

func failTarget(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "target_not_found", "No existe ese objetivo")
	case errors.Is(err, store.ErrTargetNameTaken):
		writeCodedErr(w, r, http.StatusConflict, err)
	default:
		serverError(w, r, err)
	}
}

// pathTarget carga el objetivo de {id}; si no existe responde y devuelve false.
func (s *server) pathTarget(w http.ResponseWriter, r *http.Request) (metrics.Target, bool) {
	id, ok := monitorID(w, r)
	if !ok {
		return metrics.Target{}, false
	}
	t, err := s.Signals.Target(r.Context(), id)
	if err != nil {
		failTarget(w, r, err)
		return t, false
	}
	return t, true
}

func (s *server) listTargets(w http.ResponseWriter, r *http.Request) {
	ts, err := s.Signals.Targets(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	out := make([]targetView, len(ts))
	for i, t := range ts {
		out[i] = s.targetViewOf(t)
	}
	writeJSON(w, http.StatusOK, out)
}

// saveTarget atiende el alta (POST) y la edición (PUT).
func (s *server) saveTarget(w http.ResponseWriter, r *http.Request) {
	var id int64
	if r.Method == http.MethodPut {
		var ok bool
		if id, ok = monitorID(w, r); !ok {
			return
		}
	}
	var t metrics.Target
	if !decodeJSON(w, r, &t) {
		return
	}
	t.ID = id
	if err := t.Validate(); err != nil {
		writeCodedErr(w, r, http.StatusBadRequest, err)
		return
	}
	saved, err := s.Signals.SaveTarget(r.Context(), t)
	if err != nil {
		failTarget(w, r, err)
		return
	}
	s.Scraper.Upsert(saved)
	status := http.StatusOK
	if id == 0 {
		status = http.StatusCreated
	}
	writeJSON(w, status, s.targetViewOf(saved))
}

func (s *server) deleteTarget(w http.ResponseWriter, r *http.Request) {
	id, ok := monitorID(w, r)
	if !ok {
		return
	}
	if err := s.Signals.DeleteTarget(r.Context(), id); err != nil {
		failTarget(w, r, err)
		return
	}
	s.Scraper.Remove(id)
	w.WriteHeader(http.StatusNoContent)
}

type signalSeriesView struct {
	StepS      int        `json:"step_s"`
	T          []int64    `json:"t"`
	RPS        []*float64 `json:"rps"`
	ErrorPct   []*float64 `json:"error_pct"`
	P95Ms      []*float64 `json:"p95_ms"`
	Saturation []*float64 `json:"saturation"`
}

func (s *server) targetSeries(w http.ResponseWriter, r *http.Request) {
	rng, ok := store.ParseRange(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_range", "Rango no válido: usa 1h, 24h, 7d o 30d")
		return
	}
	t, ok := s.pathTarget(w, r)
	if !ok {
		return
	}
	pts, err := s.Signals.SignalSeries(r.Context(), t.ID, rng, time.Now())
	if err != nil {
		serverError(w, r, err)
		return
	}
	ser := signalSeriesView{StepS: rng.Step(), T: []int64{}, RPS: []*float64{}, ErrorPct: []*float64{}, P95Ms: []*float64{}, Saturation: []*float64{}}
	for _, p := range pts {
		ser.T = append(ser.T, p.T)
		ser.RPS = append(ser.RPS, p.RPS)
		ser.ErrorPct = append(ser.ErrorPct, p.ErrorPct)
		ser.P95Ms = append(ser.P95Ms, p.P95Ms)
		ser.Saturation = append(ser.Saturation, p.Saturation)
	}
	writeJSON(w, http.StatusOK, struct {
		Target targetView       `json:"target"`
		Series signalSeriesView `json:"series"`
	}{s.targetViewOf(t), ser})
}

func (s *server) targetRaw(w http.ResponseWriter, r *http.Request) {
	t, ok := s.pathTarget(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, newRawView(s.Scraper.Latest(t.ID)))
}

// testTarget lee un borrador una vez para confirmar la detección. Las tasas necesitan dos lecturas y no salen.
func (s *server) testTarget(w http.ResponseWriter, r *http.Request) {
	var t metrics.Target
	if !decodeJSON(w, r, &t) {
		return
	}
	if t.Name == "" {
		t.Name = "test"
	}
	if err := t.Validate(); err != nil {
		writeCodedErr(w, r, http.StatusBadRequest, err)
		return
	}
	select {
	case s.tests <- struct{}{}:
		defer func() { <-s.tests }()
	default:
		writeError(w, http.StatusTooManyRequests, "too_many_tests", "Hay demasiadas pruebas en curso. Espera un momento")
		return
	}
	st := s.Scraper.Test(r.Context(), t)
	writeJSON(w, http.StatusOK, struct {
		Error     string          `json:"error"`
		Effective metrics.Mapping `json:"effective"`
		rawView
	}{st.Err, st.Mapping, newRawView(st)})
}
