package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/apiclient"
	"github.com/pieroproietti/penguins-lab/internal/auth"
	"github.com/pieroproietti/penguins-lab/internal/completion"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/daemon"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
	"github.com/pieroproietti/penguins-lab/internal/install"
	"github.com/pieroproietti/penguins-lab/internal/proxy"
	"github.com/pieroproietti/penguins-lab/internal/setup"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

// AppVersion identifies the build version of `lab` (overridable via -ldflags "-X github.com/pieroproietti/penguins-lab/internal/cli.AppVersion=...").
var AppVersion = "devel"

// App encapsulates I/O streams and path resolution for the `lab` CLI (`qm` / `pvesh` client to `labdaemon`).
type App struct {
	PathsFinder   func() (config.Paths, error)
	PathsWithHome func(home string) (config.Paths, error)
	Geteuid       func() int
	Getenv        func(string) string
	In            io.Reader
	Out           io.Writer
	Err           io.Writer
}

// Execute runs the CLI with os.Args[1:] and standard process streams.
func Execute() error {
	app := App{
		PathsWithHome: config.ResolvePaths,
		Getenv:        os.Getenv,
		In:            os.Stdin,
		Out:           os.Stdout,
		Err:           os.Stderr,
	}
	return app.Run(os.Args[1:])
}

func (a App) geteuid() int {
	if a.Geteuid != nil {
		return a.Geteuid()
	}
	return os.Geteuid()
}

func (a App) getenv(key string) string {
	if a.Getenv != nil {
		return a.Getenv(key)
	}
	return os.Getenv(key)
}

func (a App) hasRemoteAPIToken() bool {
	return strings.TrimSpace(a.getenv(apiclient.EnvAPIURL)) != "" &&
		strings.TrimSpace(a.getenv(apiclient.EnvAPIToken)) != ""
}

// requireRoot verifies that the command runs with root privileges (euid == 0),
// unless remote HTTPS API token mode (`PENGUINS_LAB_API_URL` + `PENGUINS_LAB_API_TOKEN`) is active.
func (a App) requireRoot(cmd string, args ...string) error {
	if a.geteuid() == 0 || a.hasRemoteAPIToken() {
		return nil
	}
	suggested := "sudo lab " + cmd
	if len(args) > 0 {
		suggested += " " + strings.Join(args, " ")
	}
	return errors.New(i18n.T("cli.err.root_required", "cmd", cmd, "suggested", suggested))
}

func (a App) apiClient(paths config.Paths) (*apiclient.Client, error) {
	return apiclient.New(apiclient.Options{
		Paths:      paths,
		APIURL:     a.getenv(apiclient.EnvAPIURL),
		APIToken:   a.getenv(apiclient.EnvAPIToken),
		AppVersion: AppVersion,
		Insecure:   true,
	})
}

// Run dispatches the requested CLI subcommand while applying global options (e.g. --home, --lang).
func (a App) Run(args []string) error {
	i18n.SetLocale(i18n.Resolve("", a.getenv))

	home, lang, restArgs, err := extractGlobalFlags(args, a.getenv)
	if err != nil {
		return err
	}
	i18n.SetLocale(i18n.Resolve(lang, a.getenv))
	args = restArgs

	origFinder := a.PathsFinder
	a.PathsFinder = func() (config.Paths, error) {
		if a.PathsWithHome != nil {
			return a.PathsWithHome(home)
		}
		if home != "" || origFinder == nil {
			return config.ResolvePaths(home)
		}
		return origFinder()
	}

	if len(args) == 0 {
		a.printUsage()
		return nil
	}

	sub := strings.TrimSpace(args[0])
	rest := args[1:]

	switch sub {
	case "help", "-h", "--help":
		a.printUsage()
		return nil
	case "version", "-v", "--version":
		fmt.Fprintf(a.Out, "penguins-lab (lab) %s\n", AppVersion)
		return nil
	case "list", "status":
		return a.runList(rest)
	case "create", "init":
		return a.runCreate(sub, rest)
	case "set":
		return a.runSet(sub, rest)
	case "rename":
		return a.runRename(sub, rest)
	case "config":
		return a.runConfig(rest)
	case "start", "up":
		return a.runStart(sub, rest)
	case "stop":
		return a.runStop(rest)
	case "reboot":
		return a.runReboot(rest)
	case "cdrom", "iso":
		return a.runCDROM(sub, rest, false)
	case "eject":
		return a.runCDROM(sub, rest, true)
	case "connect":
		return a.runConnect(rest, false)
	case "ssh":
		return a.runConnect(rest, true)
	case "destroy":
		return a.runDestroy(rest)
	case "token":
		return a.runToken(rest)
	case "user":
		return a.runUser(rest)
	case "setup", "deps":
		return a.runSetup(sub, rest)
	case "uninstall":
		return a.runUninstall(rest)
	case "web":
		return a.runWeb(rest)
	case "__daemon":
		return a.runInternalDaemon(rest)
	case "__proxy":
		return a.runInternalProxy(rest)
	case "completion":
		return a.runCompletion(rest)
	default:
		return errors.New(i18n.T("cli.err.unknown_command", "cmd", sub))
	}
}

