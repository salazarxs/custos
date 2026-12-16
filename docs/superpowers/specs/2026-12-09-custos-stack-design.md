# Custos — Diseño de stack y arquitectura (MVP)

## Contexto

Custos es un panel de monitoreo self-hosted que reemplaza en una sola app a Uptime Kuma (chequeos + alertas), Beszel (métricas de host y contenedores) y Dozzle (logs en vivo). El alcance y el diseño visual están en `inspiracion/custos-ui.html` (7 pantallas) y en `CLAUDE.md`. La idea original está en `inspiracion/stack-monitoreo.md`. Todavía no hay código, git ni stack elegido.

La idea inicial era Next.js. Este documento fija el stack y la arquitectura para empezar a construir.

**Lo que dijo el usuario:**
- Propósito: usarlo en su homelab **y** publicarlo como proyecto open source.
- Alcance de servidores: **uno ahora, varios después**.
- Stack elegido: **Go en el backend + React (Vite) en la interfaz**.

## Objetivos, no objetivos y anti-objetivos

**Objetivos (MVP, según el mockup):**
- **Monitores:** HTTP/HTTPS, TCP, ping, DNS y estado de contenedor Docker.
  - Cada uno con intervalo, timeout, reintentos, códigos aceptados o palabra clave, y aviso de vencimiento del certificado.
  - Acción "Probar ahora" con desglose de tiempos.
- **Métricas:** host (CPU, carga, temperatura, red, discos) y por contenedor (CPU, memoria contra su límite, red, reinicios). Muestra cada 10 s y rangos de 1 h, 24 h, 7 d y 30 d.
- **Logs en vivo:** de Docker, con selección de contenedores, filtro por regex, filtro por nivel y JSON legible. Sin persistencia, y la UI lo dice.
- **Alertas:** reglas por umbral (caído, certificado, CPU, memoria, disco), canales Telegram y Email, ventanas de mantenimiento y heartbeat externo.
- **Página de estado pública:** barras de 90 días e incidentes. **Nunca** expone IPs ni puertos.
- **Instalación open source:** un solo `docker compose up` (o un binario con systemd).

**No objetivos (fuera del MVP):** salud SMART de discos, historial de logs a largo plazo (estilo Loki), varios servidores (solo se deja preparado, ver abajo), traducción a otros idiomas.

**Anti-objetivos (fallaría aunque funcione):**
- Que Custos sea lo que más consume en el servidor.
- Que la página de estado filtre IPs, puertos o hostnames internos.
- Que instalarlo requiera algo más que un compose con montajes de solo lectura.

## Restricciones

- Corre en la misma máquina que vigila (lo dice el mockup), así que tiene que ser liviano.
- Necesita acceso de lectura a `/var/run/docker.sock`, `/proc`, `/sys` y al sistema de archivos del host (uso de disco). El ping ICMP necesita la red del host o `CAP_NET_RAW`.
- El usuario desarrolla en macOS y el destino es Linux. La compilación cruzada y las imágenes deben cubrir amd64 y arm64 (Raspberry Pi).
- Toda la UI está en español, con el formato numérico y el lenguaje visual de `CLAUDE.md`.

## Enfoques considerados

| Enfoque | A favor | En contra | Decisión |
|---|---|---|---|
| **A. Go + React (Vite)** | Binario único de ~20 MB con la SPA embebida y ~30 MB de RAM. SDK oficial de Docker, gopsutil, SQLite sin CGO. El agente futuro sale del mismo código. Es el camino de Beszel y Dozzle. | Hay que aprender Go. | **Elegido por el usuario** |
| B. Node/TS (Hono o Fastify) + React | Un solo lenguaje, ya conocido. Uptime Kuma prueba que funciona. | Imagen de 150–250 MB y 80–150 MB de RAM. Un agente Node en cada máquina es pesado. | Descartado |
| C. Next.js full-stack | Un framework para todo. | No necesita SSR (es un panel privado). El backend es un proceso permanente (scheduler, sockets, colectores), justo lo que Next.js maneja peor. | Descartado |

## Arquitectura

Un solo proceso `custos` (Go) con módulos internos que se comunican en memoria. Sirve la API JSON, los streams SSE y la SPA embebida (`embed.FS`) en un único puerto.

**Módulos:**
- **`monitor`:** scheduler con una goroutine por monitor, más los checkers HTTP, TCP, ping, DNS y Docker. Para Docker, "caído" significa que el contenedor no está en `running` o que su healthcheck es `unhealthy`. "Probar ahora" corre el mismo checker de forma síncrona y devuelve el desglose de tiempos (DNS, conexión, TLS, primer byte).
- **`metrics`:** muestreo cada 10 s del host y de cada contenedor, detrás de una interfaz `Collector`. Todas las filas llevan `host_id` desde el día uno, para que un agente remoto se conecte después sin migrar datos. El MVP solo tiene el colector local.
- **`logs`:** se conecta al stream de Docker (`follow`) y lo reenvía por SSE a la UI. No escribe nada a disco. La UI detecta el nivel y el JSON.
- **`alert`:**
  - Motor de reglas que se alimenta de los eventos de `monitor` y `metrics`.
  - Canales Telegram (Bot API por HTTP) y Email (SMTP).
  - Ventanas de mantenimiento: los chequeos siguen corriendo, pero las alertas se silencian.
  - Heartbeat externo: un GET periódico a una URL configurable, por ejemplo healthchecks.io.
