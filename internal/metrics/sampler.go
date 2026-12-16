package metrics

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Recorder es lo que el muestreador necesita de la base de datos.
type Recorder interface {
	InsertMetrics(ctx context.Context, hostID string, at time.Time, h HostSample, cs []ContainerSample) error
	RollupMetrics(ctx context.Context, now time.Time) error
}

// Snapshot es la última muestra tomada. DockerErr no está vacío si no se pudieron leer los contenedores.
type Snapshot struct {
	At         time.Time
	Host       HostSample
	Containers []ContainerSample
	DockerErr  string
}

// Sampler toma una muestra cada Interval, la guarda en lotes y agrega cada minuto.
type Sampler struct {
	collector Collector
	rec       Recorder
	interval  time.Duration
	now       func() time.Time

	mu     sync.RWMutex
	latest Snapshot

	failing    bool  // el último intento falló: evita repetir el mismo aviso cada 10 s
	dockerDown bool  // ídem para Docker
	lastMinute int64 // último minuto para el que se corrió el agregado
}

func NewSampler(c Collector, rec Recorder) *Sampler {
	return &Sampler{collector: c, rec: rec, interval: Interval, now: time.Now}
}

// Latest devuelve la última muestra; el valor cero (At vacío) significa que aún no hay ninguna.
func (s *Sampler) Latest() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.latest
}

// Run muestrea hasta que ctx se cancela.
func (s *Sampler) Run(ctx context.Context) {
	s.sample(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sample(ctx)
		}
	}
}

func (s *Sampler) sample(ctx context.Context) {
	host, containers, err := s.collector.Collect(ctx)
	snap := Snapshot{At: s.now(), Host: host, Containers: containers}

	var ce *ContainerError
	switch {
	case errors.As(err, &ce):
		snap.DockerErr = ce.Error()
		if !s.dockerDown {
			slog.Warn("métricas: no se pudieron leer los contenedores", "error", err)
		}
		s.dockerDown = true
	case err != nil:
		if ctx.Err() == nil && !s.failing {
			slog.Error("métricas: no se pudo muestrear el servidor", "error", err)
		}
		s.failing = true
		return
	default:
		s.dockerDown = false
	}
	s.failing = false

	if err := s.rec.InsertMetrics(ctx, LocalHost, snap.At, host, containers); err != nil {
		if ctx.Err() == nil {
			slog.Error("métricas: no se pudo guardar la muestra", "error", err)
		}
		return
	}
	s.mu.Lock()
	s.latest = snap
	s.mu.Unlock()

	if minute := snap.At.Unix() / 60; minute != s.lastMinute {
		s.lastMinute = minute
		if err := s.rec.RollupMetrics(ctx, snap.At); err != nil && ctx.Err() == nil {
			slog.Error("métricas: no se pudieron agregar las muestras", "error", err)
		}
	}
}
