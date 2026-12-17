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
	why := pythonEnvironmentQuestionWhy + strings.Join(run.packages, ", ")
	if len(run.packages) == 0 {
		why = pythonEnvironmentQuestionNoPackages
	}
	return sharedmodels.Question{
		ID: pythonEnvironmentQuestionPrefix + run.framework,
		Text: pythonEnvironmentQuestionStart + run.framework + pythonEnvironmentQuestionMiddle +
			compiletarget.PythonEnvironmentDirectoryOf(run.framework) + pythonEnvironmentQuestionEnd,
		Kind:    sharedmodels.QuestionKindConfirm,
		Default: sharedmodels.ConfirmAnswerNo,
		Why:     why,
	}
}

// readyMarkPathOf is the ready mark of a framework's environment, relative to the project folder.
func readyMarkPathOf(framework string) string {
	return compiletarget.PythonEnvironmentDirectoryOf(framework) + "/" + pythonReadyMarkFile
}

// readyMarkText lists the installed packages, so new pins in a later Forge make the environment again.
func readyMarkText(run productEnvironmentRun) string {
	return strings.Join(run.packages, "\n") + "\n"
}

// whyStartFailed is "" when the short start ended well. Else it says why in words, with the last line the program said.
func whyStartFailed(programPath string, version pythonVersion, result types.ProcessResult, runError error) string {
	if errors.Is(runError, context.DeadlineExceeded) {
		return "its packages did not load within " + pythonEnvironmentStartTimeout.String()
	}
	if runError != nil || version.text == "" {
		return programPath + " does not start"
	}
	if result.ExitCode == 0 {
		return ""
	}
	lastLine := compiletarget.LastNonBlankLine(string(result.Stderr))
	if result.ExitCode == pythonStartNotReadyExitCode && lastLine != "" {
		return lastLine
	}
	return "its packages do not load: " + strings.Join(strings.Fields(endOfOutput(result)), " ")
}

// notAllowedError says that the install needs a yes and how to give it.
func notAllowedError(run productEnvironmentRun) error {
	return builderrors.NewErrPythonInstallNotAllowed(run.framework, compiletarget.PythonEnvironmentDirectoryOf(run.framework),
		pythonEnvironmentQuestionPrefix+run.framework)
}

// missingPythonWithoutYes is the finder's error with both ways out: install Python, or let Forge do it with uv.
func missingPythonWithoutYes(missingPythonError error, run productEnvironmentRun) error {
	var missingError *sharederrors.ErrFrameworkRuntimeMissing
	if !errors.As(missingPythonError, &missingError) {
		return missingPythonError
	}
	waysOut := missingError.InstallCommand + ", or let Forge download it into uv's own folder: add " +
		builderrors.RecordedYesText(pythonEnvironmentQuestionPrefix+run.framework) + " and start again"
	return sharederrors.NewErrFrameworkRuntimeMissing(missingError.Framework, missingError.Reason, waysOut)
}
