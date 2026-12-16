# Custos — Hito 3: Métricas

## Context

Los hitos 1 y 2 están hechos y la pantalla "Métricas" todavía es un placeholder. Este hito implementa las métricas del host y de cada contenedor, con los agregados que pide el spec (`docs/superpowers/specs/2026-12-09-custos-stack-design.md`: muestras de 10 s guardadas 24 h, agregados de 1 min guardados 7 d y de 15 min guardados 30 d, `host_id` en cada fila, interfaz `Collector`, cgroups v2 y no la API de stats). También implementa la pantalla Métricas del board `Metricas` del mockup.

**Decisiones del usuario (2026-12-15):**
- `install.sh` monta el socket de Docker (en los modos Docker y Podman), igual que `compose.yaml`.
- El % de CPU de un contenedor es % del host: 100 % equivale a todos los núcleos, en la misma escala que la CPU del host.

**Decisiones mías (revisables):**
- **Sin gopsutil.** Leo `/proc` y `/sys` a mano, como ya hace `internal/hostinfo`. gopsutil no sabe leer cgroups por contenedor y además trae muchas dependencias. El spec se actualiza con este cambio.
- **Sin `HOST_SYS` nuevo.** `/sys` se lee como `HOST_ROOT/sys`: el bind mount `/:/host/root` es recursivo, así que incluye `/sys/fs/cgroup`. En el modo directo `HOST_ROOT` es `/`.
- **El cgroup de un contenedor sale de `HOST_PROC/<pid>/cgroup`** (línea `0::/ruta`), no de una ruta fija `docker-<id>.scope`. Así funciona con systemd o cgroupfs, y también con Podman.
- **La red de un contenedor sale de `HOST_PROC/<pid>/net/dev`**, sumando todas las interfaces menos `lo`. Si el contenedor usa la red del host, su red se muestra como "—", porque si no repetiría la del host.
- **Los discos no se guardan:** se leen al pedirlos (`statfs` de los montajes reales en `HOST_PROC/1/mounts`, sin repetir dispositivos). El MVP no necesita su historial.
- **Qué rango sale de qué tabla:** 1 h usa las muestras crudas (360 puntos), 24 h los agregados de 1 min (1440) y 7 d y 30 d los de 15 min (672 y 2880).
- **Fuera de este hito:** las líneas de umbral del mockup ("aviso 85 % sostenido 5 min", "aviso 90 %") y la heurística de "posible fuga" llegan con las reglas del hito 5. Las notas del historial de un contenedor se limitan a: reinicios recientes, "sin límite de memoria configurado" o "estable".

Primer paso al ejecutar: copiar este plan a `docs/superpowers/plans/2026-12-15-hito-3-metricas.md`, siguiendo la convención del repo.

## Backend

### `internal/docker/client.go` (ampliar)
- `List` también devuelve `ID`, `Image` y `State`. Se agrega un tipo `Summary` y `listContainers` del API sigue devolviendo solo los nombres.
- `Inspect` también devuelve `ID`, `Pid` y `NetworkMode` (`HostConfig.NetworkMode`).

### `internal/metrics/` (paquete nuevo)
- `types.go`:
  - `HostSample{CPU, MemUsed, MemTotal, Load1/5/15, TempC (NaN si no hay sensor), NetRx, NetTx, DiskRead, DiskWrite (bytes/s)}`
  - `ContainerSample{Name, Image, State, CPU, Mem, MemLimit (0 = sin límite), NetRx, NetTx (-1 = red del host), Restarts}`
  - `Collector interface{ Collect(ctx) (HostSample, []ContainerSample, error) }`
  - `const LocalHost = "local"`
- `host.go`: lee `/proc/stat` (CPU, el % sale del delta con la lectura anterior), `/proc/meminfo` (MemTotal − MemAvailable), `/proc/loadavg`, `/proc/net/dev` (sin `lo`, `veth*`, `docker*`, `br-*`), `/proc/diskstats` (solo dispositivos con `HOST_ROOT/sys/block/<dev>/device`, × 512 bytes) y la temperatura: primero hwmon (`k10temp`, `coretemp`, `cpu_thermal`, `zenpower`), y si no hay, `thermal_zone0`. También `Info()`: modelo de CPU (`/proc/cpuinfo`), cantidad de hilos y memoria total, para el subtítulo "Ryzen 5 5600G · 16 GB · muestra cada 10 s".
- `containers.go`:
  - Lista los contenedores con el cliente Docker. Cachea `Inspect` por ID y lo repite cuando cambia el estado o pasa 1 min, para no hacer 40 llamadas cada 10 s.
  - De cada contenedor en ejecución lee `cpu.stat` (`usage_usec`, delta ÷ tiempo ÷ núcleos), `memory.current − inactive_file` de `memory.stat`, `memory.max` y `net/dev`.
  - Si Docker no está disponible, devuelve una lista vacía y un error distinguible, para que la UI diga "Sin acceso a Docker".
