# Penguins Lab

**Proxmox VE-style multi-architecture QEMU/KVM orchestrator** designed for testing and developing [`penguins-eggs`](https://github.com/pieroproietti/penguins-eggs). Written in **pure Go** with zero Node.js/npm dependencies, no database, and Web UI assets fully embedded (`//go:embed`) into a single static `lab` binary.

## Architectural Principles

- **Single static binary (`lab`)** (`CGO_ENABLED=0`) bundling both the CLI and the built-in Web UI.
- **Unified core (`internal/config`, `internal/vm`, `internal/setup`)** shared 1:1 between the CLI and the REST API with zero duplicated logic.
- **Conflict-free symmetry with Proxmox VE**:
  - VMID range **`01–99`** (formatted `%02d`, leaving `100+` to Proxmox VE):
    - `10–19` → `amd64` (`x86_64`) — `q35` + OVMF UEFI
    - `20–29` → `arm64` (`aarch64`) — `virt` + `cortex-a72` / `host` + AAVMF UEFI
    - `30–39` → `loong64` (`loongarch64`) — `virt` + `la464` / `host` + LoongArch64 UEFI
    - `40–49` → `riscv64` — `virt,acpi=off` + `rv64` / `host` + OpenSBI + RISC-V UEFI
  - Deterministic, collision-free ports per VMID, bound strictly to **`127.0.0.1`** by default: **SSH `127.0.0.1:(2200 + vmid)`** (`2201–2299`), **SPICE `127.0.0.1:(5900 + vmid)`** (`5901–5999`), and **`0600` QMP Unix domain sockets** (`run/<vmid>.qmp`).
  - Default Web UI address bound strictly to **`127.0.0.1:7006`** (Proxmox VE uses `8006`), never `0.0.0.0`.
  - Automatic Proxmox VE host guard in `lab setup <arch>`: extracts missing `.deb` packages into the isolated runtime `/usr/lib/penguins-lab/runtime/` without modifying `pve-qemu-kvm`.
- **Automatic native KVM + TCG fallback**: enables `-enable-kvm -cpu host` whenever `runtime.GOARCH` matches the guest architecture and `/dev/kvm` is accessible R/W; falls back to TCG emulation for cross-architecture guests.
- **FHS runtime resolution**: prioritizes `/usr/lib/penguins-lab/runtime/` (isolated) with transparent fallback to Debian system packages.

## Build, `lab-setup-<arch>` Installer, FHS Uninstall & Tests

Following the `penguins-eggs` distribution workflow, `penguins-lab` uses UTC CalVer timestamp tags (`vYYYY-MM-DD-HHMM`, e.g. `v2026-12-28-0745`) injected into `lab` via Go `-ldflags`, producing per-architecture tarballs, self-contained static installers (`lab-setup-<version>-<arch>`), and `SHA256SUMS`:

```bash
make build              # build ./lab for the current host (-ldflags="-s -w" + CalVer version)
make build-all          # cross-compile lab-amd64, lab-arm64, lab-riscv64, lab-loong64
make setup              # build static installer ./lab-setup-<host_arch> (or TARGET_ARCH=arm64)
make setup-all          # build lab-setup-amd64, lab-setup-arm64, lab-setup-riscv64, lab-setup-loong64
make release            # package tarballs, lab-setup-<version>-<arch> installers, and SHA256SUMS in dist/
make release-dry-run    # run vet + tests + multi-arch release build + version & SHA256SUMS verification
make tag                # create local annotated CalVer tag (vYYYY-MM-DD-HHMM) ready to push
make test               # run all unit tests (go test -count=1 ./...)

# FHS installation via self-contained installer
sudo ./lab-setup-amd64              # installs /usr/local/bin/lab, /usr/lib/penguins-lab/{archs,runtime},
                                    # prepares /var/lib/penguins-lab/{qemu-server,vms,run} for SUDO_USER, and checks ISO dir
sudo ./lab-setup-amd64 -y           # also installs any missing host packages automatically
sudo ./lab-setup-amd64 --no-prerequisites

# Uninstallation (identical behavior from both `lab` and `lab-setup-<arch>`)
sudo lab uninstall                  # stops web daemon, removes binary, completions, and /usr/lib/penguins-lab/ (keeps VMs & ISOs)
sudo lab uninstall --purge          # also removes /var/lib/penguins-lab/ and ~/.local/share/penguins-lab/ (with prompt; NEVER touches /var/lib/vz/template/iso/)
sudo ./lab-setup-amd64 uninstall
sudo ./lab-setup-amd64 uninstall --purge
```

### FHS Directory Layout & Path Resolution

1. **Standard FHS layout**:
   - Binary: `/usr/local/bin/lab` (fallback `/usr/bin/lab`) and shell completions in `/usr/share/bash-completion/completions/lab`, `/usr/local/share/zsh/site-functions/_lab`, `/usr/share/fish/vendor_completions.d/lab.fish`.
   - Static assets: `/usr/lib/penguins-lab/archs/` and `/usr/lib/penguins-lab/runtime/`.
   - ISO images: `/var/lib/vz/template/iso/` (fallback `<data_dir>/iso/` or `PENGUINS_LAB_ISO_DIR`).
   - VM configurations and disks: `/var/lib/penguins-lab/qemu-server/<vmid>.conf`, `/var/lib/penguins-lab/vms/<vmid>/{disk.qcow2,nvram.fd}`, and `/var/lib/penguins-lab/run/`.
2. `--home <path>` or `PENGUINS_LAB_HOME`: explicit data directory override (e.g. for isolated tests).

## CLI Commands

Every VM command accepts `<target>` either as **`<vmid>`** (e.g. `10` or `01`) or as **`<arch> <name>`** (e.g. `amd64 eggs` or `loongarch64 test`):

```bash
# Check Debian packages and /dev/kvm (or install missing requirements)
lab setup --check
sudo lab setup -y

# Create a VM (auto-assigns the first free VMID in the architecture's range; default name vm-<vmid>, default 16G disk)
sudo lab create amd64 eggs
sudo lab create amd64 --name debian-trixie
sudo lab create riscv64 test --vmid 42 --iso iso/egg-riscv64.iso

# Modify VM name or options (Proxmox VE 'qm set' style; --name works live or offline)
sudo lab set 10 --name penguins-dev
sudo lab set 10 --delete name          # resets name to vm-10
sudo lab set 10 --cores 6 --memory 8G
lab config 10                          # display qemu-server/10.conf ('qm config' style)

# List all VMs (columns: VMID, ARCH, NAME, STATUS, ACCEL, SSH, SPICE)
lab list

# Start, reboot, or stop a VM
sudo lab start 10 --iso iso/egg-amd64.iso
sudo lab reboot 10
sudo lab stop 10
sudo lab stop 10 --force

# Graphical SPICE connection (.vv, default) or SSH
lab connect 10
lab connect ssh 10

# Permanently delete a VM
sudo lab destroy 10
sudo lab destroy riscv64 test --yes

# Start/stop the Proxmox VE-style Web UI daemon on http://127.0.0.1:7006 (run/web.pid, run/web.log)
sudo lab start
sudo lab stop

# Or run the Web UI in the foreground on http://127.0.0.1:7006 (for debugging)
lab web

# Explicit bind override if ever needed (never listens on all interfaces by default)
sudo lab start --bind 127.0.0.1:7006
lab web --host 127.0.0.1 --port 7006

# Remote access via SSH tunnel (Web UI, SPICE, and VM SSH bind strictly to 127.0.0.1 by default)
ssh -L <port>:127.0.0.1:<port> <user>@<host>
ssh -L 7006:127.0.0.1:7006 <user>@<host>

# Generate or install shell completions (bash, zsh, fish)
source <(lab completion bash)
sudo lab completion --install

# Uninstall lab from the system (--purge also removes VMs and data, preserving /var/lib/vz/template/iso/)
sudo lab uninstall
sudo lab uninstall --purge
```
