package verifyerrors_test

import (
	"errors"
	"testing"

	verifyerrors "harness_cli/internal/apperrors/verifyerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Review B24: every verify error keeps the exit code, error code and message the user sees.
func TestVerifyErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	cause := errors.New("disk full")
	layers := []string{"L1", "L3"}
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
	}{
		{name: "failed", err: verifyerrors.NewErrVerificationFailed("verify-report.json", layers),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "verification_failed",
			expectedMessage: "verification failed in L1, L3 (report: verify-report.json)"},
		{name: "blocked", err: verifyerrors.NewErrVerificationBlocked("verify-report.json", layers),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "verification_blocked",
			expectedMessage: "verification is blocked: L1, L3 has no passing evidence (report: verify-report.json)"},
		{name: "infrastructure", err: verifyerrors.NewErrVerificationInfrastructure("verify-report.json", layers),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "verification_infra_error",
			expectedMessage: "verification could not finish: infrastructure error in L1, L3 (report: verify-report.json); retry"},
		{name: "cancelled", err: verifyerrors.NewErrVerificationCancelled(cause),
			expectedExitCode: sharederrors.ExitCodeCancelled, expectedErrorCode: "verification_cancelled",
			expectedMessage: "verification cancelled: disk full"},
		{name: "input missing", err: verifyerrors.NewErrVerifyInputMissing("intent.yaml"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "verify_input_missing",
			expectedMessage: "no intent.yaml found; tell Forge your goal in the chat first (start_project)"},
		{name: "misconfigured", err: verifyerrors.NewErrVerifyMisconfigured("the judge"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "verify_misconfigured",
			expectedMessage: "verify is not wired: the judge is missing"},
		{name: "writing html failed", err: verifyerrors.NewErrWritingVerifyHTML("verify-report.json", cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "verify_html_write_failed",
			expectedMessage: "could not write the HTML page for verify-report.json: disk full"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder types.ErrorCoder
			isErrorCoder := errors.As(testCase.err, &errorCoder)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// Review B24: the verify errors that wrap a lower-level failure give it back through Unwrap.
func TestVerifyWrappingErrorsUnwrapToTheirCause(t *testing.T) {
	cause := errors.New("disk full")
	wrappingErrors := []error{
		verifyerrors.NewErrVerificationCancelled(cause),
		verifyerrors.NewErrWritingVerifyHTML("verify-report.json", cause),
	}

	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappingError)
		}
	}
}
