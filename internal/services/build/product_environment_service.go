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

// The one question before an install. Its answer is found again by its id.
const (
	pythonInstallArgument                 = "install"
	pythonEnvironmentQuestionPrefix       = "python_environment."
	pythonEnvironmentFolderQuestionPrefix = "python_environment_folder."
	pythonEnvironmentQuestionStart        = "Install the Python packages of "
	pythonEnvironmentQuestionMiddle       = " into "
	pythonEnvironmentQuestionEnd          = " of this project? If this computer has no Python that fits, uv downloads Python 3.12 into its own folder too, about 75 MB more. Your system Python is not changed."
	pythonEnvironmentQuestionWhy          = "Without them Forge can build the product, but not run it. Packages: "
	pythonEnvironmentQuestionNoPackages   = "The product needs no packages, only a Python that fits, and this computer has none."
	pythonFolderQuestionStart             = " is emptied first, with everything in it, and Forge did not make that folder. "
)

// pythonOwnerMarkText is what a person reads in the owner mark.
const pythonOwnerMarkText = "Forge made this folder and empties it when packages must be installed again. Keep no files of your own here.\n"

// Steps of making an environment, as ErrPythonEnvironmentFailed names them.
const (
	pythonEnvironmentLookupStep  = "look for the Python environment"
	pythonEnvironmentDownload    = "download Python 3.12"
	pythonEnvironmentCreateStep  = "create the Python environment"
	pythonEnvironmentInstallStep = "install the Python packages"
	pythonEnvironmentAddStep     = "add the missing Python packages"
	pythonEnvironmentStartStep   = "start the new Python environment"
	pythonEnvironmentMarkStep    = "mark the Python environment ready"
	pythonInstallStartsReason    = "the install starts now"
)

// Time limits of the steps. CrewAI alone brings more than a hundred packages. The start only loads them: about two
// seconds, and about seven the first time.
const (
	pythonEnvironmentCreateTimeout  = 5 * time.Minute
	pythonEnvironmentInstallTimeout = 20 * time.Minute
	pythonEnvironmentStartTimeout   = 2 * time.Minute
)

// uvKeepsToItself stops uv from linking a downloaded Python into ~/.local/bin and, on Windows, from writing it into the
// registry: both are outside uv's own folder. An older uv that does not know a variable ignores it.
var uvKeepsToItself = []string{"UV_PYTHON_INSTALL_BIN=0", "UV_PYTHON_INSTALL_REGISTRY=0"}

