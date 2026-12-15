package monitor

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeChecker struct {
	calls  atomic.Int32
	result func(n int32) Result
	block  chan struct{} // si no es nil, el chequeo espera aquí (o a que se cancele el contexto)
}

func (f *fakeChecker) Run(ctx context.Context, cfg Config) Result {
	n := f.calls.Add(1)
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return Result{Message: "cancelado"}
		}
	}
	if f.result != nil {
		return f.result(n)
	}
	return Result{OK: true, LatencyMS: 5, Message: "HTTP 200"}
}

type memRecorder struct {
	mu     sync.Mutex
	checks []Check
	states []State
	events []Event
	err    error
}

func (m *memRecorder) RecordCheck(_ context.Context, c Check, s State, ev *Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.checks = append(m.checks, c)
	m.states = append(m.states, s)
	if ev != nil {
		m.events = append(m.events, *ev)
	}
	return nil
}

func (m *memRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.checks)
}

func newTestScheduler(c Checker, r Recorder) *Scheduler {
	s := NewScheduler(c, r)
	s.unit = time.Millisecond // un "segundo" de intervalo dura un milisegundo
	return s
}

func testMonitor(id int64) Monitor {
	return Monitor{Config: Config{ID: id, Name: "m", Kind: KindTCP, Target: "x:1", IntervalS: 20, TimeoutS: 5, Retries: 2, SlowMS: 500}}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no ocurrió a tiempo: %s", what)
}

func startScheduler(t *testing.T, c Checker, r Recorder) (*Scheduler, context.CancelFunc) {
	t.Helper()
	s := newTestScheduler(c, r)
	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, nil)
	t.Cleanup(func() { cancel(); s.Wait() })
	return s, cancel
}

func TestSchedulerRunsRepeatedlyAndRecords(t *testing.T) {
	rec := &memRecorder{}
	s, _ := startScheduler(t, &fakeChecker{}, rec)
	s.Upsert(testMonitor(1))
	eventually(t, "tres chequeos", func() bool { return rec.count() >= 3 })
}

func TestSchedulerCarriesStateAndEmitsEventsOnce(t *testing.T) {
	rec := &memRecorder{}
	// Fallan los chequeos 1 a 4 y luego se recupera.
	fc := &fakeChecker{result: func(n int32) Result {
		if n <= 4 {
			return Result{Message: "HTTP 502"}
		}
		return Result{OK: true, LatencyMS: 5, Message: "HTTP 200"}
	}}
	s, _ := startScheduler(t, fc, rec)

	var got []Event
	var mu sync.Mutex
	s.OnEvent = func(_ Config, ev Event) { mu.Lock(); got = append(got, ev); mu.Unlock() }

	s.Upsert(testMonitor(1)) // Retries = 2
	eventually(t, "caída y recuperación", func() bool { mu.Lock(); defer mu.Unlock(); return len(got) >= 2 })

	mu.Lock()
	defer mu.Unlock()
	if got[0].Kind != EventDown || got[1].Kind != EventUp {
		t.Errorf("eventos = %+v, quería caída y luego recuperación (cada una una sola vez)", got)
	}
}

func TestSchedulerStartsFromPersistedState(t *testing.T) {
	rec := &memRecorder{}
	fc := &fakeChecker{result: func(int32) Result { return Result{Message: "HTTP 502"} }}
	s, _ := startScheduler(t, fc, rec)

	m := testMonitor(1)
	m.State = State{Status: StatusDown, FailStreak: 7, Since: time.Now().Add(-time.Hour)}
	s.Upsert(m)
	eventually(t, "dos chequeos", func() bool { return rec.count() >= 2 })

	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.events) != 0 {
		t.Errorf("eventos = %+v: tras un reinicio un monitor que ya estaba caído no repite el aviso", rec.events)
	}
	if rec.states[0].FailStreak != 8 {
		t.Errorf("racha = %d, quería 8 (continúa la anterior)", rec.states[0].FailStreak)
	}
}

