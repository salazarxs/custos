package monitor

import (
	"fmt"
	"math/bits"
)

const (
	maxConsecutive = 20
	minWindow      = 5
	maxWindow      = 64 // los bits de State.RecentFails
)

// Breaker es la regla global del circuit breaker: marca como degradado al monitor que falla a ratos sin llegar a
// caído. Consecutive y Percent en 0 apagan su condición.
type Breaker struct {
	Enabled     bool `json:"enabled"`
	Consecutive int  `json:"consecutive"` // fallos seguidos
	Percent     int  `json:"percent"`     // porcentaje de fallos...
	Window      int  `json:"window"`      // ...en los últimos Window chequeos
}

// Validate comprueba los límites. Los errores llevan ErrInvalid.
func (b Breaker) Validate() error {
	switch {
	case b.Consecutive < 0 || b.Consecutive > maxConsecutive:
		return invalid("breaker_consecutive", "Los fallos seguidos van de 0 a %d", maxConsecutive)
	case b.Percent < 0 || b.Percent > 100:
		return invalid("breaker_percent", "El porcentaje de fallos va de 0 a %d", 100)
	case b.Window < minWindow || b.Window > maxWindow:
		return invalid("breaker_window", "La ventana va de 5 a %d chequeos", maxWindow)
	}
	return nil
}

// trips dice si el estado cumple alguna condición, y cuál. El porcentaje espera a tener la ventana completa.
func (b Breaker) trips(s State) (bool, string) {
	if b.Consecutive > 0 && s.FailStreak >= b.Consecutive {
		return true, fmt.Sprintf("%d fallos seguidos", s.FailStreak)
	}
	if b.Percent > 0 && s.RecentN >= b.Window {
		fails := bits.OnesCount64(s.RecentFails & (uint64(1)<<b.Window - 1))
		if fails*100 >= b.Percent*b.Window {
			return true, fmt.Sprintf("%d %% de fallos en los últimos %d chequeos", fails*100/b.Window, b.Window)
		}
	}
	return false, ""
}
