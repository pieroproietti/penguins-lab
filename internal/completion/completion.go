package completion

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Target identifica il binario per cui generare o installare gli script di autocompletion.
type Target string

const (
	TargetLab      Target = "lab"
	TargetLabSetup Target = "lab-setup"
)

const (
	BashCompletionDir      = "/usr/share/bash-completion/completions"
	BashCompletionEtcDir   = "/etc/bash_completion.d"
	ZshSiteFunctionsDir    = "/usr/local/share/zsh/site-functions"
	ZshVendorCompletionDir = "/usr/share/zsh/vendor-completions"
	FishBaseDir            = "/usr/share/fish"
	FishCompletionDir      = "/usr/share/fish/vendor_completions.d"
)

// InstallOptions configura l'installazione su filesystem delle completion di sistema.
type InstallOptions struct {
	Target  Target
	Shell   string // "", "all", "bash", "zsh", "fish"
	RootDir string
	Geteuid func() int
}

// Run gestisce il sottocomando `<prog> completion [bash|zsh|fish] [--install] [--root <dir>]`,
// modellato su `penguins-eggs/src/cmd/completion.go`.
func Run(progName string, target Target, args []string, geteuid func() int, out, errOut io.Writer) error {
	if progName == "" {
		progName = string(target)
	}
	if geteuid == nil {
		geteuid = os.Geteuid
	}

	// Accetta la shell sia prima dei flag (`lab completion bash --install`)
	// sia dopo i flag (`lab completion --install --root /tmp bash`).
	shellArg := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if args[0] == "help" {
			PrintUsage(out, progName)
			return nil
		}
		shellArg = strings.ToLower(strings.TrimSpace(args[0]))
		args = args[1:]
	}

	fs := flag.NewFlagSet("completion", flag.ContinueOnError)
	fs.SetOutput(errOut)
	installSys := fs.Bool("install", false, "Installa gli script di completion a livello di sistema")
	rootDir := fs.String("root", "/", "Directory radice target per --install")
	fs.Usage = func() {
		PrintUsage(out, progName)
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if shellArg == "" && fs.NArg() > 0 {
		shellArg = strings.ToLower(strings.TrimSpace(fs.Arg(0)))
		if fs.NArg() > 1 {
			return fmt.Errorf("argomento non supportato per 'completion': %s", fs.Arg(1))
		}
	}
	if shellArg == "help" {
		PrintUsage(out, progName)
		return nil
	}

	if *installSys {
		_, err := InstallSystemCompletions(InstallOptions{
			Target:  target,
			Shell:   shellArg,
			RootDir: *rootDir,
			Geteuid: geteuid,
		}, out)
		return err
	}

	if shellArg == "" {
		shellArg = "bash"
	}

	script, err := ScriptFor(target, shellArg)
	if err != nil {
		PrintUsage(errOut, progName)
		return err
	}
	_, err = io.WriteString(out, script)
	return err
}

// PrintUsage stampa il messaggio di aiuto per `<prog> completion`.
func PrintUsage(out io.Writer, progName string) {
	if progName == "" {
		progName = "lab"
	}
	fmt.Fprintf(out, `Genera o installa gli script di autocompletion della shell per %s

Uso:
  %s completion [bash|zsh|fish]
  sudo %s completion --install [bash|zsh|fish]

Esempi:
  # Attiva subito nella sessione Bash corrente:
  source <(%s completion bash)

  # Installa a livello di sistema (Bash, Zsh, Fish):
  sudo %s completion --install

Opzioni:
  --install        Installa i file di completion a livello di sistema
  --root <dir>     Directory radice target per --install (default "/")
  -h, --help       Mostra questo messaggio di aiuto
`, progName, progName, progName, progName, progName)
}

// ScriptFor restituisce lo script di completion per il target (`lab` o `lab-setup`) e la shell richiesta.
func ScriptFor(target Target, shell string) (string, error) {
	sh := strings.ToLower(strings.TrimSpace(shell))
	switch target {
	case "", TargetLab:
		switch sh {
		case "bash":
			return BashCompletionScript(), nil
		case "zsh":
			return ZshCompletionScript(), nil
		case "fish":
			return FishCompletionScript(), nil
		}
	case TargetLabSetup:
		switch sh {
		case "bash":
			return SetupBashCompletionScript(), nil
		case "zsh":
			return SetupZshCompletionScript(), nil
		case "fish":
			return SetupFishCompletionScript(), nil
		}
	default:
		return "", fmt.Errorf("target completion sconosciuto: %q", target)
	}
	return "", fmt.Errorf("shell sconosciuta %q (supportate: bash, zsh, fish)", shell)
}

