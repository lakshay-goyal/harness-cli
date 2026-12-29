package deployerrors

import (
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// deployHashPrefixLength is how many characters of a spec hash an error message shows.
const deployHashPrefixLength = 8

// ErrManagedBlockBroken means the crontab holds a forge block without its matching marker, or twice.
// The adapters package re-exports it as adapters.ErrManagedBlockBroken; it lives here so that
// ErrSchedulerFailed can pick its exit code without importing adapters.
var ErrManagedBlockBroken = errors.New("the crontab has a broken forge block")

// ErrDeploymentNotFound means there is no active deployment (no deployment.json, or it is undeployed).
type ErrDeploymentNotFound struct {
	Location string
}

// NewErrDeploymentNotFound creates an ErrDeploymentNotFound.
func NewErrDeploymentNotFound(location string) error {
	return &ErrDeploymentNotFound{Location: location}
}

func (e *ErrDeploymentNotFound) Error() string {
	return fmt.Sprintf("nothing is deployed (no active deployment in %s); deploying is not available from the chat yet", e.Location)
}

func (e *ErrDeploymentNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrDeploymentNotFound) ErrorCode() string { return "deployment_not_found" }

// ErrAlreadyDeployed means a canary or live deployment exists, so forge deploy would install a second one.
type ErrAlreadyDeployed struct {
	EntryID, Status string
}

// NewErrAlreadyDeployed creates an ErrAlreadyDeployed.
func NewErrAlreadyDeployed(entryID string, status string) error {
	return &ErrAlreadyDeployed{EntryID: entryID, Status: status}
}

func (e *ErrAlreadyDeployed) Error() string {
	return fmt.Sprintf("%s is already deployed (status %s); deploying again is not available from the chat yet", e.EntryID, e.Status)
}

func (e *ErrAlreadyDeployed) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrAlreadyDeployed) ErrorCode() string { return "already_deployed" }

// ErrDeployedWorkflowImmutable means a command would rewrite the node files of a canary or live deployment.
// The live version is never edited in place; forge update builds and verifies changes in a candidate workspace.
type ErrDeployedWorkflowImmutable struct {
	Action, EntryID, Status string
}

// NewErrDeployedWorkflowImmutable creates an ErrDeployedWorkflowImmutable.
func NewErrDeployedWorkflowImmutable(action string, entryID string, status string) error {
	return &ErrDeployedWorkflowImmutable{Action: action, EntryID: entryID, Status: status}
}

func (e *ErrDeployedWorkflowImmutable) Error() string {
	return fmt.Sprintf("%s would change the deployed workflow %s (status %s) in place, so nothing was changed. "+
		"A deployed workflow is never changed in place, and changing it is not available from the chat yet",
		e.Action, e.EntryID, e.Status)
}

func (e *ErrDeployedWorkflowImmutable) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrDeployedWorkflowImmutable) ErrorCode() string { return "deployed_workflow_immutable" }

// ErrDeployTriggerUnsupported means the spec's trigger cannot run from a local scheduler.
type ErrDeployTriggerUnsupported struct {
	TriggerType string
}

// NewErrDeployTriggerUnsupported creates an ErrDeployTriggerUnsupported.
func NewErrDeployTriggerUnsupported(triggerType string) error {
	return &ErrDeployTriggerUnsupported{TriggerType: triggerType}
}

func (e *ErrDeployTriggerUnsupported) Error() string {
	return fmt.Sprintf("local-cron can only run schedule or poll triggers, not %q", e.TriggerType)
}

func (e *ErrDeployTriggerUnsupported) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrDeployTriggerUnsupported) ErrorCode() string { return "deploy_trigger_unsupported" }

// ErrDeployAutonomyRefused means the intent's autonomy level is not allowed for this workflow (PRD §14).
type ErrDeployAutonomyRefused struct {
	Autonomy, Reason string
}

// NewErrDeployAutonomyRefused creates an ErrDeployAutonomyRefused.
func NewErrDeployAutonomyRefused(autonomy string, reason string) error {
	return &ErrDeployAutonomyRefused{Autonomy: autonomy, Reason: reason}
}

func (e *ErrDeployAutonomyRefused) Error() string {
	return fmt.Sprintf("autonomy %s is not allowed: %s", e.Autonomy, e.Reason)
}

func (e *ErrDeployAutonomyRefused) ExitCode() int     { return sharederrors.ExitCodePolicyRefused }
func (e *ErrDeployAutonomyRefused) ErrorCode() string { return "deploy_autonomy_refused" }

// ErrDeployDependencyUnavailable means a program deploy or a run needs (node, crontab, launchctl) cannot be used.
type ErrDeployDependencyUnavailable struct {
	Program, Reason string
	Err             error
}