func (a App) printUsage() {
	fmt.Fprintf(a.Out, `%s

%s
  lab <command> [arguments] [options]
  sudo lab <command> [arguments] [options]

%s
  create <arch> [name] [--vmid N]        %-44s [sudo]
  set <vmid> --name <name> [options]     %-44s [sudo]
  config <vmid>                          %s
  start <vmid> [--iso FILE]              %-44s [sudo]
  stop <vmid> [--force]                  %-44s [sudo]
  reboot <vmid>                          %-44s [sudo]
  cdrom <vmid> <FILE | --eject>          %-44s [sudo]
  destroy <vmid> [--yes]                 %-44s [sudo]
  connect <vmid>                         %s
  connect ssh <vmid> [user]              %s
  list                                   %s

%s
  web start [--bind %s]        %-44s [sudo]
  web stop                               %-44s [sudo]
  web [--bind %s]              %s
  token <create|list|delete> ...         %-44s [sudo]
  user <add|list|delete> ...             %-44s [sudo]

%s
  setup [arch...|host|all] [--check]     %-44s [sudo]
  uninstall [--purge] [--yes]            %-44s [sudo]
  completion [bash|zsh|fish]             %s
  version                                %s
  help                                   %s

%s
  --home <path> / PENGUINS_LAB_HOME      %s
  --lang <code> / PENGUINS_LAB_LANG      %s
  PENGUINS_LAB_ISO_DIR                   %s
  PENGUINS_LAB_API_URL / _API_TOKEN      %s

%s
  /usr/local/bin/{lab,labdaemon,labproxy} %s
  /usr/lib/systemd/system/lab*.service   %s
  /usr/lib/penguins-lab/                 %s
  /var/lib/penguins-lab/                 %s
  /var/lib/vz/template/iso/              %s
`,
		i18n.T("cli.help.tagline", "version", AppVersion),
		i18n.T("cli.help.usage"),
		i18n.T("cli.help.section_vm"),
		i18n.T("cli.help.cmd_create"),
		i18n.T("cli.help.cmd_set"),
		i18n.T("cli.help.cmd_config"),
		i18n.T("cli.help.cmd_start_vm"),
		i18n.T("cli.help.cmd_stop_vm"),
		i18n.T("cli.help.cmd_reboot"),
		i18n.T("cli.help.cmd_cdrom"),
		i18n.T("cli.help.cmd_destroy"),
		i18n.T("cli.help.cmd_connect"),
		i18n.T("cli.help.cmd_connect_ssh"),
		i18n.T("cli.help.cmd_list"),
		i18n.T("cli.help.section_web", "addr", proxy.DefaultAddr),
		proxy.DefaultAddr,
		i18n.T("cli.help.cmd_start_web"),
		i18n.T("cli.help.cmd_stop_web"),
		proxy.DefaultAddr,
		i18n.T("cli.help.cmd_web"),
		i18n.T("cli.help.cmd_token"),
		i18n.T("cli.help.cmd_user"),
		i18n.T("cli.help.section_system"),
		i18n.T("cli.help.cmd_setup"),
		i18n.T("cli.help.cmd_uninstall"),
		i18n.T("cli.help.cmd_completion"),
		i18n.T("cli.help.cmd_version"),
		i18n.T("cli.help.cmd_help"),
		i18n.T("cli.help.section_global"),
		i18n.T("cli.help.opt_home"),
		i18n.T("cli.help.opt_lang"),
		i18n.T("cli.help.opt_iso_dir"),
		i18n.T("cli.help.opt_api"),
		i18n.T("cli.help.section_fhs"),
		i18n.T("cli.help.fhs_bin"),
		i18n.T("cli.help.fhs_systemd"),
		i18n.T("cli.help.fhs_lib"),
		i18n.T("cli.help.fhs_var"),
		i18n.T("cli.help.fhs_iso"),
	)
}

func hasHelpFlag(args []string) bool {
	for _, tok := range args {
		if tok == "-h" || tok == "--help" {
			return true
		}
	}
	return false
}

func resolveCallerISOArg(rawISO string) string {
	s := strings.TrimSpace(rawISO)
	if s == "" || strings.EqualFold(s, "none") || filepath.IsAbs(s) || strings.HasPrefix(s, "iso/") {
		return s
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		cand := filepath.Join(wd, s)
		if st, statErr := os.Stat(cand); statErr == nil && !st.IsDir() {
			return cand
		}
	}
	return s
}

func resolveTargetVM(ctx context.Context, client *apiclient.Client, paths config.Paths, pos []string) (int, string, []string, error) {
	if len(pos) == 0 {
		return 0, "", nil, errors.New("specify <vmid> or <arch> <profile>")
	}
	if id, isVMID, err := config.ParseVMIDArg(pos[0]); err != nil {
		return 0, "", nil, err
	} else if isVMID {
		vms, lErr := client.ListVMs(ctx)
		if lErr != nil {
			return 0, "", nil, lErr
		}
		for _, v := range vms {
			if v.VMID == id {
				return v.VMID, v.Name, pos[1:], nil
			}
		}
		return 0, "", nil, fmt.Errorf("no VM found with vmid %s", config.FormatVMID(id))
	}

	if len(pos) < 2 {
		return 0, "", nil, fmt.Errorf("specify the profile for architecture %q (e.g. '%s test') or pass <vmid>", pos[0], pos[0])
	}
	wantArch := config.NormalizeArch(pos[0])
	if _, err := config.LoadArch(paths, wantArch); err != nil && wantArch != "amd64" && wantArch != "arm64" && wantArch != "loong64" && wantArch != "riscv64" {
		return 0, "", nil, err
	}
	wantProf := strings.TrimSpace(pos[1])
	vms, err := client.ListVMs(ctx)
	if err != nil {
		return 0, "", nil, err
	}
	for _, v := range vms {
		if v.Arch == wantArch && (v.Name == wantProf || v.Profile == wantProf) {
			return v.VMID, v.Name, pos[2:], nil
		}
	}
	return 0, "", nil, fmt.Errorf("no VM found for '%s/%s' (create it with 'lab create %s %s')", wantArch, wantProf, wantArch, wantProf)
}

