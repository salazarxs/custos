# Custos — Hito 2: Monitores

## Context

El hito 1 dejó el esqueleto (binario Go + SPA embebida, login, SQLite). La pantalla "Monitores" es un placeholder. Este hito implementa la feature de monitores según el spec (`docs/superpowers/specs/2026-12-09-custos-stack-design.md`, hito 2) y los boards `Monitores` y `MonitorNuevo` del mockup: checkers HTTP/HTTPS, TCP, ping, DNS y contenedor Docker, un scheduler, persistencia de resultados, "Probar ahora" con desglose de tiempos, y las pantallas Monitores y Nuevo/Editar monitor.

**Decisiones del usuario (2026-12-15):**
- Alcance: backend + pantallas Monitores y Nuevo/Editar. **El Resumen queda fuera** (cuando se haga, las tarjetas de métricas/logs irán como placeholders visibles).
- Docker: **cliente propio mínimo** (HTTP sobre el socket Unix con `net/http`), no el SDK moby. Se anota el cambio en el spec.

**Decisiones mías (revisables):**
- DNS con la librería estándar (`net.Resolver` con `PreferGo` y `Dial` apuntando al servidor elegido), no `miekg/dns`. Ping con `github.com/prometheus-community/pro-bing` (única dependencia nueva de Go). Gráfico con `uplot` (lo fija el spec).
- "Lento" por defecto: respuesta > 500 ms (el mockup usa "Respuesta sobre 500 ms"). Campo `slow_ms` en la API, no editable en la UI por ahora.
- Reintentos = fallos seguidos para pasar a caído (spec: "falla 3 chequeos seguidos"). Antes de eso el estado es `pending`. El texto del formulario se calcula con honestidad: una caída se detecta entre `(reintentos−1)·intervalo` y `reintentos·intervalo`.
- Canales ("Avisar a") y Mantenimiento son del hito 5: se muestran deshabilitados con "Llega con las alertas". Se deja un hook `OnTransition` para conectar alertas después.

Primer paso al ejecutar: copiar este plan a `docs/superpowers/plans/2026-12-15-hito-2-monitores.md` (convención del repo).

## Modelo y estados

- Estados persistidos por chequeo: `up`, `slow`, `down`. Estado del monitor: `up`, `slow`, `pending`, `down`, `paused`. "Con aviso" en la UI = `slow` o certificado por vencer (`cert_warn`).
- Uptime: `pending` y `slow` cuentan como arriba. Sin datos → `null` (la UI muestra "—", nunca "100 %").
- Eventos solo en transiciones: caído, arriba tras X, lento, normal tras X, certificado por vencer. Se guardan con texto en español ("Caído · HTTP 502 Bad Gateway", "Arriba tras 2 min").

## Backend

### Migración `internal/store/migrations/0002_monitors.sql`
- `monitors`: `id, name, kind (http|tcp|ping|dns|docker), target, settings TEXT (JSON: method, accepted_codes, keyword, follow_redirects, ignore_tls, cert_warn_days, dns_server, record_type, expected), interval_s, timeout_s, retries, slow_ms, paused, created_at, updated_at` + estado de ejecución: `status, fail_streak, status_since, last_check_at, last_latency_ms, last_message, cert_expires_at`. Así un reinicio conserva la racha y no repite eventos.
- `checks`: `monitor_id (FK ON DELETE CASCADE), ts, status, latency_ms, message`; índice `(monitor_id, ts)`. Crudos 7 días.
- `monitor_daily`: `monitor_id, day, total, up, latency_sum, latency_n` (PK `monitor_id, day`), upsert en cada chequeo. 1 año. Alimenta el uptime 30 d y luego las barras de 90 días del hito 6.
- `monitor_events`: `id, monitor_id, ts, kind, message`. 1 año.

### `internal/store/monitors.go`
CRUD (`CreateMonitor`, `UpdateMonitor`, `DeleteMonitor`, `SetPaused`, `Monitor`, `Monitors`), `RecordCheck(ctx, CheckRecord, *Event)` en una transacción (check + daily + estado + evento opcional), `RecentStatuses(ids, n)` para las barras, `Stats(id, now)` (promedio 24 h, uptime 24 h desde `checks`, uptime 30 d desde `monitor_daily`), `LatencySeries(id, from, bucket)` (96 puntos de 15 min, marcando buckets con caídas), `Events(id, limit)`, `PurgeMonitorData(now)`. Sigue el estilo de `users.go` (SQL a mano, `ErrNotFound`).