- **`store`:** SQLite en modo WAL, con migraciones embebidas. Retención con agregados:
  - Métricas: datos crudos de 10 s por 24 h, agregados de 1 min por 7 d y de 15 min por 30 d.
  - Chequeos: resultados crudos por 7 d y un resumen diario por 1 año, que alimenta las barras de 90 días.
- **`api`:** handlers HTTP, SSE y autenticación.
  - Un único usuario administrador, que se crea en el primer arranque, con sesión por cookie.
  - Endurecimiento del login: límite de intentos, `SameSite=Strict`, verificación de `Origin` y `Secure` cuando corre bajo HTTPS.
  - La página de estado pública usa endpoints y DTOs propios que **no incluyen** `target`, IPs ni puertos, filtrados en el servidor y no en la UI.

### Estados de un monitor y cálculo de uptime

- **Estados:** arriba, lento, caído, pendiente y mantenimiento.
  - Pendiente: falló, pero todavía no agota sus reintentos.
  - Lento: el tiempo de respuesta supera un umbral por monitor. Las barras lo pintan de amarillo, como en el mockup.
- **Uptime %:** cuenta pendiente como arriba. Las ventanas de mantenimiento se excluyen del cálculo (no suman ni restan) y se registran así en el resumen diario. *(Decisión mía.)*

### Página de estado

Lo que define el mockup:
- Ruta `/status/<slug>`, con título, aviso opcional arriba y una selección de monitores.
- Tres modos de visibilidad:
  - **Pública:** expuesta mediante un túnel.
  - **Solo red local:** sin contraseña.
  - **Privada con contraseña.**
- **Incidentes:** se generan solos a partir de los cambios de estado (caído o lento). El texto es solo el nombre del monitor, el estado y el rango horario, por ejemplo "Vaultwarden caído · 8 dic · 03:10 a 03:12 · resuelto". **Nunca** incluye mensajes de error, que pueden contener IPs.
- El aviso de arriba es texto libre que escribe el administrador.
- El nombre del monitor es lo único que se publica. Cuidarlo queda en manos del administrador, y el editor ya lo advierte.

**Listener público aparte** *(decisión mía)*:
- El panel de administración escucha en el puerto principal, pensado para la LAN o una VPN.
- Cuando la página es Pública o Privada con contraseña, se abre un segundo puerto que **solo** sirve la página de estado y su API. El túnel apunta a ese puerto, de modo que el panel y los logs nunca quedan expuestos aunque el túnel esté mal configurado.
- En modo "Solo red local" el segundo puerto está apagado, y la página se sirve sin login desde el puerto principal.

### Reglas de alerta (valores por defecto del mockup)

| Regla | Condición | Ámbito |
|---|---|---|
| Servicio caído | falla 3 chequeos seguidos (= reintentos del monitor) | cada monitor |
| Certificado por vencer | menos de 14 días | cada monitor HTTPS |
| CPU alta | sobre 85 % durante 5 min | host |
| Memoria alta | sobre 90 % durante 5 min | host |
| Disco lleno | aviso desde 70 % · crítico desde 85 % | cada disco del host |
| Contenedor en bucle | más de 3 reinicios en 10 min | cada contenedor |

- Cada regla se puede activar o desactivar y elige sus canales. El canal Email puede limitarse a "solo avisos críticos".
- Se envía un aviso al entrar en falla y otro al recuperarse, sin repeticiones mientras dure *(decisión mía)*.
- **Canales en el MVP:** Telegram y Email. ntfy, Discord, Slack y Webhook aparecen en el mockup como "sin configurar": en el MVP se muestran deshabilitados.

### Presupuesto de recursos *(decisión mía)*

- **Hardware de referencia:** Raspberry Pi 4 con unos 40 contenedores y 30 monitores.
- **Meta:** menos de 50 MB de RSS y menos de 2 % de un núcleo en promedio.
- Las métricas por contenedor se leen directo de cgroups v2 y de `/host/proc/<pid>/net/dev`, no de la API de stats de Docker, que es costosa cada 10 s. Los reinicios salen de `inspect` y de los eventos de Docker.
- Las escrituras a SQLite van en lotes.

### Configuración y secretos *(decisión mía)*

- Todo se configura desde la UI, como en Kuma y Beszel.
- Las variables de entorno solo se usan para arrancar: puerto, puerto público, directorio de datos y, opcionalmente, la contraseña inicial del administrador.
- Los tokens de Telegram y SMTP se guardan en SQLite dentro de `/data`, con permisos 0700, y la documentación lo dice. Cifrarlos con una clave guardada al lado no protege nada.

