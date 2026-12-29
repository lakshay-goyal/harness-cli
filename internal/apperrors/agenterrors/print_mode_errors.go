package agenterrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrQuestionNotAnswered means `forge -p` had a question that nobody answered, so a person is needed.
type ErrQuestionNotAnswered struct {
	QuestionText string
	Err          error // why there is no answer; it names the question's id
}

// NewErrQuestionNotAnswered creates an ErrQuestionNotAnswered.
func NewErrQuestionNotAnswered(questionText string, err error) error {
	return &ErrQuestionNotAnswered{QuestionText: questionText, Err: err}
}

func (e *ErrQuestionNotAnswered) Error() string {
	return fmt.Sprintf("nobody answered the question %q: %v", e.QuestionText, e.Err)
}

func (e *ErrQuestionNotAnswered) Unwrap() error     { return e.Err }
func (e *ErrQuestionNotAnswered) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrQuestionNotAnswered) ErrorCode() string { return "question_not_answered" }

// ErrYesMissing means the work stopped at a question that needs a yes, and the answer file does not give one.
type ErrYesMissing struct {
	QuestionID string
	Path       string
}

// NewErrYesMissing creates an ErrYesMissing.
func NewErrYesMissing(questionID string, path string) error {
	return &ErrYesMissing{QuestionID: questionID, Path: path}
}

func (e *ErrYesMissing) Error() string {
	return fmt.Sprintf("answer file %q has no answer for question %q, and without one Forge takes no", e.Path, e.QuestionID)
}

func (e *ErrYesMissing) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrYesMissing) ErrorCode() string { return "yes_missing" }

// ErrStageNotFinished means the last call of a stage tool in a `forge -p` turn failed or ended blocked, although the
// agent then wrote an answer.
type ErrStageNotFinished struct {
	Stage        string
	ToolName     string
	Reason       string
	ToolExitCode int // the exit code of the tool's error; 0 when it had none
}

// NewErrStageNotFinished creates an ErrStageNotFinished.
func NewErrStageNotFinished(stage string, toolName string, reason string, toolExitCode int) error {
	return &ErrStageNotFinished{Stage: stage, ToolName: toolName, Reason: reason, ToolExitCode: toolExitCode}
}

func (e *ErrStageNotFinished) Error() string {
	return fmt.Sprintf("the %s stage did not finish: %s: %s", e.Stage, e.ToolName, e.Reason)
}

// ExitCode is the exit code of the tool's error, and an internal error when the tool gave none.
func (e *ErrStageNotFinished) ExitCode() int {
	if e.ToolExitCode == sharederrors.ExitCodeSuccess {
		return sharederrors.ExitCodeInternalError
	}
	return e.ToolExitCode
}

func (e *ErrStageNotFinished) ErrorCode() string { return "agent_stage_not_finished" }
