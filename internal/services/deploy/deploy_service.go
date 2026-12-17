package deploy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/config"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Named limits and formats of deploy and runs (S51 §4.4).
const (
	fireCatchUpWindow     = 5 * time.Minute // how far back a late tick may still fire (D16, Q07)
	staleLockGrace        = 5 * time.Minute // a lock older than the run timeout plus this is stale (R19)
	maxAutoApprovalRounds = 10
	maxCalendarIntervals  = 256
	zoneCheckDays         = 366
	zoneCheckStep         = 15 * time.Minute
	maxRejectReasonLength = 500
	outputHeaderFormat    = "=== %s attempt at %s (exit %d) ===\n"
)

// LiveRunIDPattern is the shape of a live run id (06-contracts §8).
const LiveRunIDPattern = `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`

// The parts of the scheduler entry and of a run id.
const (
	deployEntryIDPrefix       = "forge-"
	deployEntryIDHexLength    = 12
	liveRunIDPrefix           = "run-"
	liveRunIDTimeLayout       = "20060102T150405"
	liveRunIDRandomByteCount  = 3
	deploySchedulerLogFile    = "deploy/scheduler.log"
	minuteTickCrontabFields   = "* * * * *"
	deploySchedulerSystemPath = "/usr/bin:/bin"
	deployNodeProgramName     = "node"
	deployPythonProgramName   = "python"
	runLockTakeoverFile       = "deploy/run.lock.takeover"
)

// The environment names the scheduler entry and node get.
const (
	deployForgeDirectoryEnvironmentName   = "FORGE_DIR"
	deployProjectDirectoryEnvironmentName = "FORGE_PROJECT_DIR"
	deployNodeCommandEnvironmentName      = "FORGE_NODE_COMMAND"
	deployPythonCommandEnvironmentName    = "FORGE_PYTHON_COMMAND"
	deployPathEnvironmentName             = "PATH"
)

// The calendar field sizes: a field holding every value is left out of a launchd interval.
const (
	calendarMinutesInHour = 60
	calendarHoursInDay    = 24
	calendarMonthsInYear  = 12
)

// Audit kinds of deploy audit entries (the author is shared.AuditAuthorForge, from the phase service).
const (
	auditKindDeployed     = "deployed"
	auditKindUndeployed   = "undeployed"
	auditKindCanaryPassed = "canary_passed"
)

// Error codes and reasons written into the run index.
const (
	liveRunErrorTimeout              = "timeout"
	liveRunErrorCancelled            = "cancelled"
	liveRunErrorNodeUnavailable      = "node_unavailable"
	liveRunErrorPythonUnavailable    = "python_unavailable"
	LiveRunErrorSecretMissing        = "secret_missing"
	LiveRunErrorSecretEnvUnreadable  = "secret_env_unreadable"
	liveRunExitErrorPrefix           = "runtime_exit_"
	liveRunExitWaitingApproval       = 3
	liveRunLockStillRunningFormat    = "run %s is still running"
	liveRunLockTakeoverRefusedReason = "the stale run lock could not be taken over"
	liveRunLockBusyReason            = "the run lock kept changing while it was checked"
	canaryGateNoteFormat             = "%d of %d canary runs succeeded"
	undeployedPhaseReason            = "undeployed by forge undeploy before the canary passed; run forge deploy to deploy again"
	autoApprovalReasonFormat         = "auto-approved after the canary (%s)"
	deployNodeNotFoundReason         = "not found on PATH"
	// agentSDKPackageManifest is the file npm install writes for the Agent SDK in an agent-sdk export.
	agentSDKPackageManifest       = "node_modules/@anthropic-ai/claude-agent-sdk/package.json"
	deploySchedulerNotFoundReason = "not found on PATH"
	deployNodeCannotStartReason   = "cannot be started"
	deployPythonCannotStartReason = "cannot be started; " + deployRepairPythonStep
	deployRepairPythonStep        = "run forge update --reinstall, which installs its Python packages again"
	deployPythonNotCheckedReason  = "nobody checked its Python environment"
	deployRestoredWarningFormat   = "the version that ran before is deployed again, but its Python environment is not ready (%s), so its runs fail. To repair it, " + deployRepairPythonStep
	deployLiveWarningFormat       = "the live version cannot run now (%s), so its runs fail. To repair it, " + deployRepairPythonStep
	deployNoticeWarningFormat     = "%s. To repair it, " + deployRepairPythonStep
	deployKeepPythonLockID        = "saving-the-live-python" // holds the run lock for the moment the path is saved
	liveRunRandomSourceProgram    = "random source"
	liveRunRandomSourceReason     = "cannot read random bytes for a run id"
)

// liveRunNodeArguments are the arguments of one live run: node src/main.ts --run-once --run-id <id>.
var liveRunNodeArguments = []string{verifymodels.CompiledEntryFile, "--run-once", "--run-id"}

// liveRunPythonArguments are the arguments of one live run of a python-family export: python3 main.py --run-once --run-id <id>.
var liveRunPythonArguments = []string{pythonExportEntryFile, "--run-once", "--run-id"}

// pythonExportEntryFile is the entry file of a python, crewai or langgraph export.
const pythonExportEntryFile = "main.py"

type deployService struct {
	phaseService           types.PhaseService
	intentService          types.IntentService
	specService            types.SpecService
	approvalService        types.ApprovalService
	deploymentRepository   types.DeploymentRepository
	runRepository          types.RunRepository
	deployer               types.Deployer
	nodeRunner             types.NodeRunner
	pythonRunner           types.NodeRunner
	processRunner          types.ProcessRunner
	runLock                types.RunLock
	projectFileStore       types.FileStore
	secretScanner          types.SecretScanner
	loginService           types.LoginService
	secretEnvFileService   types.SecretEnvFileService
	frameworkChangeService types.FrameworkChangeService
	environmentChecker     types.ProductEnvironmentChecker
	logger                 *slog.Logger
	currentTime            func() time.Time
	randomSource           io.Reader
	settings               types.DeploySettings
}

// NewDeployService is the factory for DeployService.
func NewDeployService(dependencies types.DeployDependencies, settings types.DeploySettings) types.RestoringDeployService {
	if settings.MachineZone == nil {
		settings.MachineZone = time.Local
	}
	return &deployService{
		phaseService:           dependencies.PhaseService,
		intentService:          dependencies.IntentService,
		specService:            dependencies.SpecService,
		approvalService:        dependencies.ApprovalService,
		deploymentRepository:   dependencies.DeploymentRepository,
		runRepository:          dependencies.RunRepository,
		deployer:               dependencies.Deployer,
		nodeRunner:             dependencies.NodeRunner,
		pythonRunner:           dependencies.PythonRunner,
		processRunner:          dependencies.ProcessRunner,
		runLock:                dependencies.RunLock,
		projectFileStore:       dependencies.ProjectFileStore,
		secretScanner:          dependencies.SecretScanner,
		loginService:           dependencies.LoginService,
		secretEnvFileService:   dependencies.SecretEnvFileService,
		frameworkChangeService: dependencies.FrameworkChangeService,
		environmentChecker:     dependencies.ProductEnvironmentChecker,
		logger:                 dependencies.Logger,
		currentTime:            dependencies.CurrentTime,
		randomSource:           dependencies.RandomSource,
		settings:               settings,
	}
}

// liveRun is one run while Forge works on it.
type liveRun struct {
	runID     string
	trigger   string // schedule | manual | resume
	canary    bool   // the run's first index entry said canary
	startedAt time.Time
	// secrets is Forge's environment plus the filled .env values, read once when the run's secrets are checked.
	secrets buildmodels.SecretEnvironment
	// pythonPath is the python this run starts, checked right before the run; "" for a product that runs on node.
	pythonPath string
	// warning says what does not work although the run can start: the notice of a failed run.
	warning string
}

// liveRunResult is how a run (or one node attempt) ended, as written into the index.
type liveRunResult struct {
	status       string
	exitCode     *int
	failedNode   string
	errorCode    string
	reason       string
	autoApproved int
}

// liveRunSummary is the one JSON line `node src/main.ts --run-once` prints last (S34 RunSummary).
type liveRunSummary struct {
	RunID      string `json:"run_id"`
	Status     string `json:"status"`
	FailedNode string `json:"failed_node"`
	ErrorCode  string `json:"error_code"`
}

// liveRunLockContent is what deploy/run.lock holds.
type liveRunLockContent struct {
	RunID     string `json:"run_id"`
	StartedAt string `json:"started_at"`
}

// heldRunLock is the run lock this process took: the exact bytes it wrote, so a refresh or a release only touches our
// own lock, never one another process took over.
type heldRunLock struct {
	content []byte
}

// Deploy is `forge deploy`: it installs the workflow in the local scheduler as a canary deployment.
func (service *deployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	// 1. Check the target, that nothing is deployed yet (an undeployed deployment may be replaced), and that
	//    verify and simulate passed with their gates approved. The framework in config.json must be the signed one.
	if err := service.guardDeployCanStart(ctx, target); err != nil {
		return nil, err
	}

	// 2. Deploy the product of the framework the spec is for, with the Python that is ready for it.
	return service.deployProduct(ctx, nil)
}

// RestoreDeployment puts back the version that ran before an update, with the framework and the Python it ran with.
func (service *deployService) RestoreDeployment(ctx context.Context, request types.RestoreDeploymentRequest) (types.RestoredDeployment, error) {
	// 1. The same checks as a deploy.
	if err := service.guardDeployCanStart(ctx, request.Target); err != nil {
		return types.RestoredDeployment{}, err
	}

	// 2. Deploy the product of the framework that ran before, whatever the contract names by now. Its Python is not
	//    checked yet: the workflow must be deployed again whatever the answer is.
	deployment, err := service.deployProduct(ctx, &request)
	if err != nil {
		return types.RestoredDeployment{}, err
	}

	// 3. Say when that Python cannot run it, and how to repair it.
	warning := service.pythonWarning(ctx, deployment.Framework, deployment.PythonPath, deployRestoredWarningFormat)
	return types.RestoredDeployment{Deployment: deployment, Warning: warning}, nil
}

// KeepDeployedPython finds the Python the deployed product uses now and saves it, so nothing that is installed later can
// change it.
func (service *deployService) KeepDeployedPython(ctx context.Context) (string, error) {
	deployment, err := service.loadActiveDeployment()
	if err != nil {
		return "", err
	}
	return service.keepPythonOfDeployment(ctx, deployment)
}

