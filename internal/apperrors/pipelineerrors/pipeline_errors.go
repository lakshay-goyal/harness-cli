package pipelineerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrPipelineAlreadyStarted means `forge new` ran on a project where a pipeline phase is no longer pending.
type ErrPipelineAlreadyStarted struct {
	Phase  string
	Status string
}

// NewErrPipelineAlreadyStarted creates an ErrPipelineAlreadyStarted.
func NewErrPipelineAlreadyStarted(phase string, status string) error {
	return &ErrPipelineAlreadyStarted{Phase: phase, Status: status}
}

func (e *ErrPipelineAlreadyStarted) Error() string {
	return fmt.Sprintf(`this project already started (phase %s is %s); run "forge resume"`, e.Phase, e.Status)
}

func (e *ErrPipelineAlreadyStarted) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrPipelineAlreadyStarted) ErrorCode() string { return "pipeline_already_started" }

// ErrPipelinePaused means a step ended without its user gate approved, so the pipeline waits for the user.
type ErrPipelinePaused struct {
	Phase string
	Gate  string
	Hint  string
}

// NewErrPipelinePaused creates an ErrPipelinePaused.
func NewErrPipelinePaused(phase string, gate string, hint string) error {
	return &ErrPipelinePaused{Phase: phase, Gate: gate, Hint: hint}
}

func (e *ErrPipelinePaused) Error() string {
	return fmt.Sprintf("paused at %s (gate %s not approved): %s", e.Phase, e.Gate, e.Hint)
}

func (e *ErrPipelinePaused) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrPipelinePaused) ErrorCode() string { return "pipeline_paused" }

// ErrPipelinePhaseBlocked means a step ended with its phase blocked, stale or in a status Forge does not know.
type ErrPipelinePhaseBlocked struct {
	Phase  string
	Status string
	Reason string
}

// NewErrPipelinePhaseBlocked creates an ErrPipelinePhaseBlocked.
func NewErrPipelinePhaseBlocked(phase string, status string, reason string) error {
	return &ErrPipelinePhaseBlocked{Phase: phase, Status: status, Reason: reason}
}

func (e *ErrPipelinePhaseBlocked) Error() string {
	return fmt.Sprintf(`phase %s is %s: %s; fix it, then run "forge resume"`, e.Phase, e.Status, e.Reason)
}

func (e *ErrPipelinePhaseBlocked) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrPipelinePhaseBlocked) ErrorCode() string { return "pipeline_phase_blocked" }

// ErrPipelineCancelled means the user cancelled the run before the next step started.
type ErrPipelineCancelled struct {
	Phase string
}

// NewErrPipelineCancelled creates an ErrPipelineCancelled.
func NewErrPipelineCancelled(phase string) error {
	return &ErrPipelineCancelled{Phase: phase}
}

func (e *ErrPipelineCancelled) Error() string {
	return fmt.Sprintf(`pipeline cancelled before %s; run "forge resume" to continue`, e.Phase)
}

func (e *ErrPipelineCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrPipelineCancelled) ErrorCode() string { return "pipeline_cancelled" }

// ErrPreparingPipeline wraps a failure while preparing a run (making its run id).
type ErrPreparingPipeline struct {
	Err error
}

// NewErrPreparingPipeline creates an ErrPreparingPipeline.
func NewErrPreparingPipeline(err error) error {
	return &ErrPreparingPipeline{Err: err}
}

func (e *ErrPreparingPipeline) Error() string {
	return fmt.Sprintf("could not prepare the pipeline run: %v", e.Err)
}

func (e *ErrPreparingPipeline) Unwrap() error     { return e.Err }
func (e *ErrPreparingPipeline) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPreparingPipeline) ErrorCode() string { return "pipeline_prepare_failed" }
