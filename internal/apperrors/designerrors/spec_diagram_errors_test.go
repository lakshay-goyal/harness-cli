package designerrors_test

import (
	"errors"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
)

// The diagram errors report the exit codes, error codes and messages of the spec's section 4.3.
func TestDiagramErrorsReportTheirExitAndErrorCodes(t *testing.T) {
	diskFullError := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		wrappedCause      error
	}{
		{name: "spec invalid", err: designerrors.NewErrDiagramSpecInvalid("no nodes"),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "diagram_spec_invalid", expectedMessage: "the spec cannot be drawn: no nodes"},
		{name: "saving diagram", err: designerrors.NewErrSavingDiagram("d.mmd", diskFullError),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "diagram_save_failed", expectedMessage: "could not save the diagram d.mmd: disk full", wrappedCause: diskFullError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var coded interface {
				ExitCode() int
				ErrorCode() string
			}
			if !errors.As(testCase.err, &coded) {
				t.Fatalf("the error has no exit code and error code")
			}
			if coded.ExitCode() != testCase.expectedExitCode || coded.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("exit %d code %q, want %d %q", coded.ExitCode(), coded.ErrorCode(), testCase.expectedExitCode, testCase.expectedErrorCode)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("message %q, want %q", testCase.err.Error(), testCase.expectedMessage)
			}
			if testCase.wrappedCause != nil && !errors.Is(testCase.err, testCase.wrappedCause) {
				t.Errorf("the error does not unwrap to its cause")
			}
		})
	}
}
