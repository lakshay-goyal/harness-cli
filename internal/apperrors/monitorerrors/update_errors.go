package monitorerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// UpdateLiveSourceDeployment names deploy/deployment.json in ErrUpdateLiveMismatch messages.
const UpdateLiveSourceDeployment = "the deployment"

// updateShortHashLength is how many hash characters a mismatch message shows.
const updateShortHashLength = 12

// ErrUpdateInProgress means updates/current/update.json already exists.
type ErrUpdateInProgress struct {
	UpdateID string
	Status   string
}

// NewErrUpdateInProgress creates an ErrUpdateInProgress.
func NewErrUpdateInProgress(updateID string, status string) error {
	return &ErrUpdateInProgress{UpdateID: updateID, Status: status}
}

func (e *ErrUpdateInProgress) Error() string {
	return fmt.Sprintf("update %s is already running (status %s); finish it with forge update --check or stop it with forge update --abort", e.UpdateID, e.Status)
}

func (e *ErrUpdateInProgress) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrUpdateInProgress) ErrorCode() string { return "update_in_progress" }

// ErrNoUpdateInProgress means --check or --abort found no update record.
type ErrNoUpdateInProgress struct{}

// NewErrNoUpdateInProgress creates an ErrNoUpdateInProgress.
func NewErrNoUpdateInProgress() error {
	return &ErrNoUpdateInProgress{}
}

func (e *ErrNoUpdateInProgress) Error() string { return "no update is in progress" }

func (e *ErrNoUpdateInProgress) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNoUpdateInProgress) ErrorCode() string { return "no_update_in_progress" }

// ErrUpdateNotInCanary means --check found an update that is not in its canary.
type ErrUpdateNotInCanary struct {
	Status string
}

// NewErrUpdateNotInCanary creates an ErrUpdateNotInCanary.
func NewErrUpdateNotInCanary(status string) error {
	return &ErrUpdateNotInCanary{Status: status}
}

func (e *ErrUpdateNotInCanary) Error() string {
	return fmt.Sprintf("the update is %s, not in canary; run forge update --abort", e.Status)
}

func (e *ErrUpdateNotInCanary) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrUpdateNotInCanary) ErrorCode() string { return "update_not_in_canary" }

// ErrUpdateNeedsLiveDeployment means the deployment is not in a status an update can start from.
type ErrUpdateNeedsLiveDeployment struct {
	Status string
}

// NewErrUpdateNeedsLiveDeployment creates an ErrUpdateNeedsLiveDeployment.
func NewErrUpdateNeedsLiveDeployment(status string) error {
	return &ErrUpdateNeedsLiveDeployment{Status: status}
}

func (e *ErrUpdateNeedsLiveDeployment) Error() string {
	return fmt.Sprintf("the deployment is %s; an update needs a live deployment", e.Status)
}

func (e *ErrUpdateNeedsLiveDeployment) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrUpdateNeedsLiveDeployment) ErrorCode() string { return "update_needs_live_deployment" }

// ErrUpdateLiveMismatch means two records of the live spec disagree about its hash.
type ErrUpdateLiveMismatch struct {
	First      string
	Second     string
	FirstHash  string
	SecondHash string
}

// NewErrUpdateLiveMismatch creates an ErrUpdateLiveMismatch.
func NewErrUpdateLiveMismatch(first string, second string, firstHash string, secondHash string) error {
	return &ErrUpdateLiveMismatch{First: first, Second: second, FirstHash: firstHash, SecondHash: secondHash}
}

// Error ends with the --reinstall hint when the deployment differs from the live version's meta.json, which is
// what `forge rollback` after a promotion leaves behind; every other mismatch is a hand edit.
func (e *ErrUpdateLiveMismatch) Error() string {
	advice := "the live version must not be edited by hand"
	if e.First == UpdateLiveSourceDeployment && strings.HasSuffix(e.Second, "meta.json") {
		advice = "run forge update --reinstall"
	}
	return fmt.Sprintf("%s (%s) differs from %s (%s); %s", e.First, shortUpdateHash(e.FirstHash), e.Second, shortUpdateHash(e.SecondHash), advice)
}

func (e *ErrUpdateLiveMismatch) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrUpdateLiveMismatch) ErrorCode() string { return "update_live_mismatch" }

