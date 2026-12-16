package metrics

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"custos/internal/coded"
)

const (
	scrapeTimeout  = 5 * time.Second
	scrapeParallel = 4
	maxPatterns    = 32
	maxRawSeries   = 2000 // las crudas viven en memoria; el presupuesto es de 50 MB
)

var metricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)

// Target es un endpoint /metrics de una app del usuario.
type Target struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Include []string `json:"include"` // regex sobre el nombre; vacío = todas
	Exclude []string `json:"exclude"` // gana sobre Include
	Mapping
	Container string `json:"container"` // para la saturación si no hay gauge
}

// Validate normaliza el objetivo y devuelve un *coded.Error si algo no vale.
func (t *Target) Validate() error {
	t.Name, t.URL, t.Container = strings.TrimSpace(t.Name), strings.TrimSpace(t.URL), strings.TrimSpace(t.Container)
	if n := len([]rune(t.Name)); n < 1 || n > 64 {
		return coded.New("target_name", "El nombre debe tener entre 1 y 64 caracteres")
	}
	if u, err := url.Parse(t.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(t.URL) > 2048 {
		return coded.New("target_url", "La URL debe empezar por http:// o https://")
	}
	if len(t.Container) > 255 {
		return coded.New("target_container", "El nombre del contenedor es demasiado largo")
	}
	for _, list := range []*[]string{&t.Include, &t.Exclude} {
		if *list == nil {
			*list = []string{}
		}
		if len(*list) > maxPatterns {
			return coded.New("target_patterns", "Hay demasiados patrones")
		}
		if _, err := compile(*list); err != nil {
			return coded.New("target_pattern", "Un patrón no es una expresión regular válida")
		}
	}
	for _, name := range []*string{&t.Requests, &t.Latency, &t.Saturation} {
		*name = strings.TrimSpace(*name)
		if *name != "" && (len(*name) > 255 || !metricName.MatchString(*name)) {
			return coded.New("target_metric", "El nombre de métrica no es válido")
		}
	}
	return nil
}

func compile(patterns []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, re)
	}
	return out, nil
}

func filter(series []Series, include, exclude []string) []Series {
	in, _ := compile(include) // Validate ya los comprobó
	ex, _ := compile(exclude)
	matches := func(res []*regexp.Regexp, name string) bool {
		return slices.ContainsFunc(res, func(re *regexp.Regexp) bool { return re.MatchString(name) })
	}
	out := []Series{}
	for _, s := range series {
		if (len(in) == 0 || matches(in, s.Name)) && !matches(ex, s.Name) {
			out = append(out, s)
		}
	}
	return out
}

// ScrapeState es el resultado del último scrape de un objetivo.
type ScrapeState struct {
	At      time.Time
	Err     string // vacío si fue bien
	Mapping Mapping
	Signals Signals
	Total   int      // series que pasan los filtros
	Raw     []Series // las primeras maxRawSeries de esas
}

// SignalRecorder guarda las señales de una tanda de scrapes.
type SignalRecorder interface {
	InsertSignals(ctx context.Context, at time.Time, signals map[int64]Signals) error
}

type scraped struct {
	target Target
	prev   *counters
	prevAt time.Time
	state  ScrapeState
}

// Scraper lee cada Interval los /metrics de los objetivos.
type Scraper struct {
	rec    SignalRecorder
	latest func() Snapshot
	client *http.Client

	mu      sync.Mutex
	targets map[int64]*scraped
}

func NewScraper(rec SignalRecorder, latest func() Snapshot) *Scraper {
	return &Scraper{rec: rec, latest: latest, client: &http.Client{Timeout: scrapeTimeout}, targets: map[int64]*scraped{}}
}

// Upsert agrega o reemplaza un objetivo; las tasas vuelven a empezar.
func (s *Scraper) Upsert(t Target) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.targets[t.ID] = &scraped{target: t}
}

func (s *Scraper) Remove(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.targets, id)
}

// Latest devuelve el último estado; At vacío significa que aún no se ha leído.
func (s *Scraper) Latest(id int64) ScrapeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.targets[id]; e != nil {
		return e.state
	}
	return ScrapeState{}
}

// Test lee un objetivo una vez, sin guardar nada.
func (s *Scraper) Test(ctx context.Context, t Target) ScrapeState {
	state, _ := s.read(ctx, t)
	return state
}

// Run lee hasta que ctx se cancela.
func (s *Scraper) Run(ctx context.Context) {
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Scraper) tick(ctx context.Context) {
	s.mu.Lock()
	entries := slices.Collect(maps.Values(s.targets))
	s.mu.Unlock()
	if len(entries) == 0 {
		return
	}

	var (
		wg      sync.WaitGroup
		results = map[int64]Signals{} // protegido por s.mu
		slots   = make(chan struct{}, scrapeParallel)
	)
	for _, e := range entries {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			state, cur := s.read(ctx, e.target)
			if ctx.Err() != nil {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			id := e.target.ID
			if s.targets[id] != e { // se editó o borró mientras se leía
				return
			}
			if state.Err != "" {
				if e.state.Err == "" {
					slog.Warn("métricas: no se pudo leer el objetivo", "objetivo", e.target.Name, "error", state.Err)
				}
				e.state = state
				return
			}
			state.Signals = compute(e.prev, cur, state.At.Sub(e.prevAt).Seconds())
			if state.Mapping.Saturation == "" && e.target.Container != "" {
				state.Signals.Saturation = containerSaturation(s.latest(), e.target.Container)
			}
			e.prev, e.prevAt, e.state = &cur, state.At, state
			results[id] = state.Signals
		})
	}
	wg.Wait()

	if len(results) == 0 || ctx.Err() != nil {
		return
	}
	// La hora de guardado, no la del scrape: así no llega tarde a un bloque que ya se agregó.
	if err := s.rec.InsertSignals(ctx, time.Now(), results); err != nil && ctx.Err() == nil {
		slog.Error("métricas: no se pudieron guardar las señales", "error", err)
	}
}

// read hace un scrape y devuelve el estado (sin tasas) y los contadores para calcularlas.
func (s *Scraper) read(ctx context.Context, t Target) (ScrapeState, counters) {
	state := ScrapeState{At: time.Now()}
	series, err := s.fetch(ctx, t.URL)
	if err != nil {
		state.Err = err.Error()
		return state, counters{}
	}
	state.Mapping = Detect(series, t.Mapping)
	cur := extract(series, state.Mapping)
	state.Signals.Saturation = cur.gauge
	raw := filter(series, t.Include, t.Exclude)
	state.Total = len(raw)
	if len(raw) > maxRawSeries {
		raw = slices.Clone(raw[:maxRawSeries])
	}
	state.Raw = raw
	return state, cur
}

func (s *Scraper) fetch(ctx context.Context, target string) ([]Series, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/plain;version=0.0.4")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("el endpoint respondió %d", resp.StatusCode)
	}
	series, err := ParseText(resp.Body)
	if err != nil {
		return nil, err
	}
	if len(series) == 0 {
		return nil, fmt.Errorf("el endpoint no devolvió ninguna métrica")
	}
	return series, nil
}
