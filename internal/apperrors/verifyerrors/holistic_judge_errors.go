package verifyerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrSimulationOutputNotFound means the simulation run has no summary.json, so there is nothing to judge.
type ErrSimulationOutputNotFound struct {
	RunID string
	File  string // the missing file, for example sim/<run-id>/summary.json
}

// NewErrSimulationOutputNotFound creates an ErrSimulationOutputNotFound.
func NewErrSimulationOutputNotFound(runID string, file string) error {
	return &ErrSimulationOutputNotFound{RunID: runID, File: file}
}

func (e *ErrSimulationOutputNotFound) Error() string {
	return fmt.Sprintf("no simulation output at %s; run the simulation first (run_simulation)", e.File)
}

func (e *ErrSimulationOutputNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrSimulationOutputNotFound) ErrorCode() string { return "simulation_output_not_found" }

// ErrLoadingSimulationOutput wraps a lower-level failure while reading a simulation output file.
type ErrLoadingSimulationOutput struct {
	File string
	Err  error
}

// NewErrLoadingSimulationOutput creates an ErrLoadingSimulationOutput.
func NewErrLoadingSimulationOutput(file string, err error) error {
	return &ErrLoadingSimulationOutput{File: file, Err: err}
}

func (e *ErrLoadingSimulationOutput) Error() string {
	return fmt.Sprintf("could not load %s: %v", e.File, e.Err)
}

func (e *ErrLoadingSimulationOutput) Unwrap() error     { return e.Err }
func (e *ErrLoadingSimulationOutput) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingSimulationOutput) ErrorCode() string { return "simulation_output_load_failed" }

// ErrSimulationNotCompleted means the simulation did not complete, so the holistic judge may not run on it.
type ErrSimulationNotCompleted struct {
	RunID  string
	Status string
}

// NewErrSimulationNotCompleted creates an ErrSimulationNotCompleted.
func NewErrSimulationNotCompleted(runID string, status string) error {
	return &ErrSimulationNotCompleted{RunID: runID, Status: status}
}

func (e *ErrSimulationNotCompleted) Error() string {
	if e.Status == "" {
		return fmt.Sprintf("simulation %s has no status, so it did not complete; the holistic judge needs a completed simulation", e.RunID)
	}
	return fmt.Sprintf("simulation %s is %s, not completed; the holistic judge needs a completed simulation", e.RunID, e.Status)
}

func (e *ErrSimulationNotCompleted) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrSimulationNotCompleted) ErrorCode() string { return "simulation_not_completed" }

// ErrSavingHolisticJudgeRecord wraps a lower-level failure while writing judge/holistic/<run-id>.json.
type ErrSavingHolisticJudgeRecord struct {
	Path string
	Err  error
}

// NewErrSavingHolisticJudgeRecord creates an ErrSavingHolisticJudgeRecord.
func NewErrSavingHolisticJudgeRecord(path string, err error) error {
	return &ErrSavingHolisticJudgeRecord{Path: path, Err: err}
}

func (e *ErrSavingHolisticJudgeRecord) Error() string {
	return fmt.Sprintf("could not save the judge record %s: %v", e.Path, e.Err)
}

func (e *ErrSavingHolisticJudgeRecord) Unwrap() error     { return e.Err }
func (e *ErrSavingHolisticJudgeRecord) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingHolisticJudgeRecord) ErrorCode() string { return "holistic_judge_record_save_failed" }
