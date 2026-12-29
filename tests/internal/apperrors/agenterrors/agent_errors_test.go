package agenterrors_test

import (
	"errors"
	"strings"
	"testing"

	agenterrors "harness_cli/internal/apperrors/agenterrors"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
)

// S03 T01 (009 R13): ErrResearchStepFailed says what is done, keeps the cause's exit code and reaches the cause.
func TestResearchStepFailedSaysWhatIsDoneAndKeepsTheCauseExitCode(t *testing.T) {
	networkStop := researcherrors.NewErrQuoteVerificationAborted("5 page fetches failed with a network error and none succeeded", errors.New("dial tcp: no route"))
	noVerifiedClaims := researcherrors.NewErrNoVerifiedClaimsAfterJudgeFailures(4)
	testCases := []struct {
		name             string
		err              error
		expectedMessage  string
		expectedExitCode int
	}{
		{
			name:             "facets done, quote check stopped by the network",
			err:              agenterrors.NewErrResearchStepFailed(true, 6, "quote check", "Retry later.", networkStop),
			expectedMessage:  "research facets are done and 6 claims are saved; the quote check failed: quote verification stopped: 5 page fetches failed with a network error and none succeeded. Retry later.",
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
		},
		{
			name:             "facets done, gap analysis found no verified claim",
			err:              agenterrors.NewErrResearchStepFailed(true, 4, "gap analysis", "Fix the judge.", noVerifiedClaims),
			expectedMessage:  "research facets are done and 4 claims are saved; the gap analysis failed: " + noVerifiedClaims.Error() + ". Fix the judge.",
			expectedExitCode: sharederrors.ExitCodeBlocked,
		},
		{
			name:             "facets not done",
			err:              agenterrors.NewErrResearchStepFailed(false, 0, "research facets", "Call again.", errors.New("researcher crashed")),
			expectedMessage:  "the research facets failed: researcher crashed. Call again.",
			expectedExitCode: sharederrors.ExitCodeInternalError,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var stepFailed *agenterrors.ErrResearchStepFailed

			isStepFailed := errors.As(testCase.err, &stepFailed)

			if !isStepFailed {
				t.Fatalf("error %T is not an ErrResearchStepFailed", testCase.err)
			}
			if stepFailed.Error() != testCase.expectedMessage {
				t.Errorf("Error() = %q, want %q", stepFailed.Error(), testCase.expectedMessage)
			}
			if stepFailed.ExitCode() != testCase.expectedExitCode {
				t.Errorf("ExitCode() = %d, want %d", stepFailed.ExitCode(), testCase.expectedExitCode)
			}
			if stepFailed.ErrorCode() != "research_step_failed" {
				t.Errorf("ErrorCode() = %q, want research_step_failed", stepFailed.ErrorCode())
			}
			if !errors.Is(testCase.err, stepFailed.Err) {
				t.Errorf("errors.Is does not reach the cause %v", stepFailed.Err)
			}
		})
	}
	var aborted *researcherrors.ErrQuoteVerificationAborted
	if !errors.As(testCases[0].err, &aborted) {
		t.Errorf("errors.As does not reach the ErrQuoteVerificationAborted cause")
	}
}

func TestInvalidSearchPatternNamesThePatternAndReachesTheCause(t *testing.T) {
	cause := errors.New("missing closing )")

	err := agenterrors.NewErrInvalidSearchPattern("func (", cause)

	var invalidPattern *agenterrors.ErrInvalidSearchPattern
	if !errors.As(err, &invalidPattern) {
		t.Fatalf("error %T is not an ErrInvalidSearchPattern", err)
	}
	if invalidPattern.Error() != `the search pattern "func (" is not valid: missing closing )` {
		t.Errorf("Error() = %q", invalidPattern.Error())
	}
	if invalidPattern.ExitCode() != sharederrors.ExitCodeInvalidInput || invalidPattern.ErrorCode() != "agent_invalid_search_pattern" {
		t.Errorf("ExitCode() = %d, ErrorCode() = %q", invalidPattern.ExitCode(), invalidPattern.ErrorCode())
	}
	if !errors.Is(err, cause) {
		t.Errorf("errors.Is does not reach the cause")
	}
}

func TestIntentReopenUnfinishedNamesTheCopyAndKeepsTheCause(t *testing.T) {
	cause := sharederrors.NewErrInvalidInput("goal", "too long")

	err := agenterrors.NewErrIntentReopenUnfinished(".forge/intent/previous/abc.yaml", cause)

	var unfinished *agenterrors.ErrIntentReopenUnfinished
	if !errors.As(err, &unfinished) {
		t.Fatalf("error %T is not an ErrIntentReopenUnfinished", err)
	}
	want := cause.Error() + ". The signed intent contract was reopened for this change and is no longer signed (the signed version is kept at .forge/intent/previous/abc.yaml); call start_project again to finish the changes, then sign_intent"
	if unfinished.Error() != want {
		t.Errorf("Error() = %q, want %q", unfinished.Error(), want)
	}
	if unfinished.ExitCode() != sharederrors.ExitCodeInvalidInput || unfinished.ErrorCode() != "intent_reopen_unfinished" {
		t.Errorf("codes = %d %q, want the cause's exit code and intent_reopen_unfinished", unfinished.ExitCode(), unfinished.ErrorCode())
	}
	if !errors.Is(err, cause) {
		t.Error("errors.Is does not reach the cause")
	}
}

// Feature 013: when the change stopped at a question nobody can answer, the error asks for the answer first.
func TestIntentReopenUnfinishedAsksForTheMissingAnswerFirst(t *testing.T) {
	for _, cause := range []error{sharederrors.NewErrPromptInputClosed("schedule"), sharederrors.NewErrAnswerMissing("schedule", "trigger", "answers.json")} {
		err := agenterrors.NewErrIntentReopenUnfinished("abc.yaml", cause)

		if !strings.Contains(err.Error(), "a person must answer the open question first") {
			t.Errorf("Error() = %q, want it to ask for the answer first", err.Error())
		}
	}
}
