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
				t.Fatalf("Run(%s, %s) failed: %v", target, sh, err)
			}
			if out.Len() == 0 {
				t.Fatalf("empty script for (%s, %s)", target, sh)
			}
		}
	}

	// Default without argument -> bash
	var defOut, errOut bytes.Buffer
	if err := Run("lab", TargetLab, nil, func() int { return 1000 }, &defOut, &errOut); err != nil {
		t.Fatalf("Run(lab, default) failed: %v", err)
	}
	if defOut.String() != BashCompletionScript() {
		t.Fatalf("Run without arguments must return the bash script")
	}

	// Unsupported shell -> error
	if err := Run("lab", TargetLab, []string{"tcsh"}, func() int { return 1000 }, &defOut, &errOut); err == nil {
		t.Fatalf("expected error for unsupported shell")
	}

	// Syntax check and real bash execution of dynamic <vmid> and <profile> completion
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
			t.Fatalf("bash syntax error in %s: %v\n%s", sp, err, string(out))
		}
	}

	// 1. `lab --home <tmpHome> start <TAB>` must suggest VMIDs 30 and 42
	probeVMIDs := `source "` + scriptPath + `"
COMP_WORDS=(lab --home "` + tmpHome + `" start "")
COMP_CWORD=4
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawVMIDs, err := exec.Command(bashBin, "-c", probeVMIDs).CombinedOutput()
	if err != nil {
		t.Fatalf("bash completion VMID execution failed: %v\n%s", err, string(rawVMIDs))
	}
	gotTokens := strings.Fields(string(rawVMIDs))
	for _, want := range []string{"30", "42", "amd64", "riscv64"} {
		if !slices.Contains(gotTokens, want) {
			t.Errorf("expected %q in 'lab start <TAB>' completions, got: %v", want, gotTokens)
		}
	}

	// 2. `lab --home <tmpHome> destroy loong64 <TAB>` must suggest profile 'furnace'
	probeProfile := `source "` + scriptPath + `"
COMP_WORDS=(lab --home "` + tmpHome + `" destroy loong64 "")
COMP_CWORD=5
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawProf, err := exec.Command(bashBin, "-c", probeProfile).CombinedOutput()
	if err != nil {
		t.Fatalf("bash completion profile execution failed: %v\n%s", err, string(rawProf))
	}
	if strings.TrimSpace(string(rawProf)) != "furnace" {
		t.Errorf("expected profile 'furnace' for loong64, got %q", strings.TrimSpace(string(rawProf)))
	}

	// 3. `lab --home <tmpHome> set 30 --<TAB>` must suggest '--name' and '--delete'
	probeSetFlags := `source "` + scriptPath + `"
COMP_WORDS=(lab --home "` + tmpHome + `" set 30 "--")
COMP_CWORD=5
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawSetFlags, err := exec.Command(bashBin, "-c", probeSetFlags).CombinedOutput()
	if err != nil {
		t.Fatalf("bash completion set flags execution failed: %v\n%s", err, string(rawSetFlags))
	}
	setFlagTokens := strings.Fields(string(rawSetFlags))
	for _, want := range []string{"--name", "--delete", "--cores", "--memory"} {
		if !slices.Contains(setFlagTokens, want) {
			t.Errorf("expected %q in 'lab set 30 --<TAB>' completions, got: %v", want, setFlagTokens)
		}
	}

	// 4. `lab start --<TAB>` must only suggest VM flags (not Web UI --bind/--addr/--host/--port)
	probeStartFlags := `source "` + scriptPath + `"
COMP_WORDS=(lab start "--")
COMP_CWORD=2
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawStartFlags, err := exec.Command(bashBin, "-c", probeStartFlags).CombinedOutput()
	if err != nil {
		t.Fatalf("bash completion start flags execution failed: %v\n%s", err, string(rawStartFlags))
	}
	startFlagTokens := strings.Fields(string(rawStartFlags))
	for _, want := range []string{"--iso", "--ram", "--smp", "--foreground"} {
		if !slices.Contains(startFlagTokens, want) {
			t.Errorf("expected %q in 'lab start --<TAB>' completions, got: %v", want, startFlagTokens)
		}
	}
	for _, forbidden := range []string{"--bind", "--addr", "--host", "--port"} {
		if slices.Contains(startFlagTokens, forbidden) {
			t.Errorf("did not expect Web UI flag %q in 'lab start --<TAB>' completions: %v", forbidden, startFlagTokens)
		}
	}

	// 5. `lab web <TAB>` must suggest 'start' and 'stop', and `lab web start --<TAB>` must suggest '--bind'
	probeWebSub := `source "` + scriptPath + `"
COMP_WORDS=(lab web "")
COMP_CWORD=2
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawWebSub, err := exec.Command(bashBin, "-c", probeWebSub).CombinedOutput()
	if err != nil {
		t.Fatalf("bash completion web subcommand execution failed: %v\n%s", err, string(rawWebSub))
	}
	webSubTokens := strings.Fields(string(rawWebSub))
	for _, want := range []string{"start", "stop"} {
		if !slices.Contains(webSubTokens, want) {
			t.Errorf("expected %q in 'lab web <TAB>' completions, got: %v", want, webSubTokens)
		}
	}

	probeWebStartFlags := `source "` + scriptPath + `"
