package verifyerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrNoSimulationRun means there is no simulation run to accept.
type ErrNoSimulationRun struct{}

// NewErrNoSimulationRun creates an ErrNoSimulationRun.
func NewErrNoSimulationRun() error {
	return &ErrNoSimulationRun{}
}

func (e *ErrNoSimulationRun) Error() string {
	return "no simulation run to accept: the latest verify report has no L3 simulation; run the verify first (run_verify), or rate a simulation run by its id (collect_acceptance with simulation_run_id)"
}

func (e *ErrNoSimulationRun) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNoSimulationRun) ErrorCode() string { return "no_simulation_run" }

// ErrSimulationRunNotFound means the run has no summary.json.
type ErrSimulationRunNotFound struct {
	RunID string
}

// NewErrSimulationRunNotFound creates an ErrSimulationRunNotFound.
func NewErrSimulationRunNotFound(runID string) error {
	return &ErrSimulationRunNotFound{RunID: runID}
}

func (e *ErrSimulationRunNotFound) Error() string {
	return fmt.Sprintf("simulation run %q not found (no sim/%s/summary.json)", e.RunID, e.RunID)
}

func (e *ErrSimulationRunNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrSimulationRunNotFound) ErrorCode() string { return "simulation_run_not_found" }

// ErrAcceptanceRunIncomplete means the simulation did not finish, so it cannot be accepted.
type ErrAcceptanceRunIncomplete struct {
	RunID   string
	Status  string
	Message string
}

// NewErrAcceptanceRunIncomplete creates an ErrAcceptanceRunIncomplete.
func NewErrAcceptanceRunIncomplete(runID string, status string, message string) error {
	return &ErrAcceptanceRunIncomplete{RunID: runID, Status: status, Message: message}
}

func (e *ErrAcceptanceRunIncomplete) Error() string {
	reasonText := ""
	if e.Message != "" {
		reasonText = ": " + e.Message
	}
	return fmt.Sprintf("simulation run %q did not complete (status %q)%s; run the simulation again (run_simulation)", e.RunID, e.Status, reasonText)
}

func (e *ErrAcceptanceRunIncomplete) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrAcceptanceRunIncomplete) ErrorCode() string { return "acceptance_run_incomplete" }

// ErrNoAcceptanceSamples means the run has no outputs or failures to review.
type ErrNoAcceptanceSamples struct {
	RunID string
}

// NewErrNoAcceptanceSamples creates an ErrNoAcceptanceSamples.
func NewErrNoAcceptanceSamples(runID string) error {
	return &ErrNoAcceptanceSamples{RunID: runID}
}

func (e *ErrNoAcceptanceSamples) Error() string {
	return fmt.Sprintf("simulation run %q produced no outputs or failures to review", e.RunID)
}

func (e *ErrNoAcceptanceSamples) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrNoAcceptanceSamples) ErrorCode() string { return "no_acceptance_samples" }

// ErrLoadingAcceptanceInput wraps a failure while reading a file the acceptance needs.
type ErrLoadingAcceptanceInput struct {
	What string
	Err  error
}

// NewErrLoadingAcceptanceInput creates an ErrLoadingAcceptanceInput.
func NewErrLoadingAcceptanceInput(what string, err error) error {
	return &ErrLoadingAcceptanceInput{What: what, Err: err}
}

func (e *ErrLoadingAcceptanceInput) Error() string {
	return fmt.Sprintf("could not read %s: %v", e.What, e.Err)
}

func (e *ErrLoadingAcceptanceInput) Unwrap() error     { return e.Err }
func (e *ErrLoadingAcceptanceInput) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingAcceptanceInput) ErrorCode() string { return "loading_acceptance_input_failed" }

// ErrAcceptanceLabelsCorrupt means the labels file has a line that is not a valid label.
type ErrAcceptanceLabelsCorrupt struct {
	Path string
	Line int
	Err  error
}

