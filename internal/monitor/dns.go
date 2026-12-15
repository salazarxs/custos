package monitor

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

func checkDNS(ctx context.Context, cfg Config) Result {
	s := cfg.Settings
	recType := orDefault(s.RecordType, "A")

	resolver := net.DefaultResolver
	server := "el del sistema"
	if s.DNSServer != "" {
		server = s.DNSServer
		resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, network, s.DNSServer)
			},
		}
	}

	start := time.Now()
	records, err := lookup(ctx, resolver, recType, cfg.Target)
	dur := time.Since(start)
	phases := []Phase{{Label: "Consulta", MS: ms(dur)}}
	if err != nil {
		return fail(describeError(err, cfg.TimeoutS), start, phases)
	}

	var raw strings.Builder
	raw.WriteString(";; ANSWER SECTION:\n")
	for _, r := range records {
		fmt.Fprintf(&raw, "%s.  IN  %s  %s\n", strings.TrimSuffix(cfg.Target, "."), recType, r)
	}
	fmt.Fprintf(&raw, ";; SERVER: %s", server)

	res := Result{
		LatencyMS: ms(dur),
		Message:   recType + " " + truncate(strings.Join(records, ", "), 120),
		Phases:    phases,
		Raw:       sanitize(raw.String()),
	}
	if s.Expected != "" {
		want := strings.TrimSuffix(strings.ToLower(s.Expected), ".")
		for _, r := range records {
			if strings.TrimSuffix(strings.ToLower(r), ".") == want {
				res.OK, res.Meta = true, "coincide con la respuesta esperada"
				return res
			}
		}
		res.Message = fmt.Sprintf("la respuesta no incluye %q (devolvió %s)", s.Expected, truncate(strings.Join(records, ", "), 80))
		return res
	}
	res.OK = true
	return res
}

func lookup(ctx context.Context, r *net.Resolver, recType, name string) ([]string, error) {
	switch recType {
	case "A", "AAAA":
		network := "ip4"
		if recType == "AAAA" {
			network = "ip6"
		}
		ips, err := r.LookupIP(ctx, network, name)
		out := make([]string, len(ips))
		for i, ip := range ips {
			out[i] = ip.String()
		}
		return out, err
	case "CNAME":
		cname, err := r.LookupCNAME(ctx, name)
		if err != nil {
			return nil, err
		}
		// Go devuelve el propio nombre cuando no hay CNAME, pero eso no es un registro CNAME.
		if strings.EqualFold(strings.TrimSuffix(cname, "."), strings.TrimSuffix(name, ".")) {
			return nil, fmt.Errorf("el nombre no tiene registro CNAME")
		}
		return []string{cname}, nil
	case "TXT":
		return r.LookupTXT(ctx, name)
	}
	return nil, fmt.Errorf("registro %s no admitido", recType)
}
