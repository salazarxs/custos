#!/usr/bin/env bash
# Instalador de Custos: Docker, Podman o directo en el servidor. Solo Linux.
#
#   ./install.sh                      pregunta cómo instalarlo
#   ./install.sh --mode docker --yes  sin preguntas
#   ./install.sh --help
#
# Compatible con bash 3.2 y 5: sin arrays asociativos, mapfile ni ${var,,}.
# INSTALL_ROOT existe solo para las pruebas (scripts/test-install.sh): antepone un prefijo a las
# rutas del sistema (/etc, /usr/local, /var/lib, /run). En uso normal debe estar vacío.
set -euo pipefail

readonly DEFAULT_PORT=8420
readonly CONTAINER_NAME=custos
readonly VOLUME_NAME=custos-data
readonly LOCAL_TAG=custos:local
readonly ADMIN_USER=admin
readonly SERVICE_USER=custos
readonly BIN_PATH=/usr/local/bin/custos
readonly DATA_DIR=/var/lib/custos
# Caracteres que admite la contraseña: valen tal cual en un archivo de entorno de systemd y de
# `docker --env-file` (este último no quita comillas ni expande nada).
readonly PW_CHARS='abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._@%+:,=/!-'

INSTALL_ROOT=${INSTALL_ROOT:-}
MODE=""
PORT=$DEFAULT_PORT
PORT_ARG=""
PORT_ARG_SET=0
PASSWORD_FILE=""
ADMIN_PASSWORD=${CUSTOS_ADMIN_PASSWORD:-}
unset CUSTOS_ADMIN_PASSWORD
RELEASE_URL=${CUSTOS_RELEASE_URL:-}
IMAGE=${CUSTOS_IMAGE:-}
ASSUME_YES=0
DRY_RUN=0
UNINSTALL=0
UPDATE=0
PURGE=0
SHOW_HELP=0

ARCH=""
PASSWORD_GENERATED=0
PW_ERR=""
EXISTING=0
ENV_FILE=""       # ruta real donde se escribe (con INSTALL_ROOT en las pruebas)
ENV_FILE_REAL=""  # ruta tal como la ven Docker, systemd o Quadlet
HEALTH=""         # ok | fail | skipped
SETUP_DONE=0
MANUAL_START=0    # modo directo sin systemd: se instala el binario pero no se arranca
TMP_DIR=""
BIN_SRC=""

# --- salida -----------------------------------------------------------------------------------
say() { printf '%s\n' "$*"; }
warn() { printf 'Aviso: %s\n' "$*" >&2; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Uso: install.sh [opciones]

Instala Custos en este servidor Linux con Docker, con Podman o directamente (servicio systemd).
Sin opciones pregunta el modo, el puerto y la contraseña del administrador.

  --mode docker|podman|direct   cómo instalarlo
  --port N                      puerto del panel, 1024-65535 (por defecto 8420)
  --admin-password-file ARCHIVO contraseña del usuario admin (primera línea del archivo)
  --yes, -y                     no preguntar: usa los valores por defecto
  --dry-run                     muestra lo que haría sin ejecutar nada
  --update                      actualiza la instalación existente sin preguntar (lo usa update.sh)
  --uninstall                   desinstala (conserva los datos)
  --purge                       con --uninstall, borra también los datos
  --release-url URL             de dónde bajar el binario si no se ejecuta desde el repositorio
  --image REF                   imagen de contenedor a descargar en vez de compilarla
  -h, --help                    esta ayuda

Variables: CUSTOS_ADMIN_PASSWORD, CUSTOS_RELEASE_URL, CUSTOS_IMAGE.
La contraseña no se pasa por argumento: se vería en la lista de procesos.
Si no indicas ninguna, se genera una aleatoria y se muestra una sola vez al terminar.
EOF
}

# --- argumentos -------------------------------------------------------------------------------
need_value() { [ $# -ge 2 ] || die "Falta el valor de $1"; }

parse_args() {
  while [ $# -gt 0 ]; do
    case $1 in
      -h|--help) SHOW_HELP=1 ;;
      --mode) need_value "$@"; MODE=$2; shift ;;
      --mode=*) MODE=${1#*=} ;;
      --port) need_value "$@"; PORT_ARG=$2; PORT_ARG_SET=1; shift ;;
      --port=*) PORT_ARG=${1#*=}; PORT_ARG_SET=1 ;;
      --admin-password-file) need_value "$@"; PASSWORD_FILE=$2; shift ;;
      --admin-password-file=*) PASSWORD_FILE=${1#*=} ;;
      --release-url) need_value "$@"; RELEASE_URL=$2; shift ;;
      --release-url=*) RELEASE_URL=${1#*=} ;;
      --image) need_value "$@"; IMAGE=$2; shift ;;
      --image=*) IMAGE=${1#*=} ;;
      -y|--yes) ASSUME_YES=1 ;;
      --dry-run) DRY_RUN=1 ;;
      --update) UPDATE=1 ;;
      --uninstall) UNINSTALL=1 ;;
      --purge) PURGE=1 ;;
      *) die "Opción desconocida: $1 (usa --help)" ;;
    esac
    shift
  done
}

