package auth

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"custos/internal/store"
)

// clock es un reloj falso que se avanza a mano.
type clock struct{ t time.Time }

func newClock() *clock                   { return &clock{t: time.Unix(1_800_000_000, 0)} }
func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestService(t *testing.T) (*Service, *store.Store, *clock) {
	t.Helper()
	st, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	c := newClock()
	return NewService(st, c.now), st, c
}

// --- contraseñas ---

func TestHashVerifyRoundTrip(t *testing.T) {
	h, err := HashPassword("correcta-horse")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(h, "correcta-horse") {
		t.Error("la contraseña correcta debería verificar")
	}
	if VerifyPassword(h, "otra-contraseña") {
		t.Error("una contraseña distinta no debería verificar")
	}
}

func TestHashesDifferForSamePassword(t *testing.T) {
	a, _ := HashPassword("misma-contraseña")
	b, _ := HashPassword("misma-contraseña")
	if a == b {
		t.Error("dos hashes de la misma contraseña deberían diferir (sal aleatoria)")
	}
}

func TestHashUsesPHCParams(t *testing.T) {
	h, err := HashPassword("cualquier-cosa")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "$argon2id$v=19$m=19456,t=2,p=1$"
	if !strings.HasPrefix(h, prefix) {
		t.Errorf("hash = %q, quería prefijo %q", h, prefix)
	}
}

func TestVerifyRejectsMalformedHash(t *testing.T) {
	for _, bad := range []string{"", "basura", "$argon2id$v=19$m=19456,t=2,p=1$solo-sal", "$argon2i$v=19$m=19456,t=2,p=1$c2Fs$aGFzaA"} {
		if VerifyPassword(bad, "x") {
			t.Errorf("VerifyPassword(%q) debería ser false", bad)
		}
	}
}

// --- validación ---

