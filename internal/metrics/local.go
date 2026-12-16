package metrics

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"custos/internal/docker"
)

// DockerAPI es lo que el colector necesita de Docker.
type DockerAPI interface {
	ListAll(ctx context.Context) ([]docker.Summary, error)
	Inspect(ctx context.Context, name string) (docker.Container, error)
}

const inspectTTL = time.Minute // cada cuánto se repite Inspect aunque el estado no cambie

// Local lee el servidor donde corre Custos. Dentro de un contenedor, root y proc apuntan al host montado.
// No es seguro para uso concurrente: lo llama un solo muestreador.
type Local struct {
	proc, root string
	docker     DockerAPI
	now        func() time.Time
	primeWait  time.Duration
	info       Info
	threads    int

	primed   bool
	prevAt   time.Time
	prevHost hostCounters
	ctrs     map[string]*ctrState // por ID de contenedor
}

// ctrState es lo que se recuerda de un contenedor entre muestras.
type ctrState struct {
	inspect   docker.Container
	status    string // estado de la lista cuando se hizo el Inspect
	fetchedAt time.Time

	prevAt  time.Time
	prevCPU uint64 // usage_usec
	prevRx  uint64
	prevTx  uint64
}

// NewLocal crea el colector. proc es la carpeta /proc del servidor y root su raíz (de ahí se lee /sys).
func NewLocal(proc, root string, dk DockerAPI) *Local {
	l := &Local{proc: proc, root: root, docker: dk, now: time.Now, primeWait: time.Second, ctrs: map[string]*ctrState{}}
	l.info = readInfo(proc)
	l.threads = l.info.Threads
	if l.threads == 0 {
		l.threads = runtime.NumCPU()
	}
	return l
}

// Info devuelve el hardware del servidor.
func (l *Local) Info() Info { return l.info }

// Collect toma una muestra. La primera vez lee dos veces con un segundo de por medio, para que las tasas
// (CPU, red, disco) tengan un intervalo contra el cual medirse y no se guarde un cero falso.
func (l *Local) Collect(ctx context.Context) (HostSample, []ContainerSample, error) {
	if !l.primed {
		var ce *ContainerError
		if _, _, err := l.collect(ctx); err != nil && !errors.As(err, &ce) {
			return HostSample{}, nil, err
		}
		select {
		case <-time.After(l.primeWait):
		case <-ctx.Done():
			return HostSample{}, nil, ctx.Err()
		}
		l.primed = true
	}
	return l.collect(ctx)
}

func (l *Local) collect(ctx context.Context) (HostSample, []ContainerSample, error) {
	now := l.now()
	host, cur, err := l.readHost()
	if err != nil {
		return HostSample{}, nil, err
	}
	dt := now.Sub(l.prevAt).Seconds()
	if l.prevAt.IsZero() {
		dt = 0
	}
	if d := cur.cpuTotal - l.prevHost.cpuTotal; dt > 0 && cur.cpuTotal > l.prevHost.cpuTotal {
		host.CPU = 100 * float64(d-(cur.cpuIdle-l.prevHost.cpuIdle)) / float64(d)
	}
	host.NetRx = rate(cur.netRx, l.prevHost.netRx, dt)
	host.NetTx = rate(cur.netTx, l.prevHost.netTx, dt)
	host.DiskRead = rate(cur.diskR, l.prevHost.diskR, dt)
	host.DiskWrite = rate(cur.diskW, l.prevHost.diskW, dt)
	l.prevAt, l.prevHost = now, cur

	containers, err := l.collectContainers(ctx, now)
	if err != nil {
		return host, nil, &ContainerError{Err: err}
	}
	return host, containers, nil
}

// rate es la tasa por segundo entre dos lecturas de un contador. Un contador que baja (reinicio) da 0.
func rate(cur, prev uint64, dt float64) float64 {
	if dt <= 0 || cur < prev {
		return 0
	}
	return float64(cur-prev) / dt
}

