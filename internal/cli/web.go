package cli

import (
	"github.com/spf13/cobra"

	"github.com/pieroproietti/penguins-lab/internal/web"
)

func newWebCmd() *cobra.Command {
	var addrFlag string

	cmd := &cobra.Command{
		Use:   "web",
		Short: "Avvia la Web UI stile Proxmox VE embeddata (default 127.0.0.1:7006)",
		Long: `Avvia un server HTTP leggero con interfaccia web in stile Proxmox VE
completamente embeddata nel binario Go (nessuna dipendenza Node.js o database).

Permette di ispezionare l'architettura host, lo stato di /dev/kvm, le immagini ISO in ./iso/
e tutte le VM configurate (ordinate per VMID 01–99), avviandole, fermandole, riavviandole
e aprendo sia una shell interattiva sull'host sia sessioni SSH/console seriale verso le VM direttamente dal browser.`,
		Example: `  ./lab web
  ./lab web --addr 0.0.0.0:7006`,
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := resolvePaths()
			if err != nil {
				return err
			}
			return web.ListenAndServe(paths, web.Options{
				Addr: addrFlag,
			}, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVar(&addrFlag, "addr", web.DefaultAddr, "Indirizzo e porta TCP di ascolto del server HTTP")
	return cmd
}