// keepPythonOfDeployment checks that the product code still exists and returns the Python it uses now.
func (service *deployService) keepPythonOfDeployment(ctx context.Context, deployment *deploymodels.Deployment) (string, error) {
	// 1. A product that runs on node has no Python, and a deployment of today has it saved.
	if !intake.IsPythonFamilyFramework(deployment.Framework) {
		return deployment.PythonPath, nil
	}
	// The product's code must still be there: a removed link above exports/<framework> may have taken it with it.
	if err := service.guardFrameworkExportExists(deployment.Framework); err != nil {
		return "", err
	}
	if deployment.PythonPath != "" {
		return deployment.PythonPath, nil
	}
	// 2. Only a Python that can run the product is worth keeping.
	pythonPath := service.pythonOfDeployment(deployment.Framework, "")
	if !service.pythonWorksForDeployment(ctx, deployment.Framework, pythonPath) {
		return "", nil
	}
	return service.saveDeployedPython(pythonPath)
}

// pythonWorksForDeployment reports whether pythonPath can run the deployed product now.
func (service *deployService) pythonWorksForDeployment(ctx context.Context, framework string, pythonPath string) bool {
	environment, err := service.checkProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework, DeployedPython: pythonPath})
	if ctx.Err() != nil {
		return false
	}
	if err != nil || environment.Status != types.ProductEnvironmentReady {
		service.logger.Warn("the deployed product has no Python that works, so none was saved", "framework", framework, "reason", environment.Reason, "error", err)
		return false
	}
	return true
}

// saveDeployedPython stores pythonPath in the deployment unless a run holds the run lock.
func (service *deployService) saveDeployedPython(pythonPath string) (string, error) {
	heldLock, busyReason, err := service.takeRunLock(liveRun{runID: deployKeepPythonLockID}, true)
	if err != nil {
		return "", err
	}
	if busyReason != "" {
		service.logger.Info("a run is going on, so the live Python was not saved in the deployment", "python", pythonPath)
		return pythonPath, nil
	}
	defer service.releaseRunLock(heldLock)
	deployment, err := service.loadActiveDeployment()
	if err != nil {
		return "", err
	}
	deployment.PythonPath = pythonPath
	return pythonPath, service.saveDeployment(deployment)
}

// DeployedProductWarning is "" when the deployed product can run. Nothing deployed needs no warning.
func (service *deployService) DeployedProductWarning(ctx context.Context) string {
	deployment, err := service.loadActiveDeployment()
	if err != nil {
		service.logger.Warn("could not check the deployed product", "error", err)
		return ""
	}
	pythonPath := service.pythonOfDeployment(deployment.Framework, deployment.PythonPath)
	return service.pythonWarning(ctx, deployment.Framework, pythonPath, deployLiveWarningFormat)
}

// pythonWarning is "" when the product works with that Python. Else it says why not, in the given sentence, and which one
// command repairs it.
func (service *deployService) pythonWarning(ctx context.Context, framework string, pythonPath string, format string) string {
	if !intake.IsPythonFamilyFramework(framework) {
		return ""
	}
	environment, err := service.checkProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework, DeployedPython: pythonPath})
	if err == nil && environment.Status == types.ProductEnvironmentReady {
		return noticeWarning(environment)
	}
	reason := environment.Reason
	if err != nil {
		reason = err.Error()
	}
	service.logger.Warn("the deployed version cannot run", "framework", framework, "python", pythonPath, "reason", reason)
	return fmt.Sprintf(format, reason)
}

// noticeWarning is what does not work of a product that can run, with the one command that repairs it.
func noticeWarning(environment types.ProductEnvironment) string {
	if environment.Warning == "" {
		return ""
	}
	return fmt.Sprintf(deployNoticeWarningFormat, environment.Warning)
}

// deployProduct installs a product in the local scheduler: the one the spec is for, or the version to restore.
func (service *deployService) deployProduct(ctx context.Context, versionToRestore *types.RestoreDeploymentRequest) (*deploymodels.Deployment, error) {
	// 1. Load the intent; an autonomy level this workflow may not have is refused.
	intent, err := service.loadIntentAllowedToDeploy()
	if err != nil {
		return nil, err
	}

	// 2. Load the spec and turn its trigger into a schedule and a time zone; a workflow that calls a model also
	//    needs the user's OpenRouter key, or every run would fail (ADR 0008).
	spec, schedule, workflowZone, err := service.loadDeployableSpec(intent)
	if err != nil {
		return nil, err
	}

	// 3. Find node (and python for a python-family export) and the project of the framework.
	project, err := service.findRunnableProject(ctx, intent, spec, versionToRestore)
	if err != nil {
		return nil, err
	}

	// 4. Build the scheduler entry (every path in it checked) and the canary deployment.
	entry, deployment, err := service.buildEntryAndDeployment(intent, spec, schedule, workflowZone, project)
	if err != nil {
		return nil, err
	}

	// 5. Start phase deploy and install the entry; a failed install blocks the phase.
	if err := service.phaseService.StartPhase(sharedmodels.PhaseDeploy); err != nil {
		return nil, err
	}
	if err := service.deployer.Install(ctx, entry); err != nil {
		return nil, service.blockDeployPhase(ctx, service.schedulerError("install", err))
	}

	// 6. Save the canary deployment; when that fails, take the entry out again.
	if err := service.deploymentRepository.SaveDeployment(deployment); err != nil {
		return nil, service.uninstallAfterSaveFailed(ctx, entry.ID, err)
	}

	// 7. Write the deploy to the audit log.
	if err := service.appendDeployAudit(auditKindDeployed, deployment); err != nil {
		return nil, err
	}

	// 8. Check what was deployed. A deployment that fails the check, or whose check is not saved, is taken out again.
	if err := service.guardFramework(ctx, intake.FrameworkStageDeploy, intake.FrameworkCheckEnd); err != nil {
		return nil, service.undeployAfterFailedCheck(ctx, err)
	}
	service.logger.Info("deployed", "entry_id", deployment.EntryID, "scheduler", deployment.Scheduler, "schedule_mode", deployment.ScheduleMode)
	return deployment, nil
}

// guardDeployCanStart checks the target, that nothing is deployed yet, and that verify and simulate passed.
func (service *deployService) guardDeployCanStart(ctx context.Context, target string) error {
	if err := guardDeployTarget(target); err != nil {
		return err
	}
	if err := service.guardNotDeployed(); err != nil {
		return err
	}
	if err := service.guardVerifyAndSimulationPassed(); err != nil {
		return err
	}
	// The deploy service of `forge update` gets the explicit unchecked service (intake.NewUncheckedFrameworkService):
	// it must always bring the old version back.
	return service.guardFramework(ctx, intake.FrameworkStageDeploy, intake.FrameworkCheckStart)
}

// guardFramework checks the framework of a deploy or a run, at its start or its end, and saves the result.
func (service *deployService) guardFramework(ctx context.Context, stage string, moment string) error {
	return intake.GuardStage(ctx, service.frameworkChangeService, nil, stage, moment)
}

// undeployAfterFailedCheck takes a deployment out that failed the check at its end, so the scheduler never starts it.
// The check's error is the one the user must see.
func (service *deployService) undeployAfterFailedCheck(ctx context.Context, checkError error) error {
	if _, err := service.Undeploy(ctx); err != nil {
		service.logger.Error("taking the deployment out after the failed framework check failed", "error", err)
		return errors.Join(checkError, err)
	}
	return checkError
}

// loadDeployableSpec loads the spec and its schedule, then refuses a workflow with model calls while no OpenRouter
// key is saved (ADR 0008).
func (service *deployService) loadDeployableSpec(intent *intakemodels.IntentContract) (*designmodels.WorkflowSpec, types.Schedule, *time.Location, error) {
	spec, schedule, workflowZone, err := service.loadSpecAndSchedule(intent)
	if err != nil {
		return nil, types.Schedule{}, nil, err
	}
	if err := service.guardLoggedInWhenSpecCallsAModel(spec); err != nil {
		return nil, types.Schedule{}, nil, err
	}
	return spec, schedule, workflowZone, nil
}

// loadSpecAndSchedule loads the spec and turns its trigger into a schedule and a time zone.
func (service *deployService) loadSpecAndSchedule(intent *intakemodels.IntentContract) (*designmodels.WorkflowSpec, types.Schedule, *time.Location, error) {
	spec, err := service.specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return nil, types.Schedule{}, nil, err
	}
	schedule, workflowZone, err := deployScheduleOfSpec(spec, intent)
	if err != nil {
		return nil, types.Schedule{}, nil, err
	}
	return spec, schedule, workflowZone, nil
}

// buildEntryAndDeployment builds the scheduler entry (every path in it checked) and the canary deployment.
func (service *deployService) buildEntryAndDeployment(intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec, schedule types.Schedule, workflowZone *time.Location, project types.RunnableProject) (types.SchedulerEntry, *deploymodels.Deployment, error) {
	entry, err := service.buildSchedulerEntry(schedule, workflowZone, project)
	if err != nil {
		return types.SchedulerEntry{}, nil, err
	}
	deployment, err := service.newCanaryDeployment(intent, spec, schedule, workflowZone, entry)
	if err != nil {
		return types.SchedulerEntry{}, nil, err
	}
	deployment.Framework = deployedFramework(project.Framework)
	deployment.PythonPath = project.PythonPath
	return entry, deployment, nil
}

// Undeploy is `forge undeploy`: it removes the scheduler entry and marks the deployment undeployed.
func (service *deployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	// 1. Load the active deployment.
	deployment, err := service.loadActiveDeployment()
	if err != nil {
		return nil, err
	}

	// 2. The configured scheduler must be the one that installed the entry.
	if err := guardSameScheduler(deployment, service.deployer.Name()); err != nil {
		return nil, err
	}

	// 3. Remove the scheduler entry (an entry that is already gone is fine).
	if err := service.deployer.Uninstall(ctx, deployment.EntryID); err != nil {
		return nil, service.schedulerError("uninstall", err)
	}

	// 4. Mark the deployment undeployed and save it.
	undeployedAt := service.currentTime()
	deployment.Status = deploymodels.DeploymentStatusUndeployed
	deployment.UndeployedAt = &undeployedAt
	if err := service.saveDeployment(deployment); err != nil {
		return nil, err
	}

	// 5. Write the undeploy to the audit log.
	if err := service.appendDeployAudit(auditKindUndeployed, deployment); err != nil {
		return nil, err
	}

	// 6. A canary that was still running ends here, so status no longer shows deploy as running.
	if err := service.endRunningDeployPhase(); err != nil {
		return nil, err
	}
	service.logger.Info("undeployed", "entry_id", deployment.EntryID, "scheduler", deployment.Scheduler)
	return deployment, nil
}

