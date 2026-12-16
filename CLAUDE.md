# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project status

Custos is a self-hosted monitoring dashboard for a Linux homelab server. It is used at home and meant to be published as open source.

Milestones 1 (skeleton), 2 (monitors), 3 (metrics) and 4 (live logs) are implemented: Go binary with the embedded React SPA, admin setup and login on SQLite, the sidebar layout, and the Monitores screens (list/detail, new/edit form, "Probar ahora"). Milestone 2 plan: `docs/superpowers/plans/2026-12-15-hito-2-monitores.md`. Milestone 3 plan: `docs/superpowers/plans/2026-12-15-hito-3-metricas.md` (Métricas screen, `internal/metrics`). Milestone 4 plan: `docs/superpowers/plans/2026-12-16-hito-4-logs.md`. The first piece of milestone 5 is done: a global circuit breaker rule (`monitor.Breaker`, table `alert_rules`, edited on the Alertas screen) flags a monitor `degraded` (N failures in a row, or X % of the last M checks) without it being down, with `degraded`/`stable` events. `degraded` is a flag on the state (`State.Degraded`); only the API view turns it into a status. The rest of Alertas is missing. The Resumen and Estado screens are placeholders ("Esta sección llega en un próximo hito"). Monitors have no alert channels yet (`monitor.Scheduler.OnEvent` is the hook for milestone 5); `install.sh` mounts the Docker socket in Docker mode and the Podman socket in Podman mode (unverified on real Linux); direct mode still has no socket access. Plans live in `docs/superpowers/plans/`, one per milestone; the milestone list is in the design doc. The git repository is initialized but has no commits yet (`git commit` was declined during the first run), so the working tree holds all of milestone 1 uncommitted.

The UI is in Spanish and English through `web/src/i18n` (`es.ts` is the source, `en.ts` must have the same keys; no hard-coded UI strings). API errors carry a stable `code` (and `params`) next to the Spanish `error`; each code needs an `errors.<code>` key (`internal/api/codes_test.go`). Check results, monitor events, log warnings and Docker errors produced by the server are still Spanish only.

## Stack (decided 2026-12-09)

The approved design is `docs/superpowers/specs/2026-12-09-custos-stack-design.md`. Read it before planning or building anything. In short:

- **Backend:** Go, a single `custos` process with internal modules (`monitor`, `metrics`, `logs`, `alert`, `store`, `api`). It serves the JSON API, SSE streams and the embedded SPA on one port. SQLite (WAL, `modernc.org/sqlite`, no CGO).
- **Frontend (`web/`):** React + TypeScript + Vite, React Router, TanStack Query, uPlot, CSS Modules with the design tokens below as CSS variables.
- **One server now, several later:** every metrics row carries a `host_id`, and metrics go through a `Collector` interface. Only the local collector exists in the MVP.
- **Public status page:** served from a separate listener that exposes nothing else, so a tunnel never reaches the admin panel. It must never leak IPs, ports or error messages.
- **Resource budget:** under 50 MB RSS and under 2 % of one core on a Raspberry Pi 4 with ~40 containers and ~30 monitors. Per-container metrics come from cgroups v2, not Docker's stats API.
- **Monitors (milestone 2):** `internal/monitor` (checkers, `Evaluate` state machine, `Scheduler`: one goroutine per monitor, `Upsert`/`Remove` wait for the old worker), `internal/docker` (own minimal client over the Unix socket, no moby SDK), DNS via stdlib `net.Resolver`, ping via `pro-bing`. `store` imports `monitor` (not the reverse; the scheduler talks to a `Recorder`). A failed check is `pending` until `retries` fail in a row, then `down`; pending counts as up in uptime. A `down` monitor stays down until `recover_after` successes in a row (those checks count as down in uptime). The gRPC check is `grpc.health.v1.Health/Check` written by hand over `net/http` HTTP/2 (`grpc.go`, no grpc-go). Migrations run with foreign keys off and verify `foreign_key_check` before commit, so a table rebuild (0004) keeps child rows.
- **Metrics (milestone 3):** `internal/metrics`: `Local` collector (reads `HOST_PROC` and `HOST_ROOT/sys` by hand, no gopsutil), `Sampler` (10 s tick, one SQLite transaction per tick, keeps `Latest()` in memory, rolls up every minute). `store` imports `metrics` for the sample types. Tables `host_metrics` / `container_metrics` with a `res` column (10 / 60 / 900 s; kept 24 h / 7 d / 30 d); ranges 1h→10 s, 24h→60 s, 7d and 30d→900 s. Container CPU is % of the whole host. Container cgroup comes from `/proc/<pid>/cgroup`, falling back to well-known `docker-<id>.scope` paths. Container network needs permission to read `/proc/<pid>/net/dev` (NULL/«—» otherwise, and for host-network containers). `main` sets a 32 MiB soft `GOMEMLIMIT` (RSS was ~58 MB without it, ~38 MB with it) unless the env var is set.
- **Logs (milestone 4):** `GET /api/logs/stream?c=a&c=b` (SSE, max 64 containers, one connection for all). `internal/logs` demuxes Docker's stream; `api` follows each container and reattaches after it stops (`since` = last line seen). Nothing is stored; level detection, filters and JSON formatting are in the UI (`web/src/lib/logLevel.ts`). Streams end on `Deps.Done` (shutdown) and when the session stops being valid (checked every 15 s). Verified only against a fake Docker socket, not a real daemon.
- **Access log:** tab inside Logs. `GET /api/logs/stream` also takes `u=` (systemd unit, `logs.Journal` runs `journalctl`, so direct install only; the distroless image has none) and `f=` (host file, `logs.TailFile` polls every 1 s, must be matched by `CUSTOS_LOG_FILES`, default `/var/log/*.log`, resolved under `HOST_ROOT`, no symlinks). `GET /api/logs/sources` lists units and files. JSON/logfmt field parsing and `field=value` filters are in `web/src/lib/logFields.ts`. Nothing is stored. Plan: `docs/superpowers/plans/2026-12-16-access-log.md`.
- **Golden signals (backend and API only, no UI yet):** `metrics.Scraper` reads each target's Prometheus `/metrics` every 10 s (own parser in `promtext.go`), derives latency p95, RPS, error % (5xx) and saturation (`signals.go`: detection by convention, per-target override; saturation falls back to the linked container's CPU/memory %). Only the four signals are stored (`signal_metrics`, same resolutions and retention as host metrics); filtered raw series (include/exclude regex on the name) stay in memory. API under `/api/metrics/targets`. Plan: `docs/superpowers/plans/2026-12-16-gold-metric.md`.
- **Open decision:** license (MIT or AGPL-3.0), to be settled before the first release.

