package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"custos/internal/monitor"
	"custos/internal/store"
)

// MonitorStore es lo que los handlers de monitores necesitan de la base de datos.
type MonitorStore interface {
	CreateMonitor(ctx context.Context, cfg monitor.Config) (monitor.Monitor, error)
	UpdateMonitor(ctx context.Context, cfg monitor.Config) (monitor.Monitor, error)
	DeleteMonitor(ctx context.Context, id int64) error
	SetPaused(ctx context.Context, id int64, paused bool) (monitor.Monitor, error)
	Monitor(ctx context.Context, id int64) (monitor.Monitor, error)
	Monitors(ctx context.Context) ([]monitor.Monitor, error)
	RecentStatuses(ctx context.Context, ids []int64, n int) (map[int64][]string, error)
	Stats(ctx context.Context, id int64, now time.Time) (store.Stats, error)
	LatencySeries(ctx context.Context, id int64, now time.Time, bucket time.Duration, count int) ([]store.LatencyPoint, error)
	Events(ctx context.Context, id int64, limit int) ([]monitor.Event, error)
	Breaker(ctx context.Context) (monitor.Breaker, error)
	SaveBreaker(ctx context.Context, b monitor.Breaker) error
}

// MonitorScheduler es lo que los handlers necesitan del scheduler.
type MonitorScheduler interface {
	Upsert(m monitor.Monitor)
	Remove(id int64)
	SetBreaker(b monitor.Breaker)
	Test(ctx context.Context, cfg monitor.Config) monitor.Result
}

// ContainerLister sugiere nombres de contenedor en el formulario.
type ContainerLister interface {
	List(ctx context.Context) ([]string, error)
}

const (
	barCount       = 20
	latencyBucket  = 15 * time.Minute
	latencyPoints  = 96 // 24 h
	maxTestsAtOnce = 4
	dockerListWait = 3 * time.Second
)

// monitorView es lo que ve la SPA. status resume el estado: up, slow, pending, degraded, down, paused o unknown (sin datos).
type monitorView struct {
	monitor.Config
	Status      string       `json:"status"`
	StatusSince *time.Time   `json:"status_since"`
	LastCheckAt *time.Time   `json:"last_check_at"`
	LatencyMS   *float64     `json:"latency_ms"`
	Message     string       `json:"message"`
	CertExpires *time.Time   `json:"cert_expires"`
	CertWarn    bool         `json:"cert_warn"`
	Bars        []string     `json:"bars"`
	Stats       *store.Stats `json:"stats,omitempty"`
}

func newView(m monitor.Monitor, bars []string) monitorView {
	v := monitorView{
		Config:      m.Config,
		Status:      m.State.Status,
		Message:     m.State.LastMessage,
		CertExpires: m.State.CertExpires,
		CertWarn:    m.State.CertWarn,
		Bars:        bars,
	}
	if v.Bars == nil {
		v.Bars = []string{}
	}
	switch {
	case m.Paused:
		v.Status = "paused"
	case v.Status == monitor.StatusUnknown:
		v.Status = "unknown"
	case m.State.Degraded && v.Status != monitor.StatusDown:
		v.Status = "degraded"
	}
	if !m.State.Since.IsZero() {
		v.StatusSince = &m.State.Since
	}
	if !m.State.LastCheckAt.IsZero() {
		v.LastCheckAt = &m.State.LastCheckAt
		if m.State.LastLatencyMS > 0 && m.State.Status != monitor.StatusDown && m.State.Status != monitor.StatusPending {
			v.LatencyMS = &m.State.LastLatencyMS
		}
	}
	return v
}

func (s *server) viewOf(ctx context.Context, m monitor.Monitor) (monitorView, error) {
	bars, err := s.Monitors.RecentStatuses(ctx, []int64{m.ID}, barCount)
	if err != nil {
		return monitorView{}, err
	}
	return newView(m, bars[m.ID]), nil
}

// monitorID lee {id} de la ruta. Si no es un número responde 404 y devuelve false.
func monitorID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "not_found", "No encontrado")
		return 0, false
	}
	return id, true
}

// failMonitor responde según el tipo de error: validación (400), inexistente (404) o interno (500).
func failMonitor(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, monitor.ErrInvalid):
		writeCodedErr(w, r, http.StatusBadRequest, err)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "monitor_not_found", "No existe ese monitor")
	default:
		serverError(w, r, err)
	}
}

