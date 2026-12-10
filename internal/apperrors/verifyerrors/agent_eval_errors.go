package verifyerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrAgentEvalInvalid means an agent eval request breaks a rule of its shape (node, run id, case id or case input).
type ErrAgentEvalInvalid struct {
	Field  string
	Reason string
}

// NewErrAgentEvalInvalid creates an ErrAgentEvalInvalid.
func NewErrAgentEvalInvalid(field string, reason string) error {
	return &ErrAgentEvalInvalid{Field: field, Reason: reason}
}

func (e *ErrAgentEvalInvalid) Error() string {
	return fmt.Sprintf("agent eval request is invalid: %s", e.Reason)
}

func (e *ErrAgentEvalInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrAgentEvalInvalid) ErrorCode() string { return "agent_eval_invalid" }

// ErrAgentEvalRunFailed means an agent eval run could not be prepared, run or recorded.
type ErrAgentEvalRunFailed struct {
	RunID  string
	Reason string
	Err    error
}

// NewErrAgentEvalRunFailed creates an ErrAgentEvalRunFailed.
func NewErrAgentEvalRunFailed(runID string, reason string, err error) error {
	return &ErrAgentEvalRunFailed{RunID: runID, Reason: reason, Err: err}
}

func (e *ErrAgentEvalRunFailed) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("agent eval run %s failed: %s; retry", e.RunID, e.Reason)
	}
	return fmt.Sprintf("agent eval run %s failed: %s (%v); retry", e.RunID, e.Reason, e.Err)
}

func (e *ErrAgentEvalRunFailed) Unwrap() error     { return e.Err }
func (e *ErrAgentEvalRunFailed) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrAgentEvalRunFailed) ErrorCode() string { return "agent_eval_run_failed" }

// ErrAgentEvalMisconfigured means the agent eval runner was built without one of its dependencies.
type ErrAgentEvalMisconfigured struct {
	Dependency string
}

// NewErrAgentEvalMisconfigured creates an ErrAgentEvalMisconfigured.
func NewErrAgentEvalMisconfigured(dependency string) error {
	return &ErrAgentEvalMisconfigured{Dependency: dependency}
}

func (e *ErrAgentEvalMisconfigured) Error() string {
	return fmt.Sprintf("agent eval runner is not wired: %s is missing", e.Dependency)
}

func (e *ErrAgentEvalMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrAgentEvalMisconfigured) ErrorCode() string { return "agent_eval_misconfigured" }