valid_port() {
  case $1 in
    ''|*[!0-9]*) return 1 ;;
  esac
  [ ${#1} -le 5 ] && [ "$1" -ge 1024 ] && [ "$1" -le 65535 ]
}

port_error() { printf 'Puerto no válido: %s (usa un número entre 1024 y 65535)\n' "$1" >&2; }

validate_args() {
  if [ -n "$MODE" ]; then
    case $MODE in
      docker|podman|direct) ;;
      *) die "Modo no válido: $MODE (usa docker, podman o direct)" ;;
    esac
  fi
  if [ "$UPDATE" = 1 ] && { [ "$UNINSTALL" = 1 ] || [ -n "$MODE" ]; }; then
    die "--update detecta el modo solo y no se combina con --mode ni --uninstall"
  fi
  if [ "$PURGE" = 1 ] && [ "$UNINSTALL" = 0 ]; then
    die "--purge solo se usa junto a --uninstall"
  fi
  if [ "$PORT_ARG_SET" = 1 ]; then
    valid_port "$PORT_ARG" || { port_error "$PORT_ARG"; exit 1; }
    PORT=$PORT_ARG
  fi
}

# --- plataforma -------------------------------------------------------------------------------
check_platform() {
  local os machine
  os=$(uname -s)
  [ "$os" = Linux ] || die "Custos se instala en Linux (este sistema es $os)."
  machine=$(uname -m)
  case $machine in
    x86_64|amd64) ARCH=amd64 ;;
    aarch64|arm64) ARCH=arm64 ;;
    *) die "Arquitectura no soportada: $machine (se admiten x86_64 y aarch64)." ;;
  esac
}

have() { command -v "$1" >/dev/null 2>&1; }
is_root() { [ "$(id -u)" = 0 ]; }

# Dónde vive el archivo de entorno: /etc/custos si somos root; si no, la configuración del usuario.
set_paths() {
  if is_root; then
    ENV_FILE_REAL=/etc/custos/custos.env
    ENV_FILE=$INSTALL_ROOT$ENV_FILE_REAL
  else
    ENV_FILE_REAL=${XDG_CONFIG_HOME:-$HOME/.config}/custos/custos.env
    ENV_FILE=$ENV_FILE_REAL
  fi
}

# --- origen: repositorio clonado o instalador suelto (curl ... | bash) ---------------------------
SCRIPT_PATH=${BASH_SOURCE[0]:-}
SCRIPT_DIR=""
FROM_FILE=0
if [ -n "$SCRIPT_PATH" ] && [ -f "$SCRIPT_PATH" ]; then
  SCRIPT_DIR=$(cd "$(dirname "$SCRIPT_PATH")" && pwd)
  FROM_FILE=1
fi

in_repo() { [ -n "$SCRIPT_DIR" ] && [ -f "$SCRIPT_DIR/go.mod" ] && [ -d "$SCRIPT_DIR/cmd/custos" ]; }

# --- preguntas --------------------------------------------------------------------------------
# Con el script en un archivo se lee de la entrada estándar. Con `curl ... | bash` la entrada
# estándar es el propio script, así que se lee de la terminal.
PROMPT_FD=-1
setup_input() {
  if [ "$FROM_FILE" = 1 ]; then
    PROMPT_FD=0
  elif [ -r /dev/tty ] && (: </dev/tty) 2>/dev/null; then
    exec 3</dev/tty
    PROMPT_FD=3
  fi
}

NO_INPUT_MSG="No hay una terminal desde la que preguntar. Pasa las opciones por línea de comandos (--mode, --port, --admin-password-file) y añade --yes."

read_line() { # read_line VARIABLE [-s]
  [ "$PROMPT_FD" -ge 0 ] || return 1
  if [ "${2:-}" = -s ] && [ -t "$PROMPT_FD" ]; then
    IFS= read -r -s -u "$PROMPT_FD" "$1" || return 1
    printf '\n' >&2
  else
    IFS= read -r -u "$PROMPT_FD" "$1" || return 1
  fi
}

ask() { # ask VARIABLE "pregunta" ["valor por defecto"]
  local __var=$1 __prompt=$2 __def=${3:-} __line=""
  if [ -n "$__def" ]; then
    printf '%s [%s]: ' "$__prompt" "$__def" >&2
  else
    printf '%s: ' "$__prompt" >&2
  fi
  read_line __line || { printf '\n' >&2; die "$NO_INPUT_MSG"; }
  [ -n "$__line" ] || __line=$__def
  printf -v "$__var" '%s' "$__line"
}

ask_secret() { # ask_secret VARIABLE "pregunta"
  local __var=$1 __line=""
  printf '%s: ' "$2" >&2
  read_line __line -s || { printf '\n' >&2; die "$NO_INPUT_MSG"; }
  printf -v "$__var" '%s' "$__line"
}

# --- herramientas detectadas --------------------------------------------------------------------
docker_version() { have docker && docker --version 2>/dev/null | sed -n 's/^Docker version \([^,]*\).*/\1/p' || true; }
podman_version() { have podman && podman --version 2>/dev/null | awk '{print $NF}' || true; }

systemd_available() { have systemctl && [ -d "$INSTALL_ROOT/run/systemd/system" ]; }

