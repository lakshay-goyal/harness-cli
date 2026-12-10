package execution

import (
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
)

// execAblationOutsideWorkspaceReason is why an ablation is refused in a normal project folder (S75 R36).
const execAblationOutsideWorkspaceReason = "is only allowed inside a ForgeBench task workspace"

// isDefaultConfirmYes says whether a confirm was answered yes only because yes is its default (D06).
func isDefaultConfirmYes(question sharedmodels.Question, answer sharedmodels.Answer) bool {
	if question.Kind != sharedmodels.QuestionKindConfirm || !answer.UsedDefault {
		return false
	}
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes
}

// execStatusOf is the result status: the pipeline's own status, or failed when it gave none.
func execStatusOf(pipelineResult pipelinemodels.PipelineResult) string {
	if pipelineResult.Status == "" {
		return eventadapters.ExecStatusFailed
	}
	return string(pipelineResult.Status)
}

// chooseExecError picks the error Exec returns: the pipeline's error first, then a schema mismatch (D03, R12).
func chooseExecError(pipelineError error, schemaError error) error {
	if pipelineError != nil {
		return pipelineError
	}
	return schemaError
}

// guardAblationInsideBenchWorkspace refuses an ablation when the ForgeBench workspace marker is missing (S75 R36).
func guardAblationInsideBenchWorkspace(markerExists bool) error {
	if !markerExists {
		return sharederrors.NewErrInvalidInput(execAblationFlag, execAblationOutsideWorkspaceReason)
	}
	return nil
}
