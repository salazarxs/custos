package api

import (
	"context"
	"math"
	"net/http"
	"sort"
	"time"

	"custos/internal/metrics"
	"custos/internal/store"
)

// MetricsStore es lo que los handlers de métricas necesitan de la base de datos.
type MetricsStore interface {
	HostSeries(ctx context.Context, hostID string, r store.Range, now time.Time) ([]store.HostPoint, error)
	HostStats(ctx context.Context, hostID string, now time.Time) (store.HostStats, error)
	ContainerSeries(ctx context.Context, hostID, name string, r store.Range, now time.Time) ([]store.ContainerPoint, error)
	RestartsSince(ctx context.Context, hostID string, since time.Time) (map[string]int, error)
}

// MetricsLatest da la última muestra tomada, sin ir a la base de datos.
type MetricsLatest interface {
	Latest() metrics.Snapshot
}

// restartWindow es el periodo de "reinicios recientes" de la tabla de contenedores.
const restartWindow = 10 * time.Minute

// finite devuelve nil para NaN o infinito, que JSON no admite.
func finite(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

type currentView struct {
	At        time.Time `json:"at"`
	CPU       float64   `json:"cpu"`
	MemUsed   int64     `json:"mem_used"`
	MemTotal  int64     `json:"mem_total"`
	Load1     float64   `json:"load1"`
	Load5     float64   `json:"load5"`
	Load15    float64   `json:"load15"`
	Temp      *float64  `json:"temp"`
	NetRx     float64   `json:"net_rx"`
	NetTx     float64   `json:"net_tx"`
	DiskRead  float64   `json:"disk_read"`
	DiskWrite float64   `json:"disk_write"`
}

type hostSeriesView struct {
	StepS     int       `json:"step_s"`
	T         []int64   `json:"t"`
	CPU       []float64 `json:"cpu"`
	Mem       []int64   `json:"mem"`
	NetRx     []float64 `json:"net_rx"`
	NetTx     []float64 `json:"net_tx"`
	DiskRead  []float64 `json:"disk_read"`
	DiskWrite []float64 `json:"disk_write"`
}

type hostMetricsView struct {
	Info struct {
		CPUModel string `json:"cpu_model"`
		Threads  int    `json:"threads"`
		MemTotal int64  `json:"mem_total"`
		Interval int    `json:"interval_s"`
		NetIface string `json:"net_iface"`
	} `json:"info"`
	Current *currentView `json:"current"`
	Stats   struct {
		CPUAvg24h  *float64 `json:"cpu_avg_24h"`
		TempMax24h *float64 `json:"temp_max_24h"`
	} `json:"stats"`
	Series hostSeriesView `json:"series"`
}

func (s *server) hostMetrics(w http.ResponseWriter, r *http.Request) {
	rng, ok := store.ParseRange(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_range", "Rango no válido: usa 1h, 24h, 7d o 30d")
		return
	}
	now := time.Now()
	pts, err := s.Metrics.HostSeries(r.Context(), metrics.LocalHost, rng, now)
	if err != nil {
		serverError(w, r, err)
		return
	}
	stats, err := s.Metrics.HostStats(r.Context(), metrics.LocalHost, now)
	if err != nil {
		serverError(w, r, err)
		return
	}

	var v hostMetricsView
	v.Info.CPUModel, v.Info.Threads, v.Info.MemTotal, v.Info.Interval = s.Hardware.CPUModel, s.Hardware.Threads, s.Hardware.MemTotal, int(metrics.Interval/time.Second)
	v.Info.NetIface = s.Hardware.NetIface
	v.Stats.CPUAvg24h, v.Stats.TempMax24h = stats.CPUAvg24h, stats.TempMax24h
	if snap := s.Sampler.Latest(); !snap.At.IsZero() {
		h := snap.Host
		v.Current = &currentView{At: snap.At, CPU: h.CPU, MemUsed: h.MemUsed, MemTotal: h.MemTotal, Load1: h.Load1, Load5: h.Load5, Load15: h.Load15,
			Temp: finite(h.TempC), NetRx: h.NetRx, NetTx: h.NetTx, DiskRead: h.DiskRead, DiskWrite: h.DiskWrite}
	}
	ser := hostSeriesView{StepS: rng.Step(), T: []int64{}, CPU: []float64{}, Mem: []int64{}, NetRx: []float64{}, NetTx: []float64{}, DiskRead: []float64{}, DiskWrite: []float64{}}
	for _, p := range pts {
		ser.T = append(ser.T, p.T)
		ser.CPU = append(ser.CPU, p.CPU)
		ser.Mem = append(ser.Mem, p.MemUsed)
		ser.NetRx = append(ser.NetRx, p.NetRx)
		ser.NetTx = append(ser.NetTx, p.NetTx)
		ser.DiskRead = append(ser.DiskRead, p.DiskRead)
		ser.DiskWrite = append(ser.DiskWrite, p.DiskWrite)
	}
	v.Series = ser
	writeJSON(w, http.StatusOK, v)
}

type containerView struct {
	Name           string   `json:"name"`
	Image          string   `json:"image"`
	State          string   `json:"state"`
	CPU            float64  `json:"cpu"`
	Mem            int64    `json:"mem"`
	MemLimit       int64    `json:"mem_limit"`
	NetRx          *float64 `json:"net_rx"`
	NetTx          *float64 `json:"net_tx"`
	Restarts       int      `json:"restarts"`
	RestartsRecent int      `json:"restarts_recent"`
}

type containersView struct {
	DockerError string          `json:"docker_error,omitempty"`
	Containers  []containerView `json:"containers"`
}

func (s *server) containerMetrics(w http.ResponseWriter, r *http.Request) {
	snap := s.Sampler.Latest()
	out := containersView{DockerError: snap.DockerErr, Containers: []containerView{}}
	if len(snap.Containers) > 0 {
		recent, err := s.Metrics.RestartsSince(r.Context(), metrics.LocalHost, time.Now().Add(-restartWindow))
		if err != nil {
			serverError(w, r, err)
			return
		}
		for _, c := range snap.Containers {
			v := containerView{Name: c.Name, Image: c.Image, State: c.State, CPU: c.CPU, Mem: c.Mem, MemLimit: c.MemLimit, Restarts: c.Restarts, RestartsRecent: recent[c.Name]}
			if c.NetRx != metrics.NoNetwork && c.NetTx != metrics.NoNetwork {
				v.NetRx, v.NetTx = finite(c.NetRx), finite(c.NetTx)
			}
			out.Containers = append(out.Containers, v)
		}
		sort.SliceStable(out.Containers, func(i, j int) bool {
			a, b := out.Containers[i], out.Containers[j]
			if a.CPU != b.CPU {
				return a.CPU > b.CPU
			}
			return a.Name < b.Name
		})
	}
	writeJSON(w, http.StatusOK, out)
}

type seriesView struct {
	StepS int       `json:"step_s"`
	T     []int64   `json:"t"`
	V     []float64 `json:"v"`
}

type containerHistoryView struct {
	Mem      seriesView `json:"mem"` // 7 d, en bytes
	CPU      seriesView `json:"cpu"` // 24 h, % del servidor
	MemLimit int64      `json:"mem_limit"`
	// Reinicios vistos en los 7 d y el momento (segundos Unix) del último.
	Restarts7d  int    `json:"restarts_7d"`
	LastRestart *int64 `json:"last_restart"`
}

func (s *server) containerHistory(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || len(name) > 255 {
		writeError(w, http.StatusNotFound, "not_found", "No encontrado")
		return
	}
	now := time.Now()
	mem, err := s.Metrics.ContainerSeries(r.Context(), metrics.LocalHost, name, store.Range7d, now)
	if err != nil {
		serverError(w, r, err)
		return
	}
	cpu, err := s.Metrics.ContainerSeries(r.Context(), metrics.LocalHost, name, store.Range24h, now)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if len(mem) == 0 && len(cpu) == 0 {
		writeError(w, http.StatusNotFound, "no_container_metrics", "No hay métricas de ese contenedor")
		return
	}
	v := containerHistoryView{
		Mem: seriesView{StepS: store.Range7d.Step(), T: []int64{}, V: []float64{}},
		CPU: seriesView{StepS: store.Range24h.Step(), T: []int64{}, V: []float64{}},
	}
	for i, p := range mem {
		// Solo subidas: el contador vuelve a cero cuando se recrea el contenedor.
		if i > 0 && p.Restarts > mem[i-1].Restarts {
			v.Restarts7d += p.Restarts - mem[i-1].Restarts
			v.LastRestart = &mem[i].T
		}
		v.Mem.T, v.Mem.V, v.MemLimit = append(v.Mem.T, p.T), append(v.Mem.V, float64(p.Mem)), p.MemLimit
	}
	for _, p := range cpu {
		v.CPU.T, v.CPU.V = append(v.CPU.T, p.T), append(v.CPU.V, p.CPU)
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *server) diskMetrics(w http.ResponseWriter, r *http.Request) {
	disks := s.Disks()
	if disks == nil {
		disks = []metrics.Disk{}
	}
	writeJSON(w, http.StatusOK, disks)
}
