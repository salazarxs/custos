// Package metrics muestrea el servidor y sus contenedores leyendo /proc y cgroups v2 directamente,
// sin la API de stats de Docker (que es cara cada 10 s).
package metrics

import (
	"context"
	"math"
	"time"
)

// LocalHost es el host_id del servidor donde corre Custos. Un agente remoto usaría otro.
const LocalHost = "local"

// Interval es cada cuánto se muestrea.
const Interval = 10 * time.Second

// HostSample es una lectura del servidor. CPU es el % de todos los núcleos (0–100); las tasas van en bytes por segundo.
type HostSample struct {
	CPU       float64
	MemUsed   int64
	MemTotal  int64
	Load1     float64
	Load5     float64
	Load15    float64
	TempC     float64 // NaN si no hay sensor
	NetRx     float64
	NetTx     float64
	DiskRead  float64
	DiskWrite float64
}

// NoNetwork marca que un contenedor comparte la red del servidor: su tráfico sería el del host.
const NoNetwork = -1

// ContainerSample es una lectura de un contenedor. CPU es el % de todos los núcleos del servidor.
type ContainerSample struct {
	Name     string
	Image    string
	State    string  // running, restarting, exited...
	CPU      float64 // 0 si no está en ejecución
	Mem      int64
	MemLimit int64 // 0 = sin límite
	NetRx    float64
	NetTx    float64
	Restarts int
}

// Collector lee las métricas de un servidor. Hoy solo existe el local.
// Si Docker no responde, devuelve la muestra del host, ninguna de contenedores y un ContainerError.
type Collector interface {
	Collect(ctx context.Context) (HostSample, []ContainerSample, error)
}

// ContainerError indica que no se pudieron leer los contenedores. El host sí se leyó.
type ContainerError struct{ Err error }

func (e *ContainerError) Error() string { return e.Err.Error() }
func (e *ContainerError) Unwrap() error { return e.Err }

// NoTemp es el valor de TempC cuando no hay sensor.
var NoTemp = math.NaN()