- `disks.go`: `Disks(proc, root) []Disk{Mount, Device, Used, Total}`.
- `sampler.go`: `Sampler{Collector, Store}` con `Run(ctx)`.
  - Cada 10 s llama a `Collect` y escribe todo el tick en una sola transacción.
  - Guarda el último tick en memoria (`Latest()`) para los valores actuales de la API.
  - Cada minuto llama a `store.RollupMetrics(now)`.
- Tests con fixtures de `/proc` y `/sys` en `testdata/`: el parseo, los deltas de CPU, el cgroup que sale de `/proc/<pid>/cgroup` y el caso sin sensor de temperatura.

### Migración `internal/store/migrations/0003_metrics.sql`
- `host_metrics(host_id, res, ts, cpu, mem_used, mem_total, load1, load5, load15, temp, net_rx, net_tx, disk_read, disk_write)`, con PK `(host_id, res, ts)`.
- `container_metrics(host_id, name, res, ts, cpu, mem, mem_limit, net_rx, net_tx, restarts)`, con PK `(host_id, name, res, ts)`.
- `res` vale 10, 60 o 900 (segundos). Con una sola tabla por tipo, el rollup y las consultas son el mismo SQL con otro `res`.
- `restarts` guarda el `RestartCount` absoluto. "N en X min" sale de restar dos valores.

### `internal/store/metrics.go`
- `InsertMetrics(ctx, hostID, ts, HostSample, []ContainerSample)` en una transacción.
- `RollupMetrics(ctx, now)`:
  - Hace `INSERT OR IGNORE … SELECT ts/60*60, avg(...) … GROUP BY` sobre los minutos completos que todavía no tienen agregado. Lo mismo de 60 a 900. `max(restarts)`.
  - Es idempotente, así que sobrevive a los reinicios.
- `HostSeries(ctx, hostID, rng)` y `ContainerSeries(ctx, hostID, name, rng)`: eligen `res` según el rango.
- `HostStats(ctx, hostID, now)`: CPU promedio de 24 h y temperatura máxima de 24 h, para las tarjetas.
- `RestartsSince(ctx, hostID, since) map[name]int`.
- `PurgeMetrics(now)`: 10 s después de 24 h, 60 s después de 7 d y 900 s después de 30 d. Se llama desde `housekeeping` en `cmd/custos/run.go`, junto a `PurgeMonitorData`.
- Revisar el comentario de `SetMaxOpenConns(1)` en `store.go`: se mantiene un solo escritor, porque las escrituras ya van en lote.

### API (`internal/api/metrics_handlers.go`, rutas en `router.go` con `requireAuth`)
- `GET /api/metrics/host?range=1h|24h|7d|30d` devuelve:
  - `info` (modelo, hilos, memoria total, intervalo)
  - `current` (último tick)
  - `stats` (promedio de CPU y temperatura máxima en 24 h)
  - `series` (arrays de `t`, cpu, mem, net_rx, net_tx, disk_read y disk_write)
- `GET /api/metrics/containers` devuelve `{docker_error?: string, containers: [actual + reinicios en 10 min]}`.
- `GET /api/metrics/containers/{name}` devuelve el historial de memoria de 7 d y de CPU de 24 h.
- `GET /api/metrics/disks`.
- Se validan `range` y `name`. Los errores internos van por `serverError`.
- `Deps` gana `Metrics` (una interfaz con lo que se usa del store) y `Sampler` (para `Latest()`).
- Tests en `internal/api/metrics_test.go`, siguiendo el estilo de `monitor_test.go`.

### `cmd/custos/run.go`
- Crear el `Sampler` con el colector local (`cfg.HostProc`, `cfg.HostRoot`, el cliente `dk` que ya existe). Arrancarlo y esperarlo antes de cerrar la base de datos, como al `sched` (cancelar y luego `Wait`).

