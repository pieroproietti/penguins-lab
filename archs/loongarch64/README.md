# Note architettura `loongarch64` (`loong64` in Debian)

## Specifiche QEMU / Firmware

- **Eseguibile:** `qemu-system-loongarch64` (fornito dal pacchetto Debian `qemu-system-misc`; `./lab bootstrap` estrae solo il binario `qemu-system-loongarch64`)
- **Macchina e CPU:** `-machine virt -cpu la464` (Loongson 3A5000 / LA464)
- **Firmware UEFI:** `QEMU_EFI.fd` e `QEMU_VARS.fd` (16 MiB ciascuno, estratti da `qemu-efi-loongarch64` e normalizzati in `runtime/firmware/LOONGARCH_VIRT_CODE.fd` e `LOONGARCH_VIRT_VARS.fd`).
- **Porte predefinite:** SSH `2266`, SPICE `127.0.0.1:5903` (display `:3`).
- **Bus ISO / CD-ROM:** `virtio-scsi` + `scsi-cd`.

## Requisiti minimi e note

- **RAM minima:** La macchina `virt` di `qemu-system-loongarch64` con firmware EDK2 richiede almeno **2 GiB** di RAM (il profilo standard usa `4G`).
- **Nomenclatura Debian:** Nei repository Debian Ports / Trixie l'architettura del pacchetto guest si chiama **`loong64`**, mentre la tripla GNU e l'emulatore QEMU usano **`loongarch64`**.
- **Bootloader EFI:** Il percorso fallback UEFI rimovibile cercato dal firmware è `\EFI\BOOT\BOOTLOONGARCH64.EFI`.
