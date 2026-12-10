package monitorerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrNothingDeployed means `forge monitor` ran while no workflow is deployed, or the deployment is not
// canary or live. Status is the deployment's status, or "" when there is no deployment at all.
type ErrNothingDeployed struct {
	Status string
}

// NewErrNothingDeployed creates an ErrNothingDeployed.
func NewErrNothingDeployed(status string) error {
	return &ErrNothingDeployed{Status: status}
}

func (e *ErrNothingDeployed) Error() string {
	if e.Status == "" {
		return "nothing is deployed (run forge deploy first)"
	}
	return fmt.Sprintf("the deployment is %s; nothing to monitor", e.Status)
}

func (e *ErrNothingDeployed) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNothingDeployed) ErrorCode() string { return "nothing_deployed" }

// ErrMonitorInputMissing means a file the monitors need (the intent) does not exist.
type ErrMonitorInputMissing struct {
	Artifact string
}

// NewErrMonitorInputMissing creates an ErrMonitorInputMissing.
func NewErrMonitorInputMissing(artifact string) error {
	return &ErrMonitorInputMissing{Artifact: artifact}
}

func (e *ErrMonitorInputMissing) Error() string {
	return fmt.Sprintf("no %s found; monitors need the intent budget and criteria", e.Artifact)
}

func (e *ErrMonitorInputMissing) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrMonitorInputMissing) ErrorCode() string { return "monitor_input_missing" }

// ErrLoadingMonitorInput wraps a failure while reading a file the monitors need.
type ErrLoadingMonitorInput struct {
	Artifact string
	Err      error
}

// NewErrLoadingMonitorInput creates an ErrLoadingMonitorInput.
func NewErrLoadingMonitorInput(artifact string, err error) error {
	return &ErrLoadingMonitorInput{Artifact: artifact, Err: err}
}

func (e *ErrLoadingMonitorInput) Error() string {
	return fmt.Sprintf("could not load %s for the monitors: %v", e.Artifact, e.Err)
}

func (e *ErrLoadingMonitorInput) Unwrap() error     { return e.Err }
func (e *ErrLoadingMonitorInput) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingMonitorInput) ErrorCode() string { return "monitor_input_load_failed" }

// ErrSavingRegressionFixture wraps a failure while writing regressions/<run-id>.json.
type ErrSavingRegressionFixture struct {
	RunID string
	Err   error
}

// NewErrSavingRegressionFixture creates an ErrSavingRegressionFixture.
func NewErrSavingRegressionFixture(runID string, err error) error {
	return &ErrSavingRegressionFixture{RunID: runID, Err: err}
}

func (e *ErrSavingRegressionFixture) Error() string {
	return fmt.Sprintf("could not save the regression fixture for %s: %v", e.RunID, e.Err)
}

func (e *ErrSavingRegressionFixture) Unwrap() error     { return e.Err }
func (e *ErrSavingRegressionFixture) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingRegressionFixture) ErrorCode() string { return "regression_fixture_save_failed" }

// ErrRegressionFixtureCorrupt means regressions/<run-id>.json is not valid JSON or has an unknown schema version.
type ErrRegressionFixtureCorrupt struct {
	RunID  string
	Reason string
}

// NewErrRegressionFixtureCorrupt creates an ErrRegressionFixtureCorrupt.
func NewErrRegressionFixtureCorrupt(runID string, reason string) error {
	return &ErrRegressionFixtureCorrupt{RunID: runID, Reason: reason}
}

func (e *ErrRegressionFixtureCorrupt) Error() string {
	return fmt.Sprintf("regressions/%s.json is corrupt: %s", e.RunID, e.Reason)
}

func (e *ErrRegressionFixtureCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrRegressionFixtureCorrupt) ErrorCode() string { return "regression_fixture_corrupt" }

// ErrSavingAlert wraps a failure while appending to alerts.jsonl.
type ErrSavingAlert struct {
	Err error
}

// NewErrSavingAlert creates an ErrSavingAlert.
func NewErrSavingAlert(err error) error {
	return &ErrSavingAlert{Err: err}
}

func (e *ErrSavingAlert) Error() string {
	return fmt.Sprintf("could not write alerts.jsonl: %v", e.Err)
}

func (e *ErrSavingAlert) Unwrap() error     { return e.Err }
func (e *ErrSavingAlert) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingAlert) ErrorCode() string { return "alert_save_failed" }

// ErrAlertLogCorrupt means one line of alerts.jsonl is blank, not JSON, or has an unknown schema version.
type ErrAlertLogCorrupt struct {
	Line   int // counted from 1
	Reason string
}

// NewErrAlertLogCorrupt creates an ErrAlertLogCorrupt.
func NewErrAlertLogCorrupt(line int, reason string) error {
	return &ErrAlertLogCorrupt{Line: line, Reason: reason}
}

func (e *ErrAlertLogCorrupt) Error() string {
	return fmt.Sprintf("alerts.jsonl line %d is corrupt: %s", e.Line, e.Reason)
}

func (e *ErrAlertLogCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrAlertLogCorrupt) ErrorCode() string { return "alert_log_corrupt" }

// ErrMonitorTripped means at least one monitor check tripped. Checks are the tripped check names, in check order.
type ErrMonitorTripped struct {
	Checks []string
}

// NewErrMonitorTripped creates an ErrMonitorTripped.
func NewErrMonitorTripped(checks []string) error {
	return &ErrMonitorTripped{Checks: checks}
}

func (e *ErrMonitorTripped) Error() string {
	return "monitor tripped: " + strings.Join(e.Checks, ", ")
}

func (e *ErrMonitorTripped) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrMonitorTripped) ErrorCode() string { return "monitor_tripped" }

// ErrMonitorCancelled means the context was cancelled during a monitor check.
type ErrMonitorCancelled struct {
	Err error
}

// NewErrMonitorCancelled creates an ErrMonitorCancelled.
func NewErrMonitorCancelled(err error) error {
	return &ErrMonitorCancelled{Err: err}
}

func (e *ErrMonitorCancelled) Error() string {
	return fmt.Sprintf("monitor check cancelled: %v", e.Err)
}

func (e *ErrMonitorCancelled) Unwrap() error     { return e.Err }
func (e *ErrMonitorCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrMonitorCancelled) ErrorCode() string { return "monitor_cancelled" }

// ErrMonitorMisconfigured means the monitor service was built with a missing dependency or a threshold out of range.
type ErrMonitorMisconfigured struct {
	Setting string // the Go field name, for example "Clock" or "WindowRuns"
}

// NewErrMonitorMisconfigured creates an ErrMonitorMisconfigured.
func NewErrMonitorMisconfigured(setting string) error {
	return &ErrMonitorMisconfigured{Setting: setting}
}

func (e *ErrMonitorMisconfigured) Error() string {
	return fmt.Sprintf("monitors are not set up: %s is missing or out of range", e.Setting)
}

func (e *ErrMonitorMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrMonitorMisconfigured) ErrorCode() string { return "monitor_misconfigured" }
