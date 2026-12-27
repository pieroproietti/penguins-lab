package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func printStatusTable(paths config.Paths, out io.Writer) error {
	rows, err := vm.CollectStatus(paths)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "%-13s %-10s %-6s %-6s %-26s %s\n", "ARCH", "RUNTIME", "SSH", "SPICE", "STATO", "PROFILI / DISCHI")
	fmt.Fprintf(out, "%-13s %-10s %-6s %-6s %-26s %s\n", "-------------", "----------", "------", "------", "--------------------------", "------------------------")

	for _, r := range rows {
		rtState := "mancante"
		if r.RuntimeReady {
			if r.RuntimeSource == "system" {
				rtState = "sistema"
			} else {
				rtState = "pronto"
			}
		}

		runState := "ferma"
		if r.Running {
			prof := r.ActiveProf
			if prof == "" {
				prof = "?"
			}
			bgTag := ""
			if r.Daemon {
				bgTag = ",bg"
			}
			runState = fmt.Sprintf("ATTIVA (%s:%d%s)", prof, r.PID, bgTag)
		}

		disks := "-"
		if len(r.Disks) > 0 {
			disks = strings.Join(r.Disks, ", ")
		}

		fmt.Fprintf(out, "%-13s %-10s %-6d %-6d %-26s %s\n",
			r.Arch, rtState, r.SSHPort, r.VNCPort, runState, disks)
	}
	return nil
}

func newInitCmd() *cobra.Command {
	var sizeFlag string

	cmd := &cobra.Command{
		Use:   "init <arch> [profilo] [size]",
		Short: "Inizializza disco qcow2 e NVRAM (default: furnace 32G)",
		Args:  cobra.RangeArgs(1, 3),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			switch len(args) {
			case 0:
				return completeArchs(toComplete), cobra.ShellCompDirectiveNoFileComp
			case 1:
				return completeProfiles(toComplete), cobra.ShellCompDirectiveNoFileComp
			case 2:
				return []string{"16G", "32G", "64G", "128G"}, cobra.ShellCompDirectiveNoFileComp
			default:
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}
			opts := vm.InitOptions{
				Arch:       args[0],
				Profile:    "furnace",
				CustomSize: sizeFlag,
			}
			if len(args) >= 2 {
				opts.Profile = args[1]
			}
			if len(args) >= 3 && opts.CustomSize == "" {
				opts.CustomSize = args[2]
			}
			return vm.Init(paths, opts, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVarP(&sizeFlag, "size", "s", "", "Dimensione del disco qcow2 (es. 32G, 64G)")
	return cmd
}

func newStartCmd() *cobra.Command {
	var (
		daemonFlag     bool
		ramFlag        string
		smpFlag        int
		isoFlag        string
		displayDevFlag string
		sshPortFlag    int
		vncDisplayFlag int
	)

	cmd := &cobra.Command{
		Use:     "start <arch> [profilo] [file.iso]",
		Aliases: []string{"up"},
		Short:   "Avvia una VM in foreground o in background (-d/--daemon)",
		Args:  cobra.RangeArgs(1, 3),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			switch len(args) {
			case 0:
				return completeArchs(toComplete), cobra.ShellCompDirectiveNoFileComp
			case 1:
				return completeProfiles(toComplete), cobra.ShellCompDirectiveNoFileComp
			case 2:
				return completeISO(args[0], toComplete)
			default:
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}

			opts := vm.StartOptions{
				Arch:          args[0],
				Profile:       "furnace",
				ISOArg:        isoFlag,
				CallerPWD:     callerPWD(),
				Daemon:        daemonFlag,
				RAMOverride:   ramFlag,
				SMPOverride:   smpFlag,
				DisplayDevice: displayDevFlag,
				SSHPort:       sshPortFlag,
				VNCDisplay:    vncDisplayFlag,
				HasVNCDisplay: cmd.Flags().Changed("vnc-display"),
			}
			if len(args) >= 2 {
				opts.Profile = args[1]
			}
			if len(args) >= 3 && opts.ISOArg == "" {
				opts.ISOArg = args[2]
			}

			return vm.Start(paths, opts, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}

	cmd.Flags().BoolVarP(&daemonFlag, "daemon", "d", false, "Avvia QEMU in background con console seriale in run/<arch>.log")
	cmd.Flags().StringVar(&ramFlag, "ram", "", "Override memoria RAM (es. 4G, 8G)")
	cmd.Flags().IntVar(&smpFlag, "smp", 0, "Override numero di vCPU (es. 4, 8)")
	cmd.Flags().StringVar(&isoFlag, "iso", "", "Immagine ISO di boot")
	cmd.Flags().StringVar(&displayDevFlag, "display-device", "", "Override device grafico QEMU (bochs-display, virtio-gpu-pci, ramfb, none)")
	cmd.Flags().IntVar(&sshPortFlag, "ssh-port", 0, "Override porta TCP host per inoltro SSH")
	cmd.Flags().IntVar(&vncDisplayFlag, "vnc-display", 0, "Override numero display SPICE (porta = 5900 + display)")

	_ = cmd.RegisterFlagCompletionFunc("iso", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		arch := ""
		if len(args) > 0 {
			arch = args[0]
		}
		return completeISO(arch, toComplete)
	})
	_ = cmd.RegisterFlagCompletionFunc("display-device", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"bochs-display", "virtio-gpu-pci", "ramfb", "none"}, cobra.ShellCompDirectiveNoFileComp
	})

	return cmd
}
