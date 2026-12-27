package bootstrap

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

// CommonDebPackages elenca i pacchetti Debian comuni estratti in runtime/ senza privilegi di root.
var CommonDebPackages = []string{
	"qemu-system-data",
	"qemu-system-modules-spice",
	"qemu-system-modules-opengl",
	"seabios",
	"ipxe-qemu",
	"libblkio1",
	"libcapstone5",
	"libdaxctl1",
	"libepoxy0",
	"libgbm1",
	"libndctl6",
	"libpmem1",
	"libspice-server1",
	"libvdeplug2t64",
	"libvirglrenderer1",
}

// Arch esegue il download e l'estrazione rootless dei pacchetti .deb e dei firmware UEFI per un'architettura.
func Arch(paths config.Paths, archName string, out io.Writer) error {
	archCfg, err := config.LoadArch(paths, archName)
	if err != nil {
		return err
	}

	fmt.Fprintln(out, "============================================================")
	fmt.Fprintf(out, "==> Bootstrap architettura: %s (%s)\n", archCfg.Name, archCfg.Description)
	fmt.Fprintln(out, "============================================================")

	for _, dir := range []string{
		filepath.Join(paths.RuntimeDir, "bin"),
		filepath.Join(paths.RuntimeDir, "lib"),
		filepath.Join(paths.RuntimeDir, "share", "qemu"),
		filepath.Join(paths.RuntimeDir, "firmware"),
	} {
		if err := os.MkdirAll(dir, 0o775); err != nil {
			return fmt.Errorf("creazione directory %s: %w", dir, err)
		}
	}

	workDir, err := os.MkdirTemp(paths.RuntimeDir, fmt.Sprintf(".bootstrap-%s.", archCfg.Name))
	if err != nil {
		return fmt.Errorf("creazione directory temporanea: %w", err)
	}
	defer os.RemoveAll(workDir)

	debsToFetch := make([]string, 0, len(CommonDebPackages)+len(archCfg.DebPackages))
	debsToFetch = append(debsToFetch, CommonDebPackages...)
	debsToFetch = append(debsToFetch, archCfg.DebPackages...)

	fmt.Fprintf(out, "==> Download pacchetti .deb (%s)...\n", strings.Join(debsToFetch, " "))
	aptArgs := append([]string{"download"}, debsToFetch...)
	aptCmd := exec.Command("apt", aptArgs...)
	aptCmd.Dir = workDir
	aptCmd.Stdout = out
	aptCmd.Stderr = out
	if err := aptCmd.Run(); err != nil {
		return fmt.Errorf("apt download fallito: %w", err)
	}

	extractDir := filepath.Join(workDir, "_extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return err
	}

	debs, err := filepath.Glob(filepath.Join(workDir, "*.deb"))
	if err != nil || len(debs) == 0 {
		return fmt.Errorf("nessun archivio .deb scaricato in %s", workDir)
	}

	fmt.Fprintln(out, "==> Estrazione archivi .deb...")
	for _, deb := range debs {
		dpkgCmd := exec.Command("dpkg-deb", "-x", deb, extractDir)
		dpkgCmd.Stdout = out
		dpkgCmd.Stderr = out
		if err := dpkgCmd.Run(); err != nil {
			return fmt.Errorf("estrazione %s fallita: %w", filepath.Base(deb), err)
		}
	}

	// 1. Eseguibile QEMU specifico dell'architettura
	srcBin := filepath.Join(extractDir, "usr", "bin", archCfg.QemuBin)
	if _, err := os.Stat(srcBin); err != nil {
		return fmt.Errorf("binario %s non trovato nei pacchetti estratti", archCfg.QemuBin)
	}
	destBin := filepath.Join(paths.RuntimeDir, "bin", archCfg.QemuBin)
	if err := copyFileFollowSymlinks(srcBin, destBin, 0o755); err != nil {
		return fmt.Errorf("copia binario %s: %w", archCfg.QemuBin, err)
	}

	// 2. Librerie condivise dell'host (preservando symlink .so e sottodirectory)
	hostMultiarch := detectHostMultiarch()
	libSrc := filepath.Join(extractDir, "usr", "lib", hostMultiarch)
	if info, err := os.Stat(libSrc); err == nil && info.IsDir() {
		if err := copyTreePreserveSymlinks(libSrc, filepath.Join(paths.RuntimeDir, "lib")); err != nil {
			return fmt.Errorf("copia librerie condivise: %w", err)
		}
	}

	// 3. Dati condivisi QEMU (ROM iPXE, keymap, VGABIOS, SeaBIOS)
	for _, relShare := range []string{
		filepath.Join("usr", "share", "qemu"),
		filepath.Join("usr", "share", "seabios"),
	} {
		shareSrc := filepath.Join(extractDir, relShare)
		if info, err := os.Stat(shareSrc); err == nil && info.IsDir() {
			if err := copyTreePreserveSymlinks(shareSrc, filepath.Join(paths.RuntimeDir, "share", "qemu")); err != nil {
				return fmt.Errorf("copia %s: %w", relShare, err)
			}
		}
	}

	// 4. File extra dichiarativi (es. OpenSBI fw_dynamic.bin su riscv64)
	for _, extra := range archCfg.ExtraExtractFiles {
		if extra.RemoveGlob != "" {
			matches, _ := filepath.Glob(filepath.Join(paths.RuntimeDir, extra.RemoveGlob))
			for _, m := range matches {
				_ = os.Remove(m)
			}
		}
		srcExtra := filepath.Join(extractDir, extra.Src)
		if _, err := os.Stat(srcExtra); err == nil {
			destExtra := filepath.Join(paths.RuntimeDir, extra.Dest)
			if err := os.MkdirAll(filepath.Dir(destExtra), 0o775); err != nil {
				return err
			}
			if err := copyFileFollowSymlinks(srcExtra, destExtra, 0o644); err != nil {
				return fmt.Errorf("copia file extra %s: %w", extra.Src, err)
			}
		}
	}

	// 5. Firmware UEFI: codice read-only + template NVRAM pulito
	fmt.Fprintln(out, "==> Installazione template firmware UEFI in runtime/firmware/...")
	codeDest := filepath.Join(paths.RuntimeDir, "firmware", archCfg.UEFICode)
	if err := copyFirstCandidate(extractDir, codeDest, archCfg.ExtractUEFICodeCandidates); err != nil {
		return err
	}
	varsDest := filepath.Join(paths.RuntimeDir, "firmware", archCfg.UEFIVarsTemplate)
	if err := copyFirstCandidate(extractDir, varsDest, archCfg.ExtractUEFIVarsCandidates); err != nil {
		return err
	}

	// 6. Verifica versione, moduli SPICE e risoluzione librerie dinamiche
	fmt.Fprintln(out, "==> Verifica binario, moduli SPICE e librerie dinamiche...")
	libDir := filepath.Join(paths.RuntimeDir, "lib")
	modDir := filepath.Join(libDir, "qemu")
	libEnv := append(os.Environ(),
		"LD_LIBRARY_PATH="+libDir,
		"QEMU_MODULE_DIR="+modDir,
	)

	verCmd := exec.Command(destBin, "--version")
	verCmd.Env = libEnv
	verOut, err := verCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("esecuzione %s --version fallita: %w\n%s", archCfg.QemuBin, err, string(verOut))
	}
	firstLine := strings.SplitN(strings.TrimSpace(string(verOut)), "\n", 2)[0]
	fmt.Fprintln(out, firstLine)

	spiceMods := []string{
		filepath.Join(modDir, "ui-spice-core.so"),
		filepath.Join(modDir, "chardev-spice.so"),
	}
	for _, m := range spiceMods {
		if _, err := os.Stat(m); err != nil {
			return fmt.Errorf("modulo SPICE mancante dopo l'estrazione: %s", m)
		}
	}

	targetsToCheck := append([]string{destBin}, spiceMods...)
	for _, target := range targetsToCheck {
		lddCmd := exec.Command("ldd", target)
		lddCmd.Env = libEnv
		lddOut, err := lddCmd.CombinedOutput()
		if err == nil {
			var missing []string
			for _, line := range strings.Split(string(lddOut), "\n") {
				if strings.Contains(line, "not found") {
					missing = append(missing, strings.TrimSpace(line))
				}
			}
			if len(missing) > 0 {
				return fmt.Errorf("librerie condivise mancanti per %s:\n  %s", filepath.Base(target), strings.Join(missing, "\n  "))
			}
		}
	}

	fmt.Fprintf(out, "==> OK: runtime '%s' pronto!\n", archCfg.Name)
	fmt.Fprintf(out, "    - Binario:  runtime/bin/%s\n", archCfg.QemuBin)
	fmt.Fprintf(out, "    - UEFI RO:  runtime/firmware/%s\n", archCfg.UEFICode)
	fmt.Fprintf(out, "    - UEFI NVR: runtime/firmware/%s\n", archCfg.UEFIVarsTemplate)
	return nil
}

