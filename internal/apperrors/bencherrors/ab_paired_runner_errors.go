package bencherrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrCandidateMustNotShip means the A/B ship rule found at least one regressed metric.
type ErrCandidateMustNotShip struct {
	RunID            string
	ResultPath       string
	RegressedMetrics []string
}

// NewErrCandidateMustNotShip creates an ErrCandidateMustNotShip.
func NewErrCandidateMustNotShip(runID string, resultPath string, regressedMetrics []string) error {
	return &ErrCandidateMustNotShip{RunID: runID, ResultPath: resultPath, RegressedMetrics: regressedMetrics}
}

func (e *ErrCandidateMustNotShip) Error() string {
	return fmt.Sprintf("candidate must not ship: %s regressed (%s); result: %s",
		abCountWithNoun(len(e.RegressedMetrics), "metric", "metrics"), strings.Join(e.RegressedMetrics, ", "), e.ResultPath)
}

func (e *ErrCandidateMustNotShip) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrCandidateMustNotShip) ErrorCode() string { return "ab_must_not_ship" }

// ErrABNoHeadline means at least one A/B pair was blocked, so no headline number is published.
type ErrABNoHeadline struct {
	RunID          string
	ResultPath     string
	BlockedTaskIDs []string
}

// NewErrABNoHeadline creates an ErrABNoHeadline.
func NewErrABNoHeadline(runID string, resultPath string, blockedTaskIDs []string) error {
	return &ErrABNoHeadline{RunID: runID, ResultPath: resultPath, BlockedTaskIDs: blockedTaskIDs}
}

func (e *ErrABNoHeadline) Error() string {
	return fmt.Sprintf("no headline: %s blocked by infrastructure (%s); result: %s",
		abCountWithNoun(len(e.BlockedTaskIDs), "pair", "pairs"), strings.Join(e.BlockedTaskIDs, ", "), e.ResultPath)
}

func (e *ErrABNoHeadline) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrABNoHeadline) ErrorCode() string { return "ab_no_headline" }

// ErrBenchArmUnavailable means one arm's forge binary cannot be found or does not answer `version`.
type ErrBenchArmUnavailable struct {
	Arm        string
	BinaryPath string
	Reason     string
	Err        error
}

// NewErrBenchArmUnavailable creates an ErrBenchArmUnavailable. cause may be nil.
func NewErrBenchArmUnavailable(arm string, binaryPath string, reason string, cause error) error {
	return &ErrBenchArmUnavailable{Arm: arm, BinaryPath: binaryPath, Reason: reason, Err: cause}
}

func (e *ErrBenchArmUnavailable) Error() string {
	return fmt.Sprintf("%s binary %q cannot run: %s", e.Arm, e.BinaryPath, e.Reason)
}

func (e *ErrBenchArmUnavailable) Unwrap() error     { return e.Err }
func (e *ErrBenchArmUnavailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrBenchArmUnavailable) ErrorCode() string { return "bench_arm_unavailable" }

// ErrBenchABScoringFailed means scoring one arm of an A/B run failed.
type ErrBenchABScoringFailed struct {
	Arm        string
	ResultPath string
	Err        error
}

// NewErrBenchABScoringFailed creates an ErrBenchABScoringFailed.
func NewErrBenchABScoringFailed(arm string, resultPath string, err error) error {
	return &ErrBenchABScoringFailed{Arm: arm, ResultPath: resultPath, Err: err}
}

func (e *ErrBenchABScoringFailed) Error() string {
	return fmt.Sprintf("scoring the %s arm failed: %v; result: %s", e.Arm, e.Err, e.ResultPath)
}

func (e *ErrBenchABScoringFailed) Unwrap() error     { return e.Err }
func (e *ErrBenchABScoringFailed) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrBenchABScoringFailed) ErrorCode() string { return "ab_scoring_failed" }

// ErrBenchABCancelled means the A/B run was cancelled before every arm finished.
// RunID and ResultPath are empty when the cancel came before the run had an id (during the binary checks).
type ErrBenchABCancelled struct {
	RunID      string
	ResultPath string
}

// NewErrBenchABCancelled creates an ErrBenchABCancelled.
func NewErrBenchABCancelled(runID string, resultPath string) error {
	return &ErrBenchABCancelled{RunID: runID, ResultPath: resultPath}
}

func (e *ErrBenchABCancelled) Error() string {
	if e.RunID == "" {
		return "A/B run was cancelled before any task ran"
	}
	return fmt.Sprintf("A/B run %s was cancelled; result: %s", e.RunID, e.ResultPath)
}

func (e *ErrBenchABCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrBenchABCancelled) ErrorCode() string { return "ab_cancelled" }

// ErrSavingABResult wraps a lower-level failure while writing ab_result.json.
type ErrSavingABResult struct {
	Err error
}

// NewErrSavingABResult creates an ErrSavingABResult.
func NewErrSavingABResult(err error) error {
	return &ErrSavingABResult{Err: err}
}

func (e *ErrSavingABResult) Error() string {
	return fmt.Sprintf("could not save the A/B result: %v", e.Err)
}

func (e *ErrSavingABResult) Unwrap() error     { return e.Err }
func (e *ErrSavingABResult) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingABResult) ErrorCode() string { return "ab_result_save_failed" }

// ErrPreparingABRun wraps a failure while preparing an A/B run (for example making its run id).
type ErrPreparingABRun struct {
	Err error
}

// NewErrPreparingABRun creates an ErrPreparingABRun.
func NewErrPreparingABRun(err error) error {
	return &ErrPreparingABRun{Err: err}
}

func (e *ErrPreparingABRun) Error() string {
	return fmt.Sprintf("could not prepare the A/B run: %v", e.Err)
}

func (e *ErrPreparingABRun) Unwrap() error     { return e.Err }
func (e *ErrPreparingABRun) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPreparingABRun) ErrorCode() string { return "ab_prepare_failed" }

// abCountWithNoun writes "1 metric" or "2 metrics".
func abCountWithNoun(count int, singular string, plural string) string {
	if count == 1 {
		return fmt.Sprintf("1 %s", singular)
	}
	return fmt.Sprintf("%d %s", count, plural)
}
