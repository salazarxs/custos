// Package config lee la configuración de arranque de Custos desde variables de entorno.
// Todo lo demás se configura desde la interfaz.
package config

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"custos/internal/docker"
)

// Config reúne los ajustes que solo se pueden fijar al arrancar el proceso.
type Config struct {
	Port          int      // CUSTOS_PORT, por defecto 8420, rango 1–65535
	DataDir       string   // CUSTOS_DATA_DIR, por defecto "./data"
	AdminPassword string   // CUSTOS_ADMIN_PASSWORD, opcional: crea el usuario "admin" si aún no hay ninguno
	TrustProxy    bool     // CUSTOS_TRUST_PROXY: solo "1" o "true" lo activan
	HostRoot      string   // HOST_ROOT, por defecto "/"
	HostProc      string   // HOST_PROC, por defecto "/proc"
	LogFiles      []string // CUSTOS_LOG_FILES, globs separados por coma, por defecto /var/log/*.log
	DockerHost    string   // DOCKER_HOST, por defecto "unix:///var/run/docker.sock"; solo se admite unix://
}

const (
	defaultPort     = 8420
	defaultDataDir  = "./data"
	defaultHostRoot = "/"
	defaultHostProc = "/proc"
	defaultLogFiles = "/var/log/*.log"
	defaultDocker   = "unix:///var/run/docker.sock"
)

// Load construye la configuración a partir de getenv (normalmente os.Getenv).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:          defaultPort,
		DataDir:       orDefault(getenv("CUSTOS_DATA_DIR"), defaultDataDir),
		AdminPassword: getenv("CUSTOS_ADMIN_PASSWORD"),
		HostRoot:      orDefault(getenv("HOST_ROOT"), defaultHostRoot),
		HostProc:      orDefault(getenv("HOST_PROC"), defaultHostProc),
		DockerHost:    orDefault(getenv("DOCKER_HOST"), defaultDocker),
	}

	for _, g := range strings.Split(orDefault(getenv("CUSTOS_LOG_FILES"), defaultLogFiles), ",") {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if _, err := filepath.Match(g, ""); err != nil || !filepath.IsAbs(g) {
			return Config{}, fmt.Errorf("CUSTOS_LOG_FILES inválido: %q (usa rutas absolutas o globs)", g)
		}
		cfg.LogFiles = append(cfg.LogFiles, g)
	}

	if _, err := docker.ParseHost(cfg.DockerHost); err != nil {
		return Config{}, err
	}

	if raw := getenv("CUSTOS_PORT"); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("CUSTOS_PORT inválido: %q (usa un número entre 1 y 65535)", raw)
		}
		cfg.Port = port
	}

	switch getenv("CUSTOS_TRUST_PROXY") {
	case "1", "true":
		cfg.TrustProxy = true
	}

	return cfg, nil
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
