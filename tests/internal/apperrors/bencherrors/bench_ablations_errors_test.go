package bencherrors_test

import (
	"errors"
	"testing"

	bencherrors "harness_cli/internal/apperrors/bencherrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// ablationErrorsTestResultPath is the ab_result.json path the S75 error tests name.
const ablationErrorsTestResultPath = ".forge-bench/ab/run-20261209T090000-a1b2c3/ab_result.json"

// T02 (S75 R03, R09, R15, R29, R37, §4.8): every ablation error has its documented exit code, error code and
// message, with singular and plural counts, "no metric regressed" and the optional "(missing: …)" part.
func TestBenchAblationErrorsKnowTheirExitCodes(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
	}{
		{
			name:             "ablated candidate with one regressed metric",
			err:              bencherrors.NewErrAblatedCandidateNotShippable("run-20261209T090000-a1b2c3", ablationErrorsTestResultPath, "l1-only", []string{"false_pass_rate"}),
			expectedCode:     "ab_ablated_candidate",
			expectedExitCode: sharederrors.ExitCodeCheckFailed,
			expectedMessage:  `candidate ran with ablation "l1-only" and is never shipped; 1 metric regressed (false_pass_rate); result: ` + ablationErrorsTestResultPath,
		},
		{
			name:             "ablated candidate with two regressed metrics",
			err:              bencherrors.NewErrAblatedCandidateNotShippable("run-20261209T090000-a1b2c3", ablationErrorsTestResultPath, "no-research", []string{"verified_rate", "false_pass_rate"}),
			expectedCode:     "ab_ablated_candidate",
			expectedExitCode: sharederrors.ExitCodeCheckFailed,
			expectedMessage:  `candidate ran with ablation "no-research" and is never shipped; 2 metrics regressed (verified_rate, false_pass_rate); result: ` + ablationErrorsTestResultPath,
		},
		{
			name:             "ablated candidate with no regressed metric (E04)",
			err:              bencherrors.NewErrAblatedCandidateNotShippable("run-20261209T090000-a1b2c3", ablationErrorsTestResultPath, "l1-only", nil),
			expectedCode:     "ab_ablated_candidate",
			expectedExitCode: sharederrors.ExitCodeCheckFailed,
			expectedMessage:  `candidate ran with ablation "l1-only" and is never shipped; no metric regressed; result: ` + ablationErrorsTestResultPath,
		},
		{
			name:             "ablation not available with the missing service",
			err:              bencherrors.NewErrAblationNotAvailable("no-research", "design service"),
			expectedCode:     "ablation_not_available",
			expectedExitCode: sharederrors.ExitCodeInternalError,
			expectedMessage:  `ablation "no-research" is not wired into this forge binary (missing: design service)`,
		},
		{
			name:             "ablation not available without a missing part",
			err:              bencherrors.NewErrAblationNotAvailable("l1-only", ""),
			expectedCode:     "ablation_not_available",
			expectedExitCode: sharederrors.ExitCodeInternalError,
			expectedMessage:  `ablation "l1-only" is not wired into this forge binary`,
		},
		{
			name:             "ablated research with two gaps (E13)",
			err:              bencherrors.NewErrAblatedResearchHasGaps(2),
			expectedCode:     "ablated_research_has_gaps",
			expectedExitCode: sharederrors.ExitCodeConflict,
			expectedMessage:  "ablation no-research cannot decide research: 2 gaps were already analysed; run without the ablation",
		},
		{
			name:             "ablated research with one gap",
			err:              bencherrors.NewErrAblatedResearchHasGaps(1),
			expectedCode:     "ablated_research_has_gaps",
			expectedExitCode: sharederrors.ExitCodeConflict,
			expectedMessage:  "ablation no-research cannot decide research: 1 gap was already analysed; run without the ablation",
		},
		{
			name:             "ablated verify gate not deployable (E28)",
			err:              bencherrors.NewErrAblatedGateNotDeployable("verify_thresholds", "ablated (l1-only): verdict pass on mandatory layers L0, L1; L2, L3, L4 skipped (ablation)"),
			expectedCode:     "ablated_gate_not_deployable",
			expectedExitCode: sharederrors.ExitCodeGateNotPassed,
			expectedMessage:  "gate verify_thresholds was approved under an ablation (ablated (l1-only): verdict pass on mandatory layers L0, L1; L2, L3, L4 skipped (ablation)) and cannot be deployed; run forge verify without --ablation first",
		},
		{
			name:             "ablated research gate not deployable",
			err:              bencherrors.NewErrAblatedGateNotDeployable("gaps_acknowledged", "ablated (no-research): research skipped, zero gaps"),
			expectedCode:     "ablated_gate_not_deployable",
			expectedExitCode: sharederrors.ExitCodeGateNotPassed,
			expectedMessage:  "gate gaps_acknowledged was approved under an ablation (ablated (no-research): research skipped, zero gaps) and cannot be deployed; run forge research without --ablation first",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })

			exitCode := sharederrors.ExitCodeFor(testCase.err)

			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedCode, testCase.err)
			}
			if exitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, exitCode)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message\n%q\ngot\n%q", testCase.expectedMessage, testCase.err.Error())
			}
			if errors.Unwrap(testCase.err) != nil {
				t.Errorf("expected the ablation errors to wrap nothing, got %v", errors.Unwrap(testCase.err))
			}
		})
	}
}

// T02 (S75 §4.8): the typed fields are kept so callers can read them with errors.As.
func TestBenchAblationErrorsKeepTheirFields(t *testing.T) {
	notShippable := bencherrors.NewErrAblatedCandidateNotShippable("run-1", ablationErrorsTestResultPath, "l1-only", []string{"false_pass_rate"})
	notAvailable := bencherrors.NewErrAblationNotAvailable("no-research", "design service")
	hasGaps := bencherrors.NewErrAblatedResearchHasGaps(3)
	notDeployable := bencherrors.NewErrAblatedGateNotDeployable("verify_thresholds", "ablated (l1-only): x")

	var notShippableError *bencherrors.ErrAblatedCandidateNotShippable
	var notAvailableError *bencherrors.ErrAblationNotAvailable
	var hasGapsError *bencherrors.ErrAblatedResearchHasGaps
	var notDeployableError *bencherrors.ErrAblatedGateNotDeployable
	if !errors.As(notShippable, &notShippableError) || notShippableError.Ablation != "l1-only" || notShippableError.RunID != "run-1" ||
		notShippableError.ResultPath != ablationErrorsTestResultPath || len(notShippableError.RegressedMetrics) != 1 {
		t.Errorf("expected ErrAblatedCandidateNotShippable with its fields, got %#v", notShippable)
	}
	if !errors.As(notAvailable, &notAvailableError) || notAvailableError.Ablation != "no-research" || notAvailableError.Missing != "design service" {
		t.Errorf("expected ErrAblationNotAvailable with its fields, got %#v", notAvailable)
	}
	if !errors.As(hasGaps, &hasGapsError) || hasGapsError.GapCount != 3 {
		t.Errorf("expected ErrAblatedResearchHasGaps with its count, got %#v", hasGaps)
	}
	if !errors.As(notDeployable, &notDeployableError) || notDeployableError.Gate != "verify_thresholds" || notDeployableError.Note != "ablated (l1-only): x" {
		t.Errorf("expected ErrAblatedGateNotDeployable with its fields, got %#v", notDeployable)
	}
}
