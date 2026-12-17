package build

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// pythonReadyMarkFile is written last into an environment. Without it the environment was never finished: an install
// failed, or Forge was stopped half way. It holds the packages that were installed.
const pythonReadyMarkFile = "forge-ready.txt"

// The one question of PrepareProductEnvironment. Its text is the same on every build, so the answer is found again.
const (
	pythonEnvironmentQuestionPrefix = "python_environment."
	pythonEnvironmentQuestionStart  = "Install the Python packages of "
	pythonEnvironmentQuestionMiddle = " into "
	pythonEnvironmentQuestionEnd    = " of this project? If this computer has no Python that fits, uv downloads Python 3.12 too. Your system Python is not changed."
	pythonEnvironmentQuestionWhy    = "Without them Forge can build the product, but not run it. Packages: "
)

// Steps of making an environment, as ErrPythonEnvironmentFailed names them.
const (
	pythonEnvironmentLookupStep  = "look for the Python environment"
	pythonEnvironmentDownload    = "download Python 3.12"
	pythonEnvironmentCreateStep  = "create the Python environment"
	pythonEnvironmentInstallStep = "install the Python packages"
	pythonEnvironmentMarkStep    = "mark the Python environment ready"
)

// Time limits of the steps. CrewAI alone brings more than a hundred packages.
const (
	pythonEnvironmentCreateTimeout  = 5 * time.Minute
	pythonEnvironmentInstallTimeout = 20 * time.Minute
)

// pythonFailureDetailLimit is how much of the end of an installer's output an error keeps.
const pythonFailureDetailLimit = 600

// pythonEnvironmentAction names this step when an active deployment refuses it.
const pythonEnvironmentAction = "installing the product's Python packages"

type productEnvironmentService struct {
	dependencies types.ProductEnvironmentDependencies
}

// NewProductEnvironmentService is the factory for ProductEnvironmentService.
func NewProductEnvironmentService(dependencies types.ProductEnvironmentDependencies) types.ProductEnvironmentService {
	if dependencies.Logger == nil {
		dependencies.Logger = slog.New(slog.DiscardHandler)
	}
	return &productEnvironmentService{dependencies: dependencies}
}

// productEnvironmentRun is what the steps of one PrepareProductEnvironment share.
type productEnvironmentRun struct {
	framework      string
	programPath    string   // full path of the environment's python
	directoryPath  string   // full path of exports/<framework>/.venv
	pinnedPackages []string // for example crewai==1.15.52
	usesUv         bool
}

// PrepareProductEnvironment makes sure exports/<framework>/.venv holds a fitting Python and the pinned packages.
func (service *productEnvironmentService) PrepareProductEnvironment(ctx context.Context, framework string, prompter types.Prompter) (types.ProductEnvironment, error) {
	// 1. Say what must be installed, and where.
	run, err := service.newRun(framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	// 2. Keep an environment that an earlier build finished and that still works.
	environment, isReady, err := service.findReadyEnvironment(ctx, run)
	if err != nil || isReady {
		return environment, err
	}
	// 3. A canary or live deployment runs from this environment, so it is not changed under it.
	if err := service.guardNoActiveDeployment(); err != nil {
		return types.ProductEnvironment{}, err
	}
	// 4. Find a Python that fits, and install nothing without one recorded yes.
	foundPython, isAllowed, err := service.findPythonAndAsk(ctx, run, prompter)
	if err != nil || !isAllowed {
		return types.ProductEnvironment{Status: types.ProductEnvironmentNotInstalled}, err
	}
	// 5. Make the environment new, install the pinned packages into it, and mark it ready last.
	if err := service.makeEnvironment(ctx, run, foundPython); err != nil {
		service.dependencies.Logger.Error("python environment failed", "framework", framework, "error", err)
		return types.ProductEnvironment{}, err
	}
	service.dependencies.Logger.Info("python environment ready", "framework", framework, "python_version", foundPython.Version)
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: run.programPath, PythonVersion: foundPython.Version}, nil
}

