// Package monitor ejecuta los chequeos (HTTP, TCP, gRPC, ping, DNS y contenedor Docker), decide el estado de cada
// monitor y los agenda. No conoce la base de datos: el scheduler recibe un Recorder.
package monitor

import (
	"errors"
	"time"
)

// Kind es el tipo de monitor.
type Kind string

const (
	KindHTTP   Kind = "http"
	KindTCP    Kind = "tcp"
	KindPing   Kind = "ping"
	KindDNS    Kind = "dns"
	KindDocker Kind = "docker"
	KindGRPC   Kind = "grpc"
)

// Estados de un monitor.
const (
	StatusUnknown = ""        // todavía sin chequeos
	StatusUp      = "up"      // responde bien
	StatusSlow    = "slow"    // responde, pero sobre el umbral de lentitud
	StatusPending = "pending" // falló, pero aún no agota los reintentos
	StatusDown    = "down"    // agotó los reintentos
)

// Estados de un chequeo suelto (alimentan las barras).
const (
	CheckUp   = "up"
	CheckSlow = "slow"
	CheckDown = "down"
)

// Tipos de evento.
const (
	EventDown   = "down"
	EventUp     = "up"
	EventSlow   = "slow"
	EventNormal = "normal"
	EventCert   = "cert"
	// Circuit breaker.
	EventDegraded = "degraded"
	EventStable   = "stable"
)

// Settings son las opciones propias de cada tipo. Solo se rellenan las que aplican.
type Settings struct {
	Method          string `json:"method,omitempty"`           // http: GET, HEAD o POST
	AcceptedCodes   string `json:"accepted_codes,omitempty"`   // http: "200–299, 301"
	Keyword         string `json:"keyword,omitempty"`          // http: texto que debe aparecer en la respuesta
	FollowRedirects bool   `json:"follow_redirects,omitempty"` // http
	IgnoreTLS       bool   `json:"ignore_tls,omitempty"`       // http y grpc: acepta certificados autofirmados
	CertWarnDays    int    `json:"cert_warn_days,omitempty"`   // https y grpc con TLS: avisar si vence en menos de N días; 0 = no avisar
	DNSServer       string `json:"dns_server,omitempty"`       // dns: host[:puerto]; vacío = el del sistema
	RecordType      string `json:"record_type,omitempty"`      // dns: A, AAAA, CNAME o TXT
	Expected        string `json:"expected,omitempty"`         // dns: respuesta que debe aparecer
	GRPCService     string `json:"grpc_service,omitempty"`     // grpc: servicio a consultar; vacío = el servidor entero
	GRPCTLS         bool   `json:"grpc_tls,omitempty"`         // grpc: conectar con TLS
}

// Config es la definición de un monitor. También es el cuerpo que acepta la API al crear o editar.
type Config struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Kind         Kind     `json:"kind"`
	Target       string   `json:"target"`
	Settings     Settings `json:"settings"`
	IntervalS    int      `json:"interval_s"`
	TimeoutS     int      `json:"timeout_s"`
	Retries      int      `json:"retries"`       // fallos seguidos antes de pasar a caído (y avisar)
	RecoverAfter int      `json:"recover_after"` // éxitos seguidos para salir de caído
	SlowMS       int      `json:"slow_ms"`       // respuesta sobre este valor = lento
	Paused       bool     `json:"paused"`
}

// State es lo que se sabe de un monitor tras sus chequeos. Se guarda para sobrevivir a un reinicio.
type State struct {
	Status        string     `json:"status"`
	FailStreak    int        `json:"fail_streak"`
	OkStreak      int        `json:"ok_streak"`
	Since         time.Time  `json:"since"` // desde cuándo tiene este estado
	CertWarn      bool       `json:"cert_warn"`
	CertExpires   *time.Time `json:"cert_expires,omitempty"`
	LastCheckAt   time.Time  `json:"last_check_at"`
	LastLatencyMS float64    `json:"last_latency_ms"`
	LastMessage   string     `json:"last_message"`
	Degraded      bool       `json:"degraded"`
	RecentFails   uint64     `json:"recent_fails"` // ventana de chequeos: bit 0 = el último, 1 = falló
	RecentN       int        `json:"recent_n"`     // chequeos que hay en la ventana, hasta 64
}

// Monitor junta la definición con su estado.
type Monitor struct {
	Config
	State State `json:"state"`
}

// Phase es un tramo del desglose de tiempos de "Probar ahora".
type Phase struct {
	Label   string  `json:"label"`
	StartMS float64 `json:"start_ms"`
	MS      float64 `json:"ms"`
}

// Result es lo que devuelve un chequeo.
type Result struct {
	OK          bool       `json:"ok"`
	LatencyMS   float64    `json:"latency_ms"` // 0 si el tipo no mide tiempo de respuesta
	Message     string     `json:"message"`    // "HTTP 200", "Puerto abierto", o la causa del fallo
	Meta        string     `json:"meta,omitempty"`
	Phases      []Phase    `json:"phases"`
	Raw         string     `json:"raw,omitempty"`
	CertExpires *time.Time `json:"cert_expires,omitempty"`
}

// Check es un chequeo ya evaluado, listo para guardarse.
type Check struct {
	MonitorID int64
	TS        time.Time
	Status    string // up, slow o down
	OK        bool   // cuenta como "arriba" en el uptime
	LatencyMS float64
	Message   string
}

// Event es un cambio de estado que merece quedar registrado.
type Event struct {
	ID        int64     `json:"id"`
	MonitorID int64     `json:"monitor_id"`
	TS        time.Time `json:"ts"`
	Kind      string    `json:"kind"`
	Message   string    `json:"message"`
}

// ErrInvalid envuelve los errores de validación: su texto está en español y se muestra tal cual.
var ErrInvalid = errors.New("monitor no válido")
