package docker

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDaemon sirve handler sobre un socket Unix temporal y devuelve un cliente apuntando a él.
func fakeDaemon(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	// Los sockets Unix tienen un límite de ruta: se usa un directorio corto dentro del temporal del test.
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("no se pudo abrir un socket Unix: %v", err)
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	c, err := New("unix://" + sock)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestInspect(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/cloudflared/json" {
			t.Errorf("ruta = %q", r.URL.Path)
		}
		w.Write([]byte(`{"Name":"/cloudflared","RestartCount":2,
			"State":{"Status":"running","StartedAt":"2026-12-09T10:00:00.123456789Z","Health":{"Status":"healthy"}}}`))
	}))

	ct, err := c.Inspect(t.Context(), "cloudflared")
	if err != nil {
		t.Fatal(err)
	}
	if ct.Name != "cloudflared" || ct.Status != "running" || ct.Health != "healthy" || ct.RestartCount != 2 || ct.StartedAt.IsZero() {
		t.Errorf("ct = %+v", ct)
	}
}

func TestInspectWithoutHealthcheck(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Name":"/x","State":{"Status":"exited","StartedAt":"0001-01-01T00:00:00Z"}}`))
	}))
	ct, err := c.Inspect(t.Context(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if ct.Health != "" || !ct.StartedAt.IsZero() || ct.Status != "exited" {
		t.Errorf("ct = %+v", ct)
	}
}

func TestInspectEscapesTheName(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.EscapedPath(); got != "/containers/..%2Fimages/json" {
			t.Errorf("ruta escapada = %q: el nombre debe quedar en un solo segmento", got)
		}
		http.NotFound(w, r)
	}))
	if _, err := c.Inspect(t.Context(), "../images"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestInspectNotFound(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"No such container"}`, http.StatusNotFound)
	}))
	if _, err := c.Inspect(t.Context(), "nada"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, quería ErrNotFound", err)
	}
}

func TestServerErrorIsUnavailable(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	if _, err := c.Inspect(t.Context(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, quería ErrUnavailable", err)
	}
}

func TestGarbageResponseIsUnavailable(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("no es json")) }))
	if _, err := c.Inspect(t.Context(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
}

func TestMissingSocketSaysWhere(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "no-hay.sock")
	c, _ := New("unix://" + sock)
	_, err := c.Inspect(t.Context(), "x")
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), sock) {
		t.Errorf("err = %v, debe ser ErrUnavailable y decir qué socket falta", err)
	}
	if _, err := c.List(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("List: err = %v", err)
	}
}

func TestTimeoutPassesThrough(t *testing.T) {
	block := make(chan struct{})
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer close(block)

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Inspect(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, el timeout no debe disfrazarse de 'Docker no disponible'", err)
	}
}

func TestList(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "1" {
			t.Errorf("query = %q, debe incluir los detenidos", r.URL.RawQuery)
		}
		w.Write([]byte(`[{"Names":["/nginx"]},{"Names":[]},{"Names":["/pihole","/alias"]}]`))
	}))
	names, err := c.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "nginx,pihole" {
		t.Errorf("names = %v", names)
	}
}

func TestParseHost(t *testing.T) {
	if p, err := ParseHost("unix:///run/docker.sock"); err != nil || p != "/run/docker.sock" {
		t.Errorf("p=%q err=%v", p, err)
	}
	for _, bad := range []string{"", "tcp://x:2375", "unix://", "/run/docker.sock"} {
		if _, err := ParseHost(bad); err == nil {
			t.Errorf("ParseHost(%q) debería fallar", bad)
		}
	}
}

func TestInspectIDPidAndNetworkMode(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Id":"abc123","Name":"/x","HostConfig":{"NetworkMode":"host"},"State":{"Status":"running","Pid":4242}}`))
	}))
	ct, err := c.Inspect(t.Context(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if ct.ID != "abc123" || ct.Pid != 4242 || ct.NetworkMode != "host" {
		t.Errorf("ct = %+v", ct)
	}
}

func TestListAll(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"Id":"a1","Names":["/nginx"],"Image":"nginx:1.27","State":"running"},{"Id":"b2","Names":[],"Image":"x","State":"exited"}]`))
	}))
	list, err := c.ListAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != (Summary{ID: "a1", Name: "nginx", Image: "nginx:1.27", State: "running"}) {
		t.Errorf("list = %+v", list)
	}
}

func TestLogs(t *testing.T) {
	c := fakeDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/containers/nope/logs" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(r.URL.RawQuery))
	}))

	for since, want := range map[string]string{
		"":             "follow=1&stderr=1&stdout=1&tail=200&timestamps=1",
		"12.000000005": "follow=1&since=12.000000005&stderr=1&stdout=1&tail=all&timestamps=1",
	} {
		body, err := c.Logs(t.Context(), "web", 200, since)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(body)
		body.Close()
		if string(got) != want {
			t.Errorf("since %q: consulta = %s", since, got)
		}
	}
	if _, err := c.Logs(t.Context(), "nope", 200, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, quería ErrNotFound", err)
	}
}