// endRunningDeployPhase blocks phase deploy with undeployedPhaseReason when it is still running (an undeploy during
// the canary). A passed deploy phase is left as it is. forge deploy starts the phase again (branch review B14).
func (service *deployService) endRunningDeployPhase() error {
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return err
	}
	if state.Phases[sharedmodels.PhaseDeploy].Status != sharedmodels.PhaseStatusRunning {
		return nil
	}
	if err := service.phaseService.BlockPhase(sharedmodels.PhaseDeploy, undeployedPhaseReason); err != nil {
		service.logger.Error("ending phase deploy after the undeploy failed", "error", err)
		return err
	}
	return nil
}

// StartRun is `forge runs start [--scheduled]`: it runs the deployed workflow once, one run at a time.
func (service *deployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	// 1. Load the active deployment.
	deployment, err := service.loadActiveDeployment()
	if err != nil {
		return deploymodels.RunOutcome{}, err
	}

	// 2. A scheduled tick that is not due stops here, and so does a run while config.json names another framework
	//    than the signed contract: no lock is taken. A stopped scheduled run is recorded, so the user can see it.
	mayStart, err := service.mayRunStart(ctx, deployment, scheduled)
	if err != nil || !mayStart {
		return deploymodels.RunOutcome{}, err
	}

	// 3. Make the run and take the run lock; a scheduled tick that finds it held is recorded as skipped.
	run, err := service.newLiveRun(deployment, scheduled)
	if err != nil {
		return deploymodels.RunOutcome{}, err
	}
	heldLock, skipReason, err := service.takeRunLock(run, scheduled)
	if err != nil {
		return deploymodels.RunOutcome{}, err
	}
	if skipReason != "" {
		return service.recordSkippedRun(deployment, run, skipReason)
	}
	defer service.releaseRunLock(heldLock)

	// 4. Under the lock, read the deployment again and (scheduled) claim the due fire time.
	deployment, claimed, err := service.reloadAndClaimDeployment(scheduled)
	if err != nil || !claimed {
		return deploymodels.RunOutcome{}, err
	}

	// 5. Refuse a changed spec, a missing secret (in the environment or .env) and a Python that is not ready.
	if err := service.refuseUnrunnableDeployment(ctx, deployment, &run); err != nil {
		return deploymodels.RunOutcome{}, err
	}

	// 6. Run node, record the outcome, count the canary run and auto-approve after the canary.
	return service.runAndRecord(ctx, deployment, run, heldLock)
}

// mayRunStart is false for a scheduled tick that is not due. A run that is due needs the deployed framework everywhere.
func (service *deployService) mayRunStart(ctx context.Context, deployment *deploymodels.Deployment, scheduled bool) (bool, error) {
	if !scheduled {
		return true, service.checkDeployedFramework(ctx)
	}
	dueFireTimes, err := service.dueFireTimes(deployment)
	if err != nil || len(dueFireTimes) == 0 {
		return false, err
	}
	checkError := service.checkDeployedFramework(ctx)
	if checkError == nil {
		return true, nil
	}
	if err := service.recordStoppedFireTime(deployment, dueFireTimes[len(dueFireTimes)-1], checkError); err != nil {
		return false, errors.Join(checkError, err)
	}
	return false, checkError
}

// recordStoppedFireTime writes one refused entry with the reason into the run index, because nobody reads the output of
// a scheduled run. The scheduler tries a due fire time every minute; it is recorded only once.
func (service *deployService) recordStoppedFireTime(deployment *deploymodels.Deployment, fireTime time.Time, cause error) error {
	errorCode := errorCodeOfCheck(cause)
	entries, err := service.runRepository.ListRunIndexEntries()
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	for _, entry := range entries {
		if entry.Status == deploymodels.RunStatusRefused && entry.ErrorCode == errorCode && !entry.StartedAt.Before(fireTime) {
			return nil
		}
	}
	run, err := service.newLiveRun(deployment, true)
	if err != nil {
		return err
	}
	return service.appendRunEntry(run, liveRunResult{status: deploymodels.RunStatusRefused, errorCode: errorCode, reason: cause.Error()})
}

// checkDeployedFramework compares the deployed product with config.json and the signed contract. A run asks nobody, so
// a difference stops it; the check reads the product and deployment.json and saves the result once.
func (service *deployService) checkDeployedFramework(ctx context.Context) error {
	return service.guardFramework(ctx, intake.FrameworkStageRun, intake.FrameworkCheckStart)
}

// checkFrameworkBeforeApproval checks an approval, because it starts the waiting run again. A reject only stops
// something, so it may always finish.
func (service *deployService) checkFrameworkBeforeApproval(ctx context.Context, decision deploymodels.ApprovalDecision) error {
	if decision.Decision == deploymodels.ApprovalStatusRejected {
		return nil
	}
	return service.checkDeployedFramework(ctx)
}

// reloadAndClaimDeployment reads the active deployment again and, for a scheduled tick, claims the due fire time.
func (service *deployService) reloadAndClaimDeployment(scheduled bool) (*deploymodels.Deployment, bool, error) {
	deployment, err := service.loadActiveDeployment()
	if err != nil {
		return nil, false, err
	}
	claimed, err := service.claimWhenScheduled(deployment, scheduled)
	return deployment, claimed, err
}

// claimWhenScheduled claims the due fire time of a scheduled tick; a manual run needs no claim.
func (service *deployService) claimWhenScheduled(deployment *deploymodels.Deployment, scheduled bool) (bool, error) {
	if !scheduled {
		return true, nil
	}
	return service.claimFireTime(deployment)
}

// refuseUnrunnableDeployment refuses a changed spec, a missing secret and a Python that is not ready. It keeps the
// run's secret environment and python in run, so the run gets the same ones that were checked.
func (service *deployService) refuseUnrunnableDeployment(ctx context.Context, deployment *deploymodels.Deployment, run *liveRun) error {
	if err := service.refuseChangedSpec(deployment, *run); err != nil {
		return err
	}
	if err := service.refuseMissingSecrets(deployment, run); err != nil {
		return err
	}
	return service.refusePythonThatIsNotReady(ctx, deployment, run)
}

// refusePythonThatIsNotReady stops a run of a Python product that cannot start; the run ends failed with the reason,
// because nobody reads the output of a scheduled run.
func (service *deployService) refusePythonThatIsNotReady(ctx context.Context, deployment *deploymodels.Deployment, run *liveRun) error {
	if !intake.IsPythonFamilyFramework(deployment.Framework) {
		return nil
	}
	pythonPath := service.pythonOfDeployment(deployment.Framework, deployment.PythonPath)
	environment, err := service.checkProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: deployment.Framework, DeployedPython: pythonPath})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && environment.Status == types.ProductEnvironmentReady {
		run.pythonPath, run.warning = environment.PythonPath, noticeWarning(environment)
		if run.warning != "" {
			service.logger.Warn("the run starts, but not everything of it works", "run_id", run.runID, "reason", environment.Warning)
		}
		return nil
	}
	reason := environment.Reason
	if err != nil {
		reason = err.Error()
	}
	notReadyError := deployerrors.NewErrDeployDependencyUnavailable(deployPythonProgramName, reason+"; "+deployRepairPythonStep, err)
	result := liveRunResult{status: deploymodels.RunStatusFailed, errorCode: liveRunErrorPythonUnavailable, reason: reason}
	if _, err := service.finishRun(deployment, *run, result); err != nil {
		return err
	}
	return notReadyError
}

// checkDecisionPreconditions refuses a decision that no longer fits the deployment, secrets, Python or framework.
func (service *deployService) checkDecisionPreconditions(ctx context.Context, deployment *deploymodels.Deployment, run *liveRun, decision deploymodels.ApprovalDecision) error {
	if err := service.refuseChangedSpec(deployment, *run); err != nil {
		return err
	}
	if err := service.refuseMissingSecrets(deployment, run); err != nil {
		return err
	}
	if decision.Decision != deploymodels.ApprovalStatusRejected {
		if err := service.refusePythonThatIsNotReady(ctx, deployment, run); err != nil {
			return err
		}
	}
	return service.checkFrameworkBeforeApproval(ctx, decision)
}

// DecideRun is `forge approve` / `forge reject`: it decides a waiting run's approval and resumes the run.
func (service *deployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	// 1. Check the decision's shape before any file is read.
	if err := guardApprovalDecisionShape(decision); err != nil {
		return deploymodels.RunOutcome{}, err
	}

	// 2. Load the active deployment and the run being resumed.
	if _, err := service.loadActiveDeployment(); err != nil {
		return deploymodels.RunOutcome{}, err
	}
	run, err := service.resumedRun(decision.RunID)
	if err != nil {
		return deploymodels.RunOutcome{}, err
	}

	// 3. Take the run lock; another run holding it means "try again when it ends".
	heldLock, _, err := service.takeRunLock(run, false)
	if err != nil {
		return deploymodels.RunOutcome{}, err
	}
	defer service.releaseRunLock(heldLock)

	// 4. Under the lock, read the deployment again; refuse a changed spec, a missing secret and, for an approval,
	//    a Python that is not ready and another framework before deciding. A reject only stops something, so it
	//    saves the answer first and needs no working Python.
	deployment, err := service.loadActiveDeployment()
	if err != nil {
		return deploymodels.RunOutcome{}, err
	}
	if err := service.checkDecisionPreconditions(ctx, deployment, &run, decision); err != nil {
		return deploymodels.RunOutcome{}, err
	}

	// 5. Decide the approval: only a pending entry changes.
	if outcome, stopped, err := service.applyDecisionUnderLock(ctx, deployment, &run, decision); stopped || err != nil {
		return outcome, err
	}

	// 6. Run the same run id again and record the outcome.
	return service.runAndRecord(ctx, deployment, run, heldLock)
}

