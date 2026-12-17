package build

import (
	"context"
	"errors"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// canDownloadPython reports whether the only problem is a missing Python that uv can download. A
// FORGE_PYTHON_COMMAND that does not fit, or a computer without uv, needs the user.
func canDownloadPython(err error) bool {
	var missingError *sharederrors.ErrFrameworkRuntimeMissing
	return errors.As(err, &missingError) && missingError.InstallCommand == pythonDownloadCommand
}

// isConfirmYes reports whether an answer is exactly yes.
func isConfirmYes(values []string) bool {
	return len(values) == 1 && values[0] == sharedmodels.ConfirmAnswerYes
}

// environmentStepError is nil when the program exited with 0. A cancelled build comes back as the context's error.
func environmentStepError(ctx context.Context, run productEnvironmentRun, step string, result types.ProcessResult, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return builderrors.NewErrPythonEnvironmentFailed(run.framework, step, err.Error(), err)
	}
	if result.ExitCode != 0 {
		return builderrors.NewErrPythonEnvironmentFailed(run.framework, step, endOfOutput(result), nil)
	}
	return nil
}

// endOfOutput returns the end of what a failed program printed, where installers say what went wrong. Python's venv
// module prints its advice to stdout, so stdout counts when stderr is empty.
func endOfOutput(result types.ProcessResult) string {
	output := strings.TrimSpace(string(result.Stderr))
	if output == "" {
		output = strings.TrimSpace(string(result.Stdout))
	}
	characters := []rune(output)
	if len(characters) > pythonFailureDetailLimit {
		characters = characters[len(characters)-pythonFailureDetailLimit:]
	}
	return string(characters)
}

// pythonEnvironmentQuestion is the one question before anything is installed. Its default is no.
func pythonEnvironmentQuestion(run productEnvironmentRun) sharedmodels.Question {
	return sharedmodels.Question{
		ID: pythonEnvironmentQuestionPrefix + run.framework,
		Text: pythonEnvironmentQuestionStart + run.framework + pythonEnvironmentQuestionMiddle +
			compiletarget.PythonEnvironmentDirectoryOf(run.framework) + pythonEnvironmentQuestionEnd,
		Kind:    sharedmodels.QuestionKindConfirm,
		Default: sharedmodels.ConfirmAnswerNo,
		Why:     pythonEnvironmentQuestionWhy + strings.Join(run.pinnedPackages, ", "),
	}
}

// readyMarkPathOf is the ready mark of a framework's environment, relative to the project folder.
func readyMarkPathOf(framework string) string {
	return compiletarget.PythonEnvironmentDirectoryOf(framework) + "/" + pythonReadyMarkFile
}

// readyMarkText lists the installed packages, so new pins in a later Forge make the environment again.
func readyMarkText(run productEnvironmentRun) string {
	return strings.Join(run.pinnedPackages, "\n") + "\n"
}

// containsText reports whether a list holds exactly this text.
func containsText(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}
