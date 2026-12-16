package metrics

import (
	"math"
	"strings"
	"testing"
)

func parse(t *testing.T, text string) []Series {
	t.Helper()
	s, err := ParseText(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestParseText(t *testing.T) {
	s := parse(t, "# HELP a x\n# TYPE a counter\n\na 1 1700000000\nb{x=\"1,}\\\"2\", y=\"\"} +Inf\nc{} NaN\n# EOF\n")
	if len(s) != 3 || s[0].Value != 1 || s[1].Labels["x"] != `1,}"2` || !math.IsInf(s[1].Value, 1) || !math.IsNaN(s[2].Value) {
		t.Fatalf("mal leído: %+v", s)
	}
	for _, bad := range []string{"<html>", "a{x=\"1} 2", "a", "a one"} {
		if _, err := ParseText(strings.NewReader(bad)); err == nil {
			t.Errorf("%q: quería error", bad)
		}
	}
	for _, big := range []string{strings.Repeat("a 1\n", maxScrapeSeries+1), strings.Repeat("#", maxScrapeBytes+2)} {
		if _, err := ParseText(strings.NewReader(big)); err == nil {
			t.Error("quería error por tamaño")
		}
	}
}

const app = `http_requests_total{code="200"} %OK
http_requests_total{code="500"} %ERR
http_request_duration_seconds_bucket{le="0.1"} %A
http_request_duration_seconds_bucket{le="0.5"} %B
http_request_duration_seconds_bucket{le="+Inf"} %B
promhttp_metric_handler_requests_in_flight 1
myapp_requests_in_flight 3
`

func appAt(t *testing.T, ok, errs, a, b string) []Series {
	return parse(t, strings.NewReplacer("%OK", ok, "%ERR", errs, "%A", a, "%B", b).Replace(app))
}

func TestDetectAndCompute(t *testing.T) {
	first := appAt(t, "100", "0", "100", "100")
	m := Detect(first, Mapping{})
	want := Mapping{Requests: "http_requests_total", Latency: "http_request_duration_seconds", Saturation: "myapp_requests_in_flight"}
	if m != want {
		t.Fatalf("detectado %+v", m)
	}
	if got := Detect(first, Mapping{Saturation: "other"}); got.Saturation != "other" {
		t.Errorf("el override no se respetó: %+v", got)
	}

	prev := extract(first, m)
	// 100 peticiones nuevas en 10 s, 10 con error; 90 bajo 100 ms y 10 entre 100 y 500 ms.
	cur := extract(appAt(t, "190", "10", "190", "200"), m)
	g := compute(&prev, cur, 10)
	if *g.RPS != 10 || *g.ErrorPct != 10 || math.Abs(*g.P95Ms-300) > 1e-9 || *g.Saturation != 3 {
		t.Errorf("rps=%v err=%v p95=%v sat=%v", *g.RPS, *g.ErrorPct, *g.P95Ms, *g.Saturation)
	}

	if first := compute(nil, cur, 10); first.RPS != nil || first.P95Ms != nil {
		t.Error("sin scrape anterior no hay tasas")
	}
	reset := extract(appAt(t, "1", "0", "1", "1"), m)
	if g := compute(&cur, reset, 10); g.RPS != nil || g.ErrorPct != nil || g.P95Ms != nil {
		t.Errorf("tras un reinicio quería nil: %+v", g)
	}
}

func TestContainerSaturation(t *testing.T) {
	snap := Snapshot{Containers: []ContainerSample{{Name: "web", State: "running", CPU: 10, Mem: 50, MemLimit: 100}, {Name: "off", State: "exited"}}}
	if v := containerSaturation(snap, "web"); v == nil || *v != 50 {
		t.Errorf("web: %v", v)
	}
	if containerSaturation(snap, "off") != nil || containerSaturation(snap, "nope") != nil {
		t.Error("parado o inexistente quería nil")
	}
}