// applyDecisionUnderLock saves the decision and stops a rejected run when its Python is broken.
func (service *deployService) applyDecisionUnderLock(ctx context.Context, deployment *deploymodels.Deployment, run *liveRun, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, bool, error) {
	if _, err := service.approvalService.DecideApproval(decision); err != nil {
		return deploymodels.RunOutcome{}, false, err
	}
	if decision.Decision != deploymodels.ApprovalStatusRejected {
		return deploymodels.RunOutcome{}, false, nil
	}
	return service.stopRejectedRunWhenPythonIsBroken(ctx, deployment, run)
}

// stopRejectedRunWhenPythonIsBroken ends a rejected run failed when its Python cannot start, saying that the reject
// is saved and how to repair the Python. It starts nothing and returns stopped false when the run may go on.
func (service *deployService) stopRejectedRunWhenPythonIsBroken(ctx context.Context, deployment *deploymodels.Deployment, run *liveRun) (deploymodels.RunOutcome, bool, error) {
	if !intake.IsPythonFamilyFramework(deployment.Framework) {
		return deploymodels.RunOutcome{}, false, nil
	}
	pythonPath := service.pythonOfDeployment(deployment.Framework, deployment.PythonPath)
	environment, err := service.checkProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: deployment.Framework, DeployedPython: pythonPath})
	if ctx.Err() != nil {
		return deploymodels.RunOutcome{}, false, ctx.Err()
	}
	if err == nil && environment.Status == types.ProductEnvironmentReady {
		run.pythonPath, run.warning = environment.PythonPath, noticeWarning(environment)
		return deploymodels.RunOutcome{}, false, nil
	}
	reason := environment.Reason
	if err != nil {
		reason = err.Error()
	}
	result := liveRunResult{status: deploymodels.RunStatusFailed, errorCode: liveRunErrorPythonUnavailable, reason: reason}
	outcome, finishError := service.finishRun(deployment, *run, result)
	if finishError != nil {
		return deploymodels.RunOutcome{}, false, finishError
	}
	outcome.Warning = "the reject is saved, but the run cannot go on: " + reason + "; " + deployRepairPythonStep
	return outcome, true, nil
}

// NewLiveRunID makes "run-<UTC yyyymmddThhmmss>-<6 hex>" from the time and 3 random bytes.
func NewLiveRunID(now time.Time, randomSource io.Reader) (string, error) {
	randomBytes := make([]byte, liveRunIDRandomByteCount)
	if _, err := io.ReadFull(randomSource, randomBytes); err != nil {
		return "", deployerrors.NewErrDeployDependencyUnavailable(liveRunRandomSourceProgram, liveRunRandomSourceReason, err)
	}
	return liveRunIDPrefix + now.UTC().Format(liveRunIDTimeLayout) + "-" + hex.EncodeToString(randomBytes), nil
}

// DeployEntryID is the scheduler entry id of a Forge folder: forge-<first 12 hex of sha256(folder)>.
func DeployEntryID(absoluteForgeDirectory string) string {
	folderHash := sha256.Sum256([]byte(absoluteForgeDirectory))
	return deployEntryIDPrefix + hex.EncodeToString(folderHash[:])[:deployEntryIDHexLength]
}

// CanaryRunsRequired is how many good runs in a row the canary needs: the intent's canary_runs, at least 1 (D05).
func CanaryRunsRequired(intent *intakemodels.IntentContract) int {
	if intent == nil || intent.CanaryRuns < 1 {
		return 1
	}
	return intent.CanaryRuns
}

// PlanSchedule chooses what to install. When both zones keep the same UTC offset for the next year the scheduler
// fires at the schedule's own times (calendar); otherwise, or when launchd would need no or too many intervals, it
// fires every minute and Forge filters the fire times itself (minute_tick, D08).
func PlanSchedule(schedule types.Schedule, workflowZone, machineZone *time.Location, now time.Time) (mode string, crontabFields string, intervals []types.CalendarInterval) {
	if !zonesKeepTheSameOffset(workflowZone, machineZone, now) {
		return deploymodels.ScheduleModeMinuteTick, minuteTickCrontabFields, nil
	}
	intervals = calendarIntervalsOf(schedule)
	if len(intervals) == 0 || len(intervals) > maxCalendarIntervals {
		return deploymodels.ScheduleModeMinuteTick, minuteTickCrontabFields, nil
	}
	return deploymodels.ScheduleModeCalendar, schedule.Canonical, intervals
}

// --- Deploy helpers, in the order Deploy calls them ---

// loadIntentAllowedToDeploy loads the intent and refuses an autonomy level the workflow may not have (R04).
func (service *deployService) loadIntentAllowedToDeploy() (*intakemodels.IntentContract, error) {
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return nil, err
	}
	if err := guardDeployAutonomyAllowed(intent); err != nil {
		return nil, err
	}
	return intent, nil
}

// deployScheduleOfSpec parses the trigger's schedule (cron, else every) and loads its zone (tz, else the owner's zone).
// The S10 errors come back unchanged.
func deployScheduleOfSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (types.Schedule, *time.Location, error) {
	if err := guardDeployTrigger(spec); err != nil {
		return types.Schedule{}, nil, err
	}
	scheduleText := spec.Trigger.Cron
	if scheduleText == "" {
		scheduleText = spec.Trigger.Every
	}
	schedule, err := cron.Parse(scheduleText)
	if err != nil {
		return types.Schedule{}, nil, err
	}
	zoneName := spec.Trigger.Timezone
	if zoneName == "" {
		zoneName = intent.OwnerTimezone
	}
	workflowZone, err := cron.LoadZone(zoneName)
	if err != nil {
		return types.Schedule{}, nil, err
	}
	return schedule, workflowZone, nil
}

// productFramework is the framework of the built product: the given one of a restore, else the one the spec is for. It is
// the contract's, except when the user signed again for another one while an update ran and the old version comes back.
// A spec from before the target existed names none; then the contract decides.
func productFramework(intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec, framework string) (string, error) {
	if framework != "" {
		return intake.FrameworkOf(&intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: framework}})
	}
	if spec.Target == nil {
		return intake.FrameworkOf(intent)
	}
	return intake.FrameworkOf(&intakemodels.IntentContract{Target: spec.Target})
}

// findRunnableProject returns the absolute path of node (it goes into the scheduler entry), checks that the project
// folder holds the compiled src/main.ts, and for a framework export also finds its program and entry file. A version
// to restore names its framework and its Python itself.
func (service *deployService) findRunnableProject(ctx context.Context, intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec, versionToRestore *types.RestoreDeploymentRequest) (types.RunnableProject, error) {
	restoredFramework := ""
	if versionToRestore != nil {
		restoredFramework = versionToRestore.Framework
	}
	framework, err := productFramework(intent, spec, restoredFramework)
	if err != nil {
		service.logger.Error("the contract's framework is unknown", "error", err)
		return types.RunnableProject{}, err
	}
	project := types.RunnableProject{Framework: framework}
	nodePath, err := service.processRunner.LookPath(service.settings.NodeCommand)
	if err != nil {
		return types.RunnableProject{}, deployerrors.NewErrDeployDependencyUnavailable(deployNodeProgramName, deployNodeNotFoundReason, err)
	}
	project.NodePath = nodePath
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
	if err != nil {
		return types.RunnableProject{}, err
	}
	if framework == intakemodels.FrameworkN8n {
		// Legacy until slice 19: an n8n live run starts the verified TypeScript project, so src/main.ts must exist.
		if err := service.guardCompiledProjectExists(); err != nil {
			return types.RunnableProject{}, err
		}
	}
	if err := service.guardProductProgramExists(program); err != nil {
		return types.RunnableProject{}, err
	}
	if !intake.IsPythonFamilyFramework(project.Framework) {
		return project, nil
	}
	if versionToRestore != nil {
		project.PythonPath = service.pythonOfDeployment(project.Framework, versionToRestore.PythonPath)
		return project, nil
	}
	project.PythonPath, err = service.findReadyPython(ctx, project.Framework)
	return project, err
}

// findReadyPython is the python a deploy of today starts. A product that is not ready is refused, because every
// scheduled run would fail.
func (service *deployService) findReadyPython(ctx context.Context, framework string) (string, error) {
	environment, err := service.checkProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework})
	if err != nil {
		return "", err
	}
	if environment.Status != types.ProductEnvironmentReady {
		service.logger.Error("the product's Python environment is not ready", "framework", framework, "status", environment.Status, "reason", environment.Reason)
		return "", deployerrors.NewErrFrameworkExportNotInstalled(framework, environment.Reason, pythonPackagesInstallStep)
	}
	return environment.PythonPath, nil
}

// checkProductEnvironment asks the one function that knows whether a Python product can run.
func (service *deployService) checkProductEnvironment(ctx context.Context, request types.ProductEnvironmentRequest) (types.ProductEnvironment, error) {
	if service.environmentChecker == nil {
		return types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed, Reason: deployPythonNotCheckedReason}, nil
	}
	return service.environmentChecker.CheckProductEnvironment(ctx, request)
}

// pythonOfDeployment is the python a deployed version runs with: the saved one. A record from before it was saved uses
// the product's own environment when its install finished, else FORGE_PYTHON_COMMAND, else it stays "". An update installs
// into that environment while the old version runs, so one that is not finished never counts.
func (service *deployService) pythonOfDeployment(framework string, savedPython string) string {
	if savedPython != "" {
		return savedPython
	}
	environmentProgram := compiletarget.PythonEnvironmentProgramOf(framework)
	hasEnvironment, err := service.projectFileStore.FileExists(compiletarget.PythonReadyMarkOf(framework))
	if err != nil {
		service.logger.Warn("could not look for the product's Python environment", "framework", framework, "error", err)
	}
	if hasEnvironment {
		return filepath.Join(service.settings.ProjectDirectory, filepath.FromSlash(environmentProgram))
	}
	pythonPath, err := service.processRunner.LookPath(service.settings.PythonCommand)
	if err != nil {
		service.logger.Warn("no python found for a deployment that saved none", "framework", framework, "error", err)
		return ""
	}
	fullPath, err := filepath.Abs(pythonPath)
	if err != nil {
		service.logger.Warn("could not make the python path absolute", "framework", framework, "python", pythonPath, "error", err)
		return ""
	}
	return fullPath
}

