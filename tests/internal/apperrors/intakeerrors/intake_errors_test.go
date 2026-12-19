package intakeerrors_test

import (
	"errors"
	"testing"

	intakeerrors "harness_cli/internal/apperrors/intakeerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// intakeErrorsTestLocation stands in for IntentRepository.StorageLocation().
const intakeErrorsTestLocation = "/work/.forge/intent.yaml"

// T65 (spec S29 §4.3, E-42): every intake error keeps its exit code, error code and message;
// problem lists show at most 5 problems and then " …".
func TestIntakeErrorsKeepTheirContract(t *testing.T) {
	cause := errors.New("no entropy")
	sixProblems := []string{"p1", "p2", "p3", "p4", "p5", "p6"}
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "already signed",
			err:               intakeerrors.NewErrIntentAlreadySigned(intakeErrorsTestLocation),
			expectedExitCode:  sharederrors.ExitCodeConflict,
			expectedErrorCode: "intent_already_signed",
			expectedMessage:   "the intent contract at /work/.forge/intent.yaml is already signed and the request changes nothing in it; to change a requirement, call start_project with change_answers (or forget_answers): that reopens the contract, and it must then be signed again with sign_intent",
		},
		{
			name:              "reopen blocked by a deployment",
			err:               intakeerrors.NewErrIntentReopenBlockedByDeploy(intakeErrorsTestLocation, "workflow wf-1 is deployed (status live)"),
			expectedExitCode:  sharederrors.ExitCodeConflict,
			expectedErrorCode: "intent_reopen_blocked_by_deploy",
			expectedMessage:   "the signed intent contract at /work/.forge/intent.yaml cannot be reopened because workflow wf-1 is deployed (status live); the deployed workflow runs what was signed, so nothing was changed. No tool of this session changes or removes a deployed workflow: tell the person the change was not made and the workflow keeps running as signed",
		},
		{
			name:              "reopened draft incomplete",
			err:               intakeerrors.NewErrReopenedIntakeDraftIncomplete(intakeErrorsTestLocation, "/work/.forge/intent/previous/abc.yaml", []string{"success_criteria: none drafted"}),
			expectedExitCode:  sharederrors.ExitCodeGateNotPassed,
			expectedErrorCode: "intake_draft_incomplete",
			expectedMessage:   "the intent draft was saved to /work/.forge/intent.yaml but cannot be signed yet (1 problem(s)): success_criteria: none drafted. The signed contract was reopened for this change and is no longer signed (the signed version is kept at /work/.forge/intent/previous/abc.yaml); fix the problems with start_project, then sign it again with sign_intent",
		},
		{
			name:              "draft incomplete",
			err:               intakeerrors.NewErrIntakeDraftIncomplete(intakeErrorsTestLocation, []string{"slot accounts: required and still open", "failure_policy.notify: failure_policy needs a notify channel"}),
			expectedExitCode:  sharederrors.ExitCodeGateNotPassed,
			expectedErrorCode: "intake_draft_incomplete",
			expectedMessage:   "the intent draft was saved to /work/.forge/intent.yaml but cannot be signed yet (2 problem(s)): slot accounts: required and still open; failure_policy.notify: failure_policy needs a notify channel",
		},
		{
			name:              "draft incomplete with more than five problems",
			err:               intakeerrors.NewErrIntakeDraftIncomplete(intakeErrorsTestLocation, sixProblems),
			expectedExitCode:  sharederrors.ExitCodeGateNotPassed,
			expectedErrorCode: "intake_draft_incomplete",
			expectedMessage:   "the intent draft was saved to /work/.forge/intent.yaml but cannot be signed yet (6 problem(s)): p1; p2; p3; p4; p5 …",
		},
		{
			name:              "not signable",
			err:               intakeerrors.NewErrIntentNotSignable([]string{"slot accounts: required and still open"}),
			expectedExitCode:  sharederrors.ExitCodeGateNotPassed,
			expectedErrorCode: "intent_not_signable",
			expectedMessage:   "cannot sign the intent contract (1 problem(s)): slot accounts: required and still open",
		},
		{
			name:              "not signable with more than five problems",
			err:               intakeerrors.NewErrIntentNotSignable(sixProblems),
			expectedExitCode:  sharederrors.ExitCodeGateNotPassed,
			expectedErrorCode: "intent_not_signable",
			expectedMessage:   "cannot sign the intent contract (6 problem(s)): p1; p2; p3; p4; p5 …",
		},
		{
			name:              "answer rejected",
			err:               intakeerrors.NewErrIntakeAnswerRejected("budget", 3, "budget must be a number of US dollars greater than 0, such as 20"),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "intake_answer_rejected",
			expectedMessage:   `the answer for "budget" was not accepted after 3 tries: budget must be a number of US dollars greater than 0, such as 20`,
		},
		{
			name:              "cancelled",
			err:               intakeerrors.NewErrIntakeCancelled(cause),
			expectedExitCode:  sharederrors.ExitCodeCancelled,
			expectedErrorCode: "intake_cancelled",
			expectedMessage:   "the intake was cancelled; intent.yaml was not changed",
			expectedCause:     cause,
		},
		{
			name:              "internal",
			err:               intakeerrors.NewErrIntakeInternal("run_id", cause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "intake_internal_error",
			expectedMessage:   "the intake failed (run_id): no entropy",
			expectedCause:     cause,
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

// T65 (spec S29 §4.3): the constructors copy the problem slice, so a later change by the caller cannot alter the error.
func TestIntakeErrorsCopyTheProblemList(t *testing.T) {
	problems := []string{"slot accounts: required and still open"}

	incompleteError := intakeerrors.NewErrIntakeDraftIncomplete(intakeErrorsTestLocation, problems)
	notSignableError := intakeerrors.NewErrIntentNotSignable(problems)
	problems[0] = "changed"

	var incomplete *intakeerrors.ErrIntakeDraftIncomplete
	var notSignable *intakeerrors.ErrIntentNotSignable
	if !errors.As(incompleteError, &incomplete) || !errors.As(notSignableError, &notSignable) {
		t.Fatalf("expected the typed errors, got %v and %v", incompleteError, notSignableError)
	}
	if incomplete.Problems[0] != "slot accounts: required and still open" || notSignable.Problems[0] != "slot accounts: required and still open" {
		t.Errorf("expected the problems copied, got %q and %q", incomplete.Problems, notSignable.Problems)
	}
	if incomplete.Location != intakeErrorsTestLocation {
		t.Errorf("expected location %q, got %q", intakeErrorsTestLocation, incomplete.Location)
	}
}
