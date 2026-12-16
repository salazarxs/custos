// Package docker es un cliente mínimo de la API de Docker sobre el socket Unix.
// Solo implementa lo que Custos necesita (inspeccionar, listar y leer logs) para no arrastrar el SDK completo.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DefaultHost es el socket por defecto.
const DefaultHost = "unix:///var/run/docker.sock"

const maxBody = 8 << 20 // 8 MiB: una lista de contenedores grande cabe de sobra

var (
	// ErrNotFound indica que el contenedor no existe.
	ErrNotFound = errors.New("el contenedor no existe")
	// ErrUnavailable indica que no se pudo hablar con Docker. Su texto ya está pensado para mostrarse.
	ErrUnavailable = errors.New("no se pudo conectar con Docker")
)

// Container es lo que Custos necesita saber de un contenedor.
type Container struct {
	ID           string
	Name         string
	Pid          int    // 0 si no está en ejecución
	NetworkMode  string // "host" si comparte la red del servidor
	Tty          bool   // con TTY el flujo de logs llega sin cabeceras de multiplexado
	Status       string // running, exited, restarting, paused...
	Health       string // "" si no tiene healthcheck; healthy, unhealthy o starting
	RestartCount int
	StartedAt    time.Time
}

// Client habla con el daemon por un socket Unix.
type Client struct {
	socket string
	http   *http.Client
}

// ParseHost valida un valor de DOCKER_HOST y devuelve la ruta del socket. Solo se admite unix://.
func ParseHost(host string) (string, error) {
	path, ok := strings.CutPrefix(host, "unix://")
	if !ok || path == "" {
		return "", fmt.Errorf("DOCKER_HOST inválido: %q (solo se admite unix:///ruta/al/socket)", host)
	}
	return path, nil
}

// New crea el cliente. No se conecta hasta la primera llamada, así Custos arranca aunque Docker no esté.
func New(host string) (*Client, error) {
	socket, err := ParseHost(host)
	if err != nil {
		return nil, err
	}
	return &Client{
		socket: socket,
		http: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socket)
			},
			DisableKeepAlives: true,
		}},
	}, nil
}

type inspectResponse struct {
	ID           string `json:"Id"`
	Name         string `json:"Name"`
	RestartCount int    `json:"RestartCount"`
	Config       struct {
		Tty bool `json:"Tty"`
	} `json:"Config"`
	HostConfig struct {
		NetworkMode string `json:"NetworkMode"`
	} `json:"HostConfig"`
	State struct {
		Status    string `json:"Status"`
		Pid       int    `json:"Pid"`
		StartedAt string `json:"StartedAt"`
		Health    *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
}

// Inspect devuelve el estado de un contenedor por nombre o ID.
func (c *Client) Inspect(ctx context.Context, name string) (Container, error) {
	var out inspectResponse
	if err := c.get(ctx, "/containers/"+url.PathEscape(name)+"/json", &out); err != nil {
		return Container{}, err
	}
	ct := Container{
		ID:           out.ID,
		Pid:          out.State.Pid,
		NetworkMode:  out.HostConfig.NetworkMode,
		Tty:          out.Config.Tty,
		Name:         strings.TrimPrefix(out.Name, "/"),
		Status:       out.State.Status,
		RestartCount: out.RestartCount,
	}
	if out.State.Health != nil {
		ct.Health = out.State.Health.Status
	}
	if t, err := time.Parse(time.RFC3339Nano, out.State.StartedAt); err == nil && !t.IsZero() && t.Year() > 1 {
		ct.StartedAt = t
	}
	return ct, nil
}

// Logs abre el flujo en directo de un contenedor: las últimas tail líneas o, con since (segundos Unix,
// admite decimales), todo lo posterior. Cada línea lleva su marca de tiempo. El flujo termina cuando el
// contenedor se detiene o se cancela ctx; quien llama debe cerrarlo.
func (c *Client) Logs(ctx context.Context, name string, tail int, since string) (io.ReadCloser, error) {
	q := url.Values{"follow": {"1"}, "stdout": {"1"}, "stderr": {"1"}, "timestamps": {"1"}, "tail": {strconv.Itoa(tail)}}
	if since != "" {
		q.Set("since", since)
		q.Set("tail", "all")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/"+url.PathEscape(name)+"/logs?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, c.dialError(err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("%w: Docker respondió %s", ErrUnavailable, res.Status)
	}
	return res.Body, nil
}

// Summary es una fila de la lista de contenedores.
type Summary struct {
	ID    string
	Name  string
	Image string
	State string // running, exited, restarting, paused...
}

// ListAll devuelve todos los contenedores, también los detenidos.
func (c *Client) ListAll(ctx context.Context) ([]Summary, error) {
	var out []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
		Image string   `json:"Image"`
		State string   `json:"State"`
	}
	if err := c.get(ctx, "/containers/json?all=1", &out); err != nil {
		return nil, err
	}
	list := make([]Summary, 0, len(out))
	for _, ct := range out {
		if len(ct.Names) > 0 {
			list = append(list, Summary{ID: ct.ID, Name: strings.TrimPrefix(ct.Names[0], "/"), Image: ct.Image, State: ct.State})
		}
	}
	return list, nil
}

// List devuelve los nombres de todos los contenedores, también los detenidos.
func (c *Client) List(ctx context.Context) ([]string, error) {
	all, err := c.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(all))
	for i, ct := range all {
		names[i] = ct.Name
	}
	return names, nil
}

func (c *Client) get(ctx context.Context, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return c.dialError(err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return c.dialError(err)
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode >= 300:
		return fmt.Errorf("%w: Docker respondió %s", ErrUnavailable, res.Status)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("%w: respuesta no válida", ErrUnavailable)
	}
	return nil
}

// dialError traduce los fallos de conexión a mensajes que dicen qué hacer. Los timeouts del contexto se dejan pasar.
func (c *Client) dialError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EACCES):
		return fmt.Errorf("%w: sin permiso para leer el socket %s (añade el grupo docker al contenedor de Custos)", ErrUnavailable, c.socket)
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%w: no hay un socket de Docker en %s", ErrUnavailable, c.socket)
	}
	return fmt.Errorf("%w: %v", ErrUnavailable, err)
}
