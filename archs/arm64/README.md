# Note architettura `arm64` (`aarch64`)

## Specifiche QEMU / Firmware

- **Eseguibile:** `qemu-system-aarch64` (pacchetto Debian `qemu-system-arm`)
- **Macchina e CPU:**
  - Su host `arm64` con `/dev/kvm` accessibile: `-machine virt,gic-version=max -enable-kvm -cpu host`.
  - In emulazione software TCG (o fallback senza `/dev/kvm`): `-machine virt -cpu cortex-a72`.
- **Firmware UEFI (AAVMF):** `AAVMF_CODE.fd` (senza Secure Boot pre-attivo, 64 MiB su `pflash` unit 0) + `AAVMF_VARS.fd` (64 MiB su `pflash` unit 1), estratti dal pacchetto `qemu-efi-aarch64`.
- **Porte predefinite:** SSH `2265`, SPICE `127.0.0.1:5902` (display `:2`).
- **Bus ISO / CD-ROM:** `virtio-scsi` + `scsi-cd` (espone `/dev/sr0`, riconosciuto nativamente da AAVMF, GRUB EFI e `live-boot` / Calamares).

## Note sulle prestazioni CPU in TCG

Su host `x86_64`, `-cpu max` abilita in QEMU l'emulazione software di *Pointer Authentication (PAuth)* e SVE/SME, rallentando sensibilmente il boot TCG.
- `cortex-a72` (ARMv8.0-A) è il default scelto perché molto più fluido e compatibile con tutte le build Debian `arm64`.
- Se occorre testare distro compilate per ARMv8.2+ (es. ISA più recenti), puoi impostare `cpu: "neoverse-n1"` oppure `cpu: "max,pauth-impdef=on"` in `arch.yaml`.

## Dimensione pflash

La macchina `virt` AArch64 richiede immagini `pflash` esattamente da **64 MiB** (`AAVMF_CODE.fd` / `AAVMF_VARS.fd`). Non usare il file `QEMU_EFI.fd` non paddato (~2-3 MiB) su `-drive if=pflash` senza prima espanderlo a 64 MiB.
