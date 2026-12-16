package api

import (
	"net/http"
	"testing"

	"custos/internal/monitor"
)

func TestBreakerRule(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	if resp, _ := m.do("GET", "/api/alerts/breaker", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sin sesión: %d", resp.StatusCode)
	}

	want := monitor.Breaker{Enabled: true, Consecutive: 3, Percent: 50, Window: 10}
	if resp, body := m.call("PUT", "/api/alerts/breaker", want); resp.StatusCode != http.StatusOK {
		t.Fatalf("guardar: %d %s", resp.StatusCode, body)
	}
	_, body := m.call("GET", "/api/alerts/breaker", nil)
	if got := decodeAs[monitor.Breaker](t, body); got != want {
		t.Errorf("leída = %+v", got)
	}

	resp, body := m.call("PUT", "/api/alerts/breaker", monitor.Breaker{Window: 1})
	if resp.StatusCode != http.StatusBadRequest || decodeAs[map[string]any](t, body)["code"] != "breaker_window" {
		t.Errorf("inválida: %d %s", resp.StatusCode, body)
	}
}

func TestViewStatusDegraded(t *testing.T) {
	m := monitor.Monitor{State: monitor.State{Status: monitor.StatusUp, Degraded: true}}
	if got := newView(m, nil).Status; got != "degraded" {
		t.Errorf("status = %q", got)
	}
	m.Paused = true
	if got := newView(m, nil).Status; got != "paused" {
		t.Errorf("pausado: status = %q", got)
	}
}
