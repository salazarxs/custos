#!/usr/bin/env bash
# Pruebas de install.sh. No tocan el sistema: cada prueba ejecuta el instalador en un directorio
# temporal con comandos falsos (docker, podman, systemctl, useradd...) como ÚNICO contenido del PATH.
# Compatible con bash 3.2 (el de macOS): sin arrays asociativos, mapfile ni ${var,,}.
#
#   scripts/test-install.sh            todas las pruebas
#   scripts/test-install.sh t_nombre   solo las pruebas cuyo nombre contenga el texto
set -u

ROOT_DIR=$(cd "$(dirname "$0")/.." && pwd)
TMP_BASE=${TMPDIR:-/tmp}
TMP_ROOT=$(mktemp -d "${TMP_BASE%/}/custos-install-test.XXXXXX")  # sin "//": el instalador normaliza las rutas
TEST_FAILS="$TMP_ROOT/fails"
trap 'rm -rf "$TMP_ROOT"' EXIT

# Que nada del entorno de quien ejecuta las pruebas se cuele en el instalador.
unset CUSTOS_ADMIN_PASSWORD CUSTOS_RELEASE_URL CUSTOS_IMAGE CUSTOS_HEALTH_TRIES XDG_CONFIG_HOME INSTALL_ROOT

# ---------------------------------------------------------------------------------------------
# Arnés
# ---------------------------------------------------------------------------------------------

# Comandos reales que el instalador puede usar. Todo lo demás (docker, podman, systemctl, go...)
# existe solo si la prueba lo crea, así "no está instalado" es real.
REAL_TOOLS="cat chmod cp dirname basename grep sed awk tr head tail od mktemp rm mv mkdir rmdir tar gzip ls wc cut sort touch install ln readlink tee date env sha256sum shasum"

SB=""
CALLS=""
OUT=""
RC=0
STDIN_FILE=""

sb_init() {
  SB=$(mktemp -d "$TMP_ROOT/sb.XXXXXX")
  mkdir -p "$SB/bin" "$SB/home" "$SB/root" "$SB/work"
  CALLS="$SB/calls.log"
  OUT="$SB/out.log"
  : > "$CALLS"
  local t p
  # Lo que existe en un servidor normal: repositorio clonado, systemd, Docker y Podman.
  for t in $(ls "$STUB_DIR"); do ln -s "$STUB_DIR/$t" "$SB/bin/$t"; done
  for t in $REAL_TOOLS; do
    [ ! -e "$SB/bin/$t" ] || continue
    p=$(command -v "$t" 2>/dev/null) || continue
    ln -s "$p" "$SB/bin/$t"
  done
  ln -s "$(command -v curl)" "$SB/bin/curl.real"
  cp "$ROOT_DIR/install.sh" "$SB/work/install.sh" 2>/dev/null
  sb_systemd
  sb_docker_socket
  sb_repo
}

# Los comandos falsos de uso común se crean UNA vez y cada sandbox los enlaza: en macOS la primera
# ejecución de un script recién creado tarda ~1 s, y recrearlos en cada prueba multiplicaba la suite.
STUB_DIR="$TMP_ROOT/stubs"
STUB_TARGET=""

stub() { # stub NOMBRE  (el cuerpo llega por stdin)
  local dir=${STUB_TARGET:-$SB/bin}
  cat > "$dir/$1"
  chmod +x "$dir/$1"
}

make_shared_stubs() {
  mkdir -p "$STUB_DIR"
  STUB_TARGET=$STUB_DIR
  stub_basics
  stub_docker
  stub_podman
  # En macOS shasum es un envoltorio de Perl que falla si se ejecuta por un enlace simbólico.
  if [ -z "$(command -v sha256sum)" ] && [ -n "$(command -v shasum)" ]; then
    printf '#!/bin/sh\nexec "%s" "$@"\n' "$(command -v shasum)" | stub shasum
  fi
  STUB_TARGET=""
}

stub_basics() {
  stub uname <<'EOF'
#!/bin/sh
case "$1" in
  -s) echo "${STUB_OS:-Linux}" ;;
  -m) echo "${STUB_ARCH:-x86_64}" ;;
esac
EOF
  stub id <<'EOF'
#!/bin/sh
case "$*" in
  "-u") echo "${STUB_UID:-0}" ;;
  "-un") echo tester ;;
  "-u custos") if [ "${STUB_USER_EXISTS:-0}" = 1 ]; then echo 998; exit 0; fi; exit 1 ;;
  *) exit 0 ;;
esac
EOF
  stub sleep <<'EOF'
#!/bin/sh
exit 0
EOF
  stub hostname <<'EOF'
#!/bin/sh
echo "192.168.1.50 "
EOF
  stub ss <<'EOF'
#!/bin/sh
echo "ss $*" >> "$CALLS"
[ -n "${STUB_PORT_BUSY:-}" ] && echo "LISTEN 0 4096 0.0.0.0:$STUB_PORT_BUSY 0.0.0.0:*"
exit 0
EOF
  local c
  for c in chown useradd userdel loginctl systemctl; do
    stub "$c" <<'EOF'
#!/bin/sh
echo "$(basename "$0") $*" >> "$CALLS"
exit 0
EOF
  done
  stub curl <<'EOF'
#!/bin/sh
# La comprobación de salud va a 127.0.0.1; cualquier otra URL (file://) usa el curl real.
for a in "$@"; do
  case "$a" in
    http://127.0.0.1:*)
      echo "curl $*" >> "$CALLS"
      [ "${STUB_HEALTH_RC:-0}" != 0 ] && exit "$STUB_HEALTH_RC"
      body=${STUB_HEALTH_BODY:-}
      [ -n "$body" ] || body='{"setup_required":false,"authenticated":false}'
      echo "$body"
      exit 0 ;;
  esac
done
exec "$(dirname "$0")/curl.real" "$@"
EOF
}