// The short start runs the embedded script without the current folder and without the user's own packages (-I), and
// ends with this exit code when a package does not work.
const (
	pythonIsolatedFlag          = "-I"
	pythonCodeFlag              = "-c"
	pythonStartNotReadyExitCode = 3
	pythonStartModuleSeparator  = ":"
	pythonStartLateArgument     = "--late="   // a package an AI step loads late
	pythonStartNoticeArgument   = "--notice=" // a package that only the notice of a failed run needs
	pythonStartNoticeLine       = "notice: "  // how the script says that such a package does not work
	pythonNoticeFailsEnd        = ", so the notice of a failed run cannot be sent"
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
	if dependencies.StartEnvironment == nil {
		dependencies.StartEnvironment = dependencies.Environment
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
	needs         productNeeds
	isDeployed    bool // the product runs already: what only its failure notice needs cannot stop it
	worksAlready  bool // a repair adds what is missing and does not empty the folder
	usesUv        bool
}

// productNeeds is what the workflow does with its packages.
type productNeeds struct {
	nodesUseConnectors bool // a node starts an MCP server
	usesConnectors     bool // a node does, or the notice of a failed run
	callsAModel        bool // an llm or agent node
}

// pythonStart is what one short start of a Python said.
type pythonStart struct {
	version pythonVersion
	reason  string // why the product cannot run with it; "" when it can
	warning string // why the notice of a failed run cannot be sent; "" when it can
}

// CheckProductEnvironment says whether the product can run: ready, not ready with the reason, or not allowed yet. Build,
// the load check, deploy, update and every live run ask this one function (D85).
func (service *productEnvironmentService) CheckProductEnvironment(ctx context.Context, request types.ProductEnvironmentRequest) (types.ProductEnvironment, error) {
	if request.Framework == agentSDKFrameworkName {
		environment, err := service.checkAgentSDKEnvironment(ctx)
		return environment, buildCancelledWhenContextEnded(ctx, err)
	}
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
	run.isDeployed = request.DeployedPython != ""
	if run.isDeployed && (len(run.packages) == 0 || request.DeployedPython != run.programPath) {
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
	if framework == agentSDKFrameworkName {
		environment, err := service.prepareAgentSDKEnvironment(ctx, prompter)
		return environment, buildCancelledWhenContextEnded(ctx, err)
	}
	// 1. A FORGE_PYTHON_COMMAND that does not fit stops the build, also when an environment is ready.
	if err := service.dependencies.PythonFinder.CheckForcedPython(ctx, framework); err != nil {
		return types.ProductEnvironment{}, buildCancelledWhenContextEnded(ctx, err)
	}
	// 2. Say what must be installed, and where. Without packages only a Python is needed.
	run, err := service.newRunOfToday(framework)
	if err != nil {
		return types.ProductEnvironment{}, buildCancelledWhenContextEnded(ctx, err)
	}
	if len(run.packages) == 0 {
		environment, err := service.preparePythonWithoutPackages(ctx, run, prompter)
		return environment, buildCancelledWhenContextEnded(ctx, err)
	}
	// 3. Keep an environment that an earlier build finished and that still works.
	environment, err := service.checkEnvironment(ctx, run)
	if err != nil || environment.Status == types.ProductEnvironmentReady {
		return environment, buildCancelledWhenContextEnded(ctx, err)
	}
	// 4. A canary or live deployment runs from this environment, so it is not changed under it.
	if err := service.guardNoActiveDeployment(); err != nil {
		return types.ProductEnvironment{}, buildCancelledWhenContextEnded(ctx, err)
	}
	// 5. Find a Python, ask once, and make the environment new.
	environment, err = service.askAndInstall(ctx, run, environment, prompter)
	return environment, buildCancelledWhenContextEnded(ctx, err)
}

// RepairProductEnvironment makes the environment of the built product again, with the packages that product was built
// for. A deployment may run from it: either it cannot run without the repair, or the repair only adds to it.
func (service *productEnvironmentService) RepairProductEnvironment(ctx context.Context, framework string, prompter types.Prompter) (types.ProductEnvironment, error) {
	// 1. Nothing happens when the product is ready.
	environment, err := service.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework})
	if err != nil || environment.Status == types.ProductEnvironmentReady {
		return environment, buildCancelledWhenContextEnded(ctx, err)
	}
	run, err := service.newRunOfProduct(framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	// 2. A deployed product that works is not taken apart: it only gets the package that its failure notice lacks.
	run.worksAlready, err = service.worksAsDeployed(ctx, run)
	if err != nil {
		return types.ProductEnvironment{}, buildCancelledWhenContextEnded(ctx, err)
	}
	// 3. Ask when nobody did yet, and install the same packages again.
	environment, err = service.askAndInstall(ctx, run, environment, prompter)
	if err != nil {
		return types.ProductEnvironment{}, buildCancelledWhenContextEnded(ctx, err)
	}
	// 4. Without a yes nothing was repaired, and the caller must say so.
	if environment.Status != types.ProductEnvironmentReady {
		return types.ProductEnvironment{}, notAllowedError(run)
	}
	return environment, nil
}

// AllowInstall makes sure that a yes is recorded for an install that comes later, so the person is asked before
// anything else happens.
func (service *productEnvironmentService) AllowInstall(ctx context.Context, framework string, prompter types.Prompter) error {
	if framework == agentSDKFrameworkName {
		return service.allowAgentSDKInstall(prompter)
	}
	if err := service.dependencies.PythonFinder.CheckForcedPython(ctx, framework); err != nil {
		return err
	}
	run, err := service.newRunOfToday(framework)
	if err != nil || len(run.packages) == 0 {
		return err
	}
	if err := service.guardLaterInstallUsesNoLink(ctx, framework); err != nil {
		return err
	}
	isAllowed, err := service.askToInstall(run, prompter)
	if err != nil {
		return err
	}
	if !isAllowed {
		service.dependencies.Logger.Warn("python packages not allowed: no recorded yes", "framework", framework)
		return notAllowedError(run)
	}
	return nil
}

// allowAgentSDKInstall asks the Agent SDK install question once and refuses a recorded no.
func (service *productEnvironmentService) allowAgentSDKInstall(prompter types.Prompter) error {
	if err := service.guardFolderInstallUsesNoLink(agentSDKFrameworkName, agentSDKInstallDirectory, ""); err != nil {
		return err
	}
	question := service.agentSDKInstallQuestion()
	if isAllowed, err := service.hasRecordedYes(question.ID); err != nil || isAllowed {
		return err
	}
	isAllowed, err := service.ask(question, prompter)
	if err != nil {
		return err
	}
	if !isAllowed {
		return builderrors.NewErrPythonInstallNotAllowed(agentSDKFrameworkName, compiletarget.ExportDirectoryOf(agentSDKFrameworkName), question.ID,
			builderrors.InstallAgainByBuildRoute)
	}
	return nil
}

// GuardPythonCanBeUsed stops research for a framework whose Python is missing. When uv can download one, a yes is
// enough: the build downloads it later.
func (service *productEnvironmentService) GuardPythonCanBeUsed(ctx context.Context, framework string, prompter types.Prompter) error {
	return service.guardPythonCanBeUsedIn(ctx, framework, prompter, researchAgainRoute)
}

// guardPythonCanBeUsedIn is GuardPythonCanBeUsed for one step; againRoute says how to run that step again in the chat.
func (service *productEnvironmentService) guardPythonCanBeUsedIn(ctx context.Context, framework string, prompter types.Prompter, againRoute string) error {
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
	return missingPythonWithoutYes(missingPythonError, run, againRoute)
}

// checkOtherPython checks a deployed Python that is not this project's environment: the person installed its packages
// themselves, or an older Forge deployed it. It must start and load the product's packages, in whatever version it has.
func (service *productEnvironmentService) checkOtherPython(ctx context.Context, run productEnvironmentRun, programPath string) (types.ProductEnvironment, error) {
	run.packages = packageNamesOf(run.packages)
	start, err := service.startOnce(ctx, run, programPath)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if start.reason != "" {
		return service.notReady(run, start.reason)
	}
	return service.logReusedEnvironment(run.framework, readyEnvironment(programPath, start)), nil
}

// packageNamesOf names the packages without their versions: the person installed them, so any version counts.
func packageNamesOf(packages []string) []string {
	packageNames := []string{}
	for _, packageLine := range packages {
		packageNames = append(packageNames, compiletarget.NameOfPackage(packageLine))
	}
	return packageNames
}

// logReusedEnvironment logs a ready environment that was already there, and returns it.
func (service *productEnvironmentService) logReusedEnvironment(framework string, environment types.ProductEnvironment) types.ProductEnvironment {
	if environment.Reused {
		service.dependencies.Logger.Info("reusing the ready Python environment", "framework", framework, "python", environment.PythonPath)
	}
	return environment
}

// readyEnvironment is the answer "yes" for an environment that was there already.
func readyEnvironment(programPath string, start pythonStart) types.ProductEnvironment {
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: programPath,
		PythonVersion: start.version.text, Warning: start.warning, Reused: true}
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
	return service.logReusedEnvironment(run.framework, types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: programPath, PythonVersion: foundPython.Version, Reused: true}), nil
}

