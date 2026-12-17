package verifymodels

import (
	"encoding/json"
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// CurrentSimulationSchemaVersion is the version of every simulation file Forge reads or writes.
const CurrentSimulationSchemaVersion = 1

// Simulation file locations, relative to the .forge FileStore.
const (
	SimulationDirectory          = "sim"
	SimulationLatestFile         = "sim/latest.json"
	SimulationFaultPlanFolder    = "sim/fault-plans"
	SimulationResultFileName     = "result.json"
	SimulationSummaryFileName    = "summary.json"
	SimulationLedgerFileName     = "ledger.jsonl"
	SimulationTranscriptFileName = "transcript.jsonl"
	CompiledEntryFile            = "src/main.ts" // relative to the project root FileStore
)

// Harness summary statuses (S35 §4.6) and fire outcomes (S35 §4.5).
const (
	SimulationStatusCompleted = "completed"
	SimulationStatusFailed    = "failed" // no fire worked, or one failed for a reason of its own
	SimulationStatusAborted   = "aborted"
	FireStatusSucceeded       = "succeeded"
	FireStatusFailed          = "failed"
	TranscriptFireFinished    = "fire_finished"
)

// The effect classes of ledger entries (EffectWrite, EffectExternalWrite) are the ones in tool_call.go.

// Fault kinds of an S35 fault plan.
const (
	FaultKindTooManyRequests = "429"
	FaultKindTimeout         = "timeout"
	FaultKindKill            = "kill"
)

// Assertion sources and built-in assertion ids.
const (
	AssertionSourceBuiltIn      = "builtin"
	AssertionSourceCriterion    = "criterion"
	AssertionSourceConstraint   = "constraint"
	AssertionSourceNodeVerify   = "node_verify"
	AssertionRunsSucceed        = "runs_succeed"
	AssertionNoDuplicateEffects = "no_duplicate_effects"
	AssertionNoLostItems        = "no_lost_items"
	AssertionFailuresNotified   = "failures_notified"
)

// LedgerEntry is one line of sim/<run-id>/ledger.jsonl (S27 §4).
type LedgerEntry struct {
	SchemaVersion  int             `json:"schema_version"`
	At             time.Time       `json:"at"`
	RunID          string          `json:"run_id"` // the fire run id
	NodeID         string          `json:"node_id"`
	Connector      string          `json:"connector"`
	Operation      string          `json:"operation"`
	Effects        string          `json:"effects"`
	Payload        json.RawMessage `json:"payload"`
	IdempotencyKey string          `json:"idempotency_key"`
}

// TranscriptEvent is one line of sim/<run-id>/transcript.jsonl (S35 §4.5). Data stays raw; S44 reads fire_finished only.
type TranscriptEvent struct {
	SchemaVersion int             `json:"schema_version"`
	Seq           int             `json:"seq"`
	At            time.Time       `json:"at"`
	Type          string          `json:"type"`
	Data          json.RawMessage `json:"data"`
}

// FireFinishedData is the data of a fire_finished transcript event.
type FireFinishedData struct {
	Fire      int    `json:"fire"`
	FireRunID string `json:"fire_run_id"`
	Attempt   int    `json:"attempt"`
	Status    string `json:"status"`
}

// SimulationSummary is sim/<run-id>/summary.json (S35 §4.6). Unknown fields are ignored.
type SimulationSummary struct {
	SchemaVersion   int                   `json:"schema_version"`
	RunID           string                `json:"run_id"`
	Workflow        string                `json:"workflow"`
	WorkflowVersion string                `json:"workflow_version"`
	Status          string                `json:"status"`
	Window          string                `json:"window"`
	Start           time.Time             `json:"start"`
	End             time.Time             `json:"end"`
	TimeZone        string                `json:"time_zone"`
	Seed            int64                 `json:"seed"`
	Fires           SimulationFireCounts  `json:"fires"`
	Restarts        int                   `json:"restarts"`
	FaultsInjected  map[string]int        `json:"faults_injected"`
	Ledger          SimulationLedgerStats `json:"ledger"`
	Failures        []SimulationFailure   `json:"failures"`
	Error           string                `json:"error"`
}

// SimulationFireCounts is how many fires the harness planned, and how many succeeded or failed. WaitingApproval is
// the part of Failed whose approval nobody answered.
type SimulationFireCounts struct {
	Planned         int `json:"planned"`
	Succeeded       int `json:"succeeded"`
	Failed          int `json:"failed"`
	WaitingApproval int `json:"waiting_approval,omitempty"`
}

// SimulationLedgerStats is what the harness itself counted in the ledger.
type SimulationLedgerStats struct {
	Entries           int      `json:"entries"`
	EntriesWithoutKey int      `json:"entries_without_key"`
	DuplicateKeys     []string `json:"duplicate_keys"`
}

// SimulationFailure is one failed fire of a simulation. A project generated before FaultInjected and Fault existed
// leaves them out, so its failures count as failures without a fault.
type SimulationFailure struct {
	Fire          int       `json:"fire"`
	FireRunID     string    `json:"fire_run_id"`
	ScheduledAt   time.Time `json:"scheduled_at"`
	Reason        string    `json:"reason"` // workflow_failed retry_exhausted unresolved uncaught_error restart_limit
	Message       string    `json:"message"`
	NodeID        string    `json:"node_id,omitempty"`    // the failed step, when the workflow reported it
	ErrorCode     string    `json:"error_code,omitempty"` // the step's own error code, when it has one
	FaultInjected bool      `json:"fault_injected,omitempty"`
	// Fault is the injected fault that caused the failure; nil when the failure has a reason of its own.
	Fault *SimulationFailureFault `json:"fault,omitempty"`
}

// SimulationFailureFault is the injected fault behind a failure: the step it hit, what it was, and its error's text.
type SimulationFailureFault struct {
	NodeID    string `json:"node_id,omitempty"`
	Kind      string `json:"kind"`
	Connector string `json:"connector"`
	Operation string `json:"operation"`
	Message   string `json:"message"`
	// Replay and IdempotencyKey are set only when a kill or a timeout hit a write whose replay is unsafe (D41, D57).
	Replay         string `json:"replay,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// SimulationOutputs is everything the harness wrote for one run.
type SimulationOutputs struct {
	Summary    SimulationSummary
	Ledger     []LedgerEntry
	Transcript []TranscriptEvent
}

// FaultPlan is the file passed to the harness with --faults (S35 §4.4). Forge never writes approvals.
type FaultPlan struct {
	SchemaVersion int         `json:"schema_version"`
	Seed          int64       `json:"seed"`
	Faults        []FaultRule `json:"faults"`
}

// FaultRule is one fault the harness injects.
type FaultRule struct {
	Kind              string  `json:"kind"`
	Probability       float64 `json:"probability,omitempty"`
	FromFire          int     `json:"from_fire,omitempty"` // the rule hits no fire before this one
	Fire              int     `json:"fire,omitempty"`
	Call              int     `json:"call,omitempty"`
	SkipUnsafeWrites  bool    `json:"skip_unsafe_writes,omitempty"` // a kill takes the next call that is no write with replay "unsafe"
	Connector         string  `json:"connector,omitempty"`
	Operation         string  `json:"operation,omitempty"`
	RetryAfterSeconds int     `json:"retry_after_seconds,omitempty"`
	TimeoutSeconds    int     `json:"timeout_seconds,omitempty"`
}

// LedgerAssertionResult is the outcome of one ledger assertion.
type LedgerAssertionResult struct {
	ID       string                   `json:"id"`     // no_duplicate_effects, SC2, constraint_1, node_publish_1
	Source   string                   `json:"source"` // builtin criterion constraint node_verify
	Text     string                   `json:"text"`
	NodeID   string                   `json:"node_id,omitempty"`
	Status   sharedmodels.CheckStatus `json:"status"`
	Observed string                   `json:"observed,omitempty"`
	Message  string                   `json:"message,omitempty"`
}

// TimelineEntry is one "On Tue 01 Dec 13:00 it would …" line, already in the workflow's zone.
type TimelineEntry struct {
	At             time.Time `json:"at"`
	LocalTime      string    `json:"local_time"` // "Tue 01 Dec 13:00"
	NodeID         string    `json:"node_id"`
	Connector      string    `json:"connector"`
	Operation      string    `json:"operation"`
	Effects        string    `json:"effects"`
	PayloadPreview string    `json:"payload_preview"`
}

// SimulationRun is sim/<run-id>/result.json: what Forge concluded about one harness run.
type SimulationRun struct {
	SchemaVersion   int                         `json:"schema_version"`
	RunID           string                      `json:"run_id"`
	Target          *sharedmodels.ProductTarget `json:"target,omitempty"` // copied from the signed intent
	Window          string                      `json:"window"`
	Start           time.Time                   `json:"start"`
	End             time.Time                   `json:"end"`
	TimeZone        string                      `json:"time_zone"`
	Seed            int64                       `json:"seed"`
	Faults          bool                        `json:"faults"`
	FaultPlanPath   string                      `json:"fault_plan_path,omitempty"`
	UntriedFaults   []string                    `json:"untried_faults,omitempty"` // fault kinds not tried because the window has one fire
	HarnessExitCode int                         `json:"harness_exit_code"`
	Layer           LayerResult                 `json:"layer"`
	Assertions      []LedgerAssertionResult     `json:"assertions"`
	Timeline        []TimelineEntry             `json:"timeline"`
	CreatedAt       time.Time                   `json:"created_at"`
	// TestedFolder and TestStatus say which product was simulated: "tested" or "converted, not tested".
	TestedFolder string `json:"tested_folder,omitempty"`
	TestStatus   string `json:"test_status,omitempty"`
	// Proof is the S06 proof sheet of this run, when proof runs were configured.
	Proof *ProofSheet `json:"proof,omitempty"`
}

// LatestSimulation is sim/latest.json: a pointer to the newest SimulationRun.
type LatestSimulation struct {
	SchemaVersion int       `json:"schema_version"`
	RunID         string    `json:"run_id"`
	CreatedAt     time.Time `json:"created_at"`
}

// Recorded node inputs of a simulation (S79 §4.2). They live in the judge-only folder, so the builder never
// sees the inputs of held-out cases (S79 D18).
const (
	SimulationNodeInputsFolder    = "judge/sim-inputs" // judge/sim-inputs/<run-id>/<fire-run-id>/ in the .forge store
	SimulationNodeInputsFileName  = "inputs.jsonl"
	NodeInputStatusRecorded       = "recorded"
	NodeInputStatusTruncated      = "truncated"
	NodeInputStatusUnserializable = "unserializable"
)

// NodeInputRecord is one line of judge/sim-inputs/<run-id>/<fire-run-id>/inputs.jsonl, written by the TS runtime in simulate mode.
type NodeInputRecord struct {
	SchemaVersion int             `json:"schema_version"`
	RunID         string          `json:"run_id"` // the fire run id
	NodeID        string          `json:"node_id"`
	StartedAt     time.Time       `json:"started_at"`
	InputsHash    string          `json:"inputs_hash"`
	InputsStatus  string          `json:"inputs_status"`
	Inputs        json.RawMessage `json:"inputs,omitempty"`
	InputsBytes   int             `json:"inputs_bytes,omitempty"`
}
