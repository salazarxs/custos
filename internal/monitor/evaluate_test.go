package monitor

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func okResult(ms float64) Result  { return Result{OK: true, LatencyMS: ms, Message: "HTTP 200"} }
func badResult(msg string) Result { return Result{Message: msg} }

func cfg3() Config { return Config{ID: 1, Retries: 3, SlowMS: 500} }

func TestEvaluateFailuresStayPendingUntilRetriesRunOut(t *testing.T) {
	c := cfg3()
	var st State
	var ev *Event

	for i := 1; i <= 2; i++ {
		st, _, ev = Evaluate(st, badResult("timeout de 10 s"), c, Breaker{}, t0.Add(time.Duration(i)*time.Minute))
		if st.Status != StatusPending || st.FailStreak != i || ev != nil {
			t.Fatalf("fallo %d: status=%q racha=%d evento=%v, quería pending sin evento", i, st.Status, st.FailStreak, ev)
		}
	}

	st, check, ev := Evaluate(st, badResult("timeout de 10 s"), c, Breaker{}, t0.Add(3*time.Minute))
	if st.Status != StatusDown {
		t.Fatalf("status = %q, quería down al tercer fallo", st.Status)
	}
	if ev == nil || ev.Kind != EventDown || ev.Message != "Caído · timeout de 10 s" {
		t.Fatalf("evento = %+v, quería el de caída", ev)
	}
	if check.OK || check.Status != CheckDown {
		t.Errorf("el chequeo que agota los reintentos cuenta como caído, got %+v", check)
	}
}

func TestEvaluatePendingFailuresCountAsUpForUptime(t *testing.T) {
	_, check, _ := Evaluate(State{Status: StatusUp}, badResult("x"), cfg3(), Breaker{}, t0)
	if check.Status != CheckDown {
		t.Errorf("las barras deben mostrar el fallo: status = %q", check.Status)
	}
	if !check.OK {
		t.Error("un fallo todavía pendiente cuenta como arriba en el uptime")
	}
}

func TestEvaluateStaysDownWithoutRepeatingTheEvent(t *testing.T) {
	st := State{Status: StatusDown, FailStreak: 3, Since: t0}
	next, _, ev := Evaluate(st, badResult("x"), cfg3(), Breaker{}, t0.Add(time.Minute))
	if ev != nil {
		t.Errorf("evento = %+v, no debe repetirse mientras siga caído", ev)
	}
	if !next.Since.Equal(t0) {
		t.Errorf("Since = %v, debe conservar el momento en que cayó", next.Since)
	}
}

func TestEvaluateRecovery(t *testing.T) {
	st := State{Status: StatusDown, FailStreak: 5, Since: t0}
	next, check, ev := Evaluate(st, okResult(40), cfg3(), Breaker{}, t0.Add(2*time.Minute))
	if next.Status != StatusUp || next.FailStreak != 0 {
		t.Errorf("status=%q racha=%d, quería up y 0", next.Status, next.FailStreak)
	}
	if ev == nil || ev.Kind != EventUp || ev.Message != "Arriba tras 2 min" {
		t.Errorf("evento = %+v", ev)
	}
	if !check.OK || check.Status != CheckUp {
		t.Errorf("check = %+v", check)
	}
}

func TestEvaluateBlipBeforeRetriesRunOutIsSilent(t *testing.T) {
	st := State{Status: StatusPending, FailStreak: 2, Since: t0}
	next, _, ev := Evaluate(st, okResult(40), cfg3(), Breaker{}, t0.Add(time.Minute))
	if ev != nil || next.Status != StatusUp || next.FailStreak != 0 {
		t.Errorf("status=%q racha=%d evento=%v: un fallo que no llegó a caído no deja evento", next.Status, next.FailStreak, ev)
	}
}

func TestEvaluateSlowAndBackToNormal(t *testing.T) {
	st, check, ev := Evaluate(State{Status: StatusUp, Since: t0}, okResult(612), cfg3(), Breaker{}, t0.Add(time.Minute))
	if st.Status != StatusSlow || check.Status != CheckSlow || !check.OK {
		t.Fatalf("status=%q check=%+v", st.Status, check)
	}
	if ev == nil || ev.Kind != EventSlow || !strings.Contains(ev.Message, "612 ms") {
		t.Fatalf("evento = %+v", ev)
	}

	// Sigue lento: sin evento nuevo.
	st2, _, ev := Evaluate(st, okResult(700), cfg3(), Breaker{}, t0.Add(2*time.Minute))
	if ev != nil || !st2.Since.Equal(st.Since) {
		t.Errorf("evento=%v since=%v: seguir lento no debe repetir el evento", ev, st2.Since)
	}

	st3, _, ev := Evaluate(st2, okResult(20), cfg3(), Breaker{}, t0.Add(5*time.Minute))
	if st3.Status != StatusUp || ev == nil || ev.Kind != EventNormal || ev.Message != "Normal tras 4 min" {
		t.Errorf("status=%q evento=%+v", st3.Status, ev)
	}
}

func TestEvaluateNoLatencyIsNeverSlow(t *testing.T) {
	st, _, _ := Evaluate(State{}, Result{OK: true, Message: "running"}, cfg3(), Breaker{}, t0)
	if st.Status != StatusUp {
		t.Errorf("status = %q: un chequeo sin tiempo de respuesta (Docker) no puede ser lento", st.Status)
	}
}

