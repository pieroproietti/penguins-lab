# Penguins Lab — Emulazione Multi-Architettura su QEMU

Laboratorio portabile (senza privilegi di `root` e senza conflitti con `pve-qemu-kvm` su host Proxmox) per eseguire, installare e testare sistemi Linux e ISO live su diverse architetture tramite QEMU + UEFI EDK2.

---

## Architetture e porte predefinite

Ogni architettura ha porte dedicate così da poter eseguire **più architetture in contemporanea**:

| Architettura | Binario QEMU | Macchina / CPU | SSH (`0.0.0.0`) | VNC (`127.0.0.1`) | Note firmware |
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

*(I parametri predefiniti — `6` vCPU, `4G` RAM, disco `32G`, layout VNC `it`, risoluzione `1280x720` — sono in `profiles/default.conf` e possono essere sovrascritti per singolo profilo o via variabili d'ambiente, es. `RAM=8G SMP=8 ./lab start riscv64 test`.)*

---

## Quickstart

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

### 2. Avviare una VM

```bash
# Avvia la VM di test facendo boot da una ISO (crea automaticamente disco 32G e NVRAM)
./lab start riscv64 test iso/immagine-riscv64.iso

# Avvia la VM principale 'furnace' (dopo averla creata con './lab init riscv64 furnace' o migrata)
./lab start riscv64 furnace
```

### 3. Collegarsi (SSH, VNC o tunnel remoto)

Da un altro terminale:

```bash
# SSH con utente predefinito (artisan)
./lab connect riscv64

# SSH specificando utente (es. root)
./lab connect riscv64 root

# Apertura grafica locale con Remmina o remote-viewer
./lab connect riscv64 remmina
./lab connect riscv64 viewer

# Da una workstation esterna: apre il tunnel SSH per la porta VNC dell'architettura (default: artisan@fabrica)
./lab connect riscv64 tunnel
```

### 4. Fermare o resettare una VM

```bash
# Arresto pulito (SIGTERM con fallback a SIGKILL dopo 5s)
./lab stop riscv64
./lab stop --all

# Reset completo (disco + NVRAM UEFI) della VM di test
./lab reset riscv64 test
```

### 5. Autocomplete Bash (opzionale)

```bash
# Installa l'autocomplete utente in ~/.local/share/bash-completion/completions/lab
./lab completion install

# Oppure caricalo direttamente nella sessione corrente
source completions/lab.bash
```

---

## Struttura del repository

```text
penguins-lab/
├── lab                        # CLI unificata (bootstrap, status, init, start, connect, stop, reset, completion)
├── completions/
│   └── lab.bash               # Autocomplete Bash dinamico (architetture, profili, ISO per arch, VM attive)
├── .gitignore                 # Esclude *.qcow2, *.img, *.iso, *.fd, runtime/, vms/, run/
├── archs/<arch>/
│   ├── arch.conf              # Configurazione dichiarativa QEMU e pacchetti .deb
│   └── README.md              # Note architetturali e quirk UEFI
├── profiles/
│   ├── default.conf           # Risorse predefinite (SMP, RAM, DISK_SIZE, KEYMAP...)
│   ├── furnace.conf           # Profilo VM persistente
│   └── test.conf              # Profilo VM effimero
├── scripts/
│   ├── bootstrap.sh           # Costruzione non-root di runtime/ da pacchetti .deb Debian
│   └── lib/common.sh          # Libreria di supporto condivisa
├── runtime/                   # [gitignored] Binari QEMU, lib/, share/qemu/ e firmware/ template
├── vms/<arch>/<profilo>/      # [gitignored] disk.qcow2 e vars.fd mutabile della singola VM
└── run/                       # [gitignored] PID file e stato delle VM in esecuzione
```

## Aggiungere una nuova architettura

1. Crea `archs/<nuova-arch>/arch.conf` (copiando ad esempio `archs/arm64/arch.conf`) impostando `QEMU_BIN`, `MACHINE`, `CPU`, `SSH_PORT`, `VNC_DISPLAY`, `DEB_PACKAGES` e i path del firmware UEFI.
2. Aggiungi eventuali appunti in `archs/<nuova-arch>/README.md`.
3. Esegui `./lab bootstrap <nuova-arch>` e `./lab status`.
