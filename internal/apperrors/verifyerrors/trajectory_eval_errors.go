package verifyerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrTrajectoryNodeNotFound means the spec has no node with the given id.
type ErrTrajectoryNodeNotFound struct {
	NodeID string
}

// NewErrTrajectoryNodeNotFound creates an ErrTrajectoryNodeNotFound.
func NewErrTrajectoryNodeNotFound(nodeID string) error {
	return &ErrTrajectoryNodeNotFound{NodeID: nodeID}
}

func (e *ErrTrajectoryNodeNotFound) Error() string {
	return fmt.Sprintf("no node %q in spec.yaml", e.NodeID)
}

func (e *ErrTrajectoryNodeNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrTrajectoryNodeNotFound) ErrorCode() string { return "trajectory_node_not_found" }

// ErrTrajectoryNodeKindUnsupported means the node is not an agent node.
type ErrTrajectoryNodeKindUnsupported struct {
	NodeID string
	Kind   string
}

// NewErrTrajectoryNodeKindUnsupported creates an ErrTrajectoryNodeKindUnsupported.
func NewErrTrajectoryNodeKindUnsupported(nodeID string, kind string) error {
	return &ErrTrajectoryNodeKindUnsupported{NodeID: nodeID, Kind: kind}
}

func (e *ErrTrajectoryNodeKindUnsupported) Error() string {
	return fmt.Sprintf("node %q is kind %q; trajectory evals need kind agent", e.NodeID, e.Kind)
}

func (e *ErrTrajectoryNodeKindUnsupported) ExitCode() int { return sharederrors.ExitCodeInvalidInput }
func (e *ErrTrajectoryNodeKindUnsupported) ErrorCode() string {
	return "trajectory_node_kind_unsupported"
}

// ErrTrajectoryInputMissing means a file the eval needs does not exist.
type ErrTrajectoryInputMissing struct {
	File string
}

// NewErrTrajectoryInputMissing creates an ErrTrajectoryInputMissing.
func NewErrTrajectoryInputMissing(file string) error {
	return &ErrTrajectoryInputMissing{File: file}
}

func (e *ErrTrajectoryInputMissing) Error() string {
	return fmt.Sprintf("cannot evaluate: %s does not exist", e.File)
}

func (e *ErrTrajectoryInputMissing) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrTrajectoryInputMissing) ErrorCode() string { return "trajectory_input_missing" }

// ErrLoadingTrajectoryInputs wraps a lower-level failure while reading the eval inputs.
type ErrLoadingTrajectoryInputs struct {
	Err error
}

// NewErrLoadingTrajectoryInputs creates an ErrLoadingTrajectoryInputs.
func NewErrLoadingTrajectoryInputs(err error) error {
	return &ErrLoadingTrajectoryInputs{Err: err}
}

func (e *ErrLoadingTrajectoryInputs) Error() string {
	return fmt.Sprintf("could not read trajectory eval inputs: %s", sharederrors.DescribeCause(e.Err))
}

func (e *ErrLoadingTrajectoryInputs) Unwrap() error     { return e.Err }
func (e *ErrLoadingTrajectoryInputs) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingTrajectoryInputs) ErrorCode() string { return "trajectory_load_failed" }

// ErrTrajectoryMalformed means an event of a run could not be read as a trajectory step.
type ErrTrajectoryMalformed struct {
	RunID    string
	Position int
	Reason   string
}

// NewErrTrajectoryMalformed creates an ErrTrajectoryMalformed. position is 1-based.
func NewErrTrajectoryMalformed(runID string, position int, reason string) error {
	return &ErrTrajectoryMalformed{RunID: runID, Position: position, Reason: reason}
}

func (e *ErrTrajectoryMalformed) Error() string {
	return fmt.Sprintf("run %s event %d: %s", e.RunID, e.Position, e.Reason)
}

func (e *ErrTrajectoryMalformed) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrTrajectoryMalformed) ErrorCode() string { return "trajectory_malformed" }

// ErrTrajectoryEvalCancelled means the context was cancelled during a trajectory eval.
type ErrTrajectoryEvalCancelled struct {
	NodeID string
	Err    error
}

// NewErrTrajectoryEvalCancelled creates an ErrTrajectoryEvalCancelled. err may be nil.
func NewErrTrajectoryEvalCancelled(nodeID string, err error) error {
	return &ErrTrajectoryEvalCancelled{NodeID: nodeID, Err: err}
}

func (e *ErrTrajectoryEvalCancelled) Error() string {
	return fmt.Sprintf("trajectory eval of %q was cancelled", e.NodeID)
}

func (e *ErrTrajectoryEvalCancelled) Unwrap() error     { return e.Err }
func (e *ErrTrajectoryEvalCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrTrajectoryEvalCancelled) ErrorCode() string { return "trajectory_eval_cancelled" }

// ErrTrajectoryVerdictInvalid means the judge gave no usable verdict, or its materials could not be built.
type ErrTrajectoryVerdictInvalid struct {
	Reason string
}

// NewErrTrajectoryVerdictInvalid creates an ErrTrajectoryVerdictInvalid.
func NewErrTrajectoryVerdictInvalid(reason string) error {
	return &ErrTrajectoryVerdictInvalid{Reason: reason}
}

func (e *ErrTrajectoryVerdictInvalid) Error() string     { return e.Reason }
func (e *ErrTrajectoryVerdictInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrTrajectoryVerdictInvalid) ErrorCode() string { return "trajectory_verdict_invalid" }
