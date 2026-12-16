package config

import (
	"reflect"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 8420 {
		t.Errorf("Port = %d, quería 8420", cfg.Port)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q, quería ./data", cfg.DataDir)
	}
	if cfg.HostRoot != "/" {
		t.Errorf("HostRoot = %q, quería /", cfg.HostRoot)
	}
	if cfg.HostProc != "/proc" {
		t.Errorf("HostProc = %q, quería /proc", cfg.HostProc)
	}
	if cfg.DockerHost != "unix:///var/run/docker.sock" {
		t.Errorf("DockerHost = %q, quería unix:///var/run/docker.sock", cfg.DockerHost)
	}
	if cfg.TrustProxy {
		t.Error("TrustProxy debería ser false por defecto")
	}
	if cfg.AdminPassword != "" {
		t.Errorf("AdminPassword = %q, quería vacío", cfg.AdminPassword)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"CUSTOS_PORT":           "9000",
		"CUSTOS_DATA_DIR":       "/var/lib/custos",
		"CUSTOS_ADMIN_PASSWORD": "una-contraseña-larga",
		"CUSTOS_TRUST_PROXY":    "true",
		"HOST_ROOT":             "/host/root",
		"HOST_PROC":             "/host/proc",
		"DOCKER_HOST":           "unix:///run/podman/podman.sock",
		"CUSTOS_LOG_FILES":      " /var/log/nginx/*.log, ,/opt/app.log",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Config{
		Port:          9000,
		DataDir:       "/var/lib/custos",
		AdminPassword: "una-contraseña-larga",
		TrustProxy:    true,
		HostRoot:      "/host/root",
		HostProc:      "/host/proc",
		DockerHost:    "unix:///run/podman/podman.sock",
		LogFiles:      []string{"/var/log/nginx/*.log", "/opt/app.log"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("cfg = %+v, quería %+v", cfg, want)
	}
}

func TestLoadRejectsInvalidPort(t *testing.T) {
	for _, port := range []string{"abc", "0", "70000"} {
		_, err := Load(env(map[string]string{"CUSTOS_PORT": port}))
		if err == nil {
			t.Errorf("CUSTOS_PORT=%q debería fallar", port)
			continue
		}
		if !strings.Contains(err.Error(), "CUSTOS_PORT") {
			t.Errorf("CUSTOS_PORT=%q: el error %q debería mencionar CUSTOS_PORT", port, err)
		}
	}
}

func TestTrustProxyParsing(t *testing.T) {
	cases := map[string]bool{"1": true, "true": true, "": false, "0": false, "no": false}
	for value, want := range cases {
		cfg, err := Load(env(map[string]string{"CUSTOS_TRUST_PROXY": value}))
		if err != nil {
			t.Fatalf("CUSTOS_TRUST_PROXY=%q: %v", value, err)
		}
		if cfg.TrustProxy != want {
			t.Errorf("CUSTOS_TRUST_PROXY=%q: TrustProxy = %v, quería %v", value, cfg.TrustProxy, want)
		}
	}
}

func TestLoadRejectsNonUnixDockerHost(t *testing.T) {
	for _, host := range []string{"tcp://1.2.3.4:2375", "/var/run/docker.sock", "unix://"} {
		_, err := Load(env(map[string]string{"DOCKER_HOST": host}))
		if err == nil || !strings.Contains(err.Error(), "DOCKER_HOST") {
			t.Errorf("DOCKER_HOST=%q: err = %v, quería un error que mencione DOCKER_HOST", host, err)
		}
	}
}

func TestLoadRejectsBadLogFiles(t *testing.T) {
	for _, v := range []string{"relativo.log", "/var/log/[.log"} {
		if _, err := Load(env(map[string]string{"CUSTOS_LOG_FILES": v})); err == nil {
			t.Errorf("CUSTOS_LOG_FILES=%q debería fallar", v)
		}
	}
}