// buildSchedulerEntry builds the entry: absolute paths, a minimal PATH, the log file and no secret value (R08, D07).
// A line break, carriage return or NUL in any path is ErrInvalidInput field path (R12).
func (service *deployService) buildSchedulerEntry(schedule types.Schedule, workflowZone *time.Location, project types.RunnableProject) (types.SchedulerEntry, error) {
	mode, crontabFields, intervals := PlanSchedule(schedule, workflowZone, service.settings.MachineZone, service.currentTime())
	environment := []string{
		deployForgeDirectoryEnvironmentName + "=" + service.settings.ForgeDirectory,
		config.InternalCommandsEnvName + "=" + config.InternalCommandsEnvValue,
		deployNodeCommandEnvironmentName + "=" + project.NodePath,
		deployProjectDirectoryEnvironmentName + "=" + service.settings.ProjectDirectory,
		deployPathEnvironmentName + "=" + SchedulerSearchPath(project),
	}
	if project.PythonPath != "" {
		environment = append(environment, deployPythonCommandEnvironmentName+"="+project.PythonPath)
	}
	sort.Strings(environment)
	entry := types.SchedulerEntry{
		ID:                DeployEntryID(service.settings.ForgeDirectory),
		Schedule:          crontabFields,
		ScheduleMode:      mode,
		CalendarIntervals: intervals,
		Command:           service.scheduledRunCommand(),
		Environment:       environment,
		WorkingDirectory:  service.settings.ProjectDirectory,
		LogPath:           filepath.Join(service.settings.ForgeDirectory, deploySchedulerLogFile),
	}
	if err := deployadapters.CheckSchedulerEntry(entry); err != nil {
		return types.SchedulerEntry{}, err
	}
	return entry, nil
}

// SchedulerSearchPath is node's folder, python's folder when it is another one, then the system folders.
func SchedulerSearchPath(project types.RunnableProject) string {
	searchPath := filepath.Dir(project.NodePath)
	if project.PythonPath != "" && filepath.Dir(project.PythonPath) != searchPath {
		searchPath += ":" + filepath.Dir(project.PythonPath)
	}
	return searchPath + ":" + deploySchedulerSystemPath
}

// scheduledRunCommand is what the scheduler runs: forge itself, so Forge keeps one run at a time (D01).
func (service *deployService) scheduledRunCommand() []string {
	return []string{service.settings.ForgeExecutable, "runs", "start", "--scheduled"}
}

// newCanaryDeployment builds the deployment.json of a fresh deploy: status canary, counters at 0.
func (service *deployService) newCanaryDeployment(intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec, schedule types.Schedule, workflowZone *time.Location, entry types.SchedulerEntry) (*deploymodels.Deployment, error) {
	specHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return nil, err
	}
	intentHash, err := service.intentService.IntentHash(intent)
	if err != nil {
		return nil, err
	}
	return &deploymodels.Deployment{
		SchemaVersion:      deploymodels.CurrentDeploymentSchemaVersion,
		Target:             deploymodels.DeployTargetLocalCron,
		Scheduler:          service.deployer.Name(),
		EntryID:            entry.ID,
		Status:             deploymodels.DeploymentStatusCanary,
		SpecHash:           specHash,
		IntentHash:         intentHash,
		Autonomy:           string(intent.Autonomy),
		CanaryRunsRequired: CanaryRunsRequired(intent),
		Schedule:           schedule.Expression,
		TimeZone:           workflowZone.String(),
		ScheduleMode:       entry.ScheduleMode,
		InstalledSchedule:  entry.Schedule,
		Command:            entry.Command,
		DeployedAt:         service.currentTime(),
		RequiredSecrets:    deployRequiredSecretNames(spec),
	}, nil
}

// deployRequiredSecretNames is the spec's secret names, sorted and unique. The model key is not among them: it is
// the user's own OpenRouter key from `forge login`, read from the forge folder, never from the environment (ADR 0008).
func deployRequiredSecretNames(spec *designmodels.WorkflowSpec) []string {
	names := append([]string{}, spec.Secrets...)
	sort.Strings(names)
	uniqueNames := []string{}
	for _, name := range names {
		if len(uniqueNames) == 0 || uniqueNames[len(uniqueNames)-1] != name {
			uniqueNames = append(uniqueNames, name)
		}
	}
	return uniqueNames
}

// schedulerError turns a Deployer failure into a typed error: a program that is missing is
// ErrDeployDependencyUnavailable, a program that failed or a broken crontab block is ErrSchedulerFailed. Typed
// Forge errors (a corrupt fake scheduler file) come back unchanged.
func (service *deployService) schedulerError(operation string, err error) error {
	schedulerName := service.deployer.Name()
	var startError *exec.Error
	if errors.As(err, &startError) {
		return deployerrors.NewErrDeployDependencyUnavailable(startError.Name, schedulerUnavailableReason(startError), err)
	}
	if errors.Is(err, exec.ErrNotFound) {
		return deployerrors.NewErrDeployDependencyUnavailable(schedulerName, deploySchedulerNotFoundReason, err)
	}
	var programError *deployadapters.SchedulerProgramError
	if errors.As(err, &programError) {
		detail := fmt.Sprintf("exit %d: %q", programError.ExitCode, programError.Stderr)
		return deployerrors.NewErrSchedulerFailed(schedulerName, operation, detail, err)
	}
	var typedError types.ExitCoder
	if errors.As(err, &typedError) {
		return err
	}
	return deployerrors.NewErrSchedulerFailed(schedulerName, operation, err.Error(), err)
}

// schedulerUnavailableReason is "not found on PATH" for a missing scheduler program, else the start error's own words
// (for example "permission denied" for a file that is not executable).
func schedulerUnavailableReason(startError *exec.Error) string {
	if errors.Is(startError.Err, exec.ErrNotFound) {
		return deploySchedulerNotFoundReason
	}
	return startError.Err.Error()
}

// blockDeployPhase blocks (or, after Ctrl-C, cancels) phase deploy with the install failure as the reason and returns
// that failure. The saved phase is the same for both.
func (service *deployService) blockDeployPhase(ctx context.Context, installError error) error {
	service.logger.Error("installing the scheduler entry failed", "error", installError)
	stopPhase := service.phaseService.BlockPhase
	if errors.Is(ctx.Err(), context.Canceled) {
		stopPhase = service.phaseService.CancelPhase
	}
	if err := stopPhase(sharedmodels.PhaseDeploy, installError.Error()); err != nil {
		service.logger.Error("blocking phase deploy failed", "error", err)
	}
	return installError
}

// uninstallAfterSaveFailed removes the entry that was just installed, so no entry runs without a deployment.json.
func (service *deployService) uninstallAfterSaveFailed(ctx context.Context, entryID string, saveError error) error {
	service.logger.Error("saving deployment.json failed; removing the scheduler entry again", "error", saveError)
	if err := service.deployer.Uninstall(ctx, entryID); err != nil {
		service.logger.Error("removing the scheduler entry failed", "entry_id", entryID, "error", err)
	}
	return deployerrors.NewErrSavingDeployment(saveError)
}

// appendDeployAudit writes one deploy event (deployed, undeployed, canary_passed) to the audit log.
func (service *deployService) appendDeployAudit(kind string, deployment *deploymodels.Deployment) error {
	return service.phaseService.AppendAudit(sharedmodels.AuditEntry{
		Kind:    kind,
		Subject: deployment.EntryID,
		Detail:  deployment.Scheduler + " " + deployment.InstalledSchedule + " (" + deployment.ScheduleMode + ")",
		By:      shared.AuditAuthorForge,
	})
}

// --- Run helpers, in the order StartRun and DecideRun call them ---

// loadActiveDeployment returns the deployment; none, or an undeployed one, is ErrDeploymentNotFound.
func (service *deployService) loadActiveDeployment() (*deploymodels.Deployment, error) {
	deployment, err := service.deploymentRepository.FindDeployment()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, deployerrors.NewErrDeploymentNotFound(service.deploymentRepository.StorageLocation())
	}
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}
	if deployment.Status == deploymodels.DeploymentStatusUndeployed {
		return nil, deployerrors.NewErrDeploymentNotFound(service.deploymentRepository.StorageLocation())
	}
	return deployment, nil
}

// dueFireTimes lists the fire times in (later of last_fire_at and now − 5 minutes, now] (R17, D16).
func (service *deployService) dueFireTimes(deployment *deploymodels.Deployment) ([]time.Time, error) {
	schedule, err := cron.Parse(deployment.Schedule)
	if err != nil {
		return nil, err
	}
	workflowZone, err := cron.LoadZone(deployment.TimeZone)
	if err != nil {
		return nil, err
	}
	now := service.currentTime()
	from := now.Add(-fireCatchUpWindow)
	if deployment.LastFireAt != nil && deployment.LastFireAt.After(from) {
		from = *deployment.LastFireAt
	}
	return cron.NextFireTimes(schedule, workflowZone, from, now), nil
}

// newLiveRun makes a new run: a fresh run id, the trigger, and canary while the deployment is in its canary.
func (service *deployService) newLiveRun(deployment *deploymodels.Deployment, scheduled bool) (liveRun, error) {
	now := service.currentTime()
	runID, err := NewLiveRunID(now, service.randomSource)
	if err != nil {
		return liveRun{}, err
	}
	trigger := deploymodels.RunTriggerManual
	if scheduled {
		trigger = deploymodels.RunTriggerSchedule
	}
	return liveRun{runID: runID, trigger: trigger, canary: deployment.Status == deploymodels.DeploymentStatusCanary, startedAt: now}, nil
}

// resumedRun rebuilds a waiting run from its first index entry (canary flag and start time).
func (service *deployService) resumedRun(runID string) (liveRun, error) {
	entries, err := service.runRepository.ListRunIndexEntries()
	if err != nil {
		return liveRun{}, shared.LoadingDeployFilesError(service.logger, err)
	}
	for _, entry := range entries {
		if entry.RunID == runID {
			return liveRun{runID: runID, trigger: deploymodels.RunTriggerResume, canary: entry.Canary, startedAt: entry.StartedAt}, nil
		}
	}
	return liveRun{runID: runID, trigger: deploymodels.RunTriggerResume, startedAt: service.currentTime()}, nil
}