stub_docker() {
  stub docker <<'EOF'
#!/bin/sh
echo "docker $*" >> "$CALLS"
case "$1" in
  --version) echo "Docker version 28.2.2, build deadbee"; exit 0 ;;
  info) exit "${STUB_DOCKER_INFO:-0}" ;;
  container) [ "$2" = inspect ] && exit "${STUB_DOCKER_HAS:-1}" ;;
  volume) [ "$2" = inspect ] && exit "${STUB_DOCKER_VOLUME:-1}" ;;
esac
exit 0
EOF
}

stub_podman() {
  stub podman <<'EOF'
#!/bin/sh
echo "podman $*" >> "$CALLS"
case "$1" in
  --version) echo "podman version ${STUB_PODMAN_VERSION:-4.9.3}"; exit 0 ;;
esac
exit 0
EOF
}

sb_systemd() { mkdir -p "$SB/root/run/systemd/system"; }
# El socket de Docker existe en un servidor normal (un archivo basta: el instalador solo mira si está).
sb_docker_socket() { mkdir -p "$SB/root/var/run"; : > "$SB/root/var/run/docker.sock"; }
sb_no_systemd() { rm -rf "$SB/root/run"; }
sb_remove() { rm -f "$SB/bin/$1"; }
sb_repo() { mkdir -p "$SB/work/cmd/custos"; : > "$SB/work/go.mod"; : > "$SB/work/Dockerfile"; }
sb_outside_repo() { rm -rf "$SB/work/cmd" "$SB/work/go.mod" "$SB/work/Dockerfile"; }

# Binario con la cabecera ELF de Linux para la arquitectura dada (amd64 o arm64).
make_elf() { # make_elf ARQ DESTINO
  mkdir -p "$(dirname "$2")"
  case "$1" in
    amd64) printf '\177ELF\002\001\001\000\000\000\000\000\000\000\000\000\002\000\076\000' > "$2" ;;
    arm64) printf '\177ELF\002\001\001\000\000\000\000\000\000\000\000\000\002\000\267\000' > "$2" ;;
  esac
  printf 'cuerpo-del-binario' >> "$2"
  chmod +x "$2"
}

# Binario de macOS (Mach-O): no sirve en Linux.
make_macho() {
  mkdir -p "$(dirname "$1")"
  printf '\317\372\355\376\007\000\000\001\003\000\000\000\002\000\000\000' > "$1"
  chmod +x "$1"
}

feed() { # feed "texto con \n"  → lo que el instalador lee como respuestas
  STDIN_FILE="$SB/stdin"
  printf "$1" > "$STDIN_FILE"
}

run_install() {
  (
    cd "$SB/home" || exit 1
    export CALLS INSTALL_ROOT="$SB/root" HOME="$SB/home" CUSTOS_HEALTH_TRIES=2
    PATH="$SB/bin" "$BASH" "$SB/work/install.sh" "$@" < "${STDIN_FILE:-/dev/null}" > "$OUT" 2>&1
  )
  RC=$?
}

# --- aserciones -------------------------------------------------------------------------------
fail() { printf '    %s\n' "$*" >> "$TEST_FAILS"; }
assert_rc() { [ "$RC" -eq "$1" ] || fail "código de salida $RC, esperaba $1"; }
assert_fails() { [ "$RC" -ne 0 ] || fail "esperaba un error y salió con 0"; }
assert_out() { grep -qF -- "$1" "$OUT" || fail "la salida no contiene: $1"; }
assert_not_out() { ! grep -qF -- "$1" "$OUT" || fail "la salida contiene: $1"; }
assert_calls() { grep -qF -- "$1" "$CALLS" || fail "no se llamó a: $1"; }
assert_not_calls() { ! grep -qF -- "$1" "$CALLS" || fail "se llamó a: $1"; }
assert_file() { [ -f "$1" ] || fail "no existe el archivo $1"; }
assert_dir() { [ -d "$1" ] || fail "no existe la carpeta $1"; }
assert_no_file() { [ ! -e "$1" ] || fail "existe $1 y no debería"; }
assert_file_has() { grep -qF -- "$2" "$1" 2>/dev/null || fail "$1 no contiene: $2"; }
assert_file_lacks() { [ -f "$1" ] || { fail "no existe $1"; return; }; ! grep -qF -- "$2" "$1" || fail "$1 contiene: $2"; }
assert_perms() {
  local got
  got=$(ls -ld "$1" 2>/dev/null | cut -c1-10)
  [ "$got" = "$2" ] || fail "permisos de $1: '$got', esperaba $2"
}
assert_calls_re() { grep -qE -- "$1" "$CALLS" || fail "no se llamó a (regex): $1"; }
assert_same_file() { cmp -s "$1" "$2" || fail "$2 no es igual a $1"; }
count_in_out() { grep -cF -- "$1" "$OUT"; }

# Una versión publicada falsa: DIR/custos_linux_ARQ.tar.gz y DIR/SHA256SUMS. El binario original queda
# en DIR.stage/custos para comparar.
make_release() { # make_release DIR ARQ
  local dir=$1 arch=$2
  mkdir -p "$dir" "$dir.stage"
  make_elf "$arch" "$dir.stage/custos"
  tar -czf "$dir/custos_linux_$arch.tar.gz" -C "$dir.stage" custos
  (
    cd "$dir" || exit 1
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "custos_linux_$arch.tar.gz"; else shasum -a 256 "custos_linux_$arch.tar.gz"; fi > SHA256SUMS
  )
}

ENV_ROOT() { echo "$SB/root/etc/custos/custos.env"; }
ENV_USER() { echo "$SB/home/.config/custos/custos.env"; }

# Contraseña generada que el instalador muestra en el resumen ("  Contraseña:  XXXX ...").
generated_password() { sed -n 's/^ *Contraseña: *\([A-Za-z0-9]*\).*/\1/p' "$OUT" | head -n 1; }

# ---------------------------------------------------------------------------------------------
# Grupo A: opciones, plataforma, menú, puerto
# ---------------------------------------------------------------------------------------------
t_help_shows_usage() {
  run_install --help
  assert_rc 0
  assert_out "Uso: install.sh"
  assert_out "--mode"
  assert_out "--admin-password-file"
  assert_out "--uninstall"
}

