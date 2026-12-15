# Custos — Hito 1: esqueleto Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Un binario Go que sirve una SPA React embebida con el layout del mockup, cuenta de administrador (configuración inicial + login) sobre SQLite con migraciones, e imagen Docker con `compose.yaml`.

**Architecture:** Un solo proceso `custos` con módulos internos (`config`, `store`, `auth`, `hostinfo`, `api`, `webui`) que escucha en un puerto y sirve API JSON y SPA. La SPA (`web/`, Vite) se compila y se copia a `internal/webui/dist` para embeberla con `embed.FS`. Este hito no incluye monitores, métricas, logs, alertas ni página de estado: esas rutas son pantallas vacías.

**Tech Stack:** Go 1.27, `net/http`, `modernc.org/sqlite`, `golang.org/x/crypto/argon2`; React + TypeScript + Vite, React Router, TanStack Query, Vitest + Testing Library, CSS Modules, `@fontsource/ibm-plex-*`.

**Spec:** `docs/superpowers/specs/2026-12-09-custos-stack-design.md` (hito 1). Mockup: `inspiracion/custos-ui.html`, resumido en `CLAUDE.md`.

## Global Constraints

- Todo texto de la interfaz va en español. Números con coma decimal y un espacio antes de la unidad (`99,41 %`). Se usa un espacio de no separación (U+00A0).
- Tema oscuro únicamente, con los tokens de `CLAUDE.md`. Tipografía IBM Plex Sans 400/500/600 para la UI e IBM Plex Mono 400/500 para números, hosts y logs, con `font-variant-numeric: tabular-nums`.
- Radio 8 px en controles y 12 px en tarjetas; alto de control 40 px; padding de página 32 px; transiciones de color de 150 ms con `cubic-bezier(0.22,1,0.36,1)`; foco `2px solid #7AB8FF`.
- Un solo proceso, un solo puerto, SPA embebida (`embed.FS`), SQLite en modo WAL con `modernc.org/sqlite` (sin CGO).
- Presupuesto: menos de 50 MB de RSS y menos de 2 % de un núcleo, en una Raspberry Pi 4.
- Un único administrador, creado en el primer arranque, con sesión por cookie.
- Endurecimiento del login: límite de intentos, cookie `SameSite=Strict`, verificación de `Origin` y `Secure` cuando corre bajo HTTPS.
- El directorio de datos se crea con permisos `0700`. Si ya existe, no se le cambia el modo.
- La compilación debe cubrir `linux/amd64` y `linux/arm64`, sin CGO.
- Herramientas de desarrollo (ya instaladas): Go 1.27.3, Node 22, pnpm 11, Docker 28, GNU Make 3.81. Con Make 3.81 no se pueden usar funciones de Make 4.

## Review Focus

Entradas y condiciones que el spec no nombra y que más probablemente se encuentre quien use el software. Cada una tiene su test en la tarea indicada.

1. **El setup se llama dos veces, o dos veces a la vez.** Debe existir un solo administrador y la segunda llamada recibe 409. Tareas 2 y 5.
2. **Usuario inexistente frente a contraseña incorrecta.** La respuesta debe ser idéntica (estado y cuerpo), y una contraseña correcta enviada durante un bloqueo por intentos también se rechaza. Tareas 3 y 5.
3. **Sesiones muertas.** Una cookie manipulada, vencida o ya cerrada con logout da 401, no 500 ni acceso. Tareas 3 y 5.
4. **Directorio de datos sin permiso de escritura.** Es lo que pasa con un bind mount de root y el contenedor sin privilegios. Debe terminar con un mensaje en español que diga qué carpeta y qué hacer, no con un panic. Tarea 7.
5. **Rutas desconocidas.** `/api/lo-que-sea` responde 404 en JSON y no el `index.html`. Un archivo inexistente con extensión, como `/assets/x.js`, responde 404. Una ruta de la SPA, como `/monitores`, recibe `index.html`. Si la interfaz no se compiló, responde 503 con un mensaje claro. Tarea 6.

## Contrato de la API (lo implementa la tarea 5 y lo consume la SPA en las tareas 9 y 10)

| Método y ruta | Auth | Éxito | Errores |
|---|---|---|---|
| `GET /api/auth/state` | no | `200 {"setup_required":bool,"authenticated":bool,"username":string?}` | |
| `POST /api/auth/setup` `{username,password}` | no | `201 {"username"}` + `Set-Cookie` | `400` validación · `409` ya existe administrador |
| `POST /api/auth/login` `{username,password}` | no | `200 {"username"}` + `Set-Cookie` | `401` credenciales · `429` + `Retry-After` |
| `POST /api/auth/logout` | no | `204`, borra la cookie (idempotente) | |
| `GET /api/host` | sí | `200 {"hostname":string,"os":string,"uptime_seconds":number}` | `401` |
| cualquier otra `/api/*` | | | `404 {"error":"No encontrado"}` |

- Los errores son `{"error":"<mensaje en español>"}`. Mensajes fijos: `401 → "Usuario o contraseña incorrectos"`; sin sesión → `"No has iniciado sesión"`; `409 → "Custos ya tiene una cuenta de administrador"`; `429 → "Demasiados intentos. Prueba de nuevo en N min"`.
- Cookie `custos_session`: `HttpOnly`, `SameSite=Strict`, `Path=/`, `Max-Age` de 30 días.
- Usuario: 3–32 caracteres entre `[a-z0-9._-]` (se recorta y pasa a minúsculas). Contraseña: 8–128 caracteres.
- `uptime_seconds <= 0` o `os == ""` significan "desconocido" y la UI omite ese dato.

---

### Task 1: Repositorio, módulo Go y configuración

**Files:**
- Create: `go.mod` (`module custos`), `internal/config/config.go`, `internal/config/config_test.go`
- Modify: `.gitignore` (se mantiene `/web/dist/` y se añaden `/internal/webui/dist/*` y `!/internal/webui/dist/.gitkeep`, para que el build embebido no se versione pero la carpeta sí exista)
- Create: `internal/webui/dist/.gitkeep`