// takeRunLock takes the one-run lock and returns it. It returns a skip reason (and no lock) when a scheduled tick must
// give way; a manual run, an approve or a reject gets ErrRunInProgress instead. A lock that vanishes while it is
// checked is tried once more.
func (service *deployService) takeRunLock(run liveRun, scheduled bool) (*heldRunLock, string, error) {
	content, err := service.runLockContent(run.runID)
	if err != nil {
		return nil, "", err
	}
	for attempt := 1; attempt <= 2; attempt++ {
		taken, err := service.runLock.TryAcquire(content)
		if err != nil {
			return nil, "", savingDeployFilesError(service.logger, err)
		}
		if taken {
			return &heldRunLock{content: content}, "", nil
		}
		holder, err := service.runLock.ReadHolder()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, "", shared.LoadingDeployFilesError(service.logger, err)
		}
		skipReason, err := service.handleHeldRunLock(holder, content, scheduled)
		if skipReason != "" || err != nil {
			return nil, skipReason, err
		}
		return &heldRunLock{content: content}, "", nil
	}
	skipReason, err := liveRunLockHeldAnswer("", scheduled, liveRunLockBusyReason)
	return nil, skipReason, err
}

// runLockContent is the lock file's JSON: the run id and the time the lock is taken. It is the time of taking, not the
// run's first start, so the lock of a run resumed hours later does not look stale the moment it is taken (R19).
func (service *deployService) runLockContent(runID string) ([]byte, error) {
	lockContent := liveRunLockContent{RunID: runID, StartedAt: service.currentTime().UTC().Format(time.RFC3339)}
	content, err := json.Marshal(lockContent)
	if err != nil {
		return nil, deployerrors.NewErrSavingDeployment(err)
	}
	return content, nil
}

// handleHeldRunLock decides what to do with a lock another run holds: a fresh holder wins; a stale one is replaced
// through ReplaceStale, which fails when another process got there first or a takeover file is left (D20).
func (service *deployService) handleHeldRunLock(holder []byte, content []byte, scheduled bool) (string, error) {
	holderRunID, stale := readLiveRunLockHolder(holder, service.currentTime(), service.settings.RunTimeout)
	if !stale {
		return liveRunLockHeldAnswer(holderRunID, scheduled, fmt.Sprintf(liveRunLockStillRunningFormat, holderRunID))
	}
	replaced, err := service.runLock.ReplaceStale(holder, content)
	if err != nil {
		return "", savingDeployFilesError(service.logger, err)
	}
	if !replaced {
		service.logger.Warn("the stale run lock could not be taken over; if no run is going on, remove "+runLockTakeoverFile,
			"holder_run_id", holderRunID)
		return liveRunLockHeldAnswer(holderRunID, scheduled, liveRunLockTakeoverRefusedReason)
	}
	service.logger.Warn("took over a stale run lock", "holder_run_id", holderRunID)
	return "", nil
}

// liveRunLockHeldAnswer is the skip reason for a scheduled tick, or ErrRunInProgress for everything else.
func liveRunLockHeldAnswer(holderRunID string, scheduled bool, skipReason string) (string, error) {
	if scheduled {
		return skipReason, nil
	}
	return "", deployerrors.NewErrRunInProgress(holderRunID)
}

// releaseRunLock gives our lock back. It removes the lock file only while it still holds our own bytes, so a lock
// another process took over is never deleted. It runs deferred, so a failure is logged: the next run treats the lock
// as stale.
func (service *deployService) releaseRunLock(heldLock *heldRunLock) {
	holder, err := service.runLock.ReadHolder()
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		service.logger.Error("reading the run lock before releasing it failed; leaving it in place", "error", err)
		return
	}
	if !bytes.Equal(holder, heldLock.content) {
		service.logger.Warn("the run lock now belongs to another run; leaving it in place")
		return
	}
	if err := service.runLock.Release(); err != nil {
		service.logger.Error("releasing the run lock failed", "error", err)
	}
}

// refreshRunLock writes a new start time into our lock before another auto-approval round, so a run with several
// rounds never looks stale to a tick (R19). False means the lock is no longer ours, and the rounds stop.
func (service *deployService) refreshRunLock(heldLock *heldRunLock, runID string) (bool, error) {
	freshContent, err := service.runLockContent(runID)
	if err != nil {
		return false, err
	}
	refreshed, err := service.runLock.ReplaceStale(heldLock.content, freshContent)
	if err != nil {
		return false, savingDeployFilesError(service.logger, err)
	}
	if !refreshed {
		service.logger.Warn("the run lock could not be refreshed; stopping the auto-approval rounds", "run_id", runID)
		return false, nil
	}
	heldLock.content = freshContent
	return true, nil
}

// recordSkippedRun writes a skipped index entry for a scheduled tick that gave way to another run.
func (service *deployService) recordSkippedRun(deployment *deploymodels.Deployment, run liveRun, skipReason string) (deploymodels.RunOutcome, error) {
	result := liveRunResult{status: deploymodels.RunStatusSkipped, reason: skipReason}
	if err := service.appendRunEntry(run, result); err != nil {
		return deploymodels.RunOutcome{}, err
	}
	service.logger.Info("scheduled run skipped", "run_id", run.runID, "reason", skipReason)
	return liveRunOutcomeOf(deployment, run, result), nil
}

// claimFireTime re-checks under the lock that a fire time is due and saves the latest one as last_fire_at, so a
// second tick for the same fire finds nothing to do.
func (service *deployService) claimFireTime(deployment *deploymodels.Deployment) (bool, error) {
	dueFireTimes, err := service.dueFireTimes(deployment)
	if err != nil || len(dueFireTimes) == 0 {
		return false, err
	}
	latestFireTime := dueFireTimes[len(dueFireTimes)-1]
	deployment.LastFireAt = &latestFireTime
	if err := service.saveDeployment(deployment); err != nil {
		return false, err
	}
	return true, nil
}

// refuseChangedSpec stops a run when spec.yaml is not the deployed one: the live version is immutable (R20).
func (service *deployService) refuseChangedSpec(deployment *deploymodels.Deployment, run liveRun) error {
	spec, err := service.specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return err
	}
	currentHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return err
	}
	if currentHash == deployment.SpecHash {
		return nil
	}
	changedError := deployerrors.NewErrDeployedSpecChanged(deployment.SpecHash, currentHash)
	if err := service.appendRunEntry(run, liveRunResult{status: deploymodels.RunStatusRefused, reason: changedError.Error()}); err != nil {
		return err
	}
	return changedError
}

// refuseMissingSecrets reads the run's secrets (Forge's environment plus the filled .env values, feature 006) into
// run, and stops the run when a required secret is unset or blank there; the run ends failed (R39). An unreadable
// .env ends it failed too. Only the names are written anywhere.
func (service *deployService) refuseMissingSecrets(deployment *deploymodels.Deployment, run *liveRun) error {
	secrets, err := service.loadRunSecrets()
	if err != nil {
		return service.failRunWithoutSecrets(deployment, *run, err)
	}
	run.secrets = secrets
	missingNames := missingDeploySecrets(deployment.RequiredSecrets, secrets.Variables)
	if len(missingNames) == 0 {
		return nil
	}
	result := liveRunResult{status: deploymodels.RunStatusFailed, errorCode: LiveRunErrorSecretMissing, reason: strings.Join(missingNames, ", ")}
	if _, err := service.finishRun(deployment, *run, result); err != nil {
		return err
	}
	return deployerrors.NewErrRunSecretMissing(missingNames)
}

// loadRunSecrets is Forge's environment plus the filled .env values; without the secret service it is Forge's
// environment only.
func (service *deployService) loadRunSecrets() (buildmodels.SecretEnvironment, error) {
	if service.secretEnvFileService == nil {
		return buildmodels.SecretEnvironment{Variables: service.settings.BaseEnvironment}, nil
	}
	return service.secretEnvFileService.SecretEnvironment()
}

// failRunWithoutSecrets ends the run failed with error code secret_env_unreadable when .env cannot be read, and
// returns the read error. The reason is the error's code, never the file's text.
func (service *deployService) failRunWithoutSecrets(deployment *deploymodels.Deployment, run liveRun, readError error) error {
	result := liveRunResult{status: deploymodels.RunStatusFailed, errorCode: LiveRunErrorSecretEnvUnreadable, reason: LiveRunErrorSecretEnvUnreadable}
	if _, err := service.finishRun(deployment, run, result); err != nil {
		return err
	}
	return readError
}

// runAndRecord records the run as running, runs node (with auto-approval rounds), writes the final entry and counts
// the canary run. A failed workflow run is a result, not an error (Q03).
func (service *deployService) runAndRecord(ctx context.Context, deployment *deploymodels.Deployment, run liveRun, heldLock *heldRunLock) (deploymodels.RunOutcome, error) {
	if err := service.appendRunEntry(run, liveRunResult{status: deploymodels.RunStatusRunning}); err != nil {
		return deploymodels.RunOutcome{}, err
	}
	result, stopError := service.runNodeWithAutoApproval(ctx, deployment, run, heldLock)
	if stopError == nil {
		result, stopError = service.checkFinishedRun(ctx, result)
	}
	outcome, err := service.finishRun(deployment, run, result)
	if stopError != nil {
		return outcome, stopError
	}
	return outcome, err
}

// checkFinishedRun checks the framework at the end of every finished run. A run that fails the check is recorded as
// failed, so it never counts as a good canary run. A failed run is still checked at its end; only a waiting run is
// checked when it ends.
func (service *deployService) checkFinishedRun(ctx context.Context, result liveRunResult) (liveRunResult, error) {
	if result.status == deploymodels.RunStatusWaitingApproval {
		return result, nil
	}
	err := service.guardFramework(ctx, intake.FrameworkStageRun, intake.FrameworkCheckEnd)
	if err == nil {
		return result, nil
	}
	if result.status == deploymodels.RunStatusSucceeded {
		result.status, result.errorCode, result.reason = deploymodels.RunStatusFailed, errorCodeOfCheck(err), err.Error()
		return result, err
	}
	if errorCodeOfCheck(err) == "framework_check_not_saved" {
		return result, err
	}
	service.logger.Warn("the framework check at the end of the failed run failed too", "error", err)
	return result, nil
}

