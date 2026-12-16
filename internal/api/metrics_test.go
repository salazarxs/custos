package api

import (
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"custos/internal/auth"
	"custos/internal/hostinfo"
	"custos/internal/metrics"
	"custos/internal/store"
)

type fakeLatest struct{ snap metrics.Snapshot }

func (f *fakeLatest) Latest() metrics.Snapshot { return f.snap }

type metEnv struct {
	*env
	cookie *http.Cookie
	store  *store.Store
	latest *fakeLatest
}

func newMetEnv(t *testing.T, disks []metrics.Disk) *metEnv {
	t.Helper()
	st, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	c := &clock{t: time.Unix(1_800_000_000, 0)}
	latest := &fakeLatest{}
	srv := httptest.NewServer(NewRouter(Deps{
		Auth:     auth.NewService(st, c.now),
		Limiter:  auth.NewLimiter(5, 15*time.Minute, c.now),
		Host:     func() hostinfo.Info { return hostinfo.Info{Hostname: "h"} },
		Web:      http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "WEB") }),
		Metrics:  st,
		Sampler:  latest,
		Hardware: metrics.Info{CPUModel: "Ryzen 5 5600G", Threads: 12, MemTotal: 16 << 30},
		Disks:    func() []metrics.Disk { return disks },
	}))
	t.Cleanup(srv.Close)
	e := &env{t: t, srv: srv, clock: c}
	return &metEnv{env: e, cookie: e.setup(), store: st, latest: latest}
}

func (m *metEnv) get(path string) (*http.Response, []byte) {
	m.t.Helper()
	return m.do("GET", path, nil, withCookie(m.cookie))
}

func TestMetricsRoutesRequireAuth(t *testing.T) {
	m := newMetEnv(t, nil)
	for _, p := range []string{"/api/metrics/host?range=1h", "/api/metrics/containers", "/api/metrics/containers/web", "/api/metrics/disks"} {
		if resp, _ := m.do("GET", p, nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s sin sesión: estado %d, quería 401", p, resp.StatusCode)
		}
	}
}

func TestHostMetricsRejectsABadRange(t *testing.T) {
	m := newMetEnv(t, nil)
	for _, q := range []string{"", "?range=1y", "?range=24h;drop"} {
		if resp, _ := m.get("/api/metrics/host" + q); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%q: estado %d, quería 400", q, resp.StatusCode)
		}
	}
}

func TestHostMetricsBeforeTheFirstSample(t *testing.T) {
	m := newMetEnv(t, nil)
	resp, body := m.get("/api/metrics/host?range=24h")
	if resp.StatusCode != 200 {
		t.Fatalf("estado %d: %s", resp.StatusCode, body)
	}
	v := decode(t, body)
	if v["current"] != nil {
		t.Errorf("current = %v, quería null", v["current"])
	}
	series := v["series"].(map[string]any)
	if len(series["t"].([]any)) != 0 || series["step_s"].(float64) != 60 {
		t.Errorf("series = %v", series)
	}
	info := v["info"].(map[string]any)
	if info["cpu_model"] != "Ryzen 5 5600G" || info["threads"].(float64) != 12 || info["interval_s"].(float64) != 10 {
		t.Errorf("info = %v", info)
	}
}

func TestHostMetricsReturnsCurrentSeriesAndNullTemp(t *testing.T) {
	m := newMetEnv(t, nil)
	now := time.Now()
	for i := 3; i > 0; i-- {
		h := metrics.HostSample{CPU: float64(10 * i), MemUsed: 100, MemTotal: 1000, TempC: math.NaN()}
		if err := m.store.InsertMetrics(t.Context(), metrics.LocalHost, now.Add(-time.Duration(i)*10*time.Second), h, nil); err != nil {
			t.Fatal(err)
		}
	}
	m.latest.snap = metrics.Snapshot{At: now, Host: metrics.HostSample{CPU: 23, MemUsed: 9, MemTotal: 16, Load1: 1.12, TempC: math.NaN(), NetRx: 4_200_000}}

	_, body := m.get("/api/metrics/host?range=1h")
	v := decode(t, body)
	cur := v["current"].(map[string]any)
	if cur["cpu"].(float64) != 23 || cur["load1"].(float64) != 1.12 || cur["net_rx"].(float64) != 4_200_000 || cur["temp"] != nil {
		t.Errorf("current = %v", cur)
	}
	series := v["series"].(map[string]any)
	cpu := series["cpu"].([]any)
	if len(cpu) != 3 || cpu[0].(float64) != 30 || cpu[2].(float64) != 10 {
		t.Errorf("cpu = %v", cpu)
	}
	if series["step_s"].(float64) != 10 {
		t.Errorf("step_s = %v", series["step_s"])
	}
}

