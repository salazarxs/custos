package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"custos/internal/auth"
	"custos/internal/hostinfo"
	"custos/internal/store"
)

const (
	testUser = "admin"
	testPass = "una-contraseña-larga"
	badPass  = "contraseña-equivocada"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type env struct {
	t     *testing.T
	srv   *httptest.Server
	clock *clock
}

func newEnv(t *testing.T, trustProxy bool) *env {
	t.Helper()
	st, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	c := &clock{t: time.Unix(1_800_000_000, 0)}
	web := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "WEB:"+r.URL.Path)
	})
	srv := httptest.NewServer(NewRouter(Deps{
		Auth:    auth.NewService(st, c.now),
		Limiter: auth.NewLimiter(5, 15*time.Minute, c.now),
		Host: func() hostinfo.Info {
			return hostinfo.Info{Hostname: "home-server", OS: "Debian 12", UptimeSeconds: 1987200}
		},
		Web:        web,
		TrustProxy: trustProxy,
	}))
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, clock: c}
}

type reqOpt func(*http.Request)

func header(k, v string) reqOpt { return func(r *http.Request) { r.Header.Set(k, v) } }
func withCookie(c *http.Cookie) reqOpt {
	return func(r *http.Request) { r.AddCookie(c) }
}

// doErr es seguro para llamarse desde otras goroutines (no usa t.Fatal).
func (e *env) doErr(method, path string, body any, opts ...reqOpt) (*http.Response, []byte, error) {
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return nil, nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rd)
	if err != nil {
		return nil, nil, err
	}
	for _, o := range opts {
		o(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp, data, err
}

func (e *env) do(method, path string, body any, opts ...reqOpt) (*http.Response, []byte) {
	e.t.Helper()
	resp, data, err := e.doErr(method, path, body, opts...)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp, data
}

func creds(user, pass string) map[string]string {
	return map[string]string{"username": user, "password": pass}
}

func sessionCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == "custos_session" {
			return c
		}
	}
	return nil
}

// setup crea el administrador y devuelve su cookie de sesión.
func (e *env) setup(opts ...reqOpt) *http.Cookie {
	e.t.Helper()
	resp, body := e.do("POST", "/api/auth/setup", creds(testUser, testPass), opts...)
	if resp.StatusCode != http.StatusCreated {
		e.t.Fatalf("setup: estado %d, cuerpo %s", resp.StatusCode, body)
	}
	c := sessionCookie(resp)
	if c == nil {
		e.t.Fatal("setup no devolvió la cookie custos_session")
	}
	return c
}

func decode(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("cuerpo no es JSON: %q (%v)", body, err)
	}
	return m
}

func errorOf(t *testing.T, body []byte) string {
	t.Helper()
	s, _ := decode(t, body)["error"].(string)
	return s
}

func wantStatus(t *testing.T, resp *http.Response, body []byte, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("estado = %d, quería %d (cuerpo: %s)", resp.StatusCode, want, body)
	}
}

// --- estado y setup ---