// NewErrDeployDependencyUnavailable creates an ErrDeployDependencyUnavailable.
func NewErrDeployDependencyUnavailable(program string, reason string, err error) error {
	return &ErrDeployDependencyUnavailable{Program: program, Reason: reason, Err: err}
}

func (e *ErrDeployDependencyUnavailable) Error() string {
	return fmt.Sprintf("%q is unavailable: %s", e.Program, e.Reason)
}

func (e *ErrDeployDependencyUnavailable) Unwrap() error { return e.Err }
func (e *ErrDeployDependencyUnavailable) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrDeployDependencyUnavailable) ErrorCode() string { return "deploy_dependency_unavailable" }

// ErrSchedulerFailed means the scheduler program ran and failed, or the crontab block is broken.
type ErrSchedulerFailed struct {
	Scheduler, Operation, Detail string
	Err                          error
}

// NewErrSchedulerFailed creates an ErrSchedulerFailed.
func NewErrSchedulerFailed(scheduler string, operation string, detail string, err error) error {
	return &ErrSchedulerFailed{Scheduler: scheduler, Operation: operation, Detail: detail, Err: err}
}

func (e *ErrSchedulerFailed) Error() string {
	return fmt.Sprintf("%s %s failed: %s", e.Scheduler, e.Operation, e.Detail)
}

func (e *ErrSchedulerFailed) Unwrap() error { return e.Err }

// ExitCode is 1 for a broken crontab block (the user must fix the file) and 9 for a failing scheduler program.
func (e *ErrSchedulerFailed) ExitCode() int {
	if errors.Is(e.Err, ErrManagedBlockBroken) {
		return sharederrors.ExitCodeInternalError
	}
	return sharederrors.ExitCodeDependencyUnavailable
}

func (e *ErrSchedulerFailed) ErrorCode() string { return "scheduler_failed" }

// ErrDeploySchedulerMismatch means the deployment was made with another scheduler than FORGE_DEPLOYER selects now.
type ErrDeploySchedulerMismatch struct {
	Recorded, Configured string
}

// NewErrDeploySchedulerMismatch creates an ErrDeploySchedulerMismatch.
func NewErrDeploySchedulerMismatch(recorded string, configured string) error {
	return &ErrDeploySchedulerMismatch{Recorded: recorded, Configured: configured}
}

func (e *ErrDeploySchedulerMismatch) Error() string {
	return fmt.Sprintf("the deployment uses %s but FORGE_DEPLOYER selects %s", e.Recorded, e.Configured)
}

func (e *ErrDeploySchedulerMismatch) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrDeploySchedulerMismatch) ErrorCode() string { return "deploy_scheduler_mismatch" }

// ErrCompiledWorkflowNotFound means the project has no src/main.ts, so there is nothing to run.
type ErrCompiledWorkflowNotFound struct {
	Path string
}

// NewErrCompiledWorkflowNotFound creates an ErrCompiledWorkflowNotFound; path is the project folder.
func NewErrCompiledWorkflowNotFound(path string) error {
	return &ErrCompiledWorkflowNotFound{Path: path}
}

func (e *ErrCompiledWorkflowNotFound) Error() string {
	return fmt.Sprintf("src/main.ts not found in %s; ask Forge in the chat to build again (run_build)", e.Path)
}

func (e *ErrCompiledWorkflowNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrCompiledWorkflowNotFound) ErrorCode() string { return "compiled_workflow_not_found" }

// ErrFrameworkExportNotFound means the framework picked in intake has no runnable export yet (D1671).
type ErrFrameworkExportNotFound struct {
	Framework string
	Path      string // the missing entry file, relative to the project
}

// NewErrFrameworkExportNotFound creates an ErrFrameworkExportNotFound.
func NewErrFrameworkExportNotFound(framework string, path string) error {
	return &ErrFrameworkExportNotFound{Framework: framework, Path: path}
}

func (e *ErrFrameworkExportNotFound) Error() string {
	return fmt.Sprintf("the %s export is missing (%s not found); ask Forge in the chat to build again (run_build)", e.Framework, e.Path)
}

func (e *ErrFrameworkExportNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrFrameworkExportNotFound) ErrorCode() string { return "framework_export_not_found" }

// ErrFrameworkExportNotInstalled means the picked framework's export exists but its packages are not installed,
// so every scheduled run would fail at its first step (review F04).
type ErrFrameworkExportNotInstalled struct {
	Framework   string
	Reason      string // what is missing, for example "node_modules/… not found" or "pydantic is not installed"
	InstallStep string // what the user runs, for example "npm install in exports/agent-sdk"
}

// NewErrFrameworkExportNotInstalled creates an ErrFrameworkExportNotInstalled.
func NewErrFrameworkExportNotInstalled(framework string, reason string, installStep string) error {
	return &ErrFrameworkExportNotInstalled{Framework: framework, Reason: reason, InstallStep: installStep}
}