// preparePythonWithoutPackages finds the Python of a product without packages. Only a missing Python needs a yes.
func (service *productEnvironmentService) preparePythonWithoutPackages(ctx context.Context, run productEnvironmentRun, prompter types.Prompter) (types.ProductEnvironment, error) {
	environment, missingPythonError := service.findPythonWithoutPackages(ctx, run)
	if missingPythonError == nil || !canDownloadPython(missingPythonError) {
		return environment, missingPythonError
	}
	if err := service.guardPythonCanBeUsedIn(ctx, run.framework, prompter, buildAgainRoute); err != nil {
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
	if reason != "" {
		return service.notReady(run, reason)
	}
	start, err := service.checkCrewAIEnvironmentResult(ctx, run)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if start.reason != "" {
		return service.notReady(run, start.reason)
	}
	return service.logReusedEnvironment(run.framework, readyEnvironment(run.programPath, start)), nil
}

// worksAsDeployed reports whether a deployed product runs from its environment as it is. What only the notice of a failed
// run needs may be missing.
func (service *productEnvironmentService) worksAsDeployed(ctx context.Context, run productEnvironmentRun) (bool, error) {
	run.isDeployed = true
	environment, err := service.checkEnvironment(ctx, run)
	return environment.Status == types.ProductEnvironmentReady, err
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

// askAndInstall asks for the one yes and makes the environment new. Without a yes it returns the answer of the check
// unchanged.
func (service *productEnvironmentService) askAndInstall(ctx context.Context, run productEnvironmentRun, checked types.ProductEnvironment, prompter types.Prompter) (types.ProductEnvironment, error) {
	// 1. An install through a link is refused before any question.
	if err := service.guardInstallUsesNoLink(run, checked.Reason); err != nil {
		return types.ProductEnvironment{}, err
	}
	unfinishedReason, err := service.whyInstallIsNotFinished(run)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	// 2. Find the Python and ask.
	foundPython, isAllowed, err := service.findPythonAndAsk(ctx, run, prompter)
	if err != nil || !isAllowed {
		return checked, err
	}
	// 3. Only one Forge at a time installs into this project.
	lockContent, err := service.takeInstallLock(run.framework)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	defer service.releaseInstallLock(lockContent)
	// 4. Another Forge may have finished this install while the person was asked. Then there is nothing left to do.
	stillUnfinishedReason, err := service.whyInstallIsNotFinished(run)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if unfinishedReason != "" && stillUnfinishedReason == "" {
		return service.checkEnvironment(ctx, run)
	}
	// 5. Install.
	version, err := service.installWithProgress(ctx, run, foundPython)
	if err != nil {
		service.dependencies.Logger.Error("python environment failed", "framework", run.framework, "error", err)
		return types.ProductEnvironment{}, err
	}
	service.dependencies.Logger.Info("python environment ready", "framework", run.framework, "python_version", version.text)
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: run.programPath, PythonVersion: version.text}, nil
}

// findPythonAndAsk finds the Python of a new environment and asks for the one yes. Without uv a missing Python is an
// error before any question; with uv the Python comes back empty, and the install downloads one. A no returns false, with
// the missing Python as the error when there was none to build on either.
func (service *productEnvironmentService) findPythonAndAsk(ctx context.Context, run productEnvironmentRun, prompter types.Prompter) (types.FoundPython, bool, error) {
	foundPython, missingPythonError := service.dependencies.PythonFinder.FindPythonFor(ctx, run.framework)
	if missingPythonError != nil && !canDownloadPython(missingPythonError) {
		return types.FoundPython{}, false, missingPythonError
	}
	if missingPythonError != nil {
		foundPython = types.FoundPython{}
	}
	isAllowed, err := service.askToInstall(run, prompter)
	if err != nil {
		return types.FoundPython{}, false, err
	}
	if !isAllowed {
		service.dependencies.Logger.Info("python environment not installed: no recorded yes", "framework", run.framework)
		return types.FoundPython{}, false, missingPythonError
	}
	return foundPython, true, nil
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
	run := service.newRun(framework, nil)
	packages, err := compiletarget.PinnedPythonPackages(framework, run.needs.usesConnectors)
	run.packages = packages
	return run, err
}

// newRunOfProduct is the environment of the product that was built, also when this Forge pins newer versions by now:
// the packages of its own requirements.txt. A product of an older Forge names no exact versions there.
func (service *productEnvironmentService) newRunOfProduct(framework string) (productEnvironmentRun, error) {
	requirementsPath := compiletarget.ExportDirectoryOf(framework) + "/" + compiletarget.PythonRequirementsFile
	requirements, err := service.dependencies.ProjectStore.ReadFile(requirementsPath)
	if errors.Is(err, fs.ErrNotExist) {
		return service.newRunOfToday(framework)
	}
	if err != nil {
		return productEnvironmentRun{}, builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	packages, arePinned, err := compiletarget.ReadPinnedPackages(requirementsPath, string(requirements))
	if err != nil {
		return productEnvironmentRun{}, err
	}
	if !arePinned {
		return service.newRunOfOlderForge(framework)
	}
	return service.newRun(framework, packages), nil
}

// newRunOfOlderForge is the environment of a product whose requirements name no exact versions. When a later Forge
// installed its packages once, the ready mark names them, so new pins never stop a product that runs. Else it gets
// today's.
func (service *productEnvironmentService) newRunOfOlderForge(framework string) (productEnvironmentRun, error) {
	markPath := compiletarget.PythonReadyMarkOf(framework)
	mark, err := service.dependencies.ProjectStore.ReadFile(markPath)
	if errors.Is(err, fs.ErrNotExist) {
		return service.newRunOfToday(framework)
	}
	if err != nil {
		return productEnvironmentRun{}, builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	packages, arePinned, err := compiletarget.ReadPinnedPackages(markPath, string(mark))
	isPackageList := err == nil && arePinned && len(packages) > 0
	if !isPackageList {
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
		needs:         service.readProductNeeds(),
		usesUv:        uvError == nil,
	}
}

// readProductNeeds says what the project's workflow does with its packages. Without a spec that can be read it may do
// everything.
func (service *productEnvironmentService) readProductNeeds() productNeeds {
	everything := productNeeds{nodesUseConnectors: true, usesConnectors: true, callsAModel: true}
	if service.dependencies.SpecService == nil || service.dependencies.IntentService == nil {
		return everything
	}
	spec, err := service.dependencies.SpecService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return everything
	}
	intent, err := service.dependencies.IntentService.GetIntent()
	if err != nil {
		return everything
	}
	return productNeeds{
		nodesUseConnectors: definitions.NodesUseConnectors(spec),
		usesConnectors:     definitions.UsesConnectors(spec, intent),
		callsAModel:        definitions.CallsAModel(spec),
	}
}

// fullPathOf turns a program name such as "python3.12", or a path that is relative to the current folder, into a full
// path: a deployment saves it, and a scheduler starts it from another folder.
func (service *productEnvironmentService) fullPathOf(run productEnvironmentRun, program string) (string, error) {
	if filepath.IsAbs(program) {
		return program, nil
	}
	programPath, err := service.dependencies.ProcessRunner.LookPath(program)
	if err != nil {
		return "", builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	fullPath, err := filepath.Abs(programPath)
	if err != nil {
		return "", builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	return fullPath, nil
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
	mark, err := service.dependencies.ProjectStore.ReadFile(compiletarget.PythonReadyMarkOf(run.framework))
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

// startEnvironment starts the environment's python once and also checks that its version fits.
func (service *productEnvironmentService) startEnvironment(ctx context.Context, run productEnvironmentRun) (pythonStart, error) {
	allowedRange, err := pythonRangeOf(run.framework)
	if err != nil {
		return pythonStart{}, err
	}
	start, err := service.startOnce(ctx, run, run.programPath)
	if err != nil {
		return pythonStart{}, err
	}
	if start.version.text != "" && !allowedRange.contains(start.version) {
		start.reason = run.programPath + " is Python " + start.version.text + "; " + run.framework + " needs Python " + allowedRange.describe()
	}
	return start, nil
}

// startOnce is the short real start: the python loads every package and stops. It sends nothing: the script refuses
// every network connection, and the program gets no API key.
func (service *productEnvironmentService) startOnce(ctx context.Context, run productEnvironmentRun, programPath string) (pythonStart, error) {
	packageArguments, err := startArgumentsOf(run)
	if err != nil {
		return pythonStart{}, err
	}
	storageDirectory := filepath.Join(service.dependencies.ProjectStore.RootDirectory(), filepath.FromSlash(compiletarget.CrewAIStorageDirectory))
	result, err := service.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command: append([]string{programPath, pythonIsolatedFlag, pythonCodeFlag, assets.PythonEnvironmentStart}, packageArguments...),
		Env:     compiletarget.QuietPythonEnvironment(service.dependencies.StartEnvironment, storageDirectory),
		Timeout: pythonEnvironmentStartTimeout,
	})
	if ctx.Err() != nil {
		return pythonStart{}, ctx.Err()
	}
	version, _ := parsePythonVersion(string(result.Stdout))
	return pythonStart{version: version, reason: whyStartFailed(programPath, version, result, err), warning: whyNoticeFails(result)}, nil
}

// startArgumentsOf tells the short start what to load: every package of the product, and what its AI step loads late.
func startArgumentsOf(run productEnvironmentRun) ([]string, error) {
	packageArguments, lateArguments := []string{}, []string{}
	for _, packageLine := range run.packages {
		packageVersion, err := compiletarget.VersionOfPackage(packageLine)
		if err != nil {
			return nil, err
		}
		argument := packageLine + pythonStartModuleSeparator + packageVersion.Module
		if run.isDeployed && compiletarget.IsConnectorPackage(packageVersion) && !run.needs.nodesUseConnectors {
			if !run.needs.usesConnectors {
				continue // nothing of this product starts an MCP server
			}
			argument = pythonStartNoticeArgument + argument
		}
		packageArguments = append(packageArguments, argument)
		if run.needs.callsAModel {
			for _, latePackage := range packageVersion.LatePackages {
				lateArguments = append(lateArguments, pythonStartLateArgument+latePackage)
			}
		}
	}
	return append(packageArguments, lateArguments...), nil
}

// askToInstall gets the yes for an install. A folder that Forge did not make is only emptied after a person read that it
// will be: an earlier recorded yes does not count, and without a new one the install is refused.
func (service *productEnvironmentService) askToInstall(run productEnvironmentRun, prompter types.Prompter) (bool, error) {
	isForges, err := service.folderIsForges(run.framework)
	if err != nil {
		return false, err
	}
	if isForges {
		return service.askOnce(run, prompter)
	}
	question, err := pythonFolderQuestion(run)
	if err != nil {
		return false, err
	}
	isYes, err := service.ask(question, prompter)
	if err != nil {
		return false, err
	}
	if !isYes {
		return false, service.guardFolderMayBeEmptied(run.framework)
	}
	// The folder can have become a link while the person answered, so check it again before writing the mark.
	if err := service.guardInstallUsesNoLink(run, pythonInstallStartsReason); err != nil {
		return false, err
	}
	if err := service.writeOwnerMark(run.framework); err != nil {
		return false, err
	}
	// The yes covers this install and installs into the folder Forge now owns; a later install needs no second yes.
	return true, service.recordInstallYes(run)
}

// recordInstallYes records the regular install yes after a person said yes to emptying a folder that Forge did not
// make. The folder question keeps its own decision ID, so a no there never overwrites an earlier install yes.
func (service *productEnvironmentService) recordInstallYes(run productEnvironmentRun) error {
	question, err := pythonEnvironmentQuestion(run)
	if err != nil {
		return err
	}
	decision := sharedmodels.ConfigDecision{ID: question.ID, Question: question.Text, Values: []string{sharedmodels.ConfirmAnswerYes}}
	return service.dependencies.Config.RecordDecision(decision)
}

// writeOwnerMark says that Forge may empty this environment folder.
func (service *productEnvironmentService) writeOwnerMark(framework string) error {
	err := service.dependencies.ProjectStore.WriteFile(compiletarget.PythonOwnerMarkOf(framework), []byte(pythonOwnerMarkText))
	if err != nil {
		return builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentMarkStep, err.Error(), err)
	}
	return nil
}

// askOnce returns the recorded yes, else asks.
func (service *productEnvironmentService) askOnce(run productEnvironmentRun, prompter types.Prompter) (bool, error) {
	question, err := pythonEnvironmentQuestion(run)
	if err != nil {
		return false, err
	}
	isRecorded, err := service.hasRecordedYes(question.ID)
	if err != nil || isRecorded {
		return isRecorded, err
	}
	return service.ask(question, prompter)
}

// ask asks the person. Every answer is recorded; a no is asked again on the next build. Nobody to ask is a no.
func (service *productEnvironmentService) ask(question sharedmodels.Question, prompter types.Prompter) (bool, error) {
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
	if foundPython.Path == "" {
		foundPython, err = service.downloadPython(ctx, run)
		if err != nil {
			return pythonVersion{}, err
		}
	}
	version := pythonVersion{}
	err = service.runWithProgress(ctx, startText, installStillText+run.framework, func(installContext context.Context) error {
		var makeError error
		if run.worksAlready {
			version, makeError = service.addMissingPackages(installContext, run)
		} else {
			version, makeError = service.makeEnvironment(installContext, run, foundPython)
		}
		return makeError
	})
	return version, err
}

// makeEnvironment removes the ready mark first and writes it last, so a step that fails or is interrupted leaves an
// environment that the next build makes again.
func (service *productEnvironmentService) makeEnvironment(ctx context.Context, run productEnvironmentRun, foundPython types.FoundPython) (pythonVersion, error) {
	if err := service.createEmptyEnvironment(ctx, run, foundPython); err != nil {
		return pythonVersion{}, err
	}
	if err := service.runStep(ctx, run, pythonEnvironmentInstallStep, installPackagesCommand(run), pythonEnvironmentInstallTimeout); err != nil {
		return pythonVersion{}, err
	}
	start, err := service.startEnvironment(ctx, run)
	if err != nil {
		return pythonVersion{}, err
	}
	if start.reason != "" {
		return pythonVersion{}, builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentStartStep, start.reason, nil)
	}
	if err := service.dependencies.ProjectStore.WriteFile(compiletarget.PythonReadyMarkOf(run.framework), []byte(readyMarkText(run))); err != nil {
		return pythonVersion{}, builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentMarkStep, err.Error(), err)
	}
	return start.version, nil
}

