package monitor

import (
	"context"
	"fmt"
	"net"
	"time"
)

func checkTCP(ctx context.Context, cfg Config) Result {
	host, port, _ := net.SplitHostPort(cfg.Target)
	start := time.Now()

	addrs, dnsDur, err := resolve(ctx, host)
	phases := []Phase{{Label: "DNS", MS: ms(dnsDur)}}
	if err != nil {
		return fail(describeError(err, cfg.TimeoutS), start, layout(phases))
	}

	var (
		d       net.Dialer
		lastErr error
	)
	for _, ip := range addrs {
		connStart := time.Now()
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				break
			}
			continue
		}
		conn.Close()
		connDur := time.Since(connStart)
		phases = append(phases, Phase{Label: "Conexión", MS: ms(connDur)})
		total := time.Since(start)
		return Result{
			OK:        true,
			LatencyMS: ms(total),
			Message:   "Puerto abierto",
			Meta:      "conexión aceptada y cerrada",
			Phases:    layout(phases),
			Raw:       fmt.Sprintf("connect %s → ok (%d ms)", net.JoinHostPort(ip.String(), port), total.Milliseconds()),
		}
	}
	return fail(describeError(lastErr, cfg.TimeoutS), start, layout(phases))
}

// resolve devuelve las IP de un nombre y cuánto tardó. Una IP literal no consulta el DNS.
func resolve(ctx context.Context, host string) ([]net.IP, time.Duration, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, 0, nil
	}
	start := time.Now()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	return ips, time.Since(start), err
}