func TestContainersAreSortedByCPUWithRecentRestarts(t *testing.T) {
	m := newMetEnv(t, nil)
	now := time.Now()
	for i, r := range []int{0, 2, 5} {
		cs := []metrics.ContainerSample{{Name: "vault", Restarts: r}, {Name: "calm", Restarts: 1}}
		m.store.InsertMetrics(t.Context(), metrics.LocalHost, now.Add(-time.Duration(3-i)*10*time.Second), metrics.HostSample{TempC: math.NaN()}, cs)
	}
	m.latest.snap = metrics.Snapshot{At: now, Containers: []metrics.ContainerSample{
		{Name: "calm", Image: "nginx", State: "running", CPU: 0.5, Mem: 42, NetRx: 100, NetTx: 200, Restarts: 1},
		{Name: "vault", State: "restarting", NetRx: metrics.NoNetwork, NetTx: metrics.NoNetwork, Restarts: 5},
		{Name: "minecraft", State: "running", CPU: 18, MemLimit: 4 << 30, NetRx: metrics.NoNetwork, NetTx: metrics.NoNetwork},
	}}

	_, body := m.get("/api/metrics/containers")
	v := decode(t, body)
	if v["docker_error"] != nil {
		t.Errorf("docker_error = %v", v["docker_error"])
	}
	list := v["containers"].([]any)
	names := []string{}
	for _, c := range list {
		names = append(names, c.(map[string]any)["name"].(string))
	}
	if len(names) != 3 || names[0] != "minecraft" || names[1] != "calm" || names[2] != "vault" {
		t.Fatalf("orden = %v", names)
	}
	vault := list[2].(map[string]any)
	if vault["restarts_recent"].(float64) != 5 || vault["net_rx"] != nil || vault["state"] != "restarting" {
		t.Errorf("vault = %v", vault)
	}
	calm := list[1].(map[string]any)
	if calm["restarts_recent"].(float64) != 0 || calm["net_rx"].(float64) != 100 || calm["image"] != "nginx" {
		t.Errorf("calm = %v", calm)
	}
}

func TestContainersReportDockerErrorWithAnEmptyList(t *testing.T) {
	m := newMetEnv(t, nil)
	m.latest.snap = metrics.Snapshot{At: time.Now(), DockerErr: "no se pudo conectar con Docker"}
	_, body := m.get("/api/metrics/containers")
	v := decode(t, body)
	if v["docker_error"] != "no se pudo conectar con Docker" || len(v["containers"].([]any)) != 0 {
		t.Errorf("v = %v", v)
	}
}

func TestContainerHistory(t *testing.T) {
	m := newMetEnv(t, nil)
	now := time.Now()
	m.store.InsertMetrics(t.Context(), metrics.LocalHost, now.Add(-time.Minute), metrics.HostSample{TempC: math.NaN()},
		[]metrics.ContainerSample{{Name: "web", CPU: 3, Mem: 2048, MemLimit: 4096}})
	if err := m.store.RollupMetrics(t.Context(), now.Add(time.Hour)); err != nil { // fuerza los agregados
		t.Fatal(err)
	}

	resp, body := m.get("/api/metrics/containers/web")
	if resp.StatusCode != 200 {
		t.Fatalf("estado %d: %s", resp.StatusCode, body)
	}
	v := decode(t, body)
	if v["mem_limit"].(float64) != 4096 || len(v["mem"].(map[string]any)["t"].([]any)) != 1 || len(v["cpu"].(map[string]any)["v"].([]any)) != 1 {
		t.Errorf("v = %v", v)
	}
	if resp, _ := m.get("/api/metrics/containers/nope"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("contenedor desconocido: estado %d, quería 404", resp.StatusCode)
	}
}

func TestContainerHistoryCountsRestarts(t *testing.T) {
	m := newMetEnv(t, nil)
	now := time.Now().Truncate(15 * time.Minute)
	for i, r := range []int{4, 5, 7, 0, 0} { // la bajada a 0 es un contenedor recreado
		at := now.Add(time.Duration(i-10) * 15 * time.Minute)
		m.store.InsertMetrics(t.Context(), metrics.LocalHost, at, metrics.HostSample{TempC: math.NaN()},
			[]metrics.ContainerSample{{Name: "web", Restarts: r}})
		if err := m.store.RollupMetrics(t.Context(), at.Add(16*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	_, body := m.get("/api/metrics/containers/web")
	v := decode(t, body)
	want := float64(now.Add(-8 * 15 * time.Minute).Unix())
	if v["restarts_7d"].(float64) != 3 || v["last_restart"] != want {
		t.Errorf("restarts_7d = %v, last_restart = %v, quería 3 y %v", v["restarts_7d"], v["last_restart"], want)
	}
}

func TestDisks(t *testing.T) {
	m := newMetEnv(t, []metrics.Disk{{Mount: "/", Device: "nvme0n1p2", Used: 712, Total: 1000}})
	_, body := m.get("/api/metrics/disks")
	list := decodeAs[[]map[string]any](t, body)
	if len(list) != 1 || list[0]["mount"] != "/" || list[0]["used"].(float64) != 712 {
		t.Errorf("list = %v", list)
	}
}

func TestDisksNeverNull(t *testing.T) {
	m := newMetEnv(t, nil)
	if _, body := m.get("/api/metrics/disks"); string(body) != "[]\n" {
		t.Errorf("body = %q, quería []", body)
	}
}
