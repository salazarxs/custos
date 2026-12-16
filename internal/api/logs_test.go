package api

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"custos/internal/auth"
	"custos/internal/docker"
	"custos/internal/hostinfo"
	"custos/internal/store"
)

// fakeLogs devuelve siempre la misma línea por contenedor, con TTY, y apunta los since recibidos.
type fakeLogs struct {
	mu     sync.Mutex
	sinces []string
}

func (f *fakeLogs) Inspect(_ context.Context, name string) (docker.Container, error) {
	if name == "nope" {
		return docker.Container{}, docker.ErrNotFound
	}
	return docker.Container{Name: name, Tty: true}, nil
}

func (f *fakeLogs) Logs(_ context.Context, name string, _ int, since string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sinces = append(f.sinces, since)
	return io.NopCloser(strings.NewReader("1970-01-01T00:00:12.000000005Z hola de " + name + "\n")), nil
}

func newLogEnv(t *testing.T, done chan struct{}, hostRoot ...string) (*env, *fakeLogs, *http.Cookie) {
	t.Helper()
	st, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	src := &fakeLogs{}
	deps := Deps{
		Auth:    auth.NewService(st, c.now),
		Limiter: auth.NewLimiter(5, 15*time.Minute, c.now),
		Host:    func() hostinfo.Info { return hostinfo.Info{} },
		Web:     http.NotFoundHandler(),
		Logs:    src,
		Done:    done,
	}
	if len(hostRoot) > 0 {
		deps.HostRoot, deps.LogFiles = hostRoot[0], []string{"/var/log/*.log"}
	}
	srv := httptest.NewServer(NewRouter(deps))
	t.Cleanup(srv.Close)
	e := &env{t: t, srv: srv, clock: c}
	return e, src, e.setup()
}

func TestLogStreamValidation(t *testing.T) {
	e, _, cookie := newLogEnv(t, nil)
	if resp, _ := e.do("GET", "/api/logs/stream?c=web", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sin sesión: %d", resp.StatusCode)
	}
	for _, q := range []string{"", "?c=", "?c=..", "?c=a%2Fb", "?c=x" + strings.Repeat("&c=x", maxLogContainers)} {
		if resp, _ := e.do("GET", "/api/logs/stream"+q, nil, withCookie(cookie)); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%.30q: %d, quería 400", q, resp.StatusCode)
		}
	}
}

func TestLogStream(t *testing.T) {
	old := logRetry
	logRetry = time.Millisecond
	t.Cleanup(func() { logRetry = old })

	done := make(chan struct{})
	e, src, cookie := newLogEnv(t, done)
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/logs/stream?c=web&c=db&c=nope", nil)
	req.AddCookie(cookie)
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}

	// Se espera a que haya reenganches antes de apagar; el flujo debe terminar solo.
	go func() {
		for {
			src.mu.Lock()
			n := len(src.sinces)
			src.mu.Unlock()
			if n > 6 {
				close(done)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	var all strings.Builder
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		all.WriteString(sc.Text() + "\n")
	}
	out := all.String()

	for _, want := range []string{
		"id: 12000000005\n",
		`data: {"k":"c","c":"web","t":12000,"err":false,"msg":"hola de web"}`,
		`data: {"k":"c","c":"db","t":12000,"err":false,"msg":"hola de db"}`,
		"event: aviso\ndata: {\"c\":\"nope\",\"k\":\"c\",\"msg\":\"el contenedor no existe\"}",
	} {
		if n := strings.Count(out, want); n == 0 || (!strings.HasPrefix(want, "id:") && n != 1) {
			t.Errorf("%q aparece %d veces en:\n%s", want, n, out)
		}
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if last := src.sinces[len(src.sinces)-1]; last != "12.000000005" {
		t.Errorf("since al reenganchar = %q", last)
	}
}

func TestLogFileSources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "var/log")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte("status=200\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "app.log"), filepath.Join(dir, "link.log")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "") // sin journalctl
	done := make(chan struct{})
	e, _, cookie := newLogEnv(t, done, root)

	if resp, _ := e.do("GET", "/api/logs/sources", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sin sesión: %d", resp.StatusCode)
	}
	get := func(path string) *http.Response {
		req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := e.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	body, _ := io.ReadAll(get("/api/logs/sources").Body)
	if want := `{"units":[],"files":["/var/log/app.log"],"journal_error":"journald no disponible"}`; strings.TrimSpace(string(body)) != want {
		t.Errorf("sources = %s", body)
	}
	for _, q := range []string{"f=/etc/passwd", "f=/var/log/link.log", "f=/var/log/../log/app.log", "u=-x", "u=a*", "u=a%20b"} {
		if resp := get("/api/logs/stream?" + q); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, quería 400", q, resp.StatusCode)
		}
	}

	sc := bufio.NewScanner(get("/api/logs/stream?f=/var/log/app.log").Body)
	for sc.Scan() {
		if line := sc.Text(); strings.HasPrefix(line, "data: ") {
			if !strings.Contains(line, `"k":"f","c":"/var/log/app.log"`) || !strings.Contains(line, `"msg":"status=200"`) {
				t.Errorf("línea = %s", line)
			}
			close(done)
			return
		}
	}
	t.Error("no llegó ninguna línea")
}