func (a App) runList(args []string) error {
	for _, tok := range args {
		if tok == "-h" || tok == "--help" {
			fmt.Fprintln(a.Out, "Usage: lab list (alias: status)")
			return nil
		}
		return errors.New(i18n.T("cli.err.unsupported_arg", "cmd", "list", "arg", tok))
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	rows, err := client.ListVMs(context.Background())
	if err != nil {
		return err
	}

	fmt.Fprintf(a.Out, "%-5s %-9s %-16s %-9s %-6s %-6s %-6s\n",
		"VMID", "ARCH", "NAME", "STATUS", "ACCEL", "SSH", "SPICE")
	for _, r := range rows {
		fmt.Fprintf(a.Out, "%-5s %-9s %-16s %-9s %-6s %-6d %-6d\n",
			r.VMIDFormatted, r.Arch, r.Name, r.Status, r.Accel, r.SSHPort, r.SpicePort)
	}
	return nil
}

func (a App) runCreate(sub string, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintf(a.Out, "Usage:\n  sudo lab create <arch> [name] [--vmid N] [--name NAME] [--size %s] [--ram %s] [--smp %d] [--iso FILE]\n  sudo lab create <vmid> [--arch ARCH] [--name NAME] [--size %s] [--ram %s] [--smp %d] [--iso FILE]\n",
			config.DefaultDiskSize, config.DefaultRAM, config.DefaultSMP,
			config.DefaultDiskSize, config.DefaultRAM, config.DefaultSMP)
		return nil
	}
	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	var (
		vmid     int
		archFlag string
		nameFlag string
		diskSize string
		ram      string
		smp      int
		iso      string
		pos      []string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--vmid" || tok == "-vmid" || strings.HasPrefix(tok, "--vmid=") || strings.HasPrefix(tok, "-vmid="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--vmid", "val", val))
			}
			vmid = n
		case tok == "--arch" || tok == "-arch" || strings.HasPrefix(tok, "--arch=") || strings.HasPrefix(tok, "-arch="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			archFlag = val
		case tok == "--name" || tok == "-name" || strings.HasPrefix(tok, "--name=") || strings.HasPrefix(tok, "-name="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			nameFlag = val
		case tok == "--size" || tok == "-size" || tok == "-s" || strings.HasPrefix(tok, "--size=") || strings.HasPrefix(tok, "-size="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			diskSize = val
		case tok == "--ram" || tok == "-ram" || tok == "--memory" || tok == "-memory" ||
			strings.HasPrefix(tok, "--ram=") || strings.HasPrefix(tok, "-ram=") ||
			strings.HasPrefix(tok, "--memory=") || strings.HasPrefix(tok, "-memory="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			ram = val
		case tok == "--smp" || tok == "-smp" || tok == "--cores" || tok == "-cores" ||
			strings.HasPrefix(tok, "--smp=") || strings.HasPrefix(tok, "-smp=") ||
			strings.HasPrefix(tok, "--cores=") || strings.HasPrefix(tok, "-cores="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n <= 0 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--smp", "val", val))
			}
			smp = n
		case tok == "--iso" || tok == "-iso" || strings.HasPrefix(tok, "--iso=") || strings.HasPrefix(tok, "-iso="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			iso = val
		case strings.HasPrefix(tok, "-"):
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "create", "opt", tok))
		default:
			pos = append(pos, tok)
		}
	}

	arch := strings.TrimSpace(archFlag)
	profile := strings.TrimSpace(nameFlag)

	if len(pos) > 2 {
		return fmt.Errorf("usage: sudo lab create <arch> [name] [--vmid N] [--name NAME]")
	}
	if len(pos) >= 1 {
		if id, isID, idErr := config.ParseVMIDArg(pos[0]); idErr != nil {
			return idErr
		} else if isID {
			if vmid != 0 && vmid != id {
				return fmt.Errorf("conflicting VMID %d and --vmid %d", id, vmid)
			}
			vmid = id
			if len(pos) == 2 {
				if profile != "" && profile != pos[1] {
					return fmt.Errorf("conflicting VM name %q and --name %q", pos[1], profile)
				}
				profile = pos[1]
			}
		} else {
			if arch != "" && config.NormalizeArch(arch) != config.NormalizeArch(pos[0]) {
				return fmt.Errorf("conflicting architecture %q and --arch %q", pos[0], arch)
			}
			arch = pos[0]
			if len(pos) == 2 {
				if profile != "" && profile != pos[1] {
					return fmt.Errorf("conflicting VM name %q and --name %q", pos[1], profile)
				}
				profile = pos[1]
			}
		}
	}

	if arch == "" && vmid > 0 {
		arch = config.InferArchFromVMID(vmid)
	}
	if arch == "" {
		return fmt.Errorf("usage: sudo lab create <arch> [name] [--vmid N] [--name NAME]")
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	return client.CreateVM(context.Background(), api2.CreateVMRequest{
		VMID:     vmid,
		Arch:     arch,
		Name:     profile,
		DiskSize: diskSize,
		RAM:      ram,
		SMP:      smp,
		ISO:      resolveCallerISOArg(iso),
	}, a.Out)
}

func stripCDROMMediaSuffix(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, ','); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func (a App) runSet(sub string, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprint(a.Out, `Usage:
  sudo lab set <vmid | arch name> [options]

Set virtual machine options in <vmid>.conf (Proxmox VE 'qm set' style).
'--name' and '--iso'/'--ide2' apply immediately even while the VM is running;
hardware options (--cores, --memory, --size, --boot, --ssh-port) require the VM to be stopped.

Options:
  --name, -name <name>         Set VM name (fast-plug: works live or stopped)
  --delete, -delete <opt>      Reset option to default (e.g. 'name' -> vm-<vmid>, 'ide2' -> eject ISO)
  --cores, --smp <1-64>        Set vCPU core count
  --memory, --ram <size|MiB>   Set RAM size (e.g. 4096, 4G, 8G)
  --size, -s <size>            Grow qcow2 disk size (e.g. 32G, 64G)
  --iso, --cdrom, --ide2 <iso> Set CD-ROM ISO image (or 'none' to eject; live via QMP if running)
  --boot <order=...>           Set boot order (order=ide2;scsi0 or order=scsi0;ide2)
  --ssh-port <1024-65535>      Set host forwarded SSH port
`)
		return nil
	}
	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	var (
		req     api2.UpdateVMConfigRequest
		changed bool
		pos     []string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--name" || tok == "-name" || strings.HasPrefix(tok, "--name=") || strings.HasPrefix(tok, "-name="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			req.Name = &val
			changed = true
		case tok == "--delete" || tok == "-delete" || strings.HasPrefix(tok, "--delete=") || strings.HasPrefix(tok, "-delete="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			for _, field := range strings.FieldsFunc(val, func(r rune) bool { return r == ',' || r == ' ' }) {
				switch strings.ToLower(strings.TrimSpace(field)) {
				case "name":
					empty := ""
					req.Name = &empty
					changed = true
				case "ide2", "cdrom", "iso":
					empty := ""
					req.ISO = &empty
					changed = true
				default:
					return fmt.Errorf("unsupported --delete target %q (supported: name, ide2)", field)
				}
			}
		case tok == "--cores" || tok == "-cores" || tok == "--smp" || tok == "-smp" ||
			strings.HasPrefix(tok, "--cores=") || strings.HasPrefix(tok, "-cores=") ||
			strings.HasPrefix(tok, "--smp=") || strings.HasPrefix(tok, "-smp="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n <= 0 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", tokFlagName(tok), "val", val))
			}
			req.SMP = &n
			changed = true
		case tok == "--memory" || tok == "-memory" || tok == "--ram" || tok == "-ram" ||
			strings.HasPrefix(tok, "--memory=") || strings.HasPrefix(tok, "-memory=") ||
			strings.HasPrefix(tok, "--ram=") || strings.HasPrefix(tok, "-ram="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			req.RAM = &val
			changed = true
		case tok == "--size" || tok == "-size" || tok == "-s" ||
			strings.HasPrefix(tok, "--size=") || strings.HasPrefix(tok, "-size="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			req.DiskSize = &val
			changed = true
		case tok == "--iso" || tok == "-iso" || tok == "--cdrom" || tok == "-cdrom" || tok == "--ide2" || tok == "-ide2" ||
			strings.HasPrefix(tok, "--iso=") || strings.HasPrefix(tok, "-iso=") ||
			strings.HasPrefix(tok, "--cdrom=") || strings.HasPrefix(tok, "-cdrom=") ||
			strings.HasPrefix(tok, "--ide2=") || strings.HasPrefix(tok, "-ide2="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			cleanISO := resolveCallerISOArg(stripCDROMMediaSuffix(val))
			req.ISO = &cleanISO
			changed = true
		case tok == "--boot" || tok == "-boot" || strings.HasPrefix(tok, "--boot=") || strings.HasPrefix(tok, "-boot="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			req.Boot = &val
			changed = true
		case tok == "--ssh-port" || tok == "-ssh-port" || strings.HasPrefix(tok, "--ssh-port=") || strings.HasPrefix(tok, "-ssh-port="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n <= 0 || n > 65535 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--ssh-port", "val", val))
			}
			req.SSHPort = &n
			changed = true
		case strings.HasPrefix(tok, "-"):
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", sub, "opt", tok))
		default:
			pos = append(pos, tok)
		}
	}

	if len(pos) == 0 || !changed {
		return fmt.Errorf("usage: sudo lab set <vmid | arch name> --name <name> [--cores N] [--memory 4G] [--boot ...]")
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	vmid, _, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", sub, "args", strings.Join(rem, " ")))
	}

	if err := client.UpdateVMConfig(ctx, vmid, req); err != nil {
		return err
	}
	cfg, cfgErr := client.GetVMConfig(ctx, vmid)
	finalName := cfg.Name
	if cfgErr != nil || finalName == "" {
		finalName = config.DefaultVMName(vmid)
	}

	if req.Name != nil && req.SMP == nil && req.RAM == nil && req.DiskSize == nil && req.ISO == nil && req.SSHPort == nil && req.Boot == nil {
		fmt.Fprintln(a.Out, i18n.T("cli.vm.renamed",
			"vmid", config.FormatVMID(vmid),
			"name", finalName,
		))
		return nil
	}
	fmt.Fprintln(a.Out, i18n.T("cli.vm.updated",
		"vmid", config.FormatVMID(vmid),
		"name", finalName,
	))
	return nil
}

func (a App) runRename(sub string, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.Out, "Usage: sudo lab rename <vmid | arch name> <new-name>")
		return nil
	}
	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	var pos []string
	for _, tok := range args {
		if strings.HasPrefix(tok, "-") {
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", sub, "opt", tok))
		}
		pos = append(pos, tok)
	}
	if len(pos) < 2 {
		return fmt.Errorf("usage: sudo lab rename <vmid | arch name> <new-name>")
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	vmid, _, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}
	if len(rem) != 1 {
		return fmt.Errorf("usage: sudo lab rename <vmid | arch name> <new-name>")
	}

	newName := rem[0]
	if err := client.UpdateVMConfig(ctx, vmid, api2.UpdateVMConfigRequest{Name: &newName}); err != nil {
		return err
	}
	cfg, _ := client.GetVMConfig(ctx, vmid)
	nameOut := cfg.Name
	if nameOut == "" {
		nameOut = newName
	}
	fmt.Fprintln(a.Out, i18n.T("cli.vm.renamed",
		"vmid", config.FormatVMID(vmid),
		"name", nameOut,
	))
	return nil
}

func (a App) runConfig(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.Out, "Usage: lab config <vmid | arch name>")
		return nil
	}
	var pos []string
	for _, tok := range args {
		if strings.HasPrefix(tok, "-") {
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "config", "opt", tok))
		}
		pos = append(pos, tok)
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: lab config <vmid | arch name>")
	}
	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	vmid, _, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "config", "args", strings.Join(rem, " ")))
	}
	cfg, err := client.GetVMConfig(ctx, vmid)
	if err != nil {
		return err
	}
	_, err = io.WriteString(a.Out, cfg.Raw)
	return err
}

