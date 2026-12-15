package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"custos/internal/auth"
	"custos/internal/hostinfo"
	"custos/internal/monitor"
	"custos/internal/store"
)

type fakeChecker struct {
	calls  atomic.Int32
	result monitor.Result
	block  chan struct{}
}

func (f *fakeChecker) Run(ctx context.Context, _ monitor.Config) monitor.Result {
	f.calls.Add(1)
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
		}
	}
	return f.result
}

type fakeLister struct {
	names []string
	err   error
}

func (f fakeLister) List(context.Context) ([]string, error) { return f.names, f.err }

type monEnv struct {
	*env
	cookie  *http.Cookie
	checker *fakeChecker
	store   *store.Store
}

func newMonEnv(t *testing.T, lister fakeLister) *monEnv {
	t.Helper()
	st, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	checker := &fakeChecker{result: monitor.Result{OK: true, LatencyMS: 38, Message: "HTTP 200", Meta: "TLS 1.3", Phases: []monitor.Phase{{Label: "DNS", MS: 2}}}}
	sched := monitor.NewScheduler(checker, st)
	ctx, cancel := context.WithCancel(context.Background())
	sched.Start(ctx, nil)
	t.Cleanup(func() { cancel(); sched.Wait() }) // antes de cerrar la base (LIFO)

	c := &clock{t: time.Unix(1_800_000_000, 0)}
	srv := httptest.NewServer(NewRouter(Deps{
		Auth:      auth.NewService(st, c.now),
		Limiter:   auth.NewLimiter(5, 15*time.Minute, c.now),
		Host:      func() hostinfo.Info { return hostinfo.Info{Hostname: "h"} },
		Web:       http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "WEB") }),
		Monitors:  st,
		Scheduler: sched,
		Docker:    lister,
	}))
	t.Cleanup(srv.Close)

	e := &env{t: t, srv: srv, clock: c}
	return &monEnv{env: e, cookie: e.setup(), checker: checker, store: st}
}

func (m *monEnv) call(method, path string, body any) (*http.Response, []byte) {
	m.t.Helper()
	return m.do(method, path, body, withCookie(m.cookie))
}

func httpBody(name string) map[string]any {
	return map[string]any{"name": name, "kind": "http", "target": "https://vault.casa.lan", "settings": map[string]any{"cert_warn_days": 14}}
}

func decodeAs[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("JSON inválido: %v\n%s", err, data)
	}
	return v
}

func (m *monEnv) create(name string) map[string]any {
	m.t.Helper()
	resp, body := m.call("POST", "/api/monitors", httpBody(name))
	if resp.StatusCode != http.StatusCreated {
		m.t.Fatalf("crear: estado %d, cuerpo %s", resp.StatusCode, body)
	}
	return decodeAs[map[string]any](m.t, body)
}

func (m *monEnv) waitChecked(id string) map[string]any {
	m.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, body := m.call("GET", "/api/monitors/"+id, nil)
		v := decodeAs[map[string]any](m.t, body)
		if v["last_check_at"] != nil {
			return v
		}
		time.Sleep(5 * time.Millisecond)
	}
	m.t.Fatal("el monitor no hizo su primer chequeo")
	return nil
}

func idOf(v map[string]any) string {
	return strings.TrimSuffix(strings.TrimPrefix(jsonNumber(v["id"]), ""), ".0")
}

func jsonNumber(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestMonitorRoutesRequireAuth(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	for _, r := range [][2]string{
		{"GET", "/api/monitors"}, {"POST", "/api/monitors"}, {"POST", "/api/monitors/test"},
		{"GET", "/api/monitors/1"}, {"PUT", "/api/monitors/1"}, {"DELETE", "/api/monitors/1"},
		{"POST", "/api/monitors/1/pause"}, {"POST", "/api/monitors/1/resume"}, {"POST", "/api/monitors/1/test"},
		{"GET", "/api/monitors/1/latency"}, {"GET", "/api/monitors/1/events"}, {"GET", "/api/docker/containers"},
	} {
		resp, _ := m.do(r[0], r[1], map[string]any{})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión: estado %d, quería 401", r[0], r[1], resp.StatusCode)
		}
	}
}