### Commands

Needs Go 1.27, Node 22 and pnpm 11. The Makefile works with GNU Make 3.81 (the macOS one), so no Make 4 syntax.

- Dev: `make dev` runs the API on `:8420` (data in `./data`, gitignored) and Vite on `:5173`, which proxies `/api`. Open `http://localhost:5173`.
- Build: `make build` compiles the SPA, copies it into `internal/webui/dist` (embedded; only `.gitkeep` is tracked) and builds `bin/custos`. Without a build, `/` answers 503 with a notice.
- All tests: `make test` (`go test ./... -race` and `pnpm --dir web test`)
- One Go test: `go test ./internal/auth -run TestLogoutInvalidatesSession -v`
- One frontend file: `pnpm --dir web exec vitest run src/auth/auth.test.tsx`
- Lint and types: `make lint` (`go vet ./...` and `tsc --noEmit`)
- Docker: `make docker` and `compose.yaml` are written but **not verified yet** (the Docker daemon was off). `docker compose` is Linux-only because of `network_mode: host`.

Installer: `./install.sh` asks for Docker, Podman (Quadlet, needs Podman >= 4.4) or direct (systemd service, root), plus port and admin password. `./update.sh` (`git pull --ff-only` + `install.sh --update`, which detects the mode itself and never asks) updates an existing install. Flags: `--update`, `--mode`, `--port`, `--admin-password-file`, `--yes`, `--dry-run`, `--uninstall [--purge]`, `--release-url`, `--image`. Inside the repo it builds locally; elsewhere it needs `--release-url` or `--image` (no published releases exist yet, no default URL). `scripts/test-install.sh` (`make test-install`) runs it against fake commands in a temp dir, so it is Linux-only code tested on macOS with bash 3.2: the real installs on Linux (all three modes, SELinux, rootless Podman, reboot) are **not verified yet**. The generated admin password is shown once and the `CUSTOS_ADMIN_PASSWORD` line is removed from the env file after the first successful start.

An open panel reloads itself after an update (`web/src/lib/useReloadOnUpdate.ts`: polls `/` and compares the hashed entry script).

First start: with no admin the UI shows the setup screen. `CUSTOS_ADMIN_PASSWORD` creates the user `admin` instead (ignored once any user exists). Other env vars: `DOCKER_HOST` (`unix://` only, default `/var/run/docker.sock`), `CUSTOS_PORT` (8420), `CUSTOS_DATA_DIR`, `CUSTOS_TRUST_PROXY` (`1` or `true`), `CUSTOS_LOG_FILES` (comma-separated globs), `HOST_ROOT`, `HOST_PROC`. `CUSTOS_TRUST_PROXY` assumes exactly one trusted proxy in front: the login rate limit keys on the last `X-Forwarded-For` entry (the one the proxy appends), because the first one is client-controlled.

