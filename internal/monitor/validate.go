package monitor

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"custos/internal/coded"
)

const (
	MinInterval = 20
	MaxInterval = 24 * 60 * 60
	MaxTimeout  = 60
	MaxRetries  = 10

	DefaultInterval = 60
	DefaultTimeout  = 10
	DefaultRetries  = 3
	DefaultRecover  = 1
	DefaultSlowMS   = 500
	DefaultCodes    = "200–299"
	DefaultCertDays = 14
)

var (
	hostRe      = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,253}$`)
	containerRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	serviceRe   = regexp.MustCompile(`^[A-Za-z0-9._/-]{0,200}$`)
)

// invalid admite como mucho un valor en el mensaje; viaja como parámetro "n".
func invalid(code, format string, args ...any) error {
	e := coded.New(code, fmt.Sprintf(format, args...))
	if len(args) == 1 {
		e.Params = map[string]any{"n": args[0]}
	}
	return fmt.Errorf("%w: %w", ErrInvalid, e)
}

// Normalize rellena los valores por defecto, deja solo las opciones que aplican al tipo y valida.
// Los errores llevan ErrInvalid y un mensaje en español listo para mostrar.
func (c *Config) Normalize() error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return invalid("name_required", "Ponle un nombre al monitor")
	}
	if len([]rune(c.Name)) > 80 {
		return invalid("name_too_long", "El nombre admite hasta 80 caracteres")
	}

	if c.IntervalS == 0 {
		c.IntervalS = DefaultInterval
	}
	if c.TimeoutS == 0 {
		c.TimeoutS = DefaultTimeout
	}
	if c.Retries == 0 {
		c.Retries = DefaultRetries
	}
	if c.RecoverAfter == 0 {
		c.RecoverAfter = DefaultRecover
	}
	if c.SlowMS == 0 {
		c.SlowMS = DefaultSlowMS
	}
	switch {
	case c.IntervalS < MinInterval || c.IntervalS > MaxInterval:
		return invalid("interval_range", "El intervalo debe estar entre %d s y 24 h", MinInterval)
	case c.TimeoutS < 1 || c.TimeoutS > MaxTimeout:
		return invalid("timeout_range", "El timeout debe estar entre 1 y %d s", MaxTimeout)
	case c.TimeoutS >= c.IntervalS:
		return invalid("timeout_over_interval", "El timeout debe ser menor que el intervalo")
	case c.Retries < 1 || c.Retries > MaxRetries:
		return invalid("retries_range", "Los reintentos deben estar entre 1 y %d", MaxRetries)
	case c.RecoverAfter < 1 || c.RecoverAfter > MaxRetries:
		return invalid("recover_range", "Los éxitos para recuperarse deben estar entre 1 y %d", MaxRetries)
	case c.SlowMS < 1:
		return invalid("invalid_slow", "El umbral de lentitud no es válido")
	}

	c.Target = strings.TrimSpace(c.Target)
	s := c.Settings
	c.Settings = Settings{} // solo sobrevive lo que aplica al tipo
	var err error
	switch c.Kind {
	case KindHTTP:
		err = c.normalizeHTTP(s)
	case KindTCP:
		err = c.normalizeTCP()
	case KindGRPC:
		err = c.normalizeGRPC(s)
	case KindPing:
		err = c.normalizePing()
	case KindDNS:
		err = c.normalizeDNS(s)
	case KindDocker:
		if !containerRe.MatchString(c.Target) {
			err = invalid("container_required", "Escribe el nombre o el ID del contenedor")
		}
	default:
		err = invalid("unknown_kind", "Tipo de monitor desconocido")
	}
	return err
}

func (c *Config) normalizeHTTP(s Settings) error {
	u, err := url.Parse(c.Target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return invalid("invalid_url", "La URL debe empezar por http:// o https:// e incluir un servidor")
	}
	s.Method = strings.ToUpper(strings.TrimSpace(s.Method))
	switch s.Method {
	case "":
		s.Method = "GET"
	case "GET", "HEAD", "POST":
	default:
		return invalid("invalid_method", "El método debe ser GET, HEAD o POST")
	}

	if strings.TrimSpace(s.AcceptedCodes) == "" {
		s.AcceptedCodes = DefaultCodes
	}
	ranges, err := ParseCodes(s.AcceptedCodes)
	if err != nil {
		return err
	}
	s.AcceptedCodes = formatCodes(ranges)

	s.Keyword = strings.TrimSpace(s.Keyword)
	if len([]rune(s.Keyword)) > 200 {
		return invalid("keyword_too_long", "La palabra clave admite hasta 200 caracteres")
	}
	if s.Keyword != "" && s.Method == "HEAD" {
		return invalid("keyword_with_head", "Con HEAD no hay cuerpo donde buscar la palabra clave")
	}

	if s.CertWarnDays < 0 || s.CertWarnDays > 365 {
		return invalid("invalid_cert_days", "Los días de aviso del certificado deben estar entre 0 y 365")
	}
	if u.Scheme != "https" {
		s.CertWarnDays = 0
		s.IgnoreTLS = false
	}

	c.Settings = Settings{
		Method: s.Method, AcceptedCodes: s.AcceptedCodes, Keyword: s.Keyword,
		FollowRedirects: s.FollowRedirects, IgnoreTLS: s.IgnoreTLS, CertWarnDays: s.CertWarnDays,
	}
	return nil
}

func (c *Config) normalizeTCP() error {
	host, port, err := net.SplitHostPort(c.Target)
	if err != nil || host == "" {
		return invalid("invalid_tcp_target", "Escribe el destino como servidor:puerto, por ejemplo 192.168.1.10:25565")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return invalid("invalid_port", "El puerto debe estar entre 1 y 65535")
	}
	if !hostRe.MatchString(host) {
		return invalid("invalid_host", "El servidor no es válido")
	}
	return nil
}

func (c *Config) normalizeGRPC(s Settings) error {
	if err := c.normalizeTCP(); err != nil {
		return err
	}
	service := strings.TrimSpace(s.GRPCService)
	if !serviceRe.MatchString(service) {
		return invalid("invalid_grpc_service", "El nombre del servicio gRPC no es válido")
	}
	c.Settings = Settings{GRPCService: service, GRPCTLS: s.GRPCTLS}
	if !s.GRPCTLS {
		return nil
	}
	if s.CertWarnDays < 0 || s.CertWarnDays > 365 {
		return invalid("invalid_cert_days", "Los días de aviso del certificado deben estar entre 0 y 365")
	}
	c.Settings.IgnoreTLS, c.Settings.CertWarnDays = s.IgnoreTLS, s.CertWarnDays
	return nil
}

func (c *Config) normalizePing() error {
	if !hostRe.MatchString(c.Target) {
		return invalid("invalid_ping_target", "Escribe un nombre de servidor o una IP")
	}
	return nil
}

func (c *Config) normalizeDNS(s Settings) error {
	if !hostRe.MatchString(c.Target) || strings.Contains(c.Target, ":") {
		return invalid("invalid_dns_name", "Escribe el nombre que se va a resolver, por ejemplo casa.lan")
	}
	s.RecordType = strings.ToUpper(strings.TrimSpace(s.RecordType))
	switch s.RecordType {
	case "":
		s.RecordType = "A"
	case "A", "AAAA", "CNAME", "TXT":
	default:
		return invalid("invalid_record_type", "El registro debe ser A, AAAA, CNAME o TXT")
	}

	server := strings.TrimSpace(s.DNSServer)
	if server != "" {
		host, port, err := net.SplitHostPort(server)
		if err != nil { // sin puerto
			host, port = strings.Trim(server, "[]"), "53"
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || !hostRe.MatchString(host) {
			return invalid("invalid_dns_server", "El servidor DNS no es válido (usa host o host:puerto)")
		}
		server = net.JoinHostPort(host, port)
	}
	s.Expected = strings.TrimSpace(s.Expected)
	if len(s.Expected) > 255 {
		return invalid("expected_too_long", "La respuesta esperada es demasiado larga")
	}
	c.Settings = Settings{DNSServer: server, RecordType: s.RecordType, Expected: s.Expected}
	return nil
}

// codeRange es un tramo de códigos HTTP aceptados, ambos extremos incluidos.
type codeRange struct{ lo, hi int }

// ParseCodes lee una lista como "200–299, 301". Acepta el guion normal, el medio y el largo.
func ParseCodes(s string) ([]codeRange, error) {
	var out []codeRange
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.NewReplacer("–", "-", "—", "-").Replace(part)
		loS, hiS, isRange := strings.Cut(part, "-")
		lo, err1 := strconv.Atoi(strings.TrimSpace(loS))
		hi, err2 := lo, error(nil)
		if isRange {
			hi, err2 = strconv.Atoi(strings.TrimSpace(hiS))
		}
		if err1 != nil || err2 != nil || lo < 100 || hi > 599 || lo > hi {
			return nil, invalid("invalid_codes", "Los códigos aceptados no son válidos (ejemplo: 200–299, 301)")
		}
		out = append(out, codeRange{lo, hi})
	}
	if len(out) == 0 {
		return nil, invalid("codes_required", "Indica al menos un código aceptado")
	}
	return out, nil
}

func formatCodes(rs []codeRange) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		if r.lo == r.hi {
			parts[i] = strconv.Itoa(r.lo)
		} else {
			parts[i] = fmt.Sprintf("%d–%d", r.lo, r.hi)
		}
	}
	return strings.Join(parts, ", ")
}

func codeAccepted(rs []codeRange, code int) bool {
	for _, r := range rs {
		if code >= r.lo && code <= r.hi {
			return true
		}
	}
	return false
}
