package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/completion"
	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
	"github.com/pieroproietti/penguins-lab/internal/install"
	"github.com/pieroproietti/penguins-lab/internal/setup"
	"github.com/pieroproietti/penguins-lab/internal/vm"
	"github.com/pieroproietti/penguins-lab/internal/web"
)

// AppVersion identifies the build version of `lab` (overridable via -ldflags "-X github.com/pieroproietti/penguins-lab/internal/cli.AppVersion=...").
var AppVersion = "devel"

// App encapsulates I/O streams and path resolution for the `lab` CLI.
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

// requireRoot verifies that the command runs with root privileges (euid == 0).
// Without sudo it returns a clear message without touching the filesystem.
func (a App) requireRoot(cmd string, args ...string) error {
	if a.geteuid() == 0 {
		return nil
	}
	suggested := "sudo lab " + cmd
	if len(args) > 0 {
		suggested += " " + strings.Join(args, " ")
	}
	return errors.New(i18n.T("cli.err.root_required", "cmd", cmd, "suggested", suggested))
}

// Run dispatches the requested CLI subcommand while applying global options (e.g. --home, --lang).
func (a App) Run(args []string) error {
	// Prime locale from environment first so flag-parsing errors are localized too.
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
	case "setup", "deps":
		return a.runSetup(sub, rest)
	case "uninstall":
		return a.runUninstall(rest)
	case "web":
		return a.runWeb(rest)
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
  start [--bind %s]          %-44s [sudo]
  stop                                   %-44s [sudo]
  web [--bind %s]            %s
  ssh -L %s:%s <user>@<host>   (SSH tunnel for remote Web UI access)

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

%s
  /usr/local/bin/lab                     %s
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
		i18n.T("cli.help.section_web", "addr", web.DefaultAddr),
		web.DefaultAddr,
		i18n.T("cli.help.cmd_start_web"),
		i18n.T("cli.help.cmd_stop_web"),
		web.DefaultAddr,
		i18n.T("cli.help.cmd_web"),
		web.DefaultPort,
		web.DefaultAddr,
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
		i18n.T("cli.help.section_fhs"),
		i18n.T("cli.help.fhs_bin"),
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
	rows, err := vm.List(paths, vm.ListOptions{})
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
	wd, _ := os.Getwd()
	_, err = vm.Create(paths, vm.CreateOptions{
		Arch:      arch,
		Profile:   profile,
		VMID:      vmid,
		DiskSize:  diskSize,
		RAM:       ram,
		SMP:       smp,
		ISO:       iso,
		CallerPWD: wd,
	}, a.Out)
	return err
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
		opts    vm.UpdateOptions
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
			opts.Name = &val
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
					opts.Name = &empty
					changed = true
				case "ide2", "cdrom", "iso":
					empty := ""
					opts.ISO = &empty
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
			opts.SMP = &n
			changed = true
		case tok == "--memory" || tok == "-memory" || tok == "--ram" || tok == "-ram" ||
			strings.HasPrefix(tok, "--memory=") || strings.HasPrefix(tok, "-memory=") ||
			strings.HasPrefix(tok, "--ram=") || strings.HasPrefix(tok, "-ram="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			opts.RAM = &val
			changed = true
		case tok == "--size" || tok == "-size" || tok == "-s" ||
			strings.HasPrefix(tok, "--size=") || strings.HasPrefix(tok, "-size="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			opts.DiskSize = &val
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
			cleanISO := stripCDROMMediaSuffix(val)
			opts.ISO = &cleanISO
			changed = true
		case tok == "--boot" || tok == "-boot" || strings.HasPrefix(tok, "--boot=") || strings.HasPrefix(tok, "-boot="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			opts.Boot = &val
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
			opts.SSHPort = &n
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
	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", sub, "args", strings.Join(rem, " ")))
	}

	wd, _ := os.Getwd()
	updated, err := vm.UpdateHardware(paths, inst, opts, wd)
	if err != nil {
		return err
	}

	if opts.Name != nil && opts.SMP == nil && opts.RAM == nil && opts.DiskSize == nil && opts.ISO == nil && opts.SSHPort == nil && opts.Boot == nil {
		fmt.Fprintln(a.Out, i18n.T("cli.vm.renamed",
			"vmid", config.FormatVMID(updated.VMID),
			"name", updated.Profile,
		))
		return nil
	}
	fmt.Fprintln(a.Out, i18n.T("cli.vm.updated",
		"vmid", config.FormatVMID(updated.VMID),
		"name", updated.Profile,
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
	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) != 1 {
		return fmt.Errorf("usage: sudo lab rename <vmid | arch name> <new-name>")
	}

	updated, err := vm.SetName(paths, inst, rem[0])
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Out, i18n.T("cli.vm.renamed",
		"vmid", config.FormatVMID(updated.VMID),
		"name", updated.Profile,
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
	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "config", "args", strings.Join(rem, " ")))
	}
	formatted, err := config.FormatPVEConf(inst.VMConfig)
	if err != nil {
		return err
	}
	_, err = io.WriteString(a.Out, formatted)
	return err
}

func (a App) runStart(sub string, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintf(a.Out, `Usage:
  sudo lab start [--bind %s] [--host %s] [--port %s]   (start the background Web UI daemon)
  sudo lab start <vmid | arch profile> [--iso FILE] [--ram 4G] [--smp 4] [--foreground] (start a VM)

Web UI bind options (loopback-only 127.0.0.1 by default):
  --bind, --addr <host:port>   HTTP listen address (default: %s; env: %s)
  --host <host>                HTTP listen host override (default: %s)
  --port <port>                HTTP listen port override (default: %s)

Remote access:
  Use an SSH tunnel rather than exposing 0.0.0.0:
    ssh -L <port>:127.0.0.1:<port> <user>@<host>
    ssh -L %s:%s <user>@<host>
`, web.DefaultAddr, web.DefaultHost, web.DefaultPort, web.DefaultAddr, web.EnvBindAddr, web.DefaultHost, web.DefaultPort, web.DefaultPort, web.DefaultAddr)
		return nil
	}
	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	var (
		addr       string
		host       string
		port       string
		hasAddr    bool
		iso        string
		ram        string
		smp        int
		foreground bool
		pos        []string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--addr" || strings.HasPrefix(tok, "--addr="),
			tok == "--bind" || strings.HasPrefix(tok, "--bind="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			addr = val
			hasAddr = true
		case tok == "--host" || strings.HasPrefix(tok, "--host="):
			val, next, err := takeFlagVal(args, i, "--host")
			if err != nil {
				return err
			}
			i = next
			host = val
			hasAddr = true
		case tok == "--port" || strings.HasPrefix(tok, "--port="):
			val, next, err := takeFlagVal(args, i, "--port")
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n <= 0 || n > 65535 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--port", "val", val))
			}
			port = strconv.Itoa(n)
			hasAddr = true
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
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "start", "opt", tok))
		default:
			pos = append(pos, tok)
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}

	// No target arguments: start the built-in Web UI daemon.
	if len(pos) == 0 {
		if iso != "" || ram != "" || smp > 0 || foreground {
			return errors.New(i18n.T("cli.err.start_vm_flags_need_target"))
		}
		if !hasAddr {
			if envBind := strings.TrimSpace(a.getenv(web.EnvBindAddr)); envBind != "" {
				addr = envBind
			}
		}
		resolvedAddr, addrErr := web.ResolveListenAddr(addr, host, port)
		if addrErr != nil {
			return addrErr
		}
		return web.StartDaemon(paths, web.DaemonOptions{Addr: resolvedAddr}, a.Out)
	}
	if hasAddr {
		return errors.New(i18n.T("cli.err.addr_only_web"))
	}

	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 1 {
		return errors.New(i18n.T("cli.err.too_many_args", "cmd", "start", "args", strings.Join(rem, " ")))
	}
	if len(rem) == 1 && iso == "" {
		iso = rem[0]
	}

	wd, _ := os.Getwd()
	return vm.Start(paths, vm.StartOptions{
		Instance:    inst,
		ISOArg:      iso,
		CallerPWD:   wd,
		Foreground:  foreground,
		RAMOverride: ram,
		SMPOverride: smp,
	}, a.Out, a.Err)
}