require_docker() {
  have docker || die "Docker no está instalado. Instálalo (https://docs.docker.com/engine/install/) y vuelve a ejecutar el instalador."
  docker info >/dev/null 2>&1 || die "El daemon de Docker no responde. ¿Está arrancado (systemctl start docker) y tu usuario puede usarlo (grupo docker, o ejecuta con sudo)?"
}

# Compara el mayor.menor de un texto como 4.9.3 o 5.0.0-dev.
version_at_least() { # version_at_least VERSION MAYOR MENOR
  local v=$1 major rest minor
  case $v in *.*) ;; *) return 1 ;; esac
  major=${v%%.*}
  rest=${v#*.}
  minor=${rest%%.*}
  minor=${minor%%[!0-9]*}
  case $major$minor in ''|*[!0-9]*) return 1 ;; esac
  [ "$major" -gt "$2" ] || { [ "$major" -eq "$2" ] && [ "$minor" -ge "$3" ]; }
}

require_podman() {
  local v
  have podman || die "Podman no está instalado. Instálalo (https://podman.io/docs/installation) y vuelve a ejecutar el instalador."
  v=$(podman_version)
  version_at_least "$v" 4 4 || die "Quadlet necesita Podman 4.4 o superior (tienes ${v:-una versión que no se pudo leer})."
  systemd_available || die "Podman con Quadlet necesita systemd, y no se detecta en este servidor. Usa el modo Docker o el directo."
}

# Rutas de Quadlet y de systemd según seamos root o un usuario normal.
QUADLET_FILE=""
SYSCTL="systemctl"
WANTED_BY=multi-user.target
set_podman_paths() {
  if is_root; then
    QUADLET_FILE=$INSTALL_ROOT/etc/containers/systemd/custos.container
    SYSCTL="systemctl"
    WANTED_BY=multi-user.target
  else
    QUADLET_FILE=${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd/custos.container
    SYSCTL="systemctl --user"
    WANTED_BY=default.target
  fi
}

# --- instalaciones que ya existen ---------------------------------------------------------------
docker_installed() { have docker && docker container inspect "$CONTAINER_NAME" >/dev/null 2>&1; }
podman_installed() { [ -f "$QUADLET_FILE" ]; }
direct_installed() { [ -f "$INSTALL_ROOT/etc/systemd/system/custos.service" ] || [ -e "$INSTALL_ROOT/usr/local/bin/custos" ]; }

# Dos Custos a la vez se pelearían por el puerto: cambiar de modo exige desinstalar primero.
check_conflicts() {
  local other
  for other in docker podman direct; do
    [ "$other" != "$MODE" ] || continue
    if "${other}_installed"; then
      die "Ya hay una instalación de Custos en modo $other. Para cambiar de modo ejecuta primero ./install.sh --uninstall y luego vuelve a lanzar el instalador (los datos no se migran entre modos)."
    fi
  done
}

# Modo de la instalación existente, para --update. Sin instalación o sin configuración no hay nada
# que conservar: se aborta antes de que el flujo normal pregunte o genere una contraseña.
detect_mode() {
  local m found=""
  for m in docker podman direct; do
    if "${m}_installed"; then found="$found $m"; fi
  done
  case $found in
    " docker"|" podman"|" direct") MODE=${found# } ;;
    "") die "No se encontró una instalación de Custos. Si la instalaste con sudo, ejecuta sudo ./update.sh" ;;
    *) die "Hay varias instalaciones de Custos ($found ): desinstala las que sobren con ./install.sh --uninstall" ;;
  esac
  [ -f "$ENV_FILE" ] || die "No se encontró la configuración de Custos ($ENV_FILE_REAL). Si la instalaste con sudo, ejecuta sudo ./update.sh"
}

# --- menú -------------------------------------------------------------------------------------
choose_mode() {
  local dv pv dnote pnote snote choice tries=0
  dv=$(docker_version)
  pv=$(podman_version)
  dnote="(no encontrado)"; [ -z "$dv" ] || dnote="(detectado $dv)"
  pnote="(no encontrado)"; [ -z "$pv" ] || pnote="(detectado $pv)"
  if systemd_available; then snote="(servicio systemd)"; else snote="(sin systemd: solo instala el binario)"; fi
  say "¿Cómo quieres instalar Custos?"
  printf '  1) %-26s %s\n' "Docker" "$dnote"
  printf '  2) %-26s %s\n' "Podman" "$pnote"
  printf '  3) %-26s %s\n' "Directo en el servidor" "$snote"
  while :; do
    tries=$((tries + 1))
    [ "$tries" -le 5 ] || die "Demasiados intentos. Indica el modo con --mode docker|podman|direct."
    ask choice "Elige 1, 2 o 3"
    case $choice in
      1)
        if [ -z "$dv" ]; then
          warn "Docker no está instalado. Instálalo (https://docs.docker.com/engine/install/) o elige otra opción."
          continue
        fi
        MODE=docker; return 0 ;;
      2)
        if [ -z "$pv" ]; then
          warn "Podman no está instalado. Instálalo (https://podman.io/docs/installation) o elige otra opción."
          continue
        fi
        MODE=podman; return 0 ;;
      3) MODE=direct; return 0 ;;
      *) warn "Opción no válida: '$choice'." ;;
    esac
  done
}

