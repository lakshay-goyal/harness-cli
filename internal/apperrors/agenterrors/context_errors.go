package agenterrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrCompactionFailed wraps a failed summary call of /compact. The lossless steps that ran before it are kept.
type ErrCompactionFailed struct {
	Err error
}

// NewErrCompactionFailed creates an ErrCompactionFailed.
func NewErrCompactionFailed(err error) error {
	return &ErrCompactionFailed{Err: err}
}

func (e *ErrCompactionFailed) Error() string {
	return fmt.Sprintf("the conversation was not summarized (the lossless steps were kept): %v", e.Err)
}

func (e *ErrCompactionFailed) Unwrap() error     { return e.Err }
func (e *ErrCompactionFailed) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrCompactionFailed) ErrorCode() string { return "agent_compaction_failed" }
