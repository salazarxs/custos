package metrics

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// hostCounters son los contadores acumulados de /proc de los que salen las tasas.
type hostCounters struct {
	cpuTotal, cpuIdle uint64
	netRx, netTx      uint64
	diskR, diskW      uint64
}

// readHost lee lo instantáneo del host (memoria, carga, temperatura) y devuelve los contadores acumulados.
// Lo que no se pueda leer queda en cero; solo /proc/stat y /proc/meminfo son obligatorios.
func (l *Local) readHost() (HostSample, hostCounters, error) {
	var s HostSample
	var c hostCounters

	total, idle, err := readCPUStat(filepath.Join(l.proc, "stat"))
	if err != nil {
		return s, c, err
	}
	c.cpuTotal, c.cpuIdle = total, idle

	s.MemTotal, s.MemUsed, err = readMeminfo(filepath.Join(l.proc, "meminfo"))
	if err != nil {
		return s, c, err
	}

	s.Load1, s.Load5, s.Load15 = readLoadavg(filepath.Join(l.proc, "loadavg"))
	c.netRx, c.netTx = readNetDev(filepath.Join(l.proc, "net", "dev"), isHostInterface)
	c.diskR, c.diskW = readDiskstats(filepath.Join(l.proc, "diskstats"), l.root)
	s.TempC = readTemp(l.root)
	return s, c, nil
}

// readCPUStat devuelve el tiempo total y el ocioso (idle + iowait) de la primera línea de /proc/stat.
func readCPUStat(path string) (total, idle uint64, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	line, _, _ := strings.Cut(string(b), "\n")
	fields := strings.Fields(line)
	if len(fields) < 6 || fields[0] != "cpu" {
		return 0, 0, fmt.Errorf("%s: formato inesperado", path)
	}
	// user nice system idle iowait irq softirq steal (guest ya está dentro de user y nice)
	for i := 1; i < len(fields) && i <= 8; i++ {
		v, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("%s: %w", path, err)
		}
		total += v
		if i == 4 || i == 5 {
			idle += v
		}
	}
	return total, idle, nil
}

// readMeminfo devuelve el total y lo usado (total − disponible) en bytes.
func readMeminfo(path string) (total, used int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	var avail int64 = -1
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		key, rest, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		switch key {
		case "MemTotal":
			total = kB(rest)
		case "MemAvailable":
			avail = kB(rest)
		}
	}
	if total == 0 || avail < 0 {
		return 0, 0, fmt.Errorf("%s: faltan MemTotal o MemAvailable", path)
	}
	return total, total - avail, nil
}

func kB(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "kB")), 10, 64)
	return n * 1024
}

func readLoadavg(path string) (l1, l5, l15 float64) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return 0, 0, 0
	}
	l1, _ = strconv.ParseFloat(f[0], 64)
	l5, _ = strconv.ParseFloat(f[1], 64)
	l15, _ = strconv.ParseFloat(f[2], 64)
	return l1, l5, l15
}

// isHostInterface deja fuera loopback y las interfaces virtuales de Docker, que duplicarían el tráfico.
func isHostInterface(name string) bool {
	return name != "lo" && !strings.HasPrefix(name, "veth") && !strings.HasPrefix(name, "docker") && !strings.HasPrefix(name, "br-")
}

// readNetDev suma bytes recibidos y enviados de las interfaces que acepta keep. Si no se puede leer devuelve ceros.
func readNetDev(path string, keep func(string) bool) (rx, tx uint64) {
	rx, tx, _ = readNetDevErr(path, keep)
	return rx, tx
}

func readNetDevErr(path string, keep func(string) bool) (rx, tx uint64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		name, rest, ok := strings.Cut(scanner.Text(), ":")
		if !ok || !keep(strings.TrimSpace(name)) {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(f[0], 10, 64)
		t, _ := strconv.ParseUint(f[8], 10, 64)
		rx += r
		tx += t
	}
	return rx, tx, scanner.Err()
}

// readDiskstats suma los bytes leídos y escritos de los discos físicos: los que tienen /sys/block/<dev>/device
// (así se excluyen loop, ram, dm y las particiones, que ya cuentan en su disco).
func readDiskstats(path, root string) (read, written uint64) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		f := strings.Fields(scanner.Text())
		if len(f) < 10 {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "sys", "block", f[2], "device")); err != nil {
			continue
		}
		r, _ := strconv.ParseUint(f[5], 10, 64)
		w, _ := strconv.ParseUint(f[9], 10, 64)
		read += r * 512
		written += w * 512
	}
	return read, written
}

// Sensores que miden la temperatura del procesador, por orden de preferencia.
var cpuSensors = []string{"k10temp", "zenpower", "coretemp", "cpu_thermal", "cpu-thermal"}

// readTemp devuelve la temperatura del procesador en °C, o NaN si no hay sensor legible.
func readTemp(root string) float64 {
	hwmons, _ := filepath.Glob(filepath.Join(root, "sys", "class", "hwmon", "hwmon*"))
	for _, want := range cpuSensors {
		for _, dir := range hwmons {
			name, err := os.ReadFile(filepath.Join(dir, "name"))
			if err != nil || strings.TrimSpace(string(name)) != want {
				continue
			}
			if t, ok := readMilliCelsius(filepath.Join(dir, "temp1_input")); ok {
				return t
			}
		}
	}
	if t, ok := readMilliCelsius(filepath.Join(root, "sys", "class", "thermal", "thermal_zone0", "temp")); ok {
		return t
	}
	return NoTemp
}

func readMilliCelsius(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil {
		return 0, false
	}
	return n / 1000, true
}

// Info describe el hardware para el subtítulo de la pantalla.
type Info struct {
	CPUModel string `json:"cpu_model"`
	Threads  int    `json:"threads"`
	MemTotal int64  `json:"mem_total"`
	NetIface string `json:"net_iface"` // interfaz de la ruta por defecto; vacía si no se sabe
}

var modelNoise = regexp.MustCompile(`\(R\)|\(TM\)|\bCPU\b|\bProcessor\b|@ .*$|\b\d+-Core\b|with .*$|^(AMD|Intel) `)

// cleanModel acorta "AMD Ryzen 5 5600G with Radeon Graphics" a "Ryzen 5 5600G".
func cleanModel(s string) string {
	return strings.Join(strings.Fields(modelNoise.ReplaceAllString(s, "")), " ")
}

// readInfo lee el modelo y los hilos de /proc/cpuinfo y la memoria de /proc/meminfo.
func readInfo(proc string) Info {
	var info Info
	if f, err := os.Open(filepath.Join(proc, "cpuinfo")); err == nil {
		defer f.Close()
		var model, board string
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			key, value, ok := strings.Cut(scanner.Text(), ":")
			if !ok {
				continue
			}
			value = strings.TrimSpace(value)
			switch strings.TrimSpace(key) {
			case "processor":
				info.Threads++
			case "model name":
				if model == "" {
					model = value
				}
			case "Model", "Hardware": // ARM: x86 no los trae
				if board == "" {
					board = value
				}
			}
		}
		if model == "" {
			model = board
		}
		info.CPUModel = cleanModel(model)
	}
	if total, _, err := readMeminfo(filepath.Join(proc, "meminfo")); err == nil {
		info.MemTotal = total
	}
	info.NetIface = defaultIface(filepath.Join(proc, "net", "route"))
	return info
}

// defaultIface devuelve la interfaz de la primera ruta IPv4 por defecto de /proc/net/route.
func defaultIface(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[1] == "00000000" {
			return f[0]
		}
	}
	return ""
}