# --- contraseña -------------------------------------------------------------------------------
password_ok() {
  local p=$1
  if [ ${#p} -lt 8 ]; then PW_ERR="La contraseña debe tener al menos 8 caracteres."; return 1; fi
  if [ ${#p} -gt 128 ]; then PW_ERR="La contraseña no puede pasar de 128 caracteres."; return 1; fi
  case $p in
    *[!$PW_CHARS]*) PW_ERR="La contraseña solo puede llevar letras, números y . _ @ % + : , = / ! -"; return 1 ;;
  esac
  return 0
}

generate_password() {
  local pw
  pw=$( { LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 20; } || true )
  [ ${#pw} -eq 20 ] || die "No se pudo generar una contraseña aleatoria."
  ADMIN_PASSWORD=$pw
  PASSWORD_GENERATED=1
}

read_password_file() {
  local line=""
  [ -r "$PASSWORD_FILE" ] || die "No se puede leer el archivo de contraseña: $PASSWORD_FILE"
  IFS= read -r line < "$PASSWORD_FILE" || true
  ADMIN_PASSWORD=${line%$'\r'}
}

resolve_password() {
  local p1 p2 tries=0
  if [ -n "$PASSWORD_FILE" ]; then read_password_file; fi
  if [ -n "$ADMIN_PASSWORD" ]; then
    password_ok "$ADMIN_PASSWORD" || die "$PW_ERR"
    return 0
  fi
  if [ "$ASSUME_YES" = 1 ]; then generate_password; return 0; fi
  while :; do
    tries=$((tries + 1))
    [ "$tries" -le 5 ] || die "Demasiados intentos con la contraseña."
    ask_secret p1 "Contraseña para el usuario $ADMIN_USER (Enter para generar una aleatoria)"
    if [ -z "$p1" ]; then generate_password; return 0; fi
    if ! password_ok "$p1"; then warn "$PW_ERR"; continue; fi
    ask_secret p2 "Repite la contraseña"
    if [ "$p1" != "$p2" ]; then warn "Las contraseñas no coinciden."; continue; fi
    ADMIN_PASSWORD=$p1
    return 0
  done
}

# --- puerto -----------------------------------------------------------------------------------
port_in_use() {
  have ss || return 1
  [ -n "$(ss -Hltn "sport = :$1" 2>/dev/null || true)" ]
}

resolve_port() {
  local answer tries=0
  if [ "$PORT_ARG_SET" = 1 ] || [ "$ASSUME_YES" = 1 ]; then return 0; fi
  while :; do
    tries=$((tries + 1))
    [ "$tries" -le 5 ] || die "Demasiados intentos con el puerto."
    ask answer "Puerto del panel" "$DEFAULT_PORT"
    if valid_port "$answer"; then PORT=$answer; return 0; fi
    port_error "$answer"
  done
}

# --- archivo de entorno -----------------------------------------------------------------------
env_get() { # env_get CLAVE
  [ -f "$ENV_FILE" ] || return 0
  sed -n "s/^$1=//p" "$ENV_FILE" | head -n 1
}

env_unset() { # env_unset CLAVE
  local tmp
  tmp=$(mktemp "${TMPDIR:-/tmp}/custos-env.XXXXXX")
  grep -v "^$1=" "$ENV_FILE" > "$tmp" || true
  cat "$tmp" > "$ENV_FILE"   # `cat >` conserva el dueño y los permisos del archivo
  rm -f "$tmp"
}

env_set() { # env_set CLAVE VALOR
  env_unset "$1"
  printf '%s=%s\n' "$1" "$2" >> "$ENV_FILE"
}

env_content() {
  printf 'CUSTOS_PORT=%s\n' "$PORT"
  if [ -n "$ADMIN_PASSWORD" ]; then printf 'CUSTOS_ADMIN_PASSWORD=%s\n' "$ADMIN_PASSWORD"; fi
}

# --- ejecución con --dry-run --------------------------------------------------------------------
run() {
  if [ "$DRY_RUN" = 1 ]; then
    printf '  [simulación] %s\n' "$*"
    return 0
  fi
  printf '→ %s\n' "$*"
  "$@"
}

write_file() { # write_file DESTINO MODO   (el contenido llega por la entrada estándar)
  local dest=$1 mode=$2
  if [ "$DRY_RUN" = 1 ]; then
    printf '  [simulación] escribiría %s (modo %s):\n' "$dest" "$mode"
    sed -e 's/^\(CUSTOS_ADMIN_PASSWORD=\).*/\1********/' -e 's/^/      | /'
    return 0
  fi
  mkdir -p "$(dirname "$dest")"
  ( umask 077; cat > "$dest" )
  chmod "$mode" "$dest"
}

# Con una instalación previa se conservan puerto y datos y no se pregunta nada más.
resolve_config() {
  local saved
  if [ -f "$ENV_FILE" ]; then
    EXISTING=1
    say "Se encontró una instalación anterior ($ENV_FILE_REAL): se conservan sus datos y su configuración."
    saved=$(env_get CUSTOS_PORT)
    if [ "$PORT_ARG_SET" = 0 ]; then
      if [ -n "$saved" ]; then PORT=$saved; fi
    elif [ "$DRY_RUN" = 0 ]; then
      env_set CUSTOS_PORT "$PORT"
    fi
    ADMIN_PASSWORD=""
    return 0
  fi
  resolve_port
  resolve_password
  if port_in_use "$PORT"; then
    warn "El puerto $PORT parece ocupado: Custos no arrancará mientras otro programa lo use."
  fi
}

write_env_file() {
  if [ "$EXISTING" = 1 ]; then return 0; fi
  env_content | write_file "$ENV_FILE" 600
}

# --- imagen de contenedor (Docker y Podman) ---------------------------------------------------
IMAGE_REF=""
fetch_image() { # fetch_image MOTOR ETIQUETA_LOCAL
  if [ -n "$IMAGE" ]; then
    run "$1" pull "$IMAGE"
    IMAGE_REF=$IMAGE
  elif in_repo; then
    run "$1" build -t "$2" "$SCRIPT_DIR"
    IMAGE_REF=$2
  else
    die "Custos todavía no tiene versiones publicadas: ejecuta el instalador desde el repositorio clonado, o indica --image (contenedor) o --release-url (binario)."
  fi
}

# Grupo dueño del socket. La imagen corre como un usuario sin privilegios y necesita ese grupo para leerlo.
socket_gid() {
  local g=""
  if have stat; then g=$(stat -c %g "$1" 2>/dev/null || true); fi
  case $g in ''|*[!0-9]*) g=$2 ;; esac
  printf '%s' "$g"
}

SOCKET_NOTE="El socket se monta en solo lectura, pero eso no limita la API: quien llega al socket controla el motor de contenedores. Custos solo lee."

install_docker() {
  local sock=$INSTALL_ROOT/var/run/docker.sock
  local -a sock_args=()
  fetch_image docker "$LOCAL_TAG"
  write_env_file
  if [ -e "$sock" ]; then
    # shellcheck disable=SC2034  # sock_args se usa más abajo
    sock_args=(-v /var/run/docker.sock:/var/run/docker.sock:ro --group-add "$(socket_gid "$sock" 999)")
    say "Aviso: $SOCKET_NOTE"
  else
    warn "No se encontró /var/run/docker.sock: sin él Custos no puede vigilar contenedores ni medir su consumo."
  fi
  if docker_installed; then run docker rm -f "$CONTAINER_NAME"; fi
  run docker run -d --name "$CONTAINER_NAME" --restart unless-stopped --network host \
    --security-opt label=disable --env-file "$ENV_FILE" \
    -v "$VOLUME_NAME:/data" -v /proc:/host/proc:ro -v /:/host/root:ro \
    ${sock_args[@]+"${sock_args[@]}"} "$IMAGE_REF"
}

# --- binario para el modo directo ---------------------------------------------------------------
cleanup() { if [ -n "$TMP_DIR" ]; then rm -rf "$TMP_DIR"; fi; }

# Comprueba la cabecera ELF: 64 bits, little endian y e_machine de la arquitectura pedida. Evita
# instalar como servicio un bin/custos compilado en macOS o para otra arquitectura.
elf_matches() { # elf_matches ARCHIVO ARQ
  local hex machine
  [ -f "$1" ] || return 1
  hex=$(od -An -tx1 -N20 "$1" 2>/dev/null | tr -d ' \n')
  [ ${#hex} -eq 40 ] || return 1
  [ "${hex:0:8}" = 7f454c46 ] || return 1
  [ "${hex:8:2}" = 02 ] || return 1
  [ "${hex:10:2}" = 01 ] || return 1
  machine=${hex:36:4}
  case $2 in
    amd64) [ "$machine" = 3e00 ] ;;
    arm64) [ "$machine" = b700 ] ;;
    *) return 1 ;;
  esac
}

fetch() { # fetch URL DESTINO
  if have curl; then
    curl -fsSL -o "$2" "$1"
  elif have wget; then
    wget -qO "$2" "$1"
  else
    die "Hace falta curl o wget para descargar Custos."
  fi
}

sha256_of() {
  if have sha256sum; then
    sha256sum "$1" | awk '{print $1}'
  elif have shasum; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    die "Hace falta sha256sum o shasum para verificar la descarga."
  fi
}

# Baja el .tar.gz y SHA256SUMS, comprueba la suma y extrae el binario. Nada se instala hasta aquí.
download_release() {
  local base=${RELEASE_URL%/} name expected actual
  name=custos_linux_$ARCH.tar.gz
  TMP_DIR=$(mktemp -d "${TMPDIR:-/tmp}/custos-install.XXXXXX")
  BIN_SRC=$TMP_DIR/custos
  if [ "$DRY_RUN" = 1 ]; then
    printf '  [simulación] descargaría %s/%s y %s/SHA256SUMS, comprobaría la suma SHA-256 y extraería custos\n' "$base" "$name" "$base"
    return 0
  fi
  say "→ Descargando $base/$name"
  fetch "$base/$name" "$TMP_DIR/$name" || die "No se pudo descargar $base/$name"
  fetch "$base/SHA256SUMS" "$TMP_DIR/SHA256SUMS" || die "No se pudo descargar $base/SHA256SUMS"
  expected=$(awk -v f="$name" '{ n = $2; sub(/^\*/, "", n); if (n == f) { print $1; exit } }' "$TMP_DIR/SHA256SUMS")
  [ -n "$expected" ] || die "SHA256SUMS no incluye $name."
  actual=$(sha256_of "$TMP_DIR/$name")
  [ "$expected" = "$actual" ] || die "La descarga está dañada o alterada: no coincide la suma SHA-256 de $name."
  tar -xzf "$TMP_DIR/$name" -C "$TMP_DIR" custos || die "No se pudo extraer el binario de $name."
  elf_matches "$BIN_SRC" "$ARCH" || die "El binario descargado no es un ejecutable de Linux $ARCH."
}

# Con sudo se compila como el dueño del clon, igual que git en update.sh.
build_binary() {
  if ! is_root || [ -z "${SUDO_USER:-}" ]; then
    run make -C "$SCRIPT_DIR" build
    return
  fi
  local d
  # Las versiones anteriores compilaban como root: sin devolver esos archivos, make fallaría.
  for d in bin web/dist web/node_modules internal/webui/dist; do
    if [ -e "$SCRIPT_DIR/$d" ]; then run chown -R "$SUDO_USER:" "$SCRIPT_DIR/$d"; fi
  done
  # sudo cambia el PATH: se conserva el que ya encontró go, node y pnpm.
  run sudo -H -u "$SUDO_USER" env "PATH=$PATH" make -C "$SCRIPT_DIR" build
}

# Dentro del repositorio: compila si hay herramientas (para no instalar un bin/custos viejo) y, si no,
# usa bin/custos solo cuando es un ejecutable de esta arquitectura.
local_binary() {
  local missing="" t
  BIN_SRC=$SCRIPT_DIR/bin/custos
  if have go && have node && have pnpm && have make; then
    build_binary
    [ "$DRY_RUN" = 0 ] || return 0
  else
    for t in go node pnpm make; do have "$t" || missing="$missing $t"; done
    [ -e "$BIN_SRC" ] || die "No hay un binario de Custos que instalar. Faltan para compilarlo:$missing. Instálalos y vuelve a ejecutar, o usa el modo Docker o Podman."
  fi
  elf_matches "$BIN_SRC" "$ARCH" || die "$BIN_SRC no es un ejecutable de Linux $ARCH (¿se compiló en otro sistema?). Compílalo en este servidor con make build, o usa el modo Docker o Podman."
}

get_binary() {
  if [ -n "$RELEASE_URL" ]; then
    download_release
  elif in_repo; then
    local_binary
  else
    die "Custos todavía no tiene versiones publicadas: ejecuta el instalador desde el repositorio clonado, o indica --release-url (binario) o --image (contenedor)."
  fi
}

require_direct() {
  is_root || die "El modo directo necesita permisos de administrador: ejecuta sudo ./install.sh --mode direct"
}

unit_content() {
  cat <<UNIT
[Unit]
Description=Custos, panel de monitorización
After=network-online.target
Wants=network-online.target

[Service]
User=$SERVICE_USER
Group=$SERVICE_USER
EnvironmentFile=$ENV_FILE_REAL
Environment=CUSTOS_DATA_DIR=$DATA_DIR
ExecStart=$BIN_PATH
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ReadWritePaths=$DATA_DIR

[Install]
WantedBy=multi-user.target
UNIT
}

install_direct() {
  local nologin
  get_binary   # antes de tocar nada del sistema: si falla, no queda nada a medias
  if ! id -u "$SERVICE_USER" >/dev/null 2>&1; then
    nologin=$(command -v nologin || printf '/usr/sbin/nologin')
    run useradd --system --no-create-home --home-dir "$DATA_DIR" --shell "$nologin" "$SERVICE_USER"
  fi
  run install -d -m 0755 "$INSTALL_ROOT${BIN_PATH%/*}"
  run install -m 0755 "$BIN_SRC" "$INSTALL_ROOT$BIN_PATH"
  run install -d -m 0700 "$INSTALL_ROOT$DATA_DIR"
  run chown "$SERVICE_USER:$SERVICE_USER" "$INSTALL_ROOT$DATA_DIR"
  write_env_file
  # El servicio (y quien lo arranque a mano como ese usuario) lee su propia configuración.
  run chown "$SERVICE_USER:$SERVICE_USER" "$ENV_FILE"
  if systemd_available; then
    unit_content | write_file "$INSTALL_ROOT/etc/systemd/system/custos.service" 644
    run systemctl daemon-reload
    run systemctl enable custos.service
    run systemctl restart custos.service
  else
    MANUAL_START=1
  fi
}

# Socket de la API de Podman (compatible con la de Docker) y su grupo, o vacío si no está activo.
PODMAN_SOCK=""
PODMAN_SOCK_GROUP=""
find_podman_socket() {
  local sock
  if is_root; then sock=/run/podman/podman.sock; else sock=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock; fi
  if [ -e "$INSTALL_ROOT$sock" ]; then
    PODMAN_SOCK=$sock
    # Rootless: el grupo del dueño no existe dentro del contenedor, así que se conservan los grupos del usuario.
    if is_root; then PODMAN_SOCK_GROUP=$(socket_gid "$INSTALL_ROOT$sock" 0); else PODMAN_SOCK_GROUP=keep-groups; fi
    say "Aviso: $SOCKET_NOTE"
  else
    warn "No está activo el socket de Podman: sin él Custos no puede vigilar contenedores ni medir su consumo. Actívalo con: $SYSCTL enable --now podman.socket y vuelve a ejecutar el instalador."
  fi
}

quadlet_content() {
  local sock_lines=""
  if [ -n "$PODMAN_SOCK" ]; then
    sock_lines="Volume=$PODMAN_SOCK:/var/run/docker.sock:ro
GroupAdd=$PODMAN_SOCK_GROUP
"
  fi
  cat <<UNIT
[Unit]
Description=Custos, panel de monitorización
After=network-online.target
Wants=network-online.target

[Container]
ContainerName=$CONTAINER_NAME
Image=$IMAGE_REF
Network=host
# El contenedor lee / y /proc del servidor: reetiquetarlos para SELinux cambiaría todo el sistema.
SecurityLabelDisable=true
EnvironmentFile=$ENV_FILE_REAL
Volume=$VOLUME_NAME:/data
Volume=/proc:/host/proc:ro
Volume=/:/host/root:ro
${sock_lines}
[Service]
Restart=always

[Install]
WantedBy=$WANTED_BY
UNIT
}

install_podman() {
  fetch_image podman "localhost/$LOCAL_TAG"
  write_env_file
  find_podman_socket
  quadlet_content | write_file "$QUADLET_FILE" 644
  if ! is_root; then run loginctl enable-linger "$(id -un)"; fi
  # shellcheck disable=SC2086  # SYSCTL son dos palabras a propósito
  run $SYSCTL daemon-reload
  # shellcheck disable=SC2086
  run $SYSCTL restart custos.service
}

# --- comprobación y resumen -------------------------------------------------------------------
http_get() {
  if have curl; then
    curl -fsS --max-time 3 "$1"
  elif have wget; then
    wget -qO- -T 3 "$1"
  else
    return 127
  fi
}

healthcheck() {
  local tries=${CUSTOS_HEALTH_TRIES:-30} i=0 body
  if [ "$DRY_RUN" = 1 ] || [ "$MANUAL_START" = 1 ]; then HEALTH=skipped; return 0; fi
  if ! have curl && ! have wget; then
    HEALTH=skipped
    warn "No hay curl ni wget: no se pudo comprobar que Custos arrancó."
    return 0
  fi
  while [ "$i" -lt "$tries" ]; do
    if body=$(http_get "http://127.0.0.1:$PORT/api/auth/state" 2>/dev/null); then
      HEALTH=ok
      case $body in
        *'"setup_required":false'*) SETUP_DONE=1 ;;
      esac
      return 0
    fi
    i=$((i + 1))
    sleep 1
  done
  HEALTH=fail
}

# La contraseña del archivo solo sirve para el primer arranque: una vez creado el administrador
# Custos la ignora, así que se quita para no dejarla en disco.
forget_password() {
  [ "$HEALTH" = ok ] || return 0
  [ -n "$(env_get CUSTOS_ADMIN_PASSWORD)" ] || return 0
  if [ "$SETUP_DONE" = 1 ]; then
    env_unset CUSTOS_ADMIN_PASSWORD
    say "Se quitó la contraseña inicial de $ENV_FILE_REAL: ya existe el usuario $ADMIN_USER."
  else
    warn "Custos responde pero todavía pide crear el administrador; la contraseña inicial sigue en $ENV_FILE_REAL."
  fi
}

server_address() {
  local ip
  ip=$( { hostname -I 2>/dev/null || true; } | awk '{print $1}')
  printf '%s' "${ip:-localhost}"
}

logs_hint() {
  case $MODE in
    docker) printf 'docker logs -f %s' "$CONTAINER_NAME" ;;
    podman)
      if is_root; then printf 'journalctl -u custos -f'; else printf 'journalctl --user -u custos -f'; fi ;;
    direct)
      if [ "$MANUAL_START" = 0 ]; then printf 'journalctl -u custos -f'; fi ;;
  esac
}