**Interfaces:**
- Produces:
  ```go
  package config
  type Config struct {
      Port          int    // CUSTOS_PORT, por defecto 8420, rango 1–65535
      DataDir       string // CUSTOS_DATA_DIR, por defecto "./data"
      AdminPassword string // CUSTOS_ADMIN_PASSWORD, opcional
      TrustProxy    bool   // CUSTOS_TRUST_PROXY: solo "1" o "true" activan
      HostRoot      string // HOST_ROOT, por defecto "/"
      HostProc      string // HOST_PROC, por defecto "/proc"
  }
  func Load(getenv func(string) string) (Config, error)
  ```

- [ ] **Step 1: Confirmar git con el usuario.** El repo no está inicializado y el usuario rechazó un `git init` durante el diseño. Antes de seguir, pedirle que lo autorice o que lo ejecute él con `! git init -b main`. Si prefiere no usar git, se omiten todos los pasos de commit.
- [ ] **Step 2: Escribir los tests en `config_test.go`.**
  - `TestLoadDefaults`: con un `getenv` vacío da `Port 8420`, `DataDir "./data"`, `HostRoot "/"`, `HostProc "/proc"`, `TrustProxy false`.
  - `TestLoadOverrides`: respeta cada variable.
  - `TestLoadRejectsInvalidPort`: `"abc"`, `"0"` y `"70000"` devuelven un error que contiene `CUSTOS_PORT`.
  - `TestTrustProxyParsing`: `"1"` y `"true"` dan `true`; `""`, `"0"` y `"no"` dan `false`.
- [ ] **Step 3: Ejecutar** `go test ./internal/config -v`. Esperado: FAIL, el paquete no compila.
- [ ] **Step 4: Crear `go.mod`** con `go mod init custos` e implementar `Load`. Los errores van en español, por ejemplo `CUSTOS_PORT inválido: "abc" (usa un número entre 1 y 65535)`.
- [ ] **Step 5: Ajustar `.gitignore`** como se indica arriba y crear `internal/webui/dist/.gitkeep`.
- [ ] **Step 6: Ejecutar** `go test ./internal/config -v`. Esperado: PASS.
- [ ] **Step 7: Commit.** `git add -A && git commit -m "chore: módulo Go, configuración y .gitignore"`. Es el primer commit: incluye `CLAUDE.md`, `inspiracion/` y `docs/`.

### Task 2: Almacenamiento SQLite y migraciones

**Files:**
- Create: `internal/store/store.go`, `internal/store/migrate.go`, `internal/store/users.go`, `internal/store/sessions.go`, `internal/store/migrations/0001_auth.sql`, `internal/store/store_test.go`

**Interfaces:**
- Produces:
  ```go
  package store
  var ErrNotFound = errors.New("no encontrado")
  var ErrSetupDone = errors.New("ya existe un administrador")
  type User struct { ID int64; Username, PasswordHash string; CreatedAt time.Time }
  func Open(ctx context.Context, dir string) (*Store, error)
  func (s *Store) Close() error
  func (s *Store) UserCount(ctx context.Context) (int, error)
  func (s *Store) CreateFirstUser(ctx context.Context, username, passwordHash string) (User, error) // ErrSetupDone si ya hay un usuario
  func (s *Store) UserByUsername(ctx context.Context, username string) (User, error)               // ErrNotFound
  func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID int64, expiresAt time.Time) error
  func (s *Store) UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (User, error) // ErrNotFound si no existe o venció
  func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error
  func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)
  ```

- [ ] **Step 1: Escribir los tests en `store_test.go`** (cada uno abre un `Store` sobre `t.TempDir()`).
  - `TestOpenCreatesDataDirWithMode0700`: la carpeta no existía y queda con modo `0700`.
  - `TestOpenKeepsExistingDirMode`: una carpeta que ya existía con modo `0750` conserva ese modo.
  - `TestOpenIsIdempotentAcrossRestarts`: abrir, cerrar y abrir de nuevo no falla y `schema_migrations` tiene una fila por migración.
  - `TestCreateFirstUserOnlyOnce`: la segunda llamada devuelve `ErrSetupDone`.
  - `TestCreateFirstUserConcurrent`: 8 goroutines llaman a la vez; exactamente una devuelve `nil` y `UserCount` es 1.
  - `TestUserBySessionExpired`: una sesión con `expiresAt` anterior a `now` devuelve `ErrNotFound`; una vigente devuelve el usuario.
  - `TestDeleteExpiredSessions`: borra solo las vencidas y devuelve cuántas.
- [ ] **Step 2: Ejecutar** `go test ./internal/store -v`. Esperado: FAIL, no compila.
- [ ] **Step 3: Implementar `Open`.**
  - Si la carpeta no existe, crearla con `MkdirAll(dir, 0700)`. Si existe, no tocar su modo: forzar un `Chmod` ocultaría el problema de permisos que la tarea 7 debe reportar.
  - Abrir `custos.db` con el driver `modernc.org/sqlite` y los pragmas `journal_mode(WAL)`, `busy_timeout(5000)` y `foreign_keys(1)`.
  - Usar `SetMaxOpenConns(1)`: un solo escritor evita `SQLITE_BUSY`. Se revisa en el hito 3, cuando entren las escrituras en lote de métricas.
- [ ] **Step 4: Implementar las migraciones** en `migrate.go`.
  - Leer `migrations/*.sql` con `embed.FS`, ordenados por nombre. El número del prefijo es la versión.
  - Aplicar cada una dentro de una transacción y registrarla en `schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER)`.
  - `0001_auth.sql` define:
    - `users(id INTEGER PRIMARY KEY, username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, created_at INTEGER NOT NULL)`
    - `sessions(token_hash BLOB PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL)` y un índice sobre `expires_at`.
  - Las fechas se guardan como segundos Unix.
- [ ] **Step 5: Implementar usuarios y sesiones.** `CreateFirstUser` es una sola sentencia atómica: `INSERT … SELECT ?,?,? WHERE NOT EXISTS (SELECT 1 FROM users)`. Si afecta 0 filas, devuelve `ErrSetupDone`.
- [ ] **Step 6: Ejecutar** `go test ./internal/store -race -v`. Esperado: PASS.
- [ ] **Step 7: Commit.** `git add internal/store go.mod go.sum && git commit -m "feat(store): SQLite con migraciones, usuarios y sesiones"`.

### Task 3: Autenticación (hash, tokens, límite de intentos, servicio)

**Files:**
- Create: `internal/auth/password.go`, `internal/auth/token.go`, `internal/auth/validate.go`, `internal/auth/limiter.go`, `internal/auth/service.go`, `internal/auth/auth_test.go`

