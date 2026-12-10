package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Test helpers copied from the sharedcommands tests, because a test can only use helpers of its own package.

// commandTestResult is what one command run printed and returned.
type commandTestResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// runCommandForTest runs one freshly built command. Build a new command for every run: Cobra keeps flag values.
//
// With no arguments it passes an empty list, because Cobra reads os.Args[1:] (the test binary's
// -test.* flags) when its argument list is nil.
func runCommandForTest(t *testing.T, command *cobra.Command, standardInput string, arguments ...string) commandTestResult {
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
	return commandTestResult{Stdout: standardOutput.String(), Stderr: errorOutput.String(), ExitCode: exitCode}
}

// newTestProjectService builds a real project service on top of the given store.
func newTestProjectService(fileStore storage.FileStore) shared.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	return shared.NewProjectService(projectRepository, testutil.DiscardLogger(), testutil.FixedClock())
}
