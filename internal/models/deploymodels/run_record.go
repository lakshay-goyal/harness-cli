package deploymodels

import (
	"encoding/json"
	"time"
)

// CurrentRunIndexSchemaVersion is the version of one deploy/runs.jsonl line this Forge reads and writes.
const CurrentRunIndexSchemaVersion = 1

// Run statuses and the things that start a run (S51).
const (
	RunStatusRunning         = "running"
	RunStatusSucceeded       = "succeeded"
	RunStatusFailed          = "failed"
	RunStatusWaitingApproval = "waiting_approval"
	RunStatusSkipped         = "skipped"
	RunStatusRefused         = "refused"

	RunTriggerSchedule = "schedule" // the OS scheduler fired
	RunTriggerManual   = "manual"   // the user ran `forge runs start`
	RunTriggerResume   = "resume"   // an approval was decided and the run goes on
)

// RunIndexEntry is one line of deploy/runs.jsonl. The latest line of a run id is its current state.
type RunIndexEntry struct {
	SchemaVersion int        `json:"schema_version"`
	RunID         string     `json:"run_id"`
	Status        string     `json:"status"`
	Trigger       string     `json:"trigger"`
	Canary        bool       `json:"canary"`
	ExitCode      *int       `json:"exit_code,omitempty"`
	FailedNode    string     `json:"failed_node,omitempty"`
	ErrorCode     string     `json:"error_code,omitempty"`
	Reason        string     `json:"reason,omitempty"`
	AutoApproved  int        `json:"auto_approved,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	RecordedAt    time.Time  `json:"recorded_at"`
}

// RuntimeRunRecord mirrors S27's runs/<id>/run.json (read only).
type RuntimeRunRecord struct {
	SchemaVersion int    `json:"schema_version"`
	RunID         string `json:"run_id"`
	Version       string `json:"version"`
	SpecHash      string `json:"spec_hash"`
	Mode          string `json:"mode"`
	Status        string `json:"status"`
	StartedAt     string `json:"started_at"`
	FinishedAt    string `json:"finished_at,omitempty"`
}

// ModelCall is what one node used of one model. The runtime adds up every call of the node to that model.
type ModelCall struct {
	Model        string `json:"model"` // the id the product asked OpenRouter for
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

// TraceSpan mirrors one S27 trace.jsonl line (read only).
type TraceSpan struct {
	SchemaVersion int             `json:"schema_version"`
	RunID         string          `json:"run_id"`
	NodeID        string          `json:"node_id"`
	StartedAt     string          `json:"started_at"`
	LatencyMS     int64           `json:"latency_ms"`
	Output        json.RawMessage `json:"output"`
	CostUSD       float64         `json:"cost_usd"`
	CostSource    string          `json:"cost_source,omitempty"` // blank when the node called no model, and in old spans
	Tokens        int             `json:"tokens,omitempty"`      // what the node's model calls used
	ModelCalls    []ModelCall     `json:"model_calls,omitempty"` // the same tokens per model; absent in old spans
	Version       string          `json:"version"`
	Status        string          `json:"status"`
	ErrorCode     string          `json:"error_code,omitempty"`
}

// RunOutcome is what one start or resume of a run did.
type RunOutcome struct {
	RunID, Status, Trigger, FailedNode, ErrorCode, Reason string
	Canary                                                bool
	AutoApproved                                          int
	DeploymentStatus                                      string // after the run: canary | live
	GoodCanaryRuns, CanaryRunsRequired                    int
	Warning                                               string // what did not work although the run could start
}

// RunLog is everything `forge logs` shows about one run.
type RunLog struct {
	RunID   string
	Entries []RunIndexEntry
	Record  *RuntimeRunRecord
	Spans   []TraceSpan
	Output  string
}