func (a App) runStart(sub string, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprint(a.Out, `Usage:
  sudo lab start <vmid | arch profile> [--iso FILE] [--ram 4G] [--smp 4] [--foreground]

Start a virtual machine (alias: up). By default QEMU runs daemonized in the background via labdaemon.

Options:
  --iso <file>       Boot from the specified CD-ROM ISO image
  --ram <size>       Temporary RAM size override for this boot (e.g. 4G, 8G)
  --smp <cores>      Temporary vCPU count override for this boot (e.g. 2, 4)
  --foreground       Run QEMU in the foreground instead of daemonizing
  -d, --daemon       Run QEMU in the background (default)
`)
		return nil
	}

	var (
		iso        string
		hasISO     bool
		ram        string
		smp        int
		foreground bool
		pos        []string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--addr" || strings.HasPrefix(tok, "--addr="),
			tok == "--bind" || strings.HasPrefix(tok, "--bind="),
			tok == "--host" || strings.HasPrefix(tok, "--host="),
			tok == "--port" || strings.HasPrefix(tok, "--port="):
			return errors.New(i18n.T("cli.err.addr_only_web"))
		case tok == "-d" || tok == "--daemon":
			foreground = false
		case tok == "--foreground":
			foreground = true
		case tok == "--iso" || strings.HasPrefix(tok, "--iso="):
			val, next, err := takeFlagVal(args, i, "--iso")
			if err != nil {
				return err
			}
			i = next
			iso = val
			hasISO = true
		case tok == "--ram" || strings.HasPrefix(tok, "--ram="):
			val, next, err := takeFlagVal(args, i, "--ram")
			if err != nil {
				return err
			}
			i = next
			ram = val
		case tok == "--smp" || strings.HasPrefix(tok, "--smp="):
			val, next, err := takeFlagVal(args, i, "--smp")
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n <= 0 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--smp", "val", val))
			}
			smp = n
		case strings.HasPrefix(tok, "-"):
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", sub, "opt", tok))
		default:
			pos = append(pos, tok)
		}
	}

	if len(pos) == 0 {
		return errors.New(i18n.T("cli.err.missing_vm_target", "usage", fmt.Sprintf("sudo lab %s <vmid | arch profile> [--iso FILE]", sub)))
	}

	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}

	if foreground {
		inst, rem, resErr := config.ResolveTarget(paths, pos)
		if resErr != nil {
			return resErr
		}
		if len(rem) > 1 {
			return errors.New(i18n.T("cli.err.too_many_args", "cmd", sub, "args", strings.Join(rem, " ")))
		}
		if len(rem) == 1 && !hasISO {
			iso = rem[0]
		}
		wd, _ := os.Getwd()
		return vm.Start(paths, vm.StartOptions{
			Instance:    inst,
			ISOArg:      iso,
			CallerPWD:   wd,
			Foreground:  true,
			RAMOverride: ram,
			SMPOverride: smp,
		}, a.Out, a.Err)
	}

	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	vmid, _, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 1 {
		return errors.New(i18n.T("cli.err.too_many_args", "cmd", sub, "args", strings.Join(rem, " ")))
	}
	if len(rem) == 1 && !hasISO {
		iso = rem[0]
		hasISO = true
	}

	var isoPtr *string
	if hasISO {
		resolvedISO := resolveCallerISOArg(iso)
		isoPtr = &resolvedISO
	}
	return client.StartVM(ctx, vmid, api2.StartVMRequest{
		ISO: isoPtr,
		RAM: ram,
		SMP: smp,
	}, a.Out)
}

func (a App) runStop(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprint(a.Out, `Usage:
  sudo lab stop <vmid | arch profile> [--force] [--timeout SEC]

Stop a running virtual machine (graceful ACPI/QMP powerdown, falling back to SIGTERM/SIGKILL).

Options:
  -f, --force        Stop immediately without waiting for ACPI shutdown
  --timeout <sec>    Seconds to wait for graceful ACPI shutdown (default: 5)
  --all              Stop all running VMs
`)
		return nil
	}

	var (
		force      bool
		all        bool
		timeoutSec = 5
		pos        []string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "-f" || tok == "--force":
			force = true
		case tok == "--all":
			all = true
		case tok == "--timeout" || strings.HasPrefix(tok, "--timeout="):
			val, next, err := takeFlagVal(args, i, "--timeout")
			if err != nil {
				return err
			}
			i = next
			secs, convErr := strconv.Atoi(val)
			if convErr != nil || secs <= 0 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--timeout", "val", val))
			}
			timeoutSec = secs
		case strings.HasPrefix(tok, "-"):
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "stop", "opt", tok))
		default:
			pos = append(pos, tok)
		}
	}

	if !all && len(pos) == 0 {
		return errors.New(i18n.T("cli.err.missing_vm_target", "usage", "sudo lab stop <vmid | arch profile> [--force]"))
	}

	if err := a.requireRoot("stop", args...); err != nil {
		return err
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if all || (len(pos) == 1 && pos[0] == "all") {
		vms, err := client.ListVMs(ctx)
		if err != nil {
			return err
		}
		for _, v := range vms {
			if err := client.StopVM(ctx, v.VMID, force, timeoutSec, a.Out); err != nil {
				return err
			}
		}
		return nil
	}

	vmid, _, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "stop", "args", strings.Join(rem, " ")))
	}
	return client.StopVM(ctx, vmid, force, timeoutSec, a.Out)
}

