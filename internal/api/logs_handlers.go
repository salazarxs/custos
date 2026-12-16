package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	maxLogContainers = 64 // orígenes por conexión, sumando contenedores, servicios y archivos
	logTail          = 200
	maxLogFiles      = 500
)

// Variables solo para que los tests no esperen.
var (
	logRetry = 3 * time.Second  // cada cuánto se reengancha un contenedor detenido
	logPing  = 15 * time.Second // mantiene viva la conexión a través de proxies y revisa la sesión
)

// containerName es la regla de nombres de Docker; también impide salirse de la ruta de la API.
var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// unitName admite nombres de unidad de systemd, sin comodines ni nada que parezca una opción.
var unitName = regexp.MustCompile(`^[A-Za-z0-9@._:\\][A-Za-z0-9@._:\\-]*$`)

type logEvent struct {
	kind string // parámetro de la petición: c contenedor, u unidad, f archivo
	line logs.Line
	warn string    // si no está vacío, el evento es un aviso y no una línea
	id   time.Time // si no es cero, sustituye a la hora de la línea como id del evento
}

// logReader lee un origen hasta que se corta; after es la hora de la última línea enviada.
type logReader func(ctx context.Context, after *time.Time, send func(logEvent)) error

// streamLogs reenvía por SSE los logs de los contenedores (?c=), servicios (?u=) y archivos (?f=) pedidos.
// No guarda nada.
func (s *server) streamLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	containers, units, files := q["c"], q["u"], q["f"]
	if n := len(containers) + len(units) + len(files); n == 0 || n > maxLogContainers {
		writeCoded(w, http.StatusBadRequest, &coded.Error{Code: "too_many_containers", Msg: fmt.Sprintf("Elige entre 1 y %d orígenes", maxLogContainers), Params: map[string]any{"max": maxLogContainers}})
		return
	}
	type source struct {
		kind, name string
		read       logReader
	}
	var sources []source
	for _, n := range containers {
		if !containerName.MatchString(n) {
			writeError(w, http.StatusBadRequest, "invalid_container_name", "Nombre de contenedor no válido")
			return
		}
		sources = append(sources, source{"c", n, s.readContainer(n)})
	}
	for _, n := range units {
		if !unitName.MatchString(n) {
			writeError(w, http.StatusBadRequest, "invalid_unit_name", "Nombre de servicio no válido")
			return
		}
		sources = append(sources, source{"u", n, s.readUnit(n)})
	}
	if len(files) > 0 {
		// Solo lo que cubren los globs: el cliente nunca elige una ruta libre.
		allowed := s.logFiles()
		for _, n := range files {
			if !slices.Contains(allowed, n) {
				writeError(w, http.StatusBadRequest, "log_file_not_allowed", "Ese archivo de log no está permitido")
				return
			}
			sources = append(sources, source{"f", n, s.readFile(n)})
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
	for _, src := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			followLogs(ctx, src.kind, src.name, src.read, after, events)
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
		data, _ := json.Marshal(map[string]string{"k": e.kind, "c": e.line.Container, "msg": e.warn})
		_, err := fmt.Fprintf(w, "event: aviso\ndata: %s\n\n", data)
		return err
	}
	data, _ := json.Marshal(struct {
		K   string `json:"k"`
		C   string `json:"c"` // nombre del origen
		T   int64  `json:"t"` // milisegundos Unix
		Err bool   `json:"err"`
		Msg string `json:"msg"`
	}{e.kind, e.line.Container, e.line.Time.UnixMilli(), e.line.Stderr, e.line.Text})
	id := e.id
	if id.IsZero() {
		id = e.line.Time
	}
	_, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", id.UnixNano(), data)
	return err
}

// followLogs sigue un origen hasta que ctx se cancela. Docker corta el flujo cuando el contenedor se
// detiene, así que se reengancha desde la última línea vista: es justo lo que hace falta si entra en bucle.
func followLogs(ctx context.Context, kind, name string, read logReader, after time.Time, out chan<- logEvent) {
	send := func(e logEvent) {
		e.kind = kind
		select {
		case out <- e:
		case <-ctx.Done():
		}
	}
	lastWarn := ""
	for {
		err := read(ctx, &after, send)
		if ctx.Err() != nil {
			return
		}
		warn := ""
		switch {
		case errors.Is(err, docker.ErrNotFound), errors.Is(err, docker.ErrUnavailable), errors.Is(err, logs.ErrNoJournal):
			warn = err.Error()
		case errors.Is(err, fs.ErrPermission):
			warn = "sin permiso para leer el archivo"
		case errors.Is(err, fs.ErrNotExist):
			warn = "el archivo no existe"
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

// newerThan deja pasar solo lo posterior a la última línea vista: since es inclusivo y sin este filtro se
// repetiría en cada reenganche.
func newerThan(after *time.Time, send func(logEvent)) func(logs.Line) {
	from := *after
	return func(l logs.Line) {
		if !l.Time.IsZero() && !l.Time.After(from) {
			return
		}
		if l.Time.After(*after) {
			*after = l.Time
		}
		send(logEvent{line: l})
	}
}

func (s *server) readContainer(name string) logReader {
	return func(ctx context.Context, after *time.Time, send func(logEvent)) error {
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
		return logs.Read(body, name, ct.Tty, newerThan(after, send))
	}
}

func (s *server) readUnit(unit string) logReader {
	return func(ctx context.Context, after *time.Time, send func(logEvent)) error {
		return logs.Journal(ctx, s.HostRoot, unit, logTail, *after, newerThan(after, send))
	}
}

func (s *server) readFile(name string) logReader {
	return func(ctx context.Context, after *time.Time, send func(logEvent)) error {
		tail := logTail
		if !after.IsZero() {
			tail = 0 // al reconectar no se repiten las últimas líneas
		}
		return logs.TailFile(ctx, filepath.Join(s.HostRoot, name), tail, func(l logs.Line) {
			// El id es la hora de lectura: la marca escrita en el archivo puede ser antigua y haría
			// repetir líneas de los contenedores al reconectar.
			now := time.Now()
			*after = now
			l.Container = name
			send(logEvent{line: l, id: now})
		})
	}
}

// logFiles son los archivos que cubren los globs, como rutas del servidor (sin HostRoot).
func (s *server) logFiles() []string {
	root := cmp.Or(s.HostRoot, "/")
	files := []string{}
	for _, g := range s.LogFiles {
		matches, _ := filepath.Glob(filepath.Join(root, g))
		for _, m := range matches {
			if info, err := os.Lstat(m); err != nil || !info.Mode().IsRegular() {
				continue
			}
			if rel, err := filepath.Rel(root, m); err == nil {
				files = append(files, "/"+rel)
			}
		}
	}
	slices.Sort(files)
	files = slices.Compact(files)
	return files[:min(len(files), maxLogFiles)]
}

// logSources lista los servicios y archivos que se pueden seguir; los contenedores salen de las métricas.
func (s *server) logSources(w http.ResponseWriter, r *http.Request) {
	res := struct {
		Units        []string `json:"units"`
		Files        []string `json:"files"`
		JournalError string   `json:"journal_error,omitempty"`
	}{Files: s.logFiles()}
	units, err := logs.Units(r.Context(), s.HostRoot)
	switch {
	case errors.Is(err, logs.ErrNoJournal):
		res.JournalError = err.Error()
	case err != nil:
		slog.Warn("no se pudo leer el journal", "error", err)
		res.JournalError = "no se pudo leer el journal"
	}
	res.Units = append([]string{}, units...)
	writeJSON(w, http.StatusOK, res)
}
