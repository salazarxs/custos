package monitor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"custos/internal/docker"
)

func httpCfg(url string) Config {
	c := Config{Name: "t", Kind: KindHTTP, Target: url, TimeoutS: 5, IntervalS: 60, Retries: 3}
	if err := c.Normalize(); err != nil {
		panic(err)
	}
	return c
}

func run(cfg Config) Result { return Runner{}.Run(context.Background(), cfg) }

func TestHTTPOk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "Custos" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		fmt.Fprint(w, "<title>Vaultwarden Web</title>")
	}))
	defer srv.Close()

	res := run(httpCfg(srv.URL))
	if !res.OK || res.Message != "HTTP 200" {
		t.Fatalf("res = %+v", res)
	}
	if res.LatencyMS <= 0 {
		t.Errorf("LatencyMS = %v", res.LatencyMS)
	}
	labels := []string{}
	for _, p := range res.Phases {
		labels = append(labels, p.Label)
	}
	if strings.Join(labels, ",") != "DNS,Conexión,Respuesta" {
		t.Errorf("fases = %v", labels)
	}
	if !strings.Contains(res.Raw, "200 OK") || !strings.Contains(res.Raw, "Vaultwarden Web") {
		t.Errorf("Raw = %q", res.Raw)
	}
}

func TestHTTPBadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "x", http.StatusBadGateway)
	}))
	defer srv.Close()

	res := run(httpCfg(srv.URL))
	if res.OK || res.Message != "HTTP 502 Bad Gateway" {
		t.Errorf("res = %+v", res)
	}
}

func TestHTTPAcceptedCodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer srv.Close()

	c := httpCfg(srv.URL)
	c.Settings.AcceptedCodes = "200–299, 404"
	if res := run(c); !res.OK {
		t.Errorf("404 está en la lista de aceptados: %+v", res)
	}
}

func TestHTTPKeyword(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hola Bitwarden") }))
	defer srv.Close()

	c := httpCfg(srv.URL)
	c.Settings.Keyword = "Bitwarden"
	if res := run(c); !res.OK {
		t.Errorf("la palabra está: %+v", res)
	}
	c.Settings.Keyword = "Otra"
	if res := run(c); res.OK || !strings.Contains(res.Message, "palabra clave") {
		t.Errorf("la palabra no está: %+v", res)
	}
}

func TestHTTPRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/final" {
			fmt.Fprint(w, "ok")
			return
		}
		http.Redirect(w, r, "/final", http.StatusFound)
	}))
	defer srv.Close()

	c := httpCfg(srv.URL)
	if res := run(c); res.OK || res.Message != "HTTP 302 Found" {
		t.Errorf("sin seguir redirecciones el 302 no es éxito: %+v", res)
	}
	c.Settings.FollowRedirects = true
	if res := run(c); !res.OK {
		t.Errorf("siguiendo redirecciones debe dar 200: %+v", res)
	}
}

func TestHTTPTimeoutOnSlowHeaders(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	c := httpCfg(srv.URL)
	c.TimeoutS = 1
	start := time.Now()
	res := run(c)
	if res.OK || res.Message != "timeout de 1 s" {
		t.Errorf("res = %+v", res)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("tardó %v, el timeout es 1 s", d)
	}
}

// Un servidor que responde y nunca termina el cuerpo no debe colgar el chequeo más allá del timeout.
func TestHTTPTimeoutWhileBodyDrips(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	c := httpCfg(srv.URL)
	c.TimeoutS = 1
	start := time.Now()
	res := run(c)
	if res.OK || res.Message != "timeout de 1 s" {
		t.Errorf("res = %+v", res)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("tardó %v", d)
	}
}

