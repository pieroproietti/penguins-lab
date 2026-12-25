package main

import (
	"fmt"
	"os"

	"github.com/pieroproietti/penguins-lab/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "ERRORE: %v\n", err)
		os.Exit(1)
	}
}
