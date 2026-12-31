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

// Target identifies the binary for which autocompletion scripts are generated or installed.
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

// InstallOptions configures system-wide completion installation on the filesystem.
type InstallOptions struct {
	Target  Target
	Shell   string // "", "all", "bash", "zsh", "fish"
	RootDir string
	Geteuid func() int
}

// Run handles `<prog> completion [bash|zsh|fish] [--install] [--root <dir>]`,
// modeled after `penguins-eggs/src/cmd/completion.go`.
func Run(progName string, target Target, args []string, geteuid func() int, out, errOut io.Writer) error {
	if progName == "" {
		progName = string(target)
	}
	if geteuid == nil {
		geteuid = os.Geteuid
	}

	// Accept shell either before flags (`lab completion bash --install`)
	// or after flags (`lab completion --install --root /tmp bash`).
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
	installSys := fs.Bool("install", false, "Install completion scripts system-wide")
	rootDir := fs.String("root", "/", "Target root directory for --install")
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
			return fmt.Errorf("unsupported argument for 'completion': %s", fs.Arg(1))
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

// PrintUsage prints the help message for `<prog> completion`.
func PrintUsage(out io.Writer, progName string) {
	if progName == "" {
		progName = "lab"
	}
	fmt.Fprintf(out, `Generate or install shell autocompletion scripts for %s

Usage:
  %s completion [bash|zsh|fish]
  sudo %s completion --install [bash|zsh|fish]

Examples:
  # Enable immediately in the current Bash session:
  source <(%s completion bash)

  # Install system-wide (Bash, Zsh, Fish):
  sudo %s completion --install

Options:
  --install        Install completion files system-wide
  --root <dir>     Target root directory for --install (default "/")
  -h, --help       Show this help message
`, progName, progName, progName, progName, progName)
}

// ScriptFor returns the completion script for the target (`lab` or `lab-setup`) and requested shell.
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
		return "", fmt.Errorf("unknown completion target: %q", target)
	}
	return "", fmt.Errorf("unknown shell %q (supported: bash, zsh, fish)", shell)
}

// InstallSystemCompletions installs completion scripts into the target root filesystem (`/` or `opts.RootDir`):
//   - Bash: `/usr/share/bash-completion/completions/<bin>` (or `/etc/bash_completion.d/<bin>` if only that exists)
//   - Zsh:  `/usr/local/share/zsh/site-functions/_<bin>` (creating the directory if missing)
//   - Fish: `/usr/share/fish/vendor_completions.d/<bin>.fish` (if `/usr/share/fish` exists or `fish` is explicitly requested)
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
		return nil, fmt.Errorf("'completion --install' requires root privileges. Run: sudo %s completion --install", binName)
	}

	shell := strings.ToLower(strings.TrimSpace(opts.Shell))
	switch shell {
	case "", "all", "bash", "zsh", "fish":
	default:
		return nil, fmt.Errorf("unsupported shell: %q (valid values: bash, zsh, fish)", opts.Shell)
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
			return installed, fmt.Errorf("failed to create directory %s: %w", filepath.Dir(it.destPath), err)
		}
		if err := os.WriteFile(it.destPath, []byte(it.content), 0o644); err != nil {
			return installed, fmt.Errorf("failed to write %s: %w", it.destPath, err)
		}
		installed = append(installed, it.destPath)
		if out != nil {
			fmt.Fprintf(out, "  [OK] Installed %s completion at %s\n", it.shellName, it.destPath)
		}
	}
	return installed, nil
}

// CandidateSystemPaths returns all candidate system completion paths for `lab` and `lab-setup`.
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

// RemoveSystemCompletions removes all installed completion files for `lab` and `lab-setup` under `rootDir`.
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
			return removed, fmt.Errorf("failed to remove completion %s: %w", p, err)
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

