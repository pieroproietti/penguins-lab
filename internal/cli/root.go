package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

// NewRootCmd costruisce l'albero dei comandi Cobra di Penguins Lab.
func NewRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "lab",
		Short:         "Penguins Lab — Gestore multi-architettura QEMU (senza privilegi di root)",
		SilenceUsage:  true,
		SilenceErrors: true,
		Long: `Penguins Lab — Gestore multi-architettura QEMU + UEFI EDK2 (Debian standard e Proxmox).

Su Debian standard puoi verificare e installare i pacchetti di sistema e KVM con './lab setup' (o './lab deps');
su Proxmox (o senza privilegi di root) puoi scaricare ed estrarre runtime QEMU isolati con './lab bootstrap'.
Gestisce dischi qcow2 e NVRAM dedicate per profilo (furnace, test) ed esegue più architetture
in contemporanea (amd64, arm64, loong64, riscv64) in foreground o in background (-d/--daemon) con QMP.`,
		Example: `  ./lab setup
  ./lab init amd64 furnace
  ./lab start 10 -d
  ./lab start amd64 test iso/egg-debian-amd64.iso
  ./lab status
  ./lab ssh 10
  ./lab connect 10 viewer
  ./lab stop 10
  ./lab destroy 11
  ./lab web`,
	}

	rootCmd.AddCommand(
		newSetupCmd(),
		newBootstrapCmd(),
		newStatusCmd(),
		newInitCmd(),
		newStartCmd(),
		newConnectCmd(),
		newLogsCmd(),
		newStopCmd(),
		newResetCmd(),
		newWebCmd(),
		newCompletionCmd(rootCmd),
	)

	return rootCmd
}

// Execute avvia la CLI principale.
func Execute() error {
	return NewRootCmd().Execute()
}

func resolvePaths() (config.Paths, error) {
	labDir, err := config.FindLabDir()
	if err != nil {
		return config.Paths{}, err
	}
	return config.NewPaths(labDir), nil
}

func callerPWD() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}
