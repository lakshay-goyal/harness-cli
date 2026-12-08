// Package adapters holds Forge's interfaces to things outside the process and their implementations.
// Adapters speak only Forge types, return raw or classification errors, and never log.
package adapters

import (
	"context"
	"encoding/json"
	"time"
)

// The reasons a run can stop. A sidecar core maps the agent SDK's result subtypes onto them:
// success → completed, error_max_turns → max_turns, error_max_budget_usd → budget,
// an abort → aborted, any other error subtype → error.
const (
	StopReasonCompleted = "completed"
	StopReasonMaxTurns  = "max_turns"
	StopReasonBudget    = "budget"
	StopReasonAborted   = "aborted"
	StopReasonError     = "error"
)

// StopReasons lists every valid stop reason (used by checks).
// It is a shared helper, not part of the spec's adapter contract; callers should not depend on it.
var StopReasons = []string{StopReasonCompleted, StopReasonMaxTurns, StopReasonBudget, StopReasonAborted, StopReasonError}

// CoreAdapter runs one agent call on whichever agent core is configured.
type CoreAdapter interface {
	// Run runs one agent call and sends every event of the run to sink.
	Run(ctx context.Context, request AgentRunRequest, sink EventSink) (AgentRunResult, error)
	// Fork starts a new session from an existing one and returns the new session id.
	Fork(ctx context.Context, sessionID string) (string, error)
}

// AgentRunRequest is everything a core needs to run one agent call.
type AgentRunRequest struct {
	RunID            string          `json:"run_id"`
	ProfileName      string          `json:"profile_name"`
	SystemPrompt     string          `json:"system_prompt"`
	Prompt           string          `json:"prompt"`
	Model            string          `json:"model"`
	AllowedTools     []string        `json:"allowed_tools"`
	WriteAllowlist   []string        `json:"write_allowlist"`
	MaxTurns         int             `json:"max_turns"`
	TokenBudget      int             `json:"token_budget"`
	OutputSchemaJSON json.RawMessage `json:"output_schema,omitempty"`
	ResumeSessionID  string          `json:"resume_session_id,omitempty"`
	WorkingDirectory string          `json:"working_directory"`
}

// AgentRunResult is what a finished agent call returns.
type AgentRunResult struct {
	SessionID            string          `json:"session_id"`
	FinalText            string          `json:"final_text"`
	StructuredOutputJSON json.RawMessage `json:"structured_output,omitempty"`
	Usage                Usage           `json:"usage"`
	StopReason           string          `json:"stop_reason"`
	NumTurns             int             `json:"num_turns"`
}

// Usage is the token count and estimated cost of one run (an estimate, not billing data).
type Usage struct {
	Model            string  `json:"model"`
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CacheReadTokens  int     `json:"cache_read_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	CostUSD          float64 `json:"cost_usd"`
}

// SessionRecord is what Forge keeps about one agent session in sessions/<session-id>.json.
// Builders may read it; judges never do.
type SessionRecord struct {
	SchemaVersion        int       `json:"schema_version"`
	SessionID            string    `json:"session_id"`
	RunID                string    `json:"run_id"` // the latest run that used the session
	ProfileName          string    `json:"profile_name"`
	ResumedFromSessionID string    `json:"resumed_from_session_id,omitempty"`
	StopReason           string    `json:"stop_reason"`
	RunCount             int       `json:"run_count"`
	LastReportedCostUSD  float64   `json:"last_reported_cost_usd"`
	Usage                Usage     `json:"usage"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// CurrentSessionRecordSchemaVersion is the version of sessions/<id>.json.
const CurrentSessionRecordSchemaVersion = 1
