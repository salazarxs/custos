package monitor

import (
	"fmt"
	"time"
)

// Evaluate aplica el resultado de un chequeo al estado anterior. Es una función pura: devuelve el estado
// nuevo, el chequeo para guardar y, solo si hubo un cambio que merece avisarse, un evento.
//
// Un fallo no pasa a "caído" hasta acumular cfg.Retries seguidos; mientras tanto el estado es "pendiente".
// Un caído no se recupera hasta acumular cfg.RecoverAfter éxitos seguidos.
// b marca como degradado al que falla a ratos sin llegar a caído.
func Evaluate(prev State, r Result, cfg Config, b Breaker, now time.Time) (State, Check, *Event) {
	next := prev
	next.LastCheckAt = now
	next.LastLatencyMS = r.LatencyMS
	next.LastMessage = r.Message

	next.RecentFails = prev.RecentFails << 1
	if !r.OK {
		next.RecentFails |= 1
	}
	next.RecentN = min(prev.RecentN+1, maxWindow)

	check := Check{MonitorID: cfg.ID, TS: now, LatencyMS: r.LatencyMS, Message: r.Message}
	var ev *Event
	emit := func(kind, msg string) { ev = &Event{MonitorID: cfg.ID, TS: now, Kind: kind, Message: msg} }
	setStatus := func(status string) {
		if prev.Status != status {
			next.Status = status
			next.Since = now
		}
	}

	degrade := func() {
		if next.Status == StatusDown || !b.Enabled {
			next.Degraded = false // caído ya avisa por su cuenta
			return
		}
		trip, reason := b.trips(next)
		if trip == prev.Degraded {
			return
		}
		if ev != nil {
			return // no se tapa un evento de estado: sale en el próximo chequeo
		}
		next.Degraded = trip
		if trip {
			emit(EventDegraded, "Degradado · "+reason)
		} else {
			emit(EventStable, "Estable de nuevo")
		}
	}

	if !r.OK {
		next.FailStreak = prev.FailStreak + 1
		next.OkStreak = 0
		check.Status = CheckDown
		// Un fallo a media recuperación no devuelve un caído a "pendiente".
		if next.FailStreak >= cfg.Retries || prev.Status == StatusDown {
			setStatus(StatusDown)
			if prev.Status != StatusDown {
				emit(EventDown, "Caído · "+r.Message)
			}
		} else {
			setStatus(StatusPending)
		}
		check.OK = next.Status != StatusDown
		degrade()
		return next, check, ev
	}

	next.FailStreak = 0
	next.OkStreak = prev.OkStreak + 1
	slow := cfg.SlowMS > 0 && r.LatencyMS > float64(cfg.SlowMS)
	check.Status = CheckUp
	if slow {
		check.Status = CheckSlow
	}
	if prev.Status == StatusDown && next.OkStreak < cfg.RecoverAfter {
		return next, check, nil // sigue caído: la barra muestra el éxito, pero aún no cuenta para el uptime
	}

	check.OK = true
	since := now.Sub(prev.Since)
	if slow {
		setStatus(StatusSlow)
	} else {
		setStatus(StatusUp)
	}

	switch {
	case prev.Status == StatusDown:
		emit(EventUp, "Arriba tras "+humanDuration(since))
	case slow && prev.Status != StatusSlow:
		emit(EventSlow, fmt.Sprintf("Lento · %d ms (umbral de %d ms)", int(r.LatencyMS+0.5), cfg.SlowMS))
	case !slow && prev.Status == StatusSlow:
		emit(EventNormal, "Normal tras "+humanDuration(since))
	}

	degrade()

	// El certificado solo se evalúa cuando el chequeo lo pudo leer; si no, se conserva lo último que se supo.
	if r.CertExpires != nil {
		exp := *r.CertExpires
		next.CertExpires = &exp
		warn := cfg.Settings.CertWarnDays > 0 && exp.Sub(now) < time.Duration(cfg.Settings.CertWarnDays)*24*time.Hour
		next.CertWarn = warn
		if warn && !prev.CertWarn {
			if ev == nil {
				emit(EventCert, certMessage(exp.Sub(now)))
			} else {
				next.CertWarn = false // un evento de estado no se tapa: el aviso del certificado sale en el próximo chequeo
			}
		}
	}
	return next, check, ev
}

func certMessage(left time.Duration) string {
	days := int(left.Hours() / 24)
	switch {
	case left <= 0:
		return "El certificado está vencido"
	case days == 0:
		return "El certificado vence en menos de 1 día"
	case days == 1:
		return "El certificado vence en 1 día"
	}
	return fmt.Sprintf("El certificado vence en %d días", days)
}

// humanDuration usa solo la unidad mayor: "45 s", "2 min", "3 h", "2 d".
func humanDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d d", int(d.Hours()/24))
}
