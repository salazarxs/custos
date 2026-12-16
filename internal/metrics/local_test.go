package metrics

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"custos/internal/docker"
)

type fakeDocker struct {
	list     []docker.Summary
	inspect  map[string]docker.Container
	listErr  error
	inspects int
}

func (f *fakeDocker) ListAll(context.Context) ([]docker.Summary, error) { return f.list, f.listErr }
func (f *fakeDocker) Inspect(_ context.Context, id string) (docker.Container, error) {
	f.inspects++
	c, ok := f.inspect[id]
	if !ok {
		return docker.Container{}, docker.ErrNotFound
	}
	return c, nil
}

// fixture arma un /proc y un /sys falsos bajo un directorio temporal.
type fixture struct {
	t    *testing.T
	root string
	proc string
}

func newFixture(t *testing.T) *fixture {
	dir := t.TempDir()
	return &fixture{t: t, root: dir, proc: filepath.Join(dir, "proc")}
}

func (f *fixture) write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) hostFiles(total, idle uint64, availKB int, rx, tx uint64) {
	f.write("proc/stat", "cpu  "+u(total-idle)+" 0 0 "+u(idle)+" 0 0 0 0 0 0\ncpu0 1 1 1 1 0 0 0 0 0 0\n")
	f.write("proc/meminfo", "MemTotal:       16000000 kB\nMemFree: 1 kB\nMemAvailable:   "+u(uint64(availKB))+" kB\n")
	f.write("proc/loadavg", "1.12 0.98 0.87 2/500 1234\n")
	f.write("proc/net/dev", "Inter-|   Receive\n face |bytes packets errs drop fifo frame compressed multicast|bytes\n"+
		"    lo: 999 1 0 0 0 0 0 0 999 1 0 0 0 0 0 0\n"+
		"  eno1: "+u(rx)+" 1 0 0 0 0 0 0 "+u(tx)+" 1 0 0 0 0 0 0\n"+
		" veth1: 5000 1 0 0 0 0 0 0 5000 1 0 0 0 0 0 0\n")
	f.write("proc/diskstats", "   8 0 sda 1 0 2000 0 1 0 4000 0 0 0 0\n   8 1 sda1 1 0 2000 0 1 0 4000 0 0 0 0\n   7 0 loop0 1 0 9999 0 1 0 9999 0 0 0 0\n")
	f.write("sys/block/sda/device/x", "")
	f.write("sys/block/loop0/x", "")
}

func u(n uint64) string { return itoa(n) }
func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newLocal(f *fixture, dk DockerAPI) (*Local, *clock) {
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	l := NewLocal(f.proc, f.root, dk)
	l.now, l.primeWait = clk.now, 0
	return l, clk
}

func TestHostSample(t *testing.T) {
	f := newFixture(t)
	f.write("proc/cpuinfo", "processor : 0\nmodel name : AMD Ryzen 5 5600G with Radeon Graphics\nprocessor : 1\n")
	f.hostFiles(1000, 800, 6_000_000, 1000, 2000)
	f.write("sys/class/hwmon/hwmon3/name", "k10temp\n")
	f.write("sys/class/hwmon/hwmon3/temp1_input", "54000\n")
	l, clk := newLocal(f, &fakeDocker{})

	// Segunda lectura 10 s después: 10 000 bytes recibidos y 5 000 enviados.
	if _, _, err := l.Collect(t.Context()); err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(10 * time.Second)
	f.hostFiles(1200, 900, 6_000_000, 11_000, 7_000)
	h, cs, err := l.Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 0 {
		t.Errorf("contenedores = %v", cs)
	}
	check := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 0.01 {
			t.Errorf("%s = %v, quería %v", name, got, want)
		}
	}
	check("cpu", h.CPU, 50) // el total subió 200 ticks y el ocioso 100
	check("netRx", h.NetRx, 1000)
	check("netTx", h.NetTx, 500)
	check("load1", h.Load1, 1.12)
	check("temp", h.TempC, 54)
	if h.MemTotal != 16_000_000*1024 || h.MemUsed != 10_000_000*1024 {
		t.Errorf("mem = %d / %d", h.MemUsed, h.MemTotal)
	}
	route := filepath.Join(t.TempDir(), "route")
	os.WriteFile(route, []byte("Iface\tDestination\tGateway\ndocker0\t000011AC\t00000000\neno1\t00000000\t0101A8C0\n"), 0o644)
	if got := defaultIface(route); got != "eno1" {
		t.Errorf("interfaz = %q, quería eno1", got)
	}
	info := l.Info()
	if info.CPUModel != "Ryzen 5 5600G" || info.Threads != 2 {
		t.Errorf("info = %+v", info)
	}
}

