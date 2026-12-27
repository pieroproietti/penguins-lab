package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func newCompletionCmd(rootCmd *cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "completion [bash|zsh|fish|install|uninstall]",
		Short: "Stampa o installa l'autocomplete per la shell (bash, zsh, fish)",
		Args:  cobra.MaximumNArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return []string{
				"bash\tStampa lo script di completamento Bash",
				"zsh\tStampa lo script di completamento Zsh",
				"fish\tStampa lo script di completamento Fish",
				"install\tInstalla il completamento Bash in ~/.local/share/bash-completion/completions/lab",
				"uninstall\tRimuove il completamento Bash utente",
			}, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			action := "bash"
			if len(args) > 0 {
				action = args[0]
			}

			out := cmd.OutOrStdout()
			compDest := bashCompletionDestPath()

			switch action {
			case "bash":
				script, err := generateBashCompletion(rootCmd)
				if err != nil {
					return err
				}
				_, err = out.Write(script)
				return err

			case "zsh":
				return rootCmd.GenZshCompletion(out)

			case "fish":
				return rootCmd.GenFishCompletion(out, true)

			case "install":
				script, err := generateBashCompletion(rootCmd)
				if err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Dir(compDest), 0o755); err != nil {
					return err
				}
				// Rimuove eventuali vecchi symlink (es. a completions/lab.bash) prima di scrivere
				_ = os.Remove(compDest)
				if err := os.WriteFile(compDest, script, 0o644); err != nil {
					return err
				}
				fmt.Fprintf(out, "==> Autocomplete Bash installato in: %s\n", compDest)
				fmt.Fprintln(out, "    È attivo automaticamente nelle nuove shell (sia per './lab' che per 'lab').")
				fmt.Fprintf(out, "    Per caricarlo subito nella shell corrente: source %q\n", compDest)
				return nil

			case "uninstall":
				if _, err := os.Lstat(compDest); err == nil {
					if err := os.Remove(compDest); err != nil {
						return err
					}
					fmt.Fprintf(out, "==> Autocomplete Bash rimosso: %s\n", compDest)
				} else {
					fmt.Fprintf(out, "==> Nessun autocomplete installato in %s\n", compDest)
				}
				return nil

			default:
				return fmt.Errorf("azione sconosciuta per completion: '%s' (usa: bash, zsh, fish, install, uninstall)", action)
			}
		},
	}
	return cmd
}

func generateBashCompletion(rootCmd *cobra.Command) ([]byte, error) {
	var buf bytes.Buffer
	if err := rootCmd.GenBashCompletionV2(&buf, true); err != nil {
		return nil, err
	}
	// Registra il completamento anche quando invocato come './lab'
	buf.WriteString("\n# Attiva il completamento anche per invocazione relativa './lab'\n")
	buf.WriteString("if [[ $(type -t compopt) = \"builtin\" ]]; then\n")
	buf.WriteString("    complete -o default -F __start_lab ./lab\n")
	buf.WriteString("else\n")
	buf.WriteString("    complete -o default -o nospace -F __start_lab ./lab\n")
	buf.WriteString("fi\n")
	return buf.Bytes(), nil
}

func bashCompletionDestPath() string {
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, _ := os.UserHomeDir()
		dataHome = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dataHome, "bash-completion", "completions", "lab")
}

func completeArchs(toComplete string) []string {
	paths, err := resolvePaths()
	if err != nil {
		return nil
	}
	archs, err := config.ListArchs(paths)
	if err != nil {
		return nil
	}
	var res []string
	for _, a := range archs {
		if !strings.HasPrefix(a, toComplete) {
			continue
		}
		if cfg, err := config.LoadArch(paths, a); err == nil && cfg.Description != "" {
			res = append(res, fmt.Sprintf("%s\t%s", a, cfg.Description))
		} else {
			res = append(res, a)
		}
	}
	return res
}

func completeArchsAndVMIDs(toComplete string) []string {
	res := completeArchs(toComplete)
	paths, err := resolvePaths()
	if err != nil {
		return res
	}
	vms, err := config.LoadAllVMs(paths)
	if err != nil {
		return res
	}
	for _, inst := range vms {
		idStr := config.FormatVMID(inst.VMID)
		if strings.HasPrefix(idStr, toComplete) {
			res = append(res, fmt.Sprintf("%s\tVM %s/%s", idStr, inst.Arch, inst.Profile))
		}
	}
	return res
}