t_help_works_outside_linux() {
  export STUB_OS=Darwin
  run_install --help
  assert_rc 0
  assert_out "Uso: install.sh"
}

t_darwin_is_rejected() {
  export STUB_OS=Darwin
  run_install --mode docker --yes
  assert_fails
  assert_out "Custos se instala en Linux"
  assert_out "Darwin"
  assert_not_calls "docker"
}

t_unsupported_arch_is_rejected() {
  export STUB_ARCH=riscv64
  run_install --mode docker --yes
  assert_fails
  assert_out "Arquitectura no soportada: riscv64"
}

t_invalid_mode_is_rejected() {
  run_install --mode kubernetes --yes
  assert_fails
  assert_out "Modo no válido: kubernetes"
}

t_unknown_option_is_rejected() {
  run_install --foo
  assert_fails
  assert_out "Opción desconocida: --foo"
}

t_option_without_value_is_rejected() {
  run_install --mode
  assert_fails
  assert_out "Falta el valor de --mode"
}

t_purge_requires_uninstall() {
  run_install --purge --mode docker
  assert_fails
  assert_out "--purge solo se usa junto a --uninstall"
}

t_no_mode_and_no_input_fails_with_hint() {
  run_install
  assert_fails
  assert_out "--mode"
}

t_yes_without_mode_fails() {
  run_install --yes
  assert_fails
  assert_out "Con --yes hay que indicar --mode"
}

t_menu_shows_detected_versions() {
  run_install
  assert_out "¿Cómo quieres instalar Custos?"
  assert_out "Docker"
  assert_out "28.2.2"
  assert_out "Podman"
  assert_out "4.9.3"
  assert_out "Directo en el servidor"
}

t_menu_unavailable_option_explains_and_asks_again() {
  sb_remove docker
  feed '1\n'
  run_install
  assert_fails
  assert_out "Docker no está instalado"
  assert_out "(no encontrado)"
  [ "$(count_in_out 'Elige 1, 2 o 3')" -ge 2 ] || fail "no volvió a preguntar tras una opción no disponible"
}

t_menu_invalid_answer_asks_again() {
  feed 'x\n'
  run_install
  assert_fails
  assert_out "Opción no válida"
  [ "$(count_in_out 'Elige 1, 2 o 3')" -ge 2 ] || fail "no volvió a preguntar tras una respuesta inválida"
}

t_port_outside_range_or_not_a_number_is_rejected() {
  local p
  for p in 80 1023 65536 70000 abc 0 -5 ""; do
    run_install --mode docker --yes --port "$p"
    assert_fails
    assert_out "Puerto no válido"
  done
  assert_not_calls "docker run"
}

t_port_equals_form_works() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode=docker --yes --port=9123
  assert_rc 0
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9123"
}

# ---------------------------------------------------------------------------------------------
# Grupo B: contraseña, archivo de entorno, flujo de Docker, --dry-run
# ---------------------------------------------------------------------------------------------
t_docker_install_runs_the_expected_commands() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes --port 9000
  assert_rc 0
  assert_calls "docker build -t custos:local $SB/work"
  assert_calls "docker run -d --name custos --restart unless-stopped --network host --security-opt label=disable --env-file $(ENV_ROOT) -v custos-data:/data -v /proc:/host/proc:ro -v /:/host/root:ro -v /var/run/docker.sock:/var/run/docker.sock:ro --group-add 999 custos:local"
  assert_not_calls ":z"
  assert_out "quien llega al socket controla el motor de contenedores"
}

t_docker_uses_the_group_of_the_socket() {
  printf '#!/bin/sh\necho 131\n' | stub stat
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes
  assert_rc 0
  assert_calls "--group-add 131 custos:local"
}

t_docker_without_a_socket_installs_without_it_and_warns() {
  rm -f "$SB/root/var/run/docker.sock"
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes
  assert_rc 0
  assert_out "No se encontró /var/run/docker.sock"
  assert_not_calls "docker.sock"
  assert_calls "-v /:/host/root:ro custos:local"
}

t_docker_daemon_down_fails_before_building() {
  export STUB_DOCKER_INFO=1
  run_install --mode docker --yes
  assert_fails
  assert_out "El daemon de Docker no responde"
  assert_not_calls "docker build"
  assert_not_calls "docker run"
}

t_docker_missing_with_flag_fails() {
  sb_remove docker
  run_install --mode docker --yes
  assert_fails
  assert_out "Docker no está instalado"
}

t_env_file_is_private_and_has_the_port() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes --port 9000
  assert_file "$(ENV_ROOT)"
  assert_perms "$(ENV_ROOT)" "-rw-------"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9000"
}

t_default_port_is_8420() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=8420"
}

t_password_too_short_is_rejected() {
  export CUSTOS_ADMIN_PASSWORD='corta'
  run_install --mode docker --yes
  assert_fails
  assert_out "al menos 8 caracteres"
  assert_not_calls "docker run"
}

t_password_with_unsafe_characters_is_rejected() {
  local p
  for p in 'con espacio 1234' 'dolar$12345678' 'comilla"12345678' "simple'12345678" 'barra\12345678' 'almohadilla#12345678' 'tilde`12345678'; do
    export CUSTOS_ADMIN_PASSWORD="$p"
    run_install --mode docker --yes
    assert_fails
    assert_out "solo puede llevar"
  done
  assert_not_calls "docker run"
}

