package bencherrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrScorecardHeadlineWithheld means at least one task was blocked by infrastructure, so no headline was published.
type ErrScorecardHeadlineWithheld struct {
	BlockedTaskIDs []string
}

// NewErrScorecardHeadlineWithheld creates an ErrScorecardHeadlineWithheld.
func NewErrScorecardHeadlineWithheld(blockedTaskIDs []string) error {
	return &ErrScorecardHeadlineWithheld{BlockedTaskIDs: blockedTaskIDs}
}

func (e *ErrScorecardHeadlineWithheld) Error() string {
	blockedCount := len(e.BlockedTaskIDs)
	countText := fmt.Sprintf("%d tasks were", blockedCount)
	if blockedCount == 1 {
		countText = "1 task was"
	}
	return fmt.Sprintf("no headline published: %s blocked by infrastructure (%s); fix them and score again",
		countText, strings.Join(e.BlockedTaskIDs, ", "))
}

func (e *ErrScorecardHeadlineWithheld) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrScorecardHeadlineWithheld) ErrorCode() string { return "scorecard_headline_withheld" }

// ErrScorecardTaskNotFound means a requested task id is not in the ForgeBench task set.
type ErrScorecardTaskNotFound struct {
	TaskID string
}

// NewErrScorecardTaskNotFound creates an ErrScorecardTaskNotFound.
func NewErrScorecardTaskNotFound(taskID string) error {
	return &ErrScorecardTaskNotFound{TaskID: taskID}
}

func (e *ErrScorecardTaskNotFound) Error() string {
	return fmt.Sprintf("no ForgeBench task %q in the task set", e.TaskID)
}

func (e *ErrScorecardTaskNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrScorecardTaskNotFound) ErrorCode() string { return "scorecard_task_not_found" }

// ErrScorecardTaskInvalid means a ForgeBench task file exists but cannot be used.
type ErrScorecardTaskInvalid struct {
	TaskID string
	Err    error
}

// NewErrScorecardTaskInvalid creates an ErrScorecardTaskInvalid.
func NewErrScorecardTaskInvalid(taskID string, err error) error {
	return &ErrScorecardTaskInvalid{TaskID: taskID, Err: err}
}

func (e *ErrScorecardTaskInvalid) Error() string {
	return fmt.Sprintf("ForgeBench task %q cannot be used: %v", e.TaskID, e.Err)
}

func (e *ErrScorecardTaskInvalid) Unwrap() error     { return e.Err }
func (e *ErrScorecardTaskInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrScorecardTaskInvalid) ErrorCode() string { return "scorecard_task_invalid" }

// ErrScorecardOracleRuleInvalid means an oracle check has a rule the ledger grammar does not know.
type ErrScorecardOracleRuleInvalid struct {
	TaskID  string
	CheckID string
	Rule    string
}

// NewErrScorecardOracleRuleInvalid creates an ErrScorecardOracleRuleInvalid.
func NewErrScorecardOracleRuleInvalid(taskID string, checkID string, rule string) error {
	return &ErrScorecardOracleRuleInvalid{TaskID: taskID, CheckID: checkID, Rule: rule}
}

func (e *ErrScorecardOracleRuleInvalid) Error() string {
	return fmt.Sprintf("task %q oracle check %s has a rule the ledger grammar does not know: %q", e.TaskID, e.CheckID, e.Rule)
}

func (e *ErrScorecardOracleRuleInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrScorecardOracleRuleInvalid) ErrorCode() string { return "scorecard_oracle_rule_invalid" }

// ErrScorecardCancelled means the context was cancelled while scoring.
type ErrScorecardCancelled struct {
	Err error
}

// NewErrScorecardCancelled creates an ErrScorecardCancelled.
func NewErrScorecardCancelled(err error) error {
	return &ErrScorecardCancelled{Err: err}
}

func (e *ErrScorecardCancelled) Error() string { return "scoring cancelled" }

func (e *ErrScorecardCancelled) Unwrap() error     { return e.Err }
func (e *ErrScorecardCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrScorecardCancelled) ErrorCode() string { return "scorecard_cancelled" }

// ErrScorecardInternal means scoring failed for a reason that is not the user's input.
type ErrScorecardInternal struct {
	Reason string
	Err    error
}

// NewErrScorecardInternal creates an ErrScorecardInternal.
func NewErrScorecardInternal(reason string, err error) error {
	return &ErrScorecardInternal{Reason: reason, Err: err}
}

func (e *ErrScorecardInternal) Error() string {
	return fmt.Sprintf("scoring failed (%s): %v", e.Reason, e.Err)
}

func (e *ErrScorecardInternal) Unwrap() error     { return e.Err }
func (e *ErrScorecardInternal) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrScorecardInternal) ErrorCode() string { return "scorecard_internal" }
