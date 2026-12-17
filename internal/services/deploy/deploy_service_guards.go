package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
)

// Reasons given when a deploy guard refuses.
const (
	deployTargetReason            = "must be local-cron"
	autonomyFinancialReasonFormat = "%q is an irreversible financial action"
	autonomyUnansweredReason      = "the irreversible actions were assumed, not answered by the user"
)

// pythonPackagesInstallStep is what the user does when the Python packages of a product are not ready.
const pythonPackagesInstallStep = "the build again and say yes to installing its packages"

// guardDeployTarget allows only the local-cron target (exact spelling).
func guardDeployTarget(target string) error {
	if target != deploymodels.DeployTargetLocalCron {
		return sharederrors.NewErrInvalidInput("target", deployTargetReason)
	}
	return nil
}

// guardNotDeployed refuses to deploy over a canary or live deployment. An undeployed one may be replaced.
func (service *deployService) guardNotDeployed() error {
	existing, err := service.deploymentRepository.FindDeployment()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	if existing.Status == deploymodels.DeploymentStatusUndeployed {
		return nil
	}
	return deployerrors.NewErrAlreadyDeployed(existing.EntryID, existing.Status)
}

// guardVerifyAndSimulationPassed needs phases verify and simulate passed and the latest decision of each gate approved
// (verify is checked first, S51 D03).
func (service *deployService) guardVerifyAndSimulationPassed() error {
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return err
	}
	requiredPhases := []sharedmodels.PhaseGate{
		{Phase: sharedmodels.PhaseVerify, Gate: sharedmodels.GateVerifyThresholds},
		{Phase: sharedmodels.PhaseSimulate, Gate: sharedmodels.GateSimulationAccepted},
	}
	for _, phaseGate := range requiredPhases {
		if err := guardDeployPhasePassedWithApprovedGate(state, phaseGate); err != nil {
			return err
		}
	}
	return nil
}

// guardDeployPhasePassedWithApprovedGate refuses a phase that has not passed or whose gate's latest decision is not approved.
func guardDeployPhasePassedWithApprovedGate(state *sharedmodels.ProjectState, phaseGate sharedmodels.PhaseGate) error {
	latest, found := shared.LatestGateRecord(state, phaseGate.Gate)
	latestDecision := shared.LatestDecisionNone
	if found {
		latestDecision = latest.Decision
	}
	if shared.PhaseRecordOf(state, phaseGate.Phase).Status != sharedmodels.PhaseStatusPassed {
		return sharederrors.NewErrGateNotApproved(string(phaseGate.Gate), string(sharedmodels.PhaseDeploy), latestDecision)
	}
	if latestDecision != sharedmodels.GateDecisionApproved {
		return sharederrors.NewErrGateNotApproved(string(phaseGate.Gate), string(sharedmodels.PhaseDeploy), latestDecision)
	}
	return nil
}

// guardDeployAutonomyAllowed refuses L3 when an irreversible action moves money, or when the user never answered the
// irreversible-actions question (S04 R13 repeated at deploy, S51 D04).
func guardDeployAutonomyAllowed(intent *intakemodels.IntentContract) error {
	if intent.Autonomy != intakemodels.AutonomyAutomatic {
		return nil
	}
	for _, action := range intent.IrreversibleActions {
		if action.Financial {
			return deployerrors.NewErrDeployAutonomyRefused(string(intent.Autonomy), fmt.Sprintf(autonomyFinancialReasonFormat, action.Action))
		}
	}
	for _, assumption := range intent.Assumptions {
		if assumption.Slot == intakemodels.IrreversibleActionsSlot && !assumption.Assumed {
			return nil
		}
	}
	return deployerrors.NewErrDeployAutonomyRefused(string(intent.Autonomy), autonomyUnansweredReason)
}

// guardDeployTrigger allows only triggers a local scheduler can start: schedule and poll.
func guardDeployTrigger(spec *designmodels.WorkflowSpec) error {
	triggerType := spec.Trigger.Type
	if triggerType != designmodels.SpecTriggerSchedule && triggerType != designmodels.SpecTriggerPoll {
		return deployerrors.NewErrDeployTriggerUnsupported(triggerType)
	}
	return nil
}

// guardProductProgramExists checks the entry file of the product program: src/main.ts for TypeScript, or the
// framework export entry (main.py, src/main.ts) in exports/<framework>.
func (service *deployService) guardProductProgramExists(program shared.ProductProgram) error {
	exists, err := service.projectFileStore.FileExists(program.EntryPath())
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	if !exists {
		if program.Framework == intakemodels.FrameworkTypeScript {
			return deployerrors.NewErrCompiledWorkflowNotFound(service.settings.ProjectDirectory)
		}
		service.logger.Error("the framework export is missing", "framework", program.Framework, "path", program.EntryPath())
		return deployerrors.NewErrFrameworkExportNotFound(program.Framework, program.EntryPath())
	}
	if program.Framework == intakemodels.FrameworkAgentSDK {
		return service.guardAgentSDKPackagesInstalled(program.Framework, program.Directory)
	}
	return nil
}

// guardCompiledProjectExists needs src/main.ts in the project folder: the scheduler runs it.
func (service *deployService) guardCompiledProjectExists() error {
	exists, err := service.projectFileStore.FileExists(verifymodels.CompiledEntryFile)
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	if !exists {
		return deployerrors.NewErrCompiledWorkflowNotFound(service.settings.ProjectDirectory)
	}
	return nil
}

