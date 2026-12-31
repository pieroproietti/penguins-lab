# Penguins Lab

**Proxmox VE-style multi-architecture QEMU/KVM orchestrator** designed for testing and developing [`penguins-eggs`](https://github.com/pieroproietti/penguins-eggs). Written in **pure Go** (`CGO_ENABLED=0`) with zero Node.js/npm/Perl dependencies, no database, and Web UI assets fully embedded (`//go:embed`).

## Architectural Principles (`labdaemon` + `labproxy` + `lab`)

Replicating Proxmox VE's privilege separation (`pvedaemon` + `pveproxy` + `qm`/`pvesh`) in pure Go:

- **`labdaemon` (`cmd/labdaemon`, runs as `root`)**:
  - Listens strictly locally on **`127.0.0.1:7085`** (HTTP, equivalent to `pvedaemon` on `127.0.0.1:85`) and **`/var/lib/penguins-lab/run/labdaemon.sock`** (Unix domain socket with kernel `SO_PEERCRED` peer-UID authentication).
  - Owns all privileged operations (`internal/vm`, `internal/config`, `internal/tasks`, `internal/auth`): QEMU/KVM/TCG execution, `0600` QMP sockets, `<vmid>.conf` files, `qcow2` disks, `/etc/shadow` (`@pam`) and `@lab` user authentication, Ed25519 ticket signing, and asynchronous 9-field **`UPID`** task workers (`UPID:<node>:<pid>:<pstart>:<starttime>:<type>:<id>:<user>:`) with sharded task logs (`tasks/<0-F>/<UPID>`).
- **`labproxy` (`cmd/labproxy`, runs unprivileged as `www-data`)**:
  - Listens on **HTTPS `0.0.0.0:7006`** by default (equivalent to `pveproxy` on `*:8006`, overridable via `--bind 127.0.0.1:7006`) using an auto-generated ECDSA P-256 TLS certificate (`ssl/labproxy-ssl.{pem,key}`).
  - Serves the embedded Proxmox VE-style Web UI (`internal/webui`), enforces **`LABAuthCookie` + `CSRFPreventionToken`** (browser sessions, isolated from Proxmox VE's `PVEAuthCookie` on `:8006` while still accepting `PVEAuthCookie` as a CLI/API fallback) and stateless **`PVEAPIToken=<user>@<realm>!<tokenid>=<secret>`** headers, proxies local `/api2/json/...` and `/api2/spiceconfig/...` calls to `labdaemon` (`127.0.0.1:7085`), and routes remote `/api2/json/nodes/<node>/...` requests across peer nodes (`nodes.json`) with `PVEDisableProxy` loop protection and SHA-256 TLS fingerprint pinning.
- **`lab` (`cmd/lab`, lightweight CLI client)**:
  - Talks to `labdaemon` over `labdaemon.sock` (or remote HTTPS via `PENGUINS_LAB_API_URL` + `PENGUINS_LAB_API_TOKEN`) through `internal/apiclient`, tailing `UPID` task logs in real time with zero duplicated VM management logic.
- **Conflict-free symmetry with Proxmox VE**:
  - VMID range **`01–99`** (formatted `%02d`, leaving `100+` to Proxmox VE):
    - `10–19` → `amd64` (`x86_64`) — `q35` + OVMF UEFI
    - `20–29` → `arm64` (`aarch64`) — `virt` + `cortex-a72` / `host` + AAVMF UEFI
    - `30–39` → `loong64` (`loongarch64`) — `virt` + `la464` / `host` + LoongArch64 UEFI
    - `40–49` → `riscv64` — `virt,acpi=off` + `rv64` / `host` + OpenSBI + RISC-V UEFI
  - Deterministic VM ports bound to **`127.0.0.1`** by default: **SSH `127.0.0.1:(2200 + vmid)`** (`2201–2299`), **SPICE `127.0.0.1:(5900 + vmid)`** (`5901–5999`), and **`0600` QMP Unix domain sockets** (`run/<vmid>.qmp`).
  - Automatic Proxmox VE host guard in `lab setup <arch>`: extracts missing `.deb` packages into `/usr/lib/penguins-lab/runtime/` without modifying `pve-qemu-kvm`.

## Build, `lab-setup-<arch>` Installer, Systemd Units & Tests

```bash
make build              # build ./lab, ./labdaemon, and ./labproxy (-ldflags="-s -w" + CalVer version)
make build-all          # cross-compile lab, labdaemon, and labproxy for amd64, arm64, riscv64, loong64
make setup              # build static installer ./lab-setup-<host_arch> bundling lab, labdaemon, labproxy, and archs/
make setup-all          # build lab-setup-{amd64,arm64,riscv64,loong64}
make release            # package tarballs, lab-setup-<version>-<arch> installers, and SHA256SUMS in dist/
make test               # run all unit and integration tests (go test -count=1 ./...)

# FHS installation via self-contained installer
sudo ./lab-setup-amd64              # installs /usr/local/bin/{lab,labdaemon,labproxy}, systemd units
                                    # /usr/lib/systemd/system/{labdaemon,labproxy}.service, completions,
                                    # /usr/lib/penguins-lab/archs, and /var/lib/penguins-lab/{qemu-server,vms,run}
sudo systemctl enable --now labdaemon.service labproxy.service

# Uninstallation
sudo lab uninstall                  # stops services, removes binaries, systemd units, completions, and /usr/lib/penguins-lab/
sudo lab uninstall --purge          # also removes /var/lib/penguins-lab/ (NEVER touches /var/lib/vz/template/iso/)
```

## CLI Commands

Every VM command accepts `<target>` either as **`<vmid>`** (`01–99`) or as **`<arch> <name>`**:

```bash
# Check Debian packages and /dev/kvm (or install missing requirements)
lab setup --check
sudo lab setup -y

# Create, configure, inspect, and list VMs
sudo lab create amd64 eggs
sudo lab create riscv64 test --vmid 42 --iso iso/egg-riscv64.iso
sudo lab set 10 --name penguins-dev
sudo lab set 10 --cores 6 --memory 8G
lab config 10
lab list

# Start, reboot, CD-ROM hot-swap, connect, stop, or destroy a VM
sudo lab start 10 --iso iso/egg-amd64.iso
sudo lab cdrom 10 iso/egg-amd64.iso
sudo lab eject 10
sudo lab reboot 10
lab connect 10
lab connect ssh 10
sudo lab stop 10
sudo lab stop 10 --force
sudo lab destroy 10 --yes

# Start/stop labdaemon (root, 127.0.0.1:7085) + HTTPS labproxy (www-data, 0.0.0.0:7006) without systemd
sudo lab web start
sudo lab web start --bind 127.0.0.1:7006
sudo lab web stop
lab web --bind 127.0.0.1:7006       # foreground mode

# Manage '@lab' realm users and stateless PVEAPIToken credentials (for '@pam' or '@lab' users)
sudo lab user add admin@lab --password 'changeme' --comment "Lab admin"
sudo lab user list
sudo lab token create root@pam cli --comment "Automation token"
sudo lab token list
sudo lab token delete root@pam!cli
```
