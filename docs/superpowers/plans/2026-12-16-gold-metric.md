# Gold Metric: señales doradas desde /metrics (backend + API)

## Context
El perfil developer necesita ver sus apps como servicios, no solo como contenedores: scrapear el `/metrics`
(formato texto Prometheus/OpenMetrics) de cada app y reducirlo a las 4 señales doradas (latencia, tráfico,
errores, saturación), con filtros include/exclude sobre las métricas crudas. Solo backend y API; la pantalla
llega después. Decisiones tomadas con el usuario:
- Señales: detección automática por convención + override por target.
- SQLite guarda solo las 4 señales por target (mismo rollup 10/60/900 s y retención 24 h/7 d/30 d). Las métricas crudas (ya filtradas) solo viven en memoria: último scrape.
- Filtros: listas de regex RE2 sobre el nombre de la métrica, por target. Exclude gana; include vacío = todo. Solo afectan a la vista cruda, no al cálculo de señales.
- Saturación: gauge de la app; si no hay y el target está ligado a un contenedor, cae a max(CPU %, memoria % del límite) del último snapshot del `Sampler`.

## Diseño

### `internal/metrics` (archivos nuevos, sin dependencias nuevas: nada de `prometheus/common/expfmt`)
- `promtext.go`: parser a mano del formato texto. `ParseText(r io.Reader) ([]Series, error)`; `Series{Name, Labels map[string]string, Value float64, Type string}`. Lee `# TYPE`, ignora `# HELP`/timestamps/`# EOF`, acepta `NaN`/`+Inf`. Límites en la frontera de confianza: body ≤ 4 MiB (`io.LimitReader`), ≤ 20 000 series, error si se pasa.
- `signals.go`: `Mapping{Requests, Latency, Saturation string}` (nombres base). `Detect(series) Mapping` rellena lo vacío por convención:
  - Requests: `http_requests_total`, `http_server_requests_seconds_count`, `http_server_request_duration_seconds_count`, o el primer counter `*_requests_total`.
  - Latency: el histograma `*_request_duration_seconds` / `http_server_requests_seconds` (busca `_bucket`).
  - Saturation: `*_in_flight*`, `*_inflight*`, `*_active_requests`.
  - Errores: series de Requests con label `code`|`status`|`status_code` que empiece por `5`. shortcut: matcher de error fijo (5xx), hacerlo configurable si alguien lo pide.
- `Compute(prev, cur, mapping, dt) Signals` → `Signals{RPS, ErrorPct, P95Ms, Saturation *float64}` (nil = sin datos):
  - RPS = Δ suma de counters / dt; ErrorPct = Δ5xx / Δtotal × 100 (nil si Δtotal = 0).
  - P95 = interpolación lineal sobre los Δ de `_bucket` sumados por `le` (como `histogram_quantile`), en ms.
  - Δ negativo = reinicio del contador → esa señal nil en ese tick.
- `scraper.go`: `Scraper` con `Upsert(Target)`, `Remove(id)`, `Latest(id) ScrapeState`, `Run(ctx)`. Un ticker de `Interval` (10 s, igual que el sampler, para que el rollup funcione con la misma `res`); en cada tick scrapea todos los targets en paralelo (máx. 4 a la vez, timeout 5 s, `http.Client` propio), guarda el estado previo por target para los Δ y llama `rec.InsertSignals(ctx, at, map[id]Signals)` en una transacción. `ScrapeState{At, Err string, Mapping, Signals, Raw []Series (filtradas)}`. Avisos de log solo al cambiar de estado (como `Sampler.failing`). Recibe `latest func() Snapshot` para el fallback de contenedor. Saltado: intervalo por target.
- `Target{ID, Name, URL, Include, Exclude []string, Mapping, Container string}` + `Validate()` con `coded.New` (nombre 1–64, URL http/https, regex que compilen, ≤ 32 patrones por lista, nombres de métrica válidos).

