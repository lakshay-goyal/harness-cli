package agenterrors_test

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
)

// 013 HE-2: a question without an answer needs a person (7), whatever the exit code of its cause is.
func TestQuestionNotAnsweredExitsWithBlocked(t *testing.T) {
	cause := sharederrors.NewErrPromptInputClosed("agent.ask_user")

	err := agenterrors.NewErrQuestionNotAnswered("How often?", cause)

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked || !errors.Is(err, cause) {
		t.Errorf("error = %#v, want exit 7 and the cause", err)
	}
	if !strings.Contains(err.Error(), "How often?") || !strings.Contains(err.Error(), "agent.ask_user") {
		t.Errorf("text = %q, want the question and its id", err)
	}
}

// 013 HE-2: a stage that did not finish keeps the exit code of its error; an error without one is an internal error.
func TestStageNotFinishedKeepsTheExitCodeOfTheTool(t *testing.T) {
	checkFailed := agenterrors.NewErrStageNotFinished("build", "run_build", "2 steps failed", sharederrors.ExitCodeCheckFailed)
	withoutCode := agenterrors.NewErrStageNotFinished("build", "run_build", "not run", 0)

	if sharederrors.ExitCodeFor(checkFailed) != sharederrors.ExitCodeCheckFailed || sharederrors.ExitCodeFor(withoutCode) != sharederrors.ExitCodeInternalError {
		t.Errorf("exit codes = %d and %d, want 6 and 1", sharederrors.ExitCodeFor(checkFailed), sharederrors.ExitCodeFor(withoutCode))
	}
	if text := checkFailed.Error(); text != "the build stage did not finish: run_build: 2 steps failed" {
		t.Errorf("text = %q", text)
	}
}

// 013 HE-2: a missing yes needs a person (7), and its text says which entry the answer file lacks.
func TestYesMissingNamesTheFileAndTheQuestion(t *testing.T) {
	err := agenterrors.NewErrYesMissing("agent.sign_intent", "answers.json")

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
		t.Errorf("exit = %d, want 7", sharederrors.ExitCodeFor(err))
	}
	if text := err.Error(); !strings.Contains(text, `"answers.json"`) || !strings.Contains(text, `"agent.sign_intent"`) {
		t.Errorf("text = %q, want the file and the question id", text)
	}
}