// shortUpdateHash returns the first 12 characters of a hash, or the whole hash when it is shorter.
func shortUpdateHash(hash string) string {
	if len(hash) <= updateShortHashLength {
		return hash
	}
	return hash[:updateShortHashLength]
}

// ErrUpdateSourceMissing means a live file every update needs does not exist.
type ErrUpdateSourceMissing struct {
	Path string
}

// NewErrUpdateSourceMissing creates an ErrUpdateSourceMissing.
func NewErrUpdateSourceMissing(path string) error {
	return &ErrUpdateSourceMissing{Path: path}
}

func (e *ErrUpdateSourceMissing) Error() string {
	return fmt.Sprintf("cannot start an update: %s does not exist", e.Path)
}

func (e *ErrUpdateSourceMissing) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrUpdateSourceMissing) ErrorCode() string { return "update_source_missing" }

// ErrUpdateProposalInvalid means the architect's proposal had problems even after one repair.
type ErrUpdateProposalInvalid struct {
	Problems []string
}

// NewErrUpdateProposalInvalid creates an ErrUpdateProposalInvalid.
func NewErrUpdateProposalInvalid(problems []string) error {
	return &ErrUpdateProposalInvalid{Problems: problems}
}

func (e *ErrUpdateProposalInvalid) Error() string {
	return "the architect's proposal is not a valid spec: " + strings.Join(e.Problems, "; ")
}

func (e *ErrUpdateProposalInvalid) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrUpdateProposalInvalid) ErrorCode() string { return "update_proposal_invalid" }

// ErrUpdateNoChange means the proposed spec is the live spec.
type ErrUpdateNoChange struct{}

// NewErrUpdateNoChange creates an ErrUpdateNoChange.
func NewErrUpdateNoChange() error {
	return &ErrUpdateNoChange{}
}

func (e *ErrUpdateNoChange) Error() string {
	return "the change produced the same spec; nothing to update"
}

func (e *ErrUpdateNoChange) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrUpdateNoChange) ErrorCode() string { return "update_no_change" }

// ErrUpdatePlanInvalid means the re-verify plan cannot drive an update.
type ErrUpdatePlanInvalid struct {
	Reason string
}

// NewErrUpdatePlanInvalid creates an ErrUpdatePlanInvalid.
func NewErrUpdatePlanInvalid(reason string) error {
	return &ErrUpdatePlanInvalid{Reason: reason}
}

func (e *ErrUpdatePlanInvalid) Error() string {
	return "the re-verify plan is not usable: " + e.Reason
}

func (e *ErrUpdatePlanInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUpdatePlanInvalid) ErrorCode() string { return "update_plan_invalid" }

// ErrUpdateRegressionsFailed means the candidate still fails like some captured production runs.
type ErrUpdateRegressionsFailed struct {
	Run    int
	Passed int
	RunIDs []string
}

// NewErrUpdateRegressionsFailed creates an ErrUpdateRegressionsFailed.
func NewErrUpdateRegressionsFailed(run int, passed int, runIDs []string) error {
	return &ErrUpdateRegressionsFailed{Run: run, Passed: passed, RunIDs: runIDs}
}

func (e *ErrUpdateRegressionsFailed) Error() string {
	return fmt.Sprintf("%d of %d regression tests failed (%s); the candidate still fails like those runs", e.Run-e.Passed, e.Run, strings.Join(e.RunIDs, ", "))
}

func (e *ErrUpdateRegressionsFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrUpdateRegressionsFailed) ErrorCode() string { return "update_regressions_failed" }

// ErrShadowRunInfrastructure means one side of the shadow simulation could not run.
// Err is nil when the simulation itself reported error_infra.
type ErrShadowRunInfrastructure struct {
	Side string
	Err  error
}

// NewErrShadowRunInfrastructure creates an ErrShadowRunInfrastructure.
func NewErrShadowRunInfrastructure(side string, err error) error {
	return &ErrShadowRunInfrastructure{Side: side, Err: err}
}

func (e *ErrShadowRunInfrastructure) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("the %s shadow simulation could not run: it reported error_infra", e.Side)
	}
	return fmt.Sprintf("the %s shadow simulation could not run: %v", e.Side, e.Err)
}

func (e *ErrShadowRunInfrastructure) Unwrap() error { return e.Err }
func (e *ErrShadowRunInfrastructure) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrShadowRunInfrastructure) ErrorCode() string { return "shadow_run_infra_error" }

