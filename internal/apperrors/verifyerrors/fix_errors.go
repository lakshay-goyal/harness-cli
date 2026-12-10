package verifyerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// Stop reasons whose ErrFixBudgetExhausted message differs from the "tries spent" sentence.
// They match models.BlockedStopNotFixable and models.BlockedStopRepeatedFix (apperrors does not import models).
const (
	fixStopNotFixable  = "not_fixable"
	fixStopRepeatedFix = "repeated_fix"
)

// ErrFixBudgetExhausted means the fix loop stopped without a pass and saved a blocked report for a human.
type ErrFixBudgetExhausted struct {
	ReportPath string
	StopReason string
	NodeID     string
	Layer      string
	Assertion  string
	Attempts   int
}

// NewErrFixBudgetExhausted creates an ErrFixBudgetExhausted.
func NewErrFixBudgetExhausted(reportPath string, stopReason string, nodeID string, layer string, assertion string, attempts int) error {
	return &ErrFixBudgetExhausted{
		ReportPath: reportPath,
		StopReason: stopReason,
		NodeID:     nodeID,
		Layer:      layer,
		Assertion:  assertion,
		Attempts:   attempts,
	}
}

func (e *ErrFixBudgetExhausted) Error() string {
	if e.StopReason == fixStopNotFixable {
		return fmt.Sprintf("verification is blocked: %s failed and the builder cannot fix it (report: %s)", e.Layer, e.ReportPath)
	}
	if e.StopReason == fixStopRepeatedFix {
		return fmt.Sprintf("verification is blocked: the builder repeated an earlier fix for node %q (report: %s)", e.NodeID, e.ReportPath)
	}
	return fmt.Sprintf("verification is blocked after %d fix tries: node %q still fails %s %s (report: %s)",
		e.Attempts, e.NodeID, e.Layer, e.Assertion, e.ReportPath)
}

func (e *ErrFixBudgetExhausted) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrFixBudgetExhausted) ErrorCode() string { return "fix_budget_exhausted" }

// ErrFixBuilderUnavailable means the builder could not run for a node, even after the infrastructure retries.
type ErrFixBuilderUnavailable struct {
	NodeID string
	Err    error
}

// NewErrFixBuilderUnavailable creates an ErrFixBuilderUnavailable.
func NewErrFixBuilderUnavailable(nodeID string, err error) error {
	return &ErrFixBuilderUnavailable{NodeID: nodeID, Err: err}
}

func (e *ErrFixBuilderUnavailable) Error() string {
	return fmt.Sprintf("the builder could not run for node %q: %v", e.NodeID, e.Err)
}

func (e *ErrFixBuilderUnavailable) Unwrap() error     { return e.Err }
func (e *ErrFixBuilderUnavailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrFixBuilderUnavailable) ErrorCode() string { return "fix_builder_unavailable" }

// ErrSavingBlockedReport wraps a failure while saving reports/blocked-<UTC>.json.
type ErrSavingBlockedReport struct {
	Err error
}

// NewErrSavingBlockedReport creates an ErrSavingBlockedReport.
func NewErrSavingBlockedReport(err error) error {
	return &ErrSavingBlockedReport{Err: err}
}

func (e *ErrSavingBlockedReport) Error() string {
	return fmt.Sprintf("could not save the blocked report: %v", e.Err)
}

func (e *ErrSavingBlockedReport) Unwrap() error     { return e.Err }
func (e *ErrSavingBlockedReport) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingBlockedReport) ErrorCode() string { return "blocked_report_save_failed" }

// ErrFixMisconfigured means the fix loop service was built without a dependency or with a bad setting.
type ErrFixMisconfigured struct {
	Dependency string
}

// NewErrFixMisconfigured creates an ErrFixMisconfigured.
func NewErrFixMisconfigured(dependency string) error {
	return &ErrFixMisconfigured{Dependency: dependency}
}

func (e *ErrFixMisconfigured) Error() string {
	return fmt.Sprintf("the fix loop is not wired: %s is missing", e.Dependency)
}

func (e *ErrFixMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrFixMisconfigured) ErrorCode() string { return "fix_misconfigured" }
