// Package store guarda el estado de Custos en SQLite (modo WAL, sin CGO).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // driver SQLite en Go puro
)

var (
	ErrNotFound  = errors.New("no encontrado")
	ErrSetupDone = errors.New("ya existe un administrador")
)

// Store es el acceso a la base de datos. Es seguro para uso concurrente.
type Store struct {
	db *sql.DB
}

// Open abre (y migra) la base de datos dentro de dir.
// Si la carpeta no existe se crea con modo 0700; si ya existe no se le toca el modo.
func Open(ctx context.Context, dir string) (*Store, error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("crear la carpeta de datos %s: %w", dir, err)
		}
	}

	db, err := sql.Open("sqlite", dsn(filepath.Join(dir, "custos.db")))
	if err != nil {
		return nil, fmt.Errorf("abrir la base de datos en %s: %w", dir, err)
	}
	// Un solo escritor evita SQLITE_BUSY. Las métricas escriben una transacción cada 10 s (milisegundos), así que no hace falta más.
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("abrir la base de datos en %s: %w", dir, err)
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrar la base de datos en %s: %w", dir, err)
	}
	return &Store{db: db}, nil
}

// Close cierra la base de datos.
func (s *Store) Close() error {
	return s.db.Close()
}

var uriEscaper = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")

func dsn(path string) string {
	return "file:" + uriEscaper.Replace(path) +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
}
