package api

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"custos/internal/auth"
)

const (
	cookieName   = "custos_session"
	maxBodyBytes = 16 << 10 // 16 KiB: sobra para cualquier cuerpo de la API
)

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'")
		next.ServeHTTP(w, r)
	})
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// sameOrigin rechaza las peticiones que cambian estado y vienen de otro origen.
// Si el navegador no manda Origin (curl, scripts) se deja pasar: SameSite=Strict cubre el resto.
func (s *server) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if origin := r.Header.Get("Origin"); origin != "" && !s.originAllowed(origin, r) {
				writeError(w, http.StatusForbidden, "forbidden_origin", "Origen no permitido")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) originAllowed(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := r.Host
	if s.TrustProxy {
		if forwarded := firstValue(r.Header.Get("X-Forwarded-Host")); forwarded != "" {
			host = forwarded
		}
	}
	return strings.EqualFold(u.Host, host)
}

// requireAuth deja pasar solo las peticiones con una sesión válida.
func (s *server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		if c, err := r.Cookie(cookieName); err == nil {
			token = c.Value
		}
		if _, err := s.Auth.Authenticate(r.Context(), token); err != nil {
			if errors.Is(err, auth.ErrUnauthenticated) {
				writeCodedErr(w, r, http.StatusUnauthorized, auth.ErrUnauthenticated)
				return
			}
			serverError(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP es la clave del limitador. Los encabezados reenviados solo cuentan con TrustProxy, y se toma
// el ÚLTIMO valor de X-Forwarded-For: es el que añade el proxy de confianza con la IP real que vio.
// El primero lo puede escribir el cliente, y con él bastaría inventar una IP distinta en cada intento
// para no llegar nunca al límite. Esto supone un único proxy delante de Custos.
func (s *server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		if ip := lastValue(r.Header.Get("X-Forwarded-For")); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return s.TrustProxy && strings.EqualFold(firstValue(r.Header.Get("X-Forwarded-Proto")), "https")
}

func firstValue(header string) string {
	first, _, _ := strings.Cut(header, ",")
	return strings.TrimSpace(first)
}

func lastValue(header string) string {
	return strings.TrimSpace(header[strings.LastIndex(header, ",")+1:])
}
