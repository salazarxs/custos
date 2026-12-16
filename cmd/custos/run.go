package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"custos/internal/api"
	"custos/internal/auth"
	"custos/internal/config"
	"custos/internal/docker"
	"custos/internal/hostinfo"
	"custos/internal/metrics"
	"custos/internal/monitor"
	"custos/internal/store"
	"custos/internal/webui"
)

const (
	loginMaxFailures = 5
	loginWindow      = 15 * time.Minute
)

// shutdownGrace es cuánto se espera a que terminen las conexiones en curso al apagar. Es variable solo para los tests.
var shutdownGrace = 5 * time.Second

// run arma los módulos y sirve hasta que ctx se cancela. Devuelve nil tras un apagado limpio.
// Se queda con el listener: lo cierra al terminar, también si falla antes de servir.
func run(ctx context.Context, cfg config.Config, ln net.Listener) error {
	if err := ensureWritable(cfg.DataDir); err != nil {
		ln.Close()
		return err
	}
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		ln.Close()
		return err
	}
	defer st.Close()

	svc := auth.NewService(st, time.Now)
	if cfg.AdminPassword != "" {
		err := svc.Bootstrap(ctx, "admin", cfg.AdminPassword)
		if err != nil && !errors.Is(err, store.ErrSetupDone) {
			ln.Close()
			return fmt.Errorf("crear el administrador inicial con CUSTOS_ADMIN_PASSWORD: %w", err)
		}
	}

	// La limpieza de sesiones vencidas debe terminar antes de cerrar la base de datos. Se le da un contexto
	// propio y se cancela antes de esperarla (los defer corren al revés): así también termina cuando run
	// sale porque Serve falló y nadie canceló el contexto del llamador.
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wg.Add(1)
	go func() {
		defer wg.Done()
		housekeeping(ctx, st)
	}()

	dk, err := docker.New(cfg.DockerHost)
	if err != nil {
		ln.Close()
		return err
	}
	monitors, err := st.Monitors(ctx)
	if err != nil {
		ln.Close()
		return fmt.Errorf("leer los monitores: %w", err)
	}
	sched := monitor.NewScheduler(monitor.Runner{Docker: dk}, st)
	breaker, err := st.Breaker(ctx)
	if err != nil {
		ln.Close()
		return fmt.Errorf("leer la regla del circuit breaker: %w", err)
	}
	sched.SetBreaker(breaker)
	sched.Start(ctx, monitors)
	// Los chequeos escriben en la base de datos: deben terminar antes de cerrarla. Se cancela aquí mismo
	// porque este defer corre antes que el cancel de arriba, y Wait sin cancelar se quedaría esperando.
	defer func() {
		cancel()
		sched.Wait()
	}()

	// El muestreador escribe en la base de datos: lo espera el wg de arriba antes de cerrarla.
	local := metrics.NewLocal(cfg.HostProc, cfg.HostRoot, dk)
	sampler := metrics.NewSampler(local, st)
	wg.Add(1)
	go func() {
		defer wg.Done()
		sampler.Run(ctx)
	}()

	targets, err := st.Targets(ctx)
	if err != nil {
		ln.Close()
		return fmt.Errorf("leer los objetivos de métricas: %w", err)
	}
	scraper := metrics.NewScraper(st, sampler.Latest)
	for _, t := range targets {
		scraper.Upsert(t)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		scraper.Run(ctx)
	}()

	srv := &http.Server{
		Handler: api.NewRouter(api.Deps{
			Auth:    svc,
			Limiter: auth.NewLimiter(loginMaxFailures, loginWindow, time.Now),
			Host: func() hostinfo.Info {
				return hostinfo.Read(cfg.HostRoot, cfg.HostProc)
			},
			Web:        webui.Handler(),
			TrustProxy: cfg.TrustProxy,
			Monitors:   st,
			Scheduler:  sched,
			Docker:     dk,
			Metrics:    st,
			Sampler:    sampler,
			Hardware:   local.Info(),
			Disks:      func() []metrics.Disk { return metrics.Disks(cfg.HostProc, cfg.HostRoot) },
			Signals:    st,
			Scraper:    scraper,
			Logs:       dk,
			HostRoot:   cfg.HostRoot,
			LogFiles:   cfg.LogFiles,
			Done:       ctx.Done(),
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Sin WriteTimeout: los logs en vivo mantienen respuestas abiertas.
	}

	slog.Info("Custos escuchando", "dirección", ln.Addr().String(), "datos", cfg.DataDir)
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// Se agotó la gracia, por ejemplo por una conexión que un navegador abrió y nunca usó.
		// Se cortan las que quedan: un SIGTERM no debe terminar en error por eso.
		slog.Warn("apagado forzado: quedaban conexiones abiertas", "error", err)
		srv.Close()
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ensureWritable crea la carpeta de datos si hace falta y comprueba que se puede escribir en ella,
// para dar un mensaje útil en vez del error genérico de SQLite.
func ensureWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return noWriteError(dir, err)
	}
	f, err := os.CreateTemp(dir, ".escritura-*")
	if err != nil {
		return noWriteError(dir, err)
	}
	f.Close()
	return os.Remove(f.Name())
}

func noWriteError(dir string, cause error) error {
	return fmt.Errorf("la carpeta de datos %s no tiene permisos de escritura para el usuario que ejecuta Custos (%w). "+
		"Si usas Docker con una carpeta del servidor montada en /data, ejecuta en el servidor: chown 65532:65532 %s",
		dir, cause, dir)
}

// housekeeping borra lo vencido al arrancar y después cada hora: sesiones, datos de monitores y métricas fuera de retención.
func housekeeping(ctx context.Context, st *store.Store) {
	purge := func() {
		n, err := st.DeleteExpiredSessions(ctx, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			slog.Error("no se pudieron borrar las sesiones vencidas", "error", err)
		case n > 0:
			slog.Info("sesiones vencidas borradas", "cantidad", n)
		}
		if err := st.PurgeMonitorData(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Error("no se pudieron borrar los datos antiguos de los monitores", "error", err)
		}
		if err := st.PurgeMetrics(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Error("no se pudieron borrar las métricas antiguas", "error", err)
		}
	}

	purge()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			purge()
		}
	}
}
