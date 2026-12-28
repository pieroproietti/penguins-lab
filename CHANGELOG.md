# Changelog

## Release Notes: penguins-lab v2026-12-28-0745 - 2026-12-28

First official CalVer release of **Penguins Lab (`lab`)**, a pure-Go, zero-dependency Proxmox VE-style multi-architecture QEMU/KVM orchestrator built for developing and testing [`penguins-eggs`](https://github.com/pieroproietti/penguins-eggs) across **`amd64`**, **`arm64`**, **`loong64`**, and **`riscv64`**.

### 🖥️ Proxmox VE-Style Embedded Web UI & REST API
* **Single Static Binary (`cmd/lab`, `internal/web/`)**: Bundles the full REST API and lightweight Proxmox VE-inspired Web UI directly into `lab` via `//go:embed` (`CGO_ENABLED=0`), requiring zero Node.js/npm dependencies and no external database.
* **Live Telemetry, Task Log & 13-Locale i18n (`internal/web/`, `internal/i18n/`)**: Dynamic `<hostname>: lab` browser title, host/guest CPU, RAM, disk, and uptime gauges, bottom Proxmox-style task drawer (`UPID:...`), one-click `.vv` SPICE console downloads, serial console log viewer, and 13 built-in locales (including RTL Persian).

### 🔒 Strict `127.0.0.1` Default Loopback Bindings & QMP Hardening
* **Loopback-Only Defaults (`internal/web/`, `internal/config/`, `internal/vm/`)**: The HTTP Web UI (`127.0.0.1:7006`), VM SLIRP SSH port forwards (`127.0.0.1:2201–2299`), and SPICE display servers (`127.0.0.1:5901–5999`) bind strictly to `127.0.0.1` by default—never `0.0.0.0`—with `-display none` preventing fallback VNC listeners. Explicit Web UI overrides remain available via `--bind`, `--host`, `--port`, or `PENGUINS_LAB_BIND`, with remote access documented via SSH port forwarding (`ssh -L <port>:127.0.0.1:<port> <user>@<host>`).
* **Restricted `0600` QMP Unix Sockets (`internal/vm/`, `internal/install/`)**: Enforces `0700` user-owned runtime directories (`run/`), spawns QEMU with `umask 0077`, and sets `0600` permissions on `<run>/<vmid>.qmp` sockets and serial console logs.

### 💿 Live QMP CD-ROM ISO Hot-Swap & Eject
* **Runtime ISO Insert, Swap & Eject (`internal/vm/qmp.go`, `internal/web/server.go`, `internal/cli/cli.go`)**: Attaches a persistent removable `cdrom0` drive and QMP Unix socket (`run/<vmid>.qmp`) to every VM across all four architectures, supporting live CD-ROM ISO insertion, swapping, and forced/graceful ejection on running VMs via both the Web UI Hardware tab and CLI (`sudo lab cdrom`, `sudo lab iso`, `sudo lab eject`) while keeping `ide2` synchronized in `<vmid>.conf`.

### ⚙️ Multi-Architecture VM Lifecycle & Proxmox VE Coexistence
* **Unified VM Management (`internal/vm/`, `internal/config/`, `archs/`)**: Full `create`, `start`, `stop` (ACPI QMP powerdown -> `SIGTERM` -> `SIGKILL`), `reboot`, `connect` (SPICE `.vv` and SSH), `list`, and `destroy` lifecycle across `amd64` (`10–19`, `q35` + OVMF), `arm64` (`20–29`, `virt` + AAVMF), `loong64` (`30–39`, `virt` + LoongArch64 UEFI), and `riscv64` (`40–49`, `virt,acpi=off` + OpenSBI + RISC-V UEFI).
* **Proxmox VE Symmetry & Isolated Runtime (`internal/setup/`, `internal/install/`)**: Uses VMIDs `01–99` (`16G` default `qcow2` disks and `<data_dir>/qemu-server/<vmid>.conf` syntax), automatic native KVM acceleration with transparent TCG cross-arch fallback, self-contained `lab-setup` FHS installer/uninstaller (never touching `/var/lib/vz/template/iso/`), and isolated `.deb` extraction into `/usr/lib/penguins-lab/runtime/` on Proxmox VE hosts without modifying `pve-qemu-kvm`.