### `internal/monitor/` (paquete nuevo)
- `types.go`: `Kind`, `Settings`, `Config`, `Result{Status, Latency, Message, Phases []Phase{Label, Start, Duration}, Raw string, CertExpires *time.Time, Meta string}`.
- `validate.go`: normaliza y valida con mensajes en español (URL http/https con host; `host:puerto` para TCP; host para ping; nombre + servidor opcional `host[:53]` para DNS; nombre o ID de contenedor). Intervalo 20 s–24 h, timeout 1–60 s y menor que el intervalo, reintentos 1–10, códigos tipo `200–299, 301` (acepta `-` y `–`).
- Checkers (interfaz `Checker{Check(ctx, Config) Result}`, cada uno respeta `timeout` con `context.WithTimeout`):
  - `http.go`: `httptrace` para DNS/Conexión/TLS/Respuesta; transporte por chequeo con `DisableKeepAlives`; redirecciones opcionales; `InsecureSkipVerify` opcional; cuerpo leído hasta 1 MiB para la palabra clave; `Raw` = línea de estado + encabezados + 2 KiB del cuerpo saneados a UTF‑8; `CertExpires` del primer certificado; `User-Agent: Custos`.
  - `tcp.go`: resolución + `net.Dialer` (fases DNS y Conexión).
  - `ping.go`: pro-bing, 4 paquetes, primero sin privilegios (UDP ICMP) y si da permiso denegado con privilegios; si ambos fallan, `down` con "Sin permiso para enviar ping (…)". Fases = cada paquete.
  - `dns.go`: `net.Resolver` contra el servidor elegido (vacío = el del sistema); A/AAAA/CNAME/TXT; compara con la respuesta esperada si existe.
  - `docker.go` + `internal/docker/client.go`: cliente mínimo (`http.Transport` con `DialContext` al socket). `Inspect(name)` → `State.Status`, `Health.Status`, `RestartCount`, `StartedAt`; `List()` para sugerir nombres. Caído si no `running` o `unhealthy`. 404 → "El contenedor X no existe"; sin socket/permiso → mensaje claro.
- `evaluate.go`: función pura `Next(prev State, r Result, cfg) (State, *Event)` con la racha, `pending`, `slow`, aviso de certificado y textos de eventos. Es lo más testeado.
- `scheduler.go`: `Scheduler{Start(ctx), Upsert(Config), Remove(id), Test(ctx, Config) Result, OnTransition func(Event)}`. Una goroutine por monitor con desfase inicial aleatorio (< intervalo) para repartir carga; `Upsert` cancela y relanza; `Remove` cancela y espera antes de que el store borre (no escribe resultados de un monitor borrado). Arranca cargando los monitores no pausados del store.

### API (`internal/api/monitor_handlers.go`, todas con `requireAuth`)
| Método y ruta | Respuesta |
|---|---|
| `GET /api/monitors` | lista: config pública, estado, latencia, `bars` (últimos 20 estados), `cert_days` |
| `POST /api/monitors` | `201` monitor · `400 {"error"}` validación |
| `GET /api/monitors/{id}` | monitor + `stats {avg_24h_ms, uptime_24h, uptime_30d, cert_days}` |
| `PUT /api/monitors/{id}` · `DELETE /api/monitors/{id}` | `200` · `204` |
| `POST /api/monitors/{id}/pause` · `/resume` | `200` monitor |
| `GET /api/monitors/{id}/latency` | 96 puntos `{t, ms|null, down:bool}` de las últimas 24 h |
| `GET /api/monitors/{id}/events?limit=20` | eventos |
| `POST /api/monitors/test` (config sin guardar) · `POST /api/monitors/{id}/test` | `Result` con fases y `raw`; no se guarda |
| `GET /api/docker/containers` | nombres; `[]` si no hay socket |
Reusar `writeJSON`, `writeError`, `serverError` (`internal/api/router.go`) y el decodificado con `MaxBytesError` de `auth_handlers.go` (extraer un `decodeJSON` genérico). Añadir `Monitors`/`Scheduler`/`Docker` a `api.Deps`.

### Arranque (`cmd/custos/run.go`, `internal/config/config.go`)
- `config`: `DockerHost` desde `DOCKER_HOST` (solo `unix://`, por defecto `unix:///var/run/docker.sock`).
- `run`: crear scheduler y arrancarlo bajo el mismo `wg`/`cancel` que la purga, para que termine antes de `st.Close()`. Generalizar `purgeExpiredSessions` a una tarea horaria que también llama `PurgeMonitorData`.
- `compose.yaml`: `group_add` con el GID del grupo docker (variable documentada), porque la imagen corre como 65532. Nota en README sobre ping (`net.ipv4.ping_group_range`) y el socket.

## Frontend (`web/`)

