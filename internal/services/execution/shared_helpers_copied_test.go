package execution

import (
	"testing"

	"harness_cli/internal/apperrors"
)

// Test helpers copied from the shared phase tests, because a test can only use helpers of its own package.

// requireExitCode checks the exit code the CLI would use for err.
func requireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if apperrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (error: %v)", expectedExitCode, apperrors.ExitCodeFor(err), err)
	}
}
