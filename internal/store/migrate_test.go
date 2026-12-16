package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// Rehacer la tabla monitors (0004) no debe llevarse el historial.
func TestMigrationKeepsMonitorHistory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", dsn(filepath.Join(dir, "custos.db")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"0001_auth.sql", "0002_monitors.sql", "0003_metrics.sql"} {
		script, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := apply(ctx, db, i+1, string(script)); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO monitors (id, name, kind, target, interval_s, timeout_s, retries, slow_ms, created_at, updated_at, status)
		 VALUES (7, 'n', 'tcp', 'a:1', 60, 10, 3, 500, 1, 1, 'up')`,
		`INSERT INTO checks VALUES (7, 1, 'up', 1, 2, 'ok')`,
		`INSERT INTO monitor_daily VALUES (7, 1, 1, 1, 2, 1)`,
		`INSERT INTO monitor_events (monitor_id, ts, kind, message) VALUES (7, 1, 'up', 'x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	m, err := s.Monitor(ctx, 7)
	if err != nil || m.RecoverAfter != 1 || m.State.Status != "up" {
		t.Fatalf("monitor = %+v, err = %v", m, err)
	}
	for _, table := range []string{"checks", "monitor_daily", "monitor_events"} {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: %d filas, err = %v", table, n, err)
		}
	}
	// Las claves foráneas quedan otra vez activas.
	if err := s.DeleteMonitor(ctx, 7); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM checks`).Scan(&n); err != nil || n != 0 {
		t.Errorf("tras borrar el monitor quedan %d chequeos, err = %v", n, err)
	}
}
