package verifyerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrLoadingLabelEvalInputs wraps a failure while reading what `forge eval labels` needs
// (the acceptance labels, the recorded node inputs or an eval set).
type ErrLoadingLabelEvalInputs struct {
	What string
	Err  error
}

// NewErrLoadingLabelEvalInputs creates an ErrLoadingLabelEvalInputs.
func NewErrLoadingLabelEvalInputs(what string, err error) error {
	return &ErrLoadingLabelEvalInputs{What: what, Err: err}
}

func (e *ErrLoadingLabelEvalInputs) Error() string {
	return fmt.Sprintf("could not read %s for labelled eval cases: %v", e.What, e.Err)
}

func (e *ErrLoadingLabelEvalInputs) Unwrap() error     { return e.Err }
func (e *ErrLoadingLabelEvalInputs) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingLabelEvalInputs) ErrorCode() string { return "label_eval_load_failed" }

// ErrSavingLabelEvalCases wraps a failure while writing one node's eval set file.
type ErrSavingLabelEvalCases struct {
	NodeID string
	Err    error
}

// NewErrSavingLabelEvalCases creates an ErrSavingLabelEvalCases.
func NewErrSavingLabelEvalCases(nodeID string, err error) error {
	return &ErrSavingLabelEvalCases{NodeID: nodeID, Err: err}
}

func (e *ErrSavingLabelEvalCases) Error() string {
	return fmt.Sprintf("could not save eval cases of node %q: %v", e.NodeID, e.Err)
}

func (e *ErrSavingLabelEvalCases) Unwrap() error     { return e.Err }
func (e *ErrSavingLabelEvalCases) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingLabelEvalCases) ErrorCode() string { return "label_eval_save_failed" }

// ErrLabelEvalCasesCancelled means the context was cancelled before any eval set file was written.
type ErrLabelEvalCasesCancelled struct {
	Err error
}

// NewErrLabelEvalCasesCancelled creates an ErrLabelEvalCasesCancelled.
func NewErrLabelEvalCasesCancelled(err error) error {
	return &ErrLabelEvalCasesCancelled{Err: err}
}

func (e *ErrLabelEvalCasesCancelled) Error() string {
	return "adding labelled eval cases was cancelled"
}

func (e *ErrLabelEvalCasesCancelled) Unwrap() error     { return e.Err }
func (e *ErrLabelEvalCasesCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrLabelEvalCasesCancelled) ErrorCode() string { return "label_eval_cancelled" }
