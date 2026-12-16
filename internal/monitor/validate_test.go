package monitor

import (
	"errors"
	"strings"
	"testing"
)

func valid(kind Kind, target string) Config {
	return Config{Name: "Prueba", Kind: kind, Target: target}
}

func TestNormalizeDefaults(t *testing.T) {
	c := valid(KindHTTP, "https://vault.casa.lan")
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.IntervalS != 60 || c.TimeoutS != 10 || c.Retries != 3 || c.SlowMS != 500 {
		t.Errorf("valores por defecto: %+v", c)
	}
	if c.Settings.Method != "GET" || c.Settings.AcceptedCodes != "200–299" {
		t.Errorf("ajustes HTTP por defecto: %+v", c.Settings)
	}
}

func TestNormalizeRejects(t *testing.T) {
	cases := map[string]Config{
		"nombre vacío":         {Kind: KindTCP, Target: "a:1"},
		"nombre largo":         {Name: strings.Repeat("a", 81), Kind: KindTCP, Target: "a:1"},
		"tipo desconocido":     valid("smtp", "x"),
		"url sin esquema":      valid(KindHTTP, "vault.casa.lan"),
		"url ftp":              valid(KindHTTP, "ftp://x"),
		"url sin host":         valid(KindHTTP, "http://"),
		"tcp sin puerto":       valid(KindTCP, "192.168.1.10"),
		"tcp puerto 0":         valid(KindTCP, "host:0"),
		"tcp puerto enorme":    valid(KindTCP, "host:70000"),
		"ping con espacios":    valid(KindPing, "mi host"),
		"ping con ruta":        valid(KindPing, "host/ruta"),
		"dns con puerto":       valid(KindDNS, "casa.lan:53"),
		"docker con barra":     valid(KindDocker, "../etc"),
		"docker vacío":         valid(KindDocker, ""),
		"intervalo corto":      {Name: "a", Kind: KindTCP, Target: "a:1", IntervalS: 5},
		"intervalo enorme":     {Name: "a", Kind: KindTCP, Target: "a:1", IntervalS: 100000},
		"timeout >= intervalo": {Name: "a", Kind: KindTCP, Target: "a:1", IntervalS: 30, TimeoutS: 30},
		"timeout enorme":       {Name: "a", Kind: KindTCP, Target: "a:1", IntervalS: 600, TimeoutS: 61},
		"reintentos negativos": {Name: "a", Kind: KindTCP, Target: "a:1", Retries: -1},
		"reintentos de más":    {Name: "a", Kind: KindTCP, Target: "a:1", Retries: 11},
		"recuperación de más":  {Name: "a", Kind: KindTCP, Target: "a:1", RecoverAfter: 11},
		"grpc sin puerto":      valid(KindGRPC, "host"),
		"grpc servicio raro":   {Name: "a", Kind: KindGRPC, Target: "a:1", Settings: Settings{GRPCService: "a b"}},
		"slow negativo":        {Name: "a", Kind: KindTCP, Target: "a:1", SlowMS: -5},
	}
	for name, c := range cases {
		err := c.Normalize()
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, quería ErrInvalid", name, err)
		}
	}
}

func TestNormalizeHTTPSettings(t *testing.T) {
	c := valid(KindHTTP, "http://a.lan")
	c.Settings = Settings{Method: "post", AcceptedCodes: "200-204, 301,404", CertWarnDays: 14, IgnoreTLS: true, DNSServer: "1.1.1.1"}
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	s := c.Settings
	if s.Method != "POST" || s.AcceptedCodes != "200–204, 301, 404" {
		t.Errorf("método/códigos = %q / %q", s.Method, s.AcceptedCodes)
	}
	if s.CertWarnDays != 0 || s.IgnoreTLS {
		t.Errorf("sobre http:// no aplican el aviso de certificado ni ignorar TLS: %+v", s)
	}
	if s.DNSServer != "" {
		t.Errorf("las opciones de otros tipos se descartan: %+v", s)
	}
}

func TestNormalizeBadCodes(t *testing.T) {
	for _, codes := range []string{"abc", "99", "600", "300-200", ",", "200-"} {
		c := valid(KindHTTP, "http://a.lan")
		c.Settings.AcceptedCodes = codes
		if err := c.Normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("códigos %q: err = %v, quería ErrInvalid", codes, err)
		}
	}
}

func TestNormalizeKeywordNeedsBody(t *testing.T) {
	c := valid(KindHTTP, "http://a.lan")
	c.Settings = Settings{Method: "HEAD", Keyword: "ok"}
	if err := c.Normalize(); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v: HEAD no tiene cuerpo donde buscar", err)
	}
}

func TestNormalizeDNS(t *testing.T) {
	c := valid(KindDNS, "casa.lan")
	c.Settings = Settings{DNSServer: "192.168.1.2", RecordType: "cname", Expected: " x "}
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Settings.DNSServer != "192.168.1.2:53" || c.Settings.RecordType != "CNAME" || c.Settings.Expected != "x" {
		t.Errorf("settings = %+v", c.Settings)
	}

	c = valid(KindDNS, "casa.lan")
	c.Settings.RecordType = "MX"
	if err := c.Normalize(); !errors.Is(err, ErrInvalid) {
		t.Errorf("MX no está soportado, err = %v", err)
	}
}

func TestNormalizeTCPAcceptsIPv6(t *testing.T) {
	c := valid(KindTCP, "[::1]:22")
	if err := c.Normalize(); err != nil {
		t.Errorf("err = %v", err)
	}
}
