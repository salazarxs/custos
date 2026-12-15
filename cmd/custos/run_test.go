package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"custos/internal/config"
)

// client no reutiliza conexiones: así ninguna queda abierta esperando al apagado.
var client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{
		DataDir:    filepath.Join(t.TempDir(), "data"),
		HostRoot:   t.TempDir(),
		HostProc:   t.TempDir(),
		DockerHost: "unix://" + filepath.Join(t.TempDir(), "sin-docker.sock"), // no existe: Custos arranca igual
	}
}

// start arranca run sobre un puerto libre y espera a que responda. stop apaga y devuelve lo que devolvió run.
func start(t *testing.T, cfg config.Config) (base string, stop func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, ln) }()
	t.Cleanup(cancel)

	base = "http://" + ln.Addr().String()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := client.Get(base + "/api/auth/state")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("el servidor no respondió: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	return base, func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(10 * time.Second):
			t.Fatal("run no terminó tras cancelar el contexto")
			return nil
		}
	}
}

func getState(t *testing.T, base string) map[string]any {
	t.Helper()
	resp, err := client.Get(base + "/api/auth/state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("estado %d", resp.StatusCode)
	}
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func login(t *testing.T, base, user, pass string) int {
	t.Helper()
	body := `{"username":"` + user + `","password":"` + pass + `"}`
	resp, err := client.Post(base+"/api/auth/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}

func TestRunServesAndShutsDown(t *testing.T) {
	base, stop := start(t, testConfig(t))

	state := getState(t, base)
	if state["setup_required"] != true || state["authenticated"] != false {
		t.Errorf("estado = %v, quería setup_required=true y authenticated=false", state)
	}

	if err := stop(); err != nil {
		t.Errorf("run devolvió %v tras un apagado limpio, quería nil", err)
	}
}

// Un navegador puede dejar una conexión abierta que nunca envía nada; Shutdown la cuenta como
// activa hasta agotar la gracia. Eso no debe convertir un apagado normal (SIGTERM) en un error.
func TestRunShutdownDoesNotFailWhenAConnectionLingers(t *testing.T) {
	old := shutdownGrace
	shutdownGrace = 200 * time.Millisecond
	t.Cleanup(func() { shutdownGrace = old })

	base, stop := start(t, testConfig(t))
	conn, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond) // que el servidor la acepte

	started := time.Now()
	if err := stop(); err != nil {
		t.Errorf("run devolvió %v, quería nil aunque quede una conexión muda", err)
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("el apagado tardó %v", took)
	}
}

// Si Serve falla por su cuenta (listener roto), run debe devolver el error y no quedarse esperando
// a la limpieza de sesiones, que solo termina cuando se cancela el contexto.
func TestRunReturnsWhenTheListenerFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close() // Serve fallará en el primer Accept

	done := make(chan error, 1)
	go func() { done <- run(t.Context(), testConfig(t), ln) }()

	select {
	case err := <-done:
		if err == nil {
			t.Error("run debería devolver el error de Serve")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run no volvió: se quedó esperando a que termine la limpieza de sesiones")
	}
}

func TestRunSeedsAdminFromEnv(t *testing.T) {
	cfg := testConfig(t)
	cfg.AdminPassword = "una-contraseña-larga"
	base, stop := start(t, cfg)
	defer stop()

	if state := getState(t, base); state["setup_required"] != false {
		t.Errorf("con CUSTOS_ADMIN_PASSWORD no debería pedir configuración inicial: %v", state)
	}
	if code := login(t, base, "admin", "una-contraseña-larga"); code != 200 {
		t.Errorf("login de admin: estado %d, quería 200", code)
	}
}

func TestRunDoesNotReseedExistingAdmin(t *testing.T) {
	cfg := testConfig(t)
	cfg.AdminPassword = "primera-contraseña"
	_, stop := start(t, cfg)
	if err := stop(); err != nil {
		t.Fatal(err)
	}

	cfg.AdminPassword = "segunda-contraseña"
	base, stop := start(t, cfg)
	defer stop()

	if code := login(t, base, "admin", "primera-contraseña"); code != 200 {
		t.Errorf("la contraseña original debería seguir valiendo: estado %d", code)
	}
	if code := login(t, base, "admin", "segunda-contraseña"); code != 401 {
		t.Errorf("la variable no debe sobrescribir un administrador existente: estado %d", code)
	}
}

func TestRunRejectsInvalidAdminPassword(t *testing.T) {
	cfg := testConfig(t)
	cfg.AdminPassword = "corta"
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	err = run(t.Context(), cfg, ln)
	if err == nil || !strings.Contains(err.Error(), "CUSTOS_ADMIN_PASSWORD") {
		t.Errorf("err = %v, quería un error que mencione CUSTOS_ADMIN_PASSWORD", err)
	}
}

func TestRunFailsCleanlyWhenDataDirIsUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root puede escribir en cualquier carpeta")
	}
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	cfg := testConfig(t)
	cfg.DataDir = dir
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	err = run(t.Context(), cfg, ln)
	if err == nil {
		t.Fatal("run debería fallar con una carpeta de datos sin permiso de escritura")
	}
	for _, want := range []string{dir, "permisos de escritura", "chown 65532:65532"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("el error %q debería contener %q", err, want)
		}
	}
}