t_generated_password_is_shown_once() {
  run_install --mode docker --yes
  assert_rc 0
  local pw
  pw=$(generated_password)
  [ ${#pw} -eq 20 ] || fail "la contraseña generada tiene ${#pw} caracteres, esperaba 20 (salida: $(tail -n 12 "$OUT"))"
  [ "$(count_in_out "$pw")" -eq 1 ] || fail "la contraseña aparece $(count_in_out "$pw") veces en la salida, esperaba 1"
  assert_not_calls "$pw"
}

t_password_never_appears_on_a_command_line() {
  printf 'Fichero-Pass9\n' > "$SB/pw.txt"
  run_install --mode docker --yes --admin-password-file "$SB/pw.txt"
  assert_rc 0
  assert_not_calls "Fichero-Pass9"
  assert_not_out "Fichero-Pass9"
}

t_password_from_file_goes_to_the_env_file_until_first_start() {
  printf 'Fichero-Pass9\n' > "$SB/pw.txt"
  export STUB_HEALTH_RC=7
  run_install --mode docker --yes --admin-password-file "$SB/pw.txt"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD=Fichero-Pass9"
}

t_password_file_missing_fails() {
  run_install --mode docker --yes --admin-password-file "$SB/no-existe.txt"
  assert_fails
  assert_out "No se puede leer"
}

t_password_line_is_removed_once_the_admin_exists() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes
  assert_rc 0
  assert_file_lacks "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=8420"
  assert_out "Se quitó la contraseña inicial"
}

t_password_line_stays_when_custos_does_not_answer() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9' STUB_HEALTH_RC=7
  run_install --mode docker --yes
  assert_fails
  assert_out "Custos no respondió"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD=Una-clave-9"
}

t_password_line_stays_when_setup_is_still_required() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9' STUB_HEALTH_BODY='{"setup_required":true,"authenticated":false}'
  run_install --mode docker --yes
  assert_file_has "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD=Una-clave-9"
}

t_interactive_flow_asks_mode_port_and_password() {
  export STUB_HEALTH_RC=7
  feed '1\n9100\nAbcdefgh1\nAbcdefgh1\n'
  run_install
  assert_calls "docker run"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9100"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD=Abcdefgh1"
  assert_out "Puerto del panel [8420]"
}

t_interactive_empty_port_uses_the_default() {
  export STUB_HEALTH_RC=7
  feed '1\n\nAbcdefgh1\nAbcdefgh1\n'
  run_install
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=8420"
}

t_interactive_invalid_port_asks_again() {
  export STUB_HEALTH_RC=7
  feed '1\n99\n9100\nAbcdefgh1\nAbcdefgh1\n'
  run_install
  assert_out "Puerto no válido"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9100"
}

t_interactive_password_mismatch_asks_again() {
  export STUB_HEALTH_RC=7
  feed '1\n\nAbcdefgh1\nOtraClave99\nZyxwvuts2\nZyxwvuts2\n'
  run_install
  assert_out "Las contraseñas no coinciden"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD=Zyxwvuts2"
}

t_interactive_short_password_asks_again() {
  export STUB_HEALTH_RC=7
  feed '1\n\ncorta\nZyxwvuts2\nZyxwvuts2\n'
  run_install
  assert_out "al menos 8 caracteres"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD=Zyxwvuts2"
}

t_interactive_empty_password_generates_one() {
  feed '1\n\n\n'
  run_install
  assert_rc 0
  local pw
  pw=$(generated_password)
  [ ${#pw} -eq 20 ] || fail "no se generó una contraseña de 20 caracteres"
}

t_busy_port_only_warns() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9' STUB_PORT_BUSY=9000
  run_install --mode docker --yes --port 9000
  assert_rc 0
  assert_out "parece ocupado"
}

t_summary_has_url_and_next_steps() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes --port 9000
  assert_out "http://192.168.1.50:9000"
  assert_out "docker logs -f custos"
  assert_out "./install.sh --uninstall"
}

t_dry_run_executes_nothing() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --dry-run --mode docker --yes
  assert_rc 0
  assert_not_calls "docker run"
  assert_not_calls "docker build"
  assert_not_calls "docker rm"
  assert_no_file "$(ENV_ROOT)"
  assert_out "[simulación]"
  assert_out "docker run"
  assert_not_out "Una-clave-9"
}

# ---------------------------------------------------------------------------------------------
# Grupo C: reinstalar es actualizar; no mezclar modos
# ---------------------------------------------------------------------------------------------
t_reinstall_keeps_config_and_asks_nothing() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes --port 9000
  assert_rc 0
  unset CUSTOS_ADMIN_PASSWORD
  : > "$CALLS"
  export STUB_DOCKER_HAS=0
  run_install --mode docker --yes
  assert_rc 0
  assert_out "Se encontró una instalación anterior"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9000"
  assert_file_lacks "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD"
  assert_calls "docker rm -f custos"
  assert_calls "docker run -d --name custos"
  [ -z "$(generated_password)" ] || fail "en una reinstalación no debe generar otra contraseña"
}

t_update_detects_docker_and_keeps_config() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes --port 9000
  unset CUSTOS_ADMIN_PASSWORD
  : > "$CALLS"
  export STUB_DOCKER_HAS=0
  run_install --update
  assert_rc 0
  assert_out "Custos está actualizado"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9000"
  assert_calls "docker rm -f custos"
  assert_calls "docker run -d --name custos"
  [ -z "$(generated_password)" ] || fail "una actualización no debe generar contraseña"
}

t_update_detects_podman() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes --port 9000
  unset CUSTOS_ADMIN_PASSWORD
  : > "$CALLS"
  run_install --update
  assert_rc 0
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9000"
  assert_calls "systemctl restart custos.service"
}

t_update_detects_direct() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes --port 9000
  unset CUSTOS_ADMIN_PASSWORD
  printf 'version-nueva' >> "$SB/work/bin/custos"
  : > "$CALLS"
  run_install --update
  assert_rc 0
  assert_same_file "$SB/work/bin/custos" "$(BIN_DEST)"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9000"
  assert_calls "systemctl restart custos.service"
}

t_update_without_install_fails_with_hint() {
  run_install --update
  assert_fails
  assert_out "No se encontró una instalación de Custos"
  assert_out "sudo ./update.sh"
}

t_update_without_env_file_fails_instead_of_asking() {
  export STUB_DOCKER_HAS=0
  run_install --update
  assert_fails
  assert_out "No se encontró la configuración"
  assert_not_calls "docker run"
}