// InstallSystemCompletions installa gli script di completion nel filesystem radice (`/` o `opts.RootDir`):
//   - Bash: `/usr/share/bash-completion/completions/<bin>` (o `/etc/bash_completion.d/<bin>` se è l'unica presente)
//   - Zsh:  `/usr/local/share/zsh/site-functions/_<bin>` (creando la directory se non esiste)
//   - Fish: `/usr/share/fish/vendor_completions.d/<bin>.fish` (se `/usr/share/fish` esiste o se `fish` è richiesta esplicitamente)
func InstallSystemCompletions(opts InstallOptions, out io.Writer) ([]string, error) {
	target := opts.Target
	if target == "" {
		target = TargetLab
	}
	binName := string(target)

	rootDir := strings.TrimSpace(opts.RootDir)
	if rootDir == "" {
		rootDir = "/"
	}
	cleanRoot := filepath.Clean(rootDir)

	geteuid := opts.Geteuid
	if geteuid == nil {
		geteuid = os.Geteuid
	}
	if cleanRoot == "/" && geteuid() != 0 {
		return nil, fmt.Errorf("l'installazione di sistema delle completion richiede privilegi root (usa 'sudo %s completion --install')", binName)
	}

	shell := strings.ToLower(strings.TrimSpace(opts.Shell))
	switch shell {
	case "", "all", "bash", "zsh", "fish":
	default:
		return nil, fmt.Errorf("shell non supportata: %q (valori validi: bash, zsh, fish)", opts.Shell)
	}

	type item struct {
		shellName string
		destPath  string
		content   string
	}

	var items []item

	if shell == "" || shell == "all" || shell == "bash" {
		bashDest := resolveBashDest(cleanRoot, binName)
		script, err := ScriptFor(target, "bash")
		if err != nil {
			return nil, err
		}
		items = append(items, item{shellName: "bash", destPath: bashDest, content: script})
	}

	if shell == "" || shell == "all" || shell == "zsh" {
		zshDest := rootJoin(cleanRoot, filepath.Join(ZshSiteFunctionsDir, "_"+binName))
		script, err := ScriptFor(target, "zsh")
		if err != nil {
			return nil, err
		}
		items = append(items, item{shellName: "zsh", destPath: zshDest, content: script})
	}

	if shell == "fish" || ((shell == "" || shell == "all") && isDir(rootJoin(cleanRoot, FishBaseDir))) {
		fishDest := rootJoin(cleanRoot, filepath.Join(FishCompletionDir, binName+".fish"))
		script, err := ScriptFor(target, "fish")
		if err != nil {
			return nil, err
		}
		items = append(items, item{shellName: "fish", destPath: fishDest, content: script})
	}

	installed := make([]string, 0, len(items))
	for _, it := range items {
		if err := os.MkdirAll(filepath.Dir(it.destPath), 0o755); err != nil {
			return installed, fmt.Errorf("creazione directory %s fallita: %w", filepath.Dir(it.destPath), err)
		}
		if err := os.WriteFile(it.destPath, []byte(it.content), 0o644); err != nil {
			return installed, fmt.Errorf("scrittura %s fallita: %w", it.destPath, err)
		}
		installed = append(installed, it.destPath)
		if out != nil {
			fmt.Fprintf(out, "  [OK] Completion %s installata in %s\n", it.shellName, it.destPath)
		}
	}
	return installed, nil
}

// CandidateSystemPaths restituisce tutti i possibili percorsi di completion installati per `lab` e `lab-setup`.
func CandidateSystemPaths(rootDir string) []string {
	cleanRoot := strings.TrimSpace(rootDir)
	if cleanRoot == "" {
		cleanRoot = "/"
	}
	cleanRoot = filepath.Clean(cleanRoot)

	var paths []string
	for _, bin := range []string{string(TargetLab), string(TargetLabSetup)} {
		for _, rel := range []string{
			filepath.Join(BashCompletionDir, bin),
			filepath.Join(BashCompletionEtcDir, bin),
			filepath.Join(ZshSiteFunctionsDir, "_"+bin),
			filepath.Join(ZshVendorCompletionDir, "_"+bin),
			filepath.Join(FishCompletionDir, bin+".fish"),
		} {
			paths = append(paths, rootJoin(cleanRoot, rel))
		}
	}
	return paths
}

