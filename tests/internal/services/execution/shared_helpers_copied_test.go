package execution_test

import (
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// Test helpers copied from the shared package tests, because a test can only use helpers of its own package.

// requireExitCode checks the exit code the CLI would use for err.
func requireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (error: %v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}