func TestCreateMonitorRunsFirstCheckImmediately(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	created := m.create("Vaultwarden")

	if created["name"] != "Vaultwarden" || created["kind"] != "http" || created["interval_s"] != float64(60) {
		t.Errorf("created = %v", created)
	}
	if created["status"] != "unknown" {
		t.Errorf("status = %v, un monitor recién creado aún no tiene datos", created["status"])
	}
	if created["bars"] == nil {
		t.Error("bars debe ser [] y no null")
	}

	v := m.waitChecked(idOf(created))
	if v["status"] != "up" || v["latency_ms"] != float64(38) || v["message"] != "HTTP 200" {
		t.Errorf("tras el primer chequeo: %v", v)
	}
	if bars, _ := v["bars"].([]any); len(bars) != 1 || bars[0] != "up" {
		t.Errorf("bars = %v", v["bars"])
	}
}

func TestCreateMonitorValidation(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	cases := map[string]struct {
		body any
		want string
	}{
		"sin nombre":     {map[string]any{"kind": "tcp", "target": "a:1"}, "Ponle un nombre al monitor"},
		"url mala":       {map[string]any{"name": "x", "kind": "http", "target": "nada"}, "La URL debe empezar"},
		"tipo malo":      {map[string]any{"name": "x", "kind": "icmp", "target": "a"}, "Tipo de monitor desconocido"},
		"json inválido":  {"{no es json", "La solicitud no es válida"},
		"timeout grande": {map[string]any{"name": "x", "kind": "tcp", "target": "a:1", "interval_s": 30, "timeout_s": 30}, "El timeout debe ser menor"},
	}
	for name, c := range cases {
		resp, body := m.call("POST", "/api/monitors", c.body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: estado %d, quería 400", name, resp.StatusCode)
			continue
		}
		if msg := decodeAs[map[string]string](t, body)["error"]; !strings.Contains(msg, c.want) || strings.Contains(msg, "monitor no válido") {
			t.Errorf("%s: error = %q, quería que contenga %q y sin prefijo interno", name, msg, c.want)
		}
	}
	_, body := m.call("GET", "/api/monitors", nil)
	if string(body) != "[]\n" {
		t.Errorf("los inválidos no se guardan: %s", body)
	}
}

func TestCreateIgnoresIDAndPausedFromBody(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	body := httpBody("a")
	body["id"], body["paused"] = 77, true
	resp, data := m.call("POST", "/api/monitors", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("estado %d: %s", resp.StatusCode, data)
	}
	v := decodeAs[map[string]any](t, data)
	if v["id"] == float64(77) || v["paused"] != false {
		t.Errorf("v = %v: id y paused los decide el servidor", v)
	}
}

func TestListAndDetailWithStats(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	a := m.create("a")
	m.create("b")
	m.waitChecked(idOf(a))

	_, body := m.call("GET", "/api/monitors", nil)
	list := decodeAs[[]map[string]any](t, body)
	if len(list) != 2 || list[0]["name"] != "a" || list[1]["name"] != "b" {
		t.Fatalf("list = %v", list)
	}
	if list[0]["stats"] != nil {
		t.Error("la lista no incluye stats: solo el detalle")
	}

	_, body = m.call("GET", "/api/monitors/"+idOf(a), nil)
	detail := decodeAs[map[string]any](t, body)
	stats, _ := detail["stats"].(map[string]any)
	if stats == nil || stats["uptime_24h"] != float64(100) || stats["avg_24h_ms"] != float64(38) {
		t.Errorf("stats = %v", detail["stats"])
	}
}

func TestDetailWithoutDataHasNullStats(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	m.checker.block = make(chan struct{}) // el primer chequeo no termina
	created := m.create("a")
	_, body := m.call("GET", "/api/monitors/"+idOf(created), nil)
	stats := decodeAs[map[string]any](t, body)["stats"].(map[string]any)
	if stats["uptime_24h"] != nil || stats["uptime_30d"] != nil || stats["avg_24h_ms"] != nil {
		t.Errorf("stats = %v: sin datos debe ser null, nunca 100 %%", stats)
	}
}

