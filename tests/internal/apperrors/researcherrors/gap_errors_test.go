package researcherrors_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	researcherrors "harness_cli/internal/apperrors/researcherrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// gapErrorsTestMustTail is the shared end of every ErrMustGapRejected message (spec S37 §4.2).
const gapErrorsTestMustTail = `rejected without an override; the build stays blocked until the gaps are decided again (decide_gaps)`

// T01 (S37 R03, R06, R08, R22, R24, §4.2): every gap error keeps its exit code, error code and message.
func TestGapErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	cause := errors.New("bad bytes")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
	}{
		{
			name:              "no verified claims",
			err:               researcherrors.NewErrNoVerifiedClaims(),
			expectedExitCode:  sharederrors.ExitCodeBlocked,
			expectedErrorCode: "no_verified_claims",
			expectedMessage:   "no verified claims to build the reference workflow from; find out why research saved no claim (the network, the research tools or open questions) before running research again",
		},
		// S01 T14 (009 R10, D1730): the judge case names the count and says not to start research over.
		{
			name:              "no verified claims after judge failures",
			err:               researcherrors.NewErrNoVerifiedClaimsAfterJudgeFailures(3),
			expectedExitCode:  sharederrors.ExitCodeBlocked,
			expectedErrorCode: "no_verified_claims",
			expectedMessage:   "no verified claims to build the reference workflow from: the judge could not check 3 claims; fix the judge (codex, or FORGE_JUDGE) or retry later in forge (run_research without from_scratch) instead of starting research over",
		},
		{
			name:              "no verified claims after judge failures with count 0 keeps the plain message",
			err:               researcherrors.NewErrNoVerifiedClaimsAfterJudgeFailures(0),
			expectedExitCode:  sharederrors.ExitCodeBlocked,
			expectedErrorCode: "no_verified_claims",
			expectedMessage:   "no verified claims to build the reference workflow from; find out why research saved no claim (the network, the research tools or open questions) before running research again",
		},
		{
			name:              "analysis failed with a stop reason",
			err:               researcherrors.NewErrGapAnalysisFailed(`the researcher stopped with "max_turns"`, nil),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "gap_analysis_failed",
			expectedMessage:   `gap analysis failed: the researcher stopped with "max_turns"`,
		},
		{
			name:              "output invalid",
			err:               researcherrors.NewErrGapOutputInvalid("steps[2].text", "is blank", nil),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "gap_output_invalid",
			expectedMessage:   "the researcher returned invalid gap output: steps[2].text: is blank",
		},
		{
			name:              "one must gap rejected",
			err:               researcherrors.NewErrMustGapRejected([]string{"G1"}),
			expectedExitCode:  sharederrors.ExitCodeBlocked,
			expectedErrorCode: "must_gap_rejected",
			expectedMessage:   "must gap G1 was " + gapErrorsTestMustTail,
		},
		{
			name:              "two must gaps rejected",
			err:               researcherrors.NewErrMustGapRejected([]string{"G1", "G3"}),
			expectedExitCode:  sharederrors.ExitCodeBlocked,
			expectedErrorCode: "must_gap_rejected",
			expectedMessage:   "must gaps G1, G3 were " + gapErrorsTestMustTail,
		},
		{
			name:              "already decided",
			err:               researcherrors.NewErrGapsAlreadyDecided(),
			expectedExitCode:  sharederrors.ExitCodeConflict,
			expectedErrorCode: "gaps_already_decided",
			expectedMessage:   `every gap is decided and research has passed; to analyse again, run the research from scratch (run_research with from_scratch) once the person agrees`,
		},
		{
			name:              "output invalid with a cause",
			err:               researcherrors.NewErrGapOutputInvalid("", "cannot decode: bad bytes", cause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "gap_output_invalid",
		},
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
			if testCase.expectedMessage != "" && testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// T01 (S37 R06, E38): ErrGapAnalysisFailed takes its exit code from the error it wraps (9, 10, also when
// wrapped twice), else 1; Unwrap gives the cause back, or nil.
func TestGapAnalysisFailedKeepsTheInnerExitCode(t *testing.T) {
	sidecarError := sharederrors.NewErrSidecarUnavailable("typescript", "node is missing", nil)
	cancelledError := sharederrors.NewErrSidecarCallCancelled("agent.run", errors.New("context canceled"))
	plainError := errors.New("connection reset")
	testCases := []struct {
		name             string
		cause            error
		expectedExitCode int
	}{
		{name: "sidecar unavailable", cause: sidecarError, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "sidecar unavailable wrapped twice", cause: fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", sidecarError)), expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "cancelled run", cause: cancelledError, expectedExitCode: sharederrors.ExitCodeCancelled},
		{name: "plain cause", cause: plainError, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "no cause", cause: nil, expectedExitCode: sharederrors.ExitCodeInternalError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := researcherrors.NewErrGapAnalysisFailed("", testCase.cause)

			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(err))
			}
			if !errors.Is(errors.Unwrap(err), testCase.cause) {
				t.Errorf("expected Unwrap to return %v, got %v", testCase.cause, errors.Unwrap(err))
			}
			if !strings.HasPrefix(err.Error(), "gap analysis failed: ") {
				t.Errorf("expected the message to start with %q, got %q", "gap analysis failed: ", err.Error())
			}
			if testCase.cause != nil && !strings.Contains(err.Error(), testCase.cause.Error()) {
				t.Errorf("expected the message to name the cause %q, got %q", testCase.cause.Error(), err.Error())
			}
		})
	}
}

// T01 (S37 R08): ErrGapOutputInvalid keeps its path and reason fields and unwraps to its cause, or nil.
func TestGapOutputInvalidUnwrapsToItsCause(t *testing.T) {
	cause := errors.New("unexpected end of JSON input")

	withCause := researcherrors.NewErrGapOutputInvalid("", "cannot decode: unexpected end of JSON input", cause)
	withoutCause := researcherrors.NewErrGapOutputInvalid("gaps[0].claim_ids[1]", `"X9" is not a claim id`, nil)

	if !errors.Is(errors.Unwrap(withCause), cause) {
		t.Errorf("expected Unwrap to return the cause, got %v", errors.Unwrap(withCause))
	}
	if errors.Unwrap(withoutCause) != nil {
		t.Errorf("expected Unwrap to return nil, got %v", errors.Unwrap(withoutCause))
	}
	var outputError *researcherrors.ErrGapOutputInvalid
	if !errors.As(withoutCause, &outputError) {
		t.Fatalf("expected *ErrGapOutputInvalid, got %T", withoutCause)
	}
	if outputError.Path != "gaps[0].claim_ids[1]" || outputError.Reason != `"X9" is not a claim id` {
		t.Errorf("unexpected fields %+v", outputError)
	}
	var mustError *researcherrors.ErrMustGapRejected
	if !errors.As(researcherrors.NewErrMustGapRejected([]string{"G2"}), &mustError) || len(mustError.GapIDs) != 1 || mustError.GapIDs[0] != "G2" {
		t.Errorf("expected ErrMustGapRejected to keep its gap ids, got %+v", mustError)
	}
}