func TestStateBeforeSetup(t *testing.T) {
	e := newEnv(t, false)
	resp, body := e.do("GET", "/api/auth/state", nil)
	wantStatus(t, resp, body, 200)

	m := decode(t, body)
	if m["setup_required"] != true || m["authenticated"] != false {
		t.Errorf("estado = %v, quería setup_required=true y authenticated=false", m)
	}
	if _, ok := m["username"]; ok {
		t.Error("sin sesión no debería haber username")
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestSetupCreatesAdminAndSession(t *testing.T) {
	e := newEnv(t, false)
	resp, body := e.do("POST", "/api/auth/setup", creds(" Admin ", testPass))
	wantStatus(t, resp, body, 201)
	if got := decode(t, body)["username"]; got != "admin" {
		t.Errorf("username = %v, quería \"admin\" (normalizado)", got)
	}

	c := sessionCookie(resp)
	if c == nil || c.Value == "" {
		t.Fatal("falta la cookie custos_session")
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge != 30*24*3600 {
		t.Errorf("cookie = %+v, quería HttpOnly, SameSite=Strict, Path=/, Max-Age de 30 días", c)
	}
	if c.Secure {
		t.Error("por http no debería llevar Secure")
	}

	resp, body = e.do("GET", "/api/host", nil, withCookie(c))
	wantStatus(t, resp, body, 200)
	host := decode(t, body)
	if host["hostname"] != "home-server" || host["os"] != "Debian 12" || host["uptime_seconds"] != float64(1987200) {
		t.Errorf("host = %v", host)
	}

	resp, body = e.do("GET", "/api/auth/state", nil, withCookie(c))
	wantStatus(t, resp, body, 200)
	state := decode(t, body)
	if state["setup_required"] != false || state["authenticated"] != true || state["username"] != "admin" {
		t.Errorf("estado con sesión = %v", state)
	}
}

func TestSetupTwiceReturns409(t *testing.T) {
	e := newEnv(t, false)
	e.setup()

	resp, body := e.do("POST", "/api/auth/setup", creds("otro", "otra-contraseña-larga"))
	wantStatus(t, resp, body, 409)
	if got := errorOf(t, body); got != "Custos ya tiene una cuenta de administrador" {
		t.Errorf("error = %q", got)
	}
}

func TestSetupConcurrentCreatesOneAdmin(t *testing.T) {
	e := newEnv(t, false)

	const workers = 6
	codes := make(chan int, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, _, err := e.doErr("POST", "/api/auth/setup", creds("admin"+strconv.Itoa(i), testPass))
			if err != nil {
				t.Errorf("setup #%d: %v", i, err)
				return
			}
			codes <- resp.StatusCode
		}(i)
	}
	wg.Wait()
	close(codes)

	counts := map[int]int{}
	for c := range codes {
		counts[c]++
	}
	if counts[201] != 1 || counts[409] != workers-1 {
		t.Errorf("respuestas = %v, quería un 201 y %d 409", counts, workers-1)
	}
}

func TestSetupValidation(t *testing.T) {
	e := newEnv(t, false)

	resp, body := e.do("POST", "/api/auth/setup", creds("ab", testPass))
	wantStatus(t, resp, body, 400)
	if got := errorOf(t, body); got != auth.ErrInvalidUsername.Error() {
		t.Errorf("error = %q", got)
	}

	resp, body = e.do("POST", "/api/auth/setup", creds("admin", "1234567"))
	wantStatus(t, resp, body, 400)
	if got := errorOf(t, body); got != auth.ErrInvalidPassword.Error() {
		t.Errorf("error = %q", got)
	}
}

// --- login ---

func TestLoginSucceedsAndSetsCookie(t *testing.T) {
	e := newEnv(t, false)
	e.setup()

	resp, body := e.do("POST", "/api/auth/login", creds("ADMIN", testPass))
	wantStatus(t, resp, body, 200)
	if got := decode(t, body)["username"]; got != "admin" {
		t.Errorf("username = %v", got)
	}
	if c := sessionCookie(resp); c == nil || c.Value == "" || !c.HttpOnly {
		t.Errorf("cookie = %+v", c)
	}
}

func TestLoginBadCredentialsAreIdentical(t *testing.T) {
	e := newEnv(t, false)
	e.setup()

	respUnknown, bodyUnknown := e.do("POST", "/api/auth/login", creds("nadie", testPass))
	respWrong, bodyWrong := e.do("POST", "/api/auth/login", creds(testUser, badPass))

	if respUnknown.StatusCode != 401 || respWrong.StatusCode != 401 {
		t.Fatalf("estados = %d y %d, quería 401 y 401", respUnknown.StatusCode, respWrong.StatusCode)
	}
	if !bytes.Equal(bodyUnknown, bodyWrong) {
		t.Errorf("los cuerpos deberían ser idénticos: %q vs %q", bodyUnknown, bodyWrong)
	}
	if got := errorOf(t, bodyWrong); got != "Usuario o contraseña incorrectos" {
		t.Errorf("error = %q", got)
	}
	if sessionCookie(respWrong) != nil || sessionCookie(respUnknown) != nil {
		t.Error("un login fallido no debe emitir cookie")
	}
}

func TestLoginRateLimited(t *testing.T) {
	e := newEnv(t, false)
	e.setup()

	for i := 0; i < 5; i++ {
		resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass))
		wantStatus(t, resp, body, 401)
	}

	resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass))
	wantStatus(t, resp, body, 429)
	secs, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || secs <= 0 || secs > 900 {
		t.Errorf("Retry-After = %q, quería segundos entre 1 y 900", resp.Header.Get("Retry-After"))
	}
	if msg := errorOf(t, body); !regexp.MustCompile(`^Demasiados intentos\. Prueba de nuevo en \d+ min$`).MatchString(msg) {
		t.Errorf("mensaje = %q", msg)
	}

	// Durante el bloqueo, ni la contraseña correcta entra.
	resp, body = e.do("POST", "/api/auth/login", creds(testUser, testPass))
	wantStatus(t, resp, body, 429)
	if sessionCookie(resp) != nil {
		t.Error("un login bloqueado no debe emitir cookie")
	}

	// Pasada la ventana vuelve a funcionar.
	e.clock.advance(16 * time.Minute)
	resp, body = e.do("POST", "/api/auth/login", creds(testUser, testPass))
	wantStatus(t, resp, body, 200)
}

