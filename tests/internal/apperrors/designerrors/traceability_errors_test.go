package designerrors_test

import (
	"errors"
	"testing"

	designerrors "harness_cli/internal/apperrors/designerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// S47 §4.5: every traceability error keeps its exit code, error code, message and wrapped cause.
func TestTraceabilityErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	diskFullError := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "file corrupt",
			err:               designerrors.NewErrTraceabilityFileCorrupt("schema_version is missing", nil),
			expectedErrorCode: "traceability_file_corrupt",
			expectedMessage:   "traceability.json is corrupt: schema_version is missing",
			expectedCause:     nil,
		},
		{
			name:              "file corrupt with a cause",
			err:               designerrors.NewErrTraceabilityFileCorrupt("cannot decode: disk full", diskFullError),
			expectedErrorCode: "traceability_file_corrupt",
			expectedMessage:   "traceability.json is corrupt: cannot decode: disk full",
			expectedCause:     diskFullError,
		},
		{
			name:              "unsupported version",
			err:               designerrors.NewErrUnsupportedTraceabilityVersion(2, 1),
			expectedErrorCode: "traceability_version_unsupported",
			expectedMessage:   "traceability.json has schema_version 2; this forge reads version 1",
			expectedCause:     nil,
		},
		{
			name:              "saving failed",
			err:               designerrors.NewErrSavingTraceability(diskFullError),
			expectedErrorCode: "traceability_save_failed",
			expectedMessage:   "could not save the traceability matrix: disk full",
			expectedCause:     diskFullError,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder types.ErrorCoder
			isErrorCoder := errors.As(testCase.err, &errorCoder)

			if actualExitCode != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInternalError, actualExitCode)
			}
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if !errors.Is(errors.Unwrap(testCase.err), testCase.expectedCause) {
				t.Errorf("expected Unwrap to return %v, got %v", testCase.expectedCause, errors.Unwrap(testCase.err))
			}
		})
	}
}
