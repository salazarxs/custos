package monitor

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"time"
)

// servingStatus son los valores de grpc.health.v1.HealthCheckResponse.ServingStatus.
var servingStatus = []string{"UNKNOWN", "SERVING", "NOT_SERVING", "SERVICE_UNKNOWN"}

// checkGRPC llama a grpc.health.v1.Health/Check. El protocolo se escribe a mano sobre HTTP/2 para no cargar
// con google.golang.org/grpc: son dos mensajes protobuf de un solo campo.
func checkGRPC(ctx context.Context, cfg Config) Result {
	s := cfg.Settings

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

	scheme, protocols := "http", new(http.Protocols)
	if s.GRPCTLS {
		scheme = "https"
		protocols.SetHTTP2(true)
	} else {
		protocols.SetUnencryptedHTTP2(true)
	}

	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost,
		scheme+"://"+cfg.Target+"/grpc.health.v1.Health/Check", bytes.NewReader(healthRequest(s.GRPCService)))
	if err != nil {
		return fail("el destino no es válido", time.Time{}, nil)
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	req.Header.Set("User-Agent", "Custos")

	transport := &http.Transport{
		Protocols:         protocols,
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: s.IgnoreTLS}, //nolint:gosec // opción explícita del monitor
		DialContext:       (&net.Dialer{}).DialContext,
	}
	defer transport.CloseIdleConnections()

	start := time.Now()
	t.start = start
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return fail(describeError(err, cfg.TimeoutS), start, t.phases(time.Now()))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyRead))
	end := time.Now()

	res := Result{LatencyMS: ms(end.Sub(start)), Phases: t.phases(end)}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		exp := resp.TLS.PeerCertificates[0].NotAfter.UTC()
		res.CertExpires = &exp
		res.Meta = tlsMeta(resp.TLS.Version, exp)
	}

	// Una respuesta sin mensaje (solo error) trae grpc-status en los encabezados y no en el trailer.
	code, msg := resp.Trailer.Get("Grpc-Status"), resp.Trailer.Get("Grpc-Message")
	if code == "" {
		code, msg = resp.Header.Get("Grpc-Status"), resp.Header.Get("Grpc-Message")
	}
	res.Raw = truncate(sanitize(fmt.Sprintf("%s %s\ngrpc-status: %s\ngrpc-message: %s", resp.Proto, resp.Status, code, msg)), maxRawBody)

	switch {
	case readErr != nil:
		res.Message = describeError(readErr, cfg.TimeoutS)
	case resp.StatusCode != http.StatusOK:
		res.Message = "HTTP " + resp.Status
	case code == "":
		res.Message = "la respuesta no es gRPC"
	case code == "12":
		res.Message = "el servidor no implementa grpc.health.v1"
	case code == "5":
		res.Message = "el servidor no conoce ese servicio"
	case code != "0":
		if decoded, err := url.PathUnescape(msg); err == nil {
			msg = decoded
		}
		res.Message = truncate(sanitize("gRPC status "+code+": "+msg), 160)
	default:
		status, ok := healthStatus(body)
		if !ok {
			res.Message = "respuesta gRPC no válida"
			break
		}
		res.OK = status == 1
		res.Message = fmt.Sprintf("estado %d", status)
		if status < uint64(len(servingStatus)) {
			res.Message = servingStatus[status]
		}
		res.Raw += "\nstatus: " + res.Message
	}
	return res
}

// healthRequest arma la trama gRPC (sin comprimir, largo en 4 bytes) con HealthCheckRequest{service = 1}.
func healthRequest(service string) []byte {
	var msg []byte
	if service != "" {
		msg = binary.AppendUvarint([]byte{0x0a}, uint64(len(service)))
		msg = append(msg, service...)
	}
	return append(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(msg))), msg...)
}

// healthStatus lee el campo 1 de HealthCheckResponse; protobuf omite el 0 (UNKNOWN).
func healthStatus(frame []byte) (uint64, bool) {
	if len(frame) < 5 || frame[0] != 0 || uint64(binary.BigEndian.Uint32(frame[1:5])) != uint64(len(frame)-5) {
		return 0, false
	}
	msg := frame[5:]
	if len(msg) == 0 {
		return 0, true
	}
	v, n := binary.Uvarint(msg[1:])
	return v, msg[0] == 0x08 && n > 0
}
