# Penguins Lab — Emulazione e Virtualizzazione Multi-Architettura su QEMU (Go + Cobra)

Laboratorio portabile scritto in **Go** per eseguire, installare e testare sistemi Linux e ISO live su diverse architetture (`amd64`, `arm64`, `loong64`, `riscv64`) tramite QEMU + UEFI EDK2 + QMP, sia su una **normale installazione Debian** (con pacchetti di sistema e accelerazione hardware KVM) sia in modalità isolata senza privilegi di `root` su host **Proxmox VE** (senza conflitti con `pve-qemu-kvm`).

---

## Architetture, porte e fasce VMID

Ogni architettura ha porte dedicate e una fascia `VMID` riservata (`10–49`, all'interno del range valido `01–99` separato dal range `100+` di Proxmox VE) così da poter eseguire e indirizzare **più architetture in contemporanea** sia tramite `<arch> [profilo]` sia direttamente per `<vmid>` (es. `./lab start 10`, `./lab ssh 30`, `./lab stop 40`):

| Architettura | Fascia `VMID` | Binario QEMU | Macchina / CPU | SSH (`0.0.0.0`) | SPICE (`127.0.0.1`) | Note firmware |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `amd64` (`x86_64`) | `10–19` | `qemu-system-x86_64` | `q35` / `host` (KVM) o `max` (TCG) | `2267` | `5904` (`:4`) | [archs/amd64/README.md](archs/amd64/README.md) |
| `arm64` (`aarch64`) | `20–29` | `qemu-system-aarch64` | `virt` / `host` (KVM) o `cortex-a72` (TCG) | `2265` | `5902` (`:2`) | [archs/arm64/README.md](archs/arm64/README.md) |
| `loong64` (`loongarch64`) | `30–39` | `qemu-system-loongarch64` | `virt` / `host` (KVM) o `la464` (TCG) | `2266` | `5903` (`:3`) | [archs/loong64/README.md](archs/loong64/README.md) |
| `riscv64` | `40–49` | `qemu-system-riscv64` | `virt,acpi=off` / `host` (KVM) o `rv64` (TCG) | `2264` | `5901` (`:1`) | [archs/riscv64/README.md](archs/riscv64/README.md) |
| *(altre/custom)* | `50–99` | — | — | — | — | — |

---

## Profili VM

| Profilo | Auto-creazione | Protezione reset | Scopo |
| :--- | :--- | :--- | :--- |
| `furnace` | No (`./lab init <arch> furnace`) | Sì (chiede conferma o `--force`) | VM principale persistente di sviluppo/build |
| `test` | Sì (crea disco 32G + NVRAM al primo boot) | No (reset immediato) | VM effimera per testare installazioni da ISO |

*(I parametri predefiniti — `6` vCPU, `4G` RAM, disco `32G`, keymap `it`, risoluzione `1280x720`, device grafico `bochs-display`, SPICE + canale `vdagent` per clipboard bidirezionale — sono in `profiles/default.yaml` e possono essere sovrascritti per singolo profilo, tramite flag CLI come `--ram 8G --smp 8` o via variabili d'ambiente.)*

---

## Quickstart

### 0. Compilazione della CLI Go

```bash
make build
# oppure cross-compila i 4 binari statici (lab-amd64, lab-arm64, lab-riscv64, lab-loong64):
make build-all
```

### 1A. Su Debian standard: verifica e installazione prerequisiti (`setup` / `deps`)

Verifica la presenza dei pacchetti Debian richiesti (`qemu-system-x86`, `ovmf`, `qemu-utils`, `qemu-system-misc`, `qemu-system-riscv`, `qemu-system-arm`, `qemu-system-modules-spice`, `openssh-client`, `virt-viewer`, ecc.) e i permessi di `/dev/kvm` (gruppo `kvm`), proponendo o eseguendo `apt-get install` solo per ciò che manca:

```bash
# Verifica interattiva di tutte le architetture e proposta installazione pacchetti mancanti
./lab setup
# (oppure tramite l'alias './lab deps')

# Solo verifica diagnostica senza installare nulla
./lab setup --check

# Verifica/installazione limitata a una singola architettura (es. amd64) senza conferma interattiva
./lab setup amd64 -y
```

### 1B. Su Proxmox (o runtime isolato rootless): bootstrap da pacchetti `.deb`

Scarica i `.deb` ufficiali Debian ed estrae eseguibili, librerie condivise e template UEFI puliti in `./runtime/` (ignorata da Git, ha priorità rispetto ai binari di sistema se presente):

```bash
# Bootstrap di una singola architettura
./lab bootstrap riscv64

# Oppure di tutte le architetture configurate (amd64, arm64, loong64, riscv64)
./lab bootstrap all

# Controlla stato di runtime (pronto/sistema/mancante), porte, dischi e istanze attive
./lab status
```

*(Opzionale) Collega la cartella ISO locale di Proxmox:*

```bash
ln -s /var/lib/vz/template/iso iso
```

### 2. Avviare una VM (per `<arch> [profilo]` oppure per `<vmid>`)

```bash
# Avvia la VM di test facendo boot da una ISO (assegna automaticamente il primo VMID libero nel range)
./lab start riscv64 test iso/immagine-riscv64.iso

# Avvia una VM esistente direttamente tramite il suo VMID (es. 40, 10, o anche 05/5 se assegnato manualmente)
./lab start 40 -d
./lab up 10 iso/immagine-amd64.iso -d

# Segui in tempo reale il boot seriale tramite architettura o VMID
./lab logs 40 -f

# Override al volo di RAM, vCPU o device grafico
./lab start arm64 test iso/immagine-arm64.iso -d --ram 8G --smp 8
```

### 3. Collegarsi (SSH, SPICE o tunnel remoto)

```bash
# SSH con utente predefinito (artisan) tramite architettura o VMID (alias 'ssh' supportato)
./lab connect riscv64
./lab ssh 40

# SSH specificando utente (es. root)
./lab ssh 40 root

# Apertura grafica locale SPICE con remote-viewer (copia/incolla bidirezionale via spice-vdagent nel guest)
./lab connect 40 viewer

# Da una workstation esterna: apre il tunnel SSH per la porta SPICE della VM
./lab connect 40 tunnel
```

### 4. Fermare o eliminare una VM

```bash
# Arresto pulito per architettura o per VMID: ACPI/QMP -> SIGTERM -> SIGKILL
./lab stop 40
./lab stop riscv64
./lab stop --all

# Arresto immediato QEMU (salta l'attesa ACPI QMP e invia subito SIGTERM)
./lab stop 40 --force

# Reset / rimozione completa (disco + NVRAM UEFI + vm.yaml) per architettura/profilo o VMID
./lab reset riscv64 test
./lab destroy 41
```

### 5. Web UI stile Proxmox VE (`./lab web`)

```bash
# Avvia la Web UI embeddata su http://127.0.0.1:7006
./lab web

# Oppure esponila sulla rete locale
./lab web --addr 0.0.0.0:7006
```

### 6. Autocomplete Shell (Bash, Zsh, Fish)

```bash
# Installa l'autocomplete Bash in ~/.local/share/bash-completion/completions/lab
./lab completion install

# Oppure genera lo script per zsh / fish
./lab completion zsh
./lab completion fish
```

---

## Struttura del repository

```text
penguins-lab/
├── cmd/lab/main.go            # Entry point del binario CLI ./lab
├── internal/
│   ├── cli/                   # Comandi Cobra e completamento dinamico (arch, profili, ISO)
│   ├── config/                # Caricamento YAML di architetture e profili + override env
│   ├── setup/                 # Verifica prerequisiti Debian, /dev/kvm e installazione apt-get
│   ├── bootstrap/             # Estrazione rootless di runtime/ da pacchetti .deb Debian
│   ├── qmp/                   # Client QMP su Unix socket (system_powerdown, system_reset, query-status)
│   ├── vm/                    # Gestione ciclo di vita VM, KVM/TCG, PID/state, log e connessioni
│   └── web/                   # Server HTTP, terminale WebSocket+PTY e Web UI Proxmox-style embeddata (//go:embed)
├── archs/<arch>/
│   ├── arch.yaml              # Configurazione dichiarativa QEMU, UEFI e pacchetti .deb
│   └── README.md              # Note architetturali e quirk UEFI
├── profiles/
│   ├── default.yaml           # Risorse predefinite (smp, ram, disk_size, display_device...)
│   ├── furnace.yaml           # Profilo VM persistente
│   └── test.yaml              # Profilo VM effimero
├── Makefile                   # Target rapidi (make build, make build-all, make test, make clean)
├── runtime/                   # [gitignored] Binari QEMU, lib/, share/qemu/ e firmware/ template
├── vms/<arch>/<profilo>/      # [gitignored] vm.yaml (vmid), disk.qcow2 e vars.fd della singola VM
└── run/                       # [gitignored] PID, stato YAML, socket QMP e log seriali
```

## Aggiungere una nuova architettura

1. Crea `archs/<nuova-arch>/arch.yaml` (copiando ad esempio `archs/arm64/arch.yaml`) impostando `qemu_bin`, `machine`, `cpu`, `ssh_port`, `vnc_display`, `deb_packages` e i candidati del firmware UEFI.
2. Aggiungi eventuali appunti in `archs/<nuova-arch>/README.md`.
3. Esegui `./lab bootstrap <nuova-arch>` e `./lab status`.