t_reinstall_with_new_port_updates_only_the_port() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes --port 9000
  unset CUSTOS_ADMIN_PASSWORD
  run_install --mode docker --yes --port 9100
  assert_rc 0
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9100"
  assert_file_lacks "$(ENV_ROOT)" "CUSTOS_PORT=9000"
  assert_perms "$(ENV_ROOT)" "-rw-------"
}

t_first_install_does_not_remove_anything() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode docker --yes
  assert_not_calls "docker rm"
}

t_conflict_direct_install_blocks_docker() {
  mkdir -p "$SB/root/etc/systemd/system"
  : > "$SB/root/etc/systemd/system/custos.service"
  run_install --mode docker --yes
  assert_fails
  assert_out "Ya hay una instalación de Custos en modo direct"
  assert_out "./install.sh --uninstall"
  assert_not_calls "docker build"
  assert_not_calls "docker run"
}

t_conflict_docker_container_blocks_podman() {
  export STUB_DOCKER_HAS=0
  run_install --mode podman --yes
  assert_fails
  assert_out "Ya hay una instalación de Custos en modo docker"
  assert_not_calls "podman build"
}

t_conflict_quadlet_blocks_docker() {
  mkdir -p "$SB/root/etc/containers/systemd"
  : > "$SB/root/etc/containers/systemd/custos.container"
  run_install --mode docker --yes
  assert_fails
  assert_out "Ya hay una instalación de Custos en modo podman"
  assert_not_calls "docker run"
}

t_conflict_is_detected_before_asking_questions() {
  export STUB_DOCKER_HAS=0
  feed '2\n'
  run_install
  assert_fails
  assert_out "Ya hay una instalación de Custos en modo docker"
  assert_not_out "Puerto del panel"
}

# ---------------------------------------------------------------------------------------------
# Grupo D: Podman con Quadlet
# ---------------------------------------------------------------------------------------------
QUADLET_ROOT() { echo "$SB/root/etc/containers/systemd/custos.container"; }
QUADLET_USER() { echo "$SB/home/.config/containers/systemd/custos.container"; }

t_podman_root_installs_a_system_quadlet() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes --port 9000
  assert_rc 0
  assert_calls "podman build -t localhost/custos:local $SB/work"
  local q; q=$(QUADLET_ROOT)
  assert_file "$q"
  assert_file_has "$q" "Image=localhost/custos:local"
  assert_file_has "$q" "ContainerName=custos"
  assert_file_has "$q" "Network=host"
  assert_file_has "$q" "SecurityLabelDisable=true"
  assert_file_has "$q" "EnvironmentFile=/etc/custos/custos.env"
  assert_file_has "$q" "Volume=custos-data:/data"
  assert_file_has "$q" "Volume=/proc:/host/proc:ro"
  assert_file_has "$q" "Volume=/:/host/root:ro"
  assert_file_has "$q" "Restart=always"
  assert_file_has "$q" "WantedBy=multi-user.target"
  assert_file_lacks "$q" ":z"
  assert_calls "systemctl daemon-reload"
  assert_calls "systemctl restart custos.service"
  assert_not_calls "loginctl"
  assert_perms "$(ENV_ROOT)" "-rw-------"
  assert_out "journalctl -u custos -f"
}

t_podman_root_mounts_the_podman_socket_when_active() {
  mkdir -p "$SB/root/run/podman"; : > "$SB/root/run/podman/podman.sock"
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes
  assert_rc 0
  local q; q=$(QUADLET_ROOT)
  assert_file_has "$q" "Volume=/run/podman/podman.sock:/var/run/docker.sock:ro"
  assert_file_has "$q" "GroupAdd=0"
  assert_out "quien llega al socket controla el motor de contenedores"
}

t_podman_without_the_socket_warns_how_to_enable_it() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes
  assert_rc 0
  assert_out "enable --now podman.socket"
  assert_file_lacks "$(QUADLET_ROOT)" "podman.sock"
  assert_file_lacks "$(QUADLET_ROOT)" "GroupAdd"
}

t_podman_rootless_uses_the_user_quadlet_and_linger() {
  export STUB_UID=1000 CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes
  assert_rc 0
  local q; q=$(QUADLET_USER)
  assert_file "$q"
  assert_file_has "$q" "EnvironmentFile=$(ENV_USER)"
  assert_file_has "$q" "WantedBy=default.target"
  assert_perms "$(ENV_USER)" "-rw-------"
  assert_calls "loginctl enable-linger tester"
  assert_calls "systemctl --user daemon-reload"
  assert_calls "systemctl --user restart custos.service"
  assert_no_file "$(QUADLET_ROOT)"
  assert_out "journalctl --user -u custos -f"
}

t_podman_older_than_4_4_is_rejected() {
  export STUB_PODMAN_VERSION=4.3.1
  run_install --mode podman --yes
  assert_fails
  assert_out "Quadlet necesita Podman 4.4 o superior (tienes 4.3.1)"
  assert_not_calls "podman build"
  assert_no_file "$(QUADLET_ROOT)"
}

t_podman_4_4_and_newer_are_accepted() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  local v
  for v in 4.4.0 4.9.3 5.0.0-dev 5.2.1 10.0.0; do
    export STUB_PODMAN_VERSION=$v
    run_install --mode podman --yes
    assert_rc 0
  done
}

t_podman_without_systemd_is_rejected() {
  sb_no_systemd
  run_install --mode podman --yes
  assert_fails
  assert_out "Podman con Quadlet necesita systemd"
  assert_not_calls "podman build"
}

t_podman_missing_is_rejected() {
  sb_remove podman
  run_install --mode podman --yes
  assert_fails
  assert_out "Podman no está instalado"
}

t_podman_from_the_menu() {
  export STUB_HEALTH_RC=7
  feed '2\n\n\n'
  run_install
  assert_file "$(QUADLET_ROOT)"
}

t_podman_with_image_pulls_instead_of_building() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes --image ghcr.io/ejemplo/custos:1
  assert_rc 0
  assert_calls "podman pull ghcr.io/ejemplo/custos:1"
  assert_not_calls "podman build"
  assert_file_has "$(QUADLET_ROOT)" "Image=ghcr.io/ejemplo/custos:1"
}