func TestHostWithoutSensorHasNaNTemp(t *testing.T) {
	f := newFixture(t)
	f.hostFiles(1000, 800, 1000, 0, 0)
	l, _ := newLocal(f, &fakeDocker{})
	h, _, err := l.Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !math.IsNaN(h.TempC) {
		t.Errorf("temp = %v", h.TempC)
	}
}

func TestThermalZoneFallback(t *testing.T) {
	f := newFixture(t)
	f.write("sys/class/thermal/thermal_zone0/temp", "47500\n")
	if got := readTemp(f.root); got != 47.5 {
		t.Errorf("temp = %v", got)
	}
}

func TestDiskIOCountsOnlyPhysicalDisksOnce(t *testing.T) {
	f := newFixture(t)
	f.hostFiles(1000, 800, 1000, 0, 0)
	r, w := readDiskstats(filepath.Join(f.proc, "diskstats"), f.root)
	if r != 2000*512 || w != 4000*512 {
		t.Errorf("r=%d w=%d: solo sda cuenta, sin sda1 ni loop0", r, w)
	}
}

func TestMissingStatIsAnError(t *testing.T) {
	l, _ := newLocal(newFixture(t), &fakeDocker{})
	if _, _, err := l.Collect(t.Context()); err == nil {
		t.Fatal("quería error sin /proc/stat")
	}
}

// containerFixture deja un contenedor "web" en ejecución con su cgroup y su red.
func containerFixture(f *fixture, usec uint64, rx, tx uint64, mem int, limit string) {
	f.write("proc/4242/cgroup", "0::/system.slice/docker-abc.scope\n")
	f.write("sys/fs/cgroup/system.slice/docker-abc.scope/cpu.stat", "usage_usec "+u(usec)+"\nuser_usec 1\n")
	f.write("sys/fs/cgroup/system.slice/docker-abc.scope/memory.current", itoa(uint64(mem))+"\n")
	f.write("sys/fs/cgroup/system.slice/docker-abc.scope/memory.stat", "anon 1\ninactive_file 1000\n")
	f.write("sys/fs/cgroup/system.slice/docker-abc.scope/memory.max", limit+"\n")
	f.write("proc/4242/net/dev", "h\nh\n  lo: 1 1 0 0 0 0 0 0 1 1 0 0 0 0 0 0\neth0: "+u(rx)+" 1 0 0 0 0 0 0 "+u(tx)+" 1 0 0 0 0 0 0\n")
}

func TestContainerSample(t *testing.T) {
	f := newFixture(t)
	f.write("proc/cpuinfo", "processor : 0\nprocessor : 1\nprocessor : 2\nprocessor : 3\n")
	f.hostFiles(1000, 800, 1000, 0, 0)
	containerFixture(f, 0, 0, 0, 5000, "4294967296")
	dk := &fakeDocker{
		list:    []docker.Summary{{ID: "abc", Name: "web", Image: "nginx:1.27", State: "running"}},
		inspect: map[string]docker.Container{"abc": {ID: "abc", Name: "web", Pid: 4242, NetworkMode: "bridge", RestartCount: 2}},
	}
	l, clk := newLocal(f, dk)
	l.Collect(t.Context())

	// 10 s después: 2 s de CPU en 4 núcleos = 5 % del host.
	clk.t = clk.t.Add(10 * time.Second)
	containerFixture(f, 2_000_000, 50_000, 20_000, 5000, "4294967296")
	_, cs, err := l.Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 {
		t.Fatalf("cs = %+v", cs)
	}
	c := cs[0]
	if c.Name != "web" || c.Image != "nginx:1.27" || c.Restarts != 2 || c.MemLimit != 4294967296 {
		t.Errorf("c = %+v", c)
	}
	if math.Abs(c.CPU-5) > 0.01 {
		t.Errorf("cpu = %v, quería 5", c.CPU)
	}
	if c.Mem != 4000 { // memory.current − inactive_file
		t.Errorf("mem = %d", c.Mem)
	}
	if c.NetRx != 5000 || c.NetTx != 2000 {
		t.Errorf("net = %v / %v", c.NetRx, c.NetTx)
	}
}

func TestContainerMemoryMaxWordMeansNoLimit(t *testing.T) {
	f := newFixture(t)
	containerFixture(f, 0, 0, 0, 5000, "max")
	if used, limit := readMemory(filepath.Join(f.root, "sys/fs/cgroup/system.slice/docker-abc.scope")); used != 4000 || limit != 0 {
		t.Errorf("used=%d limit=%d", used, limit)
	}
}

func TestHostNetworkContainerHasNoNetwork(t *testing.T) {
	f := newFixture(t)
	f.hostFiles(1000, 800, 1000, 0, 0)
	containerFixture(f, 0, 0, 0, 5000, "max")
	dk := &fakeDocker{
		list:    []docker.Summary{{ID: "abc", Name: "web", State: "running"}},
		inspect: map[string]docker.Container{"abc": {ID: "abc", Pid: 4242, NetworkMode: "host"}},
	}
	l, _ := newLocal(f, dk)
	_, cs, _ := l.Collect(t.Context())
	if cs[0].NetRx != NoNetwork || cs[0].NetTx != NoNetwork {
		t.Errorf("net = %v / %v", cs[0].NetRx, cs[0].NetTx)
	}
}

