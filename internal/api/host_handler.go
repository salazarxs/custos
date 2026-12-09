package api

import "net/http"

func (s *server) host(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Host())
}
