// Package api expone la API JSON de Custos y el endurecimiento HTTP que la rodea.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"custos/internal/auth"
	"custos/internal/coded"
	"custos/internal/hostinfo"
	"custos/internal/metrics"
)

// Deps son las piezas que el router necesita.
type Deps struct {
	Auth       *auth.Service
	Limiter    *auth.Limiter        // límite de intentos de login por IP
	Host       func() hostinfo.Info // datos del servidor para la barra lateral
	Web        http.Handler         // todo lo que no sea /api/
	TrustProxy bool                 // confiar en X-Forwarded-* (solo detrás de un proxy propio)

	Monitors  MonitorStore     // monitores y sus resultados
	Scheduler MonitorScheduler // agenda los chequeos y ejecuta "Probar ahora"
	Docker    ContainerLister  // nombres de contenedor para el formulario

	Metrics  MetricsStore          // series de métricas
	Sampler  MetricsLatest         // última muestra del servidor y de los contenedores
	Hardware metrics.Info          // modelo de CPU, hilos y memoria para el subtítulo
	Disks    func() []metrics.Disk // discos montados, leídos al pedirlos

	Signals SignalStore   // objetivos /metrics y sus señales
	Scraper SignalScraper // lee los objetivos

	Logs     LogSource       // logs en vivo de Docker
	HostRoot string          // raíz del servidor, para leer su journal y sus archivos de log
	LogFiles []string        // globs de los archivos de log que se pueden leer, relativos a HostRoot
	Done     <-chan struct{} // se cierra al apagar: corta los flujos que si no nunca terminarían
}

type server struct {
	Deps
	tests chan struct{} // limita las pruebas simultáneas de "Probar ahora"
}

// NewRouter arma el handler completo: API bajo /api/ y la SPA en el resto.
func NewRouter(d Deps) http.Handler {
	s := &server{Deps: d, tests: make(chan struct{}, maxTestsAtOnce)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/state", s.state)
	mux.HandleFunc("POST /api/auth/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.Handle("GET /api/host", s.requireAuth(http.HandlerFunc(s.host)))
	if d.Monitors != nil && d.Scheduler != nil && d.Docker != nil {
		s.monitorRoutes(mux)
	}
	if d.Metrics != nil && d.Sampler != nil && d.Disks != nil {
		s.metricsRoutes(mux)
	}
	if d.Signals != nil && d.Scraper != nil {
		s.signalRoutes(mux)
	}
	if d.Logs != nil {
		mux.Handle("GET /api/logs/stream", s.requireAuth(http.HandlerFunc(s.streamLogs)))
		mux.Handle("GET /api/logs/sources", s.requireAuth(http.HandlerFunc(s.logSources)))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "No encontrado")
	})
	mux.Handle("/", d.Web)

	return securityHeaders(s.sameOrigin(limitBody(mux)))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeError responde el mensaje en español y un código estable con el que la interfaz lo traduce.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeCoded(w, status, &coded.Error{Code: code, Msg: message})
}

func writeCoded(w http.ResponseWriter, status int, e *coded.Error) {
	body := map[string]any{"error": e.Msg, "code": e.Code}
	if e.Params != nil {
		body["params"] = e.Params
	}
	writeJSON(w, status, body)
}

// writeCodedErr responde el *coded.Error que envuelve err; si no hay ninguno, es un fallo interno.
func writeCodedErr(w http.ResponseWriter, r *http.Request, status int, err error) {
	var e *coded.Error
	if !errors.As(err, &e) {
		serverError(w, r, err)
		return
	}
	writeCoded(w, status, e)
}

// serverError registra el detalle y responde sin filtrarlo.
func serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("error interno", "ruta", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "Error interno")
}

func (s *server) monitorRoutes(mux *http.ServeMux) {
	auth := s.requireAuth
	mux.Handle("GET /api/monitors", auth(http.HandlerFunc(s.listMonitors)))
	mux.Handle("POST /api/monitors", auth(http.HandlerFunc(s.createMonitor)))
	mux.Handle("POST /api/monitors/test", auth(http.HandlerFunc(s.testDraft)))
	mux.Handle("GET /api/monitors/{id}", auth(http.HandlerFunc(s.getMonitor)))
	mux.Handle("PUT /api/monitors/{id}", auth(http.HandlerFunc(s.updateMonitor)))
	mux.Handle("DELETE /api/monitors/{id}", auth(http.HandlerFunc(s.deleteMonitor)))
	mux.Handle("POST /api/monitors/{id}/pause", auth(s.pauseMonitor(true)))
	mux.Handle("POST /api/monitors/{id}/resume", auth(s.pauseMonitor(false)))
	mux.Handle("POST /api/monitors/{id}/test", auth(http.HandlerFunc(s.testSaved)))
	mux.Handle("GET /api/monitors/{id}/latency", auth(http.HandlerFunc(s.monitorLatency)))
	mux.Handle("GET /api/monitors/{id}/events", auth(http.HandlerFunc(s.monitorEvents)))
	mux.Handle("GET /api/docker/containers", auth(http.HandlerFunc(s.listContainers)))
	mux.Handle("GET /api/alerts/breaker", auth(http.HandlerFunc(s.getBreaker)))
	mux.Handle("PUT /api/alerts/breaker", auth(http.HandlerFunc(s.saveBreaker)))
}

func (s *server) metricsRoutes(mux *http.ServeMux) {
	auth := s.requireAuth
	mux.Handle("GET /api/metrics/host", auth(http.HandlerFunc(s.hostMetrics)))
	mux.Handle("GET /api/metrics/containers", auth(http.HandlerFunc(s.containerMetrics)))
	mux.Handle("GET /api/metrics/containers/{name}", auth(http.HandlerFunc(s.containerHistory)))
	mux.Handle("GET /api/metrics/disks", auth(http.HandlerFunc(s.diskMetrics)))
}

func (s *server) signalRoutes(mux *http.ServeMux) {
	auth := s.requireAuth
	mux.Handle("GET /api/metrics/targets", auth(http.HandlerFunc(s.listTargets)))
	mux.Handle("POST /api/metrics/targets", auth(http.HandlerFunc(s.saveTarget)))
	mux.Handle("POST /api/metrics/targets/test", auth(http.HandlerFunc(s.testTarget)))
	mux.Handle("GET /api/metrics/targets/{id}", auth(http.HandlerFunc(s.targetSeries)))
	mux.Handle("PUT /api/metrics/targets/{id}", auth(http.HandlerFunc(s.saveTarget)))
	mux.Handle("DELETE /api/metrics/targets/{id}", auth(http.HandlerFunc(s.deleteTarget)))
	mux.Handle("GET /api/metrics/targets/{id}/raw", auth(http.HandlerFunc(s.targetRaw)))
}