**Librerías propuestas (decisión del implementador, revisable):**
- `net/http` de la librería estándar (rutas con patrones).
- `modernc.org/sqlite` (sin CGO).
- `sqlc` o SQL a mano.
- Cliente propio mínimo de Docker sobre el socket Unix (`internal/docker`), en vez del SDK de moby: evita decenas de dependencias *(cambio del hito 2)*.
- Sin `gopsutil` *(cambio del hito 3)*: `/proc` y `/sys` se leen a mano (como `hostinfo`), porque gopsutil no lee cgroups por contenedor. `/sys` se lee como `HOST_ROOT/sys`, así que no hace falta `HOST_SYS`.
- `pro-bing` para el ping y `net.Resolver` de la librería estándar para DNS (en vez de `miekg/dns`, hito 2).
- `go-mail` para el email.

**Frontend (`web/`):**
- React + TypeScript + Vite.
- React Router y TanStack Query.
- uPlot para las series de tiempo, que es liviano y rápido.
- CSS Modules con los tokens de `CLAUDE.md` como variables CSS en `:root`, sin framework de estilos (decisión del implementador).
- Formato numérico en español centralizado en `web/src/lib/format.ts`.
- Pantallas: las 7 del mockup, más un login y una configuración inicial con el mismo lenguaje visual (no están en el mockup).

## Estructura del repo

```
custos/
  cmd/custos/            # main: arma los módulos y arranca el servidor
  internal/
    monitor/  metrics/  logs/  alert/  store/  api/
    webui/              # embed.FS del build de web/
  web/                  # app Vite + React
  Dockerfile            # multi-stage: node build → go build → imagen mínima
  compose.yaml          # ejemplo de instalación
  Makefile              # dev, build, test
```

`compose.yaml` de referencia:
- `network_mode: host`
- Montajes de solo lectura: `docker.sock:ro`, `/proc:/host/proc:ro`, `/sys:/host/sys:ro` y `/:/host/root:ro`
- Variables `HOST_PROC` y `HOST_ROOT` (`/sys` sale de `HOST_ROOT/sys`)
- Volumen para `/data` (SQLite)

## Hitos (orden de implementación)

1. **Esqueleto:**
   - `git init`
   - Binario Go que sirve la SPA embebida
   - Layout con la nav del mockup
   - Login y configuración inicial
   - SQLite con migraciones
   - Dockerfile y compose
2. **Monitores:** los checkers, el scheduler y "Probar ahora". Pantallas Monitores, Nuevo monitor y Resumen.
3. **Métricas:** del host y de los contenedores, con los agregados. Pantalla Métricas.
4. **Logs en vivo** por SSE. Pantalla Logs.
5. **Alertas:** reglas, Telegram, Email, mantenimiento y heartbeat. Pantalla Alertas.
6. **Página de estado pública.**
7. **Release open source:** imágenes multi-arch (GoReleaser + GHCR), README y licencia.

## Lo que queda al implementador

- El puerto por defecto.
- El esquema exacto de las tablas.
- El intervalo de los agregados (dentro de los rangos de arriba).
- El diseño del login y de la configuración inicial, respetando el lenguaje visual.
- La heurística para detectar el nivel de log.
- La librería de rutas del frontend.
- El umbral por defecto de "lento".
- Cómo se detecta HTTPS detrás de un proxy (encabezados de confianza).

## Preguntas abiertas que no bloquean

- **Licencia (MIT o AGPL-3.0):** decidirla antes del hito 7.

## Después de aprobar

1. Guardar este diseño en `docs/superpowers/specs/2026-12-09-custos-stack-design.md` y hacer `git init` con un primer commit.
2. Actualizar `CLAUDE.md` con el stack y los comandos de build, lint y test, incluyendo cómo correr un solo test: `go test ./internal/monitor -run TestNombre` y `pnpm --dir web vitest run ruta`.
3. Escribir el plan de implementación detallado del **hito 1** (skill writing-plans).

## Verificación

- **Por hito:**
  - `go test ./...` y `pnpm --dir web test` en verde.
  - `go vet` y `tsc --noEmit` sin errores.
- **En macOS (desarrollo):** `make dev` levanta Vite y el binario Go. las métricas leen `/proc` y cgroups, que no existen en darwin (la pantalla Métricas solo se puede recorrer en Linux), y Docker usa el socket de Docker Desktop. Hay que abrir el panel y recorrer las pantallas.
- **En Linux (real):**
  - `docker compose up` en el servidor del homelab.
  - Comprobar que las métricas del host coinciden con `htop` y `df -h`.
  - Detener un contenedor y ver el monitor caído y la alerta en Telegram.
  - Revisar que la página de estado no contenga IPs, buscando con `curl` en la respuesta pública.
  - Comprobar que el puerto público responde 404 a cualquier ruta que no sea la página de estado.
  - Medir el consumo en la Pi o en el servidor con `docker stats custos` contra el presupuesto: menos de 50 MB y menos de 2 % de CPU.
