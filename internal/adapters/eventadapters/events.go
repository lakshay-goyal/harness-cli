package eventadapters

import (
	"bytes"
	"encoding/json"

	"harness_cli/internal/types"
)

// CurrentEventSchemaVersion is the version of one line of events.jsonl. Version 2 added seq, phase and elapsed_ms.
const CurrentEventSchemaVersion = 2

// oldestEventSchemaVersion is the oldest version Forge still reads.
const oldestEventSchemaVersion = 1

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
	EventTypePhaseStarted    = "phase_started"
	EventTypePhaseFinished   = "phase_finished"
	EventTypeProgress        = "progress"
	EventTypeModelCall       = "model_call"
	EventTypeRepair          = "repair"
	EventTypeWaitingForUser  = "waiting_for_user"
	EventTypeFrameworkCheck  = "framework_check"
	// EventTypeToolLimit marks a tool call or round refused by Forge's tool budget.
	EventTypeToolLimit = "tool_limit"
	// EventTypeChatTool is one tool call of the chat agent. It is not a tool_call, because the screen draws those as the
	// progress of a phase's own agent.
	EventTypeChatTool = "chat_tool"
)

// The results of a phase_finished event.
const (
	PhaseResultPassed    = "passed"
	PhaseResultFailed    = "failed"
	PhaseResultCancelled = "cancelled"
)

// The providers of a model_call event.
const (
	ModelProviderCodex       = "codex"       // the Codex command; it has a subscription, so its calls have no price
	ModelProviderCore        = "core"        // the agent core Forge uses for everything else
	ModelProviderOpenRouter  = "openrouter"  // the chat model, for the helper calls of a chat session
	ModelProviderScripted    = "scripted"    // the fixed answers of the tests
	ModelProviderUnavailable = "unavailable" // the judge settings are wrong, so every call fails
)

// The results of a model_call event.
const (
	ModelCallResultOK    = "ok"
	ModelCallResultError = "error"
)

// The states and results of a waiting_for_user event.
const (
	WaitingStateStarted = "started"
	WaitingStateEnded   = "ended"
	WaitResultAnswered  = "answered"
	WaitResultCancelled = "cancelled"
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
	EventTypePhaseStarted,
	EventTypePhaseFinished,
	EventTypeProgress,
	EventTypeModelCall,
	EventTypeRepair,
	EventTypeWaitingForUser,
	EventTypeFrameworkCheck,
	EventTypeToolLimit,
	EventTypeChatTool,
}

// IsKnownEventSchemaVersion reports whether Forge can read an event of this version.
func IsKnownEventSchemaVersion(version int) bool {
	return version >= oldestEventSchemaVersion && version <= CurrentEventSchemaVersion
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

// NewEvent encodes a payload into an event of the run. At stays zero: the event log stamps it.
func NewEvent(runID string, eventType string, payload any) (types.Event, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return types.Event{}, err
	}
	return types.Event{RunID: runID, Type: eventType, Data: data}, nil
}

// UsageWithModel fills a blank usage model with the request's model.
func UsageWithModel(usage types.Usage, requestModel string) types.Usage {
	if usage.Model == "" {
		usage.Model = requestModel
	}
	return usage
}
