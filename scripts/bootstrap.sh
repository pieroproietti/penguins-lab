#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib/common.sh
source "$SCRIPT_DIR/lib/common.sh"

# Pacchetti .deb comuni a tutte le architetture (estratti in runtime/ senza root,
# per evitare conflitti con pve-qemu-kvm su host Proxmox)
COMMON_DEB_PACKAGES=(
  qemu-system-data
  seabios
  ipxe-qemu
  libblkio1
  libcapstone5
  libdaxctl1
  libndctl6
  libpmem1
  libvdeplug2t64
)

usage() {
  cat <<EOF
Uso: ./lab bootstrap <arch|all>

Scarica i pacchetti .deb ufficiali Debian (senza privilegi di root) ed estrae
eseguibili QEMU, librerie condivise e firmware UEFI template in ./runtime/.

Architetture configurate: $(list_archs | tr '\n' ' ')
EOF
}

copy_first_candidate() {
  local extract_dir="$1"
  local dest_file="$2"
  shift 2
  local rel

  for rel in "$@"; do
    if [ -e "$extract_dir/$rel" ]; then
      cp -Lf "$extract_dir/$rel" "$dest_file"
      return 0
    fi
  done

  echo "ERRORE: nessun file firmware trovato tra i candidati attesi:" >&2
  for rel in "$@"; do
    echo "  - $rel" >&2
  done
  echo "File .fd presenti nell'estrazione:" >&2
  find "$extract_dir" -name '*.fd' >&2 || true
  return 1
}

bootstrap_one_arch() {
  local arch="$1"
  load_arch "$arch"

  echo "============================================================"
  echo "==> Bootstrap architettura: ${arch} (${ARCH_DESC})"
  echo "============================================================"

  mkdir -p \
    "$RUNTIME_DIR/bin" \
    "$RUNTIME_DIR/lib" \
    "$RUNTIME_DIR/share/qemu" \
    "$RUNTIME_DIR/firmware"

  _BOOTSTRAP_WORK_DIR="$(mktemp -d "$RUNTIME_DIR/.bootstrap-${arch}.XXXXXX")"
  local work_dir="$_BOOTSTRAP_WORK_DIR"
  trap 'rm -rf "${_BOOTSTRAP_WORK_DIR:-}"' EXIT

  local debs_to_fetch=("${COMMON_DEB_PACKAGES[@]}" "${DEB_PACKAGES[@]}")

  echo "==> Download pacchetti .deb (${debs_to_fetch[*]})..."
  (
    cd "$work_dir"
    apt download "${debs_to_fetch[@]}"
  )

  local extract_dir="$work_dir/_extract"
  mkdir -p "$extract_dir"

  echo "==> Estrazione archivi .deb..."
  local deb
  for deb in "$work_dir"/*.deb; do
    dpkg-deb -x "$deb" "$extract_dir"
  done

  # 1. Eseguibile QEMU specifico dell'architettura
  if [ ! -f "$extract_dir/usr/bin/$QEMU_BIN" ]; then
    echo "ERRORE: binario $QEMU_BIN non trovato nei pacchetti estratti." >&2
    return 1
  fi
  cp -f "$extract_dir/usr/bin/$QEMU_BIN" "$RUNTIME_DIR/bin/$QEMU_BIN"
  chmod +x "$RUNTIME_DIR/bin/$QEMU_BIN"

  # 2. Librerie condivise dell'host (preservando symlink .so e sottodirectory come vdeplug/)
  local host_multiarch
  host_multiarch="$(dpkg-architecture -qDEB_HOST_MULTIARCH 2>/dev/null || echo "x86_64-linux-gnu")"
  if [ -d "$extract_dir/usr/lib/$host_multiarch" ]; then
    cp -a "$extract_dir/usr/lib/$host_multiarch/." "$RUNTIME_DIR/lib/"
  fi

  # 3. Dati condivisi QEMU (ROM iPXE, keymap, VGABIOS, SeaBIOS)
  if [ -d "$extract_dir/usr/share/qemu" ]; then
    cp -a "$extract_dir/usr/share/qemu/." "$RUNTIME_DIR/share/qemu/"
  fi
  if [ -d "$extract_dir/usr/share/seabios" ]; then
    cp -a "$extract_dir/usr/share/seabios/." "$RUNTIME_DIR/share/qemu/"
  fi

  # 4. Hook post-estrazione specifico dell'architettura (es. OpenSBI su riscv64)
  if declare -F arch_post_extract >/dev/null; then
    arch_post_extract "$extract_dir" "$RUNTIME_DIR"
  fi

  # 5. Firmware UEFI: codice read-only + template NVRAM pulito
  echo "==> Installazione template firmware UEFI in runtime/firmware/..."
  copy_first_candidate "$extract_dir" "$RUNTIME_DIR/firmware/$UEFI_CODE" "${EXTRACT_UEFI_CODE_CANDIDATES[@]}"
  copy_first_candidate "$extract_dir" "$RUNTIME_DIR/firmware/$UEFI_VARS_TEMPLATE" "${EXTRACT_UEFI_VARS_CANDIDATES[@]}"

  # 6. Verifica versione e risoluzione librerie dinamiche
  echo "==> Verifica binario e librerie dinamiche..."
  LD_LIBRARY_PATH="$RUNTIME_DIR/lib" "$RUNTIME_DIR/bin/$QEMU_BIN" --version | head -n 1

  local missing
  missing="$(LD_LIBRARY_PATH="$RUNTIME_DIR/lib" ldd "$RUNTIME_DIR/bin/$QEMU_BIN" | grep "not found" || true)"
  if [ -n "$missing" ]; then
    echo "ATTENZIONE: librerie condivise mancanti per $QEMU_BIN:" >&2
    echo "$missing" >&2
    return 1
  fi

  rm -rf "$work_dir"
  _BOOTSTRAP_WORK_DIR=""

  echo "==> OK: runtime '${arch}' pronto!"
  echo "    - Binario:  runtime/bin/$QEMU_BIN"
  echo "    - UEFI RO:  runtime/firmware/$UEFI_CODE"
  echo "    - UEFI NVR: runtime/firmware/$UEFI_VARS_TEMPLATE"
}

TARGET="${1:-}"
case "$TARGET" in
  ""|-h|--help)
    usage
    [ -z "$TARGET" ] && exit 1 || exit 0
    ;;
  all|--all)
    for a in $(list_archs); do
      bootstrap_one_arch "$a"
    done
    ;;
  *)
    bootstrap_one_arch "$TARGET"
    ;;
esac