**Interfaces:**
- Consumes: el `store.Store` de la tarea 2.
- Produces:
  ```go
  package auth
  var ErrBadCredentials, ErrUnauthenticated, ErrInvalidUsername, ErrInvalidPassword error
  const SessionTTL = 30 * 24 * time.Hour
  func HashPassword(pw string) (string, error)        // cadena PHC: $argon2id$v=19$m=19456,t=2,p=1$<sal>$<hash>
  func VerifyPassword(encoded, pw string) bool        // lee los parámetros de la cadena; comparación en tiempo constante
  func NewToken() (token string, hash []byte, err error) // 32 bytes aleatorios en base64url; hash = SHA-256
  func HashToken(token string) []byte
  func NormalizeUsername(s string) (string, error)    // ErrInvalidUsername
  func ValidatePassword(s string) error               // ErrInvalidPassword
  func NewLimiter(max int, window time.Duration, now func() time.Time) *Limiter
  func (l *Limiter) Blocked(key string) (retryAfter time.Duration, blocked bool)
  func (l *Limiter) Fail(key string)
  func (l *Limiter) Reset(key string)
  func NewService(st *store.Store, now func() time.Time) *Service
  func (s *Service) Bootstrap(ctx context.Context, username, password string) error             // crea el primer usuario; store.ErrSetupDone si ya existe
  func (s *Service) Setup(ctx context.Context, username, password string) (token string, err error) // Bootstrap + sesión
  func (s *Service) Login(ctx context.Context, username, password string) (token string, err error) // ErrBadCredentials
  func (s *Service) Authenticate(ctx context.Context, token string) (store.User, error)         // ErrUnauthenticated
  func (s *Service) Logout(ctx context.Context, token string) error
  ```

- [ ] **Step 1: Escribir los tests en `auth_test.go`** (el servicio usa un `Store` temporal y un reloj falso).
  - `TestHashVerifyRoundTrip`: `VerifyPassword(h, "correcta")` es `true` y `VerifyPassword(h, "otra")` es `false`.
  - `TestHashesDifferForSamePassword`: dos hashes de la misma contraseña son distintos.
  - `TestHashUsesPHCParams`: el hash empieza con `$argon2id$v=19$m=19456,t=2,p=1$`.
  - `TestVerifyRejectsMalformedHash`: `""` y `"basura"` devuelven `false` sin panic.
  - `TestNormalizeUsername`: `"  Admin "` da `"admin"`; `"ab"`, 33 caracteres y `"a b"` dan `ErrInvalidUsername`.
  - `TestValidatePassword`: 7 caracteres y 129 caracteres dan `ErrInvalidPassword`; 8 y 128 son válidos.
  - `TestTokenHashMatches`: `HashToken(token)` es igual al `hash` devuelto por `NewToken`, y dos tokens nunca coinciden.
  - `TestLimiterBlocksAfterMaxFailures`: con max 5, la 5.ª falla bloquea y `retryAfter > 0`.
  - `TestLimiterUnblocksAfterWindow`: al avanzar el reloj más allá de la ventana, ya no bloquea.
  - `TestLimiterResetClears`.
  - `TestLoginUnknownUserAndWrongPasswordAreIdentical`: ambos devuelven un error para el que `errors.Is(err, ErrBadCredentials)` es verdadero.
  - `TestAuthenticateRejectsGarbage`: `""`, un token aleatorio y un token vencido dan `ErrUnauthenticated`.
  - `TestLogoutInvalidatesSession`: después de `Logout`, `Authenticate` con ese token da `ErrUnauthenticated`.
  - `TestSetupTwice`: la segunda llamada falla con `store.ErrSetupDone` (`errors.Is`).
- [ ] **Step 2: Ejecutar** `go test ./internal/auth -v`. Esperado: FAIL, no compila.
- [ ] **Step 3: Implementar `password.go` con `golang.org/x/crypto/argon2` (`IDKey`, salt de 16 bytes, clave de 32).** Se usan los parámetros mínimos de OWASP (m=19 MiB, t=2, p=1) a propósito: con los de 64 MiB el login rompería el presupuesto de 50 MB de RSS en la Pi.
- [ ] **Step 4: Implementar `token.go`, `validate.go` y `limiter.go`.** El limitador usa una ventana deslizante en memoria por clave, protegida con un mutex.
- [ ] **Step 5: Implementar `service.go`.** El token se entrega en claro al cliente y solo su hash SHA-256 llega a `store`. Con un usuario inexistente, `Login` igual verifica la contraseña contra un hash ficticio (calculado una vez con `sync.Once`), para que el tiempo de respuesta no delate si el usuario existe. Esto no tiene test, porque medir tiempos es inestable: se revisa leyendo el código.
- [ ] **Step 6: Ejecutar** `go test ./internal/auth -race -v`. Esperado: PASS.
- [ ] **Step 7: Commit.** `git add internal/auth go.mod go.sum && git commit -m "feat(auth): argon2id, sesiones, límite de intentos y servicio"`.

### Task 4: Información del host

**Files:**
- Create: `internal/hostinfo/hostinfo.go`, `internal/hostinfo/hostinfo_test.go`

**Interfaces:**
- Produces:
  ```go
  package hostinfo
  type Info struct {
      Hostname      string `json:"hostname"`
      OS            string `json:"os"`
      UptimeSeconds int64  `json:"uptime_seconds"`
  }
  func Read(root, proc string) Info // nunca falla: lo que no se pueda leer queda vacío o en 0
  ```

- [ ] **Step 1: Escribir los tests** (con archivos falsos bajo `t.TempDir()`, usado como `root` y `proc`).
  - `TestReadDebian`: `etc/hostname` con `home-server`, `etc/os-release` con `ID=debian` y `VERSION_ID="12"`, y `uptime` con `1987200.55 123.4` dan `{"home-server", "Debian 12", 1987200}`.
  - `TestReadOSWithoutVersionID`: `ID=arch` sin `VERSION_ID` da `"Arch"`.
  - `TestReadMissingFilesFallsBack`: sin ningún archivo, `Hostname` toma el valor de `os.Hostname()`, `OS` es `""` y `UptimeSeconds` es 0.
