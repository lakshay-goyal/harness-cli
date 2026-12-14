package sharederrors_test

import (
	"errors"
	"strings"
	"testing"

	sharederrors "harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T01 (R04.6): both FORGE.md errors have exit code 1, their error code, and a message with the path and the cause.
func TestForgeIndexErrorsHaveTheirExitAndErrorCodes(t *testing.T) {
	cause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedErrorCode string
		expectedMessage   string
	}{
		{name: "writing", err: sharederrors.NewErrWritingForgeIndex("/work/FORGE.md", cause), expectedErrorCode: "forge_index_write_failed", expectedMessage: "could not write FORGE.md at /work/FORGE.md: disk full"},
		{name: "reading", err: sharederrors.NewErrReadingForgeIndex("/work/FORGE.md", cause), expectedErrorCode: "forge_index_read_failed", expectedMessage: "could not read FORGE.md at /work/FORGE.md: disk full"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)

			if actualExitCode != 1 {
				t.Errorf("expected exit code 1, got %d", actualExitCode)
			}
			var errorCoder types.ErrorCoder
			if !errors.As(testCase.err, &errorCoder) || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, errorCoder)
			}
			if !strings.Contains(testCase.err.Error(), testCase.expectedMessage) {
				t.Errorf("expected the message to contain %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// T02 (R04.6): errors.Is reaches the cause and errors.As reaches each type with its Path set.
func TestWrappingForgeIndexErrorsKeepsTheCause(t *testing.T) {
	cause := errors.New("disk full")

	writingError := sharederrors.NewErrWritingForgeIndex("/work/FORGE.md", cause)
	readingError := sharederrors.NewErrReadingForgeIndex("/work/FORGE.md", cause)

	if !errors.Is(writingError, cause) {
		t.Error("expected the writing error to unwrap to its cause")
	}
	if !errors.Is(readingError, cause) {
		t.Error("expected the reading error to unwrap to its cause")
	}
	var writingTarget *sharederrors.ErrWritingForgeIndex
	if !errors.As(writingError, &writingTarget) || writingTarget.Path != "/work/FORGE.md" {
		t.Errorf("expected *ErrWritingForgeIndex with its path, got %v", writingTarget)
	}
	var readingTarget *sharederrors.ErrReadingForgeIndex
	if !errors.As(readingError, &readingTarget) || readingTarget.Path != "/work/FORGE.md" {
		t.Errorf("expected *ErrReadingForgeIndex with its path, got %v", readingTarget)
	}
}
