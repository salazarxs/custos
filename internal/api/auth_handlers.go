package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"custos/internal/auth"
	"custos/internal/store"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type stateResponse struct {
	SetupRequired bool   `json:"setup_required"`
	Authenticated bool   `json:"authenticated"`
	Username      string `json:"username,omitempty"`
}

type userResponse struct {
	Username string `json:"username"`
}

// decodeJSON lee el cuerpo JSON en dst. Si falla ya respondió y devuelve false.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "La solicitud es demasiado grande")
		} else {
			writeError(w, http.StatusBadRequest, "La solicitud no es válida")
		}
		return false
	}
	return true
}

func decodeCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var c credentials
	if !decodeJSON(w, r, &c) {
		return credentials{}, false
	}
	return c, true
}

func (s *server) setSession(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(auth.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   s.isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) clearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) state(w http.ResponseWriter, r *http.Request) {
	required, err := s.Auth.SetupRequired(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	resp := stateResponse{SetupRequired: required}
	if c, err := r.Cookie(cookieName); err == nil {
		u, err := s.Auth.Authenticate(r.Context(), c.Value)
		switch {
		case err == nil:
			resp.Authenticated, resp.Username = true, u.Username
		case !errors.Is(err, auth.ErrUnauthenticated):
			serverError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) setup(w http.ResponseWriter, r *http.Request) {
	c, ok := decodeCredentials(w, r)
	if !ok {
		return
	}
	token, err := s.Auth.Setup(r.Context(), c.Username, c.Password)
	switch {
	case errors.Is(err, store.ErrSetupDone):
		writeError(w, http.StatusConflict, "Custos ya tiene una cuenta de administrador")
		return
	case errors.Is(err, auth.ErrInvalidUsername), errors.Is(err, auth.ErrInvalidPassword):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		serverError(w, r, err)
		return
	}

	name, _ := auth.NormalizeUsername(c.Username)
	s.setSession(w, r, token)
	writeJSON(w, http.StatusCreated, userResponse{Username: name})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	c, ok := decodeCredentials(w, r)
	if !ok {
		return
	}

	// El bloqueo se comprueba antes de mirar las credenciales: ni la contraseña correcta entra mientras dura.
	ip := s.clientIP(r)
	if retry, blocked := s.Limiter.Blocked(ip); blocked {
		minutes := max(int(math.Ceil(retry.Minutes())), 1)
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("Demasiados intentos. Prueba de nuevo en %d min", minutes))
		return
	}

	token, err := s.Auth.Login(r.Context(), c.Username, c.Password)
	switch {
	case errors.Is(err, auth.ErrBadCredentials):
		s.Limiter.Fail(ip)
		writeError(w, http.StatusUnauthorized, auth.ErrBadCredentials.Error())
		return
	case err != nil:
		serverError(w, r, err)
		return
	}

	s.Limiter.Reset(ip)
	name, _ := auth.NormalizeUsername(c.Username)
	s.setSession(w, r, token)
	writeJSON(w, http.StatusOK, userResponse{Username: name})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			serverError(w, r, err)
			return
		}
	}
	s.clearSession(w, r)
	w.WriteHeader(http.StatusNoContent)
}