- [ ] **Step 2: Ejecutar** `go test ./internal/hostinfo -v`. Esperado: FAIL.
- [ ] **Step 3: Implementar `Read`.** El nombre del sistema es la primera letra de `ID` en mayúscula más ` ` más `VERSION_ID` (sin comillas, si existe). Se lee a mano, sin gopsutil: este hito no lo necesita.
- [ ] **Step 4: Ejecutar** `go test ./internal/hostinfo -v`. Esperado: PASS.
- [ ] **Step 5: Commit.** `git add internal/hostinfo && git commit -m "feat(hostinfo): nombre, sistema y uptime del host"`.

### Task 5: API HTTP

**Files:**
- Create: `internal/api/router.go`, `internal/api/auth_handlers.go`, `internal/api/host_handler.go`, `internal/api/middleware.go`, `internal/api/api_test.go`

**Interfaces:**
- Consumes: `auth.Service`, `auth.Limiter`, `hostinfo.Info`.
- Produces:
  ```go
  package api
  type Deps struct {
      Auth       *auth.Service
      Limiter    *auth.Limiter        // 5 fallos por 15 min por IP
      Host       func() hostinfo.Info
      Web        http.Handler         // todo lo que no sea /api/
      TrustProxy bool
      Now        func() time.Time
  }
  func NewRouter(d Deps) http.Handler
  ```

- [ ] **Step 1: Escribir los tests en `api_test.go`** (`httptest.NewServer` con un `Store` temporal; la tabla de arriba fija estados y cuerpos).
  - `TestStateBeforeSetup`: `setup_required` es `true` y `authenticated` es `false`.
  - `TestSetupCreatesAdminAndSession`: responde 201 con una cookie `custos_session` `HttpOnly` y `SameSite=Strict`, y con esa cookie `GET /api/host` responde 200.
  - `TestSetupTwiceReturns409`: el cuerpo es `{"error":"Custos ya tiene una cuenta de administrador"}`.
  - `TestSetupValidation`: usuario `"ab"` y contraseña de 7 caracteres dan 400 con el mensaje en español.
  - `TestLoginBadCredentialsAreIdentical`: usuario inexistente y contraseña incorrecta dan el mismo estado 401 y el mismo cuerpo, byte a byte.
  - `TestLoginRateLimited`: tras 5 fallos desde la misma IP, el 6.º intento da 429 con `Retry-After`, y una contraseña correcta enviada en ese momento también da 429.
  - `TestLoginResetsLimiterOnSuccess`: 4 fallos y luego un acierto; los siguientes fallos empiezan de cero.
  - `TestHostRequiresValidSession`: sin cookie, con cookie manipulada y con cookie de una sesión cerrada con logout dan 401 `{"error":"No has iniciado sesión"}`.
  - `TestLogoutIsIdempotent`: sin sesión responde 204.
  - `TestCrossOriginPostRejected`: un `POST` con `Origin: http://evil.example` da 403, y con el mismo host da 2xx.
  - `TestOriginMatchesForwardedHostWhenProxyTrusted`: con `TrustProxy` activo se compara contra `X-Forwarded-Host`; con `TrustProxy` desactivado ese encabezado se ignora.
  - `TestOversizedBodyRejected`: un cuerpo de 32 KiB da 413. `TestMalformedJSONReturns400`: JSON roto da 400, no 500.
  - `TestSecureCookieOnlyUnderHTTPS`: con `TrustProxy` y `X-Forwarded-Proto: https` la cookie lleva `Secure`; con `TrustProxy` desactivado ese encabezado se ignora y no lleva `Secure`.
  - `TestForwardedForIgnoredWithoutTrustProxy`: sin `TrustProxy`, un `X-Forwarded-For` falso no cambia la clave del limitador.
  - `TestUnknownAPIPathIsJSON404`: `/api/nope` da `404 {"error":"No encontrado"}` con `Content-Type: application/json`.
  - `TestNonAPIPathsGoToWebHandler`: `/monitores` llega al `Web` inyectado.
  - `TestSecurityHeaders`: las respuestas llevan `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` y un `Content-Security-Policy` con `default-src 'self'`.
- [ ] **Step 2: Ejecutar** `go test ./internal/api -v`. Esperado: FAIL.
- [ ] **Step 3: Implementar el router** con `http.ServeMux` y patrones por método (`"POST /api/auth/login"`). `/api/` captura todo lo desconocido y devuelve el 404 JSON. El resto va a `Deps.Web`.
- [ ] **Step 4: Implementar los middlewares** en `middleware.go`.
  - Límite de cuerpo de 16 KiB con `http.MaxBytesReader`.
  - Verificación de `Origin` en `POST`, `PUT`, `PATCH` y `DELETE`: si viene `Origin`, su host debe coincidir con `r.Host` (o con `X-Forwarded-Host` cuando `TrustProxy`); si no viene, se permite.
  - Cabeceras de seguridad. CSP: `default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'`.
  - `requireAuth`, que lee la cookie y llama a `Auth.Authenticate`.
  - IP del cliente: `RemoteAddr`; solo con `TrustProxy` se usa el primer valor de `X-Forwarded-For`.
  - Marca `Secure` en la cookie si `r.TLS != nil` o, con `TrustProxy`, si `X-Forwarded-Proto` es `https`.
- [ ] **Step 5: Implementar los handlers.** En login, comprobar `Limiter.Blocked` **antes** de mirar las credenciales; llamar a `Fail` cuando falle y a `Reset` cuando acierte. En `/api/auth/state`, `setup_required` sale de `UserCount == 0`.
- [ ] **Step 6: Ejecutar** `go test ./internal/api -race -v`. Esperado: PASS.
- [ ] **Step 7: Commit.** `git add internal/api && git commit -m "feat(api): autenticación, host y endurecimiento HTTP"`.

### Task 6: Servidor de la SPA embebida

**Files:**
- Create: `internal/webui/webui.go`, `internal/webui/webui_test.go`

**Interfaces:**
- Produces:
  ```go
  package webui
  func NewHandler(fsys fs.FS) http.Handler // sirve fsys con fallback a index.html
  func Handler() http.Handler              // NewHandler sobre //go:embed all:dist
  ```

