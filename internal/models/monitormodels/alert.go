package monitormodels

import "time"

// CurrentAlertSchemaVersion is the alerts.jsonl line format.
const CurrentAlertSchemaVersion = 1

// AlertCheckRunFailure is the check name of an alert for one failed production run.
const AlertCheckRunFailure = "run_failure"

// Alert is one line of alerts.jsonl (06-contracts.md §2; read by S63).
type Alert struct {
	SchemaVersion int       `json:"schema_version"`
	Key           string    `json:"key"`   // "<check>:<yyyy-mm-dd>" or "run_failure:<run-id>"
	Check         string    `json:"check"` // a MonitorCheck name or run_failure
	At            time.Time `json:"at"`
	SpecHash      string    `json:"spec_hash"`
	RunID         string    `json:"run_id,omitempty"`
	FixturePath   string    `json:"fixture_path,omitempty"`
	Value         string    `json:"value,omitempty"`
	Threshold     string    `json:"threshold,omitempty"`
	Message       string    `json:"message"`
}
