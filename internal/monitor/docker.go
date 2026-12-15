package monitor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"custos/internal/docker"
)

func (r Runner) checkDocker(ctx context.Context, cfg Config) Result {
	if r.Docker == nil {
		return fail("Docker no está configurado", time.Time{}, nil)
	}
	start := time.Now()
	ct, err := r.Docker.Inspect(ctx, cfg.Target)
	dur := time.Since(start)
	phases := []Phase{{Label: "Socket", MS: ms(dur)}}

	switch {
	case errors.Is(err, docker.ErrNotFound):
		return fail(fmt.Sprintf("el contenedor %s no existe", cfg.Target), start, phases)
	case err != nil:
		return fail(describeDockerError(err, cfg.TimeoutS), start, phases)
	}

	// No se informa latencia: el tiempo de consultar el socket no dice nada del servicio.
	res := Result{Phases: phases, Raw: dockerRaw(ct)}
	state := ct.Status
	if ct.Health != "" {
		state += " · " + ct.Health
	}
	res.Message = state

	switch {
	case ct.Status != "running":
		res.Message = "estado " + ct.Status
	case ct.Health == "unhealthy":
		res.Message = "healthcheck unhealthy"
	default:
		res.OK = true
	}

	var meta []string
	if !ct.StartedAt.IsZero() && ct.Status == "running" {
		meta = append(meta, "arriba hace "+humanDuration(time.Since(ct.StartedAt)))
	}
	switch ct.RestartCount {
	case 0:
	case 1:
		meta = append(meta, "1 reinicio")
	default:
		meta = append(meta, fmt.Sprintf("%d reinicios", ct.RestartCount))
	}
	res.Meta = strings.Join(meta, " · ")
	return res
}

func describeDockerError(err error, timeoutS int) string {
	if errors.Is(err, docker.ErrUnavailable) {
		return strings.TrimPrefix(err.Error(), docker.ErrUnavailable.Error()+": ")
	}
	return describeError(err, timeoutS)
}

func dockerRaw(ct docker.Container) string {
	health := "null"
	if ct.Health != "" {
		health = fmt.Sprintf(`{ "Status": %q }`, ct.Health)
	}
	return sanitize(fmt.Sprintf("\"State\": { \"Status\": %q, \"Health\": %s }\n\"RestartCount\": %d", ct.Status, health, ct.RestartCount))
}