// ErrShadowBaselineUnusable means the live version's own simulation did not pass, so there is nothing to compare with.
type ErrShadowBaselineUnusable struct {
	Status string
}

// NewErrShadowBaselineUnusable creates an ErrShadowBaselineUnusable.
func NewErrShadowBaselineUnusable(status string) error {
	return &ErrShadowBaselineUnusable{Status: status}
}

func (e *ErrShadowBaselineUnusable) Error() string {
	return fmt.Sprintf("the live version's own simulation is %s, so the shadow cannot compare; fix the live version first", e.Status)
}

func (e *ErrShadowBaselineUnusable) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrShadowBaselineUnusable) ErrorCode() string { return "shadow_baseline_unusable" }

// ErrShadowRunFailed means the candidate's simulation failed or wrote effects nobody expected.
type ErrShadowRunFailed struct {
	CandidateStatus string
	Unexpected      int
}

// NewErrShadowRunFailed creates an ErrShadowRunFailed.
func NewErrShadowRunFailed(candidateStatus string, unexpected int) error {
	return &ErrShadowRunFailed{CandidateStatus: candidateStatus, Unexpected: unexpected}
}

func (e *ErrShadowRunFailed) Error() string {
	return fmt.Sprintf("shadow run failed: candidate simulation is %s, %d unexpected effect differences", e.CandidateStatus, e.Unexpected)
}

func (e *ErrShadowRunFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrShadowRunFailed) ErrorCode() string { return "shadow_run_failed" }

// ErrUpdateNotAccepted means the user did not accept the changed workflow.
type ErrUpdateNotAccepted struct {
	CandidateVersion string
}

// NewErrUpdateNotAccepted creates an ErrUpdateNotAccepted.
func NewErrUpdateNotAccepted(candidateVersion string) error {
	return &ErrUpdateNotAccepted{CandidateVersion: candidateVersion}
}

func (e *ErrUpdateNotAccepted) Error() string {
	return "the update was not accepted; nothing was deployed"
}

func (e *ErrUpdateNotAccepted) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrUpdateNotAccepted) ErrorCode() string { return "update_not_accepted" }

// ErrUpdateInstallFailed means one install step failed and the previous version was put back.
type ErrUpdateInstallFailed struct {
	Step string
	Err  error
}

// NewErrUpdateInstallFailed creates an ErrUpdateInstallFailed.
func NewErrUpdateInstallFailed(step string, err error) error {
	return &ErrUpdateInstallFailed{Step: step, Err: err}
}

func (e *ErrUpdateInstallFailed) Error() string {
	return fmt.Sprintf("could not install the update at %s: %v; the previous version was restored", e.Step, e.Err)
}

func (e *ErrUpdateInstallFailed) Unwrap() error     { return e.Err }
func (e *ErrUpdateInstallFailed) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUpdateInstallFailed) ErrorCode() string { return "update_install_failed" }

// ErrRestoredVersionNotReady means the previous version is deployed again, but its Python environment is not ready. It
// only adds that to the error of the failed update.
type ErrRestoredVersionNotReady struct{ Warning string }

// NewErrRestoredVersionNotReady creates an ErrRestoredVersionNotReady.
func NewErrRestoredVersionNotReady(warning string) error {
	return &ErrRestoredVersionNotReady{Warning: warning}
}

func (e *ErrRestoredVersionNotReady) Error() string { return e.Warning }
func (e *ErrRestoredVersionNotReady) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrRestoredVersionNotReady) ErrorCode() string { return "restored_version_not_ready" }

// ErrReinstallDeployFailed means --reinstall undeployed the deployed version to change its Python path and could not
// deploy it again. The workflow is not deployed now and only forge deploy brings it back.
type ErrReinstallDeployFailed struct {
	Err error
}

// NewErrReinstallDeployFailed creates an ErrReinstallDeployFailed.
func NewErrReinstallDeployFailed(err error) error {
	return &ErrReinstallDeployFailed{Err: err}
}

func (e *ErrReinstallDeployFailed) Error() string {
	return fmt.Sprintf("could not deploy the version again after changing its Python: %v; the workflow is not deployed now, run forge deploy", e.Err)
}