func TestBadIDsAndUnknownMonitors(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	for _, r := range [][2]string{
		{"GET", "/api/monitors/abc"}, {"GET", "/api/monitors/0"}, {"GET", "/api/monitors/-3"},
		{"GET", "/api/monitors/999"}, {"PUT", "/api/monitors/999"}, {"DELETE", "/api/monitors/999"},
		{"POST", "/api/monitors/999/pause"}, {"POST", "/api/monitors/999/resume"}, {"POST", "/api/monitors/999/test"},
		{"GET", "/api/monitors/999/latency"}, {"GET", "/api/monitors/999/events"},
	} {
		resp, body := m.call(r[0], r[1], httpBody("x"))
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: estado %d (%s), quería 404", r[0], r[1], resp.StatusCode, body)
		}
	}
}

func TestUpdateMonitor(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	created := m.create("Vaultwarden")
	id := idOf(created)
	m.waitChecked(id)

	body := httpBody("Vault")
	body["interval_s"] = 300
	resp, data := m.call("PUT", "/api/monitors/"+id, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado %d: %s", resp.StatusCode, data)
	}
	v := decodeAs[map[string]any](t, data)
	if v["name"] != "Vault" || v["interval_s"] != float64(300) {
		t.Errorf("v = %v", v)
	}

	resp, _ = m.call("PUT", "/api/monitors/"+id, map[string]any{"name": "", "kind": "tcp", "target": "a:1"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("edición inválida: estado %d", resp.StatusCode)
	}
	_, data = m.call("GET", "/api/monitors/"+id, nil)
	if decodeAs[map[string]any](t, data)["name"] != "Vault" {
		t.Error("una edición inválida no cambia nada")
	}
}

func TestPauseAndResume(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	id := idOf(m.create("a"))
	m.waitChecked(id)

	resp, data := m.call("POST", "/api/monitors/"+id+"/pause", nil)
	if resp.StatusCode != http.StatusOK || decodeAs[map[string]any](t, data)["status"] != "paused" {
		t.Fatalf("pausa: %d %s", resp.StatusCode, data)
	}
	before := m.checker.calls.Load()
	m.call("PUT", "/api/monitors/"+id, httpBody("a editado")) // editar un pausado no lo reanuda
	time.Sleep(50 * time.Millisecond)
	if m.checker.calls.Load() != before {
		t.Error("un monitor pausado no debe ejecutar chequeos, ni siquiera tras editarlo")
	}

	resp, data = m.call("POST", "/api/monitors/"+id+"/resume", nil)
	if resp.StatusCode != http.StatusOK || decodeAs[map[string]any](t, data)["paused"] != false {
		t.Fatalf("reanudar: %d %s", resp.StatusCode, data)
	}
	deadline := time.Now().Add(2 * time.Second)
	for m.checker.calls.Load() == before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if m.checker.calls.Load() == before {
		t.Error("al reanudar se hace un chequeo enseguida")
	}
}

func TestDeleteMonitor(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	id := idOf(m.create("a"))
	m.waitChecked(id)

	resp, _ := m.call("DELETE", "/api/monitors/"+id, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("estado %d", resp.StatusCode)
	}
	if resp, _ := m.call("GET", "/api/monitors/"+id, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("tras borrar: estado %d", resp.StatusCode)
	}
	if resp, _ := m.call("DELETE", "/api/monitors/"+id, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("borrar dos veces: estado %d", resp.StatusCode)
	}
}

func TestTestDraftDoesNotSave(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	resp, data := m.call("POST", "/api/monitors/test", httpBody("borrador"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado %d: %s", resp.StatusCode, data)
	}
	res := decodeAs[monitor.Result](t, data)
	if !res.OK || res.Message != "HTTP 200" || res.LatencyMS != 38 || len(res.Phases) != 1 || res.Meta != "TLS 1.3" {
		t.Errorf("res = %+v", res)
	}
	_, body := m.call("GET", "/api/monitors", nil)
	if string(body) != "[]\n" {
		t.Errorf("Probar ahora no crea el monitor: %s", body)
	}

	if resp, _ := m.call("POST", "/api/monitors/test", map[string]any{"name": "x", "kind": "http", "target": "nada"}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("un borrador inválido da 400, got %d", resp.StatusCode)
	}
}

func TestTestSavedMonitor(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	m.checker.block = make(chan struct{}) // el chequeo programado queda en curso
	id := idOf(m.create("a"))

	done := make(chan struct{})
	go func() { time.Sleep(20 * time.Millisecond); close(m.checker.block); close(done) }()
	resp, data := m.call("POST", "/api/monitors/"+id+"/test", nil)
	<-done
	if resp.StatusCode != http.StatusOK || !decodeAs[monitor.Result](t, data).OK {
		t.Fatalf("estado %d: %s", resp.StatusCode, data)
	}
}

func TestTooManyConcurrentTests(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	m.checker.block = make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-m.checker.block:
		default:
			close(m.checker.block)
		}
	})

	results := make(chan int, maxTestsAtOnce)
	for i := 0; i < maxTestsAtOnce; i++ {
		go func() {
			resp, _, err := m.doErr("POST", "/api/monitors/test", httpBody("x"), withCookie(m.cookie))
			if err != nil {
				results <- -1
				return
			}
			results <- resp.StatusCode
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for m.checker.calls.Load() < int32(maxTestsAtOnce) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	resp, _ := m.call("POST", "/api/monitors/test", httpBody("x"))
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("la prueba %d simultánea: estado %d, quería 429", maxTestsAtOnce+1, resp.StatusCode)
	}
	close(m.checker.block)
	for i := 0; i < maxTestsAtOnce; i++ {
		if code := <-results; code != http.StatusOK {
			t.Errorf("prueba %d: estado %d", i, code)
		}
	}
}

