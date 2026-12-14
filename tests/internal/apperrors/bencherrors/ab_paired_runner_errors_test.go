package bencherrors_test

import (
	"errors"
	"testing"

	bencherrors "harness_cli/internal/apperrors/bencherrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errABPairedRunnerTestCause is the wrapped cause of the A/B error tests.
var errABPairedRunnerTestCause = errors.New("disk full")

// abPairedRunnerTestResultPath is the result path the A/B error tests name.
const abPairedRunnerTestResultPath = ".forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json"

// abPairedRunnerTestRunID is the run id the A/B error tests name.
const abPairedRunnerTestRunID = "run-20261128T090000-a1b2c3"

// T30 (R08, R13, §4.8, N56): every A/B error has its exit code, error code and message, uses the singular
// "1 metric" and "1 pair", and a wrapping error unwraps to its cause.
func TestABErrorsHaveExitCodesAndMessages(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
		expectedCause    error // nil = the error wraps nothing
	}{
		{
			name:             "must not ship with two metrics",
			err:              bencherrors.NewErrCandidateMustNotShip(abPairedRunnerTestRunID, abPairedRunnerTestResultPath, []string{"verified_rate", "mean_cost_usd"}),
			expectedCode:     "ab_must_not_ship",
			expectedExitCode: sharederrors.ExitCodeCheckFailed,
			expectedMessage:  "candidate must not ship: 2 metrics regressed (verified_rate, mean_cost_usd); result: " + abPairedRunnerTestResultPath,
		},
		{
			name:             "must not ship with one metric is singular",
			err:              bencherrors.NewErrCandidateMustNotShip(abPairedRunnerTestRunID, abPairedRunnerTestResultPath, []string{"verified_rate"}),
			expectedCode:     "ab_must_not_ship",
			expectedExitCode: sharederrors.ExitCodeCheckFailed,
			expectedMessage:  "candidate must not ship: 1 metric regressed (verified_rate); result: " + abPairedRunnerTestResultPath,
		},
		{
			name:             "no headline with one blocked pair",
			err:              bencherrors.NewErrABNoHeadline(abPairedRunnerTestRunID, abPairedRunnerTestResultPath, []string{"job-search"}),
			expectedCode:     "ab_no_headline",
			expectedExitCode: sharederrors.ExitCodeCheckFailed,
			expectedMessage:  "no headline: 1 pair blocked by infrastructure (job-search); result: " + abPairedRunnerTestResultPath,
		},
		{
			name:             "arm binary unavailable",
			err:              bencherrors.NewErrBenchArmUnavailable("candidate", "/work/bin/forge", "version exited 2", errABPairedRunnerTestCause),
			expectedCode:     "bench_arm_unavailable",
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			expectedMessage:  `candidate binary "/work/bin/forge" cannot run: version exited 2`,
			expectedCause:    errABPairedRunnerTestCause,
		},
		{
			name:             "scoring failed",
			err:              bencherrors.NewErrBenchABScoringFailed("baseline", abPairedRunnerTestResultPath, errABPairedRunnerTestCause),
			expectedCode:     "ab_scoring_failed",
			expectedExitCode: sharederrors.ExitCodeInternalError,
			expectedMessage:  "scoring the baseline arm failed: disk full; result: " + abPairedRunnerTestResultPath,
			expectedCause:    errABPairedRunnerTestCause,
		},
		{
			name:             "cancelled",
			err:              bencherrors.NewErrBenchABCancelled(abPairedRunnerTestRunID, abPairedRunnerTestResultPath),
			expectedCode:     "ab_cancelled",
			expectedExitCode: sharederrors.ExitCodeCancelled,
			expectedMessage:  "A/B run " + abPairedRunnerTestRunID + " was cancelled; result: " + abPairedRunnerTestResultPath,
		},
		{
			name:             "cancelled before the run had an id",
			err:              bencherrors.NewErrBenchABCancelled("", ""),
			expectedCode:     "ab_cancelled",
			expectedExitCode: sharederrors.ExitCodeCancelled,
			expectedMessage:  "A/B run was cancelled before any task ran",
		},
		{
			name:             "saving the result failed",
			err:              bencherrors.NewErrSavingABResult(errABPairedRunnerTestCause),
			expectedCode:     "ab_result_save_failed",
			expectedExitCode: sharederrors.ExitCodeInternalError,
			expectedMessage:  "could not save the A/B result: disk full",
			expectedCause:    errABPairedRunnerTestCause,
		},
		{
			name:             "preparing the run failed",
			err:              bencherrors.NewErrPreparingABRun(errABPairedRunnerTestCause),
			expectedCode:     "ab_prepare_failed",
			expectedExitCode: sharederrors.ExitCodeInternalError,
			expectedMessage:  "could not prepare the A/B run: disk full",
			expectedCause:    errABPairedRunnerTestCause,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })
			cause := errors.Unwrap(testCase.err)

			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedCode, testCase.err)
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if !errors.Is(cause, testCase.expectedCause) {
				t.Errorf("expected Unwrap to give %v, got %v", testCase.expectedCause, cause)
			}
		})
	}
}

// T30 (R08, §4.8): the no-headline message counts two blocked pairs in the plural.
func TestABNoHeadlineErrorWithTwoBlockedPairsUsesThePlural(t *testing.T) {
	err := bencherrors.NewErrABNoHeadline(abPairedRunnerTestRunID, abPairedRunnerTestResultPath, []string{"email-outreach", "job-search"})

	message := err.Error()

	expectedMessage := "no headline: 2 pairs blocked by infrastructure (email-outreach, job-search); result: " + abPairedRunnerTestResultPath
	if message != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, message)
	}
}
