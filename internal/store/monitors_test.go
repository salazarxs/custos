package store

import (
	"errors"
	"testing"
	"time"

	"custos/internal/monitor"
)

var now0 = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func newMonitor(t *testing.T, s *Store, name string) monitor.Monitor {
	t.Helper()
	m, err := s.CreateMonitor(t.Context(), monitor.Config{
		Name: name, Kind: monitor.KindHTTP, Target: "https://a.lan",
		Settings:  monitor.Settings{Method: "GET", AcceptedCodes: "200–299", CertWarnDays: 14},
		IntervalS: 60, TimeoutS: 10, Retries: 3, SlowMS: 500,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	return m
}

func record(t *testing.T, s *Store, id int64, at time.Time, status string, ok bool, ms float64, st monitor.State, ev *monitor.Event) {
	t.Helper()
	c := monitor.Check{MonitorID: id, TS: at, Status: status, OK: ok, LatencyMS: ms, Message: "m"}
	if err := s.RecordCheck(t.Context(), c, st, ev); err != nil {
		t.Fatalf("RecordCheck: %v", err)
	}
}

func TestMonitorCRUDRoundTripsSettings(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "Vaultwarden")
	if m.ID == 0 || m.Name != "Vaultwarden" || m.Settings.CertWarnDays != 14 || m.Settings.AcceptedCodes != "200–299" {
		t.Fatalf("m = %+v", m)
	}
	if m.State.Status != monitor.StatusUnknown || m.Paused {
		t.Errorf("un monitor nuevo no tiene datos ni está pausado: %+v", m)
	}

	m.Name, m.Settings.Keyword = "Vault", "Bitwarden"
	got, err := s.UpdateMonitor(t.Context(), m.Config)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Vault" || got.Settings.Keyword != "Bitwarden" {
		t.Errorf("got = %+v", got)
	}

	list, err := s.Monitors(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("Monitors = %v, %v", list, err)
	}
}

func TestMonitorsEmptyListIsNotNil(t *testing.T) {
	list, err := openTemp(t).Monitors(t.Context())
	if err != nil || list == nil || len(list) != 0 {
		t.Errorf("list=%v err=%v: debe ser una lista vacía (JSON [], no null)", list, err)
	}
}

