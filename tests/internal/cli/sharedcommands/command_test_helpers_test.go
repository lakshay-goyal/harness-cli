package sharedcommands_test

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	sharedcommands "harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/types"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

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
func newTestProjectService(fileStore types.FileStore) types.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()), types.ForgeIndexSettings{}, testutil.DiscardLogger())
	return shared.NewProjectService(projectRepository, forgeIndexService, &testutil.FakeGitRunner{InsideRepository: true},
		"/test/project", testutil.DiscardLogger(), testutil.FixedClock())
}

// T29 (R19, E27) and T19 (004 R10): the helper returns standard output on success, and the error line and exit code on failure.
func TestRunCommandForTestCapturesOutputAndExitCode(t *testing.T) {
	projectService := newTestProjectService(storage.NewMemoryFileStore())

	successResult := runCommandForTest(t, sharedcommands.NewInitCommand(projectService), "", "demo")
	failureResult := runCommandForTest(t, sharedcommands.NewInitCommand(projectService), "", "Bad Name")

	if successResult.ExitCode != sharederrors.ExitCodeSuccess || successResult.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", successResult.ExitCode, successResult.Stderr)
	}
	expectedStdout := "Created forge project \"demo\" (phase: intake)\nGit: already inside a repository, left alone\nFORGE.md: written (15 lines)\n"
	if successResult.Stdout != expectedStdout {
		t.Errorf("unexpected stdout %q", successResult.Stdout)
	}
	if failureResult.ExitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, failureResult.ExitCode)
	}
	if !strings.HasPrefix(failureResult.Stderr, "Error: ") || !strings.Contains(failureResult.Stderr, "invalid name") {
		t.Errorf("expected an \"Error: ... invalid name\" line, got %q", failureResult.Stderr)
	}
}

// T30 (R19, E26): with no arguments the command gets an empty list, never the test binary's -test.* flags.
func TestRunCommandForTestWithNoArgumentsDoesNotReadProcessArguments(t *testing.T) {
	projectService := newTestProjectService(storage.NewMemoryFileStore())

	result := runCommandForTest(t, sharedcommands.NewStatusCommand(projectService), "")

	if result.ExitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit code %d (no project), got %d with stderr %q", sharederrors.ExitCodeNotFound, result.ExitCode, result.Stderr)
	}
}

// T31 (R19): the helper wires standard input to the command.
func TestRunCommandForTestPassesStandardInput(t *testing.T) {
	echoCommand := &cobra.Command{
		Use:  "echo",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			input, err := io.ReadAll(command.InOrStdin())
			if err != nil {
				return err
			}
			fmt.Fprintf(command.OutOrStdout(), "read: %s", input)
			return nil
		},
	}

	result := runCommandForTest(t, echoCommand, "hello from stdin\n")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != "read: hello from stdin\n" {
		t.Errorf("expected the input echoed back, got %q", result.Stdout)
	}
}
