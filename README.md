# Custos

Panel de monitorización para tu servidor Linux, en español e inglés y pensado para el homelab.

> **Estado: en desarrollo.** Hoy puedes instalarlo, entrar al panel, crear monitores, ver las métricas del servidor y de sus contenedores y seguir sus logs en vivo. Alertas y la página de estado llegan en los próximos hitos (mira [Estado y hoja de ruta](#estado-y-hoja-de-ruta)).

## Qué es Custos

Un único programa que reúne lo que hoy se reparte entre tres herramientas:

- **Comprobaciones y alertas** de que tus servicios están vivos (lo que hace Uptime Kuma).
- **Métricas** del servidor y de cada contenedor (lo que hace Beszel).
- **Logs en vivo** de tus contenedores (lo que hace Dozzle).

Se instala en un servidor, se abre en el navegador y no necesita nada más: ni base de datos externa ni servicios adicionales. El objetivo de diseño es que consuma menos de 50 MB de memoria en una Raspberry Pi 4 (es un objetivo, todavía no está medido). Hoy vigila un servidor; vigilar varios llegará más adelante.

## Estado y hoja de ruta

**Ya funciona**

- Instalación guiada con Docker, Podman o directamente en el servidor.
- Crear el administrador, iniciar y cerrar sesión.
- El panel con su menú lateral, que muestra el nombre del servidor, su sistema y cuánto lleva encendido.
- Límite de intentos de inicio de sesión y sesiones que caducan.
- **Monitores**: comprobaciones HTTP/HTTPS (códigos aceptados, palabra clave, aviso de certificado por vencer), TCP, gRPC (`grpc.health.v1`), ping, DNS y estado de contenedores Docker. Cada uno con intervalo, timeout, fallos seguidos antes de darlo por caído y éxitos seguidos para darlo por recuperado; «Probar ahora» con el desglose de tiempos; pausar, editar y eliminar; gráfico de respuesta de 24 h, uptime de 24 h y 30 d y eventos.
- **Circuit breaker** (pantalla Alertas): marca como «degradado» al monitor que falla a ratos sin llegar a caído, por fallos seguidos o por porcentaje de fallos en los últimos chequeos. Viene activado (2 seguidos o 25 % de los últimos 20). Los avisos (Telegram, correo) llegan con las alertas.
- **Métricas**: CPU, carga, temperatura, red y disco I/O del servidor, y CPU, memoria (contra su límite), red y reinicios de cada contenedor, leídos de `/proc` y de los cgroups v2 cada 10 s. Rangos de 1 h, 24 h, 7 d y 30 d (crudo 24 h, agregados de 1 min 7 d y de 15 min 30 d) y uso de los discos montados.
- **Señales doradas (solo API, aún sin pantalla)**: Custos lee el `/metrics` (formato Prometheus) de tus apps cada 10 s y calcula latencia p95, peticiones por segundo, % de errores 5xx y saturación, con filtros include/exclude por expresión regular. Se gestionan en `/api/metrics/targets`.
- **Logs en vivo**: los logs de tus contenedores en directo, con filtro por texto o expresión regular, filtro por nivel, JSON legible y pausa. No se guardan: solo se ve lo que Docker conserva.
- **Access log** (pestaña en Logs): sigue en vivo contenedores, servicios de systemd y archivos de log del servidor; parte las líneas JSON o `clave=valor` en campos, filtra por campo (`status=500 method!=GET path~^/api`) y por origen, y las muestra como JSON o texto. Los servicios necesitan `journalctl`, así que **solo aparecen en instalación directa**; en Docker o Podman se ven contenedores y los archivos que el usuario del contenedor pueda leer.
- **Idioma**: interfaz en español o inglés, según el navegador, con un selector ES/EN. Los mensajes de los chequeos, los eventos y los errores de Docker siguen en español.

**Próximamente** (el menú ya muestra estas secciones, pero dicen «Esta sección llega en un próximo hito»)

| Hito | Qué traerá |
|---|---|
| Alertas | Avisos por Telegram y correo, ventanas de mantenimiento y un «latido» externo que avisa si el propio servidor se cae. |
| Página de estado | Una página pública con el estado de los servicios que elijas, sin mostrar IPs ni puertos. |
| Versiones publicadas | Imágenes y binarios listos para descargar. |

Fuera del alcance por ahora: la salud SMART de los discos y el historial de logs a largo plazo.

## Qué necesitas

- Un servidor **Linux** (x86_64 o aarch64, una Raspberry Pi 4 vale).
- Una de estas tres vías, la que prefieras:
  - **Docker**, con permiso para usarlo (grupo `docker` o `sudo`).
  - **Podman 4.4 o superior** con systemd.
  - **Directo**, sin contenedores: systemd, `sudo`, y Go, Node, pnpm y make para compilarlo (con Docker o Podman no hace falta instalar nada más).
- `git` para descargar el proyecto.

El instalador solo funciona en Linux. No lo ejecutes en macOS ni en Windows.

## Instalar

```bash
git clone <url-del-repositorio>
cd custos
./install.sh
```

El instalador te pregunta cómo instalarlo, el puerto y la contraseña del administrador:

```text
¿Cómo quieres instalar Custos?
  1) Docker                  (detectado 28.2.2)
  2) Podman                  (no encontrado)
  3) Directo en el servidor  (servicio systemd)
Elige 1, 2 o 3: 1
Puerto del panel [8420]:
Contraseña para el usuario admin (Enter para generar una aleatoria):
```

La primera vez compila la imagen en tu servidor, así que puede tardar unos minutos.

**¿Cuál elijo?**

| Opción | Cuándo te conviene |
|---|---|
| Docker | Ya lo tienes instalado. Es lo más sencillo. |
| Podman | Prefieres no tener un demonio de contenedores. Se arranca solo con systemd. |
| Directo | No quieres contenedores. Se instala como servicio de systemd y necesita `sudo`. |

### Sin preguntas

```bash
./install.sh --mode docker --yes --port 8420
```

Para ver qué haría sin cambiar nada:

```bash
./install.sh --dry-run --mode docker --yes
```

Con `--yes` y sin contraseña, se genera una aleatoria. Si quieres elegir la tuya sin escribirla en la línea de comandos (se vería en la lista de procesos), guárdala en un archivo y usa `--admin-password-file ARCHIVO`.

Estas son todas las opciones; `./install.sh --help` las repite:

| Opción | Para qué sirve |
|---|---|
| `--mode docker\|podman\|direct` | Cómo instalarlo. |
| `--port N` | Puerto del panel, entre 1024 y 65535 (por defecto 8420). |
| `--admin-password-file ARCHIVO` | Contraseña del usuario `admin`, en la primera línea del archivo. |
| `--yes`, `-y` | No preguntar: usa los valores por defecto. |
| `--dry-run` | Muestra lo que haría sin ejecutar nada. |
| `--uninstall` | Desinstala y conserva tus datos. |
| `--purge` | Junto a `--uninstall`, borra también los datos. |

## Primer arranque

Al terminar, el instalador muestra la dirección, el usuario y la contraseña:

```text
  Panel:       http://192.168.1.50:8420
  Usuario:     admin
  Contraseña:  ········   (generada: anótala, no se volverá a mostrar)
```

Abre esa dirección en el navegador e inicia sesión con el usuario `admin`. Si la contraseña es la generada, **anótala ahora**: solo se muestra esta vez, y una vez que Custos arranca el instalador la borra del archivo de configuración.

## Seguridad

- **No lo expongas a internet.** Úsalo en tu red local o a través de una VPN.
- Cada sesión dura 30 días. Tras 5 intentos fallidos de inicio de sesión desde la misma IP, tienes que esperar 15 minutos.
- **No hay recuperación de contraseña.** Si pierdes la del administrador, hay que borrar los datos y empezar de cero (mira [Si algo falla](#si-algo-falla)).
- Si lo pones detrás de un proxy inverso, activa `CUSTOS_TRUST_PROXY=1` (mira [Configuración](#configuración)). Custos supone **un único proxy** delante.

## Configuración

Normalmente no tienes que tocar nada: el instalador lo deja todo preparado. Para cambiar el puerto, vuelve a ejecutar el instalador con `--port`:

```bash
./install.sh --mode docker --port 9000
```

Para actualizar usa `./update.sh` (ver «Día a día»); reinstalar también conserva tus datos y tu configuración.

El instalador guarda la configuración en `/etc/custos/custos.env` (si lo ejecutas como root) o en `~/.config/custos/custos.env` (si no). Estas son las variables que entiende Custos:

| Variable | Por defecto | Qué hace |
|---|---|---|
| `CUSTOS_PORT` | `8420` | Puerto del panel. |
| `CUSTOS_DATA_DIR` | `./data` | Carpeta donde guarda sus datos. Instalado: `/var/lib/custos` (directo) o `/data` dentro del contenedor. |
| `CUSTOS_ADMIN_PASSWORD` | vacía | Crea el usuario `admin` en el primer arranque, solo si aún no existe ningún usuario. |
| `CUSTOS_TRUST_PROXY` | desactivado | Pon `1` o `true` si hay un proxy inverso delante. |
| `CUSTOS_LOG_FILES` | `/var/log/*.log` | Archivos de log que se pueden ver en Access log: rutas absolutas o globs del servidor, separados por coma. Solo archivos normales, no enlaces simbólicos. |
| `DOCKER_HOST` | `unix:///var/run/docker.sock` | Socket de Docker para los monitores de contenedor. Solo se admite `unix://`. |
| `HOST_ROOT` y `HOST_PROC` | `/` y `/proc` | Dónde leer el sistema del servidor. En los contenedores ya están ajustadas. |

## Monitores: permisos

- **Contenedores:** Custos necesita leer el socket de Docker. `compose.yaml` ya lo monta; añade el grupo `docker` con `DOCKER_GID` (`getent group docker`). Sin acceso, el monitor de contenedor sale caído con un mensaje que lo explica; el resto funciona igual. El instalador (`install.sh`) lo monta en modo Docker y, si `podman.socket` está activo, en modo Podman; en modo directo el usuario del servicio no tiene acceso todavía. Las métricas por contenedor también salen de este socket. La red de un contenedor solo se muestra si Custos puede leer `/proc/<pid>/net/dev` (si no, aparece «—»), y nunca para los que usan la red del servidor.
- **Ping:** usa ICMP sin privilegios y, si no hay permiso, con `CAP_NET_RAW`. Si falla con «sin permiso», ejecuta en el servidor `sysctl -w net.ipv4.ping_group_range="0 2147483647"`.

## Día a día

**Ver los logs**

```bash
docker logs -f custos                 # Docker
journalctl -u custos -f               # Podman como root, o directo
journalctl --user -u custos -f        # Podman sin root
```

**Actualizar**

```bash
./update.sh                          # Docker o Podman sin root
sudo ./update.sh                     # modo directo, o Podman como root
```

Baja el código nuevo (`git pull`), recompila y reinicia Custos en el mismo modo con el que lo instalaste. No pregunta nada: conserva puerto, contraseña y datos. Un panel que ya esté abierto se recarga solo: enseguida si la pestaña está en segundo plano, o al cambiar de sección.

**Copia de seguridad.** Detén Custos y copia su carpeta de datos:

```bash
# Directo
sudo systemctl stop custos
sudo tar czf custos-datos.tar.gz -C /var/lib/custos .
sudo systemctl start custos

# Docker (los datos están en el volumen «custos-data»)
docker stop custos
docker run --rm -v custos-data:/data -v "$PWD":/copia alpine tar czf /copia/custos-datos.tar.gz -C /data .
docker start custos
```

**Desinstalar**

```bash
./install.sh --uninstall             # conserva tus datos
./install.sh --uninstall --purge     # además los borra (te pide confirmación)
```

## Si algo falla

| Mensaje o síntoma | Qué hacer |
|---|---|
| «El daemon de Docker no responde» | Arráncalo (`sudo systemctl start docker`) y comprueba que tu usuario puede usarlo (grupo `docker`) o ejecuta el instalador con `sudo`. |
| «Quadlet necesita Podman 4.4 o superior» | Actualiza Podman, o usa el modo Docker o el directo. |
| «Podman con Quadlet necesita systemd» | Este servidor no usa systemd: elige Docker. |
| «El puerto N parece ocupado» | Otro programa lo usa. Elige otro con `--port`. |
| «bin/custos no es un ejecutable de Linux» | Se compiló en otro sistema (por ejemplo macOS). Instala Go, Node, pnpm y make y vuelve a ejecutar, o usa Docker o Podman. |
| «Ya hay una instalación de Custos en modo …» | Para cambiar de modo, ejecuta antes `./install.sh --uninstall`. Los datos no se pasan de un modo a otro. |
| «Custos no respondió» | Mira los logs (arriba). La contraseña inicial sigue en el archivo de configuración y se aplicará en el próximo arranque correcto. |
| No recuerdo la contraseña | No se puede recuperar. Ejecuta `./install.sh --uninstall --purge` y vuelve a instalar. **Esto borra todos los datos.** |

## Para colaborar

```bash
make dev        # la API en :8420 y la interfaz en http://localhost:5173
make test       # pruebas de Go, de la interfaz y del instalador
make lint
```

Necesitas Go 1.27, Node 22 y pnpm 11. El diseño está en [`docs/superpowers/specs/`](docs/superpowers/specs/2026-12-09-custos-stack-design.md) y las notas para quien programa en [`CLAUDE.md`](CLAUDE.md).

## Licencia

Aún por definir. Se decidirá antes del primer lanzamiento público.