// errorCodeOfCheck is the code of a typed error, "" for any other.
func errorCodeOfCheck(err error) string {
	var codedError types.ErrorCoder
	if errors.As(err, &codedError) {
		return codedError.ErrorCode()
	}
	return ""
}

// runNodeWithAutoApproval runs node; while the run waits for approval and the autonomy level allows it, it refreshes
// the run lock, approves the pending entries and runs the same run id again, at most 10 rounds (R26).
func (service *deployService) runNodeWithAutoApproval(ctx context.Context, deployment *deploymodels.Deployment, run liveRun, heldLock *heldRunLock) (liveRunResult, error) {
	result, err := service.runNodeOnce(ctx, run, run.trigger, deployment)
	autoApproved := 0
	rounds := 0
	for err == nil && shouldAutoApproveAgain(result, deployment, rounds) {
		refreshed, refreshError := service.refreshRunLock(heldLock, run.runID)
		if refreshError != nil || !refreshed {
			err = refreshError
			break
		}
		decided, decideError := service.autoApprovePending(run.runID, deployment.Autonomy)
		if decideError != nil || decided == 0 {
			err = decideError
			break
		}
		rounds++
		autoApproved += decided
		result, err = service.runNodeOnce(ctx, run, deploymodels.RunTriggerResume, deployment)
	}
	if rounds == maxAutoApprovalRounds && result.status == deploymodels.RunStatusWaitingApproval {
		service.logger.Warn("the run still waits for approval after the last auto-approval round", "run_id", run.runID, "rounds", rounds)
	}
	result.autoApproved = autoApproved
	return result, err
}

// runNodeOnce runs `node src/main.ts --run-once --run-id <id>`, saves its redacted output and reads its result.
func (service *deployService) runNodeOnce(ctx context.Context, run liveRun, trigger string, deployment *deploymodels.Deployment) (liveRunResult, error) {
	attemptStartedAt := service.currentTime()
	runner, request, err := service.liveRunProgram(deployment, run)
	if err != nil {
		return liveRunResult{status: deploymodels.RunStatusFailed}, err
	}
	nodeResult, err := runner.Run(ctx, request)
	if err != nil {
		return liveRunStartFailure(ctx, deployment, err)
	}
	result := liveRunResultOfNode(run.runID, nodeResult)
	if err := service.saveRunOutput(run, trigger, attemptStartedAt, nodeResult); err != nil {
		return result, err
	}
	return result, nil
}

// liveRunProgram picks what one live run starts through productProgram: `node src/main.ts --run-once --run-id <id>`
// for Node products and `<environment>/python main.py --run-once --run-id <id>` for Python products. n8n has an
// explicit legacy branch until slice 19 makes it run inside n8n; an unknown framework returns its typed error and
// never falls back to the TypeScript project.
func (service *deployService) liveRunProgram(deployment *deploymodels.Deployment, run liveRun) (types.NodeRunner, types.NodeRunRequest, error) {
	framework := deployment.Framework
	runID := run.runID
	request := types.NodeRunRequest{
		Environment: service.runEnvironment(run.secrets.Variables),
		Timeout:     service.settings.RunTimeout,
	}
	if framework == intakemodels.FrameworkN8n {
		// Legacy until slice 19: the n8n export itself runs inside n8n, so today's verified TypeScript project runs.
		service.logger.Warn("n8n live runs use the legacy TypeScript project until slice 19", "run_id", runID)
		request.Directory = service.settings.ProjectDirectory
		request.Arguments = append(append([]string{}, liveRunNodeArguments...), runID)
		return service.nodeRunner, request, nil
	}
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
	if err != nil {
		return nil, types.NodeRunRequest{}, err
	}
	request.Directory = program.DirectoryIn(service.settings.ProjectDirectory)
	request.Arguments = program.RunArguments(runID)
	if program.Runtime == shared.RuntimePython {
		request.Program = run.pythonPath
		request.Environment = withProjectDirectory(compiletarget.WithoutForeignPythonVariables(request.Environment), service.settings.ProjectDirectory)
		request.Environment = compiletarget.WithCrewAIStorage(request.Environment, filepath.Join(service.settings.ProjectDirectory, filepath.FromSlash(compiletarget.CrewAIStorageDirectory)))
		return service.pythonRunner, request, nil
	}
	return service.nodeRunner, request, nil
}

// withProjectDirectory sets FORGE_PROJECT_DIR to the Forge project folder, so a Python export finds the project's
// connectors.json there when its own folder has none.
func withProjectDirectory(environment []string, projectDirectory string) []string {
	withDirectory := []string{}
	for _, environmentValue := range environment {
		if !strings.HasPrefix(environmentValue, deployProjectDirectoryEnvironmentName+"=") {
			withDirectory = append(withDirectory, environmentValue)
		}
	}
	return append(withDirectory, deployProjectDirectoryEnvironmentName+"="+projectDirectory)
}

// runEnvironment is the run's environment (Forge's own plus the filled .env values) with FORGE_DIR set to the
// absolute Forge folder.
func (service *deployService) runEnvironment(secretVariables []string) []string {
	environment := []string{}
	for _, environmentValue := range secretVariables {
		if !strings.HasPrefix(environmentValue, deployForgeDirectoryEnvironmentName+"=") {
			environment = append(environment, environmentValue)
		}
	}
	return append(environment, deployForgeDirectoryEnvironmentName+"="+service.settings.ForgeDirectory)
}

// liveRunStartFailure turns a NodeRunner error into the run's result: the caller cancelled, the run timed out, or the
// program (node, or the saved python when its environment was deleted) could not start.
func liveRunStartFailure(ctx context.Context, deployment *deploymodels.Deployment, err error) (liveRunResult, error) {
	if ctx.Err() != nil {
		return liveRunResult{status: deploymodels.RunStatusFailed, errorCode: liveRunErrorCancelled}, ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return liveRunResult{status: deploymodels.RunStatusFailed, errorCode: liveRunErrorTimeout}, nil
	}
	if intake.IsPythonFamilyFramework(deployment.Framework) {
		dependencyError := deployerrors.NewErrDeployDependencyUnavailable(deployPythonProgramName, deployPythonCannotStartReason, err)
		return liveRunResult{status: deploymodels.RunStatusFailed, errorCode: liveRunErrorPythonUnavailable}, dependencyError
	}
	dependencyError := deployerrors.NewErrDeployDependencyUnavailable(deployNodeProgramName, deployNodeCannotStartReason, err)
	return liveRunResult{status: deploymodels.RunStatusFailed, errorCode: liveRunErrorNodeUnavailable}, dependencyError
}

// liveRunResultOfNode reads the run's status from the last non-blank stdout line (S34 RunSummary) when it is this run's
// summary, else from the exit code: 0 succeeded, 3 waiting_approval, anything else failed (R22).
func liveRunResultOfNode(runID string, nodeResult types.NodeRunResult) liveRunResult {
	exitCode := nodeResult.ExitCode
	summary, found := lastLiveRunSummary(nodeResult.Stdout)
	if found && summary.RunID == runID && isLiveRunSummaryStatus(summary.Status) {
		return liveRunResult{status: summary.Status, exitCode: &exitCode, failedNode: summary.FailedNode, errorCode: summary.ErrorCode}
	}
	switch exitCode {
	case 0:
		return liveRunResult{status: deploymodels.RunStatusSucceeded, exitCode: &exitCode}
	case liveRunExitWaitingApproval:
		return liveRunResult{status: deploymodels.RunStatusWaitingApproval, exitCode: &exitCode}
	default:
		return liveRunResult{status: deploymodels.RunStatusFailed, exitCode: &exitCode, errorCode: liveRunExitErrorPrefix + strconv.Itoa(exitCode)}
	}
}

// lastLiveRunSummary parses the last non-blank line of stdout as a RunSummary.
func lastLiveRunSummary(stdout []byte) (liveRunSummary, bool) {
	lines := strings.Split(string(stdout), "\n")
	for lineIndex := len(lines) - 1; lineIndex >= 0; lineIndex-- {
		line := strings.TrimSpace(lines[lineIndex])
		if line == "" {
			continue
		}
		var summary liveRunSummary
		if err := json.Unmarshal([]byte(line), &summary); err != nil {
			return liveRunSummary{}, false
		}
		return summary, true
	}
	return liveRunSummary{}, false
}

// isLiveRunSummaryStatus reports whether a summary status is one the runtime may print.
func isLiveRunSummaryStatus(status string) bool {
	return status == deploymodels.RunStatusSucceeded || status == deploymodels.RunStatusFailed || status == deploymodels.RunStatusWaitingApproval
}

// saveRunOutput appends the attempt's header and its stdout and stderr to runs/<id>/output.log, with the run's .env
// values and every literal secret S13 finds redacted.
func (service *deployService) saveRunOutput(run liveRun, trigger string, attemptStartedAt time.Time, nodeResult types.NodeRunResult) error {
	header := fmt.Sprintf(outputHeaderFormat, trigger, attemptStartedAt.UTC().Format(time.RFC3339), nodeResult.ExitCode)
	// Each stream is hidden on its own, so the start of a value that ends a cut stream is found.
	stdout := build.HideSecrets(string(nodeResult.Stdout), run.secrets.SecretValues)
	stderr := build.HideSecrets(string(nodeResult.Stderr), run.secrets.SecretValues)
	text := header + deployOutputWithTrailingNewline(stdout) + deployOutputWithTrailingNewline(stderr)
	if err := service.runRepository.AppendRunOutput(run.runID, shared.RedactText(text, service.secretScanner)); err != nil {
		return savingDeployFilesError(service.logger, err)
	}
	return nil
}

// deployOutputWithTrailingNewline adds a newline to text that does not end with one; empty text stays empty.
func deployOutputWithTrailingNewline(text string) string {
	if text == "" || strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}

