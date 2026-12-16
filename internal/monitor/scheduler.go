package monitor

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"
)

// Recorder guarda los resultados. Lo implementa el store.
type Recorder interface {
	RecordCheck(ctx context.Context, c Check, s State, ev *Event) error
}

// Checker ejecuta un chequeo. Lo implementa Runner.
type Checker interface {
	Run(ctx context.Context, cfg Config) Result
}

// maxStartJitter reparte los primeros chequeos tras arrancar, para no lanzar todos a la vez.
const maxStartJitter = 30 * time.Second

// Scheduler corre una goroutine por monitor activo.
type Scheduler struct {
	checker Checker
	rec     Recorder
	now     func() time.Time

	// OnEvent se llama tras guardar un cambio de estado (el hito de alertas se engancha aquí).
	// Se asigna antes de Start y se invoca desde la goroutine del monitor.
	OnEvent func(Config, Event)

	breaker atomic.Pointer[Breaker] // nil = desactivado

	unit time.Duration // cuánto dura un "segundo" de intervalo; solo cambia en los tests

	mu      sync.Mutex // serializa Upsert, Remove y Start
	ctx     context.Context
	workers map[int64]*worker
	wg      sync.WaitGroup
}

type worker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// NewScheduler crea un scheduler sin monitores. Hay que llamar a Start.
func NewScheduler(c Checker, rec Recorder) *Scheduler {
	return &Scheduler{checker: c, rec: rec, now: time.Now, unit: time.Second, workers: map[int64]*worker{}}
}

// SetBreaker cambia la regla del circuit breaker; cada monitor la aplica desde su próximo chequeo.
func (s *Scheduler) SetBreaker(b Breaker) { s.breaker.Store(&b) }

// Start lanza los monitores dados (los pausados se ignoran). Los workers terminan cuando ctx se cancela;
// Wait espera a que lo hagan.
func (s *Scheduler) Start(ctx context.Context, monitors []Monitor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ctx = ctx
	for _, m := range monitors {
		if m.Paused {
			continue
		}
		interval := time.Duration(m.IntervalS) * s.unit
		s.spawn(m, rand.N(max(min(interval, maxStartJitter), 1)))
	}
}

// Wait bloquea hasta que terminan todos los workers. Se llama después de cancelar el contexto de Start.
func (s *Scheduler) Wait() { s.wg.Wait() }

// Upsert (re)lanza el monitor y hace su primer chequeo enseguida. Si había un worker, lo cancela y espera
// a que termine, así nunca hay dos escribiendo resultados del mismo monitor.
func (s *Scheduler) Upsert(m Monitor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop(m.ID)
	if s.ctx == nil || s.ctx.Err() != nil || m.Paused {
		return
	}
	s.spawn(m, 0)
}

// Remove detiene el monitor y espera a que su worker termine. Tras volver no se escribirá nada más suyo.
func (s *Scheduler) Remove(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop(id)
}

// Test ejecuta un chequeo ahora, sin guardarlo ni tocar el estado del monitor.
func (s *Scheduler) Test(ctx context.Context, cfg Config) Result {
	return s.checker.Run(ctx, cfg)
}

func (s *Scheduler) stop(id int64) {
	if w, ok := s.workers[id]; ok {
		w.cancel()
		<-w.done
		delete(s.workers, id)
	}
}

func (s *Scheduler) spawn(m Monitor, delay time.Duration) {
	if s.ctx == nil {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	w := &worker{cancel: cancel, done: make(chan struct{})}
	s.workers[m.ID] = w
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer close(w.done)
		s.loop(ctx, m, delay)
	}()
}

func (s *Scheduler) loop(ctx context.Context, m Monitor, delay time.Duration) {
	interval := time.Duration(m.IntervalS) * s.unit
	state := m.State

	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		began := time.Now()
		res := s.checker.Run(ctx, m.Config)
		if ctx.Err() != nil {
			return // se canceló a mitad: el resultado no vale
		}

		var b Breaker
		if p := s.breaker.Load(); p != nil {
			b = *p
		}
		next, check, ev := Evaluate(state, res, m.Config, b, s.now())
		if err := s.rec.RecordCheck(ctx, check, next, ev); err != nil {
			if ctx.Err() != nil {
				return
			}
			// El estado en memoria no avanza, así el evento pendiente se reintenta en el próximo chequeo.
			slog.Error("no se pudo guardar el chequeo", "monitor", m.Name, "error", err)
		} else {
			state = next
			if ev != nil && s.OnEvent != nil {
				s.OnEvent(m.Config, *ev)
			}
		}
		timer.Reset(max(interval-time.Since(began), 0))
	}
}