func completeRunningArchsAndVMIDs(toComplete string) []string {
	res := completeRunningArchs(toComplete)
	paths, err := resolvePaths()
	if err != nil {
		return res
	}
	vms, err := config.LoadAllVMs(paths)
	if err != nil {
		return res
	}
	for _, inst := range vms {
		idStr := config.FormatVMID(inst.VMID)
		if !strings.HasPrefix(idStr, toComplete) {
			continue
		}
		cfg, err := config.LoadArch(paths, inst.Arch)
		if err != nil {
			continue
		}
		if pid, st, running := vm.GetRunningPID(paths, cfg); running {
			if st.Profile == "" || st.Profile == inst.Profile {
				res = append(res, fmt.Sprintf("%s\tVM attiva (%s/%s, PID %d)", idStr, inst.Arch, inst.Profile, pid))
			}
		}
	}
	return res
}

func completeRunningArchs(toComplete string) []string {
	paths, err := resolvePaths()
	if err != nil {
		return nil
	}
	archs, err := config.ListArchs(paths)
	if err != nil {
		return nil
	}
	var res []string
	for _, a := range archs {
		if !strings.HasPrefix(a, toComplete) {
			continue
		}
		cfg, err := config.LoadArch(paths, a)
		if err != nil {
			continue
		}
		if pid, st, running := vm.GetRunningPID(paths, cfg); running {
			prof := st.Profile
			if prof == "" {
				prof = "attiva"
			}
			res = append(res, fmt.Sprintf("%s\tVM attiva (%s, PID %d)", a, prof, pid))
		}
	}
	return res
}

func completeProfiles(toComplete string) []string {
	paths, err := resolvePaths()
	if err != nil {
		return nil
	}
	profs, err := config.ListProfiles(paths)
	if err != nil {
		return nil
	}
	var res []string
	for _, p := range profs {
		if !strings.HasPrefix(p, toComplete) {
			continue
		}
		if cfg, err := config.LoadProfile(paths, p); err == nil && cfg.Description != "" {
			res = append(res, fmt.Sprintf("%s\t%s", p, cfg.Description))
		} else {
			res = append(res, p)
		}
	}
	return res
}

func completeConnectArgs(args []string, toComplete string) []string {
	modes := []string{
		"ssh\tConnessione SSH alla VM",
		"viewer\tClient SPICE remote-viewer",
		"tunnel\tTunnel SSH per accesso SPICE remoto",
	}
	if strings.HasPrefix(toComplete, "remote") {
		modes = append(modes, "remote-viewer\tClient SPICE remote-viewer")
	}

	paths, err := resolvePaths()
	if err != nil {
		return nil
	}
	defs, _ := config.LoadDefaults(paths)
	defUser := defs.DefaultSSHUser
	if defUser == "" {
		defUser = "artisan"
	}
	defHost := defs.RemoteTunnelHost
	if defHost == "" {
		defHost = "fabrica"
	}

	switch len(args) {
	case 0:
		// Suggerisce sia le architetture sia i VMID configurati
		return completeArchsAndVMIDs(toComplete)
	case 1:
		var comps []string
		if _, isVMID, _ := config.ParseVMIDArg(args[0]); !isVMID {
			comps = append(comps, completeProfiles(toComplete)...)
		}
		for _, m := range modes {
			name, _, _ := strings.Cut(m, "\t")
			if strings.HasPrefix(name, toComplete) {
				comps = append(comps, m)
			}
		}
		return comps
	case 2:
		if _, isVMID, _ := config.ParseVMIDArg(args[0]); isVMID {
			return completeConnectTarget(args[1], defUser, defHost)
		}
		if config.IsKnownProfile(paths, args[1]) {
			var comps []string
			for _, m := range modes {
				name, _, _ := strings.Cut(m, "\t")
				if strings.HasPrefix(name, toComplete) {
					comps = append(comps, m)
				}
			}
			return comps
		}
		return completeConnectTarget(args[1], defUser, defHost)
	case 3:
		if _, isVMID, _ := config.ParseVMIDArg(args[0]); !isVMID && config.IsKnownProfile(paths, args[1]) {
			return completeConnectTarget(args[2], defUser, defHost)
		}
	}
	return nil
}

