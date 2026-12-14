package sharederrors_test

import (
	"errors"
	"fmt"
	"testing"

	sharederrors "harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T08 (R03): ExitCodeFor gives 9, ErrorCode is git_command_failed, the message has the command, the exit code and
// the stderr, control characters become "?", and an empty stderr leaves no trailing ": ".
func TestErrGitCommandFailedExposesCodesAndMessage(t *testing.T) {
	testCases := []struct {
		name            string
		command         string
		exitCode        int
		stderr          string
		expectedMessage string
	}{
		{name: "command, exit code and stderr", command: "git init", exitCode: 128, stderr: "fatal: cannot mkdir", expectedMessage: "git command failed: git init (exit 128): fatal: cannot mkdir"},
		{name: "control characters become question marks", command: "git init", exitCode: 1, stderr: "bad\x00byte\nand\ttab", expectedMessage: "git command failed: git init (exit 1): bad?byte?and?tab"},
		{name: "empty stderr has no trailing colon", command: "git init", exitCode: 1, stderr: "", expectedMessage: "git command failed: git init (exit 1)"},
		{name: "exit code 0 with unexpected output", command: "git rev-parse", exitCode: 0, stderr: `unexpected output "false"`, expectedMessage: `git command failed: git rev-parse (exit 0): unexpected output "false"`},
		{name: "negative exit code", command: "git init", exitCode: -1, stderr: "killed", expectedMessage: "git command failed: git init (exit -1): killed"},
		{name: "multi-byte text is kept", command: "git init", exitCode: 2, stderr: "kein Zugriff: üä", expectedMessage: "git command failed: git init (exit 2): kein Zugriff: üä"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := sharederrors.NewErrGitCommandFailed(testCase.command, testCase.exitCode, testCase.stderr)

			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable || sharederrors.ExitCodeFor(err) != 9 {
				t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
			}
			var errorCoder types.ErrorCoder
			if !errors.As(err, &errorCoder) || errorCoder.ErrorCode() != "git_command_failed" {
				t.Errorf("expected error code git_command_failed, got %v", errorCoder)
			}
			if err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, err.Error())
			}
			if errors.Unwrap(err) == nil || errors.Unwrap(err).Error() != (sharederrors.GitCommandFailedProcessExit{}).Error() {
				t.Errorf("expected the error to unwrap to %q, got %v", sharederrors.GitCommandFailedProcessExit{}.Error(), errors.Unwrap(err))
			}
			var gitError *sharederrors.ErrGitCommandFailed
			if !errors.As(err, &gitError) {
				t.Fatalf("expected *ErrGitCommandFailed, got %T", err)
			}
			if gitError.Command != testCase.command || gitError.ExitCode != testCase.exitCode || gitError.Stderr != testCase.stderr {
				t.Errorf("expected the fields to be kept as given, got %+v", gitError)
			}
		})
	}
}

// T08 (R03): a wrapped ErrGitCommandFailed still gives exit code 9.
func TestErrGitCommandFailedKeepsExitCodeWhenWrapped(t *testing.T) {
	wrappedError := fmt.Errorf("running init: %w", sharederrors.NewErrGitCommandFailed("git init", 128, "fatal"))

	if sharederrors.ExitCodeFor(wrappedError) != 9 {
		t.Errorf("expected exit code 9 through the wrap, got %d", sharederrors.ExitCodeFor(wrappedError))
	}
}
