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
	"custos/internal/hostinfo"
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
		purgeExpiredSessions(ctx, st)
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
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Sin WriteTimeout: los logs en vivo del hito 4 mantienen respuestas abiertas.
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

// purgeExpiredSessions borra las sesiones vencidas al arrancar y después cada hora.
func purgeExpiredSessions(ctx context.Context, st *store.Store) {
	purge := func() {
		n, err := st.DeleteExpiredSessions(ctx, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			slog.Error("no se pudieron borrar las sesiones vencidas", "error", err)
		case n > 0:
			slog.Info("sesiones vencidas borradas", "cantidad", n)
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