func TestNormalizeUsername(t *testing.T) {
	got, err := NormalizeUsername("  Admin ")
	if err != nil || got != "admin" {
		t.Errorf("NormalizeUsername(\"  Admin \") = %q, %v; quería \"admin\", nil", got, err)
	}
	for _, bad := range []string{"ab", strings.Repeat("a", 33), "a b", "ñandú", ""} {
		if _, err := NormalizeUsername(bad); !errors.Is(err, ErrInvalidUsername) {
			t.Errorf("NormalizeUsername(%q): err = %v, quería ErrInvalidUsername", bad, err)
		}
	}
	for _, ok := range []string{"abc", strings.Repeat("a", 32), "a.b_c-1"} {
		if _, err := NormalizeUsername(ok); err != nil {
			t.Errorf("NormalizeUsername(%q): %v", ok, err)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	for _, bad := range []string{strings.Repeat("a", 7), strings.Repeat("a", 129), ""} {
		if err := ValidatePassword(bad); !errors.Is(err, ErrInvalidPassword) {
			t.Errorf("ValidatePassword(%d caracteres): err = %v, quería ErrInvalidPassword", len([]rune(bad)), err)
		}
	}
	for _, ok := range []string{strings.Repeat("a", 8), strings.Repeat("a", 128), strings.Repeat("ñ", 8)} {
		if err := ValidatePassword(ok); err != nil {
			t.Errorf("ValidatePassword(%d caracteres): %v", len([]rune(ok)), err)
		}
	}
}

// --- tokens ---

func TestTokenHashMatches(t *testing.T) {
	tok1, hash1, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	tok2, hash2, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(HashToken(tok1), hash1) {
		t.Error("HashToken(token) debería coincidir con el hash devuelto por NewToken")
	}
	if tok1 == tok2 || bytes.Equal(hash1, hash2) {
		t.Error("dos tokens nunca deberían coincidir")
	}
	if len(tok1) < 43 {
		t.Errorf("token demasiado corto: %d caracteres", len(tok1))
	}
}

// --- limitador ---

func TestLimiterBlocksAfterMaxFailures(t *testing.T) {
	c := newClock()
	l := NewLimiter(5, 15*time.Minute, c.now)

	for i := 0; i < 4; i++ {
		l.Fail("1.2.3.4")
	}
	if _, blocked := l.Blocked("1.2.3.4"); blocked {
		t.Fatal("con 4 fallos de 5 todavía no debería bloquear")
	}

	l.Fail("1.2.3.4")
	retry, blocked := l.Blocked("1.2.3.4")
	if !blocked {
		t.Fatal("con 5 fallos debería bloquear")
	}
	if retry <= 0 || retry > 15*time.Minute {
		t.Errorf("retryAfter = %v, quería entre 0 y 15 min", retry)
	}
	if _, blocked := l.Blocked("5.6.7.8"); blocked {
		t.Error("otra clave no debería verse afectada")
	}
}

func TestLimiterUnblocksAfterWindow(t *testing.T) {
	c := newClock()
	l := NewLimiter(5, 15*time.Minute, c.now)
	for i := 0; i < 5; i++ {
		l.Fail("k")
	}
	c.advance(15*time.Minute + time.Second)
	if _, blocked := l.Blocked("k"); blocked {
		t.Error("pasada la ventana ya no debería bloquear")
	}
}

func TestLimiterResetClears(t *testing.T) {
	c := newClock()
	l := NewLimiter(5, 15*time.Minute, c.now)
	for i := 0; i < 5; i++ {
		l.Fail("k")
	}
	l.Reset("k")
	if _, blocked := l.Blocked("k"); blocked {
		t.Error("tras Reset no debería bloquear")
	}
}

func TestLimiterForgetsExpiredKeys(t *testing.T) {
	c := newClock()
	l := NewLimiter(5, 15*time.Minute, c.now)
	for i := 0; i < 2000; i++ {
		l.Fail(strings.Repeat("x", 1) + string(rune('A'+i%26)) + time.Duration(i).String())
	}
	c.advance(16 * time.Minute)
	l.Fail("clave-nueva")

	l.mu.Lock()
	n := len(l.fails)
	l.mu.Unlock()
	if n > 10 {
		t.Errorf("el limitador retiene %d claves caducadas; debería barrerlas", n)
	}
}

// --- servicio ---

func TestSetupThenLoginAndAuthenticate(t *testing.T) {
	svc, _, _ := newTestService(t)

	setupTok, err := svc.Setup(t.Context(), "Admin", "una-contraseña-larga")
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	u, err := svc.Authenticate(t.Context(), setupTok)
	if err != nil || u.Username != "admin" {
		t.Fatalf("Authenticate(setup) = %+v, %v; quería usuario admin", u, err)
	}

	loginTok, err := svc.Login(t.Context(), "ADMIN", "una-contraseña-larga")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if loginTok == setupTok {
		t.Error("cada login debería emitir un token nuevo")
	}
	if _, err := svc.Authenticate(t.Context(), loginTok); err != nil {
		t.Errorf("Authenticate(login): %v", err)
	}
}

func TestSetupRequired(t *testing.T) {
	svc, _, _ := newTestService(t)

	required, err := svc.SetupRequired(t.Context())
	if err != nil || !required {
		t.Fatalf("antes del setup: SetupRequired = %v, %v; quería true, nil", required, err)
	}
	if _, err := svc.Setup(t.Context(), "admin", "una-contraseña-larga"); err != nil {
		t.Fatal(err)
	}
	required, err = svc.SetupRequired(t.Context())
	if err != nil || required {
		t.Errorf("tras el setup: SetupRequired = %v, %v; quería false, nil", required, err)
	}
}

func TestSetupRejectsInvalidInput(t *testing.T) {
	svc, st, _ := newTestService(t)

	if _, err := svc.Setup(t.Context(), "ab", "una-contraseña-larga"); !errors.Is(err, ErrInvalidUsername) {
		t.Errorf("usuario corto: err = %v, quería ErrInvalidUsername", err)
	}
	if _, err := svc.Setup(t.Context(), "admin", "corta"); !errors.Is(err, ErrInvalidPassword) {
		t.Errorf("contraseña corta: err = %v, quería ErrInvalidPassword", err)
	}
	if n, _ := st.UserCount(t.Context()); n != 0 {
		t.Errorf("UserCount = %d, no debería haberse creado ningún usuario", n)
	}
}

func TestSetupTwice(t *testing.T) {
	svc, _, _ := newTestService(t)
	if _, err := svc.Setup(t.Context(), "admin", "una-contraseña-larga"); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Setup(t.Context(), "otro", "otra-contraseña-larga"); !errors.Is(err, store.ErrSetupDone) {
		t.Errorf("segundo Setup: err = %v, quería store.ErrSetupDone", err)
	}
	if err := svc.Bootstrap(t.Context(), "otro", "otra-contraseña-larga"); !errors.Is(err, store.ErrSetupDone) {
		t.Errorf("Bootstrap tras Setup: err = %v, quería store.ErrSetupDone", err)
	}
}

func TestBootstrapCreatesUserWithoutSession(t *testing.T) {
	svc, st, _ := newTestService(t)
	if err := svc.Bootstrap(t.Context(), "admin", "una-contraseña-larga"); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if n, _ := st.UserCount(t.Context()); n != 1 {
		t.Errorf("UserCount = %d, quería 1", n)
	}
	if _, err := svc.Login(t.Context(), "admin", "una-contraseña-larga"); err != nil {
		t.Errorf("Login tras Bootstrap: %v", err)
	}
}

func TestLoginUnknownUserAndWrongPasswordAreIdentical(t *testing.T) {
	svc, _, _ := newTestService(t)
	if _, err := svc.Setup(t.Context(), "admin", "una-contraseña-larga"); err != nil {
		t.Fatal(err)
	}

	_, errUnknown := svc.Login(t.Context(), "nadie", "una-contraseña-larga")
	_, errWrong := svc.Login(t.Context(), "admin", "contraseña-equivocada")
	_, errInvalidName := svc.Login(t.Context(), "a b", "una-contraseña-larga")

	for name, err := range map[string]error{"usuario inexistente": errUnknown, "contraseña incorrecta": errWrong, "usuario inválido": errInvalidName} {
		if !errors.Is(err, ErrBadCredentials) {
			t.Errorf("%s: err = %v, quería ErrBadCredentials", name, err)
		}
	}
	if errUnknown.Error() != errWrong.Error() || errWrong.Error() != errInvalidName.Error() {
		t.Error("los mensajes de error deberían ser idénticos")
	}
}

func TestAuthenticateRejectsGarbage(t *testing.T) {
	svc, _, c := newTestService(t)
	tok, err := svc.Setup(t.Context(), "admin", "una-contraseña-larga")
	if err != nil {
		t.Fatal(err)
	}

	randomTok, _, _ := NewToken()
	for name, token := range map[string]string{"vacío": "", "basura": "no-es-un-token", "aleatorio": randomTok, "manipulado": tok + "x"} {
		if _, err := svc.Authenticate(t.Context(), token); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("%s: err = %v, quería ErrUnauthenticated", name, err)
		}
	}

	c.advance(SessionTTL + time.Second)
	if _, err := svc.Authenticate(t.Context(), tok); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("token vencido: err = %v, quería ErrUnauthenticated", err)
	}
}

func TestLogoutInvalidatesSession(t *testing.T) {
	svc, _, _ := newTestService(t)
	tok, err := svc.Setup(t.Context(), "admin", "una-contraseña-larga")
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.Logout(t.Context(), tok); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := svc.Authenticate(t.Context(), tok); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("tras logout: err = %v, quería ErrUnauthenticated", err)
	}
	if err := svc.Logout(t.Context(), ""); err != nil {
		t.Errorf("Logout sin token debería ser idempotente: %v", err)
	}
}
