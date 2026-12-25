#!/usr/bin/env bash
# Libreria di funzioni condivise per penguins-lab

LAB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ARCHS_DIR="$LAB_DIR/archs"
PROFILES_DIR="$LAB_DIR/profiles"
RUNTIME_DIR="$LAB_DIR/runtime"
VMS_DIR="$LAB_DIR/vms"
RUN_DIR="$LAB_DIR/run"

list_archs() {
  local d
  for d in "$ARCHS_DIR"/*/; do
    [ -f "${d}arch.conf" ] || continue
    basename "$d"
  done
}

list_profiles() {
  local f name
  for f in "$PROFILES_DIR"/*.conf; do
    [ -f "$f" ] || continue
    name="$(basename "$f" .conf)"
    [ "$name" = "default" ] && continue
    echo "$name"
  done
}

reset_arch_vars() {
  unset ARCH_DESC QEMU_BIN MACHINE CPU SSH_PORT VNC_DISPLAY
  unset UEFI_CODE UEFI_VARS_TEMPLATE CDROM_BUS
  EXTRA_QEMU_ARGS=()
  DEB_PACKAGES=()
  EXTRACT_UEFI_CODE_CANDIDATES=()
  EXTRACT_UEFI_VARS_CANDIDATES=()
  unset -f arch_post_extract 2>/dev/null || true
}

load_arch() {
  local arch="$1"
  local conf="$ARCHS_DIR/$arch/arch.conf"
  if [ ! -f "$conf" ]; then
    echo "ERRORE: architettura sconosciuta '$arch'." >&2
    echo "Architetture disponibili: $(list_archs | tr '\n' ' ')" >&2
    return 1
  fi
  reset_arch_vars
  CDROM_BUS="virtio-scsi"
  # shellcheck source=/dev/null
  source "$conf"
}

load_profile() {
  local profile="$1"
  local default_conf="$PROFILES_DIR/default.conf"
  local profile_conf="$PROFILES_DIR/${profile}.conf"

  unset PROFILE_DESC AUTO_CREATE PROTECT_RESET
  # shellcheck source=/dev/null
  source "$default_conf"

  if [ ! -f "$profile_conf" ]; then
    echo "ERRORE: profilo sconosciuto '$profile'." >&2
    echo "Profili disponibili: $(list_profiles | tr '\n' ' ')" >&2
    return 1
  fi
  # shellcheck source=/dev/null
  source "$profile_conf"
}

vnc_port_for_display() {
  local display="$1"
  echo $((5900 + display))
}

# Restituisce 0 e stampa il PID se l'istanza QEMU per <arch> è attiva, altrimenti 1
get_running_pid() {
  local arch="$1"
  local pidfile="$RUN_DIR/${arch}.pid"
  local pid=""

  if [ -f "$pidfile" ]; then
    pid="$(tr -d '[:space:]' < "$pidfile" 2>/dev/null || true)"
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      echo "$pid"
      return 0
    fi
    rm -f "$pidfile" "$RUN_DIR/${arch}.state"
  fi

  # Fallback: controlla processi avviati da questo runtime
  if [ -n "${QEMU_BIN:-}" ]; then
    local pattern="(^|/)${QEMU_BIN}([[:space:]]|$).*${LAB_DIR}"
    pid="$(pgrep -f "$pattern" | head -n 1 || true)"
    if [ -n "$pid" ]; then
      echo "$pid"
      return 0
    fi
  fi

  return 1
}

get_active_profile() {
  local arch="$1"
  local statefile="$RUN_DIR/${arch}.state"
  if [ -f "$statefile" ]; then
    awk -F= '$1=="PROFILE" {print $2}' "$statefile"
  fi
}

is_runtime_ready() {
  local arch="$1"
  load_arch "$arch" >/dev/null 2>&1 || return 1
  [ -x "$RUNTIME_DIR/bin/$QEMU_BIN" ] &&
    [ -f "$RUNTIME_DIR/firmware/$UEFI_CODE" ] &&
    [ -f "$RUNTIME_DIR/firmware/$UEFI_VARS_TEMPLATE" ]
}

resolve_iso_path() {
  local iso_arg="$1"
  local caller_pwd="$2"

  if [ -f "$caller_pwd/$iso_arg" ]; then
    realpath "$caller_pwd/$iso_arg"
  elif [ -f "$iso_arg" ]; then
    realpath "$iso_arg"
  elif [ -f "$LAB_DIR/$iso_arg" ]; then
    realpath "$LAB_DIR/$iso_arg"
  elif [ -f "$LAB_DIR/iso/$iso_arg" ]; then
    realpath "$LAB_DIR/iso/$iso_arg"
  else
    return 1
  fi
}
