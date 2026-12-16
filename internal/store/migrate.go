package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// migrate aplica, en orden y cada una en su transacción, las migraciones que aún no se registraron.
// El prefijo numérico del archivo (0001_auth.sql → 1) es la versión.
func migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return err
	}

	entries, err := migrationsFS.ReadDir("migrations") // ReadDir ya devuelve los nombres ordenados
	if err != nil {
		return err
	}
	for _, e := range entries {
		version, err := versionOf(e.Name())
		if err != nil {
			return err
		}

		var applied int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&applied); err != nil {
			return err
		}
		if applied > 0 {
			continue
		}

		script, err := migrationsFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return err
		}
		if err := apply(ctx, db, version, string(script)); err != nil {
			return fmt.Errorf("migración %s: %w", e.Name(), err)
		}
	}
	return nil
}

// apply corre una migración con las claves foráneas desactivadas (rehacer una tabla borraría sus hijas en cascada)
// y antes de confirmar comprueba que ninguna quedó rota.
func apply(ctx context.Context, db *sql.DB, version int, script string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// El PRAGMA no tiene efecto dentro de una transacción: va antes, y en la misma conexión.
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys = ON`)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, script); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, time.Now().Unix()); err != nil {
		return err
	}
	broken, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer broken.Close()
	if broken.Next() {
		return fmt.Errorf("la migración deja claves foráneas rotas")
	}
	if err := broken.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func versionOf(name string) (int, error) {
	prefix, _, ok := strings.Cut(name, "_")
	if !ok {
		return 0, fmt.Errorf("nombre de migración sin prefijo numérico: %q", name)
	}
	version, err := strconv.Atoi(prefix)
	if err != nil {
		return 0, fmt.Errorf("nombre de migración sin prefijo numérico: %q", name)
	}
	return version, nil
}
