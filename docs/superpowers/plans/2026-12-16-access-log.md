# Access log: visor de logs por campo y origen (módulo logs)

## Context
Hoy la pantalla Logs solo sigue contenedores Docker en vivo (regex, nivel, JSON legible). Se pide un visor
"Access log" que también lea **servicios** (unidades systemd vía journald) y **host** (archivos de log), que
muestre cada línea como **JSON o texto plano** y que filtre **por campo** (`status=500`) y **por origen**.
Decisiones con el usuario: cualquier log con campos (JSON y logfmt se parten en campos), servicio = journald,
host = archivos, solo en vivo (nada a disco, como Logs), pestaña dentro de Logs.

## Backend

### `internal/logs` (nada nuevo en go.mod)
- `file.go`: `TailFile(ctx, path string, tail int, emit func(Line)) error`. Lee las últimas `tail` líneas
  (último bloque de 64 KiB), luego sondea cada `filePoll` (1 s, `var` para tests) y reusa `lineBuffer` para
  partir en líneas. Rotación: si `os.SameFile` falla o el tamaño baja del offset, reabre desde el inicio.
  Líneas sin marca RFC3339 llevan `time.Now()` (para que el orden por hora funcione).
- `journal.go`: `Journal(ctx, root, unit string, tail int, since time.Time, emit) error` ejecuta
  `journalctl --output=json --follow --no-pager --lines=N --unit=U [--root=R si HostRoot != "/"] [--since=@unix]`;
  `readJournal(r, unit, emit)` parsea `MESSAGE` (string o array de bytes), `__REALTIME_TIMESTAMP` (µs),
  `PRIORITY <= 3` → `Stderr`. `Units(ctx, root) ([]string, error)`: `journalctl --field=_SYSTEMD_UNIT`, timeout 5 s,
  ordenado, tope 500. Sin `journalctl` en PATH → `ErrNoJournal` ("journald no disponible").
  shortcut: necesita `journalctl` (modo directo); en Docker/Podman (distroless) sale el aviso. Leer el formato
  binario del journal a mano si se pide en contenedor.

### `internal/config`
- `LogFiles []string` desde `CUSTOS_LOG_FILES` (globs separados por coma), por defecto `/var/log/*.log`.
  Se resuelven bajo `HostRoot` (ya montado en `/host/root` en Docker/Podman).

### `internal/api`
- `Deps`: `HostRoot string`, `LogFiles []string` (cableado en `cmd/custos/run.go`).
- `logs_handlers.go`: generalizar sin romper el contrato actual.
  - `GET /api/logs/stream?c=…&u=…&f=…` (c contenedor, u unidad, f archivo; total 1–64, mismo código
    `too_many_containers`). Validación en la frontera: unidad con regex `^[A-Za-z0-9@._:\\-]+$` sin `-` inicial
    (código nuevo `invalid_unit_name`), archivo solo si está en el resultado actual de los globs
    (código nuevo `log_file_not_allowed`); nunca una ruta libre del cliente.
  - `followLogs` recibe un `read func(ctx, *time.Time, send) error` en vez del nombre; `readLogs` (Docker) queda
    igual, se añaden `readUnit` y `readFile` (archivo con `tail=0` si hay `Last-Event-ID`, para no duplicar).
  - El evento suma `"k":"c"|"u"|"f"` (también en `aviso`); `c` sigue siendo el nombre.
  - `GET /api/logs/sources` → `{units: [...], files: [...], journal_error?: string}` (rutas de archivo relativas al
    host, sin el prefijo `HostRoot`). Los contenedores siguen saliendo de `useContainerMetrics`.
- `errors.invalid_unit_name` y `errors.log_file_not_allowed` en `es.ts`/`en.ts` (lo exige `codes_test.go`).

## Frontend
- `web/src/api/logs.ts`: `useLogStream(ids)` con ids `"c:nombre" | "u:unidad" | "f:/ruta"` (la letra es el
  parámetro de la query). `LogLine` gana `src` (id); `warnings` por id. `useLogSources()` con TanStack Query.
- `web/src/lib/logFields.ts` (+ test):
  - `parseFields(msg)`: JSON → objeto aplanado con rutas `a.b`; logfmt solo si **todos** los tokens son `k=v`
    (con comillas); si no, `null` (texto plano).
  - `parseFilter(text)`: términos separados por espacio, AND: `k=v` (igual, sin mayúsculas), `k!=v`, `k~regex`,
    palabra suelta = contiene en el texto. `null` si un regex no compila.
- `LogsPage.tsx`: pestañas "En vivo" / "Access log" (`role="tablist"`). La pestaña En vivo pasa a usar ids `c:…`
  (cambio mínimo: `on.has(l.src)`). El botón En vivo/Pausado queda solo en esa pestaña.
- `AccessLogView.tsx` (nuevo, mismo CSS de `LogsPage.module.css` + pocas clases): columna de orígenes agrupada
  (Contenedores / Servicios / Host) con los mismos checkboxes, ninguno marcado al entrar (puede haber cientos de
  unidades), aviso de `journal_error`; toolbar con filtro de origen (Todos / Contenedores / Servicios / Host),
  filtro por campo con `<datalist>` de claves vistas, formato JSON | Texto, contador; filas: hora, origen, nivel
  (`detectLevel` existente) y mensaje como JSON (`JSON.stringify(fields, null, 2)`) o texto crudo.
- Claves i18n nuevas en `es.ts` y `en.ts`.

## Docs
- Copiar este plan a `docs/superpowers/plans/2026-12-16-access-log.md`.
- README: `CUSTOS_LOG_FILES` y el límite de journald en contenedor. CLAUDE.md: estado y env var.

## Saltado (a propósito)
Historial/almacenamiento, configurar archivos desde la UI, OR/paréntesis en el filtro, pausa en la pestaña nueva,
journald dentro del contenedor.

## Verificación
- `go test ./internal/logs ./internal/api ./internal/config -race`: tail + append + truncado/rotación de archivo;
  parseo de journal con JSON de ejemplo (MESSAGE string y array); stream de archivo con `HostRoot` temporal;
  400 para archivo fuera de la lista y unidad inválida; `/api/logs/sources`.
- `pnpm --dir web exec vitest run src/lib/logFields.test.ts src/pages/logs`: parser/filtro y que LogsPage sigue
  pasando con ids `c:`.
- `make lint` y `make test`.
- Manual: `CUSTOS_LOG_FILES=/tmp/x.log make dev`, `echo '{"status":500,"path":"/a"}' >> /tmp/x.log`, abrir la
  pestaña Access log, marcar el archivo, filtrar `status=500`, alternar JSON/Texto; marcar una unidad systemd.