// RemoveSystemCompletions rimuove tutti i file di completion installati per `lab` e `lab-setup` sotto `rootDir`.
func RemoveSystemCompletions(rootDir string, out io.Writer) ([]string, error) {
	var removed []string
	for _, p := range CandidateSystemPaths(rootDir) {
		err := os.Remove(p)
		if err == nil {
			removed = append(removed, p)
			if out != nil {
				fmt.Fprintf(out, "  [REMOVED] %s\n", p)
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return removed, fmt.Errorf("rimozione completion %s fallita: %w", p, err)
		}
	}
	return removed, nil
}

func resolveBashDest(cleanRoot, binName string) string {
	usrCompDir := rootJoin(cleanRoot, BashCompletionDir)
	etcCompDir := rootJoin(cleanRoot, BashCompletionEtcDir)
	if isDir(usrCompDir) {
		return filepath.Join(usrCompDir, binName)
	}
	if isDir(etcCompDir) {
		return filepath.Join(etcCompDir, binName)
	}
	return filepath.Join(usrCompDir, binName)
}

func rootJoin(cleanRoot, absRel string) string {
	if cleanRoot == "/" {
		return filepath.Clean("/" + strings.TrimPrefix(absRel, "/"))
	}
	return filepath.Join(cleanRoot, strings.TrimPrefix(absRel, "/"))
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// BashCompletionScript restituisce lo script completo di autocompletion Bash per `lab`,
// incluso il completamento dinamico dei `<vmid>` e dei profili da `<data_dir>/qemu-server/*.conf`.
func BashCompletionScript() string {
	return `# bash completion for penguins-lab (lab)
# Load dynamically with: source <(lab completion bash)

_lab_complete_dirs() {
    local cur="$1"
    type compopt &>/dev/null && compopt -o dirnames 2>/dev/null
    COMPREPLY=( $(compgen -d -- "${cur}") )
}

_lab_extract_home_flag() {
    local i word
    for (( i=1; i < COMP_CWORD; i++ )); do
        word="${COMP_WORDS[i]}"
        if [[ "${word}" == "--home" && $((i+1)) -lt ${#COMP_WORDS[@]} ]]; then
            printf '%s\n' "${COMP_WORDS[i+1]}"
            return 0
        elif [[ "${word}" == --home=* ]]; then
            printf '%s\n' "${word#--home=}"
            return 0
        fi
    done
    if [[ -n "${PENGUINS_LAB_HOME:-}" ]]; then
        printf '%s\n' "${PENGUINS_LAB_HOME}"
        return 0
    fi
    return 1
}

_lab_qemu_server_dirs() {
    local custom_home
    if custom_home="$(_lab_extract_home_flag)"; then
        [[ -d "${custom_home}/qemu-server" ]] && printf '%s\n' "${custom_home}/qemu-server"
        return 0
    fi
    [[ -d "/var/lib/penguins-lab/qemu-server" ]] && printf '%s\n' "/var/lib/penguins-lab/qemu-server"
    if [[ -n "${HOME:-}" && -d "${HOME}/.local/share/penguins-lab/qemu-server" ]]; then
        printf '%s\n' "${HOME}/.local/share/penguins-lab/qemu-server"
    fi
}

_lab_list_vmids() {
    local d f base
    while IFS= read -r d; do
        [[ -z "${d}" ]] && continue
        for f in "${d}"/*.conf; do
            [[ -f "${f}" ]] || continue
            base="${f##*/}"
            printf '%s\n' "${base%.conf}"
        done
    done < <(_lab_qemu_server_dirs)
}

_lab_normalize_arch() {
    case "$1" in
        amd64|x86_64|x86-64) printf 'amd64' ;;
        arm64|aarch64)       printf 'arm64' ;;
        loong64|loongarch64|loongarch) printf 'loong64' ;;
        riscv64|riscv)       printf 'riscv64' ;;
        *)                   printf '%s' "$1" ;;
    esac
}

_lab_list_profiles_for_arch() {
    local want_arch d f cfg_arch cfg_name line key val
    want_arch="$(_lab_normalize_arch "$1")"
    while IFS= read -r d; do
        [[ -z "${d}" ]] && continue
        for f in "${d}"/*.conf; do
            [[ -f "${f}" ]] || continue
            cfg_arch=""
            cfg_name=""
            while IFS= read -r line; do
                [[ "${line}" =~ ^[[:space:]]*(#|$) ]] && continue
                [[ "${line}" =~ ^[[:space:]]*\[.*\] ]] && break
                [[ "${line}" == *:* ]] || continue
                key="${line%%:*}"
                val="${line#*:}"
                key="${key#"${key%%[![:space:]]*}"}"
                key="${key%"${key##*[![:space:]]}"}"
                val="${val#"${val%%[![:space:]]*}"}"
                val="${val%"${val##*[![:space:]]}"}"
                case "${key}" in
                    arch) cfg_arch="$(_lab_normalize_arch "${val}")" ;;
                    name) cfg_name="${val}" ;;
                esac
            done < "${f}"
            if [[ "${cfg_arch}" == "${want_arch}" && -n "${cfg_name}" ]]; then
                printf '%s\n' "${cfg_name}"
            fi
        done
    done < <(_lab_qemu_server_dirs)
}

_lab_complete_isos() {
    local cur="$1"
    type compopt &>/dev/null && compopt -o filenames 2>/dev/null
    local IFS=$'\n'
    local candidates=( $(compgen -d -- "${cur}") $(compgen -f -X '!*.[iI][sS][oO]' -- "${cur}") )
    local iso_dir="" custom_home f base
    if [[ -n "${PENGUINS_LAB_ISO_DIR:-}" && -d "${PENGUINS_LAB_ISO_DIR}" ]]; then
        iso_dir="${PENGUINS_LAB_ISO_DIR}"
    elif custom_home="$(_lab_extract_home_flag)" && [[ -d "${custom_home}/iso" ]]; then
        iso_dir="${custom_home}/iso"
    elif [[ -d "/var/lib/vz/template/iso" ]]; then
        iso_dir="/var/lib/vz/template/iso"
    elif [[ -d "/var/lib/penguins-lab/iso" ]]; then
        iso_dir="/var/lib/penguins-lab/iso"
    fi
    if [[ -n "${iso_dir}" ]]; then
        for f in "${iso_dir}"/*.[iI][sS][oO]; do
            [[ -f "${f}" ]] || continue
            base="iso/${f##*/}"
            if [[ "${base}" == "${cur}"* ]]; then
                candidates+=( "${base}" )
            fi
        done
    fi
    COMPREPLY=( "${candidates[@]}" )
}

_lab_is_arch_token() {
    case "$1" in
        amd64|x86_64|arm64|aarch64|loong64|loongarch64|riscv64|riscv) return 0 ;;
        *) return 1 ;;
    esac
}

_lab_completions() {
    local cur prev cmd i word
    local -a pos_args=()
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    local top_cmds="completion connect create destroy help list reboot setup ssh start status stop uninstall version web"
    local archs="amd64 arm64 loong64 riscv64"

    # Identify primary subcommand and its positional arguments (skipping global/command flags with values)
    cmd=""
    for (( i=1; i < COMP_CWORD; i++ )); do
        word="${COMP_WORDS[i]}"
        case "${word}" in
            --home|--vmid|--size|-s|--ram|--smp|--iso|--addr|--timeout|--prefix|--root)
                (( i++ ))
                continue
                ;;
            -*)
                continue
                ;;
        esac
        if [[ -z "${cmd}" ]]; then
            cmd="${word}"
        else
            pos_args+=( "${word}" )
        fi
    done

    # 1. Complete arguments for flags taking a value
    case "${prev}" in
        --home|--prefix|--root)
            _lab_complete_dirs "${cur}"
            return 0
            ;;
        --iso)
            _lab_complete_isos "${cur}"
            return 0
            ;;
        --addr)
            COMPREPLY=( $(compgen -W "127.0.0.1:7006 0.0.0.0:7006" -- "${cur}") )
            return 0
            ;;
        --size|-s)
            COMPREPLY=( $(compgen -W "16G 32G 64G 128G" -- "${cur}") )
            return 0
            ;;
        --ram)
            COMPREPLY=( $(compgen -W "1G 2G 4G 8G 16G" -- "${cur}") )
            return 0
            ;;
        --smp)
            COMPREPLY=( $(compgen -W "1 2 4 8" -- "${cur}") )
            return 0
            ;;
        --timeout)
            COMPREPLY=( $(compgen -W "3 5 10 30" -- "${cur}") )
            return 0
            ;;
    esac

    # 2. No subcommand selected yet
    if [[ -z "${cmd}" ]]; then
        if [[ "${cur}" == -* ]]; then
            COMPREPLY=( $(compgen -W "--home --help -h --version -v" -- "${cur}") )
        else
            COMPREPLY=( $(compgen -W "${top_cmds}" -- "${cur}") )
        fi
        return 0
    fi

    # 3. Subcommand-specific completions
    case "${cmd}" in
        help)
            COMPREPLY=( $(compgen -W "${top_cmds}" -- "${cur}") )
            return 0
            ;;

        version|list|status)
            COMPREPLY=( $(compgen -W "--help -h" -- "${cur}") )
            return 0
            ;;

        completion)
            local has_shell=""
            for word in "${pos_args[@]}"; do
                case "${word}" in
                    bash|zsh|fish) has_shell=1 ;;
                esac
            done
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--install --root --help -h" -- "${cur}") )
            elif [[ -z "${has_shell}" ]]; then
                COMPREPLY=( $(compgen -W "bash zsh fish" -- "${cur}") )
            else
                COMPREPLY=( $(compgen -W "--install --root --help -h" -- "${cur}") )
            fi
            return 0
            ;;

        create|init)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--vmid --size -s --ram --smp --iso --help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                COMPREPLY=( $(compgen -W "${archs}" -- "${cur}") )
            fi
            return 0
            ;;

        start|up)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--addr -d --daemon --foreground --iso --ram --smp --help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                local vmids="$(_lab_list_vmids)"
                COMPREPLY=( $(compgen -W "${vmids} ${archs}" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            fi
            return 0
            ;;

        stop)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "-f --force --all --timeout --help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                local vmids="$(_lab_list_vmids)"
                COMPREPLY=( $(compgen -W "${vmids} all ${archs}" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            fi
            return 0
            ;;

        reboot)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                local vmids="$(_lab_list_vmids)"
                COMPREPLY=( $(compgen -W "${vmids} ${archs}" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            fi
            return 0
            ;;

        destroy)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "-y --yes --help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                local vmids="$(_lab_list_vmids)"
                COMPREPLY=( $(compgen -W "${vmids} ${archs}" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            fi
            return 0
            ;;

        connect)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--help -h" -- "${cur}") )
                return 0
            fi
            local vmids="$(_lab_list_vmids)"
            if [[ ${#pos_args[@]} -eq 0 ]]; then
                COMPREPLY=( $(compgen -W "ssh viewer spice ${vmids} ${archs}" -- "${cur}") )
            elif [[ "${pos_args[0]}" == "ssh" || "${pos_args[0]}" == "viewer" || "${pos_args[0]}" == "spice" ]]; then
                if [[ ${#pos_args[@]} -eq 1 ]]; then
                    COMPREPLY=( $(compgen -W "${vmids} ${archs}" -- "${cur}") )
                elif [[ ${#pos_args[@]} -eq 2 ]] && _lab_is_arch_token "${pos_args[1]}"; then
                    local profs="$(_lab_list_profiles_for_arch "${pos_args[1]}")"
                    COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
                elif [[ "${pos_args[0]}" == "ssh" ]]; then
                    COMPREPLY=( $(compgen -W "artisan root" -- "${cur}") )
                fi
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            fi
            return 0
            ;;

        ssh)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                local vmids="$(_lab_list_vmids)"
                COMPREPLY=( $(compgen -W "${vmids} ${archs}" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            else
                COMPREPLY=( $(compgen -W "artisan root" -- "${cur}") )
            fi
            return 0
            ;;

        setup|deps)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--check -y --yes --no-gui --help -h" -- "${cur}") )
            else
                COMPREPLY=( $(compgen -W "${archs} host native all" -- "${cur}") )
            fi
            return 0
            ;;

        uninstall)
            COMPREPLY=( $(compgen -W "--purge -y --yes --prefix --usr-bin --root --help -h" -- "${cur}") )
            return 0
            ;;

        web)
            COMPREPLY=( $(compgen -W "--addr --help -h" -- "${cur}") )
            return 0
            ;;
    esac
}

complete -F _lab_completions lab
`
}

// ZshCompletionScript restituisce lo script di completion Zsh per `lab`.
func ZshCompletionScript() string {
	return `#compdef lab

_lab_qemu_server_dirs() {
    local i
    for (( i=2; i < CURRENT; i++ )); do
        if [[ "${words[i]}" == "--home" && $((i+1)) -le ${#words[@]} ]]; then
            [[ -d "${words[i+1]}/qemu-server" ]] && print -r -- "${words[i+1]}/qemu-server"
            return
        elif [[ "${words[i]}" == --home=* ]]; then
            local h="${words[i]#--home=}"
            [[ -d "${h}/qemu-server" ]] && print -r -- "${h}/qemu-server"
            return
        fi
    done
    if [[ -n "${PENGUINS_LAB_HOME:-}" ]]; then
        [[ -d "${PENGUINS_LAB_HOME}/qemu-server" ]] && print -r -- "${PENGUINS_LAB_HOME}/qemu-server"
        return
    fi
    [[ -d "/var/lib/penguins-lab/qemu-server" ]] && print -r -- "/var/lib/penguins-lab/qemu-server"
    [[ -n "${HOME:-}" && -d "${HOME}/.local/share/penguins-lab/qemu-server" ]] && print -r -- "${HOME}/.local/share/penguins-lab/qemu-server"
}

_lab_targets() {
    local -a targets archs
    local d f vmid cfg_arch cfg_name line k v
    for d in $(_lab_qemu_server_dirs); do
        for f in "${d}"/*.conf(N); do
            vmid="${${f:t}%.conf}"
            cfg_arch=""
            cfg_name=""
            while IFS= read -r line; do
                [[ "${line}" == [[:space:]]#\#* || -z "${line//[[:space:]]/}" ]] && continue
                [[ "${line}" == [[:space:]]#\[* ]] && break
                [[ "${line}" == *:* ]] || continue
                k="${${line%%:*}//[[:space:]]/}"
                v="${${line#*:}#[[:space:]]#}"
                case "${k}" in
                    arch) cfg_arch="${v}" ;;
                    name) cfg_name="${v}" ;;
                esac
            done < "${f}"
            targets+=( "${vmid}:VM ${vmid} (${cfg_arch:-vm} / ${cfg_name:-profile})" )
        done
    done
    archs=(
        'amd64:Architettura x86_64 / amd64'
        'arm64:Architettura AArch64 / arm64'
        'loong64:Architettura LoongArch64 / loong64'
        'riscv64:Architettura RISC-V 64-bit / riscv64'
    )
    _describe 'vmid' targets
    _describe 'arch' archs
}

_lab() {
    local -a commands
    commands=(
        'completion:Genera o installa script di autocompletion (bash, zsh, fish)'
        'connect:Apre il viewer grafico SPICE o una sessione SSH verso una VM'
        'create:Crea una nuova VM multi-architettura'
        'destroy:Elimina definitivamente una VM e il relativo <vmid>.conf'
        'help:Mostra aiuto sui comandi'
        'list:Elenca tutte le VM configurate e il loro stato'
        'reboot:Riavvia a caldo una VM attiva via QMP'
        'setup:Verifica o prepara pacchetti QEMU/UEFI e runtime isolato'
        'ssh:Apre una sessione SSH verso una VM'
        'start:Avvia una VM o il demone Web UI in background'
        'status:Alias di list'
        'stop:Arresta una VM o il demone Web UI'
        'uninstall:Disinstalla lab e gli asset di sistema'
        'version:Mostra la versione di penguins-lab'
        'web:Avvia la Web UI in foreground'
    )

    if (( CURRENT == 2 )); then
        if [[ "${words[CURRENT]}" == -* ]]; then
            _arguments \
                '--home[Directory radice dei dati]:dir:_files -/' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '--version[Mostra versione]' \
                '-v[Mostra versione]'
        else
            _describe 'command' commands
        fi
        return
    fi

    local subcmd="" i=2
    while (( i < CURRENT )); do
        case "${words[i]}" in
            --home) (( i += 2 )); continue ;;
            --home=*) (( i++ )); continue ;;
            -*) (( i++ )); continue ;;
            *) subcmd="${words[i]}"; break ;;
        esac
    done

    if [[ -z "${subcmd}" ]]; then
        _describe 'command' commands
        return
    fi

    case "${subcmd}" in
        completion)
            _arguments \
                '--install[Installa i file di completion a livello di sistema]' \
                '--root[Directory radice target per --install]:dir:_files -/' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:shell:(bash zsh fish)'
            ;;
        create|init)
            _arguments \
                '--vmid[VMID esplicito (01-99)]:vmid:' \
                '--size[Dimensione disco qcow2 (es. 32G)]:size:(16G 32G 64G 128G)' \
                '-s[Dimensione disco qcow2]:size:(16G 32G 64G 128G)' \
                '--ram[Memoria RAM (es. 4G)]:ram:(1G 2G 4G 8G 16G)' \
                '--smp[Numero vCPU]:smp:(1 2 4 8)' \
                '--iso[Immagine ISO di boot]:iso:_files -g "*.iso"' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:arch:(amd64 arm64 loong64 riscv64)' \
                '2:profile:'
            ;;
        start|up)
            _arguments \
                '--addr[Indirizzo ascolto demone Web UI]:addr:(127.0.0.1:7006 0.0.0.0:7006)' \
                '-d[Avvia in modalità demone]' \
                '--daemon[Avvia in modalità demone]' \
                '--foreground[Avvia QEMU in foreground]' \
                '--iso[Immagine ISO di boot]:iso:_files -g "*.iso"' \
                '--ram[Override RAM]:ram:(1G 2G 4G 8G 16G)' \
                '--smp[Override vCPU]:smp:(1 2 4 8)' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:target:_lab_targets'
            ;;
        stop)
            _arguments \
                '-f[Arresto forzato]' \
                '--force[Arresto forzato]' \
                '--all[Arresta tutte le VM]' \
                '--timeout[Timeout spegnimento in secondi]:sec:(3 5 10 30)' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:target:_lab_targets'
            ;;
        reboot)
            _arguments \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:target:_lab_targets'
            ;;
        destroy)
            _arguments \
                '-y[Conferma automatica]' \
                '--yes[Conferma automatica]' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:target:_lab_targets'
            ;;
        connect)
            _arguments \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:mode or target:_lab_targets'
            ;;
        ssh)
            _arguments \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '1:target:_lab_targets' \
                '2:user:(artisan root)'
            ;;
        setup|deps)
            _arguments \
                '--check[Solo verifica non distruttiva]' \
                '-y[Conferma automatica]' \
                '--yes[Conferma automatica]' \
                '--no-gui[Esclude pacchetti client grafici]' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]' \
                '*:arch:(amd64 arm64 loong64 riscv64 host native all)'
            ;;
        uninstall)
            _arguments \
                '--purge[Rimuove anche VM, dischi qcow2 e dati]' \
                '-y[Conferma automatica]' \
                '--yes[Conferma automatica]' \
                '--prefix[Directory installazione binario]:dir:_files -/' \
                '--usr-bin[Usa /usr/bin esplicitamente]' \
                '--root[Directory radice target]:dir:_files -/' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]'
            ;;
        web)
            _arguments \
                '--addr[Indirizzo HTTP]:addr:(127.0.0.1:7006 0.0.0.0:7006)' \
                '--help[Mostra aiuto]' \
                '-h[Mostra aiuto]'
            ;;
        list|status|version)
            _arguments '--help[Mostra aiuto]' '-h[Mostra aiuto]'
            ;;
    esac
}

_lab "$@"
`
}

// FishCompletionScript restituisce lo script di completion Fish per `lab`.
func FishCompletionScript() string {
	return `# fish completion for penguins-lab (lab)
complete -c lab -f

function __lab_vmids
    set -l dirs
    if set -q PENGUINS_LAB_HOME; and test -d "$PENGUINS_LAB_HOME/qemu-server"
        set dirs "$PENGUINS_LAB_HOME/qemu-server"
    else
        if test -d /var/lib/penguins-lab/qemu-server
            set -a dirs /var/lib/penguins-lab/qemu-server
        end
        if test -n "$HOME" -a -d "$HOME/.local/share/penguins-lab/qemu-server"
            set -a dirs "$HOME/.local/share/penguins-lab/qemu-server"
        end
    end

    for d in $dirs
        for f in $d/*.conf
            test -f "$f"; or continue
            set -l vmid (string replace -r '\.conf$' '' -- (basename "$f"))
            set -l arch (string match -r '^arch:\s*(.+)$' < "$f" | tail -n 1 | string trim)
            set -l name (string match -r '^name:\s*(.+)$' < "$f" | tail -n 1 | string trim)
            if test -n "$arch" -o -n "$name"
                printf "%s\t%s %s\n" "$vmid" "$arch" "$name"
            else
                printf "%s\tVM %s\n" "$vmid" "$vmid"
            end
        end
    end
end

# Global flags
complete -c lab -l home -r -a "(__fish_complete_directories)" -d "Sovrascrive la directory radice dei dati"
complete -c lab -s h -l help -d "Mostra aiuto"
complete -c lab -s v -l version -d "Mostra versione"

# Top-level commands
complete -c lab -n "__fish_use_subcommand" -a "list" -d "Elenca tutte le VM"
complete -c lab -n "__fish_use_subcommand" -a "status" -d "Elenca tutte le VM (alias di list)"
complete -c lab -n "__fish_use_subcommand" -a "create" -d "Crea una nuova VM"
complete -c lab -n "__fish_use_subcommand" -a "start" -d "Avvia una VM o il demone Web UI"
complete -c lab -n "__fish_use_subcommand" -a "stop" -d "Arresta una VM o il demone Web UI"
complete -c lab -n "__fish_use_subcommand" -a "reboot" -d "Riavvia a caldo una VM via QMP"
complete -c lab -n "__fish_use_subcommand" -a "connect" -d "Apre viewer SPICE o sessione SSH"
complete -c lab -n "__fish_use_subcommand" -a "ssh" -d "Apre sessione SSH verso una VM"
complete -c lab -n "__fish_use_subcommand" -a "destroy" -d "Elimina definitivamente una VM"
complete -c lab -n "__fish_use_subcommand" -a "setup" -d "Verifica/prepara pacchetti QEMU/UEFI e runtime isolato"
complete -c lab -n "__fish_use_subcommand" -a "uninstall" -d "Disinstalla lab e asset statici"
complete -c lab -n "__fish_use_subcommand" -a "web" -d "Avvia la Web UI in foreground"
complete -c lab -n "__fish_use_subcommand" -a "completion" -d "Genera o installa autocompletion shell"
complete -c lab -n "__fish_use_subcommand" -a "version" -d "Mostra versione"
complete -c lab -n "__fish_use_subcommand" -a "help" -d "Mostra aiuto"

# completion
complete -c lab -n "__fish_seen_subcommand_from completion; and not __fish_seen_subcommand_from bash zsh fish" -a "bash zsh fish" -d "Shell target"
complete -c lab -n "__fish_seen_subcommand_from completion" -l install -d "Installa gli script di completion a livello di sistema"
complete -c lab -n "__fish_seen_subcommand_from completion" -l root -r -a "(__fish_complete_directories)" -d "Directory radice target per --install"

# create / init
complete -c lab -n "__fish_seen_subcommand_from create init; and not __fish_seen_subcommand_from amd64 arm64 loong64 riscv64" -a "amd64 arm64 loong64 riscv64" -d "Architettura"
complete -c lab -n "__fish_seen_subcommand_from create init" -l vmid -r -d "VMID esplicito (01-99)"
complete -c lab -n "__fish_seen_subcommand_from create init" -s s -l size -xa "16G 32G 64G 128G" -d "Dimensione disco qcow2"
complete -c lab -n "__fish_seen_subcommand_from create init" -l ram -xa "1G 2G 4G 8G 16G" -d "Memoria RAM"
complete -c lab -n "__fish_seen_subcommand_from create init" -l smp -xa "1 2 4 8" -d "Numero vCPU"
complete -c lab -n "__fish_seen_subcommand_from create init" -l iso -r -F -d "Immagine ISO"

# Dynamic <vmid> targets for start / stop / reboot / destroy / connect / ssh
complete -c lab -n "__fish_seen_subcommand_from start up stop reboot destroy connect ssh" -a "(__lab_vmids)"
complete -c lab -n "__fish_seen_subcommand_from start up" -l addr -xa "127.0.0.1:7006 0.0.0.0:7006" -d "Indirizzo demone Web UI"
complete -c lab -n "__fish_seen_subcommand_from start up" -l foreground -d "Avvia QEMU in foreground"
complete -c lab -n "__fish_seen_subcommand_from start up" -s d -l daemon -d "Avvia QEMU in background"
complete -c lab -n "__fish_seen_subcommand_from start up" -l iso -r -F -d "Immagine ISO"
complete -c lab -n "__fish_seen_subcommand_from start up" -l ram -xa "1G 2G 4G 8G 16G" -d "Override RAM"
complete -c lab -n "__fish_seen_subcommand_from start up" -l smp -xa "1 2 4 8" -d "Override vCPU"

complete -c lab -n "__fish_seen_subcommand_from stop" -s f -l force -d "Arresto forzato"
complete -c lab -n "__fish_seen_subcommand_from stop" -l all -d "Arresta tutte le VM"
complete -c lab -n "__fish_seen_subcommand_from stop" -l timeout -xa "3 5 10 30" -d "Timeout in secondi"

complete -c lab -n "__fish_seen_subcommand_from connect; and not __fish_seen_subcommand_from ssh viewer spice" -a "ssh viewer spice" -d "Modalità connessione"
complete -c lab -n "__fish_seen_subcommand_from destroy" -s y -l yes -d "Conferma automatica"

# setup / deps
complete -c lab -n "__fish_seen_subcommand_from setup deps" -a "amd64 arm64 loong64 riscv64 host native all" -d "Architettura"
complete -c lab -n "__fish_seen_subcommand_from setup deps" -l check -d "Solo verifica non distruttiva"
complete -c lab -n "__fish_seen_subcommand_from setup deps" -s y -l yes -d "Conferma automatica"
complete -c lab -n "__fish_seen_subcommand_from setup deps" -l no-gui -d "Esclude pacchetti client grafici"

# uninstall
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l purge -d "Rimuove anche VM e dati"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -s y -l yes -d "Conferma automatica"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l prefix -r -a "(__fish_complete_directories)" -d "Directory installazione binario"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l usr-bin -d "Punta a /usr/bin"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l root -r -a "(__fish_complete_directories)" -d "Filesystem radice target"

# web
complete -c lab -n "__fish_seen_subcommand_from web" -l addr -xa "127.0.0.1:7006 0.0.0.0:7006" -d "Indirizzo HTTP"
`
}

// SetupBashCompletionScript restituisce lo script Bash per l'installer `lab-setup` / `lab-setup-<arch>`.
func SetupBashCompletionScript() string {
	return `# bash completion for penguins-lab installer (lab-setup)
# Load dynamically with: source <(lab-setup completion bash)

_lab_setup_completions() {
    local cur prev cmd i word
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    case "${prev}" in
        --prefix|--root)
            type compopt &>/dev/null && compopt -o dirnames 2>/dev/null
            COMPREPLY=( $(compgen -d -- "${cur}") )
            return 0
            ;;
    esac

    cmd=""
    for (( i=1; i < COMP_CWORD; i++ )); do
        word="${COMP_WORDS[i]}"
        case "${word}" in
            --prefix|--root) (( i++ )); continue ;;
            -*) continue ;;
        esac
        if [[ -z "${cmd}" ]]; then
            cmd="${word}"
            break
        fi
    done

    if [[ "${cmd}" == "completion" ]]; then
        if [[ "${cur}" == -* ]]; then
            COMPREPLY=( $(compgen -W "--install --root --help -h" -- "${cur}") )
        else
            COMPREPLY=( $(compgen -W "bash zsh fish" -- "${cur}") )
        fi
        return 0
    fi

    local flags="--prefix --usr-bin --root -y --yes --no-prerequisites --uninstall --purge -v --version -h --help"
    if [[ "${cur}" == -* ]]; then
        COMPREPLY=( $(compgen -W "${flags}" -- "${cur}") )
    elif [[ -z "${cmd}" ]]; then
        COMPREPLY=( $(compgen -W "install uninstall completion version help" -- "${cur}") )
    fi
    return 0
}

complete -F _lab_setup_completions lab-setup lab-setup-amd64 lab-setup-arm64 lab-setup-riscv64 lab-setup-loong64
`
}

// SetupZshCompletionScript restituisce lo script Zsh per `lab-setup`.
func SetupZshCompletionScript() string {
	return `#compdef lab-setup lab-setup-amd64 lab-setup-arm64 lab-setup-riscv64 lab-setup-loong64

_lab_setup() {
    if (( CURRENT > 2 )) && [[ "${words[2]}" == "completion" ]]; then
        _arguments \
            '--install[Installa i file di completion a livello di sistema]' \
            '--root[Directory radice target per --install]:dir:_files -/' \
            '--help[Mostra aiuto]' \
            '-h[Mostra aiuto]' \
            '1:shell:(bash zsh fish)'
        return
    fi

    _arguments \
        '--prefix[Directory di destinazione per il binario lab]:dir:_files -/' \
        '--usr-bin[Forza installazione in /usr/bin]' \
        '--root[Filesystem radice target]:dir:_files -/' \
        '-y[Conferma automatica]' \
        '--yes[Conferma automatica]' \
        '--no-prerequisites[Salta verifica prerequisiti host]' \
        '--uninstall[Disinstalla binario e /usr/lib/penguins-lab/]' \
        '--purge[Rimuove anche VM e dati utente]' \
        '-v[Mostra versione]' \
        '--version[Mostra versione]' \
        '-h[Mostra aiuto]' \
        '--help[Mostra aiuto]' \
        '1:subcommand:(install uninstall completion version help)'
}

_lab_setup "$@"
`
}

// SetupFishCompletionScript restituisce lo script Fish per `lab-setup`.
func SetupFishCompletionScript() string {
	return `# fish completion for penguins-lab installer (lab-setup)
for cmd in lab-setup lab-setup-amd64 lab-setup-arm64 lab-setup-riscv64 lab-setup-loong64
    complete -c $cmd -f
    complete -c $cmd -n "__fish_use_subcommand" -a "install" -d "Installa lab, profili archs e completion"
    complete -c $cmd -n "__fish_use_subcommand" -a "uninstall" -d "Disinstalla lab, completion e /usr/lib/penguins-lab/"
    complete -c $cmd -n "__fish_use_subcommand" -a "completion" -d "Genera o installa autocompletion shell"
    complete -c $cmd -n "__fish_use_subcommand" -a "version" -d "Mostra versione"
    complete -c $cmd -n "__fish_use_subcommand" -a "help" -d "Mostra aiuto"
    complete -c $cmd -n "__fish_seen_subcommand_from completion; and not __fish_seen_subcommand_from bash zsh fish" -a "bash zsh fish"
    complete -c $cmd -n "__fish_seen_subcommand_from completion" -l install -d "Installa completion di sistema"
    complete -c $cmd -n "__fish_seen_subcommand_from completion" -l root -r -a "(__fish_complete_directories)"
    complete -c $cmd -l prefix -r -a "(__fish_complete_directories)" -d "Directory destinazione binario"
    complete -c $cmd -l usr-bin -d "Forza installazione in /usr/bin"
    complete -c $cmd -l root -r -a "(__fish_complete_directories)" -d "Filesystem radice target"
    complete -c $cmd -s y -l yes -d "Conferma automatica"
    complete -c $cmd -l no-prerequisites -d "Salta verifica prerequisiti host"
    complete -c $cmd -l uninstall -d "Disinstalla lab"
    complete -c $cmd -l purge -d "Rimuove anche VM e dati"
    complete -c $cmd -s v -l version -d "Mostra versione"
    complete -c $cmd -s h -l help -d "Mostra aiuto"
end
`
}
