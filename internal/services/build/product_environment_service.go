package build

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// pythonReadyMarkFile is written last into an environment. Without it the environment was never finished: an install
// failed, or Forge was stopped half way. It holds the packages that were installed.
const pythonReadyMarkFile = "forge-ready.txt"

// The one question before an install. Its text is the same on every build, so the answer is found again.
const (
	pythonEnvironmentQuestionPrefix     = "python_environment."
	pythonEnvironmentQuestionStart      = "Install the Python packages of "
	pythonEnvironmentQuestionMiddle     = " into "
	pythonEnvironmentQuestionEnd        = " of this project? If this computer has no Python that fits, uv downloads Python 3.12 into its own folder too. Your system Python is not changed."
	pythonEnvironmentQuestionWhy        = "Without them Forge can build the product, but not run it. Packages: "
	pythonEnvironmentQuestionNoPackages = "The product needs no packages, only a Python that fits, and this computer has none."
)

// Steps of making an environment, as ErrPythonEnvironmentFailed names them.
const (
	pythonEnvironmentLookupStep  = "look for the Python environment"
	pythonEnvironmentDownload    = "download Python 3.12"
	pythonEnvironmentCreateStep  = "create the Python environment"
	pythonEnvironmentInstallStep = "install the Python packages"
	pythonEnvironmentStartStep   = "start the new Python environment"
	pythonEnvironmentMarkStep    = "mark the Python environment ready"
)

// Time limits of the steps. CrewAI alone brings more than a hundred packages. The start only loads them: about two
// seconds, and about seven the first time.
const (
	pythonEnvironmentCreateTimeout  = 5 * time.Minute
	pythonEnvironmentInstallTimeout = 20 * time.Minute
	pythonEnvironmentStartTimeout   = 2 * time.Minute
)

// The short start runs the embedded script without the current folder and without the user's own packages (-I), and
// ends with this exit code when a package does not work.
const (
	pythonIsolatedFlag          = "-I"
	pythonCodeFlag              = "-c"
	pythonStartNotReadyExitCode = 3
	pythonStartModuleSeparator  = ":"
	pythonFailureDetailLimit    = 600 // how much of the end of a program's output an error keeps
	pythonEnvironmentAction     = "installing the product's Python packages"
)

type productEnvironmentService struct {
	dependencies types.ProductEnvironmentDependencies
}

// NewProductEnvironmentService is the factory for ProductEnvironmentService.
func NewProductEnvironmentService(dependencies types.ProductEnvironmentDependencies) types.ProductEnvironmentService {
	if dependencies.Logger == nil {
		dependencies.Logger = slog.New(slog.DiscardHandler)
	}
	if dependencies.CurrentTime == nil {
		dependencies.CurrentTime = time.Now
	}
	if dependencies.ProgressInterval <= 0 {
		dependencies.ProgressInterval = InstallProgressInterval
	}
	return &productEnvironmentService{dependencies: dependencies}
}

// productEnvironmentRun is what the steps of one call share.
type productEnvironmentRun struct {
	framework     string
	programPath   string   // full path of the environment's python
	directoryPath string   // full path of exports/<framework>/.venv
	packages      []string // for example crewai==1.15.52; empty for plain Python without connectors
	usesUv        bool
}