// Una respuesta enorme se corta a 1 MiB y la palabra clave se busca solo ahí.
func TestHTTPReadsAtMostOneMiB(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat("a", 64<<10))
		for i := 0; i < 64; i++ { // 4 MiB
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
		fmt.Fprint(w, "AL-FINAL")
	}))
	defer srv.Close()

	c := httpCfg(srv.URL)
	c.Settings.Keyword = "AL-FINAL"
	res := run(c)
	if res.OK {
		t.Errorf("la palabra está pasado el límite de lectura: no debe encontrarse. res = %+v", res)
	}
	if len(res.Raw) > 8<<10 {
		t.Errorf("Raw mide %d bytes, debe estar acotado", len(res.Raw))
	}
}

func TestHTTPConnectionRefused(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()

	res := run(httpCfg("http://" + addr))
	if res.OK || res.Message != "conexión rechazada" {
		t.Errorf("res = %+v", res)
	}
}

func TestHTTPSCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer srv.Close()

	c := httpCfg(srv.URL)
	res := run(c)
	if res.OK || !strings.Contains(res.Message, "certificado") {
		t.Errorf("el certificado de prueba no es confiable, res = %+v", res)
	}

	c.Settings.IgnoreTLS = true
	c.Settings.CertWarnDays = 14
	res = run(c)
	if !res.OK {
		t.Fatalf("res = %+v", res)
	}
	if res.CertExpires == nil || !res.CertExpires.After(time.Now()) {
		t.Errorf("CertExpires = %v", res.CertExpires)
	}
	if !strings.Contains(res.Meta, "TLS 1.3") || !strings.Contains(res.Meta, "certificado válido") {
		t.Errorf("Meta = %q", res.Meta)
	}
	hasTLS := false
	for _, p := range res.Phases {
		hasTLS = hasTLS || p.Label == "TLS"
	}
	if !hasTLS {
		t.Errorf("falta la fase TLS: %+v", res.Phases)
	}
}

func TestTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	c := Config{Name: "t", Kind: KindTCP, Target: ln.Addr().String(), TimeoutS: 2}
	res := run(c)
	if !res.OK || res.Message != "Puerto abierto" || len(res.Phases) != 2 {
		t.Fatalf("res = %+v", res)
	}

	ln.Close()
	res = run(c)
	if res.OK || res.Message != "conexión rechazada" {
		t.Errorf("con el puerto cerrado: %+v", res)
	}
}

func TestTCPUnresolvableHost(t *testing.T) {
	res := run(Config{Kind: KindTCP, Target: "no-existe.invalid:80", TimeoutS: 3})
	if res.OK {
		t.Errorf("res = %+v", res)
	}
}

// fakeDNS responde a todas las consultas A con la IP dada.
func fakeDNS(t *testing.T, answer string) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var q dnsmessage.Message
			if q.Unpack(buf[:n]) != nil || len(q.Questions) == 0 {
				continue
			}
			resp := dnsmessage.Message{
				Header:    dnsmessage.Header{ID: q.ID, Response: true, Authoritative: true, RecursionAvailable: true},
				Questions: q.Questions,
			}
			if q.Questions[0].Type == dnsmessage.TypeA {
				var ip [4]byte
				copy(ip[:], net.ParseIP(answer).To4())
				resp.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
					Body:   &dnsmessage.AResource{A: ip},
				}}
			}
			out, _ := resp.Pack()
			pc.WriteTo(out, addr)
		}
	}()
	return pc.LocalAddr().String()
}

func TestDNS(t *testing.T) {
	server := fakeDNS(t, "192.168.1.10")
	c := Config{Name: "t", Kind: KindDNS, Target: "casa.lan", TimeoutS: 3,
		Settings: Settings{DNSServer: server, RecordType: "A", Expected: "192.168.1.10"}}

	res := run(c)
	if !res.OK || res.Message != "A 192.168.1.10" || res.Meta != "coincide con la respuesta esperada" {
		t.Fatalf("res = %+v", res)
	}
	if !strings.Contains(res.Raw, "casa.lan.  IN  A  192.168.1.10") || !strings.Contains(res.Raw, server) {
		t.Errorf("Raw = %q", res.Raw)
	}

	c.Settings.Expected = "10.0.0.1"
	res = run(c)
	if res.OK || !strings.Contains(res.Message, "no incluye") {
		t.Errorf("respuesta distinta de la esperada: %+v", res)
	}

	c.Settings.Expected = ""
	if res := run(c); !res.OK {
		t.Errorf("sin respuesta esperada basta con que resuelva: %+v", res)
	}
}

