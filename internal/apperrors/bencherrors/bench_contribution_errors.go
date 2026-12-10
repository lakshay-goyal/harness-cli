package bencherrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// shortSpecHashLength is how many characters of a spec hash an error message shows.
const shortSpecHashLength = 12

// ErrBenchContributionConsentRequired means `forge bench contribute` ran without --consent.
type ErrBenchContributionConsentRequired struct {
	RunID string
}

// NewErrBenchContributionConsentRequired creates an ErrBenchContributionConsentRequired.
func NewErrBenchContributionConsentRequired(runID string) error {
	return &ErrBenchContributionConsentRequired{RunID: runID}
}

func (e *ErrBenchContributionConsentRequired) Error() string {
	return fmt.Sprintf("contributing run %s to ForgeBench needs your consent; nothing was read or written. "+
		"Re-run with --consent to build a local, anonymized draft for your review", e.RunID)
}

func (e *ErrBenchContributionConsentRequired) ExitCode() int {
	return sharederrors.ExitCodeGateNotPassed
}
func (e *ErrBenchContributionConsentRequired) ErrorCode() string {
	return "bench_contribution_consent_required"
}

// ErrBenchContributionRunNotFound means the run id is not in deploy/runs.jsonl.
type ErrBenchContributionRunNotFound struct {
	RunID string
}

// NewErrBenchContributionRunNotFound creates an ErrBenchContributionRunNotFound.
func NewErrBenchContributionRunNotFound(runID string) error {
	return &ErrBenchContributionRunNotFound{RunID: runID}
}

func (e *ErrBenchContributionRunNotFound) Error() string {
	return fmt.Sprintf("no production run %q in deploy/runs.jsonl", e.RunID)
}

func (e *ErrBenchContributionRunNotFound) ExitCode() int { return sharederrors.ExitCodeNotFound }
func (e *ErrBenchContributionRunNotFound) ErrorCode() string {
	return "bench_contribution_run_not_found"
}

// ErrBenchContributionRunNotFailed means the run's last status is not "failed".
type ErrBenchContributionRunNotFailed struct {
	RunID  string
	Status string
}

// NewErrBenchContributionRunNotFailed creates an ErrBenchContributionRunNotFailed.
func NewErrBenchContributionRunNotFailed(runID string, status string) error {
	return &ErrBenchContributionRunNotFailed{RunID: runID, Status: status}
}

func (e *ErrBenchContributionRunNotFailed) Error() string {
	return fmt.Sprintf("run %s has status %s; only a failed production run can become a ForgeBench task", e.RunID, e.Status)
}

func (e *ErrBenchContributionRunNotFailed) ExitCode() int { return sharederrors.ExitCodeInvalidInput }
func (e *ErrBenchContributionRunNotFailed) ErrorCode() string {
	return "bench_contribution_run_not_failed"
}

// ErrBenchContributionFixtureMissing means the failed run has no regression fixture yet.
type ErrBenchContributionFixtureMissing struct {
	RunID string
}

// NewErrBenchContributionFixtureMissing creates an ErrBenchContributionFixtureMissing.
func NewErrBenchContributionFixtureMissing(runID string) error {
	return &ErrBenchContributionFixtureMissing{RunID: runID}
}

func (e *ErrBenchContributionFixtureMissing) Error() string {
	return fmt.Sprintf("run %s has no regression fixture (regressions/%s.json); run forge monitor to capture it first", e.RunID, e.RunID)
}

func (e *ErrBenchContributionFixtureMissing) ExitCode() int { return sharederrors.ExitCodeNotFound }
func (e *ErrBenchContributionFixtureMissing) ErrorCode() string {
	return "bench_contribution_fixture_missing"
}

// ErrBenchContributionInputMissing means a project file the contribution needs does not exist.
type ErrBenchContributionInputMissing struct {
	Artifact string
}

// NewErrBenchContributionInputMissing creates an ErrBenchContributionInputMissing.
func NewErrBenchContributionInputMissing(artifact string) error {
	return &ErrBenchContributionInputMissing{Artifact: artifact}
}

func (e *ErrBenchContributionInputMissing) Error() string {
	return fmt.Sprintf("no %s found; a contribution needs the deployed workflow's %s", e.Artifact, e.Artifact)
}

func (e *ErrBenchContributionInputMissing) ExitCode() int { return sharederrors.ExitCodeNotFound }
func (e *ErrBenchContributionInputMissing) ErrorCode() string {
	return "bench_contribution_input_missing"
}

// ErrLoadingBenchContributionInput wraps a lower-level failure while reading one input of a contribution.
type ErrLoadingBenchContributionInput struct {
	Artifact string
	Err      error
}

// NewErrLoadingBenchContributionInput creates an ErrLoadingBenchContributionInput.
func NewErrLoadingBenchContributionInput(artifact string, err error) error {
	return &ErrLoadingBenchContributionInput{Artifact: artifact, Err: err}
}

func (e *ErrLoadingBenchContributionInput) Error() string {
	return fmt.Sprintf("could not read %s for the contribution: %v", e.Artifact, e.Err)
}