// CheckProductEnvironment says whether the product can run: ready, not ready with the reason, or not allowed yet. Build,
// the load check, deploy, update and every live run ask this one function (D85).
func (service *productEnvironmentService) CheckProductEnvironment(ctx context.Context, request types.ProductEnvironmentRequest) (types.ProductEnvironment, error) {
	// 1. A build or deploy of today uses FORGE_PYTHON_COMMAND when it is set, so it must fit. A deployed product keeps
	//    the Python it was deployed with.
	if request.DeployedPython == "" {
		if err := service.dependencies.PythonFinder.CheckForcedPython(ctx, request.Framework); err != nil {
			return types.ProductEnvironment{}, err
		}
	}
	// 2. Read which packages the built product needs.
	run, err := service.newRunOfProduct(request.Framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	// 3. A product deployed with a Python outside this project's environment is checked with that Python.
	if request.DeployedPython != "" && (len(run.packages) == 0 || request.DeployedPython != run.programPath) {
		return service.checkOtherPython(ctx, run, request.DeployedPython)
	}
	// 4. Without packages any Python that fits is enough: there is no environment and no question.
	if len(run.packages) == 0 {
		return service.findPythonWithoutPackages(ctx, run)
	}
	// 5. Else the install must be finished, the Python must fit, and a short real start must load every package.
	return service.checkEnvironment(ctx, run)
}

// PrepareProductEnvironment makes sure that a build can run its product: exports/<framework>/.venv with a fitting Python
// and the packages this Forge pins.
func (service *productEnvironmentService) PrepareProductEnvironment(ctx context.Context, framework string, prompter types.Prompter) (types.ProductEnvironment, error) {
	// 1. A FORGE_PYTHON_COMMAND that does not fit stops the build, also when an environment is ready.
	if err := service.dependencies.PythonFinder.CheckForcedPython(ctx, framework); err != nil {
		return types.ProductEnvironment{}, err
	}
	// 2. Say what must be installed, and where. Without packages only a Python is needed.
	run, err := service.newRunOfToday(framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if len(run.packages) == 0 {
		return service.preparePythonWithoutPackages(ctx, run, prompter)
	}
	// 3. Keep an environment that an earlier build finished and that still works.
	environment, err := service.checkEnvironment(ctx, run)
	if err != nil || environment.Status == types.ProductEnvironmentReady {
		return environment, err
	}
	// 4. A canary or live deployment runs from this environment, so it is not changed under it.
	if err := service.guardNoActiveDeployment(); err != nil {
		return types.ProductEnvironment{}, err
	}
	// 5. Find a Python, ask once, and make the environment new.
	return service.askAndInstall(ctx, run, environment, prompter)
}

// RepairProductEnvironment makes the environment of the built product again, with the packages that product was built
// for. A deployment may run from it: it cannot run without it anyway.
func (service *productEnvironmentService) RepairProductEnvironment(ctx context.Context, framework string, prompter types.Prompter) (types.ProductEnvironment, error) {
	// 1. Nothing happens when the product is ready.
	environment, err := service.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework})
	if err != nil || environment.Status == types.ProductEnvironmentReady {
		return environment, err
	}
	// 2. Ask when nobody did yet, and install the same packages again.
	run, err := service.newRunOfProduct(framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	environment, err = service.askAndInstall(ctx, run, environment, prompter)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	// 3. Without a yes nothing was repaired, and the caller must say so.
	if environment.Status != types.ProductEnvironmentReady {
		return types.ProductEnvironment{}, notAllowedError(run)
	}
	return environment, nil
}

// AllowInstall makes sure that a yes is recorded for an install that comes later, so the person is asked before
// anything else happens.
func (service *productEnvironmentService) AllowInstall(ctx context.Context, framework string, prompter types.Prompter) error {
	if err := service.dependencies.PythonFinder.CheckForcedPython(ctx, framework); err != nil {
		return err
	}
	run, err := service.newRunOfToday(framework)
	if err != nil || len(run.packages) == 0 {
		return err
	}
	isAllowed, err := service.askOnce(run, prompter)
	if err != nil {
		return err
	}
	if !isAllowed {
		service.dependencies.Logger.Warn("python packages not allowed: no recorded yes", "framework", framework)
		return notAllowedError(run)
	}
	return nil
}

// GuardPythonCanBeUsed stops research for a framework whose Python is missing. When uv can download one, a yes is
// enough: the build downloads it later.
func (service *productEnvironmentService) GuardPythonCanBeUsed(ctx context.Context, framework string, prompter types.Prompter) error {
	_, missingPythonError := service.dependencies.PythonFinder.FindPythonFor(ctx, framework)
	if missingPythonError == nil || !canDownloadPython(missingPythonError) {
		return missingPythonError
	}
	packages, err := compiletarget.PinnedPythonPackages(framework, true) // there is no spec yet, so name every package
	if err != nil {
		return err
	}
	run := service.newRun(framework, packages)
	isAllowed, err := service.askOnce(run, prompter)
	if err != nil || isAllowed {
		return err
	}
	return missingPythonWithoutYes(missingPythonError, run)
}

// checkOtherPython checks a deployed Python that is not this project's environment: the person installed its packages
// themselves, or an older Forge deployed it. It must start and load the product's packages, in whatever version it has.
func (service *productEnvironmentService) checkOtherPython(ctx context.Context, run productEnvironmentRun, programPath string) (types.ProductEnvironment, error) {
	packageNames, err := service.packageNamesToLoad(run)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	version, reason, err := service.startOnce(ctx, programPath, packageNames)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if reason != "" {
		return service.notReady(run, reason)
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: programPath, PythonVersion: version.text, Reused: true}, nil
}

// packageNamesToLoad names the packages without a version: the framework, and the MCP client only for a product that uses
// a connector, because a person who installed the framework alone has a product that works.
func (service *productEnvironmentService) packageNamesToLoad(run productEnvironmentRun) ([]string, error) {
	frameworkVersion, err := compiletarget.FrameworkVersionOf(run.framework)
	if err != nil {
		return nil, err
	}
	usesConnectors := service.usesConnectors()
	packageNames := []string{}
	for _, packageLine := range run.packages {
		packageVersion, err := compiletarget.VersionOfPackage(packageLine)
		if err != nil {
			return nil, err
		}
		isFramework := packageVersion.Package == frameworkVersion.Package
		if packageVersion.Package != "" && (isFramework || usesConnectors) {
			packageNames = append(packageNames, packageVersion.Package)
		}
	}
	return packageNames, nil
}

// findPythonWithoutPackages is the environment of a product that needs only a Python: any one that fits.
func (service *productEnvironmentService) findPythonWithoutPackages(ctx context.Context, run productEnvironmentRun) (types.ProductEnvironment, error) {
	foundPython, err := service.dependencies.PythonFinder.FindPythonFor(ctx, run.framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	programPath, err := service.fullPathOf(run, foundPython.Path)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: programPath, PythonVersion: foundPython.Version, Reused: true}, nil
}

// preparePythonWithoutPackages finds the Python of a product without packages. Only a missing Python needs a yes.
func (service *productEnvironmentService) preparePythonWithoutPackages(ctx context.Context, run productEnvironmentRun, prompter types.Prompter) (types.ProductEnvironment, error) {
	environment, missingPythonError := service.findPythonWithoutPackages(ctx, run)
	if missingPythonError == nil || !canDownloadPython(missingPythonError) {
		return environment, missingPythonError
	}
	if err := service.GuardPythonCanBeUsed(ctx, run.framework, prompter); err != nil {
		return types.ProductEnvironment{}, err
	}
	if _, err := service.downloadPython(ctx, run); err != nil {
		return types.ProductEnvironment{}, err
	}
	return service.findPythonWithoutPackages(ctx, run)
}

// checkEnvironment is the answer for a product with packages: the environment of the project, or why it is not ready.
func (service *productEnvironmentService) checkEnvironment(ctx context.Context, run productEnvironmentRun) (types.ProductEnvironment, error) {
	reason, err := service.whyInstallIsNotFinished(run)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	version := pythonVersion{}
	if reason == "" {
		version, reason, err = service.startEnvironment(ctx, run)
		if err != nil {
			return types.ProductEnvironment{}, err
		}
	}
	if reason != "" {
		return service.notReady(run, reason)
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: run.programPath, PythonVersion: version.text, Reused: true}, nil
}

// notReady is the answer "no, because": not_ready when an install is allowed, else not_allowed.
func (service *productEnvironmentService) notReady(run productEnvironmentRun, reason string) (types.ProductEnvironment, error) {
	isAllowed, err := service.hasRecordedYes(pythonEnvironmentQuestionPrefix + run.framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	status := types.ProductEnvironmentNotAllowed
	if isAllowed {
		status = types.ProductEnvironmentNotReady
	}
	service.dependencies.Logger.Info("python environment not ready", "framework", run.framework, "status", status, "reason", reason)
	return types.ProductEnvironment{Status: status, Reason: reason}, nil
}

// askAndInstall finds a Python, asks for the one yes and makes the environment new. Without a yes it returns the answer
// of the check unchanged.
func (service *productEnvironmentService) askAndInstall(ctx context.Context, run productEnvironmentRun, checked types.ProductEnvironment, prompter types.Prompter) (types.ProductEnvironment, error) {
	foundPython, isAllowed, err := service.findPythonAndAsk(ctx, run, prompter)
	if err != nil || !isAllowed {
		return checked, err
	}
	version, err := service.installWithProgress(ctx, run, foundPython)
	if err != nil {
		service.dependencies.Logger.Error("python environment failed", "framework", run.framework, "error", err)
		return types.ProductEnvironment{}, err
	}
	service.dependencies.Logger.Info("python environment ready", "framework", run.framework, "python_version", version.text)
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: run.programPath, PythonVersion: version.text}, nil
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

// guardNoActiveDeployment refuses to change an environment a deployment runs from.
func (service *productEnvironmentService) guardNoActiveDeployment() error {
	if service.dependencies.DeploymentRepository == nil {
		return nil
	}
	return shared.GuardNoActiveDeployment(service.dependencies.DeploymentRepository, service.dependencies.Logger, pythonEnvironmentAction)
}

// newRunOfToday is the environment a build of today makes: the packages this Forge pins.
func (service *productEnvironmentService) newRunOfToday(framework string) (productEnvironmentRun, error) {
	packages, err := compiletarget.PinnedPythonPackages(framework, service.usesConnectors())
	return service.newRun(framework, packages), err
}

// newRunOfProduct is the environment of the product that was built, also when this Forge pins newer versions by now:
// the packages of its own requirements.txt. A product of an older Forge names no exact versions there, so it gets
// today's.
func (service *productEnvironmentService) newRunOfProduct(framework string) (productEnvironmentRun, error) {
	requirements, err := service.dependencies.ProjectStore.ReadFile(compiletarget.ExportDirectoryOf(framework) + "/" + compiletarget.PythonRequirementsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return service.newRunOfToday(framework)
	}
	if err != nil {
		return productEnvironmentRun{}, builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	packages, arePinned := compiletarget.ReadPinnedPackages(string(requirements))
	if !arePinned {
		return service.newRunOfToday(framework)
	}
	return service.newRun(framework, packages), nil
}

// newRun collects the paths of one environment.
func (service *productEnvironmentService) newRun(framework string, packages []string) productEnvironmentRun {
	projectDirectory := service.dependencies.ProjectStore.RootDirectory()
	_, uvError := service.dependencies.ProcessRunner.LookPath(uvProgramName)
	return productEnvironmentRun{
		framework:     framework,
		programPath:   filepath.Join(projectDirectory, filepath.FromSlash(compiletarget.PythonEnvironmentProgramOf(framework))),
		directoryPath: filepath.Join(projectDirectory, filepath.FromSlash(compiletarget.PythonEnvironmentDirectoryOf(framework))),
		packages:      packages,
		usesUv:        uvError == nil,
	}
}

// usesConnectors reports whether the project's workflow starts an MCP server. Without a spec that can be read it may
// need one, so the answer is yes.
func (service *productEnvironmentService) usesConnectors() bool {
	if service.dependencies.SpecService == nil || service.dependencies.IntentService == nil {
		return true
	}
	spec, err := service.dependencies.SpecService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return true
	}
	intent, err := service.dependencies.IntentService.GetIntent()
	if err != nil {
		return true
	}
	return definitions.UsesConnectors(spec, intent)
}

// fullPathOf turns a program name such as "python3.12" into its full path, because a deployment saves it.
func (service *productEnvironmentService) fullPathOf(run productEnvironmentRun, program string) (string, error) {
	if filepath.IsAbs(program) {
		return program, nil
	}
	programPath, err := service.dependencies.ProcessRunner.LookPath(program)
	if err != nil {
		return "", builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	return programPath, nil
}

// whyInstallIsNotFinished is "" when the environment has its python and its mark lists exactly the packages of the
// product. Else it says what is missing.
func (service *productEnvironmentService) whyInstallIsNotFinished(run productEnvironmentRun) (string, error) {
	environmentDirectory := compiletarget.PythonEnvironmentDirectoryOf(run.framework)
	hasPython, err := service.dependencies.ProjectStore.FileExists(compiletarget.PythonEnvironmentProgramOf(run.framework))
	if err != nil {
		return "", builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	if !hasPython {
		return "its packages are not installed: " + environmentDirectory + " has no Python", nil
	}
	mark, err := service.dependencies.ProjectStore.ReadFile(readyMarkPathOf(run.framework))
	if errors.Is(err, fs.ErrNotExist) {
		return "the install into " + environmentDirectory + " never finished", nil
	}
	if err != nil {
		return "", builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	if string(mark) != readyMarkText(run) {
		return environmentDirectory + " holds other package versions than " + strings.Join(run.packages, ", "), nil
	}
	return "", nil
}

// startEnvironment starts the environment's python once. It returns its version, or why the product cannot run with it.
func (service *productEnvironmentService) startEnvironment(ctx context.Context, run productEnvironmentRun) (pythonVersion, string, error) {
	allowedRange, err := pythonRangeOf(run.framework)
	if err != nil {
		return pythonVersion{}, "", err
	}
	version, reason, err := service.startOnce(ctx, run.programPath, run.packages)
	if err != nil {
		return pythonVersion{}, "", err
	}
	if version.text != "" && !allowedRange.contains(version) {
		return version, run.programPath + " is Python " + version.text + "; " + run.framework + " needs Python " + allowedRange.describe(), nil
	}
	return version, reason, nil
}

// startOnce is the short real start: the python loads every package and stops. It sends nothing: the script refuses
// every network connection, and the program gets no API key.
func (service *productEnvironmentService) startOnce(ctx context.Context, programPath string, packages []string) (pythonVersion, string, error) {
	command := []string{programPath, pythonIsolatedFlag, pythonCodeFlag, assets.PythonEnvironmentStart}
	for _, packageLine := range packages {
		packageVersion, err := compiletarget.VersionOfPackage(packageLine)
		if err != nil {
			return pythonVersion{}, "", err
		}
		command = append(command, packageLine+pythonStartModuleSeparator+packageVersion.Module)
	}
	storageDirectory := filepath.Join(service.dependencies.ProjectStore.RootDirectory(), filepath.FromSlash(compiletarget.CrewAIStorageDirectory))
	result, err := service.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command: command,
		Env:     compiletarget.QuietPythonEnvironment(service.dependencies.Environment, storageDirectory),
		Timeout: pythonEnvironmentStartTimeout,
	})
	if ctx.Err() != nil {
		return pythonVersion{}, "", ctx.Err()
	}
	version, _ := parsePythonVersion(string(result.Stdout))
	return version, whyStartFailed(programPath, version, result, err), nil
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
	err := service.runWithProgress(ctx, downloadStartText, downloadStillText, func(downloadContext context.Context) error {
		return service.runStep(downloadContext, run, pythonEnvironmentDownload, pythonDownloadArguments, pythonEnvironmentInstallTimeout)
	})
	if err != nil {
		return types.FoundPython{}, err
	}
	return service.dependencies.PythonFinder.FindPythonFor(ctx, run.framework)
}

// installWithProgress makes the environment and says before and while it runs how long and how big it is.
func (service *productEnvironmentService) installWithProgress(ctx context.Context, run productEnvironmentRun, foundPython types.FoundPython) (pythonVersion, error) {
	startText, err := installStartText(run)
	if err != nil {
		return pythonVersion{}, err
	}
	version := pythonVersion{}
	err = service.runWithProgress(ctx, startText, installStillText+run.framework, func(installContext context.Context) error {
		var makeError error
		version, makeError = service.makeEnvironment(installContext, run, foundPython)
		return makeError
	})
	return version, err
}

// makeEnvironment removes the ready mark first and writes it last, so a step that fails or is interrupted leaves an
// environment that the next build makes again.
func (service *productEnvironmentService) makeEnvironment(ctx context.Context, run productEnvironmentRun, foundPython types.FoundPython) (pythonVersion, error) {
	if err := service.dependencies.ProjectStore.DeleteFile(readyMarkPathOf(run.framework)); err != nil {
		return pythonVersion{}, builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentCreateStep, err.Error(), err)
	}
	if err := service.runStep(ctx, run, pythonEnvironmentCreateStep, createEnvironmentCommand(run, foundPython), pythonEnvironmentCreateTimeout); err != nil {
		return pythonVersion{}, err
	}
	if err := service.runStep(ctx, run, pythonEnvironmentInstallStep, installPackagesCommand(run), pythonEnvironmentInstallTimeout); err != nil {
		return pythonVersion{}, err
	}
	version, reason, err := service.startEnvironment(ctx, run)
	if err != nil {
		return pythonVersion{}, err
	}
	if reason != "" {
		return pythonVersion{}, builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentStartStep, reason, nil)
	}
	if err := service.dependencies.ProjectStore.WriteFile(readyMarkPathOf(run.framework), []byte(readyMarkText(run))); err != nil {
		return pythonVersion{}, builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentMarkStep, err.Error(), err)
	}
	return version, nil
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
		return append([]string{uvProgramName, pipName, "install", "--python", run.programPath}, run.packages...)
	}
	return append([]string{run.programPath, "-m", pipName, "install", "--disable-pip-version-check", "--no-input"}, run.packages...)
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