func TestDNSServerDown(t *testing.T) {
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	addr := pc.LocalAddr().String()
	pc.Close()

	c := Config{Kind: KindDNS, Target: "casa.lan", TimeoutS: 1, Settings: Settings{DNSServer: addr, RecordType: "A"}}
	start := time.Now()
	res := run(c)
	if res.OK {
		t.Errorf("res = %+v", res)
	}
	if time.Since(start) > 4*time.Second {
		t.Errorf("tardó %v", time.Since(start))
	}
}

type fakeDocker struct {
	ct  docker.Container
	err error
}

func (f fakeDocker) Inspect(context.Context, string) (docker.Container, error) { return f.ct, f.err }

func dockerResult(f fakeDocker) Result {
	c := Config{Name: "t", Kind: KindDocker, Target: "nginx", TimeoutS: 2}
	return Runner{Docker: f}.Run(context.Background(), c)
}

func TestDockerStates(t *testing.T) {
	started := time.Now().Add(-6 * 24 * time.Hour)
	cases := []struct {
		name    string
		f       fakeDocker
		ok      bool
		message string
	}{
		{"sano", fakeDocker{ct: docker.Container{Status: "running", Health: "healthy", StartedAt: started, RestartCount: 1}}, true, "running · healthy"},
		{"sin healthcheck", fakeDocker{ct: docker.Container{Status: "running"}}, true, "running"},
		{"starting cuenta como arriba", fakeDocker{ct: docker.Container{Status: "running", Health: "starting"}}, true, "running · starting"},
		{"unhealthy", fakeDocker{ct: docker.Container{Status: "running", Health: "unhealthy"}}, false, "healthcheck unhealthy"},
		{"detenido", fakeDocker{ct: docker.Container{Status: "exited"}}, false, "estado exited"},
		{"reiniciando", fakeDocker{ct: docker.Container{Status: "restarting"}}, false, "estado restarting"},
		{"no existe", fakeDocker{err: docker.ErrNotFound}, false, "el contenedor nginx no existe"},
		{"sin socket", fakeDocker{err: fmt.Errorf("%w: no hay un socket de Docker en /x", docker.ErrUnavailable)}, false, "no hay un socket de Docker en /x"},
	}
	for _, tc := range cases {
		res := dockerResult(tc.f)
		if res.OK != tc.ok || res.Message != tc.message {
			t.Errorf("%s: OK=%v Message=%q, quería %v %q", tc.name, res.OK, res.Message, tc.ok, tc.message)
		}
		if res.LatencyMS != 0 {
			t.Errorf("%s: Docker no informa tiempo de respuesta, LatencyMS = %v", tc.name, res.LatencyMS)
		}
	}

	res := dockerResult(cases[0].f)
	if res.Meta != "arriba hace 6 d · 1 reinicio" {
		t.Errorf("Meta = %q", res.Meta)
	}
}

func TestDockerWithoutClient(t *testing.T) {
	res := Runner{}.Run(context.Background(), Config{Kind: KindDocker, Target: "x", TimeoutS: 1})
	if res.OK {
		t.Errorf("res = %+v", res)
	}
}

type panicDocker struct{}

func (panicDocker) Inspect(context.Context, string) (docker.Container, error) { panic("boom") }

func TestRunRecoversFromPanics(t *testing.T) {
	res := Runner{Docker: panicDocker{}}.Run(context.Background(), Config{Kind: KindDocker, Target: "x", TimeoutS: 1})
	if res.OK || res.Message != "error interno del chequeo" {
		t.Errorf("res = %+v", res)
	}
}

