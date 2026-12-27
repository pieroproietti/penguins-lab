# Penguins Lab

Orchestratore **QEMU/KVM multi-architettura** in stile **Proxmox VE** pensato per il testing e lo sviluppo di [`penguins-eggs`](https://github.com/pieroproietti/penguins-eggs), scritto in **Go puro** con zero dipendenze Node.js/npm, nessun database e asset Web completamente embeddati (`//go:embed`) in un singolo binario statico `lab`.

## Principi architetturali

- **Binario unico (`lab`)** statico (`CGO_ENABLED=0`) con CLI e Web UI integrate.
- **Core unico (`internal/config`, `internal/vm`, `internal/setup`)** condiviso 1:1 tra CLI e API REST, senza logica duplicata.
- **Simmetria con Proxmox VE senza conflitti**:
  - Range VMID **`01–99`** (formattati `%02d`, lasciando `100+` a Proxmox VE):
    - `10–19` → `amd64` (`x86_64`) — `q35` + OVMF UEFI
    - `20–29` → `arm64` (`aarch64`) — `virt` + `cortex-a72` / `host` + AAVMF UEFI
    - `30–39` → `loong64` (`loongarch64`) — `virt` + `la464` / `host` + UEFI LoongArch64
    - `40–49` → `riscv64` — `virt,acpi=off` + `rv64` / `host` + OpenSBI + UEFI RISC-V
  - Porte deterministiche prive di collisioni per VMID: **SSH `2200 + vmid`** (`2201–2299`), **SPICE `5900 + vmid`** (`5901–5999`).
  - Web UI di default su **`127.0.0.1:7006`** (Proxmox VE usa `8006`).
  - Guardia automatica su host Proxmox VE in `lab setup <arch>`: estrae i pacchetti `.deb` mancanti nel runtime isolato `/usr/lib/penguins-lab/runtime/` senza toccare `pve-qemu-kvm`.
- **KVM nativo automatico + fallback TCG**: usa `-enable-kvm -cpu host` quando `runtime.GOARCH` coincide con l'architettura della VM e `/dev/kvm` è accessibile in R/W; usa emulazione TCG sulle altre architetture.
- **Risoluzione runtime FHS**: priorità a `/usr/lib/penguins-lab/runtime/` (isolato) con fallback automatico sui pacchetti Debian di sistema.

## Compilazione, installer `lab-setup-<arch>`, disinstallazione FHS e test

Allineato allo schema di `penguins-eggs`, `penguins-lab` genera un installer statico auto-contenuto per architettura (`lab-setup-<arch>`) che incorpora il binario `lab`, i profili `archs/` (ed eventuale `runtime/`):

```bash
make build              # compila ./lab per l'host corrente (-ldflags="-s -w")
make build-all          # cross-compila lab-amd64, lab-arm64, lab-riscv64, lab-loong64
make setup              # genera l'installer statico ./lab-setup-<host_arch> (o TARGET_ARCH=arm64)
make setup-all          # genera lab-setup-amd64, lab-setup-arm64, lab-setup-riscv64, lab-setup-loong64
make release            # prepara tutti i binari e gli installer per architettura in dist/
make test               # esegue tutti gli unit test (go test -count=1 ./...)

# Installazione FHS tramite installer auto-contenuto
sudo ./lab-setup-amd64              # installa /usr/local/bin/lab, /usr/lib/penguins-lab/{archs,runtime}
                                    # prepara /var/lib/penguins-lab/{vms,run} per SUDO_USER e verifica ISO
sudo ./lab-setup-amd64 -y           # installa automaticamente anche eventuali pacchetti host mancanti
sudo ./lab-setup-amd64 --no-prerequisites

# Disinstallazione (disponibile identica sia da `lab` sia da `lab-setup-<arch>`)
sudo lab uninstall                  # ferma il demone web, rimuove binario e /usr/lib/penguins-lab/ (conserva VM e ISO)
sudo lab uninstall --purge          # rimuove anche /var/lib/penguins-lab/ e ~/.local/share/penguins-lab/ (con conferma; MAI /var/lib/vz/template/iso/)
sudo ./lab-setup-amd64 uninstall
sudo ./lab-setup-amd64 uninstall --purge
```

### Schema percorsi FHS e risoluzione

1. **Schema FHS standard**:
   - Binario: `/usr/local/bin/lab` (fallback `/usr/bin/lab`) e autocompletion shell in `/usr/share/bash-completion/completions/lab`, `/usr/local/share/zsh/site-functions/_lab`, `/usr/share/fish/vendor_completions.d/lab.fish`.
   - Asset statici: `/usr/lib/penguins-lab/archs/` e `/usr/lib/penguins-lab/runtime/`.
   - Immagini ISO: `/var/lib/vz/template/iso/` (fallback `<data_dir>/iso/` o `PENGUINS_LAB_ISO_DIR`).
   - Configurazioni VM e dischi: `/var/lib/penguins-lab/qemu-server/<vmid>.conf`, `/var/lib/penguins-lab/vms/<vmid>/{disk.qcow2,nvram.fd}` e `/var/lib/penguins-lab/run/` (con fallback `~/.local/share/penguins-lab/` per utenti non-root).
2. `--home <path>` oppure `PENGUINS_LAB_HOME`: override esplicito della directory dati (es. per test isolati).

## Comandi CLI

Ogni comando che opera su una VM accetta `<target>` sia come **`<vmid>`** (es. `10` o `01`) sia come **`<arch> <profilo>`** (es. `amd64 eggs` o `loongarch64 test`):

```bash
# Verifica pacchetti Debian e /dev/kvm (oppure installa ciò che manca)
./lab setup --check
./lab setup -y

# Crea una VM (auto-assegna il primo VMID libero nella fascia dell'architettura)
./lab create amd64 eggs
./lab create riscv64 test --vmid 42 --iso iso/egg-riscv64.iso

# Elenca tutte le VM (colonne: VMID, ARCH, PROFILE, STATUS, ACCEL, SSH, SPICE)
./lab list

# Avvia, riavvia o ferma una VM
./lab start 10 --iso iso/egg-amd64.iso
./lab reboot 10
./lab stop 10
./lab stop 10 --force

# Connessione grafica SPICE (default) o SSH
./lab connect 10
./lab connect ssh 10

# Elimina definitivamente una VM
./lab destroy 10
./lab destroy riscv64 test --yes

# Avvia/arresta la Web UI stile Proxmox VE in modalità demone (run/web.pid, run/web.log)
./lab start
./lab stop

# Oppure avvia la Web UI in foreground su http://127.0.0.1:7006 (per debug)
./lab web

# Disinstalla lab dal sistema (con --purge rimuove anche VM e dati, preservando /var/lib/vz/template/iso/)
sudo lab uninstall
sudo lab uninstall --purge
```