Gotchas:
- Vite's string proxy shorthand (`'/api': 'http://…'`) means `changeOrigin: true`, which changes `Host`. The API rejects POSTs whose `Origin` host differs from `Host`, so `web/vite.config.ts` uses the object form with no `changeOrigin`.
- `shutdownGrace` in `cmd/custos/run.go` is a `var` only so a test can shorten it. A connection that never sends a byte keeps `Shutdown` waiting for the full grace, so after it runs out the server force-closes and still exits 0.
- Fonts are imported as `@fontsource/.../latin-*.css`: Spanish only needs the latin subset, and every file under `web/dist` ends up inside the binary.

`README.md` is the user-facing page (Spanish, no screenshots yet, license "por definir", clone URL is the placeholder `<url-del-repositorio>`). When the options of `install.sh`, the env vars or the milestone status change, update it.

## What's in the repo

- `inspiracion/stack-monitoreo.md`: the reference stack Custos is modeled on. It has three roles:
  - **Uptime Kuma**: uptime checks and alerts
  - **Beszel**: host and per-container metrics
  - **Dozzle**: live container logs

  It also lists the stack's known gaps (see "Scope" below).
- `inspiracion/custos-ui.html`: the high-fidelity UI mockup. This is the main spec for screens, copy, and visual style.

## Reading the mockup

`custos-ui.html` is a bundle that unpacks itself in the browser. The screens are not readable as plain HTML. Opening it in a browser shows all 7 boards. To inspect it programmatically:

- The outer file has `<script type="__bundler/manifest">`, which is JSON `{uuid: {mime, compressed, data}}` where `data` is base64 and gzip-compressed when `compressed` is true. `__bundler/page_order` gives the board order, and `__bundler/template` holds the board titles.
- Each board is itself a nested bundle in the same format. Its `__bundler/template` holds the screen markup, which uses inline styles, `{{ }}` bindings, and a `class Component extends DCLogic` block with the sample data and chart math.
- The embedded JS (a `dc-runtime` build plus React UMD) belongs to the design tool. Don't use it as a basis for app code.

Boards, in order, with their file names in the mockup's nav:

| Board | Mockup file |
|---|---|
| Resumen | `Main` |
| Monitores | `Monitores` |
| Métricas | `Metricas` |
| Nuevo monitor | `MonitorNuevo` |
| Logs en vivo | `Logs` |
| Alertas y canales | `Alertas` |
| Página de estado | `Estado` |

## Scope implied by the mockup

- **Monitors**: HTTP/HTTPS, TCP, gRPC, ping, DNS, and Docker container state. The container check reads the Docker socket and counts the container as down if it isn't `running` or its healthcheck reports `unhealthy`.
  - Each monitor has an interval, a timeout, a retry count before alerting, accepted status codes or a keyword, and certificate-expiry warnings.
  - The mockup also has a "Probar ahora" (test now) action that shows a timing breakdown.
- **Metrics**:
  - Host: CPU, load, temperature, network, disks.
  - Per container: CPU, memory against its limit, network, restarts.
  - Time ranges: 1 h, 24 h, 7 d, 30 d.
- **Logs**: a live Docker log stream with per-container toggles, regex filtering, level filters, and pretty-printed JSON. Logs are not stored; the UI says so explicitly.
- **Alerts**:
  - Threshold rules (down, cert expiry, CPU, memory, disk).
  - Channels: Telegram and Email.
  - Maintenance windows: checks keep running, but alerts are muted.
  - An **external heartbeat** URL: Custos pings an outside service, which then alerts if the server dies.
- **Public status page**: selected monitors with 90-day uptime bars and incidents. It never shows IPs or ports.
- **Explicitly out of the MVP**: disk SMART health and long-term log history (Loki-style).

## Design language (from the mockup)

- **Dark theme only.** Colors:

  | Role | Color |
  |---|---|
  | Page | `#141415` |
  | Sidebar | `#0E0F10` |
  | Cards | `#19191B` |
  | Raised/active | `#232325` |
  | Hairline borders | `rgba(237,237,237,0.08)` |
  | Primary text | `#EDEDED` |
  | Secondary text | `#A1A1A6` |
  | Muted text | `#85858B` |
  | Accent and links | `#7AB8FF` (hover `#A8D0FF`) |
  | Up | `#4CC38A` (bars `#3E9C6F`) |
  | Down | `#E5484D` (log errors `#F07075`) |
  | Warning | `#D6A24A` |

- **Type:**
  - IBM Plex Sans (400/500/600) for UI text.
  - IBM Plex Mono (400/500) for numbers, hostnames, timestamps, and log lines.
  - `font-variant-numeric: tabular-nums`.
- **Shape:**
  - Radius 8 px for controls and 12 px for cards.
  - 40 px control height.
  - 32 px page padding.
  - 150 ms `cubic-bezier(0.22,1,0.36,1)` color transitions.
  - Focus ring: 2 px solid `#7AB8FF`.
- **Number format:** Spanish style, with a decimal comma and a space before units, e.g. `99,41 %`, `9,4 GB`, `hace 6 min`.
- **Layout:** a fixed left nav (host status, nav links, a persistent "Sin heartbeat externo" warning card) and a fluid main column.