func TestPingLoopback(t *testing.T) {
	res := run(Config{Name: "t", Kind: KindPing, Target: "127.0.0.1", TimeoutS: 5})
	if strings.HasPrefix(res.Message, "sin permiso") {
		t.Skip("este entorno no permite ICMP (net.ipv4.ping_group_range)")
	}
	if !res.OK || res.Message != "4 de 4" || len(res.Phases) != 4 {
		t.Fatalf("res = %+v", res)
	}
	if res.Meta != "sin pérdida de paquetes" {
		t.Errorf("Meta = %q", res.Meta)
	}
}

func TestPingNeverPanicsOnBadHost(t *testing.T) {
	res := run(Config{Kind: KindPing, Target: "no-existe.invalid", TimeoutS: 3})
	if res.OK {
		t.Errorf("res = %+v", res)
	}
}

func TestDescribeErrorTimeouts(t *testing.T) {
	if got := describeError(context.DeadlineExceeded, 10); got != "timeout de 10 s" {
		t.Errorf("got %q", got)
	}
	if got := describeError(fmt.Errorf("x: %w", context.DeadlineExceeded), 3); got != "timeout de 3 s" {
		t.Errorf("got %q", got)
	}
	if got := describeError(errors.New("raro\x00\x1b[31m"), 3); strings.ContainsAny(got, "\x00\x1b") {
		t.Errorf("got %q, debe limpiar caracteres de control", got)
	}
}

// grpcServer imita grpc.health.v1: responde el estado dado, o solo el código de error si no es "0".
func grpcServer(t *testing.T, useTLS bool, code string, status byte) Config {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.ProtoMajor != 2 || r.URL.Path != "/grpc.health.v1.Health/Check" || string(body) != "\x00\x00\x00\x00\x05\x0a\x03api" {
			t.Errorf("petición: %s %s %q", r.Proto, r.URL.Path, body)
		}
		w.Header().Set("Content-Type", "application/grpc")
		if code != "0" {
			w.Header().Set("Grpc-Status", code)
			return
		}
		w.Header().Set("Trailer", "Grpc-Status")
		_, _ = w.Write([]byte{0, 0, 0, 0, 2, 0x08, status})
		w.Header().Set("Grpc-Status", code)
	}))
	if useTLS {
		srv.EnableHTTP2 = true
		srv.StartTLS()
	} else {
		srv.Config.Protocols = new(http.Protocols)
		srv.Config.Protocols.SetUnencryptedHTTP2(true)
		srv.Start()
	}
	t.Cleanup(srv.Close)
	return Config{Name: "g", Kind: KindGRPC, Target: srv.Listener.Addr().String(), TimeoutS: 5,
		Settings: Settings{GRPCService: "api", GRPCTLS: useTLS, IgnoreTLS: useTLS}}
}

func TestGRPC(t *testing.T) {
	for name, tc := range map[string]struct {
		tls     bool
		code    string
		status  byte
		ok      bool
		message string
	}{
		"serving":          {code: "0", status: 1, ok: true, message: "SERVING"},
		"serving con tls":  {tls: true, code: "0", status: 1, ok: true, message: "SERVING"},
		"no serving":       {code: "0", status: 2, message: "NOT_SERVING"},
		"sin health":       {code: "12", message: "el servidor no implementa grpc.health.v1"},
		"error cualquiera": {code: "14", message: "gRPC status 14: "},
	} {
		t.Run(name, func(t *testing.T) {
			res := run(grpcServer(t, tc.tls, tc.code, tc.status))
			if res.OK != tc.ok || res.Message != tc.message {
				t.Fatalf("resultado = %+v", res)
			}
			if (res.CertExpires != nil) != tc.tls {
				t.Errorf("certificado = %v", res.CertExpires)
			}
		})
	}
}
