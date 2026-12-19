package sharederrors

import "fmt"

// ErrThinkingLimitReached means a thinking task stopped because it gave no answer text within its limit.
// ThoughtTooLong is true when the model used the whole output limit on thinking and returned no answer
// (finish_reason length); that is a thinking error, never a format error.
type ErrThinkingLimitReached struct {
	Task           string
	LimitSeconds   int
	ThoughtTooLong bool
}

// NewErrThinkingLimitReached creates an ErrThinkingLimitReached for a task and its limit in seconds.
func NewErrThinkingLimitReached(task string, limitSeconds int) error {
	return &ErrThinkingLimitReached{Task: task, LimitSeconds: limitSeconds}
}

// NewErrThoughtTooLong creates the thinking error for an empty answer with finish_reason length.
func NewErrThoughtTooLong(task string) error {
	return &ErrThinkingLimitReached{Task: task, LimitSeconds: 0, ThoughtTooLong: true}
}

func (e *ErrThinkingLimitReached) Error() string {
	if e.ThoughtTooLong {
		return fmt.Sprintf("the model thought too long on task %q and returned no answer (thought too long)", e.Task)
	}
	return fmt.Sprintf("the model gave no answer within %d s on task %q; try a smaller task or raise the difficulty", e.LimitSeconds, e.Task)
}

func (e *ErrThinkingLimitReached) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrThinkingLimitReached) ErrorCode() string { return "thinking_limit_reached" }

// ErrThinkingLevelUnsupported means a model refused the requested thinking level even after the fixed fallback.
// It is an internal error that lets callers fall back, never a request to the model to think again.
type ErrThinkingLevelUnsupported struct {
	Task  string
	Level string
	Err   error
}

// NewErrThinkingLevelUnsupported creates an ErrThinkingLevelUnsupported.
func NewErrThinkingLevelUnsupported(task string, level string, err error) error {
	return &ErrThinkingLevelUnsupported{Task: task, Level: level, Err: err}
}

func (e *ErrThinkingLevelUnsupported) Error() string {
	return fmt.Sprintf("the model does not support thinking level %q for task %q: %s", e.Level, e.Task, DescribeCause(e.Err))
}

func (e *ErrThinkingLevelUnsupported) Unwrap() error     { return e.Err }
func (e *ErrThinkingLevelUnsupported) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrThinkingLevelUnsupported) ErrorCode() string { return "thinking_level_unsupported" }