// findPythonAndAsk finds the Python of a new environment and asks for the one yes. After the yes uv downloads a missing
// Python; without uv a missing Python is an error before any question. A no returns false, with the missing Python as
// the error when there was none to build on either.
func (service *productEnvironmentService) findPythonAndAsk(ctx context.Context, run productEnvironmentRun, prompter types.Prompter) (types.FoundPython, bool, error) {
	foundPython, missingPythonError := service.dependencies.PythonFinder.FindPythonFor(ctx, run.framework)
	if missingPythonError != nil && !canDownloadPython(missingPythonError) {
		return types.FoundPython{}, false, missingPythonError
	}
	isAllowed, err := service.askOnce(run, prompter)
	if err != nil {
		return types.FoundPython{}, false, err
	}
	if !isAllowed {
		service.dependencies.Logger.Info("python environment not installed: no recorded yes", "framework", run.framework)
		return types.FoundPython{}, false, missingPythonError
	}
	if missingPythonError != nil {
		foundPython, err = service.downloadPython(ctx, run)
	}
	return foundPython, true, err
}

// PrepareEnvironmentOfIntent prepares the environment of the framework a contract names. Without the service, or for a
// framework that does not run on Python, there is nothing to prepare.
func PrepareEnvironmentOfIntent(ctx context.Context, environmentService types.ProductEnvironmentService, intent *intakemodels.IntentContract, prompter types.Prompter) error {
	if environmentService == nil {
		return nil
	}
	framework, err := intake.FrameworkOf(intent)
	if err != nil {
		return err
	}
	if !intake.IsPythonFamilyFramework(framework) {
		return nil
	}
	_, err = environmentService.PrepareProductEnvironment(ctx, framework, prompter)
	return err
}

// AskBeforeBuild is PrepareEnvironmentOfIntent for a caller that holds a prompter. It runs before Build, which asks
// nobody, so the packages are there for Build's load check.
func AskBeforeBuild(ctx context.Context, environmentService types.ProductEnvironmentService, intentService types.IntentService, prompter types.Prompter) error {
	if environmentService == nil {
		return nil
	}
	intent, err := intentService.GetIntent()
	if err != nil {
		return err
	}
	return PrepareEnvironmentOfIntent(ctx, environmentService, intent, prompter)
}

// guardNoActiveDeployment refuses to change an environment a deployment runs from.
func (service *productEnvironmentService) guardNoActiveDeployment() error {
	if service.dependencies.DeploymentRepository == nil {
		return nil
	}
	return shared.GuardNoActiveDeployment(service.dependencies.DeploymentRepository, service.dependencies.Logger, pythonEnvironmentAction)
}

// newRun collects the pinned packages and the paths of one environment.
func (service *productEnvironmentService) newRun(framework string) (productEnvironmentRun, error) {
	pinnedPackages, err := compiletarget.PinnedPythonPackages(framework)
	if err != nil {
		return productEnvironmentRun{}, err
	}
	projectDirectory := service.dependencies.ProjectStore.RootDirectory()
	_, uvError := service.dependencies.ProcessRunner.LookPath(uvProgramName)
	return productEnvironmentRun{
		framework:      framework,
		programPath:    filepath.Join(projectDirectory, filepath.FromSlash(compiletarget.PythonEnvironmentProgramOf(framework))),
		directoryPath:  filepath.Join(projectDirectory, filepath.FromSlash(compiletarget.PythonEnvironmentDirectoryOf(framework))),
		pinnedPackages: pinnedPackages,
		usesUv:         uvError == nil,
	}, nil
}

