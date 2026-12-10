package monitormodels

import "time"

// CurrentNotificationSchemaVersion is the notifications.jsonl line format.
const CurrentNotificationSchemaVersion = 1

// Failure policy events Forge understands (00-prd.md:196).
const (
	NotificationEventAuthError           = "auth_error"
	NotificationEventConsecutiveFailures = "3_consecutive_failures"
)

// NotificationDeliveryLocalFile says the notification was only recorded on this machine.
const NotificationDeliveryLocalFile = "local_file"

// Notification is one line of notifications.jsonl.
type Notification struct {
	SchemaVersion int       `json:"schema_version"`
	Key           string    `json:"key"`      // "auth_error:<run-id>", "auth_error:<yyyy-mm-dd>" or "3_consecutive_failures:<run-id>"
	Event         string    `json:"event"`    // one of the NotificationEvent constants
	Channel       string    `json:"channel"`  // failure_policy.notify, plain text, never sent to
	Delivery      string    `json:"delivery"` // always "local_file"
	RunID         string    `json:"run_id,omitempty"`
	SpecHash      string    `json:"spec_hash,omitempty"`
	At            time.Time `json:"at"`
	Message       string    `json:"message"`
}