// autoApprovePending approves every pending entry of the run as "autonomy". An expired entry is left alone (D12).
func (service *deployService) autoApprovePending(runID string, autonomy string) (int, error) {
	pendingNodeIDs, err := service.approvalService.PendingNodeIDs(runID)
	if err != nil {
		return 0, err
	}
	decided := 0
	for _, nodeID := range pendingNodeIDs {
		decision := deploymodels.ApprovalDecision{RunID: runID, NodeID: nodeID, Decision: deploymodels.ApprovalStatusApproved,
			DecidedBy: deploymodels.ApprovalDeciderAutonomy, Reason: fmt.Sprintf(autoApprovalReasonFormat, autonomy)}
		_, err := service.approvalService.DecideApproval(decision)
		var expiredError *deployerrors.ErrApprovalExpired
		if errors.As(err, &expiredError) {
			service.logger.Info("not auto-approving an expired approval", "run_id", runID, "node_id", nodeID)
			continue
		}
		if err != nil {
			return decided, err
		}
		decided++
	}
	return decided, nil
}

// finishRun writes the run's final index entry, counts the canary run and returns the outcome.
func (service *deployService) finishRun(deployment *deploymodels.Deployment, run liveRun, result liveRunResult) (deploymodels.RunOutcome, error) {
	if err := service.appendRunEntry(run, result); err != nil {
		return liveRunOutcomeOf(deployment, run, result), err
	}
	if err := service.countCanaryRun(deployment, run, result.status); err != nil {
		return liveRunOutcomeOf(deployment, run, result), err
	}
	service.logger.Info("run finished", "run_id", run.runID, "status", result.status, "error_code", result.errorCode)
	return liveRunOutcomeOf(deployment, run, result), nil
}

// countCanaryRun adds a good canary run or resets the count after a failed one, and passes the canary when enough
// runs in a row succeeded (R24, R25). A waiting run neither counts nor resets.
func (service *deployService) countCanaryRun(deployment *deploymodels.Deployment, run liveRun, status string) error {
	if !run.canary || deployment.Status != deploymodels.DeploymentStatusCanary {
		return nil
	}
	switch status {
	case deploymodels.RunStatusSucceeded:
		deployment.GoodCanaryRuns++
	case deploymodels.RunStatusFailed:
		deployment.GoodCanaryRuns = 0
		service.logger.Warn("a canary run failed; the canary count starts again", "run_id", run.runID)
	default:
		return nil
	}
	// Enough good runs in a row: record gate canary_slo, complete phase deploy and go live.
	wentLive := false
	if deployment.GoodCanaryRuns >= deployment.CanaryRunsRequired {
		wentLive = service.passCanary(deployment)
	}
	if err := service.saveDeployment(deployment); err != nil {
		return err
	}
	if !wentLive {
		return nil
	}
	return service.appendDeployAudit(auditKindCanaryPassed, deployment)
}

// passCanary approves gate canary_slo as the verifier, completes phase deploy and makes the deployment live. When the
// phase cannot pass (for example it went stale), the error is logged and the deployment stays canary.
func (service *deployService) passCanary(deployment *deploymodels.Deployment) bool {
	note := fmt.Sprintf(canaryGateNoteFormat, deployment.GoodCanaryRuns, deployment.CanaryRunsRequired)
	gate := sharedmodels.GateRecord{Gate: sharedmodels.GateCanarySLO, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderVerifier, Note: note}
	if err := service.phaseService.RecordGate(gate); err != nil {
		service.logger.Error("recording the canary gate failed; the deployment stays canary", "error", err)
		return false
	}
	if err := service.phaseService.CompletePhase(sharedmodels.PhaseDeploy); err != nil {
		service.logger.Error("completing phase deploy failed; the deployment stays canary", "error", err)
		return false
	}
	liveAt := service.currentTime()
	deployment.Status = deploymodels.DeploymentStatusLive
	deployment.LiveAt = &liveAt
	return true
}

// appendRunEntry writes one index line for the run. Every status but running is final and gets a finish time.
func (service *deployService) appendRunEntry(run liveRun, result liveRunResult) error {
	now := service.currentTime()
	entry := deploymodels.RunIndexEntry{
		SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion,
		RunID:         run.runID,
		Status:        result.status,
		Trigger:       run.trigger,
		Canary:        run.canary,
		ExitCode:      result.exitCode,
		FailedNode:    result.failedNode,
		ErrorCode:     result.errorCode,
		Reason:        result.reason,
		AutoApproved:  result.autoApproved,
		StartedAt:     run.startedAt,
		RecordedAt:    now,
	}
	if result.status != deploymodels.RunStatusRunning {
		entry.FinishedAt = &now
	}
	if err := service.runRepository.AppendRunIndexEntry(entry); err != nil {
		return savingDeployFilesError(service.logger, err)
	}
	return nil
}

// liveRunOutcomeOf is what the command prints about the run.
func liveRunOutcomeOf(deployment *deploymodels.Deployment, run liveRun, result liveRunResult) deploymodels.RunOutcome {
	return deploymodels.RunOutcome{
		RunID:              run.runID,
		Status:             result.status,
		Trigger:            run.trigger,
		FailedNode:         result.failedNode,
		ErrorCode:          result.errorCode,
		Reason:             result.reason,
		Canary:             run.canary,
		AutoApproved:       result.autoApproved,
		DeploymentStatus:   deployment.Status,
		GoodCanaryRuns:     deployment.GoodCanaryRuns,
		CanaryRunsRequired: deployment.CanaryRunsRequired,
		Warning:            run.warning,
	}
}

// saveDeployment writes deployment.json; a failure is logged and wrapped.
func (service *deployService) saveDeployment(deployment *deploymodels.Deployment) error {
	if err := service.deploymentRepository.SaveDeployment(deployment); err != nil {
		return savingDeployFilesError(service.logger, err)
	}
	return nil
}

// --- Schedule planning, used by PlanSchedule ---

// zonesKeepTheSameOffset reports whether both zones have the same UTC offset at every 15-minute step of the next
// 366 days, so the machine's crontab times mean the workflow's times.
func zonesKeepTheSameOffset(workflowZone, machineZone *time.Location, now time.Time) bool {
	stepCount := int(zoneCheckDays * 24 * time.Hour / zoneCheckStep)
	for step := 0; step <= stepCount; step++ {
		instant := now.Add(time.Duration(step) * zoneCheckStep)
		_, workflowOffset := instant.In(workflowZone).Zone()
		_, machineOffset := instant.In(machineZone).Zone()
		if workflowOffset != machineOffset {
			return false
		}
	}
	return true
}

// calendarIntervalsOf expands a schedule into launchd intervals: a full field is left out, the other fields are
// multiplied, and two restricted day fields give the union of both (cron's OR rule). It returns nil when every field
// is full (every minute) or when there would be more than 256 intervals.
func calendarIntervalsOf(schedule types.Schedule) []types.CalendarInterval {
	months := calendarFieldValues(schedule.Months, calendarMonthsInYear)
	dayChoices := calendarDayChoices(schedule)
	hours := calendarFieldValues(schedule.Hours, calendarHoursInDay)
	minutes := calendarFieldValues(schedule.Minutes, calendarMinutesInHour)
	if len(months)*len(dayChoices)*len(hours)*len(minutes) > maxCalendarIntervals {
		return nil
	}
	intervals := []types.CalendarInterval{}
	for _, month := range months {
		for _, dayChoice := range dayChoices {
			for _, hour := range hours {
				for _, minute := range minutes {
					intervals = append(intervals, types.CalendarInterval{Month: month, Day: dayChoice.Day, Weekday: dayChoice.Weekday, Hour: hour, Minute: minute})
				}
			}
		}
	}
	if len(intervals) == 1 && intervals[0] == (types.CalendarInterval{}) {
		return nil
	}
	sortCalendarIntervals(intervals)
	return intervals
}

// calendarFieldValues returns one pointer per value, or a single nil ("any") when the field holds every value.
func calendarFieldValues(values []int, fullCount int) []*int {
	if len(values) == fullCount {
		return []*int{nil}
	}
	pointers := []*int{}
	for _, value := range values {
		pointers = append(pointers, calendarValuePointer(value))
	}
	return pointers
}

// calendarDayChoices returns the day part of the intervals: restricted days of the month, restricted weekdays, both
// (as a union), or one "any day" choice.
func calendarDayChoices(schedule types.Schedule) []types.CalendarInterval {
	dayChoices := []types.CalendarInterval{}
	if schedule.DayOfMonthRestricted {
		for _, day := range schedule.DaysOfMonth {
			dayChoices = append(dayChoices, types.CalendarInterval{Day: calendarValuePointer(day)})
		}
	}
	if schedule.DayOfWeekRestricted {
		for _, weekday := range schedule.DaysOfWeek {
			dayChoices = append(dayChoices, types.CalendarInterval{Weekday: calendarValuePointer(weekday)})
		}
	}
	if len(dayChoices) == 0 {
		dayChoices = append(dayChoices, types.CalendarInterval{})
	}
	return dayChoices
}

// sortCalendarIntervals orders intervals by (Month, Day, Weekday, Hour, Minute), "any" first.
func sortCalendarIntervals(intervals []types.CalendarInterval) {
	sort.SliceStable(intervals, func(first, second int) bool {
		firstKey := calendarSortKey(intervals[first])
		secondKey := calendarSortKey(intervals[second])
		for keyIndex := range firstKey {
			if firstKey[keyIndex] != secondKey[keyIndex] {
				return firstKey[keyIndex] < secondKey[keyIndex]
			}
		}
		return false
	})
}

// calendarSortKey is an interval as five numbers, with -1 for "any".
func calendarSortKey(interval types.CalendarInterval) [5]int {
	return [5]int{
		calendarValueOrAny(interval.Month), calendarValueOrAny(interval.Day), calendarValueOrAny(interval.Weekday),
		calendarValueOrAny(interval.Hour), calendarValueOrAny(interval.Minute),
	}
}

// calendarValueOrAny returns the value, or -1 for nil ("any").
func calendarValueOrAny(value *int) int {
	if value == nil {
		return -1
	}
	return *value
}

// calendarValuePointer returns a pointer to a copy of the value.
func calendarValuePointer(value int) *int {
	return &value
}

// --- Error wrapping shared by the deploy, approval and run query services ---

// savingDeployFilesError logs a failed write of a deploy file and wraps it in ErrSavingDeployment.
func savingDeployFilesError(logger *slog.Logger, err error) error {
	var typedError types.ExitCoder
	if errors.As(err, &typedError) {
		return err
	}
	logger.Error("writing a deploy file failed", "error", err)
	return deployerrors.NewErrSavingDeployment(err)
}