func completeConnectTarget(mode, defUser, defHost string) []string {
	switch mode {
	case "ssh":
		return []string{defUser, "root"}
	case "tunnel":
		return []string{fmt.Sprintf("%s@%s", defUser, defHost)}
	default:
		return nil
	}
}

func completeISO(arch, cur string) ([]string, cobra.ShellCompDirective) {
	paths, err := resolvePaths()
	if err != nil {
		return []string{"iso"}, cobra.ShellCompDirectiveFilterFileExt
	}

	// Se l'utente sta digitando un percorso esplicito su filesystem (/, ./, ../, ~), delega al file completion filtrato
	if strings.HasPrefix(cur, "/") || strings.HasPrefix(cur, "./") || strings.HasPrefix(cur, "../") || strings.HasPrefix(cur, "~") {
		return []string{"iso"}, cobra.ShellCompDirectiveFilterFileExt
	}

	var tier1, tier2, tier3 []string
	seen := make(map[string]bool)
	addTier := func(tier *[]string, cand string) {
		if !seen[cand] {
			seen[cand] = true
			*tier = append(*tier, cand)
		}
	}

	isoDir := filepath.Join(paths.LabDir, "iso")
	if entries, err := os.ReadDir(isoDir); err == nil {
		for _, e := range entries {
			base := e.Name()
			if e.IsDir() {
				continue
			}
			if !strings.HasSuffix(strings.ToLower(base), ".iso") {
				continue
			}
			cand := filepath.Join("iso", base)
			if strings.HasPrefix(cand, cur) {
				switch {
				case isoMatchesArch(base, arch):
					addTier(&tier1, cand)
				case !isoHasForeignArch(base):
					addTier(&tier2, cand)
				default:
					addTier(&tier3, cand)
				}
			}
			if cur != "" && !strings.Contains(cur, "/") && strings.HasPrefix(base, cur) {
				switch {
				case isoMatchesArch(base, arch):
					addTier(&tier1, base)
				case !isoHasForeignArch(base):
					addTier(&tier2, base)
				default:
					addTier(&tier3, base)
				}
			}
		}
	}

	cwd := callerPWD()
	if !strings.Contains(cur, "/") && cwd != "" && cwd != isoDir {
		if entries, err := os.ReadDir(cwd); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				base := e.Name()
				if !strings.HasSuffix(strings.ToLower(base), ".iso") || !strings.HasPrefix(base, cur) {
					continue
				}
				switch {
				case isoMatchesArch(base, arch):
					addTier(&tier1, base)
				case !isoHasForeignArch(base):
					addTier(&tier2, base)
				default:
					addTier(&tier3, base)
				}
			}
		}
	}

	if len(tier1) > 0 {
		return tier1, cobra.ShellCompDirectiveNoFileComp
	}
	if len(tier2) > 0 {
		return tier2, cobra.ShellCompDirectiveNoFileComp
	}
	if len(tier3) > 0 && (strings.HasPrefix(cur, "iso/") || cur != "") {
		return tier3, cobra.ShellCompDirectiveNoFileComp
	}
	return []string{"iso"}, cobra.ShellCompDirectiveFilterFileExt
}

func isoMatchesArch(name, arch string) bool {
	n := strings.ToLower(name)
	switch strings.ToLower(arch) {
	case "arm64", "aarch64":
		return strings.Contains(n, "arm64") || strings.Contains(n, "aarch64")
	case "riscv64":
		return strings.Contains(n, "riscv64") || strings.Contains(n, "riscv")
	case "loong64", "loongarch64":
		return strings.Contains(n, "loong64") || strings.Contains(n, "loongarch64") || strings.Contains(n, "loongarch")
	case "amd64", "x86_64":
		return strings.Contains(n, "amd64") || strings.Contains(n, "x86_64") || strings.Contains(n, "x86-64")
	default:
		return arch != "" && strings.Contains(n, strings.ToLower(arch))
	}
}

func isoHasForeignArch(name string) bool {
	n := strings.ToLower(name)
	for _, token := range []string{
		"amd64", "x86_64", "x86-64",
		"arm64", "aarch64",
		"riscv64", "riscv",
		"loong64", "loongarch64", "loongarch",
		"i386", "i686", "ppc64", "s390x",
	} {
		if strings.Contains(n, token) {
			return true
		}
	}
	return false
}
