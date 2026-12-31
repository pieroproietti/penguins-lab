# Penguins Lab `{{TAG}}`

[![Downloads](https://img.shields.io/github/downloads/pieroproietti/penguins-lab/{{TAG}}/total?style=for-the-badge&logo=github&logoColor=white&label=Downloads&color=2ea44f)](https://github.com/pieroproietti/penguins-lab/releases/tag/{{TAG}})

Proxmox VE-style multi-architecture QEMU/KVM orchestrator (`lab` + `labdaemon` + `labproxy` — `{{APP_VERSION}}`), distributed as zero-dependency static pure-Go tarballs and self-contained FHS installers (`lab-setup`) for **`amd64`**, **`arm64`**, **`riscv64`**, and **`loong64`** (`CGO_ENABLED=0`, `glibc` and `musl` compatible).

---

{{HIGHLIGHTS_HEADING}}

{{RELEASE_NOTES}}

---

### Installation & Verification (`SHA256SUMS`)

1. **Verify checksums:**
   ```bash
   sha256sum --ignore-missing -c SHA256SUMS
   ```

2. **Install via self-contained FHS installer (`lab-setup-{{APP_VERSION}}-<arch>`):**
   ```bash
   chmod +x lab-setup-{{APP_VERSION}}-amd64
   sudo ./lab-setup-{{APP_VERSION}}-amd64
   sudo systemctl enable --now labdaemon.service labproxy.service
   lab --version
   ```
   Then open **`https://127.0.0.1:7006`** (or **`https://<host>:7006`**) and sign in with your Linux account (`@pam`, e.g. `root`) or a `@lab` user (`sudo lab user add admin@lab --password '...'`). Without systemd, start the stack with `sudo lab web start`.

3. **Or extract the portable tarball (`penguins-lab-{{APP_VERSION}}-linux-<arch>.tar.gz`):**
   ```bash
   tar -xzf penguins-lab-{{APP_VERSION}}-linux-amd64.tar.gz
   ./penguins-lab-{{APP_VERSION}}-linux-amd64/lab --version
   ```

### Remote Access (HTTPS Web UI, API Tokens & SSH Tunneling)

- **HTTPS Web UI & REST API**: `labproxy` listens on **`https://0.0.0.0:7006`** by default (use `--bind 127.0.0.1:7006` for loopback-only) while `labdaemon` stays strictly on `127.0.0.1:7085` and `run/labdaemon.sock`.
- **Remote CLI via `PVEAPIToken`**: create a token with `sudo lab token create root@pam cli` and set `PENGUINS_LAB_API_URL=https://<host>:7006` + `PENGUINS_LAB_API_TOKEN=root@pam!cli=<secret>`.
- **Guest SSH & SPICE Port Forwarding**: VM SSH (`127.0.0.1:2201–2299`) and SPICE consoles (`127.0.0.1:5901–5999`) bind strictly to `127.0.0.1` on the host. Tunnel a VM (e.g. VM `10`) securely over SSH:
  ```bash
  ssh -L 5910:127.0.0.1:5910 -L 2210:127.0.0.1:2210 <user>@<host>
  ```

---

{{FULL_CHANGELOG}}