func (e *ErrFrameworkExportNotInstalled) Error() string {
	return fmt.Sprintf("the %s export is not ready to run (%s); run %s, then deploy again", e.Framework, e.Reason, e.InstallStep)
}

func (e *ErrFrameworkExportNotInstalled) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrFrameworkExportNotInstalled) ErrorCode() string {
	return "framework_export_not_installed"
}

// ErrDeployedSpecChanged means spec.yaml is not the one that was deployed, so a run would not run the deployed version.
type ErrDeployedSpecChanged struct {
	DeployedHash, CurrentHash string
}

// NewErrDeployedSpecChanged creates an ErrDeployedSpecChanged.
func NewErrDeployedSpecChanged(deployedHash string, currentHash string) error {
	return &ErrDeployedSpecChanged{DeployedHash: deployedHash, CurrentHash: currentHash}
}

func (e *ErrDeployedSpecChanged) Error() string {
	return fmt.Sprintf("spec.yaml changed since deploy (%s… → %s…); the live version is never changed in place, and changing it is not available from the chat yet",
		deployHashPrefix(e.DeployedHash), deployHashPrefix(e.CurrentHash))
}

func (e *ErrDeployedSpecChanged) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrDeployedSpecChanged) ErrorCode() string { return "deployed_spec_changed" }

// ErrRunInProgress means another run holds the run lock.
type ErrRunInProgress struct {
	RunID string
}

// NewErrRunInProgress creates an ErrRunInProgress.
func NewErrRunInProgress(runID string) error {
	return &ErrRunInProgress{RunID: runID}
}

func (e *ErrRunInProgress) Error() string {
	return fmt.Sprintf("run %s is still running; try again when it ends", e.RunID)
}

func (e *ErrRunInProgress) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrRunInProgress) ErrorCode() string { return "run_in_progress" }

// ErrRunSecretMissing means a secret the workflow needs is not set where the run starts. It holds names only.
type ErrRunSecretMissing struct {
	Names []string
}

// NewErrRunSecretMissing creates an ErrRunSecretMissing.
func NewErrRunSecretMissing(names []string) error {
	return &ErrRunSecretMissing{Names: names}
}

func (e *ErrRunSecretMissing) Error() string {
	verb := "is"
	if len(e.Names) > 1 {
		verb = "are"
	}
	return fmt.Sprintf("the run needs %s, which %s not set in the scheduler environment; Forge never stores secret values",
		strings.Join(e.Names, ", "), verb)
}

func (e *ErrRunSecretMissing) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrRunSecretMissing) ErrorCode() string { return "run_secret_missing" }

// ErrRunNotFound means neither the run index nor runs/<id>/run.json knows the run id.
type ErrRunNotFound struct {
	RunID string
}

// NewErrRunNotFound creates an ErrRunNotFound.
func NewErrRunNotFound(runID string) error {
	return &ErrRunNotFound{RunID: runID}
}

func (e *ErrRunNotFound) Error() string {
	return fmt.Sprintf("no run %q was found", e.RunID)
}

func (e *ErrRunNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrRunNotFound) ErrorCode() string { return "run_not_found" }

// ErrApprovalNotFound means the run has no approval file, or no entry for the node.
type ErrApprovalNotFound struct {
	RunID, NodeID string
}

// NewErrApprovalNotFound creates an ErrApprovalNotFound; a blank nodeID means the run has no approvals at all.
func NewErrApprovalNotFound(runID string, nodeID string) error {
	return &ErrApprovalNotFound{RunID: runID, NodeID: nodeID}
}

func (e *ErrApprovalNotFound) Error() string {
	if e.NodeID == "" {
		return fmt.Sprintf("run %s has no approvals", e.RunID)
	}
	return fmt.Sprintf("run %s has no approval for node %q", e.RunID, e.NodeID)
}

func (e *ErrApprovalNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrApprovalNotFound) ErrorCode() string { return "approval_not_found" }

// ErrApprovalAlreadyDecided means the approval entry is no longer pending.
type ErrApprovalAlreadyDecided struct {
	RunID, NodeID, Status string
}

// NewErrApprovalAlreadyDecided creates an ErrApprovalAlreadyDecided.
func NewErrApprovalAlreadyDecided(runID string, nodeID string, status string) error {
	return &ErrApprovalAlreadyDecided{RunID: runID, NodeID: nodeID, Status: status}
}

func (e *ErrApprovalAlreadyDecided) Error() string {
	return fmt.Sprintf("the approval for node %q of %s is already %s", e.NodeID, e.RunID, e.Status)
}

func (e *ErrApprovalAlreadyDecided) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrApprovalAlreadyDecided) ErrorCode() string { return "approval_already_decided" }