func TestEvaluateFirstCheckEmitsNothingWhenUp(t *testing.T) {
	_, _, ev := Evaluate(State{}, okResult(10), cfg3(), Breaker{}, t0)
	if ev != nil {
		t.Errorf("evento = %+v, el primer chequeo sano no es noticia", ev)
	}
}

func TestEvaluateSingleRetryGoesDownImmediately(t *testing.T) {
	c := cfg3()
	c.Retries = 1
	st, _, ev := Evaluate(State{}, badResult("x"), c, Breaker{}, t0)
	if st.Status != StatusDown || ev == nil || ev.Kind != EventDown {
		t.Errorf("status=%q evento=%v", st.Status, ev)
	}
}

func TestEvaluateCertificateWarning(t *testing.T) {
	c := cfg3()
	c.Settings.CertWarnDays = 14
	exp := t0.Add(12*24*time.Hour + time.Hour)
	r := okResult(10)
	r.CertExpires = &exp

	st, _, ev := Evaluate(State{Status: StatusUp}, r, c, Breaker{}, t0)
	if ev == nil || ev.Kind != EventCert || ev.Message != "El certificado vence en 12 días" || !st.CertWarn {
		t.Fatalf("st.CertWarn=%v evento=%+v", st.CertWarn, ev)
	}
	if st.CertExpires == nil || !st.CertExpires.Equal(exp) {
		t.Errorf("CertExpires = %v", st.CertExpires)
	}

	_, _, ev = Evaluate(st, r, c, Breaker{}, t0.Add(time.Minute))
	if ev != nil {
		t.Errorf("evento = %+v, el aviso no se repite", ev)
	}

	far := t0.Add(60 * 24 * time.Hour)
	r.CertExpires = &far
	st, _, _ = Evaluate(st, r, c, Breaker{}, t0.Add(2*time.Minute))
	if st.CertWarn {
		t.Error("tras renovar el certificado el aviso debe apagarse")
	}
}

func TestEvaluateCertificateWarningDoesNotHideStateEvent(t *testing.T) {
	c := cfg3()
	c.Settings.CertWarnDays = 14
	exp := t0.Add(24 * time.Hour)
	r := okResult(10)
	r.CertExpires = &exp

	// Vuelve de caído y además el certificado está por vencer: sale primero "Arriba" y el aviso al chequeo siguiente.
	st, _, ev := Evaluate(State{Status: StatusDown, Since: t0.Add(-time.Minute)}, r, c, Breaker{}, t0)
	if ev == nil || ev.Kind != EventUp {
		t.Fatalf("evento = %+v, quería el de recuperación", ev)
	}
	_, _, ev = Evaluate(st, r, c, Breaker{}, t0.Add(time.Minute))
	if ev == nil || ev.Kind != EventCert {
		t.Errorf("evento = %+v, quería el aviso del certificado en el chequeo siguiente", ev)
	}
}

func TestEvaluateFailedCheckKeepsLastKnownCertificate(t *testing.T) {
	exp := t0.Add(30 * 24 * time.Hour)
	st := State{Status: StatusUp, CertExpires: &exp}
	next, _, _ := Evaluate(st, badResult("conexión rechazada"), cfg3(), Breaker{}, t0)
	if next.CertExpires == nil || !next.CertExpires.Equal(exp) {
		t.Errorf("CertExpires = %v, debe conservarse si el chequeo no pudo leerlo", next.CertExpires)
	}
}

func TestHumanDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second: "30 s", 2 * time.Minute: "2 min", 3 * time.Hour: "3 h", 50 * time.Hour: "2 d",
	} {
		if got := humanDuration(d); got != want {
			t.Errorf("humanDuration(%v) = %q, quería %q", d, got, want)
		}
	}
}

func TestEvaluateRecoveryNeedsConsecutiveSuccesses(t *testing.T) {
	c := cfg3()
	c.RecoverAfter = 2
	down := State{Status: StatusDown, FailStreak: 3, Since: t0}

	st, check, ev := Evaluate(down, okResult(10), c, Breaker{}, t0.Add(time.Minute))
	if st.Status != StatusDown || ev != nil || check.OK || check.Status != CheckUp {
		t.Fatalf("primer éxito: estado=%+v chequeo=%+v evento=%v", st, check, ev)
	}
	// Un fallo corta la racha y no lo devuelve a "pendiente".
	st, _, ev = Evaluate(st, badResult("x"), c, Breaker{}, t0.Add(2*time.Minute))
	if st.Status != StatusDown || st.OkStreak != 0 || ev != nil || !st.Since.Equal(t0) {
		t.Fatalf("fallo a media recuperación: %+v evento=%v", st, ev)
	}
	st, _, _ = Evaluate(st, okResult(10), c, Breaker{}, t0.Add(3*time.Minute))
	st, check, ev = Evaluate(st, okResult(10), c, Breaker{}, t0.Add(4*time.Minute))
	if st.Status != StatusUp || !check.OK || ev == nil || ev.Kind != EventUp || ev.Message != "Arriba tras 4 min" {
		t.Fatalf("segundo éxito: estado=%+v evento=%+v", st, ev)
	}
}