print_summary() {
  say ""
  if [ "$DRY_RUN" = 1 ]; then
    say "Simulación terminada: no se ha cambiado nada."
    return 0
  fi
  if [ "$HEALTH" = fail ]; then
    warn "Custos no respondió en http://127.0.0.1:$PORT tras esperar. Revisa los logs: $(logs_hint)"
    if [ -n "$(env_get CUSTOS_ADMIN_PASSWORD)" ]; then
      warn "La contraseña inicial sigue en $ENV_FILE_REAL y se aplicará en el próximo arranque correcto."
    fi
  elif [ "$MANUAL_START" = 1 ]; then
    if [ "$UPDATE" = 1 ]; then
      say "Se instaló la versión nueva, pero este servidor no usa systemd: si Custos está corriendo, sigue con la anterior."
      say "Detén ese proceso y vuelve a arrancarlo como el usuario $SERVICE_USER, leyendo su configuración:"
    else
      say "Custos está instalado, pero este servidor no usa systemd y no se ha arrancado."
      say "Arráncalo como el usuario $SERVICE_USER, leyendo su configuración:"
    fi
    say "  sudo -u $SERVICE_USER sh -c 'set -a; . $ENV_FILE_REAL; set +a; CUSTOS_DATA_DIR=$DATA_DIR exec $BIN_PATH'"
    if [ -n "$(env_get CUSTOS_ADMIN_PASSWORD)" ]; then
      say "La contraseña inicial queda en $ENV_FILE_REAL hasta el primer arranque; bórrala de ahí cuando ya puedas entrar."
    fi
  elif [ "$UPDATE" = 1 ]; then
    say "Custos está actualizado."
  else
    say "Custos está instalado."
  fi
  say ""
  say "  Panel:       http://$(server_address):$PORT"
  if [ "$EXISTING" = 1 ]; then
    say "  Usuario:     el de la instalación anterior"
  elif [ "$PASSWORD_GENERATED" = 1 ]; then
    say "  Usuario:     $ADMIN_USER"
    say "  Contraseña:  $ADMIN_PASSWORD   (generada: anótala, no se volverá a mostrar)"
  else
    say "  Usuario:     $ADMIN_USER"
    say "  Contraseña:  (la que indicaste)"
  fi
  say ""
  say "Siguientes pasos:"
  if [ -n "$(logs_hint)" ]; then say "  Ver los logs:  $(logs_hint)"; fi
  if [ "$MODE" = direct ]; then say "  Actualizar:    sudo ./update.sh"; else say "  Actualizar:    ./update.sh"; fi
  say "  Desinstalar:   ./install.sh --uninstall   (conserva los datos; añade --purge para borrarlos)"
  say "Custos no guarda una contraseña recuperable: si pierdes la del administrador hay que borrar los datos."
  say "No lo expongas a internet: pensado para la red local o una VPN."
}