func (s *server) listMonitors(w http.ResponseWriter, r *http.Request) {
	ms, err := s.Monitors.Monitors(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	ids := make([]int64, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	bars, err := s.Monitors.RecentStatuses(r.Context(), ids, barCount)
	if err != nil {
		serverError(w, r, err)
		return
	}
	out := make([]monitorView, len(ms))
	for i, m := range ms {
		out[i] = newView(m, bars[m.ID])
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := monitorID(w, r)
	if !ok {
		return
	}
	m, err := s.Monitors.Monitor(r.Context(), id)
	if err != nil {
		failMonitor(w, r, err)
		return
	}
	v, err := s.viewOf(r.Context(), m)
	if err != nil {
		serverError(w, r, err)
		return
	}
	stats, err := s.Monitors.Stats(r.Context(), id, time.Now())
	if err != nil {
		serverError(w, r, err)
		return
	}
	v.Stats = &stats
	writeJSON(w, http.StatusOK, v)
}

// readConfig lee y valida el cuerpo. Si falla ya respondió y devuelve false.
func readConfig(w http.ResponseWriter, r *http.Request) (monitor.Config, bool) {
	var cfg monitor.Config
	if !decodeJSON(w, r, &cfg) {
		return cfg, false
	}
	cfg.Paused = false // la pausa solo cambia con /pause y /resume
	if err := cfg.Normalize(); err != nil {
		failMonitor(w, r, err)
		return cfg, false
	}
	return cfg, true
}

func (s *server) createMonitor(w http.ResponseWriter, r *http.Request) {
	cfg, ok := readConfig(w, r)
	if !ok {
		return
	}
	m, err := s.Monitors.CreateMonitor(r.Context(), cfg)
	if err != nil {
		failMonitor(w, r, err)
		return
	}
	s.Scheduler.Upsert(m)
	v, err := s.viewOf(r.Context(), m)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *server) updateMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := monitorID(w, r)
	if !ok {
		return
	}
	cfg, ok := readConfig(w, r)
	if !ok {
		return
	}
	cfg.ID = id

	// Primero se detiene el worker: así no escribe un resultado viejo entre el cambio y el relanzamiento.
	s.Scheduler.Remove(id)
	m, err := s.Monitors.UpdateMonitor(r.Context(), cfg)
	if err != nil {
		if current, getErr := s.Monitors.Monitor(r.Context(), id); getErr == nil {
			s.Scheduler.Upsert(current) // la edición falló: el monitor sigue como estaba
		}
		failMonitor(w, r, err)
		return
	}
	s.Scheduler.Upsert(m)
	v, err := s.viewOf(r.Context(), m)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *server) deleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := monitorID(w, r)
	if !ok {
		return
	}
	s.Scheduler.Remove(id)
	if err := s.Monitors.DeleteMonitor(r.Context(), id); err != nil {
		failMonitor(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) pauseMonitor(paused bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := monitorID(w, r)
		if !ok {
			return
		}
		m, err := s.Monitors.SetPaused(r.Context(), id, paused)
		if err != nil {
			failMonitor(w, r, err)
			return
		}
		if paused {
			s.Scheduler.Remove(id)
		} else {
			s.Scheduler.Upsert(m)
		}
		v, err := s.viewOf(r.Context(), m)
		if err != nil {
			serverError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

func (s *server) monitorLatency(w http.ResponseWriter, r *http.Request) {
	id, ok := monitorID(w, r)
	if !ok {
		return
	}
	if _, err := s.Monitors.Monitor(r.Context(), id); err != nil {
		failMonitor(w, r, err)
		return
	}
	points, err := s.Monitors.LatencySeries(r.Context(), id, time.Now(), latencyBucket, latencyPoints)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, points)
}

func (s *server) monitorEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := monitorID(w, r)
	if !ok {
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "El límite debe estar entre 1 y 100")
			return
		}
		limit = n
	}
	if _, err := s.Monitors.Monitor(r.Context(), id); err != nil {
		failMonitor(w, r, err)
		return
	}
	events, err := s.Monitors.Events(r.Context(), id, limit)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, events)
}

// runTest ejecuta el chequeo en el acto. Se limita cuántas pruebas corren a la vez: cada una puede tardar
// hasta el timeout del monitor.
func (s *server) runTest(w http.ResponseWriter, r *http.Request, cfg monitor.Config) {
	select {
	case s.tests <- struct{}{}:
		defer func() { <-s.tests }()
	default:
		writeError(w, http.StatusTooManyRequests, "too_many_tests", "Hay demasiadas pruebas en curso. Espera un momento")
		return
	}
	writeJSON(w, http.StatusOK, s.Scheduler.Test(r.Context(), cfg))
}

func (s *server) testDraft(w http.ResponseWriter, r *http.Request) {
	cfg, ok := readConfig(w, r)
	if !ok {
		return
	}
	s.runTest(w, r, cfg)
}

func (s *server) testSaved(w http.ResponseWriter, r *http.Request) {
	id, ok := monitorID(w, r)
	if !ok {
		return
	}
	m, err := s.Monitors.Monitor(r.Context(), id)
	if err != nil {
		failMonitor(w, r, err)
		return
	}
	s.runTest(w, r, m.Config)
}

func (s *server) listContainers(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dockerListWait)
	defer cancel()
	names, err := s.Docker.List(ctx)
	if err != nil || names == nil {
		names = []string{} // sin Docker el formulario sigue funcionando: solo no hay sugerencias
	}
	writeJSON(w, http.StatusOK, names)
}
