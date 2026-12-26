# Penguins Lab — Emulazione Multi-Architettura su QEMU (Go + Cobra)

Laboratorio portabile scritto in **Go** (senza privilegi di `root` e senza conflitti con `pve-qemu-kvm` su host Proxmox) per eseguire, installare e testare sistemi Linux e ISO live su diverse architetture tramite QEMU + UEFI EDK2 + QMP.

---

## Architetture e porte predefinite

Ogni architettura ha porte dedicate così da poter eseguire **più architetture in contemporanea**:

| Architettura | Binario QEMU | Macchina / CPU | SSH (`0.0.0.0`) | SPICE (`127.0.0.1`) | Note firmware |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `riscv64` | `qemu-system-riscv64` | `virt,acpi=off` / `rv64` | `2264` | `5901` (`:1`) | [archs/riscv64/README.md](archs/riscv64/README.md) |
| `arm64` | `qemu-system-aarch64` | `virt` / `cortex-a72` | `2265` | `5902` (`:2`) | [archs/arm64/README.md](archs/arm64/README.md) |
| `loongarch64` | `qemu-system-loongarch64` | `virt` / `la464` | `2266` | `5903` (`:3`) | [archs/loongarch64/README.md](archs/loongarch64/README.md) |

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
# oppure: go build -o lab ./cmd/lab
```

### 1. Bootstrap del runtime QEMU e dei firmware UEFI

Scarica i `.deb` ufficiali Debian ed estrae eseguibili, librerie condivise e template UEFI puliti in `./runtime/` (ignorata da Git):

```bash
# Bootstrap di una singola architettura
./lab bootstrap riscv64

# Oppure di tutte le architetture configurate (riscv64, arm64, loongarch64)
./lab bootstrap all

# Controlla stato di runtime, porte, dischi e istanze attive
./lab status
```

*(Opzionale) Collega la cartella ISO locale di Proxmox:*

```bash
ln -s /var/lib/vz/template/iso iso
```

### 2. Avviare una VM (foreground o background `-d`)

```bash
# Avvia la VM di test facendo boot da una ISO (crea automaticamente disco 32G e NVRAM)
./lab start riscv64 test iso/immagine-riscv64.iso

# Avvia la VM principale 'furnace' in background (-d/--daemon) con console seriale su log
./lab start riscv64 furnace -d

# Segui in tempo reale il boot seriale (OpenSBI / EDK2 UEFI / kernel Linux)
./lab logs riscv64 -f

# Override al volo di RAM, vCPU o device grafico
./lab start arm64 test iso/immagine-arm64.iso -d --ram 8G --smp 8
```

### 3. Collegarsi (SSH, SPICE o tunnel remoto)

```bash
# SSH con utente predefinito (artisan)
./lab connect riscv64

# SSH specificando utente (es. root)
./lab connect riscv64 root

# Apertura grafica locale SPICE con remote-viewer (copia/incolla bidirezionale via spice-vdagent nel guest)
./lab connect riscv64 viewer

# Da una workstation esterna: apre il tunnel SSH per la porta SPICE dell'architettura
./lab connect riscv64 tunnel
```

### 4. Fermare o resettare una VM

```bash
# Arresto pulito: prova prima lo shutdown ACPI/QMP del guest, poi SIGTERM e fallback SIGKILL
./lab stop riscv64
./lab stop --all

# Arresto immediato QEMU (salta l'attesa ACPI QMP e invia subito SIGTERM)
./lab stop riscv64 --force

# Reset completo (disco + NVRAM UEFI) della VM di test
./lab reset riscv64 test
```

### 5. Autocomplete Shell (Bash, Zsh, Fish)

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
│   ├── bootstrap/             # Estrazione rootless di runtime/ da pacchetti .deb Debian
│   ├── qmp/                   # Client QMP su Unix socket (system_powerdown, query-status)
│   └── vm/                    # Gestione ciclo di vita VM, PID/state, log seriali e connessioni
├── archs/<arch>/
│   ├── arch.yaml              # Configurazione dichiarativa QEMU, UEFI e pacchetti .deb
│   └── README.md              # Note architetturali e quirk UEFI
├── profiles/
│   ├── default.yaml           # Risorse predefinite (smp, ram, disk_size, display_device...)
│   ├── furnace.yaml           # Profilo VM persistente
│   └── test.yaml              # Profilo VM effimero
├── Makefile                   # Target rapidi (make build, make test, make clean)
├── runtime/                   # [gitignored] Binari QEMU, lib/, share/qemu/ e firmware/ template
├── vms/<arch>/<profilo>/      # [gitignored] disk.qcow2 e vars.fd mutabile della singola VM
└── run/                       # [gitignored] PID, stato YAML, socket QMP e log seriali
```

## Aggiungere una nuova architettura

1. Crea `archs/<nuova-arch>/arch.yaml` (copiando ad esempio `archs/arm64/arch.yaml`) impostando `qemu_bin`, `machine`, `cpu`, `ssh_port`, `vnc_display`, `deb_packages` e i candidati del firmware UEFI.
2. Aggiungi eventuali appunti in `archs/<nuova-arch>/README.md`.
3. Esegui `./lab bootstrap <nuova-arch>` e `./lab status`.
