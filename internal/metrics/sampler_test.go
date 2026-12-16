package metrics

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeCollector struct {
	host HostSample
	cs   []ContainerSample
	err  error
}

func (f *fakeCollector) Collect(context.Context) (HostSample, []ContainerSample, error) {
	return f.host, f.cs, f.err
}

type fakeRecorder struct {
	mu      sync.Mutex
	inserts int
	rollups int
}

func (f *fakeRecorder) InsertMetrics(context.Context, string, time.Time, HostSample, []ContainerSample) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inserts++
	return nil
}
func (f *fakeRecorder) RollupMetrics(context.Context, time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rollups++
	return nil
}

func TestSamplerStoresAndKeepsTheLatest(t *testing.T) {
	rec := &fakeRecorder{}
	s := NewSampler(&fakeCollector{host: HostSample{CPU: 12}, cs: []ContainerSample{{Name: "web"}}}, rec)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	s.now = clk.now

	if !s.Latest().At.IsZero() {
		t.Fatal("antes de muestrear no debería haber nada")
	}
	s.sample(t.Context())
	snap := s.Latest()
	if snap.Host.CPU != 12 || len(snap.Containers) != 1 || snap.DockerErr != "" || rec.inserts != 1 || rec.rollups != 1 {
		t.Fatalf("snap=%+v inserts=%d rollups=%d", snap, rec.inserts, rec.rollups)
	}
	// Dentro del mismo minuto no se vuelve a agregar.
	clk.t = clk.t.Add(10 * time.Second)
	s.sample(t.Context())
	if rec.inserts != 2 || rec.rollups != 1 {
		t.Errorf("inserts=%d rollups=%d", rec.inserts, rec.rollups)
	}
	clk.t = clk.t.Add(time.Minute)
	s.sample(t.Context())
	if rec.rollups != 2 {
		t.Errorf("rollups = %d, quería 2", rec.rollups)
	}
}

func TestSamplerReportsDockerErrorButStoresTheHost(t *testing.T) {
	rec := &fakeRecorder{}
	s := NewSampler(&fakeCollector{host: HostSample{CPU: 1}, err: &ContainerError{Err: errors.New("no hay socket")}}, rec)
	s.sample(t.Context())
	snap := s.Latest()
	if snap.DockerErr != "no hay socket" || snap.Host.CPU != 1 || rec.inserts != 1 {
		t.Errorf("snap=%+v inserts=%d", snap, rec.inserts)
	}
}

func TestSamplerSkipsTheTickWhenTheHostCannotBeRead(t *testing.T) {
	rec := &fakeRecorder{}
	s := NewSampler(&fakeCollector{err: errors.New("sin /proc/stat")}, rec)
	s.sample(t.Context())
	if rec.inserts != 0 || !s.Latest().At.IsZero() {
		t.Errorf("no debería guardar nada: inserts=%d", rec.inserts)
	}
}

func TestSamplerRunStopsOnCancel(t *testing.T) {
	rec := &fakeRecorder{}
	s := NewSampler(&fakeCollector{}, rec)
	s.interval = time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run no terminó al cancelar")
	}
	if rec.inserts < 2 {
		t.Errorf("inserts = %d", rec.inserts)
	}
}