// createEmptyEnvironment empties the folder and puts only the Python into it.
func (service *productEnvironmentService) createEmptyEnvironment(ctx context.Context, run productEnvironmentRun, foundPython types.FoundPython) error {
	// The folder can have become a link, or somebody else's, while the person thought about the question.
	if err := service.guardInstallUsesNoLink(run, pythonInstallStartsReason); err != nil {
		return err
	}
	if err := service.guardFolderMayBeEmptied(run.framework); err != nil {
		return err
	}
	if err := service.dependencies.ProjectStore.DeleteFile(compiletarget.PythonReadyMarkOf(run.framework)); err != nil {
		return builderrors.NewErrPythonEnvironmentFailed(run.framework, pythonEnvironmentCreateStep, err.Error(), err)
	}
	createError := service.runStep(ctx, run, pythonEnvironmentCreateStep, createEnvironmentCommand(run, foundPython), pythonEnvironmentCreateTimeout)
	// The folder can have become a link while the create step ran, so never write the mark through it.
	if err := service.guardInstallUsesNoLink(run, pythonInstallStartsReason); err != nil {
		return err
	}
	// The folder is Forge's also when this step failed or was stopped, so the next install may empty it without a question.
	markError := service.writeOwnerMark(run.framework)
	if createError != nil {
		return createError
	}
	return markError
}

