package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/bootstrap"
	"github.com/pieroproietti/penguins-lab/internal/config"
)

func newBootstrapCmd() *cobra.Command {
	var allFlag bool

	cmd := &cobra.Command{
		Use:   "bootstrap <arch|all>",
		Short: "Scarica ed estrae runtime QEMU e firmware UEFI da pacchetti .deb",
		Args: func(cmd *cobra.Command, args []string) error {
			if allFlag {
				return nil
			}
			if len(args) != 1 {
				return fmt.Errorf("specifica un'architettura oppure 'all' (uso: ./lab bootstrap <arch|all>)")
			}
			return nil
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 || allFlag {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			comps := completeArchs(toComplete)
			comps = append(comps, "all\tTutte le architetture configurate")
			return comps, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}

			target := ""
			if len(args) > 0 {
				target = args[0]
			}
			if allFlag || target == "all" || target == "--all" {
				archs, err := config.ListArchs(paths)
				if err != nil {
					return err
				}
				for _, a := range archs {
					if err := bootstrap.Arch(paths, a, cmd.OutOrStdout()); err != nil {
						return err
					}
				}
				return nil
			}

			return bootstrap.Arch(paths, target, cmd.OutOrStdout())
		},
	}

	cmd.Flags().BoolVar(&allFlag, "all", false, "Esegue il bootstrap di tutte le architetture configurate")
	return cmd
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "status",
		Short:             "Mostra stato runtime, porte, dischi e VM attive",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}
			return printStatusTable(paths, cmd.OutOrStdout())
		},
	}
}