func (a App) runReboot(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.Out, "Usage: sudo lab reboot <vmid | arch profile>")
		return nil
	}
	if err := a.requireRoot("reboot", args...); err != nil {
		return err
	}

	var pos []string
	for _, tok := range args {
		if strings.HasPrefix(tok, "-") {
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "reboot", "opt", tok))
		}
		pos = append(pos, tok)
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	vmid, _, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "reboot", "args", strings.Join(rem, " ")))
	}
	return client.RebootVM(ctx, vmid, a.Out)
}

func (a App) runCDROM(sub string, args []string, forceEject bool) error {
	if hasHelpFlag(args) {
		if forceEject {
			fmt.Fprintln(a.Out, "Usage: sudo lab eject <vmid | arch profile>")
		} else {
			fmt.Fprintf(a.Out, "Usage:\n  sudo lab %s <vmid | arch profile> <iso_file>\n  sudo lab %s <vmid | arch profile> --eject\n", sub, sub)
		}
		return nil
	}
	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	var (
		ejectFlag bool
		isoFlag   string
		pos       []string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case !forceEject && (tok == "-e" || tok == "--eject"):
			ejectFlag = true
		case !forceEject && (tok == "--iso" || strings.HasPrefix(tok, "--iso=")):
			val, next, err := takeFlagVal(args, i, "--iso")
			if err != nil {
				return err
			}
			i = next
			isoFlag = val
		case strings.HasPrefix(tok, "-"):
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", sub, "opt", tok))
		default:
			pos = append(pos, tok)
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	vmid, _, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}

	if forceEject {
		if len(rem) > 0 {
			return errors.New(i18n.T("cli.err.unexpected_args", "cmd", sub, "args", strings.Join(rem, " ")))
		}
		ejectFlag = true
	} else {
		if len(rem) == 1 && isoFlag == "" && !ejectFlag {
			if strings.EqualFold(rem[0], "eject") || strings.EqualFold(rem[0], "none") {
				ejectFlag = true
			} else {
				isoFlag = rem[0]
			}
			rem = nil
		}
		if len(rem) > 0 {
			return errors.New(i18n.T("cli.err.unexpected_args", "cmd", sub, "args", strings.Join(rem, " ")))
		}
		if ejectFlag && strings.TrimSpace(isoFlag) != "" {
			return fmt.Errorf("cannot combine --eject with an ISO path")
		}
		if !ejectFlag && strings.TrimSpace(isoFlag) == "" {
			return fmt.Errorf("usage: sudo lab %s <vmid | arch profile> <iso_file | --eject>", sub)
		}
	}

	wasRunning := false
	if vms, lErr := client.ListVMs(ctx); lErr == nil {
		for _, v := range vms {
			if v.VMID == vmid {
				wasRunning = v.Running
				break
			}
		}
	}

	if ejectFlag {
		none := "none"
		if err := client.UpdateVMConfig(ctx, vmid, api2.UpdateVMConfigRequest{IDE2: &none}); err != nil {
			return err
		}
		key := "cli.vm.iso_ejected"
		if wasRunning {
			key = "cli.vm.iso_ejected_live"
		}
		fmt.Fprintln(a.Out, i18n.T(key, "vmid", config.FormatVMID(vmid)))
		return nil
	}

	resolvedISO := resolveCallerISOArg(isoFlag)
	if err := client.UpdateVMConfig(ctx, vmid, api2.UpdateVMConfigRequest{ISO: &resolvedISO}); err != nil {
		return err
	}
	cfg, _ := client.GetVMConfig(ctx, vmid)
	mountedISO := stripCDROMMediaSuffix(cfg.IDE2)
	key := "cli.vm.iso_mounted"
	if wasRunning {
		key = "cli.vm.iso_mounted_live"
	}
	fmt.Fprintln(a.Out, i18n.T(key, "vmid", config.FormatVMID(vmid), "iso", mountedISO))
	return nil
}

func (a App) runConnect(args []string, forceSSH bool) error {
	var pos []string
	for _, tok := range args {
		if tok == "-h" || tok == "--help" {
			fmt.Fprintln(a.Out, "Usage:\n  lab connect <vmid | arch profile>            (SPICE .vv viewer)\n  lab connect ssh <vmid | arch profile> [user] (SSH)")
			return nil
		}
		if strings.HasPrefix(tok, "-") {
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "connect", "opt", tok))
		}
		pos = append(pos, tok)
	}

	mode := vm.ConnectViewer
	if forceSSH {
		mode = vm.ConnectSSH
	} else if len(pos) > 0 {
		switch pos[0] {
		case "ssh":
			mode = vm.ConnectSSH
			pos = pos[1:]
		case "viewer", "spice":
			mode = vm.ConnectViewer
			pos = pos[1:]
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}

	sshUser := ""
	if mode == vm.ConnectSSH && len(rem) == 1 {
		sshUser = rem[0]
		rem = nil
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "connect", "args", strings.Join(rem, " ")))
	}

	return vm.Connect(paths, inst, vm.ConnectOptions{
		Mode:    mode,
		SSHUser: sshUser,
	}, a.Out)
}

func (a App) runDestroy(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.Out, "Usage: sudo lab destroy <vmid | arch profile> [-y|--yes]")
		return nil
	}
	if err := a.requireRoot("destroy", args...); err != nil {
		return err
	}

	var (
		assumeYes bool
		pos       []string
	)

	for _, tok := range args {
		switch tok {
		case "-y", "--yes":
			assumeYes = true
		default:
			if strings.HasPrefix(tok, "-") {
				return errors.New(i18n.T("cli.err.unknown_option", "cmd", "destroy", "opt", tok))
			}
			pos = append(pos, tok)
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	vmid, vmName, rem, err := resolveTargetVM(ctx, client, paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "destroy", "args", strings.Join(rem, " ")))
	}

	if !assumeYes {
		cfg, _ := client.GetVMConfig(ctx, vmid)
		fmt.Fprint(a.Out, i18n.T("cli.destroy.confirm",
			"vmid", config.FormatVMID(vmid),
			"arch", cfg.Arch,
			"profile", vmName,
		))
		if !setup.Confirm(a.In) {
			return errors.New(i18n.T("cli.err.canceled"))
		}
	}

	return client.DestroyVM(ctx, vmid, false, a.Out)
}