func (a App) runStop(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.Out, "Usage:\n  sudo lab stop                                  (stop the Web UI daemon)\n  sudo lab stop <vmid | arch profile> [--force]  (stop a VM)")
		return nil
	}
	if err := a.requireRoot("stop", args...); err != nil {
		return err
	}

	var (
		force      bool
		all        bool
		hasTimeout bool
		timeout    = 5 * time.Second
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
			timeout = time.Duration(secs) * time.Second
			hasTimeout = true
		case strings.HasPrefix(tok, "-"):
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "stop", "opt", tok))
		default:
			pos = append(pos, tok)
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}

	if all || (len(pos) == 1 && pos[0] == "all") {
		instances, err := config.LoadAllVMs(paths)
		if err != nil {
			return err
		}
		for _, inst := range instances {
			if err := vm.Stop(paths, inst, vm.StopOptions{Force: force, Timeout: timeout}, a.Out); err != nil {
				return err
			}
		}
		return nil
	}

	// No target arguments: stop the built-in Web UI daemon (3s wait -> SIGKILL).
	if len(pos) == 0 {
		webTimeout := 3 * time.Second
		if hasTimeout {
			webTimeout = timeout
		}
		return web.StopDaemon(paths, webTimeout, a.Out)
	}

	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "stop", "args", strings.Join(rem, " ")))
	}
	return vm.Stop(paths, inst, vm.StopOptions{Force: force, Timeout: timeout}, a.Out)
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
	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "reboot", "args", strings.Join(rem, " ")))
	}
	return vm.Reboot(paths, inst, a.Out)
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
	inst, rem, err := config.ResolveTarget(paths, pos)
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
	if archCfg, lErr := config.LoadArch(paths, inst.Arch); lErr == nil {
		_, _, wasRunning = vm.GetRunningState(paths, inst, archCfg)
	}

	if ejectFlag {
		updated, ejErr := vm.EjectISO(paths, inst)
		if ejErr != nil {
			return ejErr
		}
		key := "cli.vm.iso_ejected"
		if wasRunning {
			key = "cli.vm.iso_ejected_live"
		}
		fmt.Fprintln(a.Out, i18n.T(key, "vmid", config.FormatVMID(updated.VMID)))
		return nil
	}

	wd, _ := os.Getwd()
	updated, setErr := vm.SetISO(paths, inst, isoFlag, wd)
	if setErr != nil {
		return setErr
	}
	key := "cli.vm.iso_mounted"
	if wasRunning {
		key = "cli.vm.iso_mounted_live"
	}
	fmt.Fprintln(a.Out, i18n.T(key, "vmid", config.FormatVMID(updated.VMID), "iso", updated.ISO))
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
	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 0 {
		return errors.New(i18n.T("cli.err.unexpected_args", "cmd", "destroy", "args", strings.Join(rem, " ")))
	}

	if !assumeYes {
		fmt.Fprint(a.Out, i18n.T("cli.destroy.confirm",
			"vmid", config.FormatVMID(inst.VMID),
			"arch", inst.Arch,
			"profile", inst.Profile,
		))
		if !setup.Confirm(a.In) {
			return errors.New(i18n.T("cli.err.canceled"))
		}
	}

	return vm.Destroy(paths, inst, a.Out)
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