COMP_WORDS=(lab web start "--")
COMP_CWORD=3
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawWebStartFlags, err := exec.Command(bashBin, "-c", probeWebStartFlags).CombinedOutput()
	if err != nil {
		t.Fatalf("bash completion web start flags execution failed: %v\n%s", err, string(rawWebStartFlags))
	}
	webStartFlagTokens := strings.Fields(string(rawWebStartFlags))
	for _, want := range []string{"--bind", "--addr", "--host", "--port"} {
		if !slices.Contains(webStartFlagTokens, want) {
			t.Errorf("expected %q in 'lab web start --<TAB>' completions, got: %v", want, webStartFlagTokens)
		}
	}

	// 6. `lab token <TAB>` must suggest 'create', 'list', 'delete'
	probeTokenSub := `source "` + scriptPath + `"
COMP_WORDS=(lab token "")
COMP_CWORD=2
_lab_completions
printf '%s\n' "${COMPREPLY[@]}"
`
	rawTokenSub, err := exec.Command(bashBin, "-c", probeTokenSub).CombinedOutput()
	if err != nil {
		t.Fatalf("bash completion token subcommand failed: %v\n%s", err, string(rawTokenSub))
	}
	tokenSubTokens := strings.Fields(string(rawTokenSub))
	for _, want := range []string{"create", "list", "delete"} {
		if !slices.Contains(tokenSubTokens, want) {
			t.Errorf("expected %q in 'lab token <TAB>' completions, got: %v", want, tokenSubTokens)
		}
	}
}

func TestInstallAndRemoveSystemCompletions(t *testing.T) {
	// 1. Without /usr/share/fish: installs bash and zsh, skips fish in auto mode
	rootNoFish := t.TempDir()
	var out bytes.Buffer
	installed, err := InstallSystemCompletions(InstallOptions{
		Target:  TargetLab,
		RootDir: rootNoFish,
		Geteuid: func() int { return 1000 },
	}, &out)
	if err != nil {
		t.Fatalf("InstallSystemCompletions (without fish) failed: %v", err)
	}
	if len(installed) != 2 {
		t.Fatalf("expected 2 files (bash+zsh) without /usr/share/fish, got %d: %v", len(installed), installed)
	}
	if _, err := os.Stat(filepath.Join(rootNoFish, "usr/share/bash-completion/completions/lab")); err != nil {
		t.Errorf("missing bash completion: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootNoFish, "usr/local/share/zsh/site-functions/_lab")); err != nil {
		t.Errorf("missing zsh completion: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootNoFish, "usr/share/fish/vendor_completions.d/lab.fish")); !os.IsNotExist(err) {
		t.Errorf("fish completion should not be created when /usr/share/fish does not exist")
	}

	// 2. With /usr/share/fish and /etc/bash_completion.d present (without /usr/share/bash-completion)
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
		t.Fatalf("InstallSystemCompletions (with fish + etc) failed: %v", err)
	}
	if len(installedAll) != 3 {
		t.Fatalf("expected 3 files (bash+zsh+fish), got %d: %v", len(installedAll), installedAll)
	}
	for _, rel := range []string{
		"etc/bash_completion.d/lab",
		"usr/local/share/zsh/site-functions/_lab",
		"usr/share/fish/vendor_completions.d/lab.fish",
	} {
		if _, err := os.Stat(filepath.Join(rootWithFishAndEtc, rel)); err != nil {
			t.Errorf("expected completion %s: %v", rel, err)
		}
	}

	// 3. Complete removal
	removed, err := RemoveSystemCompletions(rootWithFishAndEtc, &out)
	if err != nil {
		t.Fatalf("RemoveSystemCompletions failed: %v", err)
	}
	if len(removed) != 3 {
		t.Fatalf("expected 3 removed files, got %d: %v", len(removed), removed)
	}
	for _, p := range installedAll {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("completion file %s should have been removed", p)
		}
	}
}
