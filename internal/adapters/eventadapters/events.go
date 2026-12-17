package eventadapters

import (
	"bytes"
	"encoding/json"

	"harness_cli/internal/types"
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
	// EventTypeFrameworkCheck is saved at the start and the end of each stage (S01 step 2, S08).
	// STUB for the red tests of slice 5: the slice must also add it to EventTypes.
	EventTypeFrameworkCheck = "framework_check"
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