Stops the Web UI daemon if running and removes /usr/local/bin/lab, shell completions, and /usr/lib/penguins-lab/,
preserving /var/lib/penguins-lab/ (VMs and configs) and /var/lib/vz/template/iso/.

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

func (a App) runWeb(args []string) error {
	var (
		addr    string
		host    string
		port    string
		hasFlag bool
	)
	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "-h" || tok == "--help":
			fmt.Fprintf(a.Out, `Usage: lab web [--bind %s] [--host %s] [--port %s]

Options:
  --bind, --addr <host:port>   HTTP listen address (default: %s; env: %s)
  --host <host>                HTTP listen host override (default: %s)
  --port <port>                HTTP listen port override (default: %s)

Remote access:
  The Web UI binds strictly to 127.0.0.1 by default. Use an SSH tunnel for remote access:
    ssh -L <port>:127.0.0.1:<port> <user>@<host>
    ssh -L %s:%s <user>@<host>
`, web.DefaultAddr, web.DefaultHost, web.DefaultPort, web.DefaultAddr, web.EnvBindAddr, web.DefaultHost, web.DefaultPort, web.DefaultPort, web.DefaultAddr)
			return nil
		case tok == "--addr" || strings.HasPrefix(tok, "--addr="),
			tok == "--bind" || strings.HasPrefix(tok, "--bind="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			addr = val
			hasFlag = true
		case tok == "--host" || strings.HasPrefix(tok, "--host="):
			val, next, err := takeFlagVal(args, i, "--host")
			if err != nil {
				return err
			}
			i = next
			host = val
			hasFlag = true
		case tok == "--port" || strings.HasPrefix(tok, "--port="):
			val, next, err := takeFlagVal(args, i, "--port")
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n <= 0 || n > 65535 {
				return errors.New(i18n.T("cli.err.invalid_flag_value", "flag", "--port", "val", val))
			}
			port = strconv.Itoa(n)
			hasFlag = true
		default:
			return errors.New(i18n.T("cli.err.unknown_option", "cmd", "web", "opt", tok))
		}
	}

	if !hasFlag {
		if envBind := strings.TrimSpace(a.getenv(web.EnvBindAddr)); envBind != "" {
			addr = envBind
		}
	}
	resolvedAddr, err := web.ResolveListenAddr(addr, host, port)
	if err != nil {
		return err
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	return web.ListenAndServe(paths, web.Options{Addr: resolvedAddr}, a.Out)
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