func detectHostMultiarch() string {
	out, err := exec.Command("dpkg-architecture", "-qDEB_HOST_MULTIARCH").Output()
	if err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	return config.HostMultiarchTriple(runtime.GOARCH)
}

func copyFirstCandidate(extractDir, destFile string, candidates []string) error {
	for _, rel := range candidates {
		candidatePath := filepath.Join(extractDir, rel)
		if _, err := os.Stat(candidatePath); err == nil {
			return copyFileFollowSymlinks(candidatePath, destFile, 0o644)
		}
	}

	var foundFD []string
	_ = filepath.WalkDir(extractDir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".fd") {
			if rel, rErr := filepath.Rel(extractDir, path); rErr == nil {
				foundFD = append(foundFD, rel)
			}
		}
		return nil
	})

	var buf bytes.Buffer
	fmt.Fprintln(&buf, "nessun file firmware trovato tra i candidati attesi:")
	for _, rel := range candidates {
		fmt.Fprintf(&buf, "  - %s\n", rel)
	}
	if len(foundFD) > 0 {
		fmt.Fprintln(&buf, "File .fd presenti nell'estrazione:")
		for _, f := range foundFD {
			fmt.Fprintf(&buf, "  - %s\n", f)
		}
	}
	return fmt.Errorf("%s", strings.TrimSpace(buf.String()))
}

func copyFileFollowSymlinks(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	_ = os.Remove(dst)
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Chmod(mode)
}

func copyTreePreserveSymlinks(srcRoot, dstRoot string) error {
	return filepath.WalkDir(srcRoot, func(srcPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcRoot, srcPath)
		if err != nil || rel == "." {
			return err
		}
		dstPath := filepath.Join(dstRoot, rel)

		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}

		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o775); err != nil {
				return err
			}
			_ = os.RemoveAll(dstPath)
			return os.Symlink(target, dstPath)
		}

		if info.IsDir() {
			return os.MkdirAll(dstPath, 0o775)
		}

		if err := os.MkdirAll(filepath.Dir(dstPath), 0o775); err != nil {
			return err
		}
		return copyFileFollowSymlinks(srcPath, dstPath, info.Mode().Perm())
	})
}
