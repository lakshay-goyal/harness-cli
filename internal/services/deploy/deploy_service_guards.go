package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/services/shared"
)

// Reasons given when a deploy guard refuses.
const (
	deployTargetReason            = "must be local-cron"
	autonomyFinancialReasonFormat = "%q is an irreversible financial action"
	autonomyUnansweredReason      = "the irreversible actions were assumed, not answered by the user"
)

// guardDeployTarget allows only the local-cron target (exact spelling).
func guardDeployTarget(target string) error {
	if target != models.DeployTargetLocalCron {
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
	if existing.Status == models.DeploymentStatusUndeployed {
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
	requiredPhases := []models.PhaseGate{
		{Phase: models.PhaseVerify, Gate: models.GateVerifyThresholds},
		{Phase: models.PhaseSimulate, Gate: models.GateSimulationAccepted},
	}
	for _, phaseGate := range requiredPhases {
		if err := guardDeployPhasePassedWithApprovedGate(state, phaseGate); err != nil {
			return err
		}
	}
	return nil
}

// guardDeployPhasePassedWithApprovedGate refuses a phase that has not passed or whose gate's latest decision is not approved.
func guardDeployPhasePassedWithApprovedGate(state *models.ProjectState, phaseGate models.PhaseGate) error {
	latest, found := shared.LatestGateRecord(state, phaseGate.Gate)
	latestDecision := shared.LatestDecisionNone
	if found {
		latestDecision = latest.Decision
	}
	if shared.PhaseRecordOf(state, phaseGate.Phase).Status != models.PhaseStatusPassed {
		return sharederrors.NewErrGateNotApproved(string(phaseGate.Gate), string(models.PhaseDeploy), latestDecision)
	}
	if latestDecision != models.GateDecisionApproved {
		return sharederrors.NewErrGateNotApproved(string(phaseGate.Gate), string(models.PhaseDeploy), latestDecision)
	}
	return nil
}

// guardDeployAutonomyAllowed refuses L3 when an irreversible action moves money, or when the user never answered the
// irreversible-actions question (S04 R13 repeated at deploy, S51 D04).
func guardDeployAutonomyAllowed(intent *models.IntentContract) error {
	if intent.Autonomy != models.AutonomyAutomatic {
		return nil
	}
	for _, action := range intent.IrreversibleActions {
		if action.Financial {
			return deployerrors.NewErrDeployAutonomyRefused(string(intent.Autonomy), fmt.Sprintf(autonomyFinancialReasonFormat, action.Action))
		}
	}
	for _, assumption := range intent.Assumptions {
		if assumption.Slot == models.IrreversibleActionsSlot && !assumption.Assumed {
			return nil
		}
	}
	return deployerrors.NewErrDeployAutonomyRefused(string(intent.Autonomy), autonomyUnansweredReason)
}

// guardDeployTrigger allows only triggers a local scheduler can start: schedule and poll.
func guardDeployTrigger(spec *models.WorkflowSpec) error {
	triggerType := spec.Trigger.Type
	if triggerType != models.SpecTriggerSchedule && triggerType != models.SpecTriggerPoll {
		return deployerrors.NewErrDeployTriggerUnsupported(triggerType)
	}
	return nil
}

// guardCompiledProjectExists needs src/main.ts in the project folder: the scheduler runs it.
func (service *deployService) guardCompiledProjectExists() error {
	exists, err := service.projectFileStore.FileExists(models.CompiledEntryFile)
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	if !exists {
		return deployerrors.NewErrCompiledWorkflowNotFound(service.settings.ProjectDirectory)
	}
	return nil
}

// guardSameScheduler refuses to undeploy with another scheduler than the one that installed the entry.
func guardSameScheduler(deployment *models.Deployment, configuredScheduler string) error {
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
func shouldAutoApproveAgain(result liveRunResult, deployment *models.Deployment, rounds int) bool {
	if result.status != models.RunStatusWaitingApproval || rounds >= maxAutoApprovalRounds {
		return false
	}
	return mayAutoApproveAfterCanary(deployment)
}

// mayAutoApproveAfterCanary says whether Forge may decide approvals itself: only for a live deployment at L2 or L3.
func mayAutoApproveAfterCanary(deployment *models.Deployment) bool {
	if deployment.Status != models.DeploymentStatusLive {
		return false
	}
	return deployment.Autonomy == string(models.AutonomyApproveFirstRuns) || deployment.Autonomy == string(models.AutonomyAutomatic)
}
