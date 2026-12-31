# Penguins Lab

**Proxmox VE-style multi-architecture QEMU/KVM orchestrator** designed for testing and developing [`penguins-eggs`](https://github.com/pieroproietti/penguins-eggs) across **`amd64`**, **`arm64`**, **`loong64`**, and **`riscv64`**. Written in **pure Go** (`CGO_ENABLED=0`) with zero Node.js/npm/Perl dependencies, no external database, 13 built-in locales (including RTL), and Web UI assets fully embedded (`//go:embed`).

![Penguins Lab Web UI](images/lab.png)

## Architecture (`labdaemon` + `labproxy` + `lab`)

Penguins Lab replicates Proxmox VE's privilege-separated daemon model (`pvedaemon` + `pveproxy` + `qm`/`pvesh`) in pure Go:

- **`labdaemon` (`cmd/labdaemon`, runs as `root`)**:
  - Listens strictly on loopback **`127.0.0.1:7085`** (HTTP, equivalent to `pvedaemon` on `127.0.0.1:85`) and **`/var/lib/penguins-lab/run/labdaemon.sock`** (Unix domain socket with kernel `SO_PEERCRED` peer-UID authentication).
  - Owns all privileged operations (`internal/vm`, `internal/config`, `internal/tasks`, `internal/auth`): QEMU/KVM/TCG execution, `0600` QMP sockets (`run/<vmid>.qmp`), `<vmid>.conf` configurations, `qcow2` disks, Linux `/etc/shadow` (`@pam`) and built-in `@lab` user authentication, Ed25519 ticket signing, and asynchronous 9-field **`UPID`** task workers (`UPID:<node>:<pid>:<pstart>:<starttime>:<type>:<id>:<user>:`) with sharded logs (`tasks/<0-F>/<UPID>`).
- **`labproxy` (`cmd/labproxy`, runs unprivileged as `www-data`)**:
  - Listens on **HTTPS `0.0.0.0:7006`** by default (equivalent to `pveproxy` on `*:8006`, overridable via `--bind 127.0.0.1:7006` or `PENGUINS_LAB_BIND`) using an auto-generated ECDSA P-256 TLS certificate (`ssl/labproxy-ssl.{pem,key}`).
  - Serves the embedded Proxmox VE-style Web UI (`internal/webui`), enforces **`LABAuthCookie` + `CSRFPreventionToken`** for browser sessions (isolated from Proxmox VE's `PVEAuthCookie` on `:8006`, while still accepting `PVEAuthCookie` as an API/CLI fallback) and stateless **`Authorization: PVEAPIToken=<user>@<realm>!<tokenid>=<secret>`** headers.
  - Proxies local `/api2/json/...` and `/api2/spiceconfig/...` calls to `labdaemon` (`127.0.0.1:7085`), and transparently routes `/api2/json/nodes/<peer>/...` requests across peer nodes (`nodes.json`) with `PVEDisableProxy` loop protection and SHA-256 TLS certificate fingerprint pinning.
- **`lab` (`cmd/lab`, lightweight CLI client)**:
  - Talks to `labdaemon` over `labdaemon.sock` (falling back seamlessly to an in-process `api2.Service` when `labdaemon` is not running) or to a remote `labproxy` over HTTPS (`PENGUINS_LAB_API_URL` + `PENGUINS_LAB_API_TOKEN`), streaming `UPID` task logs in real time with zero duplicated VM logic.
- **Conflict-Free Symmetry with Proxmox VE**:
  - VMID range **`01–99`** (formatted `%02d`, leaving `100+` untouched for Proxmox VE):
    - `10–19` → `amd64` (`x86_64`) — `q35` + OVMF UEFI
    - `20–29` → `arm64` (`aarch64`) — `virt` + `cortex-a72` / `host` + AAVMF UEFI
    - `30–39` → `loong64` (`loongarch64`) — `virt` + `la464` / `host` + LoongArch64 UEFI
    - `40–49` → `riscv64` — `virt,acpi=off` + `rv64` + OpenSBI + RISC-V UEFI
  - Automatic native KVM acceleration (`-enable-kvm -cpu host`) when the guest matches the host architecture and `/dev/kvm` is accessible R/W, with transparent TCG cross-architecture emulation fallback.
  - Deterministic per-VM ports bound strictly to **`127.0.0.1`**: **SSH `127.0.0.1:(2200 + vmid)`** (`2201–2299`), **SPICE `127.0.0.1:(5900 + vmid)`** (`5901–5999`), and **`0600` QMP Unix sockets** (`run/<vmid>.qmp`).
  - Automatic Proxmox VE host guard in `lab setup`: detects `pve-qemu-kvm` / `qemu-server` and extracts missing foreign-arch QEMU/UEFI `.deb` packages into `/usr/lib/penguins-lab/runtime/` without modifying host Proxmox packages.

## Installation & Quick Start

### 1. Install via Self-Contained FHS Installer (`lab-setup-<arch>`)

```bash
chmod +x lab-setup-amd64
sudo ./lab-setup-amd64

# Enable and start the privileged daemon (127.0.0.1:7085) and HTTPS Web UI proxy (0.0.0.0:7006)
sudo systemctl enable --now labdaemon.service labproxy.service
```

Open **`https://127.0.0.1:7006`** (or **`https://<host-ip>:7006`**) in your browser, accept the self-signed TLS certificate, and sign in using:
- **Linux PAM (`@pam`)**: any system account with a password in `/etc/shadow` (e.g. `root` or your `sudo` user), or
- **Penguins Lab (`@lab`)**: dedicated Web/API users created with `sudo lab user add <name>@lab --password '...'`.

> **Running without systemd** (containers, WSL, or temporary sessions):
> ```bash
> sudo lab web start                          # background labdaemon + HTTPS labproxy (0.0.0.0:7006)
> sudo lab web start --bind 127.0.0.1:7006    # restrict HTTPS Web UI strictly to loopback
> sudo lab web stop                           # stop background labproxy and labdaemon
> sudo lab web --bind 127.0.0.1:7006          # run interactively in the foreground
> ```

### 2. Build from Source & Package Releases

```bash
make build              # build ./lab, ./labdaemon, and ./labproxy (-ldflags="-s -w" + CalVer version)
make build-all          # cross-compile lab, labdaemon, and labproxy for amd64, arm64, riscv64, loong64
make setup              # build static installer ./lab-setup-<host_arch> bundling lab, labdaemon, labproxy, and archs/
make setup-all          # build lab-setup-{amd64,arm64,riscv64,loong64}
make release            # package tarballs, lab-setup-<version>-<arch> installers, and SHA256SUMS in dist/
make check              # run go vet and all unit/integration tests (go test -count=1 ./...)
```

### 3. Uninstallation

```bash
sudo lab uninstall                  # stops services, removes binaries, systemd units, completions, and /usr/lib/penguins-lab/ (keeps VMs & ISOs)
sudo lab uninstall --purge          # also removes /var/lib/penguins-lab/ (NEVER touches /var/lib/vz/template/iso/)
```

## CLI Reference

Every VM command accepts `<target>` either as **`<vmid>`** (`01–99`) or as **`<arch> <name>`**:

```bash
# Check or install QEMU/UEFI prerequisites (uses isolated runtime extraction on Proxmox VE hosts)
lab setup --check
sudo lab setup -y
sudo lab setup riscv64 loong64

# Create, configure, rename, inspect, and list VMs (default disk: 16G qcow2)
sudo lab create amd64 eggs
sudo lab create riscv64 test --vmid 42 --size 24G --iso iso/egg-riscv64.iso
sudo lab set 10 --name penguins-dev --cores 6 --memory 8G
sudo lab set 10 --delete name               # reset name to vm-10
lab config 10                               # print qemu-server/10.conf ('qm config' style)
lab list                                    # list VMID, ARCH, NAME, STATUS, ACCEL, SSH, SPICE

# Start, live CD-ROM ISO hot-swap/eject, reboot, connect, stop, or destroy VMs
sudo lab start 10 --iso iso/egg-amd64.iso
sudo lab cdrom 10 iso/egg-amd64.iso         # hot-swap ISO via QMP on running VM (or update offline)
sudo lab eject 10                           # eject CD-ROM live or offline
sudo lab reboot 10
lab connect 10                              # launch SPICE graphical console (.vv / remote-viewer)
lab connect ssh 10                          # SSH into 127.0.0.1:(2200 + vmid) (alias: lab ssh 10)
sudo lab stop 10                            # graceful ACPI/QMP powerdown -> SIGTERM -> SIGKILL
sudo lab stop 10 --force
sudo lab stop --all
sudo lab destroy 10 --yes

# Shell autocompletion (bash, zsh, fish)
source <(lab completion bash)
sudo lab completion --install
```

## Authentication, API Tokens & Remote Access

### Users (`@pam` & `@lab`) and Stateless `PVEAPIToken` Credentials

```bash
# Manage built-in '@lab' realm users (Linux accounts work out of the box under '@pam')
sudo lab user add admin@lab --password 'changeme' --comment "Lab admin"
sudo lab user list
sudo lab user delete admin@lab

# Create, list, and revoke stateless API tokens (for '@pam' or '@lab' users)
sudo lab token create root@pam cli --comment "Automation token"
sudo lab token list
sudo lab token delete root@pam!cli

# Control a remote Penguins Lab node from the local 'lab' CLI without sudo/SSH
export PENGUINS_LAB_API_URL="https://192.168.1.20:7006"
export PENGUINS_LAB_API_TOKEN="root@pam!cli=<secret>"
lab list
lab start 10
```

### Remote SPICE & Guest SSH Tunneling

While `labproxy` serves the authenticated HTTPS Web UI and REST API on `:7006`, guest **SSH (`127.0.0.1:2201–2299`)** and **SPICE (`127.0.0.1:5901–5999`)** listeners remain bound strictly to `127.0.0.1` on the hypervisor host. Forward a specific VM's ports (e.g. VM `10` → SSH `2210`, SPICE `5910`) via SSH:

```bash
ssh -L 5910:127.0.0.1:5910 -L 2210:127.0.0.1:2210 <user>@<host>
```

If you bound `labproxy` to loopback (`--bind 127.0.0.1:7006`), include `-L 7006:127.0.0.1:7006` in the same tunnel and browse to `https://127.0.0.1:7006`.

### Multi-Node Peer Routing (`nodes.json`)

`labproxy` can forward `/api2/json/nodes/<peer>/...` requests across multiple Penguins Lab hosts listed in `/var/lib/penguins-lab/nodes.json`:

```json
[
  {
    "node": "lab-arm64",
    "url": "https://192.168.1.21:7006",
    "fingerprint": "AA:BB:CC:..."
  }
]
```

## FHS Directory Layout & Environment Variables

| Path | Purpose |
| :--- | :--- |
| `/usr/local/bin/{lab,labdaemon,labproxy}` | CLI client, root API/task daemon, and unprivileged HTTPS Web UI proxy |
| `/usr/lib/systemd/system/{labdaemon,labproxy}.service` | Systemd service units (`labdaemon` as `root`, `labproxy` as `www-data`) |
| `/usr/lib/penguins-lab/archs/` | Architecture profiles (`amd64`, `arm64`, `loong64`, `riscv64`) |
| `/usr/lib/penguins-lab/runtime/` | Isolated QEMU/UEFI runtime (used automatically on Proxmox VE hosts) |
| `/var/lib/penguins-lab/qemu-server/<vmid>.conf` | Proxmox VE-compatible VM configuration files (`01–99`) |
| `/var/lib/penguins-lab/vms/<vmid>/` | VM `disk.qcow2` images and `nvram.fd` UEFI variable stores |
| `/var/lib/penguins-lab/run/` | `labdaemon.sock`, `<vmid>.qmp` (`0600`), PID files, and serial logs |
| `/var/lib/penguins-lab/tasks/` | Sharded `UPID` task logs (`tasks/<0-F>/<UPID>`) and task index |
| `/var/lib/penguins-lab/ssl/` | Auto-generated ECDSA P-256 TLS certificate/key (`0750`, `root:www-data`) |
| `/var/lib/penguins-lab/priv/` | Root-only Ed25519 ticket keys, `@lab` users, and hashed API tokens (`0700`) |
| `/var/lib/vz/template/iso/` | Shared ISO storage with Proxmox VE / `penguins-eggs` (fallback: `<data_dir>/iso/`) |

**Environment overrides**: `PENGUINS_LAB_HOME` (`--home`), `PENGUINS_LAB_ISO_DIR`, `PENGUINS_LAB_LANG` (`--lang`), `PENGUINS_LAB_BIND` (`--bind`), `PENGUINS_LAB_DAEMON_ADDR`, `PENGUINS_LAB_DAEMON_SOCK`, `PENGUINS_LAB_API_URL`, `PENGUINS_LAB_API_TOKEN`.
