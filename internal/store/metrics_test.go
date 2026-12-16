package store

import (
	"math"
	"testing"
	"time"

	"custos/internal/metrics"
)

func host(cpu float64) metrics.HostSample {
	return metrics.HostSample{CPU: cpu, MemUsed: 100, MemTotal: 1000, TempC: math.NaN(), NetRx: 10, NetTx: 5}
}

func count(t *testing.T, s *Store, table string, res int) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM `+table+` WHERE res = ?`, res).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// insertMinutes guarda minutes minutos de muestras cada 10 s desde start, con cpu igual al número de minuto.
func insertMinutes(t *testing.T, s *Store, start time.Time, minutes int) {
	t.Helper()
	for m := 0; m < minutes; m++ {
		for k := 0; k < 6; k++ {
			at := start.Add(time.Duration(m)*time.Minute + time.Duration(k)*10*time.Second)
			c := []metrics.ContainerSample{{Name: "web", CPU: float64(m), Mem: int64(100 * (m + 1)), MemLimit: 1000, NetRx: metrics.NoNetwork, NetTx: metrics.NoNetwork, Restarts: m / 2}}
			if err := s.InsertMetrics(t.Context(), metrics.LocalHost, at, host(float64(m)), c); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRollupAveragesCompleteMinutesOnly(t *testing.T) {
	s := openTemp(t)
	start := time.Unix(1_800_000_040, 0).UTC().Truncate(time.Minute) // minuto exacto
	insertMinutes(t, s, start, 3)
	// "ahora" cae dentro del 3.er minuto: solo los dos primeros están completos.
	if err := s.RollupMetrics(t.Context(), start.Add(2*time.Minute+30*time.Second)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "host_metrics", 60); n != 2 {
		t.Fatalf("agregados de 1 min = %d, quería 2", n)
	}
	pts, err := s.HostSeries(t.Context(), metrics.LocalHost, Range24h, start.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 2 || pts[0].CPU != 0 || pts[1].CPU != 1 || pts[1].T != start.Unix()+60 {
		t.Fatalf("pts = %+v", pts)
	}

	// Repetirlo no duplica ni cambia nada, y al completarse el minuto 3 se agrega solo ese.
	if err := s.RollupMetrics(t.Context(), start.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "host_metrics", 60); n != 3 {
		t.Errorf("agregados de 1 min = %d, quería 3", n)
	}
	if n := count(t, s, "container_metrics", 60); n != 3 {
		t.Errorf("agregados de contenedor = %d, quería 3", n)
	}
}

func TestRollupToFifteenMinutes(t *testing.T) {
	s := openTemp(t)
	start := time.Unix(1_800_000_000/900*900, 0).UTC()
	insertMinutes(t, s, start, 16)
	now := start.Add(16 * time.Minute)
	for i := 0; i < 2; i++ { // dos veces: idempotente
		if err := s.RollupMetrics(t.Context(), now); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, s, "host_metrics", 900); n != 1 {
		t.Fatalf("agregados de 15 min = %d, quería 1", n)
	}
	pts, _ := s.HostSeries(t.Context(), metrics.LocalHost, Range7d, now)
	if len(pts) != 1 || math.Abs(pts[0].CPU-7) > 1e-9 { // promedio de 0..14
		t.Errorf("pts = %+v", pts)
	}
}

func TestSeriesUseTheResolutionOfTheRange(t *testing.T) {
	s := openTemp(t)
	start := time.Unix(1_800_000_000/60*60, 0).UTC()
	insertMinutes(t, s, start, 2)
	now := start.Add(2 * time.Minute)
	s.RollupMetrics(t.Context(), now)
	raw, _ := s.HostSeries(t.Context(), metrics.LocalHost, Range1h, now)
	min, _ := s.HostSeries(t.Context(), metrics.LocalHost, Range24h, now)
	if len(raw) != 12 || len(min) != 2 {
		t.Errorf("1 h = %d puntos (quería 12), 24 h = %d (quería 2)", len(raw), len(min))
	}
	if Range1h.Step() != 10 || Range24h.Step() != 60 || Range30d.Step() != 900 {
		t.Error("Step")
	}
}

func TestHostStats(t *testing.T) {
	s := openTemp(t)
	if st, err := s.HostStats(t.Context(), metrics.LocalHost, now0); err != nil || st.CPUAvg24h != nil || st.TempMax24h != nil {
		t.Fatalf("sin datos debería ser nil: %+v %v", st, err)
	}
	start := now0.Add(-10 * time.Minute).Truncate(time.Minute)
	for m := 0; m < 2; m++ {
		for k := 0; k < 6; k++ {
			h := host(float64(20 + m*20))
			h.TempC = float64(50 + m*10)
			s.InsertMetrics(t.Context(), metrics.LocalHost, start.Add(time.Duration(m)*time.Minute+time.Duration(k)*10*time.Second), h, nil)
		}
	}
	s.RollupMetrics(t.Context(), now0)
	st, err := s.HostStats(t.Context(), metrics.LocalHost, now0)
	if err != nil || st.CPUAvg24h == nil || *st.CPUAvg24h != 30 || st.TempMax24h == nil || *st.TempMax24h != 60 {
		t.Fatalf("st = %+v err=%v", st, err)
	}
}

func TestNaNTempAndNoNetworkAreStoredAsNull(t *testing.T) {
	s := openTemp(t)
	c := []metrics.ContainerSample{{Name: "web", NetRx: metrics.NoNetwork, NetTx: metrics.NoNetwork}}
	if err := s.InsertMetrics(t.Context(), metrics.LocalHost, now0, host(1), c); err != nil {
		t.Fatal(err)
	}
	var temp, rx any
	s.db.QueryRowContext(t.Context(), `SELECT temp FROM host_metrics`).Scan(&temp)
	s.db.QueryRowContext(t.Context(), `SELECT net_rx FROM container_metrics`).Scan(&rx)
	if temp != nil || rx != nil {
		t.Errorf("temp=%v rx=%v, quería NULL", temp, rx)
	}
}

func TestRestartsSince(t *testing.T) {
	s := openTemp(t)
	for i, r := range []int{3, 3, 5, 8} {
		c := []metrics.ContainerSample{{Name: "vault", Restarts: r}, {Name: "calm", Restarts: 1}}
		s.InsertMetrics(t.Context(), metrics.LocalHost, now0.Add(time.Duration(i)*10*time.Second), host(1), c)
	}
	got, err := s.RestartsSince(t.Context(), metrics.LocalHost, now0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["vault"] != 5 {
		t.Errorf("got = %v", got)
	}
}

func TestContainerSeriesAndRetention(t *testing.T) {
	s := openTemp(t)
	old := now0.Add(-25 * time.Hour)
	s.InsertMetrics(t.Context(), metrics.LocalHost, old, host(1), []metrics.ContainerSample{{Name: "web", Mem: 1}})
	s.InsertMetrics(t.Context(), metrics.LocalHost, now0.Add(-time.Minute), host(1), []metrics.ContainerSample{{Name: "web", CPU: 3, Mem: 2, MemLimit: 9}})
	pts, err := s.ContainerSeries(t.Context(), metrics.LocalHost, "web", Range1h, now0)
	if err != nil || len(pts) != 1 || pts[0].Mem != 2 || pts[0].MemLimit != 9 || pts[0].CPU != 3 {
		t.Fatalf("pts = %+v err=%v", pts, err)
	}
	if err := s.PurgeMetrics(t.Context(), now0); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "host_metrics", 10); n != 1 {
		t.Errorf("tras la purga quedan %d muestras crudas, quería 1 (la de hace 25 h sobra)", n)
	}
	if n := count(t, s, "container_metrics", 10); n != 1 {
		t.Errorf("muestras de contenedor = %d, quería 1", n)
	}
}

func TestParseRange(t *testing.T) {
	for _, ok := range []string{"1h", "24h", "7d", "30d"} {
		if _, valid := ParseRange(ok); !valid {
			t.Errorf("%q debería ser válido", ok)
		}
	}
	if _, valid := ParseRange("1y"); valid {
		t.Error("1y no es un rango")
	}
}
