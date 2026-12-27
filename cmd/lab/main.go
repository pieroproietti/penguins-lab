package main

import (
	"fmt"
	"os"

	"github.com/pieroproietti/penguins-lab/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Errore: %v\n", err)
		os.Exit(1)
	}
}
