package monitor

import (
	"context"
	"fmt"
	"strings"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

const pingCount = 4

func checkPing(ctx context.Context, cfg Config) Result {
	start := time.Now()

	// Primero ICMP sin privilegios (UDP, según net.ipv4.ping_group_range); si no hay permiso, con privilegios (CAP_NET_RAW).
	res, err := runPing(ctx, cfg, false)
	if err != nil && isPermission(err) {
		res, err = runPing(ctx, cfg, true)
	}
	switch {
	case err != nil && isPermission(err):
		return fail("sin permiso para enviar ping: usa la red del host o da CAP_NET_RAW al contenedor (o ajusta net.ipv4.ping_group_range)", start, nil)
	case err != nil:
		return fail(describeError(err, cfg.TimeoutS), start, nil)
	}
	return res
}

func runPing(ctx context.Context, cfg Config, privileged bool) (Result, error) {
	p, err := probing.NewPinger(cfg.Target)
	if err != nil {
		return Result{}, err
	}
	p.Count = pingCount
	p.Interval = 250 * time.Millisecond
	p.Timeout = time.Duration(cfg.TimeoutS) * time.Second
	p.SetPrivileged(privileged)

	var (
		phases []Phase
		raw    []string
	)
	p.OnRecv = func(pkt *probing.Packet) {
		phases = append(phases, Phase{Label: fmt.Sprintf("Paquete %d", pkt.Seq+1), MS: ms(pkt.Rtt)})
		raw = append(raw, fmt.Sprintf("%d bytes from %s: icmp_seq=%d ttl=%d time=%.1f ms",
			pkt.Nbytes, pkt.IPAddr, pkt.Seq+1, pkt.TTL, ms(pkt.Rtt)))
	}

	if err := p.RunWithContext(ctx); err != nil {
		return Result{}, err
	}
	st := p.Statistics()
	raw = append(raw, fmt.Sprintf("%d packets transmitted, %d received, %.0f%% packet loss", st.PacketsSent, st.PacketsRecv, st.PacketLoss))

	res := Result{
		LatencyMS: ms(st.AvgRtt),
		Message:   fmt.Sprintf("%d de %d", st.PacketsRecv, st.PacketsSent),
		Phases:    phases,
		Raw:       strings.Join(raw, "\n"),
	}
	if res.Phases == nil {
		res.Phases = []Phase{}
	}
	switch {
	case st.PacketsRecv == 0:
		res.LatencyMS = 0
		res.Message = fmt.Sprintf("sin respuesta (0 de %d)", st.PacketsSent)
	case st.PacketLoss == 0:
		res.OK, res.Meta = true, "sin pérdida de paquetes"
	default:
		res.OK, res.Meta = true, fmt.Sprintf("%.0f %% de pérdida de paquetes", st.PacketLoss)
	}
	return res, nil
}

func isPermission(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "permission denied") || strings.Contains(msg, "operation not permitted")
}