func TestSchedulerRemoveStopsAndWaits(t *testing.T) {
	rec := &memRecorder{}
	fc := &fakeChecker{block: make(chan struct{})}
	s, _ := startScheduler(t, fc, rec)
	s.Upsert(testMonitor(1))
	eventually(t, "chequeo en curso", func() bool { return fc.calls.Load() == 1 })

	s.Remove(1) // cancela el chequeo bloqueado y espera al worker
	close(fc.block)
	time.Sleep(50 * time.Millisecond)

	if rec.count() != 0 {
		t.Errorf("se guardaron %d chequeos de un monitor eliminado", rec.count())
	}
	if n := fc.calls.Load(); n != 1 {
		t.Errorf("chequeos = %d, el worker debía haber terminado", n)
	}
}

func TestSchedulerUpsertReplacesTheWorker(t *testing.T) {
	rec := &memRecorder{}
	fc := &fakeChecker{block: make(chan struct{})}
	s, _ := startScheduler(t, fc, rec)

	s.Upsert(testMonitor(1))
	eventually(t, "primer chequeo en curso", func() bool { return fc.calls.Load() == 1 })
	s.Upsert(testMonitor(1)) // cancela el anterior (que devuelve "cancelado" sin guardarse) y lanza otro
	eventually(t, "chequeo del worker nuevo", func() bool { return fc.calls.Load() == 2 })

	if rec.count() != 0 {
		t.Errorf("el resultado del worker cancelado no debe guardarse (guardados: %d)", rec.count())
	}
	close(fc.block)
	eventually(t, "el worker nuevo guarda", func() bool { return rec.count() >= 1 })

	s.mu.Lock()
	n := len(s.workers)
	s.mu.Unlock()
	if n != 1 {
		t.Errorf("workers = %d, quería 1", n)
	}
}

func TestSchedulerPausedMonitorIsNotRun(t *testing.T) {
	fc := &fakeChecker{}
	s, _ := startScheduler(t, fc, &memRecorder{})
	m := testMonitor(1)
	m.Paused = true
	s.Upsert(m)
	time.Sleep(60 * time.Millisecond)
	if fc.calls.Load() != 0 {
		t.Errorf("chequeos = %d, un monitor pausado no corre", fc.calls.Load())
	}
}

func TestSchedulerStartLaunchesActiveMonitorsOnly(t *testing.T) {
	rec := &memRecorder{}
	fc := &fakeChecker{}
	s := newTestScheduler(fc, rec)
	ctx, cancel := context.WithCancel(context.Background())
	paused := testMonitor(2)
	paused.Paused = true
	s.Start(ctx, []Monitor{testMonitor(1), paused})
	eventually(t, "un chequeo", func() bool { return rec.count() >= 1 })
	cancel()
	s.Wait()

	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, c := range rec.checks {
		if c.MonitorID != 1 {
			t.Errorf("chequeo del monitor %d: solo debía correr el 1", c.MonitorID)
		}
	}
}

func TestSchedulerWaitReturnsAfterCancel(t *testing.T) {
	fc := &fakeChecker{block: make(chan struct{})}
	s := newTestScheduler(fc, &memRecorder{})
	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, []Monitor{testMonitor(1)})
	eventually(t, "chequeo en curso", func() bool { return fc.calls.Load() == 1 })

	cancel()
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait no volvió tras cancelar: el apagado se quedaría colgado")
	}
}

func TestSchedulerKeepsRunningWhenRecordingFails(t *testing.T) {
	rec := &memRecorder{err: errors.New("disco lleno")}
	fc := &fakeChecker{}
	s, _ := startScheduler(t, fc, rec)
	s.Upsert(testMonitor(1))
	eventually(t, "varios intentos pese al error", func() bool { return fc.calls.Load() >= 3 })
}

func TestSchedulerTestDoesNotRecord(t *testing.T) {
	rec := &memRecorder{}
	s, _ := startScheduler(t, &fakeChecker{}, rec)
	if res := s.Test(context.Background(), testMonitor(1).Config); !res.OK {
		t.Errorf("res = %+v", res)
	}
	if rec.count() != 0 {
		t.Error("Probar ahora no guarda nada")
	}
}