// ErrApprovalExpired means the pending approval's timeout has passed, so it may only be rejected.
type ErrApprovalExpired struct {
	RunID, NodeID, TimeoutAt string
}

// NewErrApprovalExpired creates an ErrApprovalExpired.
func NewErrApprovalExpired(runID string, nodeID string, timeoutAt string) error {
	return &ErrApprovalExpired{RunID: runID, NodeID: nodeID, TimeoutAt: timeoutAt}
}

func (e *ErrApprovalExpired) Error() string {
	return fmt.Sprintf("the approval for node %q expired at %s; it can only be rejected", e.NodeID, e.TimeoutAt)
}

func (e *ErrApprovalExpired) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrApprovalExpired) ErrorCode() string { return "approval_expired" }

// ErrDeployFileCorrupt means a deploy file (or one of its lines) cannot be trusted. LineNumber 0 means the whole file.
type ErrDeployFileCorrupt struct {
	File       string
	LineNumber int
	Reason     string
}

// NewErrDeployFileCorrupt creates an ErrDeployFileCorrupt.
func NewErrDeployFileCorrupt(file string, lineNumber int, reason string) error {
	return &ErrDeployFileCorrupt{File: file, LineNumber: lineNumber, Reason: reason}
}

func (e *ErrDeployFileCorrupt) Error() string {
	if e.LineNumber == 0 {
		return fmt.Sprintf("%s is corrupt: %s", e.File, e.Reason)
	}
	return fmt.Sprintf("%s line %d is corrupt: %s", e.File, e.LineNumber, e.Reason)
}

func (e *ErrDeployFileCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrDeployFileCorrupt) ErrorCode() string { return "deploy_file_corrupt" }

// ErrUnsupportedDeployFileVersion means a deploy file was written by a newer Forge.
type ErrUnsupportedDeployFileVersion struct {
	File             string
	Found, Supported int
}

// NewErrUnsupportedDeployFileVersion creates an ErrUnsupportedDeployFileVersion.
func NewErrUnsupportedDeployFileVersion(file string, found int, supported int) error {
	return &ErrUnsupportedDeployFileVersion{File: file, Found: found, Supported: supported}
}

func (e *ErrUnsupportedDeployFileVersion) Error() string {
	return fmt.Sprintf("%s has schema_version %d, but this forge reads up to %d", e.File, e.Found, e.Supported)
}

func (e *ErrUnsupportedDeployFileVersion) ExitCode() int { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedDeployFileVersion) ErrorCode() string {
	return "deploy_file_version_unsupported"
}

// ErrSavingDeployment wraps a lower-level failure while writing a deploy file.
type ErrSavingDeployment struct {
	Err error
}

// NewErrSavingDeployment creates an ErrSavingDeployment.
func NewErrSavingDeployment(err error) error {
	return &ErrSavingDeployment{Err: err}
}

func (e *ErrSavingDeployment) Error() string {
	return fmt.Sprintf("could not save deploy files: %v", e.Err)
}

func (e *ErrSavingDeployment) Unwrap() error     { return e.Err }
func (e *ErrSavingDeployment) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingDeployment) ErrorCode() string { return "deployment_save_failed" }

// ErrLoadingDeployment wraps a lower-level failure while reading a deploy file.
type ErrLoadingDeployment struct {
	Err error
}

// NewErrLoadingDeployment creates an ErrLoadingDeployment.
func NewErrLoadingDeployment(err error) error {
	return &ErrLoadingDeployment{Err: err}
}

func (e *ErrLoadingDeployment) Error() string {
	return fmt.Sprintf("could not read deploy files: %v", e.Err)
}

func (e *ErrLoadingDeployment) Unwrap() error     { return e.Err }
func (e *ErrLoadingDeployment) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingDeployment) ErrorCode() string { return "deployment_load_failed" }

// deployHashPrefix returns the first characters of a hash for a message.
func deployHashPrefix(hash string) string {
	if len(hash) <= deployHashPrefixLength {
		return hash
	}
	return hash[:deployHashPrefixLength]
}

// ErrN8nRunsInN8n means an n8n workflow is not deployed to the local scheduler: the user imports workflow.json
// into n8n and activates it there.
type ErrN8nRunsInN8n struct {
	Entry string
}

// NewErrN8nRunsInN8n creates an ErrN8nRunsInN8n.
func NewErrN8nRunsInN8n() error {
	return &ErrN8nRunsInN8n{Entry: "exports/n8n/workflow.json"}
}

func (e *ErrN8nRunsInN8n) Error() string {
	return "n8n workflows run inside n8n, not on this computer's scheduler; import " + e.Entry + " into n8n and activate it there"
}

func (e *ErrN8nRunsInN8n) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrN8nRunsInN8n) ErrorCode() string { return "n8n_runs_in_n8n" }