// addMissingPackages repairs an environment that a deployed product runs from. It empties nothing and keeps the ready
// mark, so a failure leaves the product as it was.
func (service *productEnvironmentService) addMissingPackages(ctx context.Context, run productEnvironmentRun) (pythonVersion, error) {
	if err := service.guardInstallUsesNoLink(run, pythonInstallStartsReason); err != nil {
		return pythonVersion{}, err
	}
	commands, err := addPackagesCommands(run)
	if err != nil {
		return pythonVersion{}, err
	}
	for _, command := range commands {
		if err := service.runStep(ctx, run, pythonEnvironmentAddStep, command, pythonEnvironmentInstallTimeout); err != nil {
			return pythonVersion{}, packagesNotAddedError(run, err)
		}
	}
	start, err := service.startEnvironment(ctx, run)
	if err != nil {
		return pythonVersion{}, err
	}
	if start.reason != "" {
		return pythonVersion{}, builderrors.NewErrPythonPackagesNotAdded(run.framework, compiletarget.PythonEnvironmentDirectoryOf(run.framework), start.reason, nil)
	}
	return start.version, nil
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
		Env:     append(compiletarget.WithoutForeignPythonVariables(service.dependencies.Environment), uvKeepsToItself...),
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
		return append([]string{uvProgramName, pipName, pythonInstallArgument, "--python", run.programPath}, run.packages...)
	}
	return append([]string{run.programPath, "-m", pipName, "install", "--disable-pip-version-check", "--no-input"}, run.packages...)
}

