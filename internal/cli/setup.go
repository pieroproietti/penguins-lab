package cli

import (
	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/setup"
)

func newSetupCmd() *cobra.Command {
	var (
		checkFlag bool
		yesFlag   bool
		noGUIFlag bool
	)

	cmd := &cobra.Command{
		Use:     "setup [arch...|all]",
		Aliases: []string{"deps"},
		Short:   "Verifica su Debian pacchetti QEMU/UEFI e permessi /dev/kvm, installando ciò che manca",
		Long: `Verifica su un'installazione Debian standard la presenza dei pacchetti necessari
(qemu-system-x86, ovmf, qemu-utils, qemu-system-misc, qemu-system-riscv, qemu-system-arm,
qemu-system-modules-spice, openssh-client, virt-viewer, ecc.) e controlla l'accesso a /dev/kvm
(gruppo 'kvm'), proponendo o eseguendo l'installazione tramite apt-get solo per i pacchetti mancanti.

Se non vengono specificate architetture, controlla i prerequisiti per tutte le architetture configurate.`,
		Example: `  ./lab setup
  ./lab setup --check
  ./lab setup amd64
  ./lab deps -y`,
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			comps := completeArchs(toComplete)
			if len(args) == 0 {
				comps = append(comps, "all\tTutte le architetture configurate")
			}
			return comps, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}
			opts := setup.Options{
				Archs:     args,
				CheckOnly: checkFlag,
				AssumeYes: yesFlag,
				NoGUI:     noGUIFlag,
			}
			return setup.Run(paths, opts, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}

	cmd.Flags().BoolVar(&checkFlag, "check", false, "Mostra solo lo stato dei pacchetti e di /dev/kvm senza eseguire installazioni")
	cmd.Flags().BoolVarP(&yesFlag, "yes", "y", false, "Installa automaticamente i pacchetti mancanti via apt-get senza chiedere conferma")
	cmd.Flags().BoolVar(&noGUIFlag, "no-gui", false, "Omette i pacchetti client grafici (virt-viewer) su host server headless")

	return cmd
}