func (a App) runToken(args []string) error {
	if len(args) == 0 || hasHelpFlag(args) {
		fmt.Fprint(a.Out, `Usage:
  sudo lab token create <userid> <tokenid> [--comment TEXT]
  sudo lab token list [userid]
  sudo lab token delete <userid>!<tokenid>

Manage Proxmox VE-compatible stateless API tokens (PVEAPIToken=<userid>!<tokenid>=<secret>)
for both '@pam' (e.g. root@pam, artisan@pam) and '@lab' (e.g. admin@lab) users.
`)
		return nil
	}
	sub := strings.TrimSpace(args[0])
	rest := args[1:]

	if err := a.requireRoot("token "+sub, rest...); err != nil {
		return err
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()

	switch sub {
	case "create", "add":
		var comment string
		var pos []string
		for i := 0; i < len(rest); i++ {
			tok := rest[i]
			switch {
			case tok == "--comment" || strings.HasPrefix(tok, "--comment="):
				val, next, fErr := takeFlagVal(rest, i, "--comment")
				if fErr != nil {
					return fErr
				}
				i = next
				comment = val
			case strings.HasPrefix(tok, "-"):
				return errors.New(i18n.T("cli.err.unknown_option", "cmd", "token create", "opt", tok))
			default:
				pos = append(pos, tok)
			}
		}
		var uid, tid string
		if len(pos) == 1 && strings.Contains(pos[0], "!") {
			var sErr error
			uid, tid, sErr = auth.SplitFullTokenID(pos[0])
			if sErr != nil {
				return sErr
			}
		} else if len(pos) == 2 {
			var nErr error
			uid, _, _, nErr = auth.NormalizeUserID(pos[0], "")
			if nErr != nil {
				return nErr
			}
			tid = strings.TrimSpace(pos[1])
		} else {
			return fmt.Errorf("usage: sudo lab token create <userid> <tokenid> [--comment TEXT]")
		}

		var created auth.CreatedToken
		apiPath := fmt.Sprintf("/api2/json/access/users/%s/token/%s", url.PathEscape(uid), url.PathEscape(tid))
		if err := client.DoJSON(ctx, http.MethodPost, apiPath, api2.CreateTokenRequest{Comment: comment}, &created); err != nil {
			return err
		}
		fmt.Fprintf(a.Out, "==> Created API token %s (save the secret now — it will not be shown again):\n", created.FullTokenID)
		fmt.Fprintf(a.Out, "    Authorization: PVEAPIToken=%s=%s\n", created.FullTokenID, created.Value)
		return nil

	case "list", "ls":
		if len(rest) > 1 {
			return fmt.Errorf("usage: sudo lab token list [userid]")
		}
		var tokens []auth.TokenInfo
		if len(rest) == 1 {
			uid, _, _, nErr := auth.NormalizeUserID(rest[0], "")
			if nErr != nil {
				return nErr
			}
			if err := client.DoJSON(ctx, http.MethodGet, "/api2/json/access/users/"+url.PathEscape(uid)+"/token", nil, &tokens); err != nil {
				return err
			}
		} else {
			var err error
			tokens, err = auth.ListAPITokens(paths, "")
			if err != nil {
				return err
			}
		}
		fmt.Fprintf(a.Out, "%-28s %-18s %s\n", "TOKENID", "USER", "COMMENT")
		for _, tk := range tokens {
			fmt.Fprintf(a.Out, "%-28s %-18s %s\n", tk.FullTokenID, tk.UserID, tk.Comment)
		}
		return nil

	case "delete", "rm", "remove":
		var uid, tid string
		if len(rest) == 1 {
			var sErr error
			uid, tid, sErr = auth.SplitFullTokenID(rest[0])
			if sErr != nil {
				return sErr
			}
		} else if len(rest) == 2 {
			var nErr error
			uid, _, _, nErr = auth.NormalizeUserID(rest[0], "")
			if nErr != nil {
				return nErr
			}
			tid = strings.TrimSpace(rest[1])
		} else {
			return fmt.Errorf("usage: sudo lab token delete <userid>!<tokenid>")
		}
		apiPath := fmt.Sprintf("/api2/json/access/users/%s/token/%s", url.PathEscape(uid), url.PathEscape(tid))
		if err := client.DoJSON(ctx, http.MethodDelete, apiPath, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(a.Out, "==> Deleted API token %s!%s.\n", uid, tid)
		return nil

	default:
		return errors.New(i18n.T("cli.err.unsupported_arg", "cmd", "token", "arg", sub))
	}
}

func (a App) runUser(args []string) error {
	if len(args) == 0 || hasHelpFlag(args) {
		fmt.Fprint(a.Out, `Usage:
  sudo lab user add <username[@lab]> --password <password> [--comment TEXT]
  sudo lab user list
  sudo lab user delete <username[@lab]>

Manage built-in '@lab' realm users (Linux system accounts authenticate automatically under '@pam').
`)
		return nil
	}
	sub := strings.TrimSpace(args[0])
	rest := args[1:]

	if err := a.requireRoot("user "+sub, rest...); err != nil {
		return err
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	client, err := a.apiClient(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()

	switch sub {
	case "add", "create", "set":
		var password, comment string
		var pos []string
		for i := 0; i < len(rest); i++ {
			tok := rest[i]
			switch {
			case tok == "--password" || strings.HasPrefix(tok, "--password="):
				val, next, fErr := takeFlagVal(rest, i, "--password")
				if fErr != nil {
					return fErr
				}
				i = next
				password = val
			case tok == "--comment" || strings.HasPrefix(tok, "--comment="):
				val, next, fErr := takeFlagVal(rest, i, "--comment")
				if fErr != nil {
					return fErr
				}
				i = next
				comment = val
			case strings.HasPrefix(tok, "-"):
				return errors.New(i18n.T("cli.err.unknown_option", "cmd", "user add", "opt", tok))
			default:
				pos = append(pos, tok)
			}
		}
		if len(pos) != 1 || password == "" {
			return fmt.Errorf("usage: sudo lab user add <username[@lab]> --password <password> [--comment TEXT]")
		}
		var info auth.UserInfo
		if err := client.DoJSON(ctx, http.MethodPost, "/api2/json/access/users", api2.CreateUserRequest{
			UserID:   pos[0],
			Password: password,
			Comment:  comment,
		}, &info); err != nil {
			return err
		}
		fmt.Fprintf(a.Out, "==> Configured user %s.\n", info.UserID)
		return nil

	case "list", "ls":
		var users []auth.UserInfo
		if err := client.DoJSON(ctx, http.MethodGet, "/api2/json/access/users", nil, &users); err != nil {
			return err
		}
		fmt.Fprintf(a.Out, "%-22s %-8s %s\n", "USERID", "ENABLED", "COMMENT")
		for _, u := range users {
			fmt.Fprintf(a.Out, "%-22s %-8v %s\n", u.UserID, u.Enabled, u.Comment)
		}
		return nil

	case "delete", "rm", "remove":
		if len(rest) != 1 {
			return fmt.Errorf("usage: sudo lab user delete <username[@lab]>")
		}
		uid, _, _, nErr := auth.NormalizeUserID(rest[0], "lab")
		if nErr != nil {
			return nErr
		}
		if err := client.DoJSON(ctx, http.MethodDelete, "/api2/json/access/users/"+url.PathEscape(uid), nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(a.Out, "==> Deleted user %s.\n", uid)
		return nil

	default:
		return errors.New(i18n.T("cli.err.unsupported_arg", "cmd", "user", "arg", sub))
	}
}

func (a App) runSetup(sub string, args []string) error {
	var (
		checkOnly bool
		assumeYes bool
		noGUI     bool
		archs     []string
	)

	for _, tok := range args {
		switch tok {
		case "-h", "--help":
			fmt.Fprintln(a.Out, "Usage: sudo lab setup [arch...|host|all] [--check] [-y|--yes] [--no-gui]")
			return nil
		case "--check":
			checkOnly = true
		case "-y", "--yes":
			assumeYes = true
		case "--no-gui":
			noGUI = true
		default:
			if strings.HasPrefix(tok, "-") {
				return errors.New(i18n.T("cli.err.unknown_option", "cmd", "setup", "opt", tok))
			}
			archs = append(archs, tok)
		}
	}

	if !checkOnly {
		if err := a.requireRoot(sub, args...); err != nil {
			return err
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	euid := a.geteuid()
	return setup.Run(paths, setup.Options{
		Archs:     archs,
		CheckOnly: checkOnly,
		AssumeYes: assumeYes,
		NoGUI:     noGUI,
		EUID:      &euid,
	}, a.In, a.Out, a.Err)
}

func (a App) runUninstall(args []string) error {
	var (
		purge          bool
		assumeYes      bool
		usrBin         bool
		prefix         string
		prefixExplicit bool
		rootDir        = "/"
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "-h" || tok == "--help":
			fmt.Fprint(a.Out, `Usage:
  sudo lab uninstall [options]

Stops labproxy/labdaemon if running and removes /usr/local/bin/{lab,labdaemon,labproxy}, systemd units,
shell completions, and /usr/lib/penguins-lab/, preserving /var/lib/penguins-lab/ (VMs and configs) and /var/lib/vz/template/iso/.

Options:
  --purge            Also remove /var/lib/penguins-lab/ and ~/.local/share/penguins-lab/ (never touches /var/lib/vz/template/iso/)
  -y, --yes          Skip interactive confirmation prompt for --purge
  --prefix <dir>     Binary installation directory (default: /usr/local/bin, plus /usr/bin check)
  --usr-bin          Explicitly target /usr/bin
  --root <dir>       Target root filesystem (default: /)
  -h, --help         Show this help message
`)
			return nil
		case tok == "--purge":
			purge = true
		case tok == "-y" || tok == "--yes":
			assumeYes = true
		case tok == "--usr-bin":
			usrBin = true
		case tok == "--prefix" || strings.HasPrefix(tok, "--prefix="):
			val, next, err := takeFlagVal(args, i, "--prefix")
			if err != nil {
				return err
			}
			i = next
			prefix = val
			prefixExplicit = true
		case tok == "--root" || strings.HasPrefix(tok, "--root="):
			val, next, err := takeFlagVal(args, i, "--root")
			if err != nil {
				return err
			}
			i = next
			rootDir = val
		default:
			return fmt.Errorf("unsupported option or argument for 'uninstall': %s", tok)
		}
	}

	cleanRoot := strings.TrimSpace(rootDir)
	if cleanRoot == "" {
		cleanRoot = "/"
	}

	if cleanRoot == "/" {
		if err := a.requireRoot("uninstall", args...); err != nil {
			return err
		}
	}

	defPrefix := install.DefaultInstallPrefix
	fbPrefix := install.FallbackInstallPrefix
	if cleanRoot != "/" {
		defPrefix = strings.TrimRight(cleanRoot, "/") + defPrefix
		fbPrefix = strings.TrimRight(cleanRoot, "/") + fbPrefix
	}
	rawPrefix := prefix
	if !prefixExplicit {
		rawPrefix = defPrefix
	}

	targetPrefix, resolvedExplicit, err := install.ResolvePrefixFlag(rawPrefix, prefixExplicit, usrBin, fbPrefix)
	if err != nil {
		return err
	}

	return install.Uninstall(install.UninstallOptions{
		TargetPrefix:   targetPrefix,
		PrefixExplicit: resolvedExplicit,
		FallbackPrefix: fbPrefix,
		RootDir:        cleanRoot,
		Purge:          purge,
		AssumeYes:      assumeYes,
		Getenv:         a.Getenv,
	}, a.In, a.Out)
}

func (a App) parseWebBindArgs(cmdName string, args []string) (string, error) {
	var (
		addr    string
		host    string
		port    string
		hasFlag bool
	)
	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--addr" || strings.HasPrefix(tok, "--addr="),
			tok == "--bind" || strings.HasPrefix(tok, "--bind="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return "", err
			}
			i = next
			addr = val
			hasFlag = true
		case tok == "--host" || strings.HasPrefix(tok, "--host="):
			val, next, err := takeFlagVal(args, i, "--host")
			if err != nil {
				return "", err
			}
			i = next
			host = val
			hasFlag = true
		case tok == "--port" || strings.HasPrefix(tok, "--port="):
			val, next, err := takeFlagVal(args, i, "--port")
			if err != nil {
				return "", err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n <= 0 || n > 65535 {
				return "", errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--port", "val", val))
			}
			port = strconv.Itoa(n)
			hasFlag = true
		case strings.HasPrefix(tok, "-"):
			return "", errors.New(i18n.T("cli.err.unknown_option", "cmd", cmdName, "opt", tok))
		default:
			return "", errors.New(i18n.T("cli.err.unsupported_arg", "cmd", cmdName, "arg", tok))
		}
	}

	if !hasFlag {
		if envBind := strings.TrimSpace(a.getenv(proxy.EnvBindAddr)); envBind != "" {
			addr = envBind
		}
	}
	return proxy.ResolveListenAddr(addr, host, port)
}

func (a App) runWeb(args []string) error {
	if len(args) > 0 {
		switch strings.TrimSpace(args[0]) {
		case "start":
			return a.runWebStart(args[1:])
		case "stop":
			return a.runWebStop(args[1:])
		}
	}

	if hasHelpFlag(args) {
		fmt.Fprintf(a.Out, `Usage:
  sudo lab web start [--bind %s] [--host %s] [--port %s]   (start labdaemon + HTTPS labproxy in background)
  sudo lab web stop                                        (stop background labproxy and labdaemon)
  lab web [--bind %s] [--host %s] [--port %s]              (run HTTPS labproxy in the foreground)

Options:
  --bind, --addr <host:port>   HTTPS listen address (default: %s; override e.g. 127.0.0.1:7006; env: %s)
  --host <host>                HTTPS listen host override (default: %s)
  --port <port>                HTTPS listen port override (default: %s)

Architecture (Proxmox VE pvedaemon + pveproxy model):
  - labdaemon runs as root on 127.0.0.1:%s and unix://<data_dir>/run/labdaemon.sock
  - labproxy runs unprivileged (www-data) on HTTPS :%s with LABAuthCookie+CSRF (and PVEAuthCookie fallback) and PVEAPIToken auth
`, proxy.DefaultAddr, proxy.DefaultHost, proxy.DefaultPort, proxy.DefaultAddr, proxy.DefaultHost, proxy.DefaultPort, proxy.DefaultAddr, proxy.EnvBindAddr, proxy.DefaultHost, proxy.DefaultPort, daemon.DefaultPort, proxy.DefaultPort)
		return nil
	}

	resolvedAddr, err := a.parseWebBindArgs("web", args)
	if err != nil {
		return err
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}

	// If labdaemon is not already listening on 127.0.0.1:7085, spin up an in-process labdaemon for foreground convenience.
	daemonAddr := strings.TrimSpace(a.getenv(daemon.EnvDaemonAddr))
	if daemonAddr == "" {
		daemonAddr = daemon.DefaultAddr
	}
	if conn, dialErr := net.DialTimeout("tcp", daemonAddr, 150*time.Millisecond); dialErr == nil {
		_ = conn.Close()
	} else {
		dInst, dErr := daemon.Start(paths, daemon.Options{
			Addr:       daemonAddr,
			AppVersion: AppVersion,
		})
		if dErr == nil {
			daemonAddr = dInst.TCPAddr
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = dInst.Shutdown(ctx)
			}()
		}
	}

	return proxy.ListenAndServe(paths, proxy.Options{
		Addr:       resolvedAddr,
		DaemonAddr: daemonAddr,
	}, a.Out)
}

func (a App) runWebStart(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintf(a.Out, `Usage:
  sudo lab web start [--bind %s] [--host %s] [--port %s]

Start Penguins Lab's privileged labdaemon (127.0.0.1:%s) and unprivileged HTTPS labproxy (:%s) in the background.

Options:
  --bind, --addr <host:port>   HTTPS listen address (default: %s; use --bind 127.0.0.1:7006 for loopback-only; env: %s)
  --host <host>                HTTPS listen host override (default: %s)
  --port <port>                HTTPS listen port override (default: %s)
`, proxy.DefaultAddr, proxy.DefaultHost, proxy.DefaultPort, daemon.DefaultPort, proxy.DefaultPort, proxy.DefaultAddr, proxy.EnvBindAddr, proxy.DefaultHost, proxy.DefaultPort)
		return nil
	}
	if err := a.requireRoot("web start", args...); err != nil {
		return err
	}

	resolvedAddr, err := a.parseWebBindArgs("web start", args)
	if err != nil {
		return err
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	return proxy.StartStack(paths, proxy.StackOptions{
		BindAddr:       resolvedAddr,
		DropPrivileges: true,
	}, a.Out)
}

func (a App) runWebStop(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.Out, "Usage: sudo lab web stop [--timeout SEC]")
		return nil
	}
	if err := a.requireRoot("web stop", args...); err != nil {
		return err
	}

	webTimeout := 3 * time.Second
	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--timeout" || strings.HasPrefix(tok, "--timeout="):
			val, next, err := takeFlagVal(args, i, "--timeout")
			if err != nil {
				return err
			}
			i = next
			secs, convErr := strconv.Atoi(val)
			if convErr != nil || secs <= 0 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--timeout", "val", val))
			}
			webTimeout = time.Duration(secs) * time.Second
		case strings.HasPrefix(tok, "-"):
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "web stop", "opt", tok))
		default:
			return errors.New(i18n.T("cli.err.unsupported_arg", "cmd", "web stop", "arg", tok))
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	return proxy.StopStack(paths, webTimeout, a.Out)
}

