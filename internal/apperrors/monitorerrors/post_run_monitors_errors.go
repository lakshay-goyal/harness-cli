package monitorerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrPostRunMonitorsMisconfigured means a post-run monitors service was built without one of its dependencies.
type ErrPostRunMonitorsMisconfigured struct {
	Setting string
}

// NewErrPostRunMonitorsMisconfigured creates an ErrPostRunMonitorsMisconfigured.
func NewErrPostRunMonitorsMisconfigured(setting string) error {
	return &ErrPostRunMonitorsMisconfigured{Setting: setting}
}

func (e *ErrPostRunMonitorsMisconfigured) Error() string {
	return fmt.Sprintf("post-run monitors are not set up: %s is missing", e.Setting)
}

func (e *ErrPostRunMonitorsMisconfigured) ExitCode() int { return sharederrors.ExitCodeInternalError }
func (e *ErrPostRunMonitorsMisconfigured) ErrorCode() string {
	return "post_run_monitors_misconfigured"
}

// ErrLoadingFailureNotificationInput wraps a failure while reading a file the failure policy needs.
type ErrLoadingFailureNotificationInput struct {
	Artifact string
	Err      error
}

// NewErrLoadingFailureNotificationInput creates an ErrLoadingFailureNotificationInput.
func NewErrLoadingFailureNotificationInput(artifact string, err error) error {
	return &ErrLoadingFailureNotificationInput{Artifact: artifact, Err: err}
}

func (e *ErrLoadingFailureNotificationInput) Error() string {
	return fmt.Sprintf("could not load %s for the failure policy: %v", e.Artifact, e.Err)
}

func (e *ErrLoadingFailureNotificationInput) Unwrap() error { return e.Err }
func (e *ErrLoadingFailureNotificationInput) ExitCode() int {
	return sharederrors.ExitCodeInternalError
}
func (e *ErrLoadingFailureNotificationInput) ErrorCode() string {
	return "failure_notification_input_load_failed"
}

// ErrSavingNotification wraps a failure while appending to notifications.jsonl.
type ErrSavingNotification struct {
	Err error
}

// NewErrSavingNotification creates an ErrSavingNotification.
func NewErrSavingNotification(err error) error {
	return &ErrSavingNotification{Err: err}
}

func (e *ErrSavingNotification) Error() string {
	return fmt.Sprintf("could not write notifications.jsonl: %v", e.Err)
}

func (e *ErrSavingNotification) Unwrap() error     { return e.Err }
func (e *ErrSavingNotification) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingNotification) ErrorCode() string { return "notification_save_failed" }

// ErrNotificationLogCorrupt means a line of notifications.jsonl is not a valid notification. Line is 1-based.
type ErrNotificationLogCorrupt struct {
	Line   int
	Reason string
}

// NewErrNotificationLogCorrupt creates an ErrNotificationLogCorrupt.
func NewErrNotificationLogCorrupt(line int, reason string) error {
	return &ErrNotificationLogCorrupt{Line: line, Reason: reason}
}

func (e *ErrNotificationLogCorrupt) Error() string {
	return fmt.Sprintf("notifications.jsonl line %d is corrupt: %s", e.Line, e.Reason)
}

func (e *ErrNotificationLogCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrNotificationLogCorrupt) ErrorCode() string { return "notification_log_corrupt" }

// ErrNotificationSeenCorrupt means notifications_seen.json cannot be trusted.
type ErrNotificationSeenCorrupt struct {
	Reason string
}

// NewErrNotificationSeenCorrupt creates an ErrNotificationSeenCorrupt.
func NewErrNotificationSeenCorrupt(reason string) error {
	return &ErrNotificationSeenCorrupt{Reason: reason}
}

func (e *ErrNotificationSeenCorrupt) Error() string {
	return fmt.Sprintf("notifications_seen.json is corrupt: %s", e.Reason)
}

func (e *ErrNotificationSeenCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrNotificationSeenCorrupt) ErrorCode() string { return "notification_seen_corrupt" }

// ErrSavingNotificationSeen wraps a failure while writing notifications_seen.json.
type ErrSavingNotificationSeen struct {
	Err error
}

// NewErrSavingNotificationSeen creates an ErrSavingNotificationSeen.
func NewErrSavingNotificationSeen(err error) error {
	return &ErrSavingNotificationSeen{Err: err}
}

func (e *ErrSavingNotificationSeen) Error() string {
	return fmt.Sprintf("could not write notifications_seen.json: %v", e.Err)
}

func (e *ErrSavingNotificationSeen) Unwrap() error     { return e.Err }
func (e *ErrSavingNotificationSeen) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingNotificationSeen) ErrorCode() string { return "notification_seen_save_failed" }

// ErrUnsupportedIntentVersion means intent.yaml has a schema_version this forge cannot read.
type ErrUnsupportedIntentVersion struct {
	Found     int
	Supported int
}

// NewErrUnsupportedIntentVersion creates an ErrUnsupportedIntentVersion.
func NewErrUnsupportedIntentVersion(found int, supported int) error {
	return &ErrUnsupportedIntentVersion{Found: found, Supported: supported}
}

func (e *ErrUnsupportedIntentVersion) Error() string {
	return fmt.Sprintf("intent.yaml has schema_version %d; this forge reads version %d", e.Found, e.Supported)
}

func (e *ErrUnsupportedIntentVersion) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedIntentVersion) ErrorCode() string { return "intent_version_unsupported" }