// findReadyEnvironment returns the environment when its mark names today's pins, its Python starts and fits, and every
// pinned package is still installed. Anything else is made again.
func (service *productEnvironmentService) findReadyEnvironment(ctx context.Context, run productEnvironmentRun) (types.ProductEnvironment, bool, error) {
	isMarked, err := service.hasReadyMark(run)
	if err != nil || !isMarked {
		return types.ProductEnvironment{}, false, err
	}
	version, fits, err := service.environmentVersion(ctx, run)
	if err != nil || !fits {
		return types.ProductEnvironment{}, false, err
	}
	if err := service.checkPackagesInstalled(ctx, run); err != nil {
		return types.ProductEnvironment{}, false, ctx.Err()
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: run.programPath, PythonVersion: version.text, Reused: true}, true, nil
}

// hasReadyMark reports whether the environment's python exists and its mark lists exactly today's pinned packages.
func (service *productEnvironmentService) hasReadyMark(run productEnvironmentRun) (bool, error) {
	for _, relativePath := range []string{compiletarget.PythonEnvironmentProgramOf(run.framework), readyMarkPathOf(run.framework)} {
		exists, err := service.dependencies.ProjectStore.FileExists(relativePath)
		if err != nil {
			return false, builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentLookupStep, err.Error(), err)
		}
		if !exists {
			return false, nil
		}
	}
	mark, err := service.dependencies.ProjectStore.ReadFile(readyMarkPathOf(run.framework))
	if err != nil {
		return false, builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	return string(mark) == readyMarkText(run), nil
}

// environmentVersion asks the environment's python for its version and says whether the framework runs on it.
func (service *productEnvironmentService) environmentVersion(ctx context.Context, run productEnvironmentRun) (pythonVersion, bool, error) {
	allowedRange, err := pythonRangeOf(run.framework)
	if err != nil {
		return pythonVersion{}, false, err
	}
	result, err := service.runProgram(ctx, []string{run.programPath, pythonVersionFlag}, pythonProbeTimeout)
	if ctx.Err() != nil {
		return pythonVersion{}, false, ctx.Err()
	}
	if err != nil || result.ExitCode != 0 {
		return pythonVersion{}, false, nil //nolint:nilerr // a python that does not start is a broken environment, which is made again
	}
	version, isReadable := parsePythonVersion(string(result.Stdout))
	return version, isReadable && allowedRange.contains(version), nil
}

// askOnce returns the recorded yes, else asks. Every answer is recorded; a no is asked again on the next build.
func (service *productEnvironmentService) askOnce(run productEnvironmentRun, prompter types.Prompter) (bool, error) {
	question := pythonEnvironmentQuestion(run)
	isRecorded, err := service.hasRecordedYes(question.ID)
	if err != nil || isRecorded {
		return isRecorded, err
	}
	if prompter == nil {
		return false, nil
	}
	answer, err := prompter.Ask(question)
	var inputClosedError *sharederrors.ErrPromptInputClosed
	if errors.As(err, &inputClosedError) {
		return false, nil // nobody is there to say yes
	}
	if err != nil {
		return false, err
	}
	decision := sharedmodels.ConfigDecision{ID: question.ID, Question: question.Text, Values: answer.Values}
	if err := service.dependencies.Config.RecordDecision(decision); err != nil {
		return false, err
	}
	return isConfirmYes(answer.Values), nil
}

// hasRecordedYes reports whether the last recorded answer to the question is yes.
func (service *productEnvironmentService) hasRecordedYes(questionID string) (bool, error) {
	config, err := service.dependencies.Config.LoadConfig()
	if err != nil {
		return false, err
	}
	isYes := false
	for _, decision := range config.Decisions {
		if decision.ID == questionID {
			isYes = isConfirmYes(decision.Values)
		}
	}
	return isYes, nil
}

// downloadPython lets uv download Python 3.12 into uv's own folder, then asks the finder again.
func (service *productEnvironmentService) downloadPython(ctx context.Context, run productEnvironmentRun) (types.FoundPython, error) {
	if err := service.runStep(ctx, run, pythonEnvironmentDownload, pythonDownloadArguments, pythonEnvironmentInstallTimeout); err != nil {
		return types.FoundPython{}, err
	}
	return service.dependencies.PythonFinder.FindPythonFor(ctx, run.framework)
}

