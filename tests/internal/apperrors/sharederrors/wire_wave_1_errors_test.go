package sharederrors_test

import (
	"errors"
	"testing"

	sharederrors "harness_cli/internal/apperrors/sharederrors"
)

// T01 (R03): the build error names the part, keeps the cause, and exits 1.
func TestErrBuildingApplicationNamesThePartAndKeepsTheCause(t *testing.T) {
	cause := errors.New("boom")

	err := sharederrors.NewErrBuildingApplication("FORGE_DIR", cause)

	if err.Error() != "could not start forge: FORGE_DIR: boom" {
		t.Errorf("unexpected message %q", err.Error())
	}
	if !errors.Is(err, cause) {
		t.Errorf("expected errors.Is to find the cause")
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInternalError, sharederrors.ExitCodeFor(err))
	}
	var building *sharederrors.ErrBuildingApplication
	if !errors.As(err, &building) {
		t.Fatalf("expected an *ErrBuildingApplication")
	}
	if building.ErrorCode() != "application_build_failed" {
		t.Errorf("unexpected error code %q", building.ErrorCode())
	}
}

// T15 (E20, E21): a nil cause does not panic, and a wrapped error still maps to exit 1.
func TestErrBuildingApplicationWithoutCauseDoesNotPanic(t *testing.T) {
	err := sharederrors.NewErrBuildingApplication("FORGE_PROJECT_DIR", nil)

	message := err.Error()
	unwrapped := errors.Unwrap(err)

	if message == "" {
		t.Errorf("expected a message")
	}
	if unwrapped != nil {
		t.Errorf("expected no cause, got %v", unwrapped)
	}
	wrapped := errors.Join(errors.New("outer"), err)
	if sharederrors.ExitCodeFor(wrapped) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code %d for a wrapped error, got %d", sharederrors.ExitCodeInternalError, sharederrors.ExitCodeFor(wrapped))
	}
}
