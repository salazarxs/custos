package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"custos/internal/auth"
	"custos/internal/hostinfo"
	"custos/internal/metrics"
	"custos/internal/store"
)

func TestSignalTargetsAPI(t *testing.T) {
	st, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "http_requests_total 5\nbad_gauge NaN\n")
	}))
	t.Cleanup(app.Close)

	c := &clock{t: time.Unix(1_800_000_000, 0)}
	srv := httptest.NewServer(NewRouter(Deps{
		Auth:    auth.NewService(st, c.now),
		Limiter: auth.NewLimiter(5, 15*time.Minute, c.now),
		Host:    func() hostinfo.Info { return hostinfo.Info{} },
		Web:     http.NotFoundHandler(),
		Signals: st,
		Scraper: metrics.NewScraper(st, func() metrics.Snapshot { return metrics.Snapshot{} }),
	}))
	t.Cleanup(srv.Close)
	e := &env{t: t, srv: srv, clock: c}
	cookie := e.setup()

	check := func(method, path string, body any, status int, contains string) {
		t.Helper()
		resp, got := e.do(method, path, body, withCookie(cookie))
		if resp.StatusCode != status || !strings.Contains(string(got), contains) {
			t.Errorf("%s %s: %d %s; quería %d con %q", method, path, resp.StatusCode, got, status, contains)
		}
	}
	tg := map[string]any{"name": "api", "url": app.URL}

	if resp, _ := e.do("GET", "/api/metrics/targets", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sin sesión: %d", resp.StatusCode)
	}
	check("POST", "/api/metrics/targets/test", map[string]any{"url": app.URL}, 200, `"requests_metric":"http_requests_total"`)
	check("POST", "/api/metrics/targets", map[string]any{"name": "a", "url": "file:///etc/passwd"}, 400, "target_url")
	check("POST", "/api/metrics/targets", map[string]any{"name": "a", "url": app.URL, "include": []string{"("}}, 400, "target_pattern")
	check("POST", "/api/metrics/targets", tg, 201, `"id":1`)
	check("POST", "/api/metrics/targets", tg, 409, "target_name_taken")
	check("GET", "/api/metrics/targets", nil, 200, `"name":"api"`)
	check("PUT", "/api/metrics/targets/1", map[string]any{"name": "api2", "url": app.URL}, 200, `"name":"api2"`)
	check("GET", "/api/metrics/targets/1?range=1h", nil, 200, `"step_s":10`)
	check("GET", "/api/metrics/targets/1?range=1y", nil, 400, "invalid_range")
	check("GET", "/api/metrics/targets/1/raw", nil, 200, `"series":[]`)
	check("PUT", "/api/metrics/targets/9", tg, 404, "target_not_found")
	check("DELETE", "/api/metrics/targets/1", nil, 204, "")
	check("GET", "/api/metrics/targets/1?range=1h", nil, 404, "target_not_found")
}
