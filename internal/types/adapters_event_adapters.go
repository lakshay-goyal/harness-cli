package types

import (
	"encoding/json"
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// ExecResult is the last stdout line of forge exec.
type ExecResult struct {
	SchemaVersion            int                    `json:"schema_version"`
	ExecRunID                string                 `json:"exec_run_id"`
	PipelineRunID            string                 `json:"pipeline_run_id,omitempty"`
	Status                   string                 `json:"status"` // finished | stopped_after | paused | stopped | failed
	ExitCode                 int                    `json:"exit_code"`
	ErrorCode                string                 `json:"error_code,omitempty"`
	ErrorMessage             string                 `json:"error_message,omitempty"` // redacted, at most 2000 bytes
	StopAfter                string                 `json:"stop_after,omitempty"`
	LastPhase                string                 `json:"last_phase,omitempty"`
	TotalCostUSD             float64                `json:"total_cost_usd"`                      // the known costs only
	TotalUnknownCostTokens   int                    `json:"total_unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality                        // of TotalCostUSD
	Phases                   []ExecPhaseStatus      `json:"phases"`                   // never nil
	QuestionsAsked           int                    `json:"questions_asked"`          //
	AnswersFromDefaults      int                    `json:"answers_from_defaults"`    //
	Overrides                []ExecOverride         `json:"overrides"`                // never nil
	RevealedRequirementIDs   []string               `json:"revealed_requirement_ids"` // never nil; persona only
	PersonaApprovedGates     []string               `json:"persona_approved_gates"`   // never nil; persona only
	OutputSchema             *ExecOutputSchemaCheck `json:"output_schema,omitempty"`
	StartedAt                time.Time              `json:"started_at"`
	FinishedAt               time.Time              `json:"finished_at"`
}

// ExecLine is one stdout line of forge exec.
type ExecLine struct {
	SchemaVersion int         `json:"schema_version"`
	Kind          string      `json:"kind"`
	Sequence      int         `json:"seq"`
	Event         *Event      `json:"event,omitempty"`
	Result        *ExecResult `json:"result,omitempty"`
}

// TextRedactor removes secrets from text (S07's services.EventRedactor has this method).
type TextRedactor interface {
	RedactText(text string) string
}

// Event is one thing that happened during a run: one line of events.jsonl.
// The event log fills Seq, Phase and ElapsedMS. An event of version 1, or one that is not in the log yet, has none of them.
type Event struct {
	At            time.Time       `json:"at"`
	RunID         string          `json:"run_id"`
	Type          string          `json:"type"`
	Data          json.RawMessage `json:"data"`
	SchemaVersion int             `json:"schema_version"`
	// Seq is the number of the event in its project file: 1, 2, 3 and so on.
	Seq int64 `json:"seq,omitempty"`
	// Phase is the phase that was running, or "" outside a phase.
	Phase string `json:"phase,omitempty"`
	// ElapsedMS is the time since the first event of the same run.
	ElapsedMS int64 `json:"elapsed_ms,omitempty"`
}

// EventSink receives events while a run is going on.
type EventSink interface {
	Emit(event Event) error
}

// ExecPhaseStatus is one phase's status at the end of the run.
type ExecPhaseStatus struct {
	Phase  string `json:"phase"`
	Status string `json:"status"`
}

// RunStartedData is the payload of a run_started event.
type RunStartedData struct {
	ProfileName     string `json:"profile_name"`
	Model           string `json:"model"`
	ResumeSessionID string `json:"resume_session_id,omitempty"`
}

// ExecOverride records one answer the headless rules changed.
type ExecOverride struct {
	QuestionID string `json:"question_id"`
	From       string `json:"from"`
	To         string `json:"to"`
	Rule       string `json:"rule"`
}

// AssistantTextData is the payload of an assistant_text event.
type AssistantTextData struct {
	Text   string `json:"text"`
	Notice bool   `json:"notice,omitempty"` // Forge itself says this to the user, not a model
}

// ExecOutputSchemaCheck is the result of --output-schema.
type ExecOutputSchemaCheck struct {
	Path     string   `json:"path"`
	Valid    bool     `json:"valid"`
	Failures []string `json:"failures"`
}

// ToolCallData is the payload of a tool_call event.
type ToolCallData struct {
	ToolUseID string          `json:"tool_use_id"`
	ToolName  string          `json:"tool_name"`
	Input     json.RawMessage `json:"input"`
}

// ToolResultData is the payload of a tool_result event.
type ToolResultData struct {
	ToolUseID string `json:"tool_use_id"`
	IsError   bool   `json:"is_error"`
	Text      string `json:"text"`
}

// GateDecisionData is the payload of a gate_decision event. Decision is allow, deny or capture.
type GateDecisionData struct {
	ToolName string `json:"tool_name"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// UsageData is the payload of a usage event: the run's final totals.
type UsageData struct {
	Usage Usage `json:"usage"`
}

// RunFinishedData is the payload of a run_finished event.
type RunFinishedData struct {
	ProfileName          string `json:"profile_name"`
	SessionID            string `json:"session_id"`
	ResumedFromSessionID string `json:"resumed_from_session_id,omitempty"`
	StopReason           string `json:"stop_reason"`
	// NumTurns is how many turns the agent took. It is left out when nobody knows (0).
	NumTurns int   `json:"num_turns,omitempty"`
	Usage    Usage `json:"usage"`
	// RunCostUSD is what this run cost on its own, and SessionCostUSD what its whole session cost so far.
	// Both are null when the price is unknown, never 0.
	RunCostUSD     *float64 `json:"run_cost_usd"`
	SessionCostUSD *float64 `json:"session_cost_usd"`
}

// ErrorData is the payload of an error event.
type ErrorData struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

// PhaseChangedData is the payload of a phase_changed event.
type PhaseChangedData struct {
	Phase  string `json:"phase"`
	Status string `json:"status"`
}

// QuestionData is the payload of a question event.
type QuestionData struct {
	QuestionID string `json:"question_id"`
	Text       string `json:"text"`
}

// AnswerData is the payload of an answer event. Place and Status are set by the focused researcher (S10).
type AnswerData struct {
	QuestionID string `json:"question_id"`
	Text       string `json:"text"`
	Place      string `json:"place,omitempty"`
	Status     string `json:"status,omitempty"`
}

// OutcomeCheckPayload is the payload of an outcome_check event: one final-state check of an agent eval run.
type OutcomeCheckPayload struct {
	Assertion string `json:"assertion"`
	Passed    bool   `json:"passed"`
	Message   string `json:"message"`
}

// AblationAppliedData is the Data of an ablation_applied event: which ablation the run applied.
type AblationAppliedData struct {
	Ablation    string `json:"ablation"`
	Description string `json:"description"`
}

// PhaseStartedData is the payload of a phase_started event.
type PhaseStartedData struct {
	Phase string `json:"phase"`
}

// PhaseFinishedData is the payload of a phase_finished event. Result is passed, failed or cancelled.
type PhaseFinishedData struct {
	Phase      string `json:"phase"`
	Result     string `json:"result"`
	DurationMS int64  `json:"ms"`
	Reason     string `json:"reason,omitempty"` // why the phase did not pass
}

// ProgressData is the payload of a progress event: how many parts of a longer step are done.
type ProgressData struct {
	Label string `json:"label"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// ModelCallData is the payload of a model_call event: one call of a judge, a phase task or a helper model.
// ThinkingTokens, ThinkingMS and AnswerTokens are an int when somebody measured the value, and "unknown" when not.
type ModelCallData struct {
	Role           string   `json:"role"`     // what the call was for, such as "quote_verifier"
	Provider       string   `json:"provider"` // codex, core, openrouter, scripted or unavailable (see eventadapters.ModelProvider…)
	Model          string   `json:"model"`
	InputTokens    int      `json:"input_tokens"`
	OutputTokens   int      `json:"output_tokens"`
	ThinkingTokens any      `json:"thinking_tokens"` // int, or "unknown" when nobody measured it
	ThinkingMS     any      `json:"thinking_ms"`     // int milliseconds, or "unknown"
	AnswerTokens   any      `json:"answer_tokens"`   // int, or "unknown"
	DurationMS     int64    `json:"ms"`
	Result         string   `json:"result"`         // ok or error
	CostUSD        *float64 `json:"cost_usd"`       // null when the price is unknown, never 0
	CostSource     string   `json:"cost_source"`    // one of the CostSource constants
	ThinkingLevel  string   `json:"thinking_level"` // off, low, medium, high or "unknown"
	// Error is why the call failed, without secrets and cut to a few hundred characters; left out when it worked.
	Error string `json:"error,omitempty"`
	// FinishReason is why the model stopped (stop, tool_calls, length …); left out when nobody reported it.
	FinishReason string `json:"finish_reason,omitempty"`
	// GenerationID is OpenRouter's id of the call, to ask OpenRouter about it; only the chat's own calls have one.
	GenerationID string `json:"generation_id,omitempty"`
}

// MeasuredUnknown is the JSON string a model_call field holds when nobody measured its value.
const MeasuredUnknown = "unknown"

// RepairData is the payload of a repair event: Forge asks an agent to repair its own work.
type RepairData struct {
	Cause   string   `json:"cause"`
	Attempt int      `json:"attempt"`            // 1 for the first repair
	CostUSD *float64 `json:"cost_usd,omitempty"` // null/omitted when no cost; never a fake zero
}

// WaitingForUserData is the payload of a waiting_for_user event. One event marks the start of the wait, one the end. Time
// at the chat's empty prompt has only the end, because nobody knows before then that work goes on.
type WaitingForUserData struct {
	QuestionID string `json:"question_id"`
	State      string `json:"state"`               // started or ended
	Result     string `json:"result,omitempty"`    // answered or cancelled, when ended
	WaitedMS   int64  `json:"waited_ms,omitempty"` // how long the user took, when ended
}

// FrameworkCheckData is the payload of a framework_check event: what the chosen framework should hold and holds.
type FrameworkCheckData struct {
	Stage    string `json:"stage"`
	Moment   string `json:"moment,omitempty"` // start or end of the stage
	Expected string `json:"expected"`
	Found    string `json:"found"`
	Source   string `json:"source"`
	Result   string `json:"result"` // ok, warning, mismatch or not_proven
}

// ToolLimitData is the payload of a tool_limit event: an agent reached the limit of one tool.
type ToolLimitData struct {
	Role   string `json:"role"`
	Tool   string `json:"tool"`
	Count  int    `json:"count"`
	Reason string `json:"reason,omitempty"`
}

// ChatToolData is the payload of a chat_tool event: one tool call of the chat agent, also one Forge refused. A good
// result is not stored, only its length, because the conversation stays in memory (ADR 0009).
type ChatToolData struct {
	SessionID    string          `json:"session_id"`
	Turn         int             `json:"turn"` // 1 for the first prompt of the session
	ToolUseID    string          `json:"tool_use_id"`
	Tool         string          `json:"tool"`
	Arguments    json.RawMessage `json:"arguments"` // the JSON the model sent, or a text when it was not valid JSON
	IsError      bool            `json:"is_error"`
	Error        string          `json:"error,omitempty"` // without secrets, and cut to a few thousand characters
	ResultLength int             `json:"result_length"`   // in bytes
	DurationMS   int64           `json:"ms"`
}

// RunTimeSplit divides the time of one run into waiting for the user and working.
type RunTimeSplit struct {
	TotalMS   int64
	WaitingMS int64
	WorkingMS int64
}

// Where a cost in US dollars comes from (Usage.CostSource and the cost_source of a trace span).
const (
	CostSourceOpenRouterCost      = "openrouter_cost"       // what OpenRouter charged, as it says in its answers
	CostSourceOpenRouterListPrice = "openrouter_list_price" // an estimate: tokens times the price list of OpenRouter
	CostSourceClaudeListPrice     = "claude_list_price"     // an estimate: tokens times the Claude price list inside Forge
	CostSourceUnknown             = "unknown"               // no price for the tokens; the cost is not known
	CostSourceLegacySDK           = "legacy_sdk"            // saved by an older Forge from the Agent SDK's own figure
)

// Usage is the token count and estimated cost of one run (an estimate, not billing data).
type Usage struct {
	Model            string `json:"model"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	ThinkingTokens   int    `json:"thinking_tokens,omitempty"` // already part of OutputTokens
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	// CostUSD is what this run cost. It is 0 and means nothing when CostSource is "unknown".
	CostUSD float64 `json:"cost_usd"`
	// CostSource is one of the CostSource constants, or "" for a usage nobody priced (the rules of older versions apply).
	CostSource string `json:"cost_source,omitempty"`
	// SessionCostUSD is what the whole session cost so far, this run included.
	SessionCostUSD float64 `json:"session_cost_usd,omitempty"`
	// SessionCostSource is the weakest CostSource of all runs of the session. "unknown" means that SessionCostUSD is 0
	// and means nothing, although CostUSD of this run can be known.
	SessionCostSource string `json:"session_cost_source,omitempty"`
	// SessionModels are the token totals of the whole session per model, helper models included.
	SessionModels []SessionModelUsage `json:"session_models,omitempty"`
	// ReportedCost is the cost the provider named in its answers during this run, or nil when it named none.
	ReportedCost *ReportedCost `json:"reported_cost,omitempty"`
	// HelperCalls are the calls the SDK made on its own, as the sidecar found them. The pricer asks for their real cost
	// and then removes the ids.
	HelperCalls []HelperCall `json:"helper_calls,omitempty"`
	// HasUnreadableHelperCalls is true when the sidecar saw a helper call, or a log that can hold one, that it could not
	// read. The cost of that call is missing, so the run is an estimate. The pricer removes the mark too.
	HasUnreadableHelperCalls bool `json:"has_unreadable_helper_calls,omitempty"`
	// HelperCosts are the real costs the pricer found for HelperCalls. They are never read from or written to JSON.
	HelperCosts []ReportedCost `json:"-"`
	// UnknownCostTokens are the tokens of this run, helper calls included, when CostSource is "unknown".
	UnknownCostTokens int `json:"unknown_cost_tokens,omitempty"`
	// UnknownCostTokensKnown is true when UnknownCostTokens was counted, so a 0 means that no token lacks a price. Without
	// it (an older usage, or one nobody counted) a 0 means "not counted", and all tokens of the usage count as unknown.
	UnknownCostTokensKnown bool `json:"unknown_cost_tokens_known,omitempty"`
	// OverBudgetTokens is how many tokens a finished run used above its token budget.
	OverBudgetTokens int `json:"over_budget_tokens,omitempty"`
	// ThinkingTokensKnown is true only when the host measured the run's thinking tokens (a measured 0 is known).
	ThinkingTokensKnown bool `json:"-"`
	// ThinkingMS is the measured thinking time in milliseconds; ThinkingMSKnown says whether it was measured.
	ThinkingMS      int64 `json:"-"`
	ThinkingMSKnown bool  `json:"-"`
}

// ReportedCost is what the provider charged for some calls of one run, and the tokens of those calls.
type ReportedCost struct {
	Model            string `json:"model"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	// WebSearchRequests are the searches whose fee is already in CostUSD.
	WebSearchRequests int     `json:"web_search_requests,omitempty"`
	CostUSD           float64 `json:"cost_usd"`
}

// HelperCall is one call the Agent SDK made on its own, for example to read a web page for the model.
type HelperCall struct {
	GenerationID string `json:"generation_id"` // OpenRouter's id of the call
	Model        string `json:"model"`
}

// SessionModelUsage is how many tokens one model used in a whole session.
type SessionModelUsage struct {
	Model            string `json:"model"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	ThinkingTokens   int    `json:"thinking_tokens"` // already part of OutputTokens
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	// ThinkingTokensKnown is true only when the SDK reported thinking_tokens for this model.
	ThinkingTokensKnown bool `json:"thinking_tokens_known,omitempty"`
	// WebSearchRequests are the model's web searches. Each one has a fee on top of its tokens.
	WebSearchRequests int `json:"web_search_requests,omitempty"`
}
