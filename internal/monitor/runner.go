package monitor

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"custos/internal/docker"
)

// DockerInspector es lo que el chequeo de contenedores necesita de Docker.
type DockerInspector interface {
	Inspect(ctx context.Context, name string) (docker.Container, error)
}

// Runner ejecuta un chequeo según el tipo del monitor.
type Runner struct {
	Docker DockerInspector
}

// Run ejecuta el chequeo con el timeout del monitor. Nunca entra en pánico: un fallo interno es un resultado caído.
func (r Runner) Run(ctx context.Context, cfg Config) (res Result) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutS)*time.Second)
	defer cancel()

	defer func() {
		if p := recover(); p != nil {
			res = fail("error interno del chequeo", time.Time{}, nil)
		}
	}()

	switch cfg.Kind {
	case KindHTTP:
		return checkHTTP(ctx, cfg)
	case KindTCP:
		return checkTCP(ctx, cfg)
	case KindGRPC:
		return checkGRPC(ctx, cfg)
	case KindPing:
		return checkPing(ctx, cfg)
	case KindDNS:
		return checkDNS(ctx, cfg)
	case KindDocker:
		return r.checkDocker(ctx, cfg)
	}
	return fail("tipo de monitor desconocido", time.Time{}, nil)
}

// fail arma un resultado caído. start, si no es cero, fija la latencia; phases conserva lo medido hasta el fallo.
func fail(message string, start time.Time, phases []Phase) Result {
	res := Result{Message: message, Phases: phases}
	if res.Phases == nil {
		res.Phases = []Phase{}
	}
	return res
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// describeError convierte un error de red en una causa corta y en español.
func describeError(err error, timeoutS int) string {
	var (
		dnsErr     *net.DNSError
		unknownCA  x509.UnknownAuthorityError
		hostErr    x509.HostnameError
		invalidErr x509.CertificateInvalidError
		urlErr     *url.Error
	)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("timeout de %d s", timeoutS)
	case errors.Is(err, context.Canceled):
		return "chequeo cancelado"
	case errors.As(err, &dnsErr):
		if dnsErr.IsTimeout {
			return fmt.Sprintf("timeout de %d s", timeoutS)
		}
		if dnsErr.IsNotFound {
			return "el nombre no existe"
		}
		if strings.Contains(dnsErr.Err, "refused") || strings.Contains(dnsErr.Err, "unreachable") {
			return "el servidor DNS no responde"
		}
		return "fallo de DNS"
	case errors.As(err, &unknownCA):
		return "certificado no confiable (autofirmado o de una CA desconocida)"
	case errors.As(err, &hostErr):
		return "el certificado no corresponde a este nombre"
	case errors.As(err, &invalidErr):
		if invalidErr.Reason == x509.Expired {
			return "certificado vencido"
		}
		return "certificado no válido"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "conexión rechazada"
	case errors.Is(err, syscall.ECONNRESET):
		return "conexión reiniciada por el servidor"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "servidor inalcanzable"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Sprintf("timeout de %d s", timeoutS)
	}
	if errors.As(err, &urlErr) {
		return describeError(urlErr.Err, timeoutS)
	}
	return truncate(sanitize(err.Error()), 160)
}

// sanitize deja texto imprimible y UTF-8 válido: lo que viene de la red no se guarda ni se muestra sin limpiar.
func sanitize(s string) string {
	s = strings.ToValidUTF8(s, "�")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}
