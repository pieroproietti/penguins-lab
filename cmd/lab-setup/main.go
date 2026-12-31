package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pieroproietti/penguins-lab/internal/completion"
	"github.com/pieroproietti/penguins-lab/internal/install"
)

// AppVersion identifies the lab-setup build version (overridable via -ldflags "-X main.AppVersion=...").
var AppVersion = "devel"

//go:embed all:payload
var embeddedPayload embed.FS

type setupEnv struct {
	progName       string
	payloadFS      fs.FS
	geteuid        func() int
	getenv         func(string) string
	lookupUser     func(string) (*user.User, error)
	lookupUID      func(string) (*user.User, error)
	lookupGroup    func(string) (*user.Group, error)
	chown          func(string, int, int) error
	runInteractive func(in io.Reader, out, errOut io.Writer, bin string, args ...string) error
	stdin          io.Reader
	rootDir        string
	defaultPrefix  string
	fallbackPrefix string
	goos           string
	goarch         string
	hostGoarch     string
}

func defaultSetupEnv(argv0 string) setupEnv {
	prog := filepath.Base(strings.TrimSpace(argv0))
	if prog == "" || prog == "." || prog == "/" {
		prog = "lab-setup-" + runtime.GOARCH
	}
	return setupEnv{
		progName:    prog,
		payloadFS:   embeddedPayload,
		geteuid:     os.Geteuid,
		getenv:      os.Getenv,
		lookupUser:  user.Lookup,
		lookupUID:   user.LookupId,
		lookupGroup: user.LookupGroup,
		chown:       os.Chown,
		runInteractive: func(in io.Reader, out, errOut io.Writer, bin string, args ...string) error {
			cmd := exec.Command(bin, args...)
			cmd.Stdin = in
			cmd.Stdout = out
			cmd.Stderr = errOut
			return cmd.Run()
		},
		stdin:          os.Stdin,
		rootDir:        "/",
		defaultPrefix:  install.DefaultInstallPrefix,
		fallbackPrefix: install.FallbackInstallPrefix,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		hostGoarch:     runtime.GOARCH,
	}
}

func main() {
	argv0 := ""
	if len(os.Args) > 0 {
		argv0 = os.Args[0]
	}
	os.Exit(dispatch(os.Args[1:], defaultSetupEnv(argv0), os.Stdout, os.Stderr))
}

