package build

import (
	"context"
	"errors"
	"path"
	"strconv"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// guardInstallUsesNoLink refuses to install when the environment or a folder above it in the project is a link: an
// install empties its folder first, and those files would not be ours. Without a link between them the environment is
// inside the real project folder. An environment that is ready may be a link, because using it changes nothing.
func (service *productEnvironmentService) guardInstallUsesNoLink(run productEnvironmentRun, reason string) error {
	return service.guardFolderInstallUsesNoLink(run.framework, compiletarget.PythonEnvironmentDirectoryOf(run.framework), reason)
}

// guardFolderInstallUsesNoLink refuses an install whose folder or a parent folder in the project is a link.
func (service *productEnvironmentService) guardFolderInstallUsesNoLink(framework string, installDirectory string, reason string) error {
	projectStore := storage.AsLinkCheckingFileStore(service.dependencies.ProjectStore)
	for folder := installDirectory; folder != "."; folder = path.Dir(folder) {
		isLink, err := projectStore.IsSymbolicLink(folder)
		if err != nil {
			return builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentLookupStep, err.Error(), err)
		}
		if isLink {
			service.dependencies.Logger.Warn("packages not installed: a folder is a link", "framework", framework, "link", folder)
			return builderrors.NewErrPythonEnvironmentIsLink(framework, installDirectory, folder, reason)
		}
	}
	return nil
}

// guardLaterInstallUsesNoLink refuses an update early when a folder is a link and its environment is not ready: the
// update would have to install into it, after everything else was paid for.
func (service *productEnvironmentService) guardLaterInstallUsesNoLink(ctx context.Context, framework string) error {
	run, err := service.newRunOfProduct(framework)
	if err != nil {
		return err
	}
	if service.guardInstallUsesNoLink(run, "") == nil {
		return nil
	}
	environment, err := service.checkEnvironment(ctx, run)
	if err != nil || environment.Status == types.ProductEnvironmentReady {
		return err
	}
	return service.guardInstallUsesNoLink(run, environment.Reason)
}

// folderIsForges reports whether an install may empty the environment folder: it is not there, Forge made it, or a
// person said yes to emptying it.
func (service *productEnvironmentService) folderIsForges(framework string) (bool, error) {
	ownMarks := []string{compiletarget.PythonOwnerMarkOf(framework), compiletarget.PythonReadyMarkOf(framework)}
	hasMark, err := service.hasAnyPath(framework, ownMarks)
	if err != nil || hasMark {
		return hasMark, err
	}
	// A store in memory knows files and no folders, so the python counts too.
	folderPaths := []string{compiletarget.PythonEnvironmentDirectoryOf(framework), compiletarget.PythonEnvironmentProgramOf(framework)}
	isThere, err := service.hasAnyPath(framework, folderPaths)
	return !isThere, err
}

// hasAnyPath reports whether one of the paths is in the project.
func (service *productEnvironmentService) hasAnyPath(framework string, paths []string) (bool, error) {
	for _, path := range paths {
		isThere, err := service.dependencies.ProjectStore.FileExists(path)
		if err != nil {
			return false, builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentLookupStep, err.Error(), err)
		}
		if isThere {
			return true, nil
		}
	}
	return false, nil
}

// guardFolderMayBeEmptied is the last look before an install empties the folder. The person may have made one while the
// question was open.
func (service *productEnvironmentService) guardFolderMayBeEmptied(framework string) error {
	isForges, err := service.folderIsForges(framework)
	if err != nil || isForges {
		return err
	}
	service.dependencies.Logger.Warn("python environment not installed: Forge did not make its folder", "framework", framework)
	return builderrors.NewErrPythonEnvironmentNotForges(framework, compiletarget.PythonEnvironmentDirectoryOf(framework))
}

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

