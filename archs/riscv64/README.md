# Note architettura `riscv64`

## Specifiche QEMU / Firmware

- **Eseguibile:** `qemu-system-riscv64` (pacchetto Debian `qemu-system-riscv`)
- **Macchina e CPU:**
  - Su host `riscv64` con `/dev/kvm` accessibile: `-machine virt,acpi=off -enable-kvm -cpu host`.
  - In emulazione software TCG (o fallback senza `/dev/kvm`): `-machine virt,acpi=off -cpu rv64`.
- **Catena di boot:** OpenSBI (`opensbi-riscv64-generic-fw_dynamic.bin` in `runtime/share/qemu/`) -> EDK2 UEFI (`RISCV_VIRT_CODE.fd` su `pflash` unit 0, sola lettura; NVRAM dedicata `vars.fd` su `pflash` unit 1, 32 MiB ciascuno).
- **Porte predefinite:** SSH `2264`, SPICE `127.0.0.1:5901` (display `:1`).
- **Bus ISO / CD-ROM:** `virtio-blk` (`bootindex=0`).

## Perché `acpi=off`?

Sulla macchina `virt` RISC-V molti kernel Debian / Linux live gestiscono la scoperta dell'hardware in modo più affidabile tramite **Device Tree (DTB)** puro generato da QEMU/OpenSBI piuttosto che con le tabelle ACPI sperimentali di EDK2 RISC-V.

## Migrazione di una VM esistente da `riscv-lab`

Per spostare la VM persistente `furnace` dal precedente laboratorio senza duplicare spazio disco (operazione istantanea sullo stesso filesystem):

```bash
mkdir -p vms/riscv64/furnace
mv ../riscv-lab/furnace-riscv64.qcow2 vms/riscv64/furnace/disk.qcow2
mv ../riscv-lab/RISCV_VIRT_VARS.fd    vms/riscv64/furnace/vars.fd
```
