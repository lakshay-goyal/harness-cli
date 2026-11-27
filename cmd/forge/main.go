// Command forge is the entry point of the Forge harness CLI.
//
// This file stays tiny on purpose: it hands the command-line arguments to
// the cli package and exits with the code the cli package returns.
package main

import (
	"os"

	"harness_cli/internal/cli"
)

func main() {
	exitCode := cli.Execute(os.Args[1:])
	os.Exit(exitCode)
}
