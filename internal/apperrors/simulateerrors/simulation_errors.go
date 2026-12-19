package simulateerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrSimulationMisconfigured means a simulation setting (FORGE_DIR, the time zone …) cannot be used.
type ErrSimulationMisconfigured struct {
	Setting string
	Reason  string
}

// NewErrSimulationMisconfigured creates an ErrSimulationMisconfigured.
func NewErrSimulationMisconfigured(setting string, reason string) error {
	return &ErrSimulationMisconfigured{Setting: setting, Reason: reason}
}

func (e *ErrSimulationMisconfigured) Error() string {
	return fmt.Sprintf("cannot simulate: %s %s", e.Setting, e.Reason)
}

func (e *ErrSimulationMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrSimulationMisconfigured) ErrorCode() string { return "simulation_misconfigured" }

// ErrSimulationNotBuilt means the project has no compiled entry file yet.
type ErrSimulationNotBuilt struct {
	Path string
}

// NewErrSimulationNotBuilt creates an ErrSimulationNotBuilt.
func NewErrSimulationNotBuilt(path string) error {
	return &ErrSimulationNotBuilt{Path: path}
}

func (e *ErrSimulationNotBuilt) Error() string {
	return fmt.Sprintf("no compiled project at %s yet; build the workflow first (run_build)", e.Path)
}

func (e *ErrSimulationNotBuilt) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrSimulationNotBuilt) ErrorCode() string { return "simulation_not_built" }

// ErrSimulationCancelled means the user stopped the simulation while the harness ran.
type ErrSimulationCancelled struct {
	Err error
}

// NewErrSimulationCancelled creates an ErrSimulationCancelled.
func NewErrSimulationCancelled(err error) error {
	return &ErrSimulationCancelled{Err: err}
}

func (e *ErrSimulationCancelled) Error() string {
	return fmt.Sprintf("simulation cancelled: %v", e.Err)
}

func (e *ErrSimulationCancelled) Unwrap() error     { return e.Err }
func (e *ErrSimulationCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrSimulationCancelled) ErrorCode() string { return "simulation_cancelled" }

// ErrPreparingSimulation wraps a failure before the harness starts (random source, storage).
type ErrPreparingSimulation struct {
	Err error
}

// NewErrPreparingSimulation creates an ErrPreparingSimulation.
func NewErrPreparingSimulation(err error) error {
	return &ErrPreparingSimulation{Err: err}
}

func (e *ErrPreparingSimulation) Error() string {
	return fmt.Sprintf("could not prepare the simulation: %v", e.Err)
}

func (e *ErrPreparingSimulation) Unwrap() error     { return e.Err }
func (e *ErrPreparingSimulation) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPreparingSimulation) ErrorCode() string { return "simulation_prepare_failed" }

// ErrSavingSimulation wraps a failure while writing result.json or latest.json.
type ErrSavingSimulation struct {
	Err error
}

// NewErrSavingSimulation creates an ErrSavingSimulation.
func NewErrSavingSimulation(err error) error {
	return &ErrSavingSimulation{Err: err}
}

func (e *ErrSavingSimulation) Error() string {
	return fmt.Sprintf("could not save the simulation: %v", e.Err)
}

func (e *ErrSavingSimulation) Unwrap() error     { return e.Err }
func (e *ErrSavingSimulation) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingSimulation) ErrorCode() string { return "simulation_save_failed" }

// ErrLoadingSimulation wraps a failure while reading a saved simulation.
type ErrLoadingSimulation struct {
	Err error
}

// NewErrLoadingSimulation creates an ErrLoadingSimulation.
func NewErrLoadingSimulation(err error) error {
	return &ErrLoadingSimulation{Err: err}
}

func (e *ErrLoadingSimulation) Error() string {
	return fmt.Sprintf("could not load the simulation: %v", e.Err)
}

func (e *ErrLoadingSimulation) Unwrap() error     { return e.Err }
func (e *ErrLoadingSimulation) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingSimulation) ErrorCode() string { return "simulation_load_failed" }

// ErrSimulationNotFound means no simulation has been saved yet.
type ErrSimulationNotFound struct{}

// NewErrSimulationNotFound creates an ErrSimulationNotFound.
func NewErrSimulationNotFound() error {
	return &ErrSimulationNotFound{}
}

func (e *ErrSimulationNotFound) Error() string {
	return "no simulation has run yet; run the simulation first (run_simulation)"
}

func (e *ErrSimulationNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrSimulationNotFound) ErrorCode() string { return "simulation_not_found" }

