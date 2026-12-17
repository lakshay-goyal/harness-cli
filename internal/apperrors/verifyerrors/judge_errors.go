package verifyerrors

import (
	"fmt"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrJudgeUnavailable means a judge could not be found or started.
type ErrJudgeUnavailable struct {
	Judge  string
	Reason string
	Err    error
}

// NewErrJudgeUnavailable creates an ErrJudgeUnavailable. err may be nil.
func NewErrJudgeUnavailable(judge string, reason string, err error) error {
	return &ErrJudgeUnavailable{Judge: judge, Reason: reason, Err: err}
}

func (e *ErrJudgeUnavailable) Error() string {
	return fmt.Sprintf("the %s judge is unavailable: %s", e.Judge, e.Reason)
}

func (e *ErrJudgeUnavailable) Unwrap() error     { return e.Err }
func (e *ErrJudgeUnavailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrJudgeUnavailable) ErrorCode() string { return "judge_unavailable" }

// ErrNoJudgeAvailable means neither the codex judge nor its fallback could answer.
type ErrNoJudgeAvailable struct {
	PrimaryReason  string
	FallbackReason string
}

// NewErrNoJudgeAvailable creates an ErrNoJudgeAvailable.
func NewErrNoJudgeAvailable(primaryReason string, fallbackReason string) error {
	return &ErrNoJudgeAvailable{PrimaryReason: primaryReason, FallbackReason: fallbackReason}
}

func (e *ErrNoJudgeAvailable) Error() string {
	return fmt.Sprintf("no judge is available: codex: %s; fallback: %s", e.PrimaryReason, e.FallbackReason)
}

func (e *ErrNoJudgeAvailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrNoJudgeAvailable) ErrorCode() string { return "no_judge_available" }

// ErrJudgeFailed means a judge ran but failed.
//
// The field is called ExitCode (the judge program's exit code), so the type cannot also have an
// ExitCode() method. It unwraps to judgeFailedProcessExit, which carries Forge's exit code 9, so
// ExitCodeFor still finds it through errors.As.
type ErrJudgeFailed struct {
	Judge    string
	ExitCode int
	Detail   string
}

// NewErrJudgeFailed creates an ErrJudgeFailed.
func NewErrJudgeFailed(judge string, exitCode int, detail string) error {
	return &ErrJudgeFailed{Judge: judge, ExitCode: exitCode, Detail: detail}
}

func (e *ErrJudgeFailed) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("the %s judge failed (exit code %d)", e.Judge, e.ExitCode)
	}
	return fmt.Sprintf("the %s judge failed (exit code %d): %s", e.Judge, e.ExitCode, e.Detail)
}

func (e *ErrJudgeFailed) Unwrap() error     { return judgeFailedProcessExit{} }
func (e *ErrJudgeFailed) ErrorCode() string { return "judge_failed" }

// judgeFailedProcessExit gives ErrJudgeFailed its Forge exit code (9).
type judgeFailedProcessExit struct{}

func (judgeFailedProcessExit) Error() string { return "the judge failed" }
func (judgeFailedProcessExit) ExitCode() int { return sharederrors.ExitCodeDependencyUnavailable }

// ErrJudgeTimedOut means a judge did not answer in time.
type ErrJudgeTimedOut struct {
	Judge   string
	Timeout time.Duration
}

// NewErrJudgeTimedOut creates an ErrJudgeTimedOut.
func NewErrJudgeTimedOut(judge string, timeout time.Duration) error {
	return &ErrJudgeTimedOut{Judge: judge, Timeout: timeout}
}

func (e *ErrJudgeTimedOut) Error() string {
	return fmt.Sprintf("the %s judge did not answer within %s", e.Judge, e.Timeout)
}

func (e *ErrJudgeTimedOut) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrJudgeTimedOut) ErrorCode() string { return "judge_timed_out" }

// ErrJudgeVerdictInvalid means a judge gave no usable verdict.
type ErrJudgeVerdictInvalid struct {
	Judge  string
	Reason string
}

// NewErrJudgeVerdictInvalid creates an ErrJudgeVerdictInvalid.
func NewErrJudgeVerdictInvalid(judge string, reason string) error {
	return &ErrJudgeVerdictInvalid{Judge: judge, Reason: reason}
}

func (e *ErrJudgeVerdictInvalid) Error() string {
	return fmt.Sprintf("the %s judge gave no usable verdict: %s", e.Judge, e.Reason)
}

func (e *ErrJudgeVerdictInvalid) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrJudgeVerdictInvalid) ErrorCode() string { return "judge_verdict_invalid" }

// ErrPreparingJudge means the judge's private folder or files could not be made.
type ErrPreparingJudge struct {
	Err error
}

// NewErrPreparingJudge creates an ErrPreparingJudge.
func NewErrPreparingJudge(err error) error {
	return &ErrPreparingJudge{Err: err}
}

func (e *ErrPreparingJudge) Error() string {
	return fmt.Sprintf("could not prepare the judge folder: %s", sharederrors.DescribeCause(e.Err))
}

func (e *ErrPreparingJudge) Unwrap() error     { return e.Err }
func (e *ErrPreparingJudge) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPreparingJudge) ErrorCode() string { return "judge_prepare_failed" }

// ErrThinkingLevelRefused means a judge refused its requested thinking level with an explicit HTTP 400 refusal.
type ErrThinkingLevelRefused struct {
	Judge string
	Err   error
}

// NewErrThinkingLevelRefused creates an ErrThinkingLevelRefused.
func NewErrThinkingLevelRefused(judge string, err error) error {
	return &ErrThinkingLevelRefused{Judge: judge, Err: err}
}

func (e *ErrThinkingLevelRefused) Error() string {
	return fmt.Sprintf("the %s judge refused the thinking level: %s", e.Judge, sharederrors.DescribeCause(e.Err))
}

func (e *ErrThinkingLevelRefused) Unwrap() error     { return e.Err }
func (e *ErrThinkingLevelRefused) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrThinkingLevelRefused) ErrorCode() string { return "thinking_level_refused" }