func (a App) runInternalDaemon(args []string) error {
	var addr, sockPath string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--addr":
			val, next, err := takeFlagVal(args, i, "--addr")
			if err != nil {
				return err
			}
			i, addr = next, val
		case "--socket":
			val, next, err := takeFlagVal(args, i, "--socket")
			if err != nil {
				return err
			}
			i, sockPath = next, val
		}
	}
	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	return daemon.ListenAndServe(paths, daemon.Options{
		Addr:       addr,
		SocketPath: sockPath,
		AppVersion: AppVersion,
	}, a.Out)
}

func (a App) runInternalProxy(args []string) error {
	var bindAddr, daemonAddr string
	var dropPrivs bool
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--bind", "--addr":
			val, next, err := takeFlagVal(args, i, args[i])
			if err != nil {
				return err
			}
			i, bindAddr = next, val
		case "--daemon-addr":
			val, next, err := takeFlagVal(args, i, "--daemon-addr")
			if err != nil {
				return err
			}
			i, daemonAddr = next, val
		case "--drop-privileges":
			dropPrivs = true
		}
	}
	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	return proxy.ListenAndServe(paths, proxy.Options{
		Addr:           bindAddr,
		DaemonAddr:     daemonAddr,
		DropPrivileges: dropPrivs,
	}, a.Out)
}

