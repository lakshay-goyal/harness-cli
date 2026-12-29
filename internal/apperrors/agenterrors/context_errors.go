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

// ErrConversationTooLong means the model refused the conversation because it does not fit in its context window.
type ErrConversationTooLong struct {
	Model string
	Err   error
}

// NewErrConversationTooLong creates an ErrConversationTooLong.
func NewErrConversationTooLong(model string, err error) error {
	return &ErrConversationTooLong{Model: model, Err: err}
}

// Error names "continue" and not /compact: a long turn that just failed can only be summarized after a new prompt.
func (e *ErrConversationTooLong) Error() string {
	return fmt.Sprintf("the conversation is too long for %s; %s, to go on with a shorter one, or pick a model with a larger window %s (%v)",
		e.Model, GoOnAdvice, WhereToPickModelAdvice, e.Err)
}

func (e *ErrConversationTooLong) Unwrap() error     { return e.Err }
func (e *ErrConversationTooLong) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrConversationTooLong) ErrorCode() string { return "agent_conversation_too_long" }
