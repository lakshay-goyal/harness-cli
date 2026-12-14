package bencherrors_test

import (
	"errors"
	"testing"

	bencherrors "harness_cli/internal/apperrors/bencherrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errBenchContributionErrorsTestCause is the wrapped cause of the bench contribution error tests.
var errBenchContributionErrorsTestCause = errors.New("disk full")

// The run id, task id and spec hashes of the bench contribution error tests (S76 §4.2 example).
const (
	benchContributionErrorsTestRunID       = "run-20261128T130000-a1b2c3"
	benchContributionErrorsTestTaskID      = "prod-157f0f67e47d"
	benchContributionErrorsTestFixtureHash = "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3"
	benchContributionErrorsTestCurrentHash = "0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9"
)

// T01 (R24, §4.9, finder E02): every bench contribution error has its documented exit code, error code and
// message, a wrapping error unwraps to its cause, and a message holds nothing beyond its fields. A spec hash
// shorter than 12 characters is shown whole, so a blank fixture hash never panics.
func TestBenchContributionErrorsHaveExitCodesCodesAndMessages(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
		expectedCause    error // nil = the error wraps nothing
	}{
		{"consent required", bencherrors.NewErrBenchContributionConsentRequired(benchContributionErrorsTestRunID), "bench_contribution_consent_required", sharederrors.ExitCodeGateNotPassed,
			"contributing run run-20261128T130000-a1b2c3 to ForgeBench needs your consent; nothing was read or written. Re-run with --consent to build a local, anonymized draft for your review", nil},
		{"run not found", bencherrors.NewErrBenchContributionRunNotFound(benchContributionErrorsTestRunID), "bench_contribution_run_not_found", sharederrors.ExitCodeNotFound,
			`no production run "run-20261128T130000-a1b2c3" in deploy/runs.jsonl`, nil},
		{"run not failed", bencherrors.NewErrBenchContributionRunNotFailed(benchContributionErrorsTestRunID, "succeeded"), "bench_contribution_run_not_failed", sharederrors.ExitCodeInvalidInput,
			"run run-20261128T130000-a1b2c3 has status succeeded; only a failed production run can become a ForgeBench task", nil},
		{"fixture missing", bencherrors.NewErrBenchContributionFixtureMissing(benchContributionErrorsTestRunID), "bench_contribution_fixture_missing", sharederrors.ExitCodeNotFound,
			"run run-20261128T130000-a1b2c3 has no regression fixture (regressions/run-20261128T130000-a1b2c3.json); run forge monitor to capture it first", nil},
		{"input missing", bencherrors.NewErrBenchContributionInputMissing("intent.yaml"), "bench_contribution_input_missing", sharederrors.ExitCodeNotFound,
			"no intent.yaml found; a contribution needs the deployed workflow's intent.yaml", nil},
		{"loading input", bencherrors.NewErrLoadingBenchContributionInput("intent.yaml", errBenchContributionErrorsTestCause), "bench_contribution_input_load_failed", sharederrors.ExitCodeInternalError,
			"could not read intent.yaml for the contribution: disk full", errBenchContributionErrorsTestCause},
		{"spec changed", bencherrors.NewErrBenchContributionSpecChanged(benchContributionErrorsTestFixtureHash, benchContributionErrorsTestCurrentHash), "bench_contribution_spec_changed", sharederrors.ExitCodeConflict,
			"spec.yaml changed since the run failed (9f2c41aa07be → 0a1b2c3d4e5f); a contribution must use the spec that failed", nil},
		{"spec changed with a blank fixture hash", bencherrors.NewErrBenchContributionSpecChanged("", benchContributionErrorsTestCurrentHash), "bench_contribution_spec_changed", sharederrors.ExitCodeConflict,
			"spec.yaml changed since the run failed ( → 0a1b2c3d4e5f); a contribution must use the spec that failed", nil},
		{"exists", bencherrors.NewErrBenchContributionExists(benchContributionErrorsTestTaskID, "/home/user/project/.forge/contributions/bench/prod-157f0f67e47d"), "bench_contribution_exists", sharederrors.ExitCodeConflict,
			"a draft for this run already exists in /home/user/project/.forge/contributions/bench/prod-157f0f67e47d; review or delete it first", nil},
		{"draft invalid", bencherrors.NewErrBenchContributionDraftInvalid(benchContributionErrorsTestTaskID, "request is blank"), "bench_contribution_draft_invalid", sharederrors.ExitCodeCheckFailed,
			"draft ForgeBench task prod-157f0f67e47d does not pass the task checks: request is blank; no draft was kept", nil},
		{"saving", bencherrors.NewErrSavingBenchContribution(benchContributionErrorsTestTaskID, errBenchContributionErrorsTestCause), "bench_contribution_save_failed", sharederrors.ExitCodeInternalError,
			"could not save draft ForgeBench task prod-157f0f67e47d: disk full; the partial draft was removed", errBenchContributionErrorsTestCause},
		{"anonymizer failed", bencherrors.NewErrBenchContributionAnonymizerFailed(errBenchContributionErrorsTestCause), "bench_contribution_anonymizer_failed", sharederrors.ExitCodeInternalError,
			"could not prepare the anonymizer: disk full; nothing was written", errBenchContributionErrorsTestCause},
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

// T01 (R24, §4.9): the typed fields keep the values the constructors were given, so callers can read them.
func TestBenchContributionErrorsKeepTheirFields(t *testing.T) {
	notFailedError := bencherrors.NewErrBenchContributionRunNotFailed(benchContributionErrorsTestRunID, "refused")
	inputError := bencherrors.NewErrLoadingBenchContributionInput("deploy/runs.jsonl", errBenchContributionErrorsTestCause)
	changedError := bencherrors.NewErrBenchContributionSpecChanged(benchContributionErrorsTestFixtureHash, benchContributionErrorsTestCurrentHash)
	invalidError := bencherrors.NewErrBenchContributionDraftInvalid(benchContributionErrorsTestTaskID, "persona is missing")

	var notFailed *bencherrors.ErrBenchContributionRunNotFailed
	if !errors.As(notFailedError, &notFailed) || notFailed.RunID != benchContributionErrorsTestRunID || notFailed.Status != "refused" {
		t.Errorf("expected RunID and Status to be kept, got %#v", notFailedError)
	}
	var loading *bencherrors.ErrLoadingBenchContributionInput
	if !errors.As(inputError, &loading) || loading.Artifact != "deploy/runs.jsonl" || !errors.Is(loading.Err, errBenchContributionErrorsTestCause) {
		t.Errorf("expected Artifact and Err to be kept, got %#v", inputError)
	}
	var changed *bencherrors.ErrBenchContributionSpecChanged
	if !errors.As(changedError, &changed) || changed.FixtureSpecHash != benchContributionErrorsTestFixtureHash || changed.CurrentSpecHash != benchContributionErrorsTestCurrentHash {
		t.Errorf("expected both hashes to be kept, got %#v", changedError)
	}
	var invalid *bencherrors.ErrBenchContributionDraftInvalid
	if !errors.As(invalidError, &invalid) || invalid.TaskID != benchContributionErrorsTestTaskID || invalid.Reason != "persona is missing" {
		t.Errorf("expected TaskID and Reason to be kept, got %#v", invalidError)
	}
}
