package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/completion"
	"github.com/pieroproietti/penguins-lab/internal/config"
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
	return fmt.Errorf("'%s' requires root privileges. Run: %s", cmd, suggested)
}

// Run dispatches the requested CLI subcommand while applying global options (e.g. --home).
func (a App) Run(args []string) error {
	home, restArgs, err := extractGlobalFlags(args)
	if err != nil {
		return err
	}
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
	case "start", "up":
		return a.runStart(sub, rest)
	case "stop":
		return a.runStop(rest)
	case "reboot":
		return a.runReboot(rest)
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
		return fmt.Errorf("unknown command %q (run 'lab help' for available commands)", sub)
	}
}

func (a App) printUsage() {
	fmt.Fprintf(a.Out, `Penguins Lab (%s) — Proxmox VE-style multi-architecture QEMU/KVM orchestrator

Usage:
  lab <command> [arguments] [options]
  sudo lab <command> [arguments] [options]

VM Management (<vmid> 01–99 or <arch> <profile>):
  create <arch> <profile> [--vmid N]     Create a new VM (<vmid>.conf + qcow2)        [sudo]
  start <vmid> [--iso FILE]              Start a VM (alias: up)                       [sudo]
  stop <vmid> [--force]                  Stop a VM (ACPI QMP -> SIGTERM)              [sudo]
  reboot <vmid>                          Warm-reboot a running VM via QMP             [sudo]
  destroy <vmid> [--yes]                 Permanently delete VM, disk, and config      [sudo]
  connect <vmid>                         Open the graphical SPICE viewer (.vv)
  connect ssh <vmid> [user]              Open an SSH session to the VM (alias: ssh)
  list                                   List all VMs and their status (alias: status)

Web Daemon (http://%s):
  start [--addr %s]          Start the Web UI daemon in the background    [sudo]
  stop                                   Stop the background Web UI daemon            [sudo]
  web [--addr %s]            Run the Web UI server in the foreground

System:
  setup [arch...|host|all] [--check]     Prepare QEMU/UEFI packages or PVE runtime    [sudo]
  uninstall [--purge] [--yes]            Uninstall lab and system assets              [sudo]
  completion [bash|zsh|fish]             Generate shell autocompletion scripts
  version                                Show penguins-lab version
  help                                   Show this help message

Global options:
  --home <path> / PENGUINS_LAB_HOME      Override data directory (e.g. for isolated tests)
  PENGUINS_LAB_ISO_DIR                   Override ISO images directory

Standard FHS paths:
  /usr/local/bin/lab                     CLI binary and built-in Web UI server
  /usr/lib/penguins-lab/                 Architecture profiles (archs/) and isolated runtime (runtime/)
  /var/lib/penguins-lab/                 VM configs (qemu-server/<vmid>.conf), disks (vms/<vmid>/), and state (run/)
  /var/lib/vz/template/iso/              ISO storage shared with Proxmox VE / penguins-eggs
`, AppVersion, web.DefaultAddr, web.DefaultAddr, web.DefaultAddr)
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
		return fmt.Errorf("unsupported argument for 'list': %s", tok)
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	rows, err := vm.List(paths, vm.ListOptions{})
	if err != nil {
		return err
	}

	fmt.Fprintf(a.Out, "%-5s %-9s %-14s %-9s %-6s %-6s %-6s\n",
		"VMID", "ARCH", "PROFILE", "STATUS", "ACCEL", "SSH", "SPICE")
	for _, r := range rows {
		fmt.Fprintf(a.Out, "%-5s %-9s %-14s %-9s %-6s %-6d %-6d\n",
			r.VMIDFormatted, r.Arch, r.Profile, r.Status, r.Accel, r.SSHPort, r.SpicePort)
	}
	return nil
}

func (a App) runCreate(sub string, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.Out, "Usage: sudo lab create <arch> <profile> [--vmid N] [--size 32G] [--ram 4G] [--smp 4] [--iso FILE]")
		return nil
	}
	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	var (
		vmid     int
		diskSize string
		ram      string
		smp      int
		iso      string
		pos      []string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--vmid" || strings.HasPrefix(tok, "--vmid="):
			val, next, err := takeFlagVal(args, i, "--vmid")
			if err != nil {
				return err
			}
			i = next
			n, convErr := strconv.Atoi(val)
			if convErr != nil {
				return fmt.Errorf("invalid --vmid %q", val)
			}
			vmid = n
		case tok == "--size" || tok == "-s" || strings.HasPrefix(tok, "--size="):
			val, next, err := takeFlagVal(args, i, tokFlagName(tok))
			if err != nil {
				return err
			}
			i = next
			diskSize = val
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
				return fmt.Errorf("invalid --smp %q", val)
			}
			smp = n
		case tok == "--iso" || strings.HasPrefix(tok, "--iso="):
			val, next, err := takeFlagVal(args, i, "--iso")
			if err != nil {
				return err
			}
			i = next
			iso = val
		case strings.HasPrefix(tok, "-"):
			return fmt.Errorf("unknown option for 'create': %s", tok)
		default:
			pos = append(pos, tok)
		}
	}

	if len(pos) != 2 {
		return fmt.Errorf("usage: sudo lab create <arch> <profile> [--vmid N]")
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	wd, _ := os.Getwd()
	_, err = vm.Create(paths, vm.CreateOptions{
		Arch:      pos[0],
		Profile:   pos[1],
		VMID:      vmid,
		DiskSize:  diskSize,
		RAM:       ram,
		SMP:       smp,
		ISO:       iso,
		CallerPWD: wd,
	}, a.Out)
	return err
}

