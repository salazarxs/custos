// Package hostinfo lee del sistema de archivos el nombre, la distribución y el uptime del servidor.
// Dentro de un contenedor el host se ve montado bajo HOST_ROOT y HOST_PROC.
package hostinfo

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Info describe el servidor. Un valor vacío o 0 significa "desconocido".
type Info struct {
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	UptimeSeconds int64  `json:"uptime_seconds"`
}

// Read nunca falla: lo que no se pueda leer queda vacío o en 0.
// root es la raíz del sistema de archivos del host y proc su carpeta /proc.
func Read(root, proc string) Info {
	return Info{
		Hostname:      readHostname(root),
		OS:            readOS(root),
		UptimeSeconds: readUptime(proc),
	}
}

func readHostname(root string) string {
	if b, err := os.ReadFile(filepath.Join(root, "etc", "hostname")); err == nil {
		if name := strings.TrimSpace(string(b)); name != "" {
			return name
		}
	}
	name, _ := os.Hostname()
	return name
}

// readOS compone "Debian 12" con ID (en mayúscula inicial) y VERSION_ID de /etc/os-release.
func readOS(root string) string {
	f, err := os.Open(filepath.Join(root, "etc", "os-release"))
	if err != nil {
		return ""
	}
	defer f.Close()

	var id, version string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "=")
		if !ok {
			continue
		}
		value = strings.Trim(value, `"'`)
		switch key {
		case "ID":
			id = value
		case "VERSION_ID":
			version = value
		}
	}
	if id == "" {
		return ""
	}
	name := strings.ToUpper(id[:1]) + id[1:]
	if version != "" {
		name += " " + version
	}
	return name
}

func readUptime(proc string) int64 {
	b, err := os.ReadFile(filepath.Join(proc, "uptime"))
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || seconds < 0 {
		return 0
	}
	return int64(seconds)
}