## Frontend

- `web/src/api/metrics.ts`: los tipos y `useHostMetrics(range)` (refresco cada 10 s), `useContainerMetrics()`, `useContainerHistory(name)` y `useDisks()`. El patrón es el de `web/src/api/monitors.ts`.
- `web/src/lib/format.ts`: agregar `formatBytes` ("9,4 GB", "820 MB"), `formatRate` ("4,2 MB/s", "120 kB/s") y `formatTemp` ("54 °C"), con la misma convención de coma decimal y NBSP. Tests en `format.test.ts`.
- `web/src/components/MetricChart.tsx`: un gráfico uPlot genérico (serie, eje Y con formateador, altura). Se generaliza a partir de `LatencyChart.tsx`, copiando su manejo de tamaño y destrucción y sus colores. `LatencyChart` no se toca.
- `web/src/pages/metricas/MetricsPage.tsx` y `.module.css`, siguiendo el board `Metricas`:
  - Encabezado: "Métricas", el subtítulo mono `host · CPU · memoria · muestra cada 10 s` y el selector de rango 1 h / 24 h / 7 d / 30 d (`aria-pressed`).
  - Tarjeta Host:
    - Pestañas CPU / Memoria / Red / Disco I/O (`role=tab`).
    - Cuatro tarjetas de datos: CPU con "±N pts vs promedio 24 h", Carga 1 · 5 · 15 min con los hilos, Temperatura CPU con "máx. 24 h" ("—" si no hay sensor) y Red con entrada y salida.
    - El gráfico.
  - Tabla de contenedores:
    - Columnas: nombre e imagen, estado (punto de color, "en ejecución" / "reiniciando" / "detenido"), CPU (orden descendente), memoria / límite ("sin límite"), red ↓ / ↑ y reinicios ("5 en 6 min" en rojo).
    - Al hacer clic en una fila se abre "Historial de X", con la memoria de 7 d (y el límite punteado) y la CPU de 24 h.
    - Si llega `docker_error`, se muestra en lugar de la tabla.
  - Tarjeta Discos: montaje, dispositivo, %, barra ámbar desde 70 % y "712 de 1000 GB · aviso desde 70 %". Al pie va la nota de SMART tal como la escribe el mockup.
- `web/src/App.tsx`: la ruta `metricas` pasa a `MetricsPage`.
- `web/src/pages/metricas/MetricsPage.test.tsx`, con `web/src/test/fetchStub.ts` y fixtures nuevos en `fixtures.ts`. Cubre el render de las tarjetas, el cambio de rango (cambia la query), la selección de contenedor, el error de Docker y el aviso de disco.

## Instalación y documentación
- `install.sh`, modo Docker: agrega `-v /var/run/docker.sock:/var/run/docker.sock:ro --group-add <gid de docker>` (`getent group docker`). En modo Podman monta el socket de Podman (`/run/podman/podman.sock`, o el de `$XDG_RUNTIME_DIR` en rootless) si existe; si no, avisa cómo activar `podman.socket`. En los dos casos imprime la advertencia de que el socket da control de Docker. Se actualiza `scripts/test-install.sh` con las líneas esperadas.
- `compose.yaml`: se quita "Todavía no se monta /sys" y se aclara que `/sys` llega por `/:/host/root`.
- `README.md`, `CLAUDE.md` (estado del hito 3 y sus gotchas) y el spec (sin gopsutil, sin HOST_SYS).

## Verificación
1. `make test` y `make lint` en verde.
2. `make dev` en este Arch (Linux real, con Docker): abrir `http://localhost:5173/metricas` y comprobar:
   - CPU, carga, temperatura y red cambian cada 10 s y se parecen a `top` / `sensors`.
   - La tabla de contenedores coincide en orden de magnitud con `docker stats` (CPU ÷ núcleos).
   - Discos coinciden con `df -h`.
3. Dejarlo correr más de 2 min y confirmar en SQLite (`sqlite3 data/custos.db "select res,count(*) from host_metrics group by res"`) que aparecen filas con `res=60`. Revisar con `ps -o rss` que el RSS siga lejos de 50 MB.
4. `make test-install` en verde. La instalación real con `install.sh` sigue sin verificar en Linux, igual que antes.
