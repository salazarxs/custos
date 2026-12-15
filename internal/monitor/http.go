package monitor

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"time"
)

const (
	maxBodyRead = 1 << 20 // se lee como mucho 1 MiB de la respuesta, para buscar la palabra clave
	maxRawBody  = 2 << 10 // y se muestran 2 KiB en "Probar ahora"
	maxRedirect = 10
)

func checkHTTP(ctx context.Context, cfg Config) Result {
	s := cfg.Settings
	codes, err := ParseCodes(orDefault(s.AcceptedCodes, DefaultCodes))
	if err != nil {
		return fail("los códigos aceptados no son válidos", time.Time{}, nil)
	}

	var t httpTimes
	trace := &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { t.dnsStart = time.Now() },
		DNSDone:              func(httptrace.DNSDoneInfo) { t.dnsEnd = time.Now() },
		ConnectStart:         func(_, _ string) { t.connStart = time.Now() },
		ConnectDone:          func(_, _ string, _ error) { t.connEnd = time.Now() },
		TLSHandshakeStart:    func() { t.tlsStart = time.Now() },
		TLSHandshakeDone:     func(tls.ConnectionState, error) { t.tlsEnd = time.Now() },
		GotFirstResponseByte: func() { t.firstByte = time.Now() },
	}

	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), orDefault(s.Method, "GET"), cfg.Target, nil)
	if err != nil {
		return fail("la URL no es válida", time.Time{}, nil)
	}
	req.Header.Set("User-Agent", "Custos")

	client := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true, // cada chequeo mide una conexión nueva
			ForceAttemptHTTP2: true,
			TLSClientConfig:   &tls.Config{InsecureSkipVerify: s.IgnoreTLS}, //nolint:gosec // opción explícita del monitor
			// Sin Proxy: se vigila la red local, no se pasa por el proxy del entorno.
			DialContext: (&net.Dialer{}).DialContext,
		},
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if !s.FollowRedirects {
				return http.ErrUseLastResponse
			}
			if len(via) >= maxRedirect {
				return fmt.Errorf("demasiadas redirecciones")
			}
			return nil
		},
	}
	defer client.CloseIdleConnections()

	start := time.Now()
	t.start = start
	resp, err := client.Do(req)
	if err != nil {
		return fail(describeError(err, cfg.TimeoutS), start, t.phases(time.Now()))
	}
	defer resp.Body.Close()

	// El cuerpo se lee con tope: un servidor que responde sin fin no agota la memoria ni el timeout.
	var body []byte
	var readErr error
	if req.Method != http.MethodHead {
		body, readErr = io.ReadAll(io.LimitReader(resp.Body, maxBodyRead))
	}
	end := time.Now()
	total := end.Sub(start)

	res := Result{
		LatencyMS: ms(total),
		Phases:    t.phases(end),
		Raw:       rawResponse(resp, body),
	}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		exp := resp.TLS.PeerCertificates[0].NotAfter.UTC()
		res.CertExpires = &exp
		res.Meta = tlsMeta(resp.TLS.Version, exp)
	}

	switch {
	case readErr != nil:
		res.Message = describeError(readErr, cfg.TimeoutS)
	case !codeAccepted(codes, resp.StatusCode):
		res.Message = "HTTP " + resp.Status
	case s.Keyword != "" && !bytes.Contains(body, []byte(s.Keyword)):
		res.Message = fmt.Sprintf("no se encontró la palabra clave %q", s.Keyword)
	default:
		res.OK = true
		res.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return res
}

// httpTimes recoge los instantes de httptrace. Con redirecciones se queda con los de la última conexión.
type httpTimes struct {
	start, dnsStart, dnsEnd, connStart, connEnd, tlsStart, tlsEnd, firstByte time.Time
}

// phases reparte el tiempo total en DNS, conexión, TLS y respuesta, uno a continuación del otro.
func (t *httpTimes) phases(end time.Time) []Phase {
	span := func(a, b time.Time) time.Duration {
		if a.IsZero() || b.IsZero() || b.Before(a) {
			return 0
		}
		return b.Sub(a)
	}
	dns := span(t.dnsStart, t.dnsEnd)
	conn := span(t.connStart, t.connEnd)
	tlsd := span(t.tlsStart, t.tlsEnd)
	rest := max(end.Sub(t.start)-dns-conn-tlsd, 0)

	out := []Phase{{Label: "DNS", MS: ms(dns)}, {Label: "Conexión", MS: ms(conn)}}
	if !t.tlsStart.IsZero() {
		out = append(out, Phase{Label: "TLS", MS: ms(tlsd)})
	}
	out = append(out, Phase{Label: "Respuesta", MS: ms(rest)})
	return layout(out)
}

// layout fija el inicio de cada fase como la suma de las anteriores.
func layout(ps []Phase) []Phase {
	var at float64
	for i := range ps {
		ps[i].StartMS = at
		at += ps[i].MS
	}
	return ps
}

func tlsMeta(version uint16, exp time.Time) string {
	days := int(time.Until(exp).Hours() / 24)
	cert := fmt.Sprintf("certificado válido %d d más", days)
	if days < 0 {
		cert = "certificado vencido"
	}
	return cert + " · " + tlsVersion(version)
}

func tlsVersion(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	}
	return "TLS"
}

// rawResponse arma el texto de "Probar ahora": línea de estado, encabezados y el comienzo del cuerpo.
func rawResponse(resp *http.Response, body []byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", resp.Proto, resp.Status)
	var h bytes.Buffer
	_ = resp.Header.Write(&h)
	b.WriteString(truncate(sanitize(h.String()), maxRawBody))
	if len(body) > 0 {
		b.WriteString("\n")
		b.WriteString(truncate(sanitize(string(body[:min(len(body), maxRawBody)])), maxRawBody))
	}
	return b.String()
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