func TestLatencyAndEvents(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	id := idOf(m.create("a"))
	m.waitChecked(id)

	_, data := m.call("GET", "/api/monitors/"+id+"/latency", nil)
	pts := decodeAs[[]map[string]any](t, data)
	if len(pts) != 96 || pts[95]["ms"] != float64(38) || pts[0]["ms"] != nil {
		t.Errorf("serie: %d puntos, último %v, primero %v", len(pts), pts[len(pts)-1], pts[0])
	}

	_, data = m.call("GET", "/api/monitors/"+id+"/events", nil)
	if string(data) != "[]\n" {
		t.Errorf("sin eventos debe ser []: %s", data)
	}
	for _, bad := range []string{"0", "101", "abc"} {
		if resp, _ := m.call("GET", "/api/monitors/"+id+"/events?limit="+bad, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("limit=%s: estado %d", bad, resp.StatusCode)
		}
	}
}

func TestDownEventAppearsAfterRetries(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	m.checker.result = monitor.Result{Message: "HTTP 502 Bad Gateway"}
	body := httpBody("a")
	body["retries"] = 1
	resp, data := m.call("POST", "/api/monitors", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatal(string(data))
	}
	id := idOf(decodeAs[map[string]any](t, data))
	v := m.waitChecked(id)
	if v["status"] != "down" || v["latency_ms"] != nil || v["message"] != "HTTP 502 Bad Gateway" {
		t.Errorf("v = %v", v)
	}
	_, data = m.call("GET", "/api/monitors/"+id+"/events", nil)
	events := decodeAs[[]map[string]any](t, data)
	if len(events) != 1 || events[0]["message"] != "Caído · HTTP 502 Bad Gateway" {
		t.Errorf("events = %v", events)
	}
}

func TestDockerContainers(t *testing.T) {
	m := newMonEnv(t, fakeLister{names: []string{"nginx", "pihole"}})
	_, data := m.call("GET", "/api/docker/containers", nil)
	if got := decodeAs[[]string](t, data); len(got) != 2 || got[0] != "nginx" {
		t.Errorf("got = %v", got)
	}

	down := newMonEnv(t, fakeLister{err: errors.New("sin socket")})
	resp, data := down.call("GET", "/api/docker/containers", nil)
	if resp.StatusCode != http.StatusOK || string(data) != "[]\n" {
		t.Errorf("sin Docker: %d %s, quería 200 y []", resp.StatusCode, data)
	}
}

func TestMonitorRoutesRejectCrossOrigin(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	resp, _ := m.do("POST", "/api/monitors", httpBody("x"), withCookie(m.cookie), header("Origin", "https://malo.example"))
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("estado %d, quería 403", resp.StatusCode)
	}
}

func TestMonitorBodyIsLimited(t *testing.T) {
	m := newMonEnv(t, fakeLister{})
	big := httpBody(strings.Repeat("a", 20<<10))
	resp, _ := m.call("POST", "/api/monitors", big)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("estado %d, quería 413", resp.StatusCode)
	}
}