// BashCompletionScript returns the full Bash autocompletion script for `lab`,
// including dynamic `<vmid>` and profile completion from `<data_dir>/qemu-server/*.conf`.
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

    local top_cmds="cdrom completion config connect create destroy eject help iso list reboot rename set setup ssh start status stop token uninstall user version web"
    local archs="amd64 arm64 loong64 riscv64"

    # Identify primary subcommand and its positional arguments (skipping global/command flags with values)
    cmd=""
    for (( i=1; i < COMP_CWORD; i++ )); do
        word="${COMP_WORDS[i]}"
        case "${word}" in
            --home|--lang|--vmid|-vmid|--arch|-arch|--name|-name|--delete|-delete|--size|-size|-s|--ram|-ram|--memory|-memory|--smp|-smp|--cores|-cores|--iso|-iso|--cdrom|-cdrom|--ide2|-ide2|--boot|-boot|--ssh-port|-ssh-port|--addr|--bind|--host|--port|--timeout|--prefix|--root|--password|--comment)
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
        --lang)
            COMPREPLY=( $(compgen -W "de en es fr it pl pt bg ru uk ja zh fa" -- "${cur}") )
            return 0
            ;;
        --iso|-iso|--cdrom|-cdrom|--ide2|-ide2)
            _lab_complete_isos "${cur}"
            return 0
            ;;
        --arch|-arch)
            COMPREPLY=( $(compgen -W "${archs}" -- "${cur}") )
            return 0
            ;;
        --delete|-delete)
            COMPREPLY=( $(compgen -W "name ide2" -- "${cur}") )
            return 0
            ;;
        --boot|-boot)
            COMPREPLY=( $(compgen -W "order=ide2;scsi0 order=scsi0;ide2" -- "${cur}") )
            return 0
            ;;
        --addr|--bind)
            COMPREPLY=( $(compgen -W "0.0.0.0:7006 127.0.0.1:7006" -- "${cur}") )
            return 0
            ;;
        --host)
            COMPREPLY=( $(compgen -W "0.0.0.0 127.0.0.1" -- "${cur}") )
            return 0
            ;;
        --port)
            COMPREPLY=( $(compgen -W "7006" -- "${cur}") )
            return 0
            ;;
        --size|-size|-s)
            COMPREPLY=( $(compgen -W "16G 32G 64G 128G" -- "${cur}") )
            return 0
            ;;
        --ram|-ram|--memory|-memory)
            COMPREPLY=( $(compgen -W "1G 2G 4G 8G 16G" -- "${cur}") )
            return 0
            ;;
        --smp|-smp|--cores|-cores)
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
            COMPREPLY=( $(compgen -W "--home --lang --help -h --version -v" -- "${cur}") )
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
                COMPREPLY=( $(compgen -W "--vmid --arch --name --size -s --ram --memory --smp --cores --iso --help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                COMPREPLY=( $(compgen -W "${archs}" -- "${cur}") )
            fi
            return 0
            ;;

        set)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--name --delete --cores --smp --memory --ram --size -s --iso --cdrom --ide2 --boot --ssh-port --help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                local vmids="$(_lab_list_vmids)"
                COMPREPLY=( $(compgen -W "${vmids} ${archs}" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            fi
            return 0
            ;;

        rename)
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

        start|up)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "-d --daemon --foreground --iso --ram --smp --help -h" -- "${cur}") )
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

        config|reboot|eject)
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

        cdrom|iso)
            if [[ "${cur}" == -* ]]; then
                COMPREPLY=( $(compgen -W "--iso --eject --help -h" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 0 ]]; then
                local vmids="$(_lab_list_vmids)"
                COMPREPLY=( $(compgen -W "${vmids} ${archs}" -- "${cur}") )
            elif [[ ${#pos_args[@]} -eq 1 ]] && _lab_is_arch_token "${pos_args[0]}"; then
                local profs="$(_lab_list_profiles_for_arch "${pos_args[0]}")"
                COMPREPLY=( $(compgen -W "${profs}" -- "${cur}") )
            else
                _lab_complete_isos "${cur}"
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

        token)
            if [[ ${#pos_args[@]} -eq 0 ]]; then
                COMPREPLY=( $(compgen -W "create list delete --help -h" -- "${cur}") )
            elif [[ "${pos_args[0]}" == "create" || "${pos_args[0]}" == "add" ]]; then
                COMPREPLY=( $(compgen -W "--comment --help -h root@pam" -- "${cur}") )
            else
                COMPREPLY=( $(compgen -W "--help -h" -- "${cur}") )
            fi
            return 0
            ;;

        user)
            if [[ ${#pos_args[@]} -eq 0 ]]; then
                COMPREPLY=( $(compgen -W "add list delete --help -h" -- "${cur}") )
            elif [[ "${pos_args[0]}" == "add" || "${pos_args[0]}" == "create" ]]; then
                COMPREPLY=( $(compgen -W "--password --comment --help -h" -- "${cur}") )
            else
                COMPREPLY=( $(compgen -W "--help -h" -- "${cur}") )
            fi
            return 0
            ;;

        web)
            if [[ ${#pos_args[@]} -eq 0 ]]; then
                if [[ "${cur}" == -* ]]; then
                    COMPREPLY=( $(compgen -W "--bind --host --port --addr --help -h" -- "${cur}") )
                else
                    COMPREPLY=( $(compgen -W "start stop" -- "${cur}") )
                fi
            elif [[ "${pos_args[0]}" == "start" ]]; then
                COMPREPLY=( $(compgen -W "--bind --host --port --addr --help -h" -- "${cur}") )
            elif [[ "${pos_args[0]}" == "stop" ]]; then
                COMPREPLY=( $(compgen -W "--timeout --help -h" -- "${cur}") )
            fi
            return 0
            ;;
    esac
}

complete -F _lab_completions lab
`
}

// ZshCompletionScript returns the Zsh completion script for `lab`.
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
        'amd64:x86_64 / amd64 architecture'
        'arm64:AArch64 / arm64 architecture'
        'loong64:LoongArch64 / loong64 architecture'
        'riscv64:RISC-V 64-bit / riscv64 architecture'
    )
    _describe 'vmid' targets
    _describe 'arch' archs
}

_lab() {
    local -a commands
    commands=(
        'cdrom:Insert, swap, or eject CD-ROM ISO (live or offline)'
        'completion:Generate or install shell autocompletion scripts (bash, zsh, fish)'
        'config:Show VM configuration (<vmid>.conf)'
        'connect:Open the SPICE graphical viewer or an SSH session to a VM'
        'create:Create a new multi-architecture VM'
        'destroy:Permanently delete a VM and its <vmid>.conf'
        'eject:Eject CD-ROM ISO from a VM (live or offline)'
        'help:Show command help'
        'iso:Alias for cdrom'
        'list:List all configured VMs and their status'
        'reboot:Warm-reboot a running VM via QMP'
        'rename:Rename a VM'
        'set:Set VM options (--name, --cores, --memory, --boot, ...)'
        'setup:Check or prepare QEMU/UEFI packages and isolated runtime'
        'ssh:Open an SSH session to a VM'
        'start:Start a VM'
        'status:Alias for list'
        'stop:Stop a VM'
        'token:Manage PVEAPIToken credentials'
        'uninstall:Uninstall lab and system assets'
        'user:Manage @lab authentication realm users'
        'version:Show penguins-lab version'
        'web:Manage labdaemon + HTTPS labproxy (start/stop) or run in the foreground'
    )

    if (( CURRENT == 2 )); then
        if [[ "${words[CURRENT]}" == -* ]]; then
            _arguments \
                '--home[Data root directory]:dir:_files -/' \
                '--lang[Set CLI language]:lang:(de en es fr it pl pt bg ru uk ja zh fa)' \
                '--help[Show help]' \
                '-h[Show help]' \
                '--version[Show version]' \
                '-v[Show version]'
        else
            _describe 'command' commands
        fi
        return
    fi

    local subcmd="" i=2
    while (( i < CURRENT )); do
        case "${words[i]}" in
            --home|--lang) (( i += 2 )); continue ;;
            --home=*|--lang=*) (( i++ )); continue ;;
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
                '--install[Install completion files system-wide]' \
                '--root[Target root directory for --install]:dir:_files -/' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:shell:(bash zsh fish)'
            ;;
        create|init)
            _arguments \
                '--vmid[Explicit VMID (01-99)]:vmid:' \
                '--arch[Target architecture]:arch:(amd64 arm64 loong64 riscv64)' \
                '--name[VM name]:name:' \
                '--size[qcow2 disk size (e.g. 16G)]:size:(16G 32G 64G 128G)' \
                '-s[qcow2 disk size]:size:(16G 32G 64G 128G)' \
                '--ram[RAM size (e.g. 4G)]:ram:(1G 2G 4G 8G 16G)' \
                '--memory[RAM size (MiB or e.g. 4G)]:ram:(1G 2G 4G 8G 16G)' \
                '--smp[Number of vCPUs]:smp:(1 2 4 8)' \
                '--cores[Number of vCPUs]:cores:(1 2 4 8)' \
                '--iso[Boot ISO image]:iso:_files -g "*.iso"' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:arch:(amd64 arm64 loong64 riscv64)' \
                '2:name:'
            ;;
        set)
            _arguments \
                '--name[Set VM name]:name:' \
                '--delete[Reset option to default]:opt:(name ide2)' \
                '--cores[Set vCPU core count]:cores:(1 2 4 8)' \
                '--smp[Set vCPU core count]:smp:(1 2 4 8)' \
                '--memory[Set RAM size (MiB or e.g. 4G)]:ram:(1G 2G 4G 8G 16G)' \
                '--ram[Set RAM size]:ram:(1G 2G 4G 8G 16G)' \
                '--size[Grow qcow2 disk size]:size:(16G 32G 64G 128G)' \
                '-s[Grow qcow2 disk size]:size:(16G 32G 64G 128G)' \
                '--iso[Set CD-ROM ISO image]:iso:_files -g "*.iso"' \
                '--cdrom[Set CD-ROM ISO image]:iso:_files -g "*.iso"' \
                '--ide2[Set CD-ROM ISO image]:iso:_files -g "*.iso"' \
                '--boot[Set boot order]:boot:(order=ide2\;scsi0 order=scsi0\;ide2)' \
                '--ssh-port[Set host forwarded SSH port]:port:' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets'
            ;;
        rename)
            _arguments \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets' \
                '2:name:'
            ;;
        start|up)
            _arguments \
                '-d[Run in daemon mode]' \
                '--daemon[Run in daemon mode]' \
                '--foreground[Run QEMU in the foreground]' \
                '--iso[Boot ISO image]:iso:_files -g "*.iso"' \
                '--ram[RAM override]:ram:(1G 2G 4G 8G 16G)' \
                '--smp[vCPU override]:smp:(1 2 4 8)' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets'
            ;;
        stop)
            _arguments \
                '-f[Force stop]' \
                '--force[Force stop]' \
                '--all[Stop all VMs]' \
                '--timeout[Shutdown timeout in seconds]:sec:(3 5 10 30)' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets'
            ;;
        config|reboot|eject)
            _arguments \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets'
            ;;
        cdrom|iso)
            _arguments \
                '--iso[ISO image to mount]:iso:_files -g "*.iso"' \
                '--eject[Eject CD-ROM ISO]' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets' \
                '2:iso:_files -g "*.iso"'
            ;;
        destroy)
            _arguments \
                '-y[Automatic confirmation]' \
                '--yes[Automatic confirmation]' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets'
            ;;
        connect)
            _arguments \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:mode or target:_lab_targets'
            ;;
        ssh)
            _arguments \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:target:_lab_targets' \
                '2:user:(artisan root)'
            ;;
        setup|deps)
            _arguments \
                '--check[Non-destructive check only]' \
                '-y[Automatic confirmation]' \
                '--yes[Automatic confirmation]' \
                '--no-gui[Exclude graphical client packages]' \
                '--help[Show help]' \
                '-h[Show help]' \
                '*:arch:(amd64 arm64 loong64 riscv64 host native all)'
            ;;
        uninstall)
            _arguments \
                '--purge[Also remove VMs, qcow2 disks, and data]' \
                '-y[Automatic confirmation]' \
                '--yes[Automatic confirmation]' \
                '--prefix[Binary installation directory]:dir:_files -/' \
                '--usr-bin[Explicitly use /usr/bin]' \
                '--root[Target root directory]:dir:_files -/' \
                '--help[Show help]' \
                '-h[Show help]'
            ;;
        token)
            _arguments \
                '--comment[Optional description]:comment:' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:subcommand:(create list delete)'
            ;;
        user)
            _arguments \
                '--password[User password]:password:' \
                '--comment[Optional description]:comment:' \
                '--help[Show help]' \
                '-h[Show help]' \
                '1:subcommand:(add list delete)'
            ;;
        web)
            local web_action="" j
            for (( j=i+1; j < CURRENT; j++ )); do
                case "${words[j]}" in
                    start|stop) web_action="${words[j]}"; break ;;
                esac
            done
            case "${web_action}" in
                start)
                    _arguments \
                        '--bind[HTTP listen address]:addr:(127.0.0.1:7006)' \
                        '--host[HTTP listen host]:host:(127.0.0.1)' \
                        '--port[HTTP listen port]:port:(7006)' \
                        '--addr[HTTP listen address]:addr:(127.0.0.1:7006)' \
                        '--help[Show help]' \
                        '-h[Show help]'
                    ;;
                stop)
                    _arguments \
                        '--timeout[Shutdown timeout in seconds]:sec:(3 5 10 30)' \
                        '--help[Show help]' \
                        '-h[Show help]'
                    ;;
                *)
                    local -a web_cmds
                    web_cmds=(
                        'start:Start the Web UI daemon in the background'
                        'stop:Stop the background Web UI daemon'
                    )
                    if [[ "${words[CURRENT]}" == -* ]]; then
                        _arguments \
                            '--bind[HTTP listen address]:addr:(127.0.0.1:7006)' \
                            '--host[HTTP listen host]:host:(127.0.0.1)' \
                            '--port[HTTP listen port]:port:(7006)' \
                            '--addr[HTTP listen address]:addr:(127.0.0.1:7006)' \
                            '--help[Show help]' \
                            '-h[Show help]'
                    else
                        _describe 'web subcommand' web_cmds
                    fi
                    ;;
            esac
            ;;
        list|status|version)
            _arguments '--help[Show help]' '-h[Show help]'
            ;;
    esac
}

_lab "$@"
`
}

// FishCompletionScript returns the Fish completion script for `lab`.
func FishCompletionScript() string {
	return `# fish completion for penguins-lab (lab)
complete -c lab -f

function __lab_vmids
    set -l dirs
    if set -q PENGUINS_LAB_HOME; and test -d "$PENGUINS_LAB_HOME/qemu-server"
        set dirs "$PENGUINS_LAB_HOME/qemu-server"
    else if test -d /var/lib/penguins-lab/qemu-server
        set dirs /var/lib/penguins-lab/qemu-server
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
complete -c lab -l home -r -a "(__fish_complete_directories)" -d "Override data root directory"
complete -c lab -l lang -xa "de en es fr it pl pt bg ru uk ja zh fa" -d "Set CLI language"
complete -c lab -s h -l help -d "Show help"
complete -c lab -s v -l version -d "Show version"

# Top-level commands
complete -c lab -n "__fish_use_subcommand" -a "list" -d "List all VMs"
complete -c lab -n "__fish_use_subcommand" -a "status" -d "List all VMs (alias for list)"
complete -c lab -n "__fish_use_subcommand" -a "create" -d "Create a new VM"
complete -c lab -n "__fish_use_subcommand" -a "set" -d "Set VM options (--name, --cores, --memory, ...)"
complete -c lab -n "__fish_use_subcommand" -a "rename" -d "Rename a VM"
complete -c lab -n "__fish_use_subcommand" -a "config" -d "Show VM configuration (<vmid>.conf)"
complete -c lab -n "__fish_use_subcommand" -a "start" -d "Start a VM"
complete -c lab -n "__fish_use_subcommand" -a "stop" -d "Stop a VM"
complete -c lab -n "__fish_use_subcommand" -a "reboot" -d "Warm-reboot a VM via QMP"
complete -c lab -n "__fish_use_subcommand" -a "cdrom" -d "Insert, swap, or eject CD-ROM ISO"
complete -c lab -n "__fish_use_subcommand" -a "iso" -d "Insert, swap, or eject CD-ROM ISO"
complete -c lab -n "__fish_use_subcommand" -a "eject" -d "Eject CD-ROM ISO"
complete -c lab -n "__fish_use_subcommand" -a "connect" -d "Open SPICE viewer or SSH session"
complete -c lab -n "__fish_use_subcommand" -a "ssh" -d "Open SSH session to a VM"
complete -c lab -n "__fish_use_subcommand" -a "destroy" -d "Permanently delete a VM"
complete -c lab -n "__fish_use_subcommand" -a "setup" -d "Check/prepare QEMU/UEFI packages and isolated runtime"
complete -c lab -n "__fish_use_subcommand" -a "token" -d "Manage PVEAPIToken credentials"
complete -c lab -n "__fish_use_subcommand" -a "user" -d "Manage @lab realm users"
complete -c lab -n "__fish_use_subcommand" -a "uninstall" -d "Uninstall lab and static assets"
complete -c lab -n "__fish_use_subcommand" -a "web" -d "Manage Web UI daemon (start/stop) or run in foreground"
complete -c lab -n "__fish_use_subcommand" -a "completion" -d "Generate or install shell autocompletion"
complete -c lab -n "__fish_use_subcommand" -a "version" -d "Show version"
complete -c lab -n "__fish_use_subcommand" -a "help" -d "Show help"

# completion
complete -c lab -n "__fish_seen_subcommand_from completion; and not __fish_seen_subcommand_from bash zsh fish" -a "bash zsh fish" -d "Target shell"
complete -c lab -n "__fish_seen_subcommand_from completion" -l install -d "Install completion scripts system-wide"
complete -c lab -n "__fish_seen_subcommand_from completion" -l root -r -a "(__fish_complete_directories)" -d "Target root directory for --install"

# create / init
complete -c lab -n "__fish_seen_subcommand_from create init; and not __fish_seen_subcommand_from amd64 arm64 loong64 riscv64" -a "amd64 arm64 loong64 riscv64" -d "Architecture"
complete -c lab -n "__fish_seen_subcommand_from create init" -l vmid -r -d "Explicit VMID (01-99)"
complete -c lab -n "__fish_seen_subcommand_from create init" -l arch -xa "amd64 arm64 loong64 riscv64" -d "Target architecture"
complete -c lab -n "__fish_seen_subcommand_from create init" -l name -r -d "VM name"
complete -c lab -n "__fish_seen_subcommand_from create init" -s s -l size -xa "16G 32G 64G 128G" -d "qcow2 disk size"
complete -c lab -n "__fish_seen_subcommand_from create init" -l ram -xa "1G 2G 4G 8G 16G" -d "RAM size"
complete -c lab -n "__fish_seen_subcommand_from create init" -l memory -xa "1G 2G 4G 8G 16G" -d "RAM size"
complete -c lab -n "__fish_seen_subcommand_from create init" -l smp -xa "1 2 4 8" -d "Number of vCPUs"
complete -c lab -n "__fish_seen_subcommand_from create init" -l cores -xa "1 2 4 8" -d "Number of vCPUs"
complete -c lab -n "__fish_seen_subcommand_from create init" -l iso -r -F -d "ISO image"

# set
complete -c lab -n "__fish_seen_subcommand_from set" -l name -r -d "Set VM name"
complete -c lab -n "__fish_seen_subcommand_from set" -l delete -xa "name ide2" -d "Reset option to default"
complete -c lab -n "__fish_seen_subcommand_from set" -l cores -xa "1 2 4 8" -d "Set vCPU core count"
complete -c lab -n "__fish_seen_subcommand_from set" -l smp -xa "1 2 4 8" -d "Set vCPU core count"
complete -c lab -n "__fish_seen_subcommand_from set" -l memory -xa "1G 2G 4G 8G 16G" -d "Set RAM size"
complete -c lab -n "__fish_seen_subcommand_from set" -l ram -xa "1G 2G 4G 8G 16G" -d "Set RAM size"
complete -c lab -n "__fish_seen_subcommand_from set" -s s -l size -xa "16G 32G 64G 128G" -d "Grow qcow2 disk size"
complete -c lab -n "__fish_seen_subcommand_from set" -l iso -r -F -d "Set CD-ROM ISO image"
complete -c lab -n "__fish_seen_subcommand_from set" -l cdrom -r -F -d "Set CD-ROM ISO image"
complete -c lab -n "__fish_seen_subcommand_from set" -l ide2 -r -F -d "Set CD-ROM ISO image"
complete -c lab -n "__fish_seen_subcommand_from set" -l boot -xa "order=ide2;scsi0 order=scsi0;ide2" -d "Set boot order"
complete -c lab -n "__fish_seen_subcommand_from set" -l ssh-port -r -d "Set host forwarded SSH port"

# Dynamic <vmid> targets for start / stop / reboot / set / config / rename / destroy / connect / ssh
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from set rename config start up stop reboot cdrom iso eject destroy connect ssh" -a "(__lab_vmids)"
complete -c lab -n "__fish_seen_subcommand_from cdrom iso" -l eject -d "Eject CD-ROM ISO"
complete -c lab -n "__fish_seen_subcommand_from cdrom iso" -l iso -r -F -d "ISO image"
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from start up" -l foreground -d "Run QEMU in the foreground"
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from start up" -s d -l daemon -d "Run QEMU in the background"
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from start up" -l iso -r -F -d "ISO image"
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from start up" -l ram -xa "1G 2G 4G 8G 16G" -d "RAM override"
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from start up" -l smp -xa "1 2 4 8" -d "vCPU override"

complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from stop" -s f -l force -d "Force stop"
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from stop" -l all -d "Stop all VMs"
complete -c lab -n "not __fish_seen_subcommand_from web; and __fish_seen_subcommand_from stop" -l timeout -xa "3 5 10 30" -d "Timeout in seconds"

complete -c lab -n "__fish_seen_subcommand_from connect; and not __fish_seen_subcommand_from ssh viewer spice" -a "ssh viewer spice" -d "Connection mode"
complete -c lab -n "__fish_seen_subcommand_from destroy" -s y -l yes -d "Automatic confirmation"

# setup / deps
complete -c lab -n "__fish_seen_subcommand_from setup deps" -a "amd64 arm64 loong64 riscv64 host native all" -d "Architecture"
complete -c lab -n "__fish_seen_subcommand_from setup deps" -l check -d "Non-destructive check only"
complete -c lab -n "__fish_seen_subcommand_from setup deps" -s y -l yes -d "Automatic confirmation"
complete -c lab -n "__fish_seen_subcommand_from setup deps" -l no-gui -d "Exclude graphical client packages"

# uninstall
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l purge -d "Also remove VMs and data"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -s y -l yes -d "Automatic confirmation"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l prefix -r -a "(__fish_complete_directories)" -d "Binary installation directory"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l usr-bin -d "Target /usr/bin"
complete -c lab -n "__fish_seen_subcommand_from uninstall" -l root -r -a "(__fish_complete_directories)" -d "Target root filesystem"

# token & user
complete -c lab -n "__fish_seen_subcommand_from token; and not __fish_seen_subcommand_from create list delete" -a "create list delete" -d "Token action"
complete -c lab -n "__fish_seen_subcommand_from token" -l comment -r -d "Token description"
complete -c lab -n "__fish_seen_subcommand_from user; and not __fish_seen_subcommand_from add list delete" -a "add list delete" -d "User action"
complete -c lab -n "__fish_seen_subcommand_from user" -l password -r -d "User password"
complete -c lab -n "__fish_seen_subcommand_from user" -l comment -r -d "User description"

# web
complete -c lab -n "__fish_seen_subcommand_from web; and not __fish_seen_subcommand_from start stop" -a "start" -d "Start labdaemon + HTTPS labproxy in background"
complete -c lab -n "__fish_seen_subcommand_from web; and not __fish_seen_subcommand_from start stop" -a "stop" -d "Stop background labproxy and labdaemon"
complete -c lab -n "__fish_seen_subcommand_from web; and not __fish_seen_subcommand_from stop" -l bind -xa "0.0.0.0:7006 127.0.0.1:7006" -d "HTTPS listen address"
complete -c lab -n "__fish_seen_subcommand_from web; and not __fish_seen_subcommand_from stop" -l host -xa "0.0.0.0 127.0.0.1" -d "HTTPS listen host"
complete -c lab -n "__fish_seen_subcommand_from web; and not __fish_seen_subcommand_from stop" -l port -xa "7006" -d "HTTPS listen port"
complete -c lab -n "__fish_seen_subcommand_from web; and not __fish_seen_subcommand_from stop" -l addr -xa "0.0.0.0:7006 127.0.0.1:7006" -d "HTTPS listen address"
complete -c lab -n "__fish_seen_subcommand_from web; and __fish_seen_subcommand_from stop" -l timeout -xa "3 5 10 30" -d "Timeout in seconds"
`
}

// SetupBashCompletionScript returns the Bash completion script for `lab-setup` / `lab-setup-<arch>`.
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

// SetupZshCompletionScript returns the Zsh completion script for `lab-setup`.
func SetupZshCompletionScript() string {
	return `#compdef lab-setup lab-setup-amd64 lab-setup-arm64 lab-setup-riscv64 lab-setup-loong64

_lab_setup() {
    if (( CURRENT > 2 )) && [[ "${words[2]}" == "completion" ]]; then
        _arguments \
            '--install[Install completion files system-wide]' \
            '--root[Target root directory for --install]:dir:_files -/' \
            '--help[Show help]' \
            '-h[Show help]' \
            '1:shell:(bash zsh fish)'
        return
    fi

    _arguments \
        '--prefix[Destination directory for lab, labdaemon, and labproxy]:dir:_files -/' \
        '--usr-bin[Force installation into /usr/bin]' \
        '--root[Target root filesystem]:dir:_files -/' \
        '-y[Automatic confirmation]' \
        '--yes[Automatic confirmation]' \
        '--no-prerequisites[Skip host prerequisite check]' \
        '--uninstall[Uninstall binaries, systemd units, and /usr/lib/penguins-lab/]' \
        '--purge[Also remove VMs and user data]' \
        '-v[Show version]' \
        '--version[Show version]' \
        '-h[Show help]' \
        '--help[Show help]' \
        '1:subcommand:(install uninstall completion version help)'
}

_lab_setup "$@"
`
}

// SetupFishCompletionScript returns the Fish completion script for `lab-setup`.
func SetupFishCompletionScript() string {
	return `# fish completion for penguins-lab installer (lab-setup)
for cmd in lab-setup lab-setup-amd64 lab-setup-arm64 lab-setup-riscv64 lab-setup-loong64
    complete -c $cmd -f
    complete -c $cmd -n "__fish_use_subcommand" -a "install" -d "Install lab, labdaemon, labproxy, systemd units, and arch profiles"
    complete -c $cmd -n "__fish_use_subcommand" -a "uninstall" -d "Uninstall binaries, systemd units, completions, and /usr/lib/penguins-lab/"
    complete -c $cmd -n "__fish_use_subcommand" -a "completion" -d "Generate or install shell autocompletion"
    complete -c $cmd -n "__fish_use_subcommand" -a "version" -d "Show version"
    complete -c $cmd -n "__fish_use_subcommand" -a "help" -d "Show help"
    complete -c $cmd -n "__fish_seen_subcommand_from completion; and not __fish_seen_subcommand_from bash zsh fish" -a "bash zsh fish"
    complete -c $cmd -n "__fish_seen_subcommand_from completion" -l install -d "Install system completions"
    complete -c $cmd -n "__fish_seen_subcommand_from completion" -l root -r -a "(__fish_complete_directories)"
    complete -c $cmd -l prefix -r -a "(__fish_complete_directories)" -d "Binary destination directory"
    complete -c $cmd -l usr-bin -d "Force installation into /usr/bin"
    complete -c $cmd -l root -r -a "(__fish_complete_directories)" -d "Target root filesystem"
    complete -c $cmd -s y -l yes -d "Automatic confirmation"
    complete -c $cmd -l no-prerequisites -d "Skip host prerequisite check"
    complete -c $cmd -l uninstall -d "Uninstall lab"
    complete -c $cmd -l purge -d "Also remove VMs and data"
    complete -c $cmd -s v -l version -d "Show version"
    complete -c $cmd -s h -l help -d "Show help"
end
`
}