t_podman_dry_run_writes_nothing() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --dry-run --mode podman --yes
  assert_rc 0
  assert_no_file "$(QUADLET_ROOT)"
  assert_no_file "$(ENV_ROOT)"
  assert_not_calls "podman build"
  assert_not_calls "systemctl restart"
  assert_out "Image=localhost/custos:local"
}

# ---------------------------------------------------------------------------------------------
# Grupo E: directo en el servidor (systemd)
# ---------------------------------------------------------------------------------------------
UNIT_FILE() { echo "$SB/root/etc/systemd/system/custos.service"; }
BIN_DEST() { echo "$SB/root/usr/local/bin/custos"; }
DATA_DIR() { echo "$SB/root/var/lib/custos"; }

t_direct_requires_root() {
  export STUB_UID=1000
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  assert_fails
  assert_out "El modo directo necesita permisos de administrador"
  assert_out "sudo ./install.sh --mode direct"
  assert_not_calls "useradd"
  assert_no_file "$(BIN_DEST)"
}

t_direct_installs_binary_user_data_and_service() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes --port 9000
  assert_rc 0
  assert_calls_re 'useradd --system --no-create-home --home-dir /var/lib/custos --shell [^ ]+ custos$'
  assert_calls "chown custos:custos $(DATA_DIR)"
  assert_calls "chown custos:custos $(ENV_ROOT)"
  assert_same_file "$SB/work/bin/custos" "$(BIN_DEST)"
  assert_perms "$(BIN_DEST)" "-rwxr-xr-x"
  assert_perms "$(DATA_DIR)" "drwx------"
  assert_perms "$(ENV_ROOT)" "-rw-------"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9000"
  local u; u=$(UNIT_FILE)
  assert_perms "$u" "-rw-r--r--"
  assert_file_has "$u" "User=custos"
  assert_file_has "$u" "Group=custos"
  assert_file_has "$u" "EnvironmentFile=/etc/custos/custos.env"
  assert_file_has "$u" "Environment=CUSTOS_DATA_DIR=/var/lib/custos"
  assert_file_has "$u" "ExecStart=/usr/local/bin/custos"
  assert_file_has "$u" "Restart=on-failure"
  assert_file_has "$u" "NoNewPrivileges=true"
  assert_file_has "$u" "ProtectSystem=strict"
  assert_file_has "$u" "ReadWritePaths=/var/lib/custos"
  assert_file_has "$u" "WantedBy=multi-user.target"
  assert_calls "systemctl daemon-reload"
  assert_calls "systemctl enable custos.service"
  assert_calls "systemctl restart custos.service"
  assert_out "journalctl -u custos -f"
}

t_direct_does_not_recreate_an_existing_user() {
  export STUB_USER_EXISTS=1 CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  assert_rc 0
  assert_not_calls "useradd"
}

t_direct_from_the_menu() {
  export STUB_HEALTH_RC=7
  make_elf amd64 "$SB/work/bin/custos"
  feed '3\n\n\n'
  run_install
  assert_file "$(UNIT_FILE)"
}

t_direct_reinstall_replaces_the_binary_and_keeps_the_config() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes --port 9000
  unset CUSTOS_ADMIN_PASSWORD
  printf 'version-nueva' >> "$SB/work/bin/custos"
  : > "$CALLS"
  run_install --mode direct --yes
  assert_rc 0
  assert_out "Se encontró una instalación anterior"
  assert_same_file "$SB/work/bin/custos" "$(BIN_DEST)"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_PORT=9000"
  assert_calls "systemctl restart custos.service"
}

t_direct_without_systemd_installs_the_binary_and_explains_how_to_start() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  sb_no_systemd
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  assert_rc 0
  assert_file "$(BIN_DEST)"
  assert_no_file "$(UNIT_FILE)"
  assert_not_calls "systemctl"
  assert_not_calls "curl"
  assert_out "no usa systemd"
  assert_out "sudo -u custos sh -c"
  assert_file_has "$(ENV_ROOT)" "CUSTOS_ADMIN_PASSWORD=Una-clave-9"
}

t_update_direct_without_systemd_says_to_restart() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  sb_no_systemd
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  unset CUSTOS_ADMIN_PASSWORD
  run_install --update
  assert_rc 0
  assert_out "si Custos está corriendo, sigue con la anterior"
  assert_out "sudo -u custos sh -c"
}

t_direct_dry_run_writes_nothing() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf amd64 "$SB/work/bin/custos"
  run_install --dry-run --mode direct --yes
  assert_rc 0
  assert_no_file "$(BIN_DEST)"
  assert_no_file "$(UNIT_FILE)"
  assert_no_file "$(ENV_ROOT)"
  assert_no_file "$(DATA_DIR)"
  assert_not_calls "useradd"
  assert_not_calls "systemctl enable"
  assert_out "ExecStart=/usr/local/bin/custos"
}

t_direct_builds_with_make_when_the_tools_exist() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_macho "$SB/work/bin/custos"        # un bin/custos viejo, compilado en macOS
  local t
  for t in go node pnpm; do printf '#!/bin/sh\nexit 0\n' | stub "$t"; done
  stub make <<'EOF'
#!/bin/sh
echo "make $*" >> "$CALLS"
mkdir -p "$2/bin"
printf '\177ELF\002\001\001\000\000\000\000\000\000\000\000\000\002\000\076\000cuerpo-recien-compilado' > "$2/bin/custos"
EOF
  run_install --mode direct --yes
  assert_rc 0
  assert_calls "make -C $SB/work build"
  assert_file_has "$(BIN_DEST)" "cuerpo-recien-compilado"
}

t_direct_with_sudo_builds_as_the_clone_owner() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9' SUDO_USER=tester
  make_elf amd64 "$SB/work/bin/custos"
  local t
  for t in go node pnpm make; do printf '#!/bin/sh\nexit 0\n' | stub "$t"; done
  stub sudo <<'EOF'