# --- desinstalar ------------------------------------------------------------------------------
confirm_purge() {
  local answer
  if [ "$ASSUME_YES" = 1 ]; then return 0; fi
  warn "--purge borra los datos de Custos (usuarios, sesiones y configuración) y no se puede deshacer."
  ask answer "Escribe 'sí' para confirmar"
  case $answer in
    sí|Sí|SÍ|si|Si|SI) return 0 ;;
  esac
  die "No se borró nada."
}

uninstall_direct() {
  if systemd_available; then
    run systemctl disable --now custos.service || true
  fi
  run rm -f "$INSTALL_ROOT/etc/systemd/system/custos.service"
  if systemd_available; then run systemctl daemon-reload; fi
  run rm -f "$INSTALL_ROOT$BIN_PATH"
  if [ "$PURGE" = 1 ]; then
    run rm -rf "$INSTALL_ROOT$DATA_DIR"
    if id -u "$SERVICE_USER" >/dev/null 2>&1; then run userdel "$SERVICE_USER" || true; fi
  fi
}

uninstall_docker() {
  run docker rm -f "$CONTAINER_NAME"
  if [ "$PURGE" = 1 ]; then run docker volume rm "$VOLUME_NAME" || true; fi
}

uninstall_podman() {
  # shellcheck disable=SC2086  # SYSCTL son dos palabras a propósito
  run $SYSCTL stop custos.service || true
  run rm -f "$QUADLET_FILE"
  # shellcheck disable=SC2086
  run $SYSCTL daemon-reload
  run podman rm -f "$CONTAINER_NAME" || true
  if [ "$PURGE" = 1 ]; then run podman volume rm "$VOLUME_NAME" || true; fi
}