// makeEnvironment removes the ready mark first and writes it last, so a step that fails or is interrupted leaves an
// environment that the next build makes again.
func (service *productEnvironmentService) makeEnvironment(ctx context.Context, run productEnvironmentRun, foundPython types.FoundPython) error {
	if err := service.dependencies.ProjectStore.DeleteFile(readyMarkPathOf(run.framework)); err != nil {
		return builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentCreateStep, err.Error(), err)
	}
	if err := service.runStep(ctx, run, pythonEnvironmentCreateStep, createEnvironmentCommand(run, foundPython), pythonEnvironmentCreateTimeout); err != nil {
		return err
	}
	if err := service.runStep(ctx, run, pythonEnvironmentInstallStep, installPackagesCommand(run), pythonEnvironmentInstallTimeout); err != nil {
		return err
	}
	if err := service.checkPackagesInstalled(ctx, run); err != nil {
		return err
	}
	if err := service.dependencies.ProjectStore.WriteFile(readyMarkPathOf(run.framework), []byte(readyMarkText(run))); err != nil {
		return builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentMarkStep, err.Error(), err)
	}
	return nil
}

// checkPackagesInstalled lists the packages of the environment and checks that every pin is there.
func (service *productEnvironmentService) checkPackagesInstalled(ctx context.Context, run productEnvironmentRun) error {
	result, runError := service.runProgram(ctx, listPackagesCommand(run), pythonProbeTimeout)
	if err := environmentStepError(ctx, run, pythonEnvironmentInstallStep, result, runError); err != nil {
		return err
	}
	installedPackages := strings.Fields(strings.ToLower(string(result.Stdout)))
	for _, pinnedPackage := range run.pinnedPackages {
		if !containsText(installedPackages, pinnedPackage) {
			return builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentInstallStep, pinnedPackage+" is not installed", nil)
		}
	}
	return nil
}

// runStep runs one program of a step and turns a failure into ErrPythonEnvironmentFailed with what it printed.
func (service *productEnvironmentService) runStep(ctx context.Context, run productEnvironmentRun, step string, command []string, timeout time.Duration) error {
	result, err := service.runProgram(ctx, command, timeout)
	return environmentStepError(ctx, run, step, result, err)
}

// runProgram starts a program that never sees PYTHONPATH, VIRTUAL_ENV or an API key.
func (service *productEnvironmentService) runProgram(ctx context.Context, command []string, timeout time.Duration) (types.ProcessResult, error) {
	return service.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command: command,
		Env:     compiletarget.WithoutForeignPythonVariables(service.dependencies.Environment),
		Timeout: timeout,
	})
}

// createEnvironmentCommand makes an empty environment with the Python that was found. --clear removes a broken one.
func createEnvironmentCommand(run productEnvironmentRun, foundPython types.FoundPython) []string {
	if run.usesUv {
		return []string{uvProgramName, "venv", "--clear", "--python", foundPython.Path, run.directoryPath}
	}
	return []string{foundPython.Path, "-m", "venv", "--clear", run.directoryPath}
}

// installPackagesCommand installs the pinned packages into the environment and nowhere else.
func installPackagesCommand(run productEnvironmentRun) []string {
	if run.usesUv {
		return append([]string{uvProgramName, pipName, "install", "--python", run.programPath}, run.pinnedPackages...)
	}
	return append([]string{run.programPath, "-m", pipName, "install", "--disable-pip-version-check", "--no-input"}, run.pinnedPackages...)
}

// listPackagesCommand prints the installed packages as name==version lines.
func listPackagesCommand(run productEnvironmentRun) []string {
	if run.usesUv {
		return []string{uvProgramName, pipName, "freeze", "--python", run.programPath}
	}
	return []string{run.programPath, "-m", pipName, "freeze", "--disable-pip-version-check"}
}
