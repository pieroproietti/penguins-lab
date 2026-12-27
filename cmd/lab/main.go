package main

import (
	"fmt"
	"os"

	"github.com/pieroproietti/penguins-lab/internal/cli"
	"github.com/pieroproietti/penguins-lab/internal/i18n"
)

func main() {
	if err := cli.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.T("cli.error_prefix", "err", err))
		os.Exit(1)
	}
}