// packagesNotAddedError is the failed step of a repair that kept the folder. A stop comes back unchanged.
func packagesNotAddedError(run productEnvironmentRun, err error) error {
	var failedError *builderrors.ErrPythonEnvironmentFailed
	if !errors.As(err, &failedError) {
		return err
	}
	return builderrors.NewErrPythonPackagesNotAdded(run.framework, compiletarget.PythonEnvironmentDirectoryOf(run.framework),
		failedError.Detail, failedError.Err)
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
func pythonEnvironmentQuestion(run productEnvironmentRun) (sharedmodels.Question, error) {
	megabytes, err := installSizeOf(run)
	if err != nil {
		return sharedmodels.Question{}, err
	}
	why := pythonEnvironmentQuestionWhy + strings.Join(run.packages, ", ")
	if len(run.packages) == 0 {
		why = pythonEnvironmentQuestionNoPackages
	} else if megabytes > 0 {
		why += " (about " + strconv.Itoa(megabytes) + " MB)"
	}
	return sharedmodels.Question{
		ID: pythonEnvironmentQuestionPrefix + run.framework,
		Text: pythonEnvironmentQuestionStart + run.framework + pythonEnvironmentQuestionMiddle +
			compiletarget.PythonEnvironmentDirectoryOf(run.framework) + pythonEnvironmentQuestionEnd,
		Kind:    sharedmodels.QuestionKindConfirm,
		Default: sharedmodels.ConfirmAnswerNo,
		Why:     why,
	}, nil
}

// pythonFolderQuestion is the same question for a folder that Forge did not make. It says first what gets lost.
func pythonFolderQuestion(run productEnvironmentRun) (sharedmodels.Question, error) {
	question, err := pythonEnvironmentQuestion(run)
	question.ID = pythonEnvironmentFolderQuestionPrefix + run.framework
	question.Text = compiletarget.PythonEnvironmentDirectoryOf(run.framework) + pythonFolderQuestionStart + question.Text
	return question, err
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

// whyNoticeFails is "" when the notice of a failed run can be sent, or when nothing of the product sends one.
func whyNoticeFails(result types.ProcessResult) string {
	problem, isNotice := strings.CutPrefix(compiletarget.LastNonBlankLine(string(result.Stdout)), pythonStartNoticeLine)
	if !isNotice {
		return ""
	}
	return problem + pythonNoticeFailsEnd
}

// notAllowedError says that the install needs a yes and how to give it.
func notAllowedError(run productEnvironmentRun) error {
	return builderrors.NewErrPythonInstallNotAllowed(run.framework, compiletarget.PythonEnvironmentDirectoryOf(run.framework),
		pythonEnvironmentQuestionPrefix+run.framework, installAgainRoute(run.isDeployed))
}

// installAgainRoute names how to be asked about the install again: by an update for a deployed product, else by a build.
func installAgainRoute(isDeployed bool) string {
	if isDeployed {
		return builderrors.InstallAgainByUpdateRoute
	}
	return builderrors.InstallAgainByBuildRoute
}

// The chat routes that run the step again which asks about the Python download.
const (
	researchAgainRoute = "run the research again (run_research)"
	buildAgainRoute    = "build again (run_build)"
)

// missingPythonWithoutYes is the finder's error with both ways out: install Python, or let Forge do it with uv.
// againRoute runs the step that asked again, so the person can answer yes there.
func missingPythonWithoutYes(missingPythonError error, run productEnvironmentRun, againRoute string) error {
	var missingError *sharederrors.ErrFrameworkRuntimeMissing
	if !errors.As(missingPythonError, &missingError) {
		return missingPythonError
	}
	waysOut := missingError.InstallCommand + ", or let Forge download it into uv's own folder: ask Forge in the chat to " + againRoute +
		" and answer yes when it asks; " + builderrors.HeadlessYesText(pythonEnvironmentQuestionPrefix+run.framework)
	return sharederrors.NewErrFrameworkRuntimeMissing(missingError.Framework, missingError.Reason, waysOut)
}
