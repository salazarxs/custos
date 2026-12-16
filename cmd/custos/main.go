// Command custos es el panel de monitoreo: un solo proceso que sirve la API y la interfaz.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"custos/internal/config"
)

// memoryLimit es el límite blando del recolector de basura. La memoria viva ronda los 20 MB, pero sin límite
// el proceso retiene hasta ~60 MB de holgura, por encima del presupuesto de 50 MB. Es blando: no mata el proceso.
const memoryLimit = 32 << 20

func main() {
	if os.Getenv("GOMEMLIMIT") == "" { // si quien lo instala fija uno, manda el suyo
		debug.SetMemoryLimit(memoryLimit)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fatal("Custos no pudo arrancar", err)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		fatal(fmt.Sprintf("Custos no pudo abrir el puerto %d", cfg.Port), err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, ln); err != nil {
		fatal("Custos se detuvo", err)
	}
}

func fatal(message string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", message, err)
	os.Exit(1)
}
