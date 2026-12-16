package metrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

type signalSink map[int64]Signals

func (s signalSink) InsertSignals(_ context.Context, _ time.Time, g map[int64]Signals) error {
	for id, v := range g {
		s[id] = v
	}
	return nil
}

func TestScraper(t *testing.T) {
	n, status := 0, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n += 100
		w.WriteHeader(status)
		io.WriteString(w, "http_requests_total "+strconv.Itoa(n)+"\ngo_goroutines 7\n")
	}))
	defer srv.Close()

	sink := signalSink{}
	s := NewScraper(sink, func() Snapshot {
		return Snapshot{Containers: []ContainerSample{{Name: "web", State: "running", CPU: 25}}}
	})
	s.Upsert(Target{ID: 1, Name: "a", URL: srv.URL, Container: "web", Exclude: []string{"^go_"}})
	s.tick(t.Context())
	s.tick(t.Context())

	st := s.Latest(1)
	if st.Err != "" || st.Total != 1 || st.Raw[0].Name != "http_requests_total" {
		t.Fatalf("estado: %+v", st)
	}
	g := sink[1]
	if g.RPS == nil || *g.RPS <= 0 || g.ErrorPct != nil || g.Saturation == nil || *g.Saturation != 25 {
		t.Errorf("señales: %+v", g)
	}

	status = 500
	delete(sink, 1)
	s.tick(t.Context())
	if _, saved := sink[1]; saved || s.Latest(1).Err == "" {
		t.Error("un scrape fallido no guarda señales y deja el error")
	}
	s.Remove(1)
	if !s.Latest(1).At.IsZero() {
		t.Error("el objetivo borrado sigue ahí")
	}
}