func (l *Local) collectContainers(ctx context.Context, now time.Time) ([]ContainerSample, error) {
	list, err := l.docker.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(list))
	out := make([]ContainerSample, 0, len(list))
	for _, sm := range list {
		seen[sm.ID] = true
		st := l.ctrs[sm.ID]
		if st == nil {
			st = &ctrState{}
			l.ctrs[sm.ID] = st
		}
		if st.fetchedAt.IsZero() || st.status != sm.State || now.Sub(st.fetchedAt) >= inspectTTL {
			if c, err := l.docker.Inspect(ctx, sm.ID); err == nil {
				st.inspect, st.status, st.fetchedAt = c, sm.State, now
			} else if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// Si Inspect falla (el contenedor se borró entre la lista y ahora) se sigue con lo que había.
		}
		s := ContainerSample{Name: sm.Name, Image: sm.Image, State: sm.State, Restarts: st.inspect.RestartCount}
		if sm.State == "running" && st.inspect.Pid > 0 {
			l.readContainer(st, &s, now)
		}
		out = append(out, s)
	}
	for id := range l.ctrs {
		if !seen[id] {
			delete(l.ctrs, id)
		}
	}
	return out, nil
}

// readContainer completa CPU, memoria y red de un contenedor en ejecución desde su cgroup y su /proc/<pid>.
func (l *Local) readContainer(st *ctrState, s *ContainerSample, now time.Time) {
	dir := l.cgroupDir(st.inspect)
	usec, ok := readCPUUsage(filepath.Join(dir, "cpu.stat"))
	if dir == "" || !ok {
		st.fetchedAt = time.Time{} // el PID pudo cambiar: se vuelve a inspeccionar en la próxima muestra
		return
	}
	dt := now.Sub(st.prevAt).Seconds()
	if st.prevAt.IsZero() {
		dt = 0
	}
	if dt > 0 && usec >= st.prevCPU {
		s.CPU = math.Min(100, float64(usec-st.prevCPU)/(dt*1e6*float64(l.threads))*100)
	}
	st.prevCPU = usec
	s.Mem, s.MemLimit = readMemory(dir)

	s.NetRx, s.NetTx = NoNetwork, NoNetwork
	if st.inspect.NetworkMode != "host" {
		pid := strconv.Itoa(st.inspect.Pid)
		// Leer /proc/<pid>/net exige permiso sobre el proceso: sin él (usuario sin privilegios) la red queda en "—".
		if rx, tx, err := readNetDevErr(filepath.Join(l.proc, pid, "net", "dev"), func(n string) bool { return n != "lo" }); err == nil {
			if dt > 0 {
				s.NetRx, s.NetTx = rate(rx, st.prevRx, dt), rate(tx, st.prevTx, dt)
			} else {
				s.NetRx, s.NetTx = 0, 0
			}
			st.prevRx, st.prevTx = rx, tx
		}
	}
	st.prevAt = now
}

// cgroupDir devuelve la carpeta cgroup v2 del contenedor, o "" si no la encuentra. Primero mira el cgroup
// del proceso (vale con systemd y con cgroupfs); si Custos corre en un contenedor con su propio espacio de
// cgroups, esa ruta sale relativa y no existe en /sys/fs/cgroup, así que se prueban las rutas habituales.
func (l *Local) cgroupDir(c docker.Container) string {
	base := filepath.Join(l.root, "sys", "fs", "cgroup")
	var candidates []string
	if b, err := os.ReadFile(filepath.Join(l.proc, strconv.Itoa(c.Pid), "cgroup")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if rest, ok := strings.CutPrefix(line, "0::"); ok {
				candidates = append(candidates, filepath.Clean("/"+rest))
			}
		}
	}
	candidates = append(candidates,
		"/system.slice/docker-"+c.ID+".scope",
		"/docker/"+c.ID,
		"/machine.slice/libpod-"+c.ID+".scope",
	)
	for _, rel := range candidates {
		dir := filepath.Join(base, rel)
		if _, err := os.Stat(filepath.Join(dir, "cpu.stat")); err == nil {
			return dir
		}
	}
	return ""
}

func readCPUUsage(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "usage_usec "); ok {
			n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// readMemory devuelve la memoria en uso (sin la caché de archivos inactiva, como hace docker stats) y el límite (0 = sin límite).
func readMemory(dir string) (used, limit int64) {
	if b, err := os.ReadFile(filepath.Join(dir, "memory.current")); err == nil {
		used, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.stat")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "inactive_file "); ok {
				inactive, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
				used = max(0, used-inactive)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.max")); err == nil {
		limit, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64) // "max" no es un número: queda en 0
	}
	return used, limit
}
