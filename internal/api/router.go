// Package api expone la API JSON de Custos y el endurecimiento HTTP que la rodea.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"custos/internal/auth"
	"custos/internal/hostinfo"
)

// Deps son las piezas que el router necesita.
type Deps struct {
	Auth       *auth.Service
	Limiter    *auth.Limiter        // límite de intentos de login por IP
	Host       func() hostinfo.Info // datos del servidor para la barra lateral
	Web        http.Handler         // todo lo que no sea /api/
	TrustProxy bool                 // confiar en X-Forwarded-* (solo detrás de un proxy propio)
}

type server struct{ Deps }

// NewRouter arma el handler completo: API bajo /api/ y la SPA en el resto.
func NewRouter(d Deps) http.Handler {
	s := &server{d}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/state", s.state)
	mux.HandleFunc("POST /api/auth/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.Handle("GET /api/host", s.requireAuth(http.HandlerFunc(s.host)))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "No encontrado")
	})
	mux.Handle("/", d.Web)

	return securityHeaders(s.sameOrigin(limitBody(mux)))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// serverError registra el detalle y responde sin filtrarlo.
func serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("error interno", "ruta", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "Error interno")
}
