package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func newConnectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "connect <arch> [profilo] [ssh|remmina|viewer|tunnel] [utente|host]",
		Short: "Connette via ssh (default), remmina, viewer o tunnel VNC",
		Args:  cobra.RangeArgs(1, 4),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			return completeConnectArgs(args, toComplete), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}
			return vm.Connect(paths, args[0], args[1:], cmd.OutOrStdout())
		},
	}
}

func newLogsCmd() *cobra.Command {
	var (
		followFlag bool
		linesFlag  int
	)

	cmd := &cobra.Command{
		Use:   "logs <arch>",
		Short: "Mostra o segue il log seriale di una VM avviata in background",
		Args:  cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			running := completeRunningArchs(toComplete)
			if len(running) > 0 {
				return running, cobra.ShellCompDirectiveNoFileComp
			}
			return completeArchs(toComplete), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}
			return vm.TailLogs(paths, args[0], linesFlag, followFlag, cmd.OutOrStdout())
		},
	}

	cmd.Flags().BoolVarP(&followFlag, "follow", "f", false, "Rimane in ascolto di nuove righe (come tail -f)")
	cmd.Flags().IntVarP(&linesFlag, "lines", "n", 50, "Numero di righe finali da mostrare (0 = tutto il file)")
	return cmd
}

func newStopCmd() *cobra.Command {
	var (
		allFlag     bool
		forceFlag   bool
		timeoutSecs int
	)

	cmd := &cobra.Command{
		Use:   "stop <arch|all>",
		Short: "Arresta in modo pulito la VM attiva (QMP -> SIGTERM -> SIGKILL)",
		Args: func(cmd *cobra.Command, args []string) error {
			if allFlag {
				return nil
			}
			if len(args) != 1 {
				return fmt.Errorf("specifica un'architettura oppure '--all' (uso: ./lab stop <arch|--all>)")
			}
			return nil
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 || allFlag {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			running := completeRunningArchs(toComplete)
			if len(running) > 0 {
				if len(running) > 1 {
					running = append(running, "all\tFerma tutte le VM attive")
				}
				return running, cobra.ShellCompDirectiveNoFileComp
			}
			comps := completeArchs(toComplete)
			comps = append(comps, "all\tTutte le architetture")
			return comps, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}

			opts := vm.StopOptions{
				Force:   forceFlag,
				Timeout: time.Duration(timeoutSecs) * time.Second,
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
					if err := vm.StopOne(paths, a, opts, cmd.OutOrStdout()); err != nil {
						return err
					}
				}
				return nil
			}

			return vm.StopOne(paths, target, opts, cmd.OutOrStdout())
		},
	}

	cmd.Flags().BoolVar(&allFlag, "all", false, "Arresta tutte le architetture attive")
	cmd.Flags().BoolVarP(&forceFlag, "force", "f", false, "Salta l'attesa ACPI QMP e invia subito SIGTERM")
	cmd.Flags().IntVar(&timeoutSecs, "timeout", 5, "Secondi di attesa per ciascuna fase di arresto")
	return cmd
}

func newResetCmd() *cobra.Command {
	var forceFlag bool

	cmd := &cobra.Command{
		Use:   "reset <arch> [profilo]",
		Short: "Elimina disco e NVRAM della VM (default profilo: test)",
		Args:  cobra.RangeArgs(1, 2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			switch len(args) {
			case 0:
				return completeArchs(toComplete), cobra.ShellCompDirectiveNoFileComp
			case 1:
				return completeProfiles(toComplete), cobra.ShellCompDirectiveNoFileComp
			default:
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}
			profile := "test"
			if len(args) >= 2 {
				profile = args[1]
			}
			return vm.Reset(paths, args[0], profile, forceFlag, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}

	cmd.Flags().BoolVarP(&forceFlag, "force", "f", false, "Elimina senza chiedere conferma anche i profili protetti (es. furnace)")
	return cmd
}