func dispatch(args []string, env setupEnv, out io.Writer, errOut io.Writer) int {
	origArgs := append([]string(nil), args...)
	modeSubcmd := ""

	if len(args) > 0 {
		switch args[0] {
		case "version", "-v", "--version":
			printVersion(out, env)
			return 0
		case "help", "-h", "--help":
			printUsage(out, env)
			return 0
		case "completion":
			if err := completion.Run(env.progName, completion.TargetLabSetup, args[1:], env.geteuid, out, errOut); err != nil {
				fmt.Fprintf(errOut, "Error: %v\n", err)
				if strings.Contains(err.Error(), "root privileges") {
					return 1
				}
				return 2
			}
			return 0
		case "uninstall":
			modeSubcmd = "uninstall"
			args = args[1:]
		case "install":
			modeSubcmd = "install"
			args = args[1:]
		}
	}

	fsFlags := flag.NewFlagSet(env.progName, flag.ContinueOnError)
	fsFlags.SetOutput(errOut)

	prefix := fsFlags.String("prefix", env.defaultPrefix, "Destination directory for lab, labdaemon, and labproxy (default: /usr/local/bin)")
	usrBin := fsFlags.Bool("usr-bin", false, "Force installation directly into /usr/bin")
	rootFlag := fsFlags.String("root", env.rootDir, "Target root filesystem (default: /)")
	var assumeYes bool
	fsFlags.BoolVar(&assumeYes, "y", false, "Automatically confirm without interactive prompt [y/N]")
	fsFlags.BoolVar(&assumeYes, "yes", false, "Alias for -y")
	noPrereq := fsFlags.Bool("no-prerequisites", false, "Skip host prerequisite check/installation (lab setup)")
	uninstallFlag := fsFlags.Bool("uninstall", false, "Uninstall binaries, systemd units, completions, and /usr/lib/penguins-lab/, keeping VMs and data")
	purgeFlag := fsFlags.Bool("purge", false, "Uninstall and also remove /var/lib/penguins-lab/ and ~/.local/share/penguins-lab/ (keeps /var/lib/vz/template/iso/)")
	showVer := fsFlags.Bool("version", false, "Show version and embedded architecture")

	fsFlags.Usage = func() {
		printUsage(out, env)
	}

	if err := fsFlags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *showVer {
		printVersion(out, env)
		return 0
	}

	if fsFlags.NArg() > 0 {
		// Allow `uninstall` or `install` after global flags as well (e.g. `--yes uninstall --purge`)
		tok := fsFlags.Arg(0)
		if modeSubcmd == "" && (tok == "uninstall" || tok == "install") {
			modeSubcmd = tok
			if err := fsFlags.Parse(fsFlags.Args()[1:]); err != nil {
				if errors.Is(err, flag.ErrHelp) {
					return 0
				}
				return 2
			}
		}
		if fsFlags.NArg() > 0 {
			fmt.Fprintf(errOut, "Unsupported argument: %q\n\n", fsFlags.Arg(0))
			printUsage(errOut, env)
			return 2
		}
	}

	isUninstall := modeSubcmd == "uninstall" || *uninstallFlag || *purgeFlag
	if modeSubcmd == "install" && (*uninstallFlag || *purgeFlag) {
		fmt.Fprintln(errOut, "Error: cannot combine subcommand 'install' with --uninstall or --purge.")
		return 2
	}

	prefixExplicit := false
	rootExplicit := false
	fsFlags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "prefix":
			prefixExplicit = true
		case "root":
			rootExplicit = true
		}
	})

	cleanRoot := strings.TrimSpace(*rootFlag)
	if cleanRoot == "" {
		cleanRoot = "/"
	}
	cleanRoot = filepath.Clean(cleanRoot)

	defPrefix := env.defaultPrefix
	fbPrefix := env.fallbackPrefix
	if rootExplicit && cleanRoot != "/" {
		defPrefix = filepath.Join(cleanRoot, strings.TrimPrefix(install.DefaultInstallPrefix, "/"))
		fbPrefix = filepath.Join(cleanRoot, strings.TrimPrefix(install.FallbackInstallPrefix, "/"))
	}

	rawPrefix := *prefix
	if !prefixExplicit {
		rawPrefix = defPrefix
	}

	targetPrefix, resolvedExplicit, err := install.ResolvePrefixFlag(rawPrefix, prefixExplicit, *usrBin, fbPrefix)
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v.\n", err)
		return 2
	}

	if cleanRoot == "/" && env.geteuid() != 0 {
		prog := env.progName
		if prog == "" {
			prog = "lab-setup-" + env.goarch
		}
		suggested := "sudo ./" + prog
		if len(origArgs) > 0 {
			suggested += " " + strings.Join(origArgs, " ")
		}
		fmt.Fprintf(errOut, "Error: insufficient permissions (root required, euid=%d).\nRun the command with:\n  %s\n", env.geteuid(), suggested)
		return 1
	}

	if isUninstall {
		err := install.Uninstall(install.UninstallOptions{
			TargetPrefix:   targetPrefix,
			PrefixExplicit: resolvedExplicit,
			FallbackPrefix: fbPrefix,
			RootDir:        cleanRoot,
			Purge:          *purgeFlag,
			AssumeYes:      assumeYes,
			Getenv:         env.getenv,
			LookupUser:     env.lookupUser,
		}, env.stdin, out)
		if err != nil {
			fmt.Fprintf(errOut, "Uninstallation error: %v\n", err)
			return 1
		}
		return 0
	}

	err = install.Install(install.InstallOptions{
		PayloadFS:       env.payloadFS,
		TargetPrefix:    targetPrefix,
		PrefixExplicit:  resolvedExplicit,
		FallbackPrefix:  fbPrefix,
		RootDir:         cleanRoot,
		AppVersion:      AppVersion,
		GOOS:            env.goos,
		GOARCH:          env.goarch,
		HostGOARCH:      env.hostGoarch,
		AssumeYes:       assumeYes,
		NoPrerequisites: *noPrereq,
		Stdin:           env.stdin,
		Geteuid:         env.geteuid,
		Getenv:          env.getenv,
		LookupUser:      env.lookupUser,
		LookupUID:       env.lookupUID,
		LookupGroup:     env.lookupGroup,
		Chown:           env.chown,
		RunInteractive:  env.runInteractive,
	}, out, errOut)
	if err != nil {
		fmt.Fprintf(errOut, "Installation error: %v\n", err)
		return 1
	}
	return 0
}