// NewErrAcceptanceLabelsCorrupt creates an ErrAcceptanceLabelsCorrupt.
func NewErrAcceptanceLabelsCorrupt(path string, line int, err error) error {
	return &ErrAcceptanceLabelsCorrupt{Path: path, Line: line, Err: err}
}

func (e *ErrAcceptanceLabelsCorrupt) Error() string {
	return fmt.Sprintf("acceptance labels %s are not valid (line %d): %v", e.Path, e.Line, e.Err)
}

func (e *ErrAcceptanceLabelsCorrupt) Unwrap() error     { return e.Err }
func (e *ErrAcceptanceLabelsCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrAcceptanceLabelsCorrupt) ErrorCode() string { return "acceptance_labels_corrupt" }

// ErrSavingAcceptanceLabels wraps a failure while appending the labels.
type ErrSavingAcceptanceLabels struct {
	Err error
}

// NewErrSavingAcceptanceLabels creates an ErrSavingAcceptanceLabels.
func NewErrSavingAcceptanceLabels(err error) error {
	return &ErrSavingAcceptanceLabels{Err: err}
}

func (e *ErrSavingAcceptanceLabels) Error() string {
	return fmt.Sprintf("could not save acceptance labels: %v", e.Err)
}

func (e *ErrSavingAcceptanceLabels) Unwrap() error     { return e.Err }
func (e *ErrSavingAcceptanceLabels) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingAcceptanceLabels) ErrorCode() string { return "saving_acceptance_labels_failed" }

// ErrSimulationRejected means the user did not accept the simulation.
type ErrSimulationRejected struct {
	RunID       string
	PassedCount int
	TotalCount  int
}

// NewErrSimulationRejected creates an ErrSimulationRejected.
func NewErrSimulationRejected(runID string, passedCount int, totalCount int) error {
	return &ErrSimulationRejected{RunID: runID, PassedCount: passedCount, TotalCount: totalCount}
}

func (e *ErrSimulationRejected) Error() string {
	return fmt.Sprintf("simulation run %q was not accepted (%d of %d samples passed); fix the workflow (repair_spec, or run_build to build it again), then run the simulation again (run_simulation)", e.RunID, e.PassedCount, e.TotalCount)
}

func (e *ErrSimulationRejected) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrSimulationRejected) ErrorCode() string { return "simulation_rejected" }

// ErrAcceptanceCancelled means the context was cancelled while the user was labeling.
type ErrAcceptanceCancelled struct {
	Err error
}

// NewErrAcceptanceCancelled creates an ErrAcceptanceCancelled.
func NewErrAcceptanceCancelled(err error) error {
	return &ErrAcceptanceCancelled{Err: err}
}

func (e *ErrAcceptanceCancelled) Error() string {
	return fmt.Sprintf("acceptance was cancelled: %v", e.Err)
}

func (e *ErrAcceptanceCancelled) Unwrap() error     { return e.Err }
func (e *ErrAcceptanceCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrAcceptanceCancelled) ErrorCode() string { return "acceptance_cancelled" }

// ErrAcceptanceLabelVersionUnsupported means a label line has a schema_version this Forge cannot read.
type ErrAcceptanceLabelVersionUnsupported struct {
	Version int
}

// NewErrAcceptanceLabelVersionUnsupported creates an ErrAcceptanceLabelVersionUnsupported for the version found.
func NewErrAcceptanceLabelVersionUnsupported(version int) error {
	return &ErrAcceptanceLabelVersionUnsupported{Version: version}
}

func (e *ErrAcceptanceLabelVersionUnsupported) Error() string {
	return fmt.Sprintf("unsupported schema_version %d", e.Version)
}

func (e *ErrAcceptanceLabelVersionUnsupported) ExitCode() int {
	return sharederrors.ExitCodeInternalError
}
func (e *ErrAcceptanceLabelVersionUnsupported) ErrorCode() string {
	return "acceptance_label_version_unsupported"
}
