package store

import (
	"testing"

	"custos/internal/monitor"
)

func TestBreakerRuleRoundTrip(t *testing.T) {
	s := openTemp(t)
	b, err := s.Breaker(t.Context())
	if want := (monitor.Breaker{Enabled: true, Consecutive: 2, Percent: 25, Window: 20}); err != nil || b != want {
		t.Fatalf("por defecto = %+v, %v", b, err)
	}
	want := monitor.Breaker{Consecutive: 4, Percent: 50, Window: 64}
	if err := s.SaveBreaker(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	if b, err = s.Breaker(t.Context()); err != nil || b != want {
		t.Errorf("guardada = %+v, %v", b, err)
	}
}

func TestBreakerStateSurvivesRestartAndResetsOnNewTarget(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	// El bit 63 prueba la ida y vuelta por el INTEGER con signo de SQLite.
	st := monitor.State{Status: monitor.StatusUp, Degraded: true, RecentFails: 1<<63 | 5, RecentN: 64}
	record(t, s, m.ID, now0, monitor.CheckUp, true, 1, st, nil)

	got, err := s.Monitor(t.Context(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.State.Degraded || got.State.RecentFails != st.RecentFails || got.State.RecentN != 64 {
		t.Fatalf("estado = %+v", got.State)
	}
	m.Target = "https://b.lan"
	if got, err = s.UpdateMonitor(t.Context(), m.Config); err != nil {
		t.Fatal(err)
	}
	if got.State.Degraded || got.State.RecentFails != 0 || got.State.RecentN != 0 {
		t.Errorf("otro destino debe reiniciar la ventana: %+v", got.State)
	}
}