func TestMonitorNotFound(t *testing.T) {
	s := openTemp(t)
	ctx := t.Context()
	if _, err := s.Monitor(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("Monitor: %v", err)
	}
	if _, err := s.UpdateMonitor(ctx, monitor.Config{ID: 99, Name: "x", Kind: monitor.KindTCP, Target: "a:1"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateMonitor: %v", err)
	}
	if err := s.DeleteMonitor(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteMonitor: %v", err)
	}
	if _, err := s.SetPaused(ctx, 99, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetPaused: %v", err)
	}
	c := monitor.Check{MonitorID: 99, TS: now0, Status: "up", OK: true}
	if err := s.RecordCheck(ctx, c, monitor.State{}, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("RecordCheck de un monitor eliminado: %v, quería ErrNotFound", err)
	}
}

func TestRecordCheckPersistsStateAcrossReopen(t *testing.T) {
	dir := t.TempDir() + "/data"
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	m := newMonitor(t, s, "a")
	exp := now0.Add(10 * 24 * time.Hour)
	st := monitor.State{Status: monitor.StatusDown, FailStreak: 3, Since: now0, CertWarn: true, CertExpires: &exp, LastCheckAt: now0}
	ev := &monitor.Event{MonitorID: m.ID, TS: now0, Kind: monitor.EventDown, Message: "Caído · HTTP 502"}
	record(t, s, m.ID, now0, "down", false, 0, st, ev)
	s.Close()

	s, err = Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Monitor(t.Context(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State.Status != monitor.StatusDown || got.State.FailStreak != 3 || !got.State.CertWarn ||
		got.State.CertExpires == nil || !got.State.CertExpires.Equal(exp) || !got.State.Since.Equal(now0) {
		t.Errorf("estado tras reabrir = %+v", got.State)
	}
	events, _ := s.Events(t.Context(), m.ID, 10)
	if len(events) != 1 || events[0].Message != "Caído · HTTP 502" {
		t.Errorf("events = %+v", events)
	}
}

func TestUpdateResetsStateOnlyWhenTargetOrKindChange(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	record(t, s, m.ID, now0, "down", false, 0, monitor.State{Status: monitor.StatusDown, FailStreak: 3, Since: now0}, nil)

	m.Name = "otro nombre"
	got, _ := s.UpdateMonitor(t.Context(), m.Config)
	if got.State.Status != monitor.StatusDown || got.State.FailStreak != 3 {
		t.Errorf("renombrar no debe reiniciar el estado: %+v", got.State)
	}

	m.Target = "https://b.lan"
	got, _ = s.UpdateMonitor(t.Context(), m.Config)
	if got.State.Status != monitor.StatusUnknown || got.State.FailStreak != 0 {
		t.Errorf("cambiar el destino sí lo reinicia: %+v", got.State)
	}
}

func TestUpdateKeepsPausedFlag(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	if _, err := s.SetPaused(t.Context(), m.ID, true); err != nil {
		t.Fatal(err)
	}
	m.Paused = false // el cuerpo de una edición no controla la pausa
	got, _ := s.UpdateMonitor(t.Context(), m.Config)
	if !got.Paused {
		t.Error("editar un monitor pausado no lo reanuda")
	}
}

func TestDeleteCascades(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	ev := &monitor.Event{MonitorID: m.ID, TS: now0, Kind: "down", Message: "x"}
	record(t, s, m.ID, now0, "down", false, 0, monitor.State{Status: monitor.StatusDown}, ev)

	if err := s.DeleteMonitor(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"checks", "monitor_daily", "monitor_events"} {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d filas tras borrar el monitor (err %v)", table, n, err)
		}
	}
}

func TestRecentStatusesOldestFirstAndPerMonitor(t *testing.T) {
	s := openTemp(t)
	a, b := newMonitor(t, s, "a"), newMonitor(t, s, "b")
	for i, st := range []string{"up", "up", "down", "slow", "up"} {
		record(t, s, a.ID, now0.Add(time.Duration(i)*time.Minute), st, st != "down", 5, monitor.State{}, nil)
	}
	record(t, s, b.ID, now0, "down", false, 0, monitor.State{}, nil)

	got, err := s.RecentStatuses(t.Context(), []int64{a.ID, b.ID}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"down", "slow", "up"}; !equal(got[a.ID], want) {
		t.Errorf("a = %v, quería %v (los últimos 3, del más viejo al más nuevo)", got[a.ID], want)
	}
	if !equal(got[b.ID], []string{"down"}) {
		t.Errorf("b = %v", got[b.ID])
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRecentStatusesWithoutChecksIsEmptyNotNil(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	got, _ := s.RecentStatuses(t.Context(), []int64{m.ID}, 20)
	if got[m.ID] == nil {
		t.Error("debe ser [] y no nil, para que el JSON no salga como null")
	}
}

func TestStatsNoDataIsNil(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	st, err := s.Stats(t.Context(), m.ID, now0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Uptime24h != nil || st.Uptime30d != nil || st.AvgLatency24h != nil {
		t.Errorf("st = %+v: sin chequeos no hay uptime, y nunca debe decir 100 %%", st)
	}
}

func TestStatsUptimeCountsPendingAsUpAndAveragesLatency(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	at := func(i int) time.Time { return now0.Add(-time.Duration(i) * time.Minute) }
	record(t, s, m.ID, at(4), "up", true, 10, monitor.State{}, nil)
	record(t, s, m.ID, at(3), "up", true, 30, monitor.State{}, nil)
	record(t, s, m.ID, at(2), "down", true, 0, monitor.State{}, nil)  // fallo pendiente: cuenta como arriba
	record(t, s, m.ID, at(1), "down", false, 0, monitor.State{}, nil) // caído de verdad

	st, err := s.Stats(t.Context(), m.ID, now0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Uptime24h == nil || *st.Uptime24h != 75 {
		t.Errorf("Uptime24h = %v, quería 75", st.Uptime24h)
	}
	if st.Uptime30d == nil || *st.Uptime30d != 75 {
		t.Errorf("Uptime30d = %v, quería 75", st.Uptime30d)
	}
	if st.AvgLatency24h == nil || *st.AvgLatency24h != 20 {
		t.Errorf("AvgLatency24h = %v, quería 20 (solo cuentan los chequeos que respondieron)", st.AvgLatency24h)
	}
}

func TestStatsWindows(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	record(t, s, m.ID, now0.Add(-26*time.Hour), "down", false, 0, monitor.State{}, nil) // fuera de 24 h, dentro de 30 d
	record(t, s, m.ID, now0.Add(-time.Minute), "up", true, 5, monitor.State{}, nil)

	st, _ := s.Stats(t.Context(), m.ID, now0)
	if *st.Uptime24h != 100 {
		t.Errorf("Uptime24h = %v, quería 100", *st.Uptime24h)
	}
	if *st.Uptime30d != 50 {
		t.Errorf("Uptime30d = %v, quería 50", *st.Uptime30d)
	}
}

func TestStatsAverageIgnoresMonitorsWithoutLatency(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "docker")
	record(t, s, m.ID, now0.Add(-time.Minute), "up", true, 0, monitor.State{}, nil)
	st, _ := s.Stats(t.Context(), m.ID, now0)
	if st.AvgLatency24h != nil {
		t.Errorf("AvgLatency24h = %v, un contenedor no mide tiempo de respuesta", *st.AvgLatency24h)
	}
}

func TestLatencySeries(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	bucket := 15 * time.Minute
	now := time.Date(2026, 12, 15, 12, 7, 0, 0, time.UTC)

	record(t, s, m.ID, now.Add(-time.Minute), "up", true, 10, monitor.State{}, nil)
	record(t, s, m.ID, now.Add(-2*time.Minute), "up", true, 30, monitor.State{}, nil)
	record(t, s, m.ID, now.Add(-30*time.Minute), "down", false, 0, monitor.State{}, nil)
	record(t, s, m.ID, now.Add(-25*time.Hour), "up", true, 99, monitor.State{}, nil) // fuera de la ventana

	pts, err := s.LatencySeries(t.Context(), m.ID, now, bucket, 96)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 96 {
		t.Fatalf("puntos = %d, quería 96", len(pts))
	}
	last := pts[95]
	if last.MS == nil || *last.MS != 20 || last.Down {
		t.Errorf("último tramo = %+v, quería promedio 20 y sin caída", last)
	}
	if !last.T.Equal(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("T del último tramo = %v", last.T)
	}
	down := 0
	for _, p := range pts {
		if p.Down {
			down++
			if p.MS != nil {
				t.Errorf("un tramo caído no tiene latencia: %+v", p)
			}
		}
	}
	if down != 1 {
		t.Errorf("tramos caídos = %d, quería 1", down)
	}
	if pts[0].MS != nil {
		t.Errorf("el chequeo de hace 25 h no debe aparecer: %+v", pts[0])
	}
}

func TestPendingFailureDoesNotMarkBucketDown(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	now := time.Date(2026, 12, 15, 12, 7, 0, 0, time.UTC)
	record(t, s, m.ID, now.Add(-time.Minute), "down", true, 0, monitor.State{}, nil)
	pts, _ := s.LatencySeries(t.Context(), m.ID, now, 15*time.Minute, 96)
	if pts[95].Down {
		t.Error("un fallo pendiente (ok) no pinta el tramo como caído")
	}
}

func TestEventsNewestFirstAndLimited(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	for i := 0; i < 5; i++ {
		ev := &monitor.Event{MonitorID: m.ID, TS: now0.Add(time.Duration(i) * time.Minute), Kind: "down", Message: string(rune('a' + i))}
		record(t, s, m.ID, ev.TS, "up", true, 1, monitor.State{}, ev)
	}
	got, err := s.Events(t.Context(), m.ID, 3)
	if err != nil || len(got) != 3 || got[0].Message != "e" || got[2].Message != "c" {
		t.Errorf("events = %+v, err %v", got, err)
	}
}

func TestPurgeMonitorData(t *testing.T) {
	s := openTemp(t)
	m := newMonitor(t, s, "a")
	old := now0.Add(-8 * 24 * time.Hour)
	oldEv := &monitor.Event{MonitorID: m.ID, TS: now0.Add(-400 * 24 * time.Hour), Kind: "down", Message: "viejo"}
	newEv := &monitor.Event{MonitorID: m.ID, TS: now0.Add(-48 * time.Hour), Kind: "down", Message: "reciente"}
	record(t, s, m.ID, old, "up", true, 1, monitor.State{}, nil)
	record(t, s, m.ID, now0.Add(-time.Hour), "up", true, 1, monitor.State{}, nil)
	record(t, s, m.ID, now0.Add(-400*24*time.Hour), "up", true, 1, monitor.State{}, oldEv)
	record(t, s, m.ID, now0.Add(-48*time.Hour), "up", true, 1, monitor.State{}, newEv)

	if err := s.PurgeMonitorData(t.Context(), now0); err != nil {
		t.Fatal(err)
	}
	count := func(q string) (n int) { s.db.QueryRow(q).Scan(&n); return }
	if n := count(`SELECT COUNT(*) FROM checks`); n != 2 {
		t.Errorf("checks = %d, quería 2 (los de menos de 7 días)", n)
	}
	if n := count(`SELECT COUNT(*) FROM monitor_events`); n != 1 {
		t.Errorf("eventos = %d, quería 1 (el de menos de un año)", n)
	}
	// Los resúmenes diarios viven un año: el de hace 8 días sigue, el de hace 400 no.
	if n := count(`SELECT COUNT(*) FROM monitor_daily`); n != 3 {
		t.Errorf("resúmenes = %d, quería 3", n)
	}
}