#!/bin/sh
echo "sudo $*" >> "$CALLS"
EOF
  run_install --mode direct --yes
  unset SUDO_USER
  assert_rc 0
  assert_calls "chown -R tester: $SB/work/bin"
  assert_calls "sudo -H -u tester env PATH=$SB/bin make -C $SB/work build"
}

t_direct_rejects_a_macos_binary() {
  make_macho "$SB/work/bin/custos"
  run_install --mode direct --yes
  assert_fails
  assert_out "bin/custos no es un ejecutable de Linux amd64"
  assert_not_calls "useradd"
  assert_no_file "$(BIN_DEST)"
  assert_no_file "$(ENV_ROOT)"
}

t_direct_rejects_an_elf_for_another_architecture() {
  make_elf arm64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  assert_fails
  assert_out "bin/custos no es un ejecutable de Linux amd64"
  assert_no_file "$(BIN_DEST)"
}

t_direct_accepts_an_arm64_binary_on_arm64() {
  export STUB_ARCH=aarch64 CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf arm64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  assert_rc 0
  assert_file "$(BIN_DEST)"
}

t_direct_without_binary_or_tools_lists_what_is_missing() {
  run_install --mode direct --yes
  assert_fails
  assert_out "Faltan para compilarlo: go node pnpm make"
  assert_out "modo Docker o Podman"
}

t_direct_with_some_tools_lists_only_the_missing_ones() {
  printf '#!/bin/sh\nexit 0\n' | stub go
  run_install --mode direct --yes
  assert_fails
  assert_out "Faltan para compilarlo: node pnpm make"
}

t_conflict_docker_container_blocks_direct() {
  export STUB_DOCKER_HAS=0
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  assert_fails
  assert_out "Ya hay una instalación de Custos en modo docker"
  assert_not_calls "useradd"
}

# ---------------------------------------------------------------------------------------------
# Grupo F: fuera del repositorio (versiones publicadas) y verificación de la descarga
# ---------------------------------------------------------------------------------------------
t_outside_repo_without_source_fails_for_every_mode() {
  sb_outside_repo
  local m
  for m in docker podman direct; do
    run_install --mode "$m" --yes
    assert_fails
    assert_out "Custos todavía no tiene versiones publicadas"
  done
  assert_not_calls "docker run"
  assert_not_calls "useradd"
}

t_outside_repo_direct_downloads_verifies_and_installs() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  sb_outside_repo
  make_release "$SB/rel" amd64
  run_install --mode direct --yes --release-url "file://$SB/rel"
  assert_rc 0
  assert_same_file "$SB/rel.stage/custos" "$(BIN_DEST)"
  assert_perms "$(BIN_DEST)" "-rwxr-xr-x"
}

t_release_url_can_come_from_the_environment() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9' CUSTOS_RELEASE_URL="file://$SB/rel/"
  sb_outside_repo
  make_release "$SB/rel" amd64
  run_install --mode direct --yes
  assert_rc 0
  assert_same_file "$SB/rel.stage/custos" "$(BIN_DEST)"
}

t_release_uses_the_arm64_asset_on_arm64() {
  export STUB_ARCH=aarch64 CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  sb_outside_repo
  make_release "$SB/rel" arm64
  run_install --mode direct --yes --release-url "file://$SB/rel"
  assert_rc 0
  assert_same_file "$SB/rel.stage/custos" "$(BIN_DEST)"
}

t_release_wins_over_the_repo_when_asked() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf amd64 "$SB/work/bin/custos"
  make_release "$SB/rel" amd64
  run_install --mode direct --yes --release-url "file://$SB/rel"
  assert_rc 0
  assert_same_file "$SB/rel.stage/custos" "$(BIN_DEST)"
}

t_tampered_download_aborts_before_changing_anything() {
  sb_outside_repo
  make_release "$SB/rel" amd64
  printf 'MANIPULADO' >> "$SB/rel/custos_linux_amd64.tar.gz"
  run_install --mode direct --yes --release-url "file://$SB/rel"
  assert_fails
  assert_out "no coincide la suma SHA-256"
  assert_not_calls "useradd"
  assert_not_calls "systemctl"
  assert_no_file "$(BIN_DEST)"
  assert_no_file "$(ENV_ROOT)"
  assert_no_file "$(UNIT_FILE)"
}

t_release_missing_from_the_sums_file_aborts() {
  sb_outside_repo
  make_release "$SB/rel" amd64
  printf 'abc123  otro_archivo.tar.gz\n' > "$SB/rel/SHA256SUMS"
  run_install --mode direct --yes --release-url "file://$SB/rel"
  assert_fails
  assert_out "SHA256SUMS no incluye custos_linux_amd64.tar.gz"
  assert_no_file "$(BIN_DEST)"
}

t_unreachable_release_aborts() {
  sb_outside_repo
  mkdir -p "$SB/vacio"
  run_install --mode direct --yes --release-url "file://$SB/vacio"
  assert_fails
  assert_out "No se pudo descargar"
  assert_no_file "$(BIN_DEST)"
}

t_release_with_a_non_linux_binary_aborts() {
  sb_outside_repo
  mkdir -p "$SB/rel" "$SB/rel.stage"
  make_macho "$SB/rel.stage/custos"
  tar -czf "$SB/rel/custos_linux_amd64.tar.gz" -C "$SB/rel.stage" custos
  ( cd "$SB/rel" && { sha256sum custos_linux_amd64.tar.gz 2>/dev/null || shasum -a 256 custos_linux_amd64.tar.gz; } > SHA256SUMS )
  run_install --mode direct --yes --release-url "file://$SB/rel"
  assert_fails
  assert_out "no es un ejecutable de Linux amd64"
  assert_no_file "$(BIN_DEST)"
}

t_outside_repo_container_pulls_the_image() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  sb_outside_repo
  run_install --mode docker --yes --image ghcr.io/ejemplo/custos:1
  assert_rc 0
  assert_calls "docker pull ghcr.io/ejemplo/custos:1"
  assert_not_calls "docker build"
  assert_calls_re 'docker run .* ghcr\.io/ejemplo/custos:1$'
}