func (e *ErrReinstallDeployFailed) Unwrap() error     { return e.Err }
func (e *ErrReinstallDeployFailed) ExitCode() int     { return sharederrors.ExitCodeFor(e.Err) }
func (e *ErrReinstallDeployFailed) ErrorCode() string { return "reinstall_deploy_failed" }

// ErrUpdateFilesLeft means the update record was saved, but its working files under .forge/updates/current could not be
// deleted and stay there. A link that leaves the Forge folder is never followed, so Forge deletes nothing through it.
type ErrUpdateFilesLeft struct {
	UpdateID string
	Status   string
	Err      error
}

// NewErrUpdateFilesLeft creates an ErrUpdateFilesLeft.
func NewErrUpdateFilesLeft(updateID string, status string, err error) error {
	return &ErrUpdateFilesLeft{UpdateID: updateID, Status: status, Err: err}
}

func (e *ErrUpdateFilesLeft) Error() string {
	return fmt.Sprintf("the update %s is recorded as %s, but its working files under .forge/updates/current were left behind and were not deleted "+
		"(if .forge/updates is a link that leaves the Forge folder, Forge never deletes through it; remove them yourself once no update runs): %v",
		e.UpdateID, e.Status, e.Err)
}

func (e *ErrUpdateFilesLeft) Unwrap() error     { return e.Err }
func (e *ErrUpdateFilesLeft) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUpdateFilesLeft) ErrorCode() string { return "update_files_left" }

// ErrUpdateRecoveryFailed means putting the previous version back failed, so nothing may be deployed.
type ErrUpdateRecoveryFailed struct {
	Step string
	Err  error
}

// NewErrUpdateRecoveryFailed creates an ErrUpdateRecoveryFailed.
func NewErrUpdateRecoveryFailed(step string, err error) error {
	return &ErrUpdateRecoveryFailed{Step: step, Err: err}
}

func (e *ErrUpdateRecoveryFailed) Error() string {
	return fmt.Sprintf("could not restore the previous version at %s: %v; the live workflow is NOT deployed; run forge update --abort", e.Step, e.Err)
}

func (e *ErrUpdateRecoveryFailed) Unwrap() error     { return e.Err }
func (e *ErrUpdateRecoveryFailed) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUpdateRecoveryFailed) ErrorCode() string { return "update_recovery_failed" }

// ErrUpdateDeploymentChanged means the deployment no longer runs the candidate of the canary.
type ErrUpdateDeploymentChanged struct {
	Expected string
	Actual   string
}

// NewErrUpdateDeploymentChanged creates an ErrUpdateDeploymentChanged.
func NewErrUpdateDeploymentChanged(expected string, actual string) error {
	return &ErrUpdateDeploymentChanged{Expected: expected, Actual: actual}
}

func (e *ErrUpdateDeploymentChanged) Error() string {
	return fmt.Sprintf("the deployment no longer runs the candidate (%s); run forge update --abort", e.Actual)
}

func (e *ErrUpdateDeploymentChanged) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrUpdateDeploymentChanged) ErrorCode() string { return "update_deployment_changed" }

// ErrUpdateRolledBack means the canary was stopped and the previous version serves again.
type ErrUpdateRolledBack struct {
	CandidateVersion string
	Cause            string
	Reasons          []string
}

// NewErrUpdateRolledBack creates an ErrUpdateRolledBack.
func NewErrUpdateRolledBack(candidateVersion string, cause string, reasons []string) error {
	return &ErrUpdateRolledBack{CandidateVersion: candidateVersion, Cause: cause, Reasons: reasons}
}

func (e *ErrUpdateRolledBack) Error() string {
	return fmt.Sprintf("%s was rolled back (%s): %s", e.CandidateVersion, e.Cause, strings.Join(e.Reasons, "; "))
}

func (e *ErrUpdateRolledBack) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrUpdateRolledBack) ErrorCode() string { return "update_rolled_back" }

// ErrUpdateCancelled means the user cancelled the update before install.
type ErrUpdateCancelled struct {
	Err error
}

// NewErrUpdateCancelled creates an ErrUpdateCancelled.
func NewErrUpdateCancelled(err error) error {
	return &ErrUpdateCancelled{Err: err}
}

func (e *ErrUpdateCancelled) Error() string {
	return fmt.Sprintf("update cancelled: %v; the live version was not touched", e.Err)
}

func (e *ErrUpdateCancelled) Unwrap() error     { return e.Err }
func (e *ErrUpdateCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrUpdateCancelled) ErrorCode() string { return "update_cancelled" }