- [ ] **Step 1: Escribir los tests con `fstest.MapFS`.**
  - `TestServesExistingFile`: `/assets/app.js` responde 200 con `Cache-Control: public, max-age=31536000, immutable`.
  - `TestIndexIsNotCached`: `/` y `/index.html` responden con `Cache-Control: no-cache`.
  - `TestSPAFallbackForRoutes`: `/monitores` y `/monitores/nuevo` devuelven el contenido de `index.html` con 200.
  - `TestMissingAssetIs404`: `/assets/falta.js` y `/favicon.ico` inexistentes dan 404, no `index.html`.
  - `TestPathTraversalDoesNotEscape`: `/../../etc/passwd` no devuelve contenido fuera del FS (200 con `index.html` o 404).
  - `TestPostIsRejected`: `POST /` da 405.
  - `TestMissingBuildReturns503`: con un FS sin `index.html`, cualquier ruta da 503 con el texto `La interfaz no está compilada. Ejecuta make build.`
- [ ] **Step 2: Ejecutar** `go test ./internal/webui -v`. Esperado: FAIL.
- [ ] **Step 3: Implementar `NewHandler`.**
  - Normalizar la ruta con `path.Clean`.
  - Si existe el archivo, servirlo con `http.ServeContent`.
  - Si no existe y la ruta no tiene extensión, servir `index.html`.
  - Si no existe y tiene extensión, 404.
  - Si no hay `index.html` en el FS, 503.
  - Solo `GET` y `HEAD`.
  - `Handler()` usa `//go:embed all:dist` con `fs.Sub(embedded, "dist")`.
- [ ] **Step 4: Ejecutar** `go test ./internal/webui -v`. Esperado: PASS.
- [ ] **Step 5: Commit.** `git add internal/webui && git commit -m "feat(webui): SPA embebida con fallback a index.html"`.

### Task 7: Arranque del proceso

**Files:**
- Create: `cmd/custos/main.go`, `cmd/custos/run.go`, `cmd/custos/run_test.go`

**Interfaces:**
- Consumes: `config.Load`, `store.Open`, `auth.NewService`, `api.NewRouter`, `webui.Handler`, `hostinfo.Read`.
- Produces: `func run(ctx context.Context, cfg config.Config, ln net.Listener) error` (bloquea hasta que `ctx` se cancela y devuelve `nil` tras un apagado limpio).

- [ ] **Step 1: Escribir los tests en `run_test.go`** (listener en `127.0.0.1:0` y `DataDir` temporal).
  - `TestRunServesAndShutsDown`: `GET /api/auth/state` responde 200; al cancelar el contexto, `run` devuelve `nil`.
  - `TestRunSeedsAdminFromEnv`: con `cfg.AdminPassword = "una-contraseña-larga"`, `POST /api/auth/login` con `admin` y esa contraseña da 200 sin pasar por `setup`; con la variable vacía, `setup_required` es `true`.
  - `TestRunFailsCleanlyWhenDataDirIsUnwritable`: con una carpeta en modo `0500` (se omite si `os.Geteuid() == 0`), `run` devuelve un error en español que contiene la ruta y la frase `permisos de escritura`, y no entra en pánico.
- [ ] **Step 2: Ejecutar** `go test ./cmd/custos -v`. Esperado: FAIL.
- [ ] **Step 3: Implementar `run`.**
  - Abrir el `Store` y, si no hay usuarios y `AdminPassword != ""`, llamar a `Bootstrap("admin", …)`.
  - Montar el router con `auth.NewLimiter(5, 15*time.Minute, time.Now)` y `Host: func() hostinfo.Info { return hostinfo.Read(cfg.HostRoot, cfg.HostProc) }`.
  - `http.Server` con `ReadHeaderTimeout: 10s` e `IdleTimeout: 120s`. No se pone `WriteTimeout`, porque los logs por SSE del hito 4 lo necesitan.
  - Una goroutine borra sesiones vencidas cada hora y al arrancar.
  - Apagado ordenado con 5 s de gracia.
  - El error de la carpeta de datos dice qué carpeta y sugiere `chown 65532:65532` para el contenedor.
- [ ] **Step 4: Implementar `main.go`.**
  - Cargar la configuración con `os.Getenv`.
  - Abrir el listener en `:PORT`.
  - Capturar `SIGINT` y `SIGTERM` con `signal.NotifyContext`.
  - Registrar con `log/slog` (texto).
  - Ante un error, imprimirlo en `stderr` y salir con código 1.
- [ ] **Step 5: Ejecutar** `go test ./... -race`. Esperado: PASS. Después `go run ./cmd/custos` y `curl -s localhost:8420/api/auth/state` devuelve `{"setup_required":true,"authenticated":false}`; `curl -si localhost:8420/` devuelve 503 con el aviso de que falta compilar la interfaz.
- [ ] **Step 6: Commit.** `git add cmd && git commit -m "feat: arranque del proceso, apagado ordenado y administrador inicial por entorno"`.

### Task 8: Andamiaje de la SPA, tokens y formato

**Files:**
- Create: `web/package.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/index.html`, `web/src/main.tsx`, `web/src/styles/tokens.css`, `web/src/styles/global.css`, `web/src/lib/format.ts`, `web/src/lib/format.test.ts`, `web/src/test/setup.ts`

**Interfaces:**
- Produces:
  ```ts
  // web/src/lib/format.ts — todas devuelven texto con U+00A0 antes de la unidad
  export function formatNumber(n: number, maxDecimals?: number): string       // coma decimal, sin ceros finales
  export function formatPercent(n: number, maxDecimals = 2): string           // 99.41 → "99,41 %", 100 → "100 %"
  export function formatUptime(seconds: number): string                       // solo la unidad mayor
  ```

- [ ] **Step 1: Crear el proyecto a mano** (sin `pnpm create`).
  - Dependencias: `react`, `react-dom`, `react-router-dom`, `@tanstack/react-query`, `@fontsource/ibm-plex-sans`, `@fontsource/ibm-plex-mono`.
  - Dependencias de desarrollo: `vite`, `@vitejs/plugin-react`, `typescript`, `vitest`, `jsdom`, `@testing-library/react`, `@testing-library/jest-dom`, `@testing-library/user-event`, `@types/react`, `@types/react-dom`.
  - Scripts: `dev`, `build` (`tsc --noEmit && vite build`), `test` (`vitest run`).
  - `vite.config.ts`: plugin de React, `test: { environment: 'jsdom', setupFiles: ['./src/test/setup.ts'] }`, y proxy de `/api` hacia `http://localhost:8420` **sin** `changeOrigin`. Con `changeOrigin` el `Host` cambia y la verificación de `Origin` de la tarea 5 rechazaría todos los `POST` en desarrollo.
  - `index.html`: `<html lang="es">`, `<meta name="color-scheme" content="dark">` y título `Custos`.
