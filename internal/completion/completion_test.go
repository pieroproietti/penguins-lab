package completion

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCompletionScriptsAndBashDynamicVMID(t *testing.T) {
	for _, target := range []Target{TargetLab, TargetLabSetup} {
		for _, sh := range []string{"bash", "zsh", "fish"} {
			var out, errOut bytes.Buffer
			if err := Run(string(target), target, []string{sh}, func() int { return 1000 }, &out, &errOut); err != nil {
				t.Fatalf("Run(%s, %s) fallito: %v", target, sh, err)
			}
			if out.Len() == 0 {
				t.Fatalf("script vuoto per (%s, %s)", target, sh)
			}
		}
	}

	// Default senza argomento -> bash
	var defOut, errOut bytes.Buffer
	if err := Run("lab", TargetLab, nil, func() int { return 1000 }, &defOut, &errOut); err != nil {
		t.Fatalf("Run(lab, default) fallito: %v", err)
	}
	if defOut.String() != BashCompletionScript() {
		t.Fatalf("Run senza argomento deve restituire lo script bash")
	}

	// Shell non valida -> errore
	if err := Run("lab", TargetLab, []string{"tcsh"}, func() int { return 1000 }, &defOut, &errOut); err == nil {
		t.Fatalf("atteso errore per shell non supportata")
	}

	// Verifica sintattica ed esecuzione reale in bash del completamento dinamico <vmid> e <profilo>
	bashBin, err := exec.LookPath("bash")
	if err != nil {
		return
	}

	tmpHome := t.TempDir()
	qsDir := filepath.Join(tmpHome, "qemu-server")
	if err := os.MkdirAll(qsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(qsDir, "30.conf"), []byte("arch: loong64\nname: furnace\n"), 0o644)
	_ = os.WriteFile(filepath.Join(qsDir, "42.conf"), []byte("# comment\narch: riscv64\nname: trixie-rv\n"), 0o644)

	scriptPath := filepath.Join(t.TempDir(), "lab.bash")
	if err := os.WriteFile(scriptPath, []byte(BashCompletionScript()), 0o644); err != nil {
		t.Fatal(err)
	}
	setupScriptPath := filepath.Join(t.TempDir(), "lab-setup.bash")
	if err := os.WriteFile(setupScriptPath, []byte(SetupBashCompletionScript()), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, sp := range []string{scriptPath, setupScriptPath} {
		if out, err := exec.Command(bashBin, "-n", sp).CombinedOutput(); err != nil {
			t.Fatalf("errore sintassi bash in %s: %v\n%s", sp, err, string(out))
		}
	}

	// 1. `lab --home <tmpHome> start <TAB>` deve proporre i VMID 30 e 42
	probeVMIDs := `source "` + scriptPath + `"
COMP_WORDS=(lab --home "` + tmpHome + `" start "")
COMP_CWORD=4
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawVMIDs, err := exec.Command(bashBin, "-c", probeVMIDs).CombinedOutput()
	if err != nil {
		t.Fatalf("esecuzione bash completion VMID fallita: %v\n%s", err, string(rawVMIDs))
	}
	gotTokens := strings.Fields(string(rawVMIDs))
	for _, want := range []string{"30", "42", "amd64", "riscv64"} {
		if !slices.Contains(gotTokens, want) {
			t.Errorf("atteso %q nei suggerimenti 'lab start <TAB>', ottenuti: %v", want, gotTokens)
		}
	}

	// 2. `lab --home <tmpHome> destroy loong64 <TAB>` deve proporre il profilo 'furnace'
	probeProfile := `source "` + scriptPath + `"
COMP_WORDS=(lab --home "` + tmpHome + `" destroy loong64 "")
COMP_CWORD=5
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawProf, err := exec.Command(bashBin, "-c", probeProfile).CombinedOutput()
	if err != nil {
		t.Fatalf("esecuzione bash completion profilo fallita: %v\n%s", err, string(rawProf))
	}
	if strings.TrimSpace(string(rawProf)) != "furnace" {
		t.Errorf("atteso profilo 'furnace' per loong64, ottenuto %q", strings.TrimSpace(string(rawProf)))
	}
}

func TestInstallAndRemoveSystemCompletions(t *testing.T) {
	// 1. Senza /usr/share/fish: installa bash e zsh, salta fish in modalità auto
	rootNoFish := t.TempDir()
	var out bytes.Buffer
	installed, err := InstallSystemCompletions(InstallOptions{
		Target:  TargetLab,
		RootDir: rootNoFish,
		Geteuid: func() int { return 1000 },
	}, &out)
	if err != nil {
		t.Fatalf("InstallSystemCompletions (senza fish) fallito: %v", err)
	}
	if len(installed) != 2 {
		t.Fatalf("attesi 2 file (bash+zsh) senza /usr/share/fish, ottenuti %d: %v", len(installed), installed)
	}
	if _, err := os.Stat(filepath.Join(rootNoFish, "usr/share/bash-completion/completions/lab")); err != nil {
		t.Errorf("bash completion mancante: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootNoFish, "usr/local/share/zsh/site-functions/_lab")); err != nil {
		t.Errorf("zsh completion mancante: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootNoFish, "usr/share/fish/vendor_completions.d/lab.fish")); !os.IsNotExist(err) {
		t.Errorf("fish completion non doveva essere creata se /usr/share/fish non esiste")
	}

	// 2. Con /usr/share/fish presente e /etc/bash_completion.d presente (senza /usr/share/bash-completion)
	rootWithFishAndEtc := t.TempDir()
	_ = os.MkdirAll(filepath.Join(rootWithFishAndEtc, "usr/share/fish"), 0o755)
	_ = os.MkdirAll(filepath.Join(rootWithFishAndEtc, "etc/bash_completion.d"), 0o755)

	out.Reset()
	installedAll, err := InstallSystemCompletions(InstallOptions{
		Target:  TargetLab,
		RootDir: rootWithFishAndEtc,
		Geteuid: func() int { return 0 },
	}, &out)
	if err != nil {
		t.Fatalf("InstallSystemCompletions (con fish + etc) fallito: %v", err)
	}
	if len(installedAll) != 3 {
		t.Fatalf("attesi 3 file (bash+zsh+fish), ottenuti %d: %v", len(installedAll), installedAll)
	}
	for _, rel := range []string{
		"etc/bash_completion.d/lab",
		"usr/local/share/zsh/site-functions/_lab",
		"usr/share/fish/vendor_completions.d/lab.fish",
	} {
		if _, err := os.Stat(filepath.Join(rootWithFishAndEtc, rel)); err != nil {
			t.Errorf("attesa completion %s: %v", rel, err)
		}
	}

	// 3. Rimozione completa
	removed, err := RemoveSystemCompletions(rootWithFishAndEtc, &out)
	if err != nil {
		t.Fatalf("RemoveSystemCompletions fallito: %v", err)
	}
	if len(removed) != 3 {
		t.Fatalf("attesi 3 file rimossi, ottenuti %d: %v", len(removed), removed)
	}
	for _, p := range installedAll {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("file completion %s doveva essere rimosso", p)
		}
	}
}
