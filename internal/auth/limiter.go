package auth

import (
	"sync"
	"time"
)

// sweepThreshold es el número de claves a partir del cual Fail barre las caducadas.
const sweepThreshold = 1024

// Limiter cuenta fallos por clave (normalmente la IP del cliente) en una ventana deslizante.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	fails  map[string][]time.Time
}

// NewLimiter bloquea una clave cuando acumula max fallos dentro de window.
func NewLimiter(max int, window time.Duration, now func() time.Time) *Limiter {
	return &Limiter{max: max, window: window, now: now, fails: make(map[string][]time.Time)}
}

// Blocked informa si la clave está bloqueada y cuánto falta para que deje de estarlo.
func (l *Limiter) Blocked(key string) (retryAfter time.Duration, blocked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	fs := l.prune(key, now)
	if len(fs) < l.max {
		return 0, false
	}
	// Se desbloquea cuando caduca el fallo más antiguo de los que cuentan.
	return fs[len(fs)-l.max].Add(l.window).Sub(now), true
}

// Fail registra un intento fallido.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if len(l.fails) > sweepThreshold {
		for k := range l.fails {
			l.prune(k, now)
		}
	}
	fs := append(l.prune(key, now), now)
	if len(fs) > l.max { // solo importan los últimos max
		fs = fs[len(fs)-l.max:]
	}
	l.fails[key] = fs
}

// Reset olvida los fallos de la clave (tras un login correcto).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}

// prune descarta los fallos fuera de la ventana y devuelve los que quedan. Debe llamarse con el mutex tomado.
func (l *Limiter) prune(key string, now time.Time) []time.Time {
	fs := l.fails[key]
	cutoff := now.Add(-l.window)
	i := 0
	for i < len(fs) && !fs[i].After(cutoff) {
		i++
	}
	fs = fs[i:]
	if len(fs) == 0 {
		delete(l.fails, key)
		return nil
	}
	l.fails[key] = fs
	return fs
}
