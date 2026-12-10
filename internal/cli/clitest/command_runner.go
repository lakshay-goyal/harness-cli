// Package clitest holds the helper every command test uses to run one command and capture what it printed.
//
// Only tests import it. It lives in its own package because a test can only use helpers of its own package,
// and every <phase>commands package needs this one.
package clitest

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
)

// CommandResult is what one command run printed and returned.
type CommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// RunCommand runs one freshly built command. Build a new command for every run: Cobra keeps flag values.
//
// With no arguments it passes an empty list, because Cobra reads os.Args[1:] (the test binary's
// -test.* flags) when its argument list is nil.
func RunCommand(t *testing.T, command *cobra.Command, standardInput string, arguments ...string) CommandResult {
	t.Helper()

	if arguments == nil {
		arguments = []string{}
	}
	var standardOutput, errorOutput bytes.Buffer
	command.SetArgs(arguments)
	command.SetIn(strings.NewReader(standardInput))
	command.SetOut(&standardOutput)
	command.SetErr(&errorOutput)
	command.SilenceErrors = true
	command.SilenceUsage = true

	exitCode := sharederrors.ExitCodeSuccess
	if err := command.Execute(); err != nil {
		exitCode = sharedcommands.PrintErrorAndGetExitCode(&errorOutput, err)
	}
	return CommandResult{Stdout: standardOutput.String(), Stderr: errorOutput.String(), ExitCode: exitCode}
}
