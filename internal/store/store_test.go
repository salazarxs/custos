package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenCreatesDataDirWithMode0700(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nueva", "data")
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("modo = %o, quería 700", got)
	}
}

func TestOpenKeepsExistingDirMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o750 {
		t.Errorf("modo = %o, quería 750 (no se debe tocar una carpeta existente)", got)
	}
}

func TestOpenIsIdempotentAcrossRestarts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	for i := 0; i < 2; i++ {
		s, err := Open(t.Context(), dir)
		if err != nil {
			t.Fatalf("Open #%d: %v", i+1, err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close #%d: %v", i+1, err)
		}
	}

	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatalf("Open #3: %v", err)
	}
	defer s.Close()

	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	var applied int
	if err := s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("contar migraciones: %v", err)
	}
	if applied != len(entries) {
		t.Errorf("migraciones aplicadas = %d, quería %d (una por archivo, sin repetir)", applied, len(entries))
	}
}

func TestCreateFirstUserOnlyOnce(t *testing.T) {
	s := openTemp(t)

	u, err := s.CreateFirstUser(t.Context(), "admin", "hash-1")
	if err != nil {
		t.Fatalf("primer CreateFirstUser: %v", err)
	}
	if u.ID == 0 || u.Username != "admin" || u.PasswordHash != "hash-1" || u.CreatedAt.IsZero() {
		t.Errorf("usuario inesperado: %+v", u)
	}

	_, err = s.CreateFirstUser(t.Context(), "otro", "hash-2")
	if !errors.Is(err, ErrSetupDone) {
		t.Errorf("segundo CreateFirstUser: err = %v, quería ErrSetupDone", err)
	}
}

func TestCreateFirstUserConcurrent(t *testing.T) {
	s := openTemp(t)

	const workers = 8
	var wg sync.WaitGroup
	var ok, done atomic.Int32
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.CreateFirstUser(t.Context(), "admin"+string(rune('a'+i)), "hash")
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, ErrSetupDone):
				done.Add(1)
			default:
				t.Errorf("error inesperado: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if ok.Load() != 1 || done.Load() != workers-1 {
		t.Errorf("éxitos = %d, ErrSetupDone = %d; quería 1 y %d", ok.Load(), done.Load(), workers-1)
	}
	n, err := s.UserCount(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("UserCount = %d, quería 1", n)
	}
}

func TestUserByUsername(t *testing.T) {
	s := openTemp(t)
	if _, err := s.CreateFirstUser(t.Context(), "admin", "hash-1"); err != nil {
		t.Fatal(err)
	}

	u, err := s.UserByUsername(t.Context(), "admin")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	if u.Username != "admin" || u.PasswordHash != "hash-1" {
		t.Errorf("usuario inesperado: %+v", u)
	}

	if _, err := s.UserByUsername(t.Context(), "nadie"); !errors.Is(err, ErrNotFound) {
		t.Errorf("usuario inexistente: err = %v, quería ErrNotFound", err)
	}
}

func TestUserBySessionExpired(t *testing.T) {
	s := openTemp(t)
	u, err := s.CreateFirstUser(t.Context(), "admin", "hash")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	token := []byte("token-hash-1")
	if err := s.CreateSession(t.Context(), token, u.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	got, err := s.UserBySession(t.Context(), token, now)
	if err != nil {
		t.Fatalf("sesión vigente: %v", err)
	}
	if got.ID != u.ID {
		t.Errorf("usuario = %+v, quería ID %d", got, u.ID)
	}

	if _, err := s.UserBySession(t.Context(), token, now.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("sesión vencida: err = %v, quería ErrNotFound", err)
	}
	if _, err := s.UserBySession(t.Context(), []byte("no-existe"), now); !errors.Is(err, ErrNotFound) {
		t.Errorf("sesión inexistente: err = %v, quería ErrNotFound", err)
	}
}

func TestDeleteSession(t *testing.T) {
	s := openTemp(t)
	u, _ := s.CreateFirstUser(t.Context(), "admin", "hash")
	now := time.Unix(1_800_000_000, 0)
	token := []byte("token-hash-1")
	if err := s.CreateSession(t.Context(), token, u.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteSession(t.Context(), token); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := s.UserBySession(t.Context(), token, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("tras borrar: err = %v, quería ErrNotFound", err)
	}
	if err := s.DeleteSession(t.Context(), token); err != nil {
		t.Errorf("borrar dos veces debería ser idempotente: %v", err)
	}
}

func TestDeleteExpiredSessions(t *testing.T) {
	s := openTemp(t)
	u, _ := s.CreateFirstUser(t.Context(), "admin", "hash")
	now := time.Unix(1_800_000_000, 0)
	if err := s.CreateSession(t.Context(), []byte("vencida"), u.ID, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(t.Context(), []byte("vigente"), u.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	n, err := s.DeleteExpiredSessions(t.Context(), now)
	if err != nil {
		t.Fatalf("DeleteExpiredSessions: %v", err)
	}
	if n != 1 {
		t.Errorf("borradas = %d, quería 1", n)
	}
	if _, err := s.UserBySession(t.Context(), []byte("vigente"), now); err != nil {
		t.Errorf("la sesión vigente debería seguir existiendo: %v", err)
	}
}
