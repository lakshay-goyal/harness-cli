package types

import (
	"context"
	"encoding/json"
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// ToolCallDecider answers one agent tool call. S08's ToolGateService satisfies it.
type ToolCallDecider interface {
	DecideToolCall(request sharedmodels.ToolCallRequest) sharedmodels.ToolCallDecision
}

// SidecarStarter starts one sidecar process whose notifications and requests go to handlers.
type SidecarStarter interface {
	// Language returns sidecar.LanguageTypeScript or sidecar.LanguagePython.
	Language() string
	// StartSidecar starts the process, says hello, and returns the running client.
	StartSidecar(ctx context.Context, handlers Handlers) (Client, error)
}

// CoreAdapter runs one agent call on whichever agent core is configured.
type CoreAdapter interface {
	// Run runs one agent call and sends every event of the run to sink.
	Run(ctx context.Context, request AgentRunRequest, sink EventSink) (AgentRunResult, error)
	// Fork starts a new session from an existing one and returns the new session id.
	Fork(ctx context.Context, sessionID string) (string, error)
}

// ClosableCoreAdapter is a CoreAdapter that may own a child process, which Close stops.
type ClosableCoreAdapter interface {
	CoreAdapter
	// Close stops the child process, if any. A second Close returns nil.
	Close(ctx context.Context) error
}

// AgentRunRequest is everything a core needs to run one agent call.
type AgentRunRequest struct {
	RunID string `json:"run_id"`
	// EventRunID is the run id the run's events are saved under; blank means RunID. A retry gets a new RunID for the
	// sidecar host but keeps the first try's id here, so readers that list events by run id see every attempt.
	EventRunID       string          `json:"-"`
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
	// ToolBudget is the live counter of this run's tool calls. It is in-process only and never goes over the wire.
	ToolBudget ToolCallBudget `json:"-"`
	// ToolExecutor runs Forge's own tools (read_page, search_web) for this run. It stays in-process.
	ToolExecutor AgentToolExecutor `json:"-"`
	// ThinkingLevel is off, low, medium or high, chosen by ThinkingLevelFor. Blank sends no thinking option.
	ThinkingLevel string `json:"thinking_level,omitempty"`
	// ThinkingTokenLimit is the thinking token limit of S09 step 7 when the model supports a limit (0 for off).
	ThinkingTokenLimit int `json:"thinking_token_limit,omitempty"`
	// ReadAllowlist limits which project files a Read tool may read in this run; empty keeps the profile's normal reads.
	ReadAllowlist []string `json:"read_allowlist,omitempty"`
}

// AgentToolExecutor runs one of Forge's own tools for a sidecar host and returns text for the model.
type AgentToolExecutor func(ctx context.Context, toolName string, inputJSON json.RawMessage) (string, error)

// ToolCallBudget is the live tool counter of one agent run. The service that starts the run makes it, the sidecar
// asks it before every tool call starts, and its decisions cannot be changed by a model or a saved setting.
type ToolCallBudget interface {
	// CheckToolCall counts one call before it starts, or refuses it with a reason the model reads.
	CheckToolCall(toolName string, inputJSON json.RawMessage) (sharedmodels.ToolCallDecision, []ToolLimitData)
	// ObserveToolCall remembers which input a tool_use_id belongs to.
	ObserveToolCall(toolUseID string, toolName string, inputJSON json.RawMessage)
	// ObserveToolResult saves a successful result for repeats, or records a failed input.
	ObserveToolResult(toolUseID string, isError bool, text string) []ToolLimitData
	// RecordRefusal notes a gate refusal; a tool refused twice is removed for this task.
	RecordRefusal(toolName string) []ToolLimitData
	// LimitReached says the task reached a limit and needs one last answer turn without tools.
	LimitReached() bool
	// TakeLastTurn reports whether the one last answer turn may run now, and marks it taken.
	TakeLastTurn() bool
}

// AgentRunResult is what a finished agent call returns.
type AgentRunResult struct {
	SessionID            string          `json:"session_id"`
	FinalText            string          `json:"final_text"`
	StructuredOutputJSON json.RawMessage `json:"structured_output,omitempty"`
	Usage                Usage           `json:"usage"`
	StopReason           string          `json:"stop_reason"`
	// NumTurns is how many turns the agent took. 0 means nobody knows, so it is left out of what Forge saves.
	NumTurns int `json:"num_turns,omitempty"`
	// AnswerParts holds a too-long plain-text answer split at line or word boundaries (never structured JSON).
	// Contract: FinalText keeps the whole answer; callers that consume plain text must use AnswerParts when it is
	// non-empty. A structured answer never sets AnswerParts and stays whole, however long it is.
	AnswerParts []string `json:"-"`
}

// SessionRecord is what Forge keeps about one agent session in sessions/<session-id>.json.
// Builders may read it; judges never do.
type SessionRecord struct {
	SchemaVersion        int     `json:"schema_version"`
	SessionID            string  `json:"session_id"`
	RunID                string  `json:"run_id"` // the latest run that used the session
	ProfileName          string  `json:"profile_name"`
	ResumedFromSessionID string  `json:"resumed_from_session_id,omitempty"`
	StopReason           string  `json:"stop_reason"`
	RunCount             int     `json:"run_count"`
	LastReportedCostUSD  float64 `json:"last_reported_cost_usd"`
	Usage                Usage   `json:"usage"`
	// SessionModels are the session's token totals per model after its latest run. The next run of the session
	// subtracts them, because the Agent SDK reports totals of the whole session.
	SessionModels  []SessionModelUsage `json:"session_models,omitempty"`
	SessionCostUSD float64             `json:"session_cost_usd,omitempty"`
	// SessionCostSource says where SessionCostUSD comes from; blank in the record of an older Forge.
	SessionCostSource string    `json:"session_cost_source,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}