// addPackagesCommands install what is missing beside the packages that work. The package of the connectors is installed
// again also when the installer believes that it is there: only its files may be gone. pip needs a command of its own for
// that, because its --force-reinstall counts for every package of a command.
func addPackagesCommands(run productEnvironmentRun) ([][]string, error) {
	connectorPackages, connectorOptions := []string{}, []string{}
	for _, packageLine := range run.packages {
		packageVersion, err := compiletarget.VersionOfPackage(packageLine)
		if err != nil {
			return nil, err
		}
		if compiletarget.IsConnectorPackage(packageVersion) {
			connectorPackages = append(connectorPackages, packageLine)
			connectorOptions = append(connectorOptions, "--reinstall-package", packageVersion.Package)
		}
	}
	if run.usesUv {
		command := append([]string{uvProgramName, pipName, pythonInstallArgument, "--python", run.programPath}, connectorOptions...)
		return [][]string{append(command, run.packages...)}, nil
	}
	if len(connectorPackages) == 0 {
		return [][]string{installPackagesCommand(run)}, nil
	}
	pip := []string{run.programPath, "-m", pipName, "install", "--disable-pip-version-check", "--no-input"}
	reinstall := append(append([]string{}, pip...), "--force-reinstall", "--no-deps")
	return [][]string{append(reinstall, connectorPackages...), installPackagesCommand(run)}, nil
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
	if !intake.IsPythonFamilyFramework(framework) && framework != agentSDKFrameworkName {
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
	framework, err := intake.FrameworkOf(intent)
	if err != nil {
		return err
	}
	if framework == agentSDKFrameworkName {
		// npm ci needs the compiled package files, so only record the yes here; the build installs after compile.
		if askError := environmentService.AllowInstall(ctx, framework, prompter); askError != nil {
			var notAllowed *builderrors.ErrPythonInstallNotAllowed
			if errors.As(askError, &notAllowed) {
				return nil
			}
			return askError
		}
		return nil
	}
	return PrepareEnvironmentOfIntent(ctx, environmentService, intent, prompter)
}