do_uninstall() {
  local has_direct=0 has_docker=0 has_podman=0
  if direct_installed; then has_direct=1; fi
  if docker_installed; then has_docker=1; fi
  if podman_installed; then has_podman=1; fi
  if [ $((has_direct + has_docker + has_podman)) -eq 0 ]; then
    say "No se encontró ninguna instalación de Custos."
    return 0
  fi
  if [ "$has_direct" = 1 ] && ! is_root; then
    die "Para desinstalar el modo directo hacen falta permisos de administrador: ejecuta sudo ./install.sh --uninstall"
  fi
  if [ "$PURGE" = 1 ]; then confirm_purge; fi
  if [ "$has_direct" = 1 ]; then uninstall_direct; fi
  if [ "$has_docker" = 1 ]; then uninstall_docker; fi
  if [ "$has_podman" = 1 ]; then uninstall_podman; fi
  if [ "$PURGE" = 1 ]; then
    run rm -f "$ENV_FILE"
    say "Custos se desinstaló y se borraron sus datos."
  else
    say "Custos se desinstaló. Se conservaron los datos y la configuración ($ENV_FILE_REAL)."
    say "Para borrarlos también: ./install.sh --uninstall --purge"
  fi
}

# --- principal --------------------------------------------------------------------------------
main() {
  trap cleanup EXIT
  parse_args "$@"
  if [ "$SHOW_HELP" = 1 ]; then usage; exit 0; fi
  validate_args
  check_platform
  set_paths
  setup_input
  set_podman_paths

  if [ "$UNINSTALL" = 1 ]; then do_uninstall; exit 0; fi

  if [ "$UPDATE" = 1 ]; then ASSUME_YES=1; detect_mode; fi

  if [ -z "$MODE" ]; then
    if [ "$ASSUME_YES" = 1 ]; then die "Con --yes hay que indicar --mode docker|podman|direct."; fi
    choose_mode
  fi

  case $MODE in
    docker) require_docker ;;
    podman) require_podman ;;
    direct) require_direct ;;
  esac
  check_conflicts

  resolve_config

  case $MODE in
    docker) install_docker ;;
    podman) install_podman ;;
    direct) install_direct ;;
  esac

  healthcheck
  forget_password
  print_summary
  [ "$HEALTH" != fail ] || exit 1
}

main "$@"