// ErrSimulationOutputUnreadable means a harness file is not valid JSON or has the wrong schema version.
// Line is 1-based for JSONL files and 0 for whole-file problems.
type ErrSimulationOutputUnreadable struct {
	File   string
	Line   int
	Reason string
}

// NewErrSimulationOutputUnreadable creates an ErrSimulationOutputUnreadable.
func NewErrSimulationOutputUnreadable(file string, line int, reason string) error {
	return &ErrSimulationOutputUnreadable{File: file, Line: line, Reason: reason}
}

func (e *ErrSimulationOutputUnreadable) Error() string {
	if e.Line == 0 {
		return fmt.Sprintf("cannot read %s: %s", e.File, e.Reason)
	}
	return fmt.Sprintf("cannot read %s line %d: %s", e.File, e.Line, e.Reason)
}

func (e *ErrSimulationOutputUnreadable) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSimulationOutputUnreadable) ErrorCode() string { return "simulation_output_unreadable" }

// ErrSimulationFailed means at least one ledger assertion failed. FailedRuns says which runs failed and why, when the
// workflow's own runs failed.
type ErrSimulationFailed struct {
	RunID            string
	FailedAssertions int
	FailedRuns       string
}

// NewErrSimulationFailed creates an ErrSimulationFailed.
func NewErrSimulationFailed(runID string, failedAssertions int) error {
	return &ErrSimulationFailed{RunID: runID, FailedAssertions: failedAssertions}
}

// NewErrSimulationRunsFailed creates an ErrSimulationFailed that also says which runs failed and why.
func NewErrSimulationRunsFailed(runID string, failedAssertions int, failedRuns string) error {
	return &ErrSimulationFailed{RunID: runID, FailedAssertions: failedAssertions, FailedRuns: failedRuns}
}

func (e *ErrSimulationFailed) Error() string {
	message := fmt.Sprintf("simulation %s failed %d ledger assertion(s)", e.RunID, e.FailedAssertions)
	if e.FailedRuns == "" {
		return message
	}
	return message + ". " + e.FailedRuns
}

func (e *ErrSimulationFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrSimulationFailed) ErrorCode() string { return "simulation_failed" }

// ErrSimulationInconclusive means the simulation could not show that the workflow is right (status unknown).
type ErrSimulationInconclusive struct {
	RunID  string
	Reason string
}

// NewErrSimulationInconclusive creates an ErrSimulationInconclusive.
func NewErrSimulationInconclusive(runID string, reason string) error {
	return &ErrSimulationInconclusive{RunID: runID, Reason: reason}
}

func (e *ErrSimulationInconclusive) Error() string {
	return fmt.Sprintf("simulation %s is inconclusive: %s", e.RunID, e.Reason)
}

func (e *ErrSimulationInconclusive) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrSimulationInconclusive) ErrorCode() string { return "simulation_inconclusive" }

// ErrSimulationInfrastructure means the harness could not finish (status error_infra); a retry may help.
type ErrSimulationInfrastructure struct {
	RunID  string
	Reason string
}

// NewErrSimulationInfrastructure creates an ErrSimulationInfrastructure.
func NewErrSimulationInfrastructure(runID string, reason string) error {
	return &ErrSimulationInfrastructure{RunID: runID, Reason: reason}
}

func (e *ErrSimulationInfrastructure) Error() string {
	return fmt.Sprintf("simulation %s could not finish: %s (retry)", e.RunID, e.Reason)
}

func (e *ErrSimulationInfrastructure) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrSimulationInfrastructure) ErrorCode() string { return "simulation_infra_error" }

// ErrN8nImageDownloadFailed means the person agreed to download the pinned n8n image and the download failed.
type ErrN8nImageDownloadFailed struct {
	Image string
	Err   error
}

// NewErrN8nImageDownloadFailed creates an ErrN8nImageDownloadFailed.
func NewErrN8nImageDownloadFailed(image string, err error) error {
	return &ErrN8nImageDownloadFailed{Image: image, Err: err}
}

func (e *ErrN8nImageDownloadFailed) Error() string {
	return fmt.Sprintf("Forge could not download the n8n image %s that n8n workflows are checked in: %v. Check that Docker is running and the internet is reachable, then ask Forge to verify again (run_verify)", e.Image, e.Err)
}

func (e *ErrN8nImageDownloadFailed) Unwrap() error     { return e.Err }
func (e *ErrN8nImageDownloadFailed) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrN8nImageDownloadFailed) ErrorCode() string { return "n8n_image_download_failed" }
