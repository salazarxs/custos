package api

import (
	"net/http"

	"custos/internal/monitor"
)

func (s *server) getBreaker(w http.ResponseWriter, r *http.Request) {
	b, err := s.Monitors.Breaker(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *server) saveBreaker(w http.ResponseWriter, r *http.Request) {
	var b monitor.Breaker
	if !decodeJSON(w, r, &b) {
		return
	}
	if err := b.Validate(); err != nil {
		writeCodedErr(w, r, http.StatusBadRequest, err)
		return
	}
	if err := s.Monitors.SaveBreaker(r.Context(), b); err != nil {
		serverError(w, r, err)
		return
	}
	s.Scheduler.SetBreaker(b)
	writeJSON(w, http.StatusOK, b)
}