- [ ] **Step 2: Escribir `format.test.ts`** (`NBSP = " "`).
  - `formatNumber(99.41, 2)` es `"99,41"` y `formatNumber(9.4, 1)` es `"9,4"`.
  - `formatPercent(99.41)` es `` `99,41${NBSP}%` ``, `formatPercent(100)` es `` `100${NBSP}%` `` y `formatPercent(99.9)` es `` `99,9${NBSP}%` ``.
  - `formatUptime(1_987_200)` es `` `23${NBSP}d` ``, `formatUptime(10_800)` es `` `3${NBSP}h` ``, `formatUptime(300)` es `` `5${NBSP}min` `` y `formatUptime(30)` es `"menos de 1 min"`.
- [ ] **Step 3: Ejecutar** `pnpm --dir web test`. Esperado: FAIL, `format.ts` no existe.
- [ ] **Step 4: Implementar `format.ts`** con `Intl.NumberFormat('es-ES')`.
- [ ] **Step 5: Escribir `tokens.css`** con las variables en `:root`. Valores exactos de `CLAUDE.md`:
  ```css
  :root {
    color-scheme: dark;
    --bg-page:#141415; --bg-sidebar:#0E0F10; --bg-card:#19191B; --bg-raised:#232325;
    --border:rgba(237,237,237,0.08);
    --text:#EDEDED; --text-2:#A1A1A6; --text-muted:#85858B;
    --accent:#7AB8FF; --accent-hover:#A8D0FF;
    --up:#4CC38A; --up-bar:#3E9C6F; --down:#E5484D; --down-log:#F07075; --warn:#D6A24A;
    --radius-control:8px; --radius-card:12px; --control-h:40px; --page-pad:32px;
    --ease:cubic-bezier(0.22,1,0.36,1); --dur:150ms;
    --font-sans:'IBM Plex Sans',system-ui,sans-serif;
    --font-mono:'IBM Plex Mono',ui-monospace,monospace;
  }
  ```
- [ ] **Step 6: Escribir `global.css`.** Reset del `body` (margen 0, fondo `--bg-page`, color `--text`, fuente `--font-sans`, `font-variant-numeric: tabular-nums`), enlaces con `--accent` y hover `--accent-hover`, transición de color de `--dur` con `--ease`, y foco `outline: 2px solid var(--accent); outline-offset: 2px`. En `main.tsx` importar `@fontsource/ibm-plex-sans/{400,500,600}.css`, `@fontsource/ibm-plex-mono/{400,500}.css`, `tokens.css` y `global.css`. Las fuentes van locales: Custos no debe llamar a Google Fonts.
- [ ] **Step 7: Ejecutar** `pnpm --dir web install && pnpm --dir web test && pnpm --dir web build`. Esperado: tests en PASS y `web/dist` generado sin errores de tipos.
- [ ] **Step 8: Commit.** `git add web .gitignore && git commit -m "feat(web): andamiaje Vite, tokens de diseño y formato en español"`. Incluye `pnpm-lock.yaml`.

### Task 9: Estructura de la app y barra lateral

**Files:**
- Create: `web/src/App.tsx`, `web/src/components/Layout.tsx`, `web/src/components/Layout.module.css`, `web/src/components/Sidebar.tsx`, `web/src/components/Sidebar.module.css`, `web/src/components/icons.tsx`, `web/src/pages/Placeholder.tsx`, `web/src/api/client.ts`, `web/src/api/host.ts`, `web/src/components/Sidebar.test.tsx`
- Modify: `web/src/main.tsx`

**Interfaces:**
- Consumes: `formatUptime` (tarea 8), `GET /api/host` (contrato).
- Produces:
  ```ts
  // web/src/api/client.ts
  export class ApiError extends Error { status: number }
  export function api<T>(path: string, init?: { method?: string; body?: unknown }): Promise<T> // JSON, credentials same-origin; lanza ApiError con el "error" del servidor
  // web/src/api/host.ts
  export type HostInfo = { hostname: string; os: string; uptime_seconds: number }
  export function useHost(): UseQueryResult<HostInfo>   // clave ["host"], refetch cada 60 s
  ```

La barra lateral replica exactamente la del mockup:
- Contenedor `display:flex; flex-wrap:wrap; min-height:100vh`.
- `nav`: `flex:1 1 240px; max-width:256px; padding:20px 12px; background:var(--bg-sidebar); border-right:1px solid var(--border); display:flex; flex-direction:column; gap:24px`.
- `main`: `flex:999 1 560px; min-width:0; padding:32px; display:flex; flex-direction:column; gap:32px`.
- **Marca:** 32 px de alto, `padding:0 8px`, icono de 18 px con trazo 1.75 en `--text` y texto "Custos" de 17 px, peso 500.
- **Bloque Host:** etiqueta "Host" de 12 px en `--text-muted`; fila con punto de 6 px (`--up`) y el hostname en mono de 13 px; debajo, en mono de 12 px y `--text-muted`, `[os, "arriba " + formatUptime(...)]` unidos con ` · `, omitiendo los datos desconocidos.
- **Enlaces:** alto 40, `padding:0 8px`, radio 8, gap 10, texto de 14 px en `--text-2`, icono de 18 px (24×24, sin relleno, trazo 1.5, extremos y uniones redondos) con trazo `--text-muted`. Activo: fondo `--bg-raised`, `box-shadow: inset 0 1px 0 rgba(255,255,255,0.06)`, texto `--text` con peso 500 e icono con trazo `--text-2`.
- **Tarjeta "Sin heartbeat externo":** al fondo (`margin-top:auto`), `padding:12px`, radio 12, fondo `--bg-card`, borde `--border`, gap 8. Punto de 6 px en `--warn`, título de 13 px con peso 500, texto de 13 px con interlineado 20 px en `--text-2` ("Si este servidor se apaga, Custos no puede avisarte") y enlace "Configurar" a `/alertas`. En este hito es fija; el hito 5 la oculta cuando haya heartbeat.

