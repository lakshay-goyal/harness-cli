package researcherrors_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	researcherrors "harness_cli/internal/apperrors/researcherrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Review F07 (spec S31 §4.12): every quote verifier error keeps its exit code, error code and message,
// because the logs record only the error code and later callers (S69) rely on the exit codes.
func TestQuoteVerifierErrorsKeepTheirContract(t *testing.T) {
	diskFull := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "fetch refused",
			err:               researcherrors.NewErrPageFetchRefused("https://x.com/a", researcherrors.FetchRefusedRobotsDisallowed, ""),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "page_fetch_refused",
			expectedMessage:   "refused to fetch https://x.com/a: robots_disallowed",
		},
		{
			name:              "fetch refused with a detail",
			err:               researcherrors.NewErrPageFetchRefused("https://x.com/a", researcherrors.FetchRefusedHTTPStatus, "404"),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "page_fetch_refused",
			expectedMessage:   "refused to fetch https://x.com/a: http_status (404)",
		},
		{
			name:              "saving the page cache failed",
			err:               researcherrors.NewErrSavingPageCache("https://x.com/a", diskFull),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "page_cache_save_failed",
			expectedMessage:   "could not save the cached page for https://x.com/a: disk full",
			expectedCause:     diskFull,
		},
		{
			name:              "loading the page cache failed",
			err:               researcherrors.NewErrLoadingPageCache("https://x.com/a", fs.ErrPermission),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "page_cache_load_failed",
			expectedMessage:   "could not load the cached page for https://x.com/a: permission denied",
			expectedCause:     fs.ErrPermission,
		},
		{
			name:              "aborted",
			err:               researcherrors.NewErrQuoteVerificationAborted("the judge failed 3 times in a row", diskFull),
			expectedExitCode:  sharederrors.ExitCodeDependencyUnavailable,
			expectedErrorCode: "quote_verification_aborted",
			expectedMessage:   "quote verification stopped: the judge failed 3 times in a row",
			expectedCause:     diskFull,
		},
		{
			name:              "cancelled",
			err:               researcherrors.NewErrQuoteVerificationCancelled(context.Canceled),
			expectedExitCode:  sharederrors.ExitCodeCancelled,
			expectedErrorCode: "quote_verification_cancelled",
			expectedMessage:   "quote verification was cancelled: context canceled",
			expectedCause:     context.Canceled,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var codedError types.ErrorCoder
			isCoded := errors.As(testCase.err, &codedError)

			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if !isCoded || codedError.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, codedError)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Error("expected errors.Is to find the cause through Unwrap")
			}
		})
	}
}