func (a App) runCompletion(args []string) error {
	return completion.Run("lab", completion.TargetLab, args, a.geteuid, a.Out, a.Err)
}

func extractGlobalFlags(args []string, getenv func(string) string) (home string, lang string, rest []string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if tok == "--home" || strings.HasPrefix(tok, "--home=") {
			val, next, flagErr := takeFlagVal(args, i, "--home")
			if flagErr != nil {
				return "", "", nil, flagErr
			}
			if val == "" {
				return "", "", nil, errors.New(i18n.T("cli.err.missing_flag_value", "flag", "--home"))
			}
			home = val
			i = next
			continue
		}
		if tok == "--lang" || strings.HasPrefix(tok, "--lang=") {
			val, next, flagErr := takeFlagVal(args, i, "--lang")
			if flagErr != nil {
				return "", "", nil, flagErr
			}
			if val == "" {
				return "", "", nil, errors.New(i18n.T("cli.err.missing_flag_value", "flag", "--lang"))
			}
			lang = val
			i18n.SetLocale(i18n.Resolve(lang, getenv))
			i = next
			continue
		}
		rest = append(rest, tok)
	}
	return home, lang, rest, nil
}

func tokFlagName(tok string) string {
	if idx := strings.IndexByte(tok, '='); idx > 0 {
		return tok[:idx]
	}
	return tok
}

func takeFlagVal(args []string, idx int, flagName string) (string, int, error) {
	tok := args[idx]
	if eq := strings.IndexByte(tok, '='); eq >= 0 {
		val := strings.TrimSpace(tok[eq+1:])
		if val == "" {
			return "", idx, errors.New(i18n.T("cli.err.missing_flag_value", "flag", flagName))
		}
		return val, idx, nil
	}
	if idx+1 >= len(args) {
		return "", idx, errors.New(i18n.T("cli.err.missing_flag_value", "flag", flagName))
	}
	return strings.TrimSpace(args[idx+1]), idx + 1, nil
}
