package cli_test

import (
	"fmt"
	"os"
	"testing"

	"harness_cli/internal/config"
)

// TestMain switches on the internal command surface for this package: these tests exercise the harness's own
// phase and scripting commands, which the binary registers only for harness-started processes. Tests of the
// user-facing surface switch the switch off with t.Setenv.
func TestMain(m *testing.M) {
	if err := os.Setenv(config.InternalCommandsEnvName, config.InternalCommandsEnvValue); err != nil {
		fmt.Fprintln(os.Stderr, "could not set the internal commands switch:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
