# Note architettura `amd64` (`x86_64`)

## Specifiche QEMU / Firmware

- **Eseguibile:** `qemu-system-x86_64` (pacchetto Debian `qemu-system-x86`)
- **Macchina:** `-machine q35` (chipset PCIe nativo moderno per UEFI e dispositivi `virtio-*-pci`)
- **Accelerazione hardware KVM:**
  - Quando l'host è `x86_64` e `/dev/kvm` è accessibile in lettura/scrittura, `penguins-lab` abilita automaticamente `-enable-kvm -cpu host`.
  - Se `/dev/kvm` non è disponibile o mancano i permessi (gruppo `kvm`), effettua fallback trasparente all'emulazione software TCG con `-cpu max`.
- **Firmware UEFI (OVMF):** `OVMF_CODE_4M.fd` (senza Secure Boot pre-attivo, su `pflash` unit 0 in sola lettura) + `OVMF_VARS_4M.fd` (NVRAM dedicata per VM su `pflash` unit 1), forniti dal pacchetto Debian `ovmf`.
- **Porte predefinite:** SSH `2267`, SPICE `127.0.0.1:5904` (display `:4`).
- **Bus ISO / CD-ROM:** `virtio-scsi` + `scsi-cd` (`/dev/sr0`).
- **Grafica:** `-vga none` + `-device bochs-display,xres=1280,yres=720` per esporre un singolo framebuffer UEFI GOP su SPICE (senza duplicare la scheda `stdvga` legacy di `q35`).

## Uso su Debian standard vs Proxmox

- **Su Debian standard:** esegui `./lab setup` (o `./lab deps`) per verificare `/dev/kvm` e installare i pacchetti di sistema (`qemu-system-x86`, `ovmf`, `qemu-utils`, `qemu-system-modules-spice`, ecc.); `lab` userà direttamente i binari e i firmware UEFI di sistema senza richiedere `./lab bootstrap`.
- **Su Proxmox (o in modalità isolata rootless):** esegui `./lab bootstrap amd64` per estrarre QEMU e OVMF in `./runtime/` senza conflitti con `pve-qemu-kvm`.