| Enlace (ruta) | Iconos (SVG, viewBox 24×24) |
|---|---|
| Resumen (`/`) | 4 `rect` de 7×7 y `rx=1` en (3,3), (14,3), (3,14), (14,14) |
| Monitores (`/monitores`) | `M3 12h4l3-8 4 16 3-8h4` |
| Métricas (`/metricas`) | `rect x=5 y=5 w=14 h=14 rx=2` y `M9 1v4M15 1v4M9 19v4M15 19v4M1 9h4M1 15h4M19 9h4M19 15h4` |
| Logs (`/logs`) | `M4 17l6-5-6-5` y `M12 19h8` |
| Alertas (`/alertas`) | `M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9` y `M10.3 21a1.94 1.94 0 0 0 3.4 0` |
| Página de estado (`/estado`) | `circle cx=12 cy=12 r=9`, `M3 12h18` y `M12 3a14 14 0 0 1 0 18a14 14 0 0 1 0-18` |
| Marca | `M2 12h5l2.5-6 5 12 2.5-6h5` |

La insignia "1 caído" del enlace Monitores llega en el hito 2 y aquí no se dibuja.

- [ ] **Step 1: Escribir `Sidebar.test.tsx`** (Testing Library, `MemoryRouter`, `QueryClientProvider`, `fetch` simulado con `vi.stubGlobal`).
  - `renders six nav links in order`: `Resumen`, `Monitores`, `Métricas`, `Logs`, `Alertas`, `Página de estado`, dentro de `nav` con `aria-label="Navegación principal"`.
  - `marks the current route with aria-current`: con `initialEntries={['/logs']}`, solo `Logs` tiene `aria-current="page"`.
  - `shows host info from the API`: con `{hostname:"home-server", os:"Debian 12", uptime_seconds:1987200}` aparece `home-server` y `` Debian 12 · arriba 23 d `` (con NBSP).
  - `omits unknown host data`: con `os:""` y `uptime_seconds:0` no aparece `arriba` ni un ` · ` suelto.
  - `heartbeat card links to alerts`: el enlace `Configurar` apunta a `/alertas`.
- [ ] **Step 2: Ejecutar** `pnpm --dir web vitest run src/components/Sidebar.test.tsx`. Esperado: FAIL.
- [ ] **Step 3: Implementar `client.ts` y `host.ts`.** El cliente usa `fetch` con `credentials: 'same-origin'`, serializa el cuerpo a JSON y, si la respuesta no es 2xx, lanza `ApiError` con el `error` del cuerpo (o `"No se pudo conectar con Custos"` si no hay cuerpo JSON).
- [ ] **Step 4: Implementar `icons.tsx`, `Sidebar`, `Layout` y `Placeholder`.**
  - Las rutas viven en `App.tsx` con React Router: `Layout` con `<Outlet />`.
  - `Placeholder` recibe un título y muestra un `h1` de 28 px con peso 600 más el texto "Esta sección llega en un próximo hito".
  - `main.tsx` monta `QueryClientProvider` y `BrowserRouter`.
- [ ] **Step 5: Ejecutar** `pnpm --dir web test && pnpm --dir web build`. Esperado: PASS, sin errores de tipos.
- [ ] **Step 6: Commit.** `git add web && git commit -m "feat(web): layout, barra lateral y rutas del mockup"`.

### Task 10: Pantallas de setup y login

**Files:**
- Create: `web/src/auth/useAuthState.ts`, `web/src/auth/AuthGate.tsx`, `web/src/auth/AuthCard.tsx`, `web/src/auth/AuthCard.module.css`, `web/src/auth/LoginPage.tsx`, `web/src/auth/SetupPage.tsx`, `web/src/auth/auth.test.tsx`
- Modify: `web/src/App.tsx` (envolver el `Layout` en `AuthGate`), `web/src/components/Sidebar.tsx` (botón "Cerrar sesión" al pie)

**Interfaces:**
- Consumes: `api`, `ApiError` (tarea 9); contrato de `/api/auth/*`.
- Produces:
  ```ts
  export type AuthState = { setup_required: boolean; authenticated: boolean; username?: string }
  export function useAuthState(): UseQueryResult<AuthState>   // clave ["auth"]
  export function AuthGate(props: { children: React.ReactNode }): JSX.Element
  ```

Diseño (el mockup no tiene estas pantallas, así que son decisiones propias): una tarjeta centrada de 360 px (`--bg-card`, borde `--border`, radio 12, padding 24) sobre `--bg-page`. Marca arriba. Campos de 40 px de alto con radio 8, fondo `--bg-raised` y foco con el anillo de 2 px. Botón primario de 40 px con fondo `--accent` y texto `#141415`. Errores en `--down-log`.

Textos:
- Login: título "Inicia sesión", campos "Usuario" y "Contraseña", botón "Entrar".
- Setup: título "Crea tu cuenta de administrador", texto "Custos tiene una sola cuenta. La usarás para entrar al panel.", campos "Usuario", "Contraseña" y "Repite la contraseña", botón "Crear cuenta".
- Mensajes: contraseñas distintas → "Las contraseñas no coinciden" (sin llamar al servidor); `429` → el mensaje del servidor; fallo de red → "No se pudo conectar con Custos".

- [ ] **Step 1: Escribir `auth.test.tsx`** (con `fetch` simulado).
  - `AuthGate shows setup when setup_required`.
  - `AuthGate shows login when not authenticated`.
  - `AuthGate renders children when authenticated`.
  - `login submits JSON to /api/auth/login`: `{username:"admin", password:"…"}` con método `POST`.
  - `login shows the server error on 401`: aparece "Usuario o contraseña incorrectos".
  - `login shows the rate limit message on 429`.
  - `setup blocks mismatched passwords`: no se hace ningún `fetch` y aparece "Las contraseñas no coinciden".
  - `setup shows the server validation error on 400`.
  - `logout calls POST /api/auth/logout and returns to login`.
  - `submit button is disabled while the request is in flight`.
