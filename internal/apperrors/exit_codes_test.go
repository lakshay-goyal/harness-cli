package apperrors

import (
	"errors"
	"fmt"
	"testing"
)

func TestExitCodeForEachKindOfError(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedExitCode int
	}{
		{name: "no error means success", err: nil, expectedExitCode: ExitCodeSuccess},
		{name: "plain error is internal", err: errors.New("boom"), expectedExitCode: ExitCodeInternalError},
		{name: "invalid input", err: NewErrInvalidInput("name", "is required"), expectedExitCode: ExitCodeInvalidInput},
		{name: "project not found", err: NewErrProjectNotFound(".forge"), expectedExitCode: ExitCodeNotFound},
		{name: "project already exists", err: NewErrProjectAlreadyInitialized(".forge"), expectedExitCode: ExitCodeConflict},
		{
			name:             "wrapped typed error keeps its exit code",
			err:              fmt.Errorf("running init: %w", NewErrProjectAlreadyInitialized(".forge")),
			expectedExitCode: ExitCodeConflict,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := ExitCodeFor(testCase.err)
			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
		})
	}
}

func TestSavingErrorKeepsTheOriginalCause(t *testing.T) {
	diskFullError := errors.New("disk full")

	err := NewErrSavingProject(diskFullError)

	if !errors.Is(err, diskFullError) {
		t.Error("expected errors.Is to find the original cause through Unwrap")
	}
}