- `pnpm add uplot`.
- `src/api/monitors.ts`: tipos + hooks TanStack Query (`useMonitors` con `refetchInterval: 10_000`, `useMonitor`, `useLatency`, `useEvents`, mutaciones create/update/delete/pause/resume/test que invalidan `['monitors']`).
- `src/lib/format.ts`: `formatMs` ("38 ms", "1,2 s"), `formatRelative` ("hace 6 min", "ayer 22:14"), `formatDuration` ("2 min", "3 h"), `formatDays` ("64 d"). Con tests.
- Rutas en `App.tsx`: `monitores`, `monitores/:id`, `monitores/nuevo`, `monitores/:id/editar`.
- `src/pages/monitores/MonitorsPage.tsx` (+ `.module.css`): encabezado ("N sondas · …"), búsqueda, filtros Todos/Caídos/Con aviso/Pausados con contadores, lista con barras de 20 chequeos, panel de detalle (stats, gráfico, configuración, eventos), botones Probar ahora / Pausar·Reanudar / Editar. Estado vacío "Todavía no hay monitores". Selección por URL.
- `src/pages/monitores/MonitorForm.tsx`: tipo (5 radios), destino según tipo, opciones HTTP/DNS/Docker (datalist de contenedores), frecuencia (selects del mockup), "Avisar a" deshabilitado, Guardar/Cancelar, y en edición "Eliminar" con confirmación en dos pasos dentro de la página (sin `window.confirm`). Errores del servidor visibles junto al formulario.
- `src/pages/monitores/TestPanel.tsx`: resultado, meta, barras del desglose, `<pre>` con la respuesta. Se reusa en el detalle tras "Probar ahora".
- `src/components/LatencyChart.tsx`: uPlot en área, tramos caídos marcados en rojo; en tests se mockea el módulo.
- `Sidebar.tsx`: insignia "N caído(s)" en el enlace Monitores desde `useMonitors`.

## Review focus (cada uno con su test)
1. Editar o borrar un monitor mientras su chequeo corre: no queda goroutine vieja ni se escribe un resultado tras borrar (scheduler + FK).
2. Reinicio: conserva racha y estado; no duplica el evento "Caído".
3. Servidor que no termina la respuesta o responde 100 MB: el chequeo respeta el timeout total y lee como máximo 1 MiB.
4. Docker sin socket, sin permiso o contenedor inexistente: monitor caído con mensaje claro, `GET /api/docker/containers` responde `[]`, nunca 500.
5. Ping sin permisos: mensaje claro, no panic.
6. Monitor sin datos: uptime `null`, la UI muestra "—".
7. Apagado: el scheduler termina antes de cerrar la base.

## Archivos a tocar
- Nuevos: `internal/monitor/*`, `internal/docker/client.go`, `internal/store/monitors.go`, `internal/store/migrations/0002_monitors.sql`, `internal/api/monitor_handlers.go`, `web/src/api/monitors.ts`, `web/src/pages/monitores/*`, `web/src/components/LatencyChart.tsx`, y sus tests.
- Modificados: `cmd/custos/run.go`, `internal/config/config.go`, `internal/api/router.go`, `internal/api/auth_handlers.go` (decodeJSON), `web/src/App.tsx`, `web/src/components/Sidebar.tsx`, `web/src/lib/format.ts`, `compose.yaml`, `README.md`, `CLAUDE.md` (estado del hito, `DOCKER_HOST`), spec (cliente Docker propio, DNS con stdlib).

## Verificación
- `make lint` y `make test` en verde. Tests Go: checkers contra `httptest` (incluido TLS para el certificado), `net.Listen` para TCP, un servidor DNS falso con `golang.org/x/net/dns/dnsmessage`, un socket Docker falso (`httptest` sobre listener Unix en `t.TempDir()`), ping a `127.0.0.1` con `t.Skip` si no hay permiso; `evaluate` en tabla; scheduler con checker falso e intervalos de ms; API con el patrón de `internal/api/api_test.go`. Tests Vitest: formato, lista/filtros, formulario (campos por tipo, validación, envío), panel de prueba.
- Manual con `make dev`: crear un monitor de cada tipo contra servicios locales (p. ej. `python3 -m http.server`, un contenedor `docker run -d --name prueba nginx`), ver barras y eventos, detener el contenedor y comprobar `pending` → `caído` tras los reintentos y "Arriba tras X" al volver, pausar/reanudar, editar, borrar, y "Probar ahora" en formulario y detalle. Revisar con el navegador que la pantalla coincide con el mockup.
- Medir RSS/CPU con ~30 monitores a 60 s frente al presupuesto (< 50 MB, < 2 %).