- [ ] **Step 2: Ejecutar** `pnpm --dir web vitest run src/auth`. Esperado: FAIL.
- [ ] **Step 3: Implementar `useAuthState`, `AuthGate`, `AuthCard`, `LoginPage` y `SetupPage`.** Al terminar login o setup con éxito se invalida la clave `["auth"]`, y `AuthGate` pasa a mostrar la app. En logout se llama al endpoint y se invalida `["auth"]`. Cada campo tiene su `<label>` y `autocomplete` (`username`, `current-password`, `new-password`).
- [ ] **Step 4: Añadir el botón "Cerrar sesión"** al pie de la barra lateral: texto de 13 px en `--text-muted`, sin fondo, debajo de la tarjeta de heartbeat.
- [ ] **Step 5: Ejecutar** `pnpm --dir web test && pnpm --dir web build`. Esperado: PASS.
- [ ] **Step 6: Commit.** `git add web && git commit -m "feat(web): configuración inicial, login y logout"`.

### Task 11: Makefile, Docker, compose y verificación de punta a punta

**Files:**
- Create: `Makefile`, `Dockerfile`, `.dockerignore`, `compose.yaml`
- Modify: `CLAUDE.md` (sección Commands y estado del proyecto)

- [ ] **Step 1: Escribir el `Makefile`** (compatible con GNU Make 3.81).
  - `web-build`: `pnpm --dir web install --frozen-lockfile`, `pnpm --dir web build`, vaciar `internal/webui/dist/*` con un glob (así no se borra `.gitkeep`) y `cp -R web/dist/. internal/webui/dist/`.
  - `build`: `web-build` y `go build -trimpath -ldflags="-s -w" -o bin/custos ./cmd/custos`.
  - `dev`: `$(MAKE) -j2 dev-api dev-web`. `dev-api` es `CUSTOS_DATA_DIR=./data go run ./cmd/custos` y `dev-web` es `pnpm --dir web dev`.
  - `test`: `go test ./... -race` y `pnpm --dir web test`.
  - `lint`: `go vet ./...` y `pnpm --dir web exec tsc --noEmit`.
  - `docker`: `docker build -t custos:dev .`.
- [ ] **Step 2: Escribir el `Dockerfile`** multi-stage.
  - Etapa `web`: `--platform=$BUILDPLATFORM node:22-alpine`, `corepack enable`, `pnpm install --frozen-lockfile` y `pnpm build`.
  - Etapa `build`: `--platform=$BUILDPLATFORM golang:1.27-alpine` (verificar que el tag exista); descargar módulos primero y copiar el resultado de `web` a `internal/webui/dist`. Compilar con `CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w"`. Crear `/data-skel`.
  - Etapa final: `gcr.io/distroless/static:nonroot` (trae certificados CA y zona horaria). `COPY --from=build --chown=65532:65532 /data-skel /data` para que un volumen con nombre herede el dueño del usuario sin privilegios. `ENV CUSTOS_DATA_DIR=/data HOST_ROOT=/host/root HOST_PROC=/host/proc`, `VOLUME /data`, `EXPOSE 8420` y `ENTRYPOINT ["/custos"]`.
  - `.dockerignore`: `.git`, `node_modules`, `web/dist`, `bin`, `data`, `inspiracion`, `docs`.
- [ ] **Step 3: Escribir `compose.yaml`.** Servicio `custos` con `network_mode: host`, `restart: unless-stopped`, volumen `custos-data:/data`, y montajes de solo lectura `/proc:/host/proc:ro` y `/:/host/root:ro`. No se monta `docker.sock` ni `/sys` todavía: llegan con los hitos 2 y 3, y el socket necesitará `group_add`.
- [ ] **Step 4: Verificar el binario local.** `make lint && make test && make build`, luego `CUSTOS_DATA_DIR=./data ./bin/custos` y abrir `http://localhost:8420`. Esperado:
  - Se ve la pantalla "Crea tu cuenta de administrador".
  - Al crear la cuenta se entra al panel con la barra lateral del mockup, con tu `hostname` real en el bloque Host.
  - "Cerrar sesión" lleva al login, y entrar con las mismas credenciales funciona.
  - Tras 6 intentos fallidos aparece el mensaje de demasiados intentos.
  - `curl -si localhost:8420/api/nada` da 404 en JSON.
  - `ls -ld data` muestra `drwx------`.
- [ ] **Step 5: Verificar el modo desarrollo.** `make dev` y abrir `http://localhost:5173`. Los `POST` a `/api/auth/*` no deben dar 403.
- [ ] **Step 6: Verificar Docker.** `make docker && docker image ls custos:dev` (esperado: menos de 40 MB). Luego `docker run --rm -d --name custos-t -p 8420:8420 -v custos-t-data:/data custos:dev`, comprobar `curl -s localhost:8420/api/auth/state` y `docker stats --no-stream custos-t` (RSS bien por debajo de 50 MB), y limpiar con `docker rm -f custos-t && docker volume rm custos-t-data`. Después `docker compose up -d` en un servidor Linux (no en macOS) y comprobar que el bloque Host muestra el nombre y el uptime reales del servidor.
- [ ] **Step 7: Actualizar `CLAUDE.md`.** Quitar el aviso "None of these exist yet", dejar solo los comandos que se comprobaron en los pasos 4 a 6 y cambiar el estado del proyecto a "hito 1 completo".
- [ ] **Step 8: Commit.** `git add -A && git commit -m "feat: Makefile, Dockerfile y compose; verificación del hito 1"`.

---

## Decisiones de este plan (para que las revises)

1. **Módulo `custos`** en `go.mod`. Cambiarlo a la ruta real del repositorio en GitHub es un `find`/`sed` que se hace en el hito 7.
2. **Puerto 8420** por defecto. El puerto público de la página de estado se añade en el hito 6, no antes.
3. **argon2id con los mínimos de OWASP** (19 MiB) para no romper el presupuesto de 50 MB de RSS en la Pi.
4. **`SetMaxOpenConns(1)`** en SQLite por ahora; se revisa en el hito 3.
5. **Fuentes locales** (`@fontsource`) en vez de Google Fonts, que usa el mockup. Es un panel de homelab y no debe llamar a servicios externos.
6. **Rutas del panel:** `/`, `/monitores`, `/metricas`, `/logs`, `/alertas` y `/estado`.
7. **Espacio de no separación (U+00A0)** antes de las unidades, para que `99,41 %` no se parta en dos líneas.
8. **Riesgo aceptado:** hasta que se cree el administrador, quien llegue primero al puerto puede crearlo. Se mitiga con `CUSTOS_ADMIN_PASSWORD`, que crea el usuario `admin` al arrancar, y con que el panel es para LAN o VPN. Conviene dejarlo escrito en el README del hito 7.
