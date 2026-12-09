package hostinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadDebian(t *testing.T) {
	root, proc := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(root, "etc", "hostname"), "home-server\n")
	writeFile(t, filepath.Join(root, "etc", "os-release"), `PRETTY_NAME="Debian GNU/Linux 12 (bookworm)"
NAME="Debian GNU/Linux"
VERSION_ID="12"
ID=debian
ID_LIKE=ubuntu
`)
	writeFile(t, filepath.Join(proc, "uptime"), "1987200.55 123.4\n")

	got := Read(root, proc)
	want := Info{Hostname: "home-server", OS: "Debian 12", UptimeSeconds: 1987200}
	if got != want {
		t.Errorf("Read = %+v, quería %+v", got, want)
	}
}

func TestReadOSWithoutVersionID(t *testing.T) {
	root, proc := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(root, "etc", "hostname"), "caja\n")
	writeFile(t, filepath.Join(root, "etc", "os-release"), "NAME=\"Arch Linux\"\nID=arch\n")

	if got := Read(root, proc).OS; got != "Arch" {
		t.Errorf("OS = %q, quería \"Arch\"", got)
	}
}

func TestReadMissingFilesFallsBack(t *testing.T) {
	want, err := os.Hostname()
	if err != nil {
		t.Skipf("os.Hostname no disponible: %v", err)
	}

	got := Read(t.TempDir(), t.TempDir())
	if got.Hostname != want {
		t.Errorf("Hostname = %q, quería %q (os.Hostname)", got.Hostname, want)
	}
	if got.OS != "" {
		t.Errorf("OS = %q, quería vacío", got.OS)
	}
	if got.UptimeSeconds != 0 {
		t.Errorf("UptimeSeconds = %d, quería 0", got.UptimeSeconds)
	}
}
