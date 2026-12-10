package eventadapters

import (
	"bytes"
	"encoding/json"
	"time"
)

// CurrentEventSchemaVersion is the version of one line of events.jsonl.
const CurrentEventSchemaVersion = 1

// The event types. No other value is valid.
const (
	EventTypeRunStarted    = "run_started"
	EventTypeAssistantText = "assistant_text"
	EventTypeToolCall      = "tool_call"
	EventTypeToolResult    = "tool_result"
	EventTypeGateDecision  = "gate_decision"
	EventTypeUsage         = "usage"
	EventTypeRunFinished   = "run_finished"
	EventTypeError         = "error"
	EventTypePhaseChanged  = "phase_changed"
	EventTypeQuestion      = "question"
	EventTypeAnswer        = "answer"
	EventTypeOutcomeCheck  = "outcome_check" // a final-state check of one agent eval run (S54 §4.4, S41 R05)
	// EventTypeAblationApplied marks a forge exec run that switched off one part of Forge (S75 R11).
	EventTypeAblationApplied = "ablation_applied"
)

// EventTypes lists every valid event type in a fixed order (used by checks and tests).
var EventTypes = []string{
	EventTypeRunStarted,
	EventTypeAssistantText,
	EventTypeToolCall,
	EventTypeToolResult,
	EventTypeGateDecision,
	EventTypeUsage,
	EventTypeRunFinished,
	EventTypeError,
	EventTypePhaseChanged,
	EventTypeQuestion,
	EventTypeAnswer,
	EventTypeOutcomeCheck,
	EventTypeAblationApplied,
}

// Event is one thing that happened during a run: one line of events.jsonl.
type Event struct {
	At            time.Time       `json:"at"`
	RunID         string          `json:"run_id"`
	Type          string          `json:"type"`
	Data          json.RawMessage `json:"data"`
	SchemaVersion int             `json:"schema_version"`
}

// EventSink receives events while a run is going on.
type EventSink interface {
	Emit(event Event) error
}

// IsJSONObject reports whether data is exactly one valid JSON object, such as {"text":"hi"}.
// Event data and scripted verdicts must be objects, never strings, arrays or null.
// It is a shared JSON helper used by the event log, not part of the spec's adapter contract.
func IsJSONObject(data []byte) bool {
	if !json.Valid(data) {
		return false
	}
	trimmedData := bytes.TrimSpace(data)
	return len(trimmedData) > 0 && trimmedData[0] == '{'
}

// One payload struct per event type. Producers may add fields; readers ignore unknown ones.

// RunStartedData is the payload of a run_started event.
type RunStartedData struct {
	ProfileName     string `json:"profile_name"`
	Model           string `json:"model"`
	ResumeSessionID string `json:"resume_session_id,omitempty"`
}

// AssistantTextData is the payload of an assistant_text event.
type AssistantTextData struct {
	Text string `json:"text"`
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
	NumTurns             int    `json:"num_turns"`
	Usage                Usage  `json:"usage"`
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

// AnswerData is the payload of an answer event.
type AnswerData struct {
	QuestionID string `json:"question_id"`
	Text       string `json:"text"`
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

// Usage is the token count and estimated cost of one run (an estimate, not billing data).
type Usage struct {
	Model            string  `json:"model"`
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CacheReadTokens  int     `json:"cache_read_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	CostUSD          float64 `json:"cost_usd"`
}

// NewEvent encodes a payload into an event of the run. At stays zero: the event log stamps it.
func NewEvent(runID string, eventType string, payload any) (Event, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return Event{}, err
	}
	return Event{RunID: runID, Type: eventType, Data: data}, nil
}

// UsageWithModel fills a blank usage model with the request's model.
func UsageWithModel(usage Usage, requestModel string) Usage {
	if usage.Model == "" {
		usage.Model = requestModel
	}
	return usage
}