func TestLoginResetsLimiterOnSuccess(t *testing.T) {
	e := newEnv(t, false)
	e.setup()

	for i := 0; i < 4; i++ {
		e.do("POST", "/api/auth/login", creds(testUser, badPass))
	}
	resp, body := e.do("POST", "/api/auth/login", creds(testUser, testPass))
	wantStatus(t, resp, body, 200)

	for i := 0; i < 4; i++ {
		resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass))
		wantStatus(t, resp, body, 401)
	}
}

func TestForwardedForIgnoredWithoutTrustProxy(t *testing.T) {
	e := newEnv(t, false)
	e.setup()

	for i := 0; i < 5; i++ {
		resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass), header("X-Forwarded-For", "10.0.0."+strconv.Itoa(i)))
		wantStatus(t, resp, body, 401)
	}
	resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass), header("X-Forwarded-For", "10.0.0.99"))
	wantStatus(t, resp, body, 429)
}

func TestForwardedForUsedWhenProxyTrusted(t *testing.T) {
	e := newEnv(t, true)
	e.setup()

	for i := 0; i < 6; i++ {
		resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass), header("X-Forwarded-For", "10.0.0."+strconv.Itoa(i)))
		wantStatus(t, resp, body, 401)
	}
	for i := 0; i < 5; i++ {
		resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass), header("X-Forwarded-For", "10.9.9.9"))
		wantStatus(t, resp, body, 401)
	}
	resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass), header("X-Forwarded-For", "10.9.9.9"))
	wantStatus(t, resp, body, 429)
}

// El cliente puede inventar el principio de X-Forwarded-For; el proxy de confianza añade al final
// la IP real con la que se conectó. Si la clave fuera el primer valor, rotando uno inventado en cada
// intento el límite de intentos nunca se activaría.
func TestForwardedForCannotBeSpoofedToEvadeTheLimit(t *testing.T) {
	e := newEnv(t, true)
	e.setup()

	for i := 0; i < 5; i++ {
		resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass),
			header("X-Forwarded-For", "inventada-"+strconv.Itoa(i)+", 10.9.9.9"))
		wantStatus(t, resp, body, 401)
	}
	resp, body := e.do("POST", "/api/auth/login", creds(testUser, badPass),
		header("X-Forwarded-For", "inventada-99, 10.9.9.9"))
	wantStatus(t, resp, body, 429)
}

// --- sesión ---

func TestHostRequiresValidSession(t *testing.T) {
	e := newEnv(t, false)
	c := e.setup()

	tampered := &http.Cookie{Name: "custos_session", Value: "x" + c.Value}
	for name, opts := range map[string][]reqOpt{
		"sin cookie":  nil,
		"manipulada":  {withCookie(tampered)},
		"vacía":       {withCookie(&http.Cookie{Name: "custos_session", Value: ""})},
		"otro nombre": {withCookie(&http.Cookie{Name: "otra", Value: c.Value})},
	} {
		resp, body := e.do("GET", "/api/host", nil, opts...)
		if resp.StatusCode != 401 {
			t.Errorf("%s: estado %d, quería 401", name, resp.StatusCode)
			continue
		}
		if got := errorOf(t, body); got != "No has iniciado sesión" {
			t.Errorf("%s: error = %q", name, got)
		}
	}

	resp, body := e.do("GET", "/api/host", nil, withCookie(c))
	wantStatus(t, resp, body, 200)
}

func TestHostRejectsExpiredSession(t *testing.T) {
	e := newEnv(t, false)
	c := e.setup()

	e.clock.advance(auth.SessionTTL + time.Second)
	resp, body := e.do("GET", "/api/host", nil, withCookie(c))
	wantStatus(t, resp, body, 401)
}

