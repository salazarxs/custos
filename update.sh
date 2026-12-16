#!/usr/bin/env bash
# Actualiza Custos: baja el código nuevo y reinstala en el mismo modo, sin preguntar nada.
# Conserva puerto, contraseña y datos. Con modo directo o Podman como root: sudo ./update.sh
set -euo pipefail
cd "$(dirname "$0")"
# Con sudo, git corre como el dueño del clon para que .git no quede en manos de root.
as_user=()
if [ "$(id -u)" = 0 ] && [ -n "${SUDO_USER:-}" ]; then as_user=(sudo -u "$SUDO_USER"); fi
"${as_user[@]+"${as_user[@]}"}" git pull --ff-only || { echo "Error: no se pudo bajar el código nuevo (¿hay cambios locales o no hay red?)." >&2; exit 1; }
exec ./install.sh --update "$@"