func printVersion(out io.Writer, env setupEnv) {
	payloadStatus := "complete"
	if summary, err := install.ValidatePayload(env.payloadFS); err != nil {
		payloadStatus = "development stub (no embedded payload)"
	} else if summary.HasEmbeddedRuntime {
		payloadStatus = "complete + runtime"
	}
	prog := env.progName
	if prog == "" {
		prog = "lab-setup-" + env.goarch
	}
	fmt.Fprintf(out, "penguins-lab setup (%s) %s (%s/%s) [payload: %s]\n",
		prog, AppVersion, env.goos, env.goarch, payloadStatus)
}

func printUsage(out io.Writer, env setupEnv) {
	prog := env.progName
	if prog == "" {
		prog = "lab-setup-" + runtime.GOARCH
	}
	goos := env.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := env.goarch
	if goarch == "" {
		goarch = runtime.GOARCH
	}

	fmt.Fprintf(out, "penguins-lab setup (%s) %s (%s/%s)\n", prog, AppVersion, goos, goarch)
	fmt.Fprintln(out, "Self-contained static installer for lab, labdaemon, labproxy, systemd units, arch profiles, and FHS directories.")
	fmt.Fprintln(out, "\nUsage:")
	fmt.Fprintf(out, "  sudo ./%s [options]\n", prog)
	fmt.Fprintf(out, "  sudo ./%s uninstall [--purge] [-y|--yes]\n", prog)
	fmt.Fprintf(out, "  ./%s completion [bash|zsh|fish]\n", prog)
	fmt.Fprintln(out, "\nOptions:")
	fmt.Fprintln(out, "  --prefix <dir>       Destination directory for lab, labdaemon, and labproxy (default: /usr/local/bin)")
	fmt.Fprintln(out, "  --usr-bin            Force installation into /usr/bin")
	fmt.Fprintln(out, "  --root <dir>         Target root filesystem (default: /)")
	fmt.Fprintln(out, "  -y, --yes            Automatically confirm without interactive prompt [y/N]")
	fmt.Fprintln(out, "  --no-prerequisites   Skip host package check/installation (lab setup)")
	fmt.Fprintln(out, "  --uninstall          Equivalent to 'uninstall' (removes binaries, systemd units, and /usr/lib/penguins-lab/)")
	fmt.Fprintln(out, "  --purge              Also remove /var/lib/penguins-lab/ and ~/.local/share/penguins-lab/ (never /var/lib/vz/template/iso/)")
	fmt.Fprintln(out, "  -v, --version        Show version and embedded architecture")
	fmt.Fprintln(out, "  -h, --help           Show this help message")
	fmt.Fprintln(out, "\nExamples:")
	fmt.Fprintf(out, "  sudo ./%s\n", prog)
	fmt.Fprintf(out, "  sudo ./%s -y\n", prog)
	fmt.Fprintf(out, "  sudo ./%s --no-prerequisites\n", prog)
	fmt.Fprintf(out, "  sudo ./%s uninstall\n", prog)
	fmt.Fprintf(out, "  sudo ./%s uninstall --purge\n", prog)
	fmt.Fprintf(out, "  sudo ./%s uninstall --purge --yes\n", prog)
}
