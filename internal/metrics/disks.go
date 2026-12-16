package metrics

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Disk es un sistema de archivos montado en el servidor. Used y Total van en bytes.
type Disk struct {
	Mount  string `json:"mount"`
	Device string `json:"device"`
	Used   int64  `json:"used"`
	Total  int64  `json:"total"`
}

// Sistemas de archivos que no son discos reales.
var virtualFS = map[string]bool{
	"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true, "tmpfs": true, "cgroup": true, "cgroup2": true,
	"overlay": true, "squashfs": true, "autofs": true, "mqueue": true, "debugfs": true, "tracefs": true,
	"securityfs": true, "pstore": true, "bpf": true, "configfs": true, "fusectl": true, "hugetlbfs": true,
	"binfmt_misc": true, "ramfs": true, "nsfs": true, "efivarfs": true, "fuse.portal": true, "fuse.gvfsd-fuse": true,
}

// Disks lista los discos montados en el servidor, uno por dispositivo. Lee los montajes de pid 1 (los del
// servidor, no los del contenedor) y consulta el tamaño de cada uno por su ruta bajo root.
func Disks(proc, root string) []Disk {
	f, err := os.Open(filepath.Join(proc, "1", "mounts"))
	if err != nil {
		f, err = os.Open(filepath.Join(proc, "mounts"))
		if err != nil {
			return nil
		}
	}
	defer f.Close()

	var out []Disk
	seen := map[string]bool{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		dev, mount, fstype := fields[0], unescapeMount(fields[1]), fields[2]
		if virtualFS[fstype] || !strings.HasPrefix(dev, "/") || seen[dev] {
			continue
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(filepath.Join(root, mount), &st); err != nil || st.Blocks == 0 {
			continue
		}
		seen[dev] = true
		bs := int64(st.Bsize)
		out = append(out, Disk{
			Mount:  mount,
			Device: strings.TrimPrefix(dev, "/dev/"),
			Used:   (int64(st.Blocks) - int64(st.Bfree)) * bs,
			Total:  int64(st.Blocks) * bs,
		})
	}
	return out
}

// unescapeMount deshace el escape octal de /proc/mounts (un espacio llega como \040).
func unescapeMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}