// ErrUpdateRecordCorrupt means update.json is not a record Forge can read.
type ErrUpdateRecordCorrupt struct {
	Path   string
	Reason string
}

// NewErrUpdateRecordCorrupt creates an ErrUpdateRecordCorrupt.
func NewErrUpdateRecordCorrupt(path string, reason string) error {
	return &ErrUpdateRecordCorrupt{Path: path, Reason: reason}
}

func (e *ErrUpdateRecordCorrupt) Error() string {
	return fmt.Sprintf("the update record %s is damaged: %s", e.Path, e.Reason)
}

func (e *ErrUpdateRecordCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUpdateRecordCorrupt) ErrorCode() string { return "update_record_corrupt" }

// ErrUnsupportedUpdateRecordVersion means update.json was written by a newer Forge.
type ErrUnsupportedUpdateRecordVersion struct {
	Path    string
	Version int
}

// NewErrUnsupportedUpdateRecordVersion creates an ErrUnsupportedUpdateRecordVersion.
func NewErrUnsupportedUpdateRecordVersion(path string, version int) error {
	return &ErrUnsupportedUpdateRecordVersion{Path: path, Version: version}
}

func (e *ErrUnsupportedUpdateRecordVersion) Error() string {
	return fmt.Sprintf("%s has schema_version %d; this forge reads 1", e.Path, e.Version)
}

func (e *ErrUnsupportedUpdateRecordVersion) ExitCode() int { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedUpdateRecordVersion) ErrorCode() string {
	return "update_record_version_unsupported"
}

// ErrLoadingUpdate wraps a failure while reading the update record.
type ErrLoadingUpdate struct {
	Err error
}

// NewErrLoadingUpdate creates an ErrLoadingUpdate.
func NewErrLoadingUpdate(err error) error {
	return &ErrLoadingUpdate{Err: err}
}

func (e *ErrLoadingUpdate) Error() string {
	return fmt.Sprintf("could not read the update record: %v", e.Err)
}

func (e *ErrLoadingUpdate) Unwrap() error     { return e.Err }
func (e *ErrLoadingUpdate) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingUpdate) ErrorCode() string { return "update_load_failed" }

// ErrSavingUpdate wraps a failure while writing the update record.
type ErrSavingUpdate struct {
	Err error
}

// NewErrSavingUpdate creates an ErrSavingUpdate.
func NewErrSavingUpdate(err error) error {
	return &ErrSavingUpdate{Err: err}
}

func (e *ErrSavingUpdate) Error() string {
	return fmt.Sprintf("could not save the update record: %v", e.Err)
}

func (e *ErrSavingUpdate) Unwrap() error     { return e.Err }
func (e *ErrSavingUpdate) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingUpdate) ErrorCode() string { return "update_save_failed" }

// ErrUpdateMisconfigured means the update service was built without one of its dependencies.
type ErrUpdateMisconfigured struct {
	Dependency string
}

// NewErrUpdateMisconfigured creates an ErrUpdateMisconfigured.
func NewErrUpdateMisconfigured(dependency string) error {
	return &ErrUpdateMisconfigured{Dependency: dependency}
}

func (e *ErrUpdateMisconfigured) Error() string {
	return fmt.Sprintf("update is not wired: %s is missing", e.Dependency)
}

func (e *ErrUpdateMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUpdateMisconfigured) ErrorCode() string { return "update_misconfigured" }

// ErrUpdateVersionFileUnsafe means a stored version file has a path that could leave the workspace, or that
// --reinstall never restores (only spec.yaml, forge.lock and prompts/<name> are restored).
type ErrUpdateVersionFileUnsafe struct {
	Path string
}

// NewErrUpdateVersionFileUnsafe creates an ErrUpdateVersionFileUnsafe.
func NewErrUpdateVersionFileUnsafe(path string) error {
	return &ErrUpdateVersionFileUnsafe{Path: path}
}

func (e *ErrUpdateVersionFileUnsafe) Error() string {
	return fmt.Sprintf("the stored version file %q cannot be restored: only spec.yaml, forge.lock and prompts/<name> are allowed", e.Path)
}

func (e *ErrUpdateVersionFileUnsafe) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUpdateVersionFileUnsafe) ErrorCode() string { return "update_version_file_unsafe" }