func TestLogoutInvalidatesSession(t *testing.T) {
	e := newEnv(t, false)
	c := e.setup()

	resp, body := e.do("POST", "/api/auth/logout", nil, withCookie(c))
	wantStatus(t, resp, body, 204)
	cleared := sessionCookie(resp)
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("logout debería borrar la cookie, recibí %+v", cleared)
	}

	resp, body = e.do("GET", "/api/host", nil, withCookie(c))
	wantStatus(t, resp, body, 401)
}

func TestLogoutIsIdempotent(t *testing.T) {
	e := newEnv(t, false)
	resp, body := e.do("POST", "/api/auth/logout", nil)
	wantStatus(t, resp, body, 204)
}

func TestSecureCookieOnlyUnderHTTPS(t *testing.T) {
	for _, trust := range []bool{true, false} {
		e := newEnv(t, trust)
		c := e.setup(header("X-Forwarded-Proto", "https"))
		if c.Secure != trust {
			t.Errorf("TrustProxy=%v: Secure = %v, quería %v", trust, c.Secure, trust)
		}
	}
}

// --- endurecimiento ---

func TestCrossOriginPostRejected(t *testing.T) {
	e := newEnv(t, false)

	for _, origin := range []string{"http://evil.example", "null"} {
		resp, body := e.do("POST", "/api/auth/login", creds(testUser, testPass), header("Origin", origin))
		if resp.StatusCode != 403 {
			t.Errorf("Origin %q: estado %d (%s), quería 403", origin, resp.StatusCode, body)
		}
	}

	resp, body := e.do("POST", "/api/auth/login", creds(testUser, testPass), header("Origin", e.srv.URL))
	if resp.StatusCode == 403 {
		t.Errorf("mismo origen rechazado: %s", body)
	}

	resp, body = e.do("GET", "/api/auth/state", nil, header("Origin", "http://evil.example"))
	wantStatus(t, resp, body, 200) // las lecturas no se bloquean por Origin
}

func TestOriginMatchesForwardedHostWhenProxyTrusted(t *testing.T) {
	opts := []reqOpt{header("Origin", "https://custos.casa.lan"), header("X-Forwarded-Host", "custos.casa.lan")}

	trusted := newEnv(t, true)
	if resp, body := trusted.do("POST", "/api/auth/login", creds(testUser, testPass), opts...); resp.StatusCode == 403 {
		t.Errorf("con TrustProxy debería aceptar X-Forwarded-Host: %s", body)
	}

	untrusted := newEnv(t, false)
	if resp, _ := untrusted.do("POST", "/api/auth/login", creds(testUser, testPass), opts...); resp.StatusCode != 403 {
		t.Errorf("sin TrustProxy se ignora X-Forwarded-Host: estado %d, quería 403", resp.StatusCode)
	}
}

func TestOversizedBodyRejected(t *testing.T) {
	e := newEnv(t, false)
	big := `{"username":"admin","password":"` + strings.Repeat("a", 32*1024) + `"}`
	resp, body := e.do("POST", "/api/auth/setup", big)
	wantStatus(t, resp, body, 413)
}

func TestMalformedJSONReturns400(t *testing.T) {
	e := newEnv(t, false)
	resp, body := e.do("POST", "/api/auth/login", "{esto no es json")
	wantStatus(t, resp, body, 400)
	if errorOf(t, body) == "" {
		t.Error("debería traer un mensaje de error en español")
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t, false)
	for _, path := range []string{"/api/auth/state", "/api/nope", "/monitores"} {
		resp, _ := e.do("GET", path, nil)
		h := resp.Header
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: faltan cabeceras de seguridad: %v", path, h)
		}
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("%s: CSP = %q", path, csp)
		}
	}
}

// --- enrutado ---

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	e := newEnv(t, false)
	resp, body := e.do("GET", "/api/nope", nil)
	wantStatus(t, resp, body, 404)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
	if got := errorOf(t, body); got != "No encontrado" {
		t.Errorf("error = %q", got)
	}
}

func TestNonAPIPathsGoToWebHandler(t *testing.T) {
	e := newEnv(t, false)
	resp, body := e.do("GET", "/monitores", nil)
	wantStatus(t, resp, body, 200)
	if string(body) != "WEB:/monitores" {
		t.Errorf("cuerpo = %q", body)
	}
}
