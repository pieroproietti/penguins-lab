# Penguins Lab `{{TAG}}`

[![Downloads](https://img.shields.io/github/downloads/pieroproietti/penguins-lab/{{TAG}}/total?style=for-the-badge&logo=github&logoColor=white&label=Downloads&color=2ea44f)](https://github.com/pieroproietti/penguins-lab/releases/tag/{{TAG}})

Proxmox VE-style multi-architecture QEMU/KVM orchestrator (`lab` — `{{APP_VERSION}}`), distributed as zero-dependency static pure-Go tarballs and self-contained FHS installers (`lab-setup`) for **`amd64`**, **`arm64`**, **`riscv64`**, and **`loong64`** (`CGO_ENABLED=0`, `glibc` and `musl` compatible).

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
   lab --version
   ```

3. **Or extract the portable tarball (`penguins-lab-{{APP_VERSION}}-linux-<arch>.tar.gz`):**
   ```bash
   tar -xzf penguins-lab-{{APP_VERSION}}-linux-amd64.tar.gz
   ./penguins-lab-{{APP_VERSION}}-linux-amd64/lab --version
   ```

### Remote Access (SSH Tunnel)

By default, the Web UI (`127.0.0.1:7006`), VM SSH ports (`127.0.0.1:2201–2299`), and SPICE consoles (`127.0.0.1:5901–5999`) bind strictly to `127.0.0.1`. Access a remote host securely via SSH port forwarding:

```bash
ssh -L 7006:127.0.0.1:7006 <user>@<host>
```

---

{{FULL_CHANGELOG}}
