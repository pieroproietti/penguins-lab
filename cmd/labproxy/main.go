package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/daemon"
	"github.com/pieroproietti/penguins-lab/internal/proxy"
)

// AppVersion identifies the build version of `labproxy`.
var AppVersion = "devel"

func main() {
	var (
		bindAddr   string
		host       string
		port       string
		daemonAddr string
		homeDir    string
		proxyUser  string
		dropPrivs  bool
		showVer    bool
	)

	flag.StringVar(&bindAddr, "bind", "", "HTTPS listen address (default: "+proxy.DefaultAddr+")")
	flag.StringVar(&bindAddr, "addr", "", "Alias for --bind")
	flag.StringVar(&host, "host", "", "HTTPS listen host override (default: "+proxy.DefaultHost+")")
	flag.StringVar(&port, "port", "", "HTTPS listen port override (default: "+proxy.DefaultPort+")")
	flag.StringVar(&daemonAddr, "daemon-addr", daemon.DefaultAddr, "Local labdaemon HTTP address")
	flag.StringVar(&homeDir, "home", "", "Override Penguins Lab data directory")
	flag.StringVar(&proxyUser, "user", "www-data", "Unprivileged user when --drop-privileges is active")
	flag.BoolVar(&dropPrivs, "drop-privileges", false, "Drop root privileges to --user after binding TLS socket")
	flag.BoolVar(&showVer, "version", false, "Print version and exit")
	flag.BoolVar(&showVer, "v", false, "Print version and exit")
	flag.Parse()

	if showVer {
		fmt.Printf("penguins-lab (labproxy) %s\n", AppVersion)
		return
	}

	paths, err := config.ResolvePaths(homeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "labproxy error: %v\n", err)
		os.Exit(1)
	}

	if err := proxy.ListenAndServe(paths, proxy.Options{
		Addr:           bindAddr,
		Host:           host,
		Port:           port,
		DaemonAddr:     daemonAddr,
		ProxyUser:      proxyUser,
		DropPrivileges: dropPrivs,
	}, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "labproxy error: %v\n", err)
		os.Exit(1)
	}
}