func TestUnreadableContainerNetworkShowsNoNetwork(t *testing.T) {
	f := newFixture(t)
	f.hostFiles(1000, 800, 1000, 0, 0)
	containerFixture(f, 0, 0, 0, 5000, "max")
	os.Remove(filepath.Join(f.proc, "4242", "net", "dev"))
	dk := &fakeDocker{
		list:    []docker.Summary{{ID: "abc", Name: "web", State: "running"}},
		inspect: map[string]docker.Container{"abc": {ID: "abc", Pid: 4242, NetworkMode: "bridge"}},
	}
	l, _ := newLocal(f, dk)
	_, cs, _ := l.Collect(t.Context())
	if cs[0].NetRx != NoNetwork || cs[0].Mem == 0 {
		t.Errorf("c = %+v", cs[0])
	}
}

func TestCgroupFoundByIDWhenProcPathIsRelative(t *testing.T) {
	f := newFixture(t)
	containerFixture(f, 0, 0, 0, 5000, "max")
	f.write("proc/4242/cgroup", "0::/../docker-abc.scope\n") // relativo al espacio de cgroups de otro contenedor
	l, _ := newLocal(f, &fakeDocker{})
	if dir := l.cgroupDir(docker.Container{ID: "abc", Pid: 4242}); dir == "" {
		t.Fatal("no encontró el cgroup por ID")
	}
}

func TestStoppedContainerHasZerosAndKeepsRestarts(t *testing.T) {
	f := newFixture(t)
	f.hostFiles(1000, 800, 1000, 0, 0)
	dk := &fakeDocker{
		list:    []docker.Summary{{ID: "abc", Name: "old", State: "exited"}},
		inspect: map[string]docker.Container{"abc": {ID: "abc", RestartCount: 5}},
	}
	l, _ := newLocal(f, dk)
	_, cs, _ := l.Collect(t.Context())
	if cs[0].State != "exited" || cs[0].Mem != 0 || cs[0].CPU != 0 || cs[0].Restarts != 5 {
		t.Errorf("c = %+v", cs[0])
	}
}

func TestInspectIsCachedUntilTheStateChanges(t *testing.T) {
	f := newFixture(t)
	f.hostFiles(1000, 800, 1000, 0, 0)
	dk := &fakeDocker{
		list:    []docker.Summary{{ID: "abc", Name: "x", State: "exited"}},
		inspect: map[string]docker.Container{"abc": {ID: "abc"}},
	}
	l, clk := newLocal(f, dk)
	l.Collect(t.Context()) // primera pasada doble
	n := dk.inspects
	clk.t = clk.t.Add(10 * time.Second)
	l.Collect(t.Context())
	if dk.inspects != n {
		t.Errorf("Inspect se repitió sin cambio de estado: %d → %d", n, dk.inspects)
	}
	dk.list[0].State = "running"
	clk.t = clk.t.Add(10 * time.Second)
	l.Collect(t.Context())
	if dk.inspects != n+1 {
		t.Errorf("Inspect tras el cambio de estado: %d, quería %d", dk.inspects, n+1)
	}
}

func TestDockerDownKeepsTheHostSample(t *testing.T) {
	f := newFixture(t)
	f.hostFiles(1000, 800, 1000, 0, 0)
	l, _ := newLocal(f, &fakeDocker{listErr: docker.ErrUnavailable})
	h, cs, err := l.Collect(t.Context())
	var ce *ContainerError
	if !errors.As(err, &ce) || len(cs) != 0 || h.MemTotal == 0 {
		t.Fatalf("h=%+v cs=%v err=%v", h, cs, err)
	}
}

func TestCounterResetGivesZeroRate(t *testing.T) {
	if got := rate(5, 100, 10); got != 0 {
		t.Errorf("rate = %v", got)
	}
}

func TestDisksSkipVirtualFilesystems(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "proc", "1"), 0o755)
	os.MkdirAll(filepath.Join(dir, "mnt"), 0o755)
	mounts := "/dev/nvme0n1p2 /mnt ext4 rw 0 0\n/dev/nvme0n1p2 /mnt/otra ext4 rw 0 0\ntmpfs /run tmpfs rw 0 0\nproc /proc proc rw 0 0\n"
	os.WriteFile(filepath.Join(dir, "proc", "1", "mounts"), []byte(mounts), 0o644)
	got := Disks(filepath.Join(dir, "proc"), dir)
	if len(got) != 1 || got[0].Device != "nvme0n1p2" || got[0].Mount != "/mnt" || got[0].Total <= 0 {
		t.Errorf("disks = %+v", got)
	}
}