// guardFrameworkExportExists needs the picked framework's entry file in exports/<framework>/ when a run starts
// that export: main.py for python, crewai and langgraph, src/main.ts for the Agent SDK. TypeScript and n8n run
// the verified project, which guardCompiledProjectExists already checked. This only says that the scheduler has
// something to start; that the export is the signed framework's is proven by the framework check of the deploy.
func (service *deployService) guardFrameworkExportExists(framework string) error {
	entryFile := ""
	if intake.IsPythonFamilyFramework(framework) {
		entryFile = pythonExportEntryFile
	}
	if framework == intakemodels.FrameworkAgentSDK {
		entryFile = verifymodels.CompiledEntryFile
	}
	if entryFile == "" {
		return nil
	}
	exportDirectory := compiletarget.ExportDirectoryOf(framework)
	exists, err := service.projectFileStore.FileExists(exportDirectory + "/" + entryFile)
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	if !exists {
		service.logger.Error("the framework export is missing", "framework", framework, "path", exportDirectory+"/"+entryFile)
		return deployerrors.NewErrFrameworkExportNotFound(framework, exportDirectory+"/"+entryFile)
	}
	return service.guardAgentSDKPackagesInstalled(framework, exportDirectory)
}

// guardAgentSDKPackagesInstalled needs the Agent SDK in exports/agent-sdk/node_modules: Forge never runs npm
// install, and without the package every scheduled run fails at its first step.
func (service *deployService) guardAgentSDKPackagesInstalled(framework string, exportDirectory string) error {
	if framework != intakemodels.FrameworkAgentSDK {
		return nil
	}
	packagePath := exportDirectory + "/" + agentSDKPackageManifest
	installed, err := service.projectFileStore.FileExists(packagePath)
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	if !installed {
		service.logger.Error("the agent-sdk export is not installed", "path", packagePath)
		return deployerrors.NewErrFrameworkExportNotInstalled(framework, packagePath+" not found", "npm install in "+exportDirectory)
	}
	return nil
}

// deployedFramework is the framework saved in deployment.json; typescript is saved as "" so old files stay the same.
func deployedFramework(framework string) string {
	if framework == intakemodels.FrameworkTypeScript {
		return ""
	}
	return framework
}

// guardSameScheduler refuses to undeploy with another scheduler than the one that installed the entry.
func guardSameScheduler(deployment *deploymodels.Deployment, configuredScheduler string) error {
	if deployment.Scheduler != configuredScheduler {
		return deployerrors.NewErrDeploySchedulerMismatch(deployment.Scheduler, configuredScheduler)
	}
	return nil
}

// missingDeploySecrets returns the required names that are unset or blank in the environment. Only names are
// returned: a value is never copied anywhere.
func missingDeploySecrets(requiredNames []string, environment []string) []string {
	setNames := map[string]bool{}
	for _, environmentValue := range environment {
		name, value, _ := strings.Cut(environmentValue, "=")
		setNames[name] = strings.TrimSpace(value) != ""
	}
	missingNames := []string{}
	for _, name := range requiredNames {
		if !setNames[name] {
			missingNames = append(missingNames, name)
		}
	}
	return missingNames
}

// readLiveRunLockHolder returns the run id in the lock and whether the lock is stale: its run started more than the run
// timeout plus a grace period ago. A lock that is not JSON or has no start time is stale; one from the future is not.
func readLiveRunLockHolder(holder []byte, now time.Time, runTimeout time.Duration) (string, bool) {
	var lockContent liveRunLockContent
	if err := json.Unmarshal(holder, &lockContent); err != nil {
		return "", true
	}
	startedAt, err := time.Parse(time.RFC3339, lockContent.StartedAt)
	if err != nil {
		return lockContent.RunID, true
	}
	staleAfter := startedAt.Add(runTimeout + staleLockGrace)
	return lockContent.RunID, now.After(staleAfter)
}

// shouldAutoApproveAgain says whether Forge may run another auto-approval round: the run waits for approval, fewer
// than 10 rounds have run, and the deployment is live at L2 or L3 (R26).
func shouldAutoApproveAgain(result liveRunResult, deployment *deploymodels.Deployment, rounds int) bool {
	if result.status != deploymodels.RunStatusWaitingApproval || rounds >= maxAutoApprovalRounds {
		return false
	}
	return mayAutoApproveAfterCanary(deployment)
}

// mayAutoApproveAfterCanary says whether Forge may decide approvals itself: only for a live deployment at L2 or L3.
func mayAutoApproveAfterCanary(deployment *deploymodels.Deployment) bool {
	if deployment.Status != deploymodels.DeploymentStatusLive {
		return false
	}
	return deployment.Autonomy == string(intakemodels.AutonomyApproveFirstRuns) || deployment.Autonomy == string(intakemodels.AutonomyAutomatic)
}

// guardLoggedInWhenSpecCallsAModel refuses to deploy a workflow with llm or agent nodes while no OpenRouter key is
// saved: its scheduled runs would all fail (ADR 0008). A workflow without model calls needs no key.
func (service *deployService) guardLoggedInWhenSpecCallsAModel(spec *designmodels.WorkflowSpec) error {
	if !definitions.CallsAModel(spec) {
		return nil
	}
	if _, err := service.loginService.SavedOpenRouterAPIKey(); err != nil {
		service.logger.Error("deploy refused: no usable OpenRouter key", "error", err)
		return err
	}
	return nil
}
