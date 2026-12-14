package verifyerrors_test

import (
	"context"
	"errors"
	"testing"

	verifyerrors "harness_cli/internal/apperrors/verifyerrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// T47 (§4.6): every error S79 adds keeps its exit code, error code and message, and unwraps to its cause.
func TestLabelEvalCaseErrorsKeepTheirContract(t *testing.T) {
	labelEvalStorageCause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "loading failed",
			err:               &verifyerrors.ErrLoadingLabelEvalInputs{What: "node inputs", Err: labelEvalStorageCause},
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "label_eval_load_failed",
			expectedMessage:   "could not read node inputs for labelled eval cases: disk full",
			expectedCause:     labelEvalStorageCause,
		},
		{
			name:              "saving failed",
			err:               &verifyerrors.ErrSavingLabelEvalCases{NodeID: "draft", Err: labelEvalStorageCause},
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "label_eval_save_failed",
			expectedMessage:   `could not save eval cases of node "draft": disk full`,
			expectedCause:     labelEvalStorageCause,
		},
		{
			name:              "cancelled",
			err:               &verifyerrors.ErrLabelEvalCasesCancelled{Err: context.Canceled},
			expectedExitCode:  sharederrors.ExitCodeCancelled,
			expectedErrorCode: "label_eval_cancelled",
			expectedMessage:   "adding labelled eval cases was cancelled",
			expectedCause:     context.Canceled,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			exitCode := sharederrors.ExitCodeFor(testCase.err)
			errorCoder, hasErrorCode := testCase.err.(interface{ ErrorCode() string })

			if exitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, exitCode)
			}
			if !hasErrorCode || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q", testCase.expectedErrorCode)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if !errors.Is(testCase.err, testCase.expectedCause) {
				t.Errorf("expected the cause %v to be kept", testCase.expectedCause)
			}
		})
	}
}
