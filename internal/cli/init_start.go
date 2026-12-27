package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/vm"
)

func printStatusTable(paths config.Paths, out io.Writer) error {
	rows, err := vm.CollectStatus(paths)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "%-5s %-13s %-10s %-10s %-6s %-6s %s\n", "VMID", "ARCH", "PROFILO", "RUNTIME", "SSH", "SPICE", "STATO")
	fmt.Fprintf(out, "%-5s %-13s %-10s %-10s %-6s %-6s %s\n", "-----", "-------------", "----------", "----------", "------", "------", "--------------------------")

	for _, r := range rows {
		vmidStr := config.FormatVMID(r.VMID)
		profStr := r.Profile
		if profStr == "" {
			profStr = "-"
		}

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
			bgTag := ""
			if r.Daemon {
				bgTag = ",bg"
			}
			if r.Profile == "" && r.ActiveProf != "" {
				runState = fmt.Sprintf("ATTIVA (%s:%d%s)", r.ActiveProf, r.PID, bgTag)
			} else {
				runState = fmt.Sprintf("ATTIVA (PID %d%s)", r.PID, bgTag)
			}
		}

		fmt.Fprintf(out, "%-5s %-13s %-10s %-10s %-6d %-6d %s\n",
			vmidStr, r.Arch, profStr, rtState, r.SSHPort, r.VNCPort, runState)
	}
	return nil
}

// ResolveStartArgs risolve gli argomenti posizionali di `lab start`/`lab up` supportando sia `<vmid> [file.iso]`
// sia la forma classica `<arch> [profilo] [file.iso]`.
func ResolveStartArgs(paths config.Paths, args []string, isoFlag string, vmidFlag int) (vm.StartOptions, error) {
	if len(args) == 0 {
		return vm.StartOptions{}, fmt.Errorf("specifica <arch> oppure <vmid>")
	}
	if id, isVMID, err := config.ParseVMIDArg(args[0]); err != nil {
		return vm.StartOptions{}, err
	} else if isVMID {
		if len(args) > 2 {
			return vm.StartOptions{}, fmt.Errorf("con <vmid> il profilo è già implicito (uso: ./lab start <vmid> [file.iso])")
		}
		if vmidFlag != 0 && vmidFlag != id {
			return vm.StartOptions{}, fmt.Errorf("il flag --vmid (%d) non corrisponde all'argomento <vmid> (%s)", vmidFlag, config.FormatVMID(id))
		}
		inst, err := config.ResolveVMID(paths, id)
		if err != nil {
			return vm.StartOptions{}, err
		}
		isoArg := isoFlag
		if len(args) == 2 && isoArg == "" {
			isoArg = args[1]
		}
		return vm.StartOptions{
			Arch:    inst.Arch,
			Profile: inst.Profile,
			VMID:    inst.VMID,
			ISOArg:  isoArg,
		}, nil
	}

	opts := vm.StartOptions{
		Arch:    args[0],
		Profile: "furnace",
		VMID:    vmidFlag,
		ISOArg:  isoFlag,
	}
	if len(args) >= 2 {
		opts.Profile = args[1]
	}
	if len(args) >= 3 && opts.ISOArg == "" {
		opts.ISOArg = args[2]
	}
	return opts, nil
}

func newInitCmd() *cobra.Command {
	var (
		sizeFlag string
		vmidFlag int
	)

	cmd := &cobra.Command{
		Use:   "init <arch> [profilo] [size]",
		Short: "Inizializza disco qcow2, NVRAM e VMID (default: furnace 32G)",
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
				VMID:       vmidFlag,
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
	cmd.Flags().IntVar(&vmidFlag, "vmid", 0, "VMID esplicito (01-99; 0 = auto-assegnato nel range dell'architettura)")
	return cmd
}

func newStartCmd() *cobra.Command {
	var (
		daemonFlag     bool
		ramFlag        string
		smpFlag        int
		vmidFlag       int
		isoFlag        string
		displayDevFlag string
		sshPortFlag    int
		vncDisplayFlag int
	)

	cmd := &cobra.Command{
		Use:     "start <arch|vmid> [profilo|file.iso] [file.iso]",
		Aliases: []string{"up"},
		Short:   "Avvia una VM per <arch> [profilo] oppure <vmid> (in foreground o -d/--daemon)",
		Args:    cobra.RangeArgs(1, 3),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			switch len(args) {
			case 0:
				return completeArchsAndVMIDs(toComplete), cobra.ShellCompDirectiveNoFileComp
			case 1:
				if id, isVMID, err := config.ParseVMIDArg(args[0]); err == nil && isVMID {
					arch := ""
					if paths, pErr := resolvePaths(); pErr == nil {
						if inst, rErr := config.ResolveVMID(paths, id); rErr == nil {
							arch = inst.Arch
						}
					}
					return completeISO(arch, toComplete)
				}
				return completeProfiles(toComplete), cobra.ShellCompDirectiveNoFileComp
			case 2:
				if _, isVMID, _ := config.ParseVMIDArg(args[0]); isVMID {
					return nil, cobra.ShellCompDirectiveNoFileComp
				}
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

			opts, err := ResolveStartArgs(paths, args, isoFlag, vmidFlag)
			if err != nil {
				return err
			}
			opts.CallerPWD = callerPWD()
			opts.Daemon = daemonFlag
			opts.RAMOverride = ramFlag
			opts.SMPOverride = smpFlag
			opts.DisplayDevice = displayDevFlag
			opts.SSHPort = sshPortFlag
			opts.VNCDisplay = vncDisplayFlag
			opts.HasVNCDisplay = cmd.Flags().Changed("vnc-display")

			return vm.Start(paths, opts, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}

	cmd.Flags().BoolVarP(&daemonFlag, "daemon", "d", false, "Avvia QEMU in background con console seriale in run/<arch>.log")
	cmd.Flags().StringVar(&ramFlag, "ram", "", "Override memoria RAM (es. 4G, 8G)")
	cmd.Flags().IntVar(&smpFlag, "smp", 0, "Override numero di vCPU (es. 4, 8)")
	cmd.Flags().IntVar(&vmidFlag, "vmid", 0, "VMID esplicito in caso di nuova VM (01-99)")
	cmd.Flags().StringVar(&isoFlag, "iso", "", "Immagine ISO di boot")
	cmd.Flags().StringVar(&displayDevFlag, "display-device", "", "Override device grafico QEMU (bochs-display, virtio-gpu-pci, ramfb, none)")
	cmd.Flags().IntVar(&sshPortFlag, "ssh-port", 0, "Override porta TCP host per inoltro SSH")
	cmd.Flags().IntVar(&vncDisplayFlag, "vnc-display", 0, "Override numero display SPICE (porta = 5900 + display)")

	_ = cmd.RegisterFlagCompletionFunc("iso", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		arch := ""
		if len(args) > 0 {
			if id, isVMID, err := config.ParseVMIDArg(args[0]); err == nil && isVMID {
				if paths, pErr := resolvePaths(); pErr == nil {
					if inst, rErr := config.ResolveVMID(paths, id); rErr == nil {
						arch = inst.Arch
					}
				}
			} else {
				arch = args[0]
			}
		}
		return completeISO(arch, toComplete)
	})
	_ = cmd.RegisterFlagCompletionFunc("display-device", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"bochs-display", "virtio-gpu-pci", "ramfb", "none"}, cobra.ShellCompDirectiveNoFileComp
	})

	return cmd
}
