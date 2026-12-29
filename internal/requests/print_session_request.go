package requests

import (
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/validators"
)

// StandardInputMark stands for stdin where `forge -p` takes a prompt or an answer file.
const StandardInputMark = "-"

// answersFlagField is the flag named in ErrInvalidInput for the answers.
const answersFlagField = "--answers"

// PrintSessionRequest is the input of `forge -p`.
type PrintSessionRequest struct {
	Prompt      string // the prompt, or StandardInputMark to read it from stdin
	HasAnswers  bool   // --answers was given
	AnswersPath string // the answer file, or StandardInputMark for one answer per line on stdin
	AsJSON      bool   // print one JSON object at the end
}

// Validate checks that stdin has one job: it gives the prompt or the answers. The agent service checks the prompt text.
func (request PrintSessionRequest) Validate() error {
	if !request.HasAnswers {
		return nil
	}
	if err := validators.RequireNotBlank(answersFlagField, request.AnswersPath); err != nil {
		return err
	}
	if request.Prompt == StandardInputMark && request.AnswersPath == StandardInputMark {
		return sharederrors.NewErrInvalidInput(answersFlagField, "stdin already gives the prompt (-p -); pass the answers in a file")
	}
	return nil
}
