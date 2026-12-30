package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/daemon"
)

// AppVersion identifies the build version of `labdaemon`.
var AppVersion = "devel"

func main() {
	var (
		addr       string
		socketPath string
		homeDir    string
		proxyGroup string
		showVer    bool
	)

	flag.StringVar(&addr, "addr", daemon.DefaultAddr, "Local loopback HTTP listen address")
	flag.StringVar(&socketPath, "socket", "", "Local Unix domain socket path (default: <data_dir>/run/labdaemon.sock)")
	flag.StringVar(&homeDir, "home", "", "Override Penguins Lab data directory")
	flag.StringVar(&proxyGroup, "proxy-group", "www-data", "System group granted read access to TLS/CSRF/task files")
	flag.BoolVar(&showVer, "version", false, "Print version and exit")
	flag.BoolVar(&showVer, "v", false, "Print version and exit")
	flag.Parse()

	if showVer {
		fmt.Printf("penguins-lab (labdaemon) %s\n", AppVersion)
		return
	}

	paths, err := config.ResolvePaths(homeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "labdaemon error: %v\n", err)
		os.Exit(1)
	}

	requireRoot := homeDir == "" && os.Getenv(config.EnvLabHome) == ""
	if err := daemon.ListenAndServe(paths, daemon.Options{
		Addr:        addr,
		SocketPath:  socketPath,
		RequireRoot: requireRoot,
		AppVersion:  AppVersion,
		ProxyGroup:  proxyGroup,
	}, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "labdaemon error: %v\n", err)
		os.Exit(1)
	}
}