# ---------------------------------------------------------------------------------------------
# Grupo G: desinstalar
# ---------------------------------------------------------------------------------------------
install_direct_fixture() { # deja una instalación directa lista para desinstalar
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  make_elf amd64 "$SB/work/bin/custos"
  run_install --mode direct --yes
  unset CUSTOS_ADMIN_PASSWORD
  : > "$CALLS"
}

t_uninstall_with_nothing_installed_says_so() {
  run_install --uninstall
  assert_rc 0
  assert_out "No se encontró ninguna instalación de Custos"
}

t_uninstall_direct_keeps_the_data() {
  install_direct_fixture
  run_install --uninstall
  assert_rc 0
  assert_no_file "$(UNIT_FILE)"
  assert_no_file "$(BIN_DEST)"
  assert_dir "$(DATA_DIR)"
  assert_file "$(ENV_ROOT)"
  assert_calls "systemctl disable --now custos.service"
  assert_calls "systemctl daemon-reload"
  assert_not_calls "userdel"
  assert_out "--uninstall --purge"
}

t_uninstall_direct_requires_root() {
  install_direct_fixture
  export STUB_UID=1000
  run_install --uninstall
  assert_fails
  assert_out "sudo ./install.sh --uninstall"
  assert_file "$(UNIT_FILE)"
  assert_file "$(BIN_DEST)"
}

t_purge_direct_with_yes_removes_data_config_and_user() {
  install_direct_fixture
  export STUB_USER_EXISTS=1   # el useradd de la instalación lo habría creado
  run_install --uninstall --purge --yes
  assert_rc 0
  assert_no_file "$(UNIT_FILE)"
  assert_no_file "$(DATA_DIR)"
  assert_no_file "$(ENV_ROOT)"
  assert_calls "userdel custos"
}

t_purge_does_not_call_userdel_when_the_user_is_already_gone() {
  install_direct_fixture
  run_install --uninstall --purge --yes
  assert_rc 0
  assert_not_calls "userdel"
}

t_purge_asks_for_confirmation_and_aborts_on_anything_but_yes() {
  install_direct_fixture
  local answer
  for answer in 'no\n' '\n' 'quizás\n' 'y\n'; do
    feed "$answer"
    run_install --uninstall --purge
    assert_fails
    assert_out "No se borró nada"
    assert_file "$(UNIT_FILE)"
    assert_file "$(BIN_DEST)"
    assert_dir "$(DATA_DIR)"
    assert_file "$(ENV_ROOT)"
  done
  assert_not_calls "userdel"
}

t_purge_proceeds_when_the_answer_is_si() {
  install_direct_fixture
  feed 'sí\n'
  run_install --uninstall --purge
  assert_rc 0
  assert_no_file "$(DATA_DIR)"
  assert_no_file "$(UNIT_FILE)"
}

t_purge_without_a_terminal_and_without_yes_deletes_nothing() {
  install_direct_fixture
  run_install --uninstall --purge
  assert_fails
  assert_dir "$(DATA_DIR)"
  assert_file "$(UNIT_FILE)"
}

t_uninstall_docker_keeps_the_volume() {
  export STUB_DOCKER_HAS=0
  run_install --uninstall
  assert_rc 0
  assert_calls "docker rm -f custos"
  assert_not_calls "docker volume rm"
}

t_purge_docker_removes_the_volume_and_the_config() {
  export STUB_DOCKER_HAS=0
  mkdir -p "$SB/root/etc/custos"
  printf 'CUSTOS_PORT=8420\n' > "$(ENV_ROOT)"
  run_install --uninstall --purge --yes
  assert_rc 0
  assert_calls "docker rm -f custos"
  assert_calls "docker volume rm custos-data"
  assert_no_file "$(ENV_ROOT)"
}

t_uninstall_podman_removes_the_unit_and_keeps_the_volume() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes
  unset CUSTOS_ADMIN_PASSWORD
  : > "$CALLS"
  run_install --uninstall
  assert_rc 0
  assert_no_file "$(QUADLET_ROOT)"
  assert_calls "systemctl stop custos.service"
  assert_calls "systemctl daemon-reload"
  assert_calls "podman rm -f custos"
  assert_not_calls "podman volume rm"
}

t_purge_podman_removes_the_volume() {
  export CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes
  unset CUSTOS_ADMIN_PASSWORD
  run_install --uninstall --purge --yes
  assert_rc 0
  assert_calls "podman volume rm custos-data"
  assert_no_file "$(ENV_ROOT)"
}

t_uninstall_rootless_podman_uses_the_user_manager() {
  export STUB_UID=1000 CUSTOS_ADMIN_PASSWORD='Una-clave-9'
  run_install --mode podman --yes
  unset CUSTOS_ADMIN_PASSWORD
  : > "$CALLS"
  run_install --uninstall
  assert_rc 0
  assert_no_file "$(QUADLET_USER)"
  assert_calls "systemctl --user stop custos.service"
}

t_uninstall_dry_run_removes_nothing() {
  install_direct_fixture
  run_install --dry-run --uninstall --purge --yes
  assert_rc 0
  assert_file "$(UNIT_FILE)"
  assert_file "$(BIN_DEST)"
  assert_dir "$(DATA_DIR)"
  assert_not_calls "systemctl disable"
  assert_not_calls "userdel"
  assert_out "[simulación]"
}

# @@GRUPOS@@

# ---------------------------------------------------------------------------------------------
# Ejecución
# ---------------------------------------------------------------------------------------------
make_shared_stubs
PASS=0
FAIL=0
FILTER=${1:-}
for t in $(compgen -A function | grep '^t_' | sort); do
  case "$t" in *"$FILTER"*) ;; *) continue ;; esac
  : > "$TEST_FAILS"
  ( set +e; sb_init; "$t" )
  if [ -s "$TEST_FAILS" ]; then
    FAIL=$((FAIL + 1))
    printf 'FALLA %s\n' "$t"
    cat "$TEST_FAILS"
  else
    PASS=$((PASS + 1))
    printf 'ok    %s\n' "$t"
  fi
done
printf '\n%d pasaron, %d fallaron\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