func (a App) runStart(sub string, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintf(a.Out, "Usage:\n  sudo lab start [--addr %s]                                   (start the background Web UI daemon)\n  sudo lab start <vmid | arch profile> [--iso FILE] [--ram 4G] [--smp 4] [--foreground] (start a VM)\n", web.DefaultAddr)
		return nil
	}
	if err := a.requireRoot(sub, args...); err != nil {
		return err
	}

	var (
		addr       string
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
		case tok == "--addr" || strings.HasPrefix(tok, "--addr="):
			val, next, err := takeFlagVal(args, i, "--addr")
			if err != nil {
				return err
			}
			i = next
			addr = val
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
				return fmt.Errorf("invalid --smp %q", val)
			}
			smp = n
		case strings.HasPrefix(tok, "-"):
			return fmt.Errorf("unknown option for 'start': %s", tok)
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
			return fmt.Errorf("specify a VM target (<vmid> or <arch> <profile>) for --iso/--ram/--smp/--foreground")
		}
		return web.StartDaemon(paths, web.DaemonOptions{Addr: addr}, a.Out)
	}
	if hasAddr {
		return fmt.Errorf("--addr is only supported for the Web UI daemon ('sudo lab start [--addr ...]')")
	}

	inst, rem, err := config.ResolveTarget(paths, pos)
	if err != nil {
		return err
	}
	if len(rem) > 1 {
		return fmt.Errorf("too many arguments for 'start': %s", strings.Join(rem, " "))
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
				return fmt.Errorf("invalid --timeout %q", val)
			}
			timeout = time.Duration(secs) * time.Second
			hasTimeout = true
		case strings.HasPrefix(tok, "-"):
			return fmt.Errorf("unknown option for 'stop': %s", tok)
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
		return fmt.Errorf("unexpected arguments for 'stop': %s", strings.Join(rem, " "))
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
			return fmt.Errorf("unknown option for 'reboot': %s", tok)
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
		return fmt.Errorf("unexpected arguments for 'reboot': %s", strings.Join(rem, " "))
	}
	return vm.Reboot(paths, inst, a.Out)
}

func (a App) runConnect(args []string, forceSSH bool) error {
	var pos []string
	for _, tok := range args {
		if tok == "-h" || tok == "--help" {
			fmt.Fprintln(a.Out, "Usage:\n  lab connect <vmid | arch profile>            (SPICE .vv viewer)\n  lab connect ssh <vmid | arch profile> [user] (SSH)")
			return nil
		}
		if strings.HasPrefix(tok, "-") {
			return fmt.Errorf("unknown option for 'connect': %s", tok)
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
		return fmt.Errorf("unexpected arguments for 'connect': %s", strings.Join(rem, " "))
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
				return fmt.Errorf("unknown option for 'destroy': %s", tok)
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
		return fmt.Errorf("unexpected arguments for 'destroy': %s", strings.Join(rem, " "))
	}

	if !assumeYes {
		fmt.Fprintf(a.Out, "Permanently delete VM %s (%s/%s)? [y/N] ",
			config.FormatVMID(inst.VMID), inst.Arch, inst.Profile)
		if !setup.Confirm(a.In) {
			return fmt.Errorf("operation canceled")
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
				return fmt.Errorf("unknown option for 'setup': %s", tok)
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
	addr := web.DefaultAddr
	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "-h" || tok == "--help":
			fmt.Fprintf(a.Out, "Usage: lab web [--addr %s]\n", web.DefaultAddr)
			return nil
		case tok == "--addr" || strings.HasPrefix(tok, "--addr="):
			val, next, err := takeFlagVal(args, i, "--addr")
			if err != nil {
				return err
			}
			i = next
			addr = val
		default:
			return fmt.Errorf("unknown option for 'web': %s", tok)
		}
	}

	paths, err := a.PathsFinder()
	if err != nil {
		return err
	}
	return web.ListenAndServe(paths, web.Options{Addr: addr}, a.Out)
}

func (a App) runCompletion(args []string) error {
	return completion.Run("lab", completion.TargetLab, args, a.geteuid, a.Out, a.Err)
}

func extractGlobalFlags(args []string) (home string, rest []string, err error) {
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
				return "", nil, flagErr
			}
			if val == "" {
				return "", nil, fmt.Errorf("missing value for --home")
			}
			home = val
			i = next
			continue
		}
		rest = append(rest, tok)
	}
	return home, rest, nil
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
			return "", idx, fmt.Errorf("missing value for %s", flagName)
		}
		return val, idx, nil
	}
	if idx+1 >= len(args) {
		return "", idx, fmt.Errorf("missing value for %s", flagName)
	}
	return strings.TrimSpace(args[idx+1]), idx + 1, nil
}
