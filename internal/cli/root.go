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
		Long: `Penguins Lab — Gestore multi-architettura QEMU + UEFI EDK2 (senza privilegi di root).

Permette di scaricare ed estrarre runtime QEMU isolati da pacchetti Debian (.deb),
gestire dischi qcow2 e NVRAM dedicate per profilo (furnace, test) ed eseguire più
architetture in contemporanea in foreground o in background (-d/--daemon) con QMP.`,
		Example: `  ./lab bootstrap riscv64
  ./lab start riscv64 test iso/egg-debian-riscv64.iso
  ./lab start riscv64 furnace -d
  ./lab logs riscv64 -f
  ./lab connect riscv64
  ./lab connect riscv64 remmina
  ./lab stop riscv64
  ./lab reset riscv64 test`,
	}

	rootCmd.AddCommand(
		newBootstrapCmd(),
		newStatusCmd(),
		newInitCmd(),
		newStartCmd(),
		newConnectCmd(),
		newLogsCmd(),
		newStopCmd(),
		newResetCmd(),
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