func (e *ErrLoadingBenchContributionInput) Unwrap() error { return e.Err }
func (e *ErrLoadingBenchContributionInput) ExitCode() int { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingBenchContributionInput) ErrorCode() string {
	return "bench_contribution_input_load_failed"
}

// ErrBenchContributionSpecChanged means spec.yaml is not the spec the failed run used.
type ErrBenchContributionSpecChanged struct {
	FixtureSpecHash string
	CurrentSpecHash string
}

// NewErrBenchContributionSpecChanged creates an ErrBenchContributionSpecChanged.
func NewErrBenchContributionSpecChanged(fixtureSpecHash string, currentSpecHash string) error {
	return &ErrBenchContributionSpecChanged{FixtureSpecHash: fixtureSpecHash, CurrentSpecHash: currentSpecHash}
}

func (e *ErrBenchContributionSpecChanged) Error() string {
	return fmt.Sprintf("spec.yaml changed since the run failed (%s → %s); a contribution must use the spec that failed",
		shortSpecHash(e.FixtureSpecHash), shortSpecHash(e.CurrentSpecHash))
}

func (e *ErrBenchContributionSpecChanged) ExitCode() int { return sharederrors.ExitCodeConflict }
func (e *ErrBenchContributionSpecChanged) ErrorCode() string {
	return "bench_contribution_spec_changed"
}

// shortSpecHash keeps the first 12 characters of a hash, or the whole hash when it is shorter.
func shortSpecHash(hash string) string {
	if len(hash) <= shortSpecHashLength {
		return hash
	}
	return hash[:shortSpecHashLength]
}

// ErrBenchContributionExists means a complete draft for this run is already on disk.
type ErrBenchContributionExists struct {
	TaskID string
	Folder string
}

// NewErrBenchContributionExists creates an ErrBenchContributionExists.
func NewErrBenchContributionExists(taskID string, folder string) error {
	return &ErrBenchContributionExists{TaskID: taskID, Folder: folder}
}

func (e *ErrBenchContributionExists) Error() string {
	return fmt.Sprintf("a draft for this run already exists in %s; review or delete it first", e.Folder)
}

func (e *ErrBenchContributionExists) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrBenchContributionExists) ErrorCode() string { return "bench_contribution_exists" }

// ErrBenchContributionDraftInvalid means the draft breaks one of the ForgeBench task checks.
type ErrBenchContributionDraftInvalid struct {
	TaskID string
	Reason string
}

// NewErrBenchContributionDraftInvalid creates an ErrBenchContributionDraftInvalid.
func NewErrBenchContributionDraftInvalid(taskID string, reason string) error {
	return &ErrBenchContributionDraftInvalid{TaskID: taskID, Reason: reason}
}

func (e *ErrBenchContributionDraftInvalid) Error() string {
	return fmt.Sprintf("draft ForgeBench task %s does not pass the task checks: %s; no draft was kept", e.TaskID, e.Reason)
}

func (e *ErrBenchContributionDraftInvalid) ExitCode() int { return sharederrors.ExitCodeCheckFailed }
func (e *ErrBenchContributionDraftInvalid) ErrorCode() string {
	return "bench_contribution_draft_invalid"
}

// ErrSavingBenchContribution wraps a lower-level failure while writing the draft files.
type ErrSavingBenchContribution struct {
	TaskID string
	Err    error
}

// NewErrSavingBenchContribution creates an ErrSavingBenchContribution.
func NewErrSavingBenchContribution(taskID string, err error) error {
	return &ErrSavingBenchContribution{TaskID: taskID, Err: err}
}

func (e *ErrSavingBenchContribution) Error() string {
	return fmt.Sprintf("could not save draft ForgeBench task %s: %v; the partial draft was removed", e.TaskID, e.Err)
}

func (e *ErrSavingBenchContribution) Unwrap() error     { return e.Err }
func (e *ErrSavingBenchContribution) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingBenchContribution) ErrorCode() string { return "bench_contribution_save_failed" }

// ErrBenchContributionAnonymizerFailed means the anonymizer could not be built (for example, a known-terms
// pattern too large to compile).
type ErrBenchContributionAnonymizerFailed struct {
	Err error
}

// NewErrBenchContributionAnonymizerFailed creates an ErrBenchContributionAnonymizerFailed.
func NewErrBenchContributionAnonymizerFailed(err error) error {
	return &ErrBenchContributionAnonymizerFailed{Err: err}
}

func (e *ErrBenchContributionAnonymizerFailed) Error() string {
	return fmt.Sprintf("could not prepare the anonymizer: %v; nothing was written", e.Err)
}

func (e *ErrBenchContributionAnonymizerFailed) Unwrap() error { return e.Err }
func (e *ErrBenchContributionAnonymizerFailed) ExitCode() int {
	return sharederrors.ExitCodeInternalError
}
func (e *ErrBenchContributionAnonymizerFailed) ErrorCode() string {
	return "bench_contribution_anonymizer_failed"
}