### `internal/store`
- `migrations/0006_signals.sql`: `scrape_targets` (id, name UNIQUE, url, include/exclude JSON, requests_metric, latency_metric, saturation_metric, container, created_at) y `signal_metrics` (target_id → `scrape_targets` ON DELETE CASCADE, res, ts, rps, error_pct, p95_ms, saturation, todos REAL NULL; PK (target_id, res, ts) WITHOUT ROWID).
- `signals.go`: `Targets`, `Target`, `CreateTarget`, `UpdateTarget`, `DeleteTarget`, `InsertSignals`, `SignalSeries(id, Range, now)` (reusa `Range.resolution()`).
- Añadir `signal_metrics` a `RollupMetrics` (AVG por bloque, mismo patrón de reanudación) y a `PurgeMetrics`. El `Sampler` ya llama al rollup cada minuto: nada más que cablear.

### `internal/api`
- Nuevo `signals_handlers.go` + interfaces `SignalStore` y `SignalScraper` en `Deps`; rutas en `metricsRoutes` solo si no son nil (patrón de `router.go`):
  - `GET /api/metrics/targets` — lista con config + último estado (señales, mapping efectivo, `last_error`, `at`).
  - `POST /api/metrics/targets`, `PUT /api/metrics/targets/{id}`, `DELETE /api/metrics/targets/{id}` — CRUD; tras guardar llama `Upsert`/`Remove` (como `saveBreaker` → `SetBreaker`).
  - `GET /api/metrics/targets/{id}?range=1h|24h|7d|30d` — config + series `{step_s, t, rps, error_pct, p95_ms, saturation}` (nulls en JSON con `*float64`/`finite`).
  - `GET /api/metrics/targets/{id}/raw` — último scrape filtrado.
  - `POST /api/metrics/targets/test` — scrapea un borrador una vez y devuelve mapping detectado, nº de series y las crudas filtradas (para que el formulario confirme la detección). Reusa `s.tests` para limitar concurrencia.
- Códigos de error nuevos (`invalid_target_url`, `invalid_pattern`, `target_name_taken`, …) con su clave `errors.<code>` en `web/src/i18n/es.ts` y `en.ts` (lo exige `internal/api/codes_test.go`).

### Cableado y docs
- `cmd/custos/run.go`: crear el `Scraper` con `st` y `sampler.Latest`, cargar `st.Targets` al arrancar, `go scraper.Run(ctx)`, pasarlo en `api.Deps`.
- `docs/superpowers/plans/2026-12-16-gold-metric.md` (este plan), y actualizar `CLAUDE.md` y `README.md` (estado de hitos).

## Tests
- `promtext_test.go`: tipos, labels con escapes y comas, NaN/+Inf, límite de series.
- `signals_test.go`: detección por convención y override, RPS, ErrorPct, p95 de un histograma conocido, reinicio de contador → nil, fallback a contenedor.
- `scraper_test.go`: `httptest.Server` que sirve `/metrics` dos veces → señales correctas y filtros aplicados a `Raw`; error de scrape queda en `Err`.
- `store/signals_test.go`: CRUD, cascade al borrar, rollup y purge de `signal_metrics`.
- `api/signals_test.go`: CRUD + validación (códigos), serie por rango, 404.

## Verificación
1. `make test` y `make lint`.
2. `make dev`; levantar una app de prueba con `/metrics` (p. ej. `python -m http.server` sirviendo un archivo de texto Prometheus que se edita a mano, o cualquier exporter local) y con `curl` + cookie de sesión: `POST /api/metrics/targets/test`, crear target, esperar 20–30 s, `GET /api/metrics/targets` y `GET /api/metrics/targets/{id}?range=1h` muestran rps/error_pct/p95_ms/saturation.
3. Revisar RSS del proceso con un par de targets (presupuesto < 50 MB).

Fuera de alcance: pantalla UI, intervalo por target, auth (bearer/basic) para el endpoint, matcher de errores configurable, guardar series crudas.
