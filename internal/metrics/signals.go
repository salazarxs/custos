package metrics

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// Mapping dice de qué métricas salen las señales. Vacío = detectar por convención.
type Mapping struct {
	Requests   string `json:"requests_metric"`   // contador de peticiones
	Latency    string `json:"latency_metric"`    // histograma, sin el sufijo _bucket
	Saturation string `json:"saturation_metric"` // gauge
}

// Signals son las cuatro señales doradas. nil = sin datos.
type Signals struct {
	RPS        *float64 `json:"rps"`
	ErrorPct   *float64 `json:"error_pct"`
	P95Ms      *float64 `json:"p95_ms"`
	Saturation *float64 `json:"saturation"` // valor del gauge, o % del contenedor si no hay gauge
}

// Detect completa lo que m deja vacío con los nombres habituales de Prometheus, Micrometer y OpenTelemetry.
func Detect(series []Series, m Mapping) Mapping {
	names := map[string]bool{}
	for _, s := range series {
		// promhttp_* mide el propio handler de /metrics, no la app.
		if !strings.HasPrefix(s.Name, "promhttp_") {
			names[s.Name] = true
		}
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)

	first := func(match func(string) bool) string {
		if i := slices.IndexFunc(sorted, match); i >= 0 {
			return sorted[i]
		}
		return ""
	}
	if m.Latency == "" {
		m.Latency = strings.TrimSuffix(first(func(n string) bool {
			base, ok := strings.CutSuffix(n, "_bucket")
			return ok && (base == "http_server_requests_seconds" || strings.Contains(base, "request_duration"))
		}), "_bucket")
	}
	m.Latency = strings.TrimSuffix(m.Latency, "_bucket")
	if m.Requests == "" {
		for _, n := range []string{"http_requests_total", "http_server_requests_seconds_count", "http_server_request_duration_seconds_count"} {
			if names[n] {
				m.Requests = n
				break
			}
		}
	}
	if m.Requests == "" {
		m.Requests = first(func(n string) bool { return strings.HasSuffix(n, "_requests_total") })
	}
	if m.Requests == "" && names[m.Latency+"_count"] {
		m.Requests = m.Latency + "_count"
	}
	if m.Saturation == "" {
		m.Saturation = first(func(n string) bool {
			return strings.Contains(n, "_in_flight") || strings.Contains(n, "_inflight") || strings.HasSuffix(n, "_active_requests")
		})
	}
	return m
}

// counters es lo que hay que recordar de un scrape para calcular tasas en el siguiente.
type counters struct {
	requests  *float64
	errors    *float64            // nil si ninguna serie de peticiones tiene código de estado
	buckets   map[float64]float64 // le → acumulado
	gauge     *float64
	latencyMs float64 // multiplicador de le a milisegundos
}

var statusLabels = []string{"code", "status", "status_code", "http_status_code", "http_response_status_code"}

func add(p **float64, v float64) {
	if *p == nil {
		*p = new(float64)
	}
	**p += v
}

func extract(series []Series, m Mapping) counters {
	c := counters{buckets: map[float64]float64{}, latencyMs: 1000}
	if strings.Contains(m.Latency, "millis") || strings.HasSuffix(m.Latency, "_ms") {
		c.latencyMs = 1
	}
	hasStatus := false
	errs := 0.0
	for _, s := range series {
		if math.IsNaN(s.Value) || math.IsInf(s.Value, 0) {
			continue
		}
		switch s.Name {
		case m.Requests:
			add(&c.requests, s.Value)
			for _, l := range statusLabels {
				if code, ok := s.Labels[l]; ok {
					hasStatus = true
					// shortcut: error = 5xx; hacerlo configurable si alguna app cuenta errores de otra forma.
					if strings.HasPrefix(code, "5") {
						errs += s.Value
					}
					break
				}
			}
		case m.Saturation:
			add(&c.gauge, s.Value)
		case m.Latency + "_bucket":
			if le, err := strconv.ParseFloat(s.Labels["le"], 64); err == nil {
				c.buckets[le] += s.Value
			}
		}
	}
	if hasStatus {
		c.errors = &errs
	}
	return c
}

// delta devuelve el avance de un contador; false si falta un extremo o el contador se reinició.
func delta(prev, cur *float64) (float64, bool) {
	if prev == nil || cur == nil || *cur < *prev {
		return 0, false
	}
	return *cur - *prev, true
}

// compute calcula las señales entre dos scrapes separados dt segundos.
func compute(prev *counters, cur counters, dt float64) Signals {
	out := Signals{Saturation: cur.gauge}
	if prev == nil || dt <= 0 {
		return out
	}
	total, ok := delta(prev.requests, cur.requests)
	if ok {
		rps := total / dt
		out.RPS = &rps
		if errs, ok := delta(prev.errors, cur.errors); ok && total > 0 {
			pct := min(errs/total*100, 100)
			out.ErrorPct = &pct
		}
	}
	if q, ok := quantile(0.95, prev.buckets, cur.buckets); ok {
		ms := q * cur.latencyMs
		out.P95Ms = &ms
	}
	return out
}

// quantile imita histogram_quantile de Prometheus sobre las observaciones nuevas.
func quantile(q float64, prev, cur map[float64]float64) (float64, bool) {
	les := make([]float64, 0, len(cur))
	for le := range cur {
		les = append(les, le)
	}
	slices.Sort(les)
	if len(les) < 2 || !math.IsInf(les[len(les)-1], 1) {
		return 0, false
	}
	counts := make([]float64, len(les))
	for i, le := range les {
		old, seen := prev[le]
		if (!seen && len(prev) == 0) || cur[le] < old {
			return 0, false
		}
		counts[i] = cur[le] - old
	}
	total := counts[len(counts)-1]
	if total <= 0 {
		return 0, false
	}
	rank := q * total
	i := 0
	for i < len(counts)-1 && counts[i] < rank {
		i++
	}
	if i == len(les)-1 { // cae en +Inf: solo se sabe que supera el último límite
		return les[i-1], true
	}
	lower, below := 0.0, 0.0
	if i > 0 {
		lower, below = les[i-1], counts[i-1]
	}
	if counts[i] <= below {
		return les[i], true
	}
	return lower + (les[i]-lower)*(rank-below)/(counts[i]-below), true
}

// containerSaturation es el mayor entre CPU y memoria (contra su límite) del contenedor; nil si no corre.
func containerSaturation(snap Snapshot, name string) *float64 {
	for _, c := range snap.Containers {
		if c.Name == name && c.State == "running" {
			v := c.CPU
			if c.MemLimit > 0 {
				v = max(v, float64(c.Mem)/float64(c.MemLimit)*100)
			}
			return &v
		}
	}
	return nil
}
