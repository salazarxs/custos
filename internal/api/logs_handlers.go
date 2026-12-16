package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"custos/internal/coded"
	"custos/internal/docker"
	"custos/internal/logs"
)

// LogSource es lo que los logs en vivo necesitan de Docker.
type LogSource interface {
	Inspect(ctx context.Context, name string) (docker.Container, error)
	Logs(ctx context.Context, name string, tail int, since string) (io.ReadCloser, error)
}

const (
	maxLogContainers = 64
	logTail          = 200
)

// Variables solo para que los tests no esperen.
var (
	logRetry = 3 * time.Second  // cada cuánto se reengancha un contenedor detenido
	logPing  = 15 * time.Second // mantiene viva la conexión a través de proxies y revisa la sesión
)

// containerName es la regla de nombres de Docker; también impide salirse de la ruta de la API.
var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

type logEvent struct {
	line logs.Line
	warn string // si no está vacío, el evento es un aviso y no una línea
}

// streamLogs reenvía por SSE los logs de los contenedores pedidos en ?c=. No guarda nada.
func (s *server) streamLogs(w http.ResponseWriter, r *http.Request) {
	names := r.URL.Query()["c"]
	if len(names) == 0 || len(names) > maxLogContainers {
		writeCoded(w, http.StatusBadRequest, &coded.Error{Code: "too_many_containers", Msg: fmt.Sprintf("Elige entre 1 y %d contenedores", maxLogContainers), Params: map[string]any{"max": maxLogContainers}})
		return
	}
	for _, n := range names {
		if !containerName.MatchString(n) {
			writeError(w, http.StatusBadRequest, "invalid_container_name", "Nombre de contenedor no válido")
			return
		}
	}
	// Al reconectar, el navegador manda el id de la última línea que recibió.
	// shortcut: una sola marca para todos; tras un corte puede perderse alguna línea de un contenedor
	// atrasado. Si importa, llevar una marca por contenedor en el id.
	var after time.Time
	if n, err := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64); err == nil && n > 0 {
		after = time.Unix(0, n)
	}
	var token string
	if c, err := r.Cookie(cookieName); err == nil {
		token = c.Value
	}

	ctx, cancel := context.WithCancel(r.Context())
	events := make(chan logEvent, 256)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	for _, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.followLogs(ctx, n, after, events)
		}()
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx, si no, retiene el flujo
	rc := http.NewResponseController(w)
	rc.Flush()

	ping := time.NewTicker(logPing)
	defer ping.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case <-s.Done:
			return
		case <-ping.C:
			// La sesión pudo cerrarse o vencer con el flujo abierto.
			if _, authErr := s.Auth.Authenticate(ctx, token); authErr != nil {
				return
			}
			_, err = io.WriteString(w, ": ping\n\n")
		case e := <-events:
			err = writeLogEvent(w, e)
			// Se vacía la cola antes de enviar, para no hacer un flush por línea en las ráfagas.
			for n := len(events); n > 0 && err == nil; n-- {
				err = writeLogEvent(w, <-events)
			}
		}
		if err != nil || rc.Flush() != nil {
			return
		}
	}
}

func writeLogEvent(w io.Writer, e logEvent) error {
	if e.warn != "" {
		data, _ := json.Marshal(map[string]string{"c": e.line.Container, "msg": e.warn})
		_, err := fmt.Fprintf(w, "event: aviso\ndata: %s\n\n", data)
		return err
	}
	data, _ := json.Marshal(struct {
		C   string `json:"c"`
		T   int64  `json:"t"` // milisegundos Unix
		Err bool   `json:"err"`
		Msg string `json:"msg"`
	}{e.line.Container, e.line.Time.UnixMilli(), e.line.Stderr, e.line.Text})
	_, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.line.Time.UnixNano(), data)
	return err
}

// followLogs sigue un contenedor hasta que ctx se cancela. Docker corta el flujo cuando el contenedor se
// detiene, así que se reengancha desde la última línea vista: es justo lo que hace falta si entra en bucle.
func (s *server) followLogs(ctx context.Context, name string, after time.Time, out chan<- logEvent) {
	send := func(e logEvent) {
		select {
		case out <- e:
		case <-ctx.Done():
		}
	}
	lastWarn := ""
	for {
		err := s.readLogs(ctx, name, &after, send)
		if ctx.Err() != nil {
			return
		}
		warn := ""
		switch {
		case errors.Is(err, docker.ErrNotFound), errors.Is(err, docker.ErrUnavailable):
			warn = err.Error()
		case err != nil:
			warn = "se cortó la lectura de los logs"
		}
		if warn != "" && warn != lastWarn {
			send(logEvent{line: logs.Line{Container: name}, warn: warn})
		}
		lastWarn = warn
		select {
		case <-ctx.Done():
			return
		case <-time.After(logRetry):
		}
	}
}

func (s *server) readLogs(ctx context.Context, name string, after *time.Time, send func(logEvent)) error {
	ct, err := s.Logs.Inspect(ctx, name)
	if err != nil {
		return err
	}
	since := ""
	if !after.IsZero() {
		since = fmt.Sprintf("%d.%09d", after.Unix(), after.Nanosecond())
	}
	body, err := s.Logs.Logs(ctx, name, logTail, since)
	if err != nil {
		return err
	}
	defer body.Close()
	from := *after
	return logs.Read(body, name, ct.Tty, func(l logs.Line) {
		// since es inclusivo: sin este filtro se repetiría la última línea en cada reenganche.
		if !l.Time.IsZero() && !l.Time.After(from) {
			return
		}
		if l.Time.After(*after) {
			*after = l.Time
		}
		send(logEvent{line: l})
	})
}
