package eventadapters_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// These tests need the new event types, constants and payload structs of feature 012 (slice 2).

// T1: the event schema version is 2.
func TestCurrentEventSchemaVersionIsTwo(t *testing.T) {
	if eventadapters.CurrentEventSchemaVersion != 2 {
		t.Errorf("expected version 2, got %d", eventadapters.CurrentEventSchemaVersion)
	}
}

// T3: every new event type is in the closed list, once, and the old ones stay.
func TestEventTypesListsTheNewTypes(t *testing.T) {
	newTypes := map[string]string{
		eventadapters.EventTypePhaseStarted:   "phase_started",
		eventadapters.EventTypePhaseFinished:  "phase_finished",
		eventadapters.EventTypeProgress:       "progress",
		eventadapters.EventTypeModelCall:      "model_call",
		eventadapters.EventTypeRepair:         "repair",
		eventadapters.EventTypeWaitingForUser: "waiting_for_user",
		eventadapters.EventTypeFrameworkCheck: "framework_check",
		eventadapters.EventTypeToolLimit:      "tool_limit",
		eventadapters.EventTypeChatTool:       "chat_tool",
	}
	counts := map[string]int{}
	for _, listedType := range eventadapters.EventTypes {
		counts[listedType]++
	}

	for constantValue, expectedText := range newTypes {
		if constantValue != expectedText {
			t.Errorf("expected the type text %q, got %q", expectedText, constantValue)
		}
		if counts[constantValue] != 1 {
			t.Errorf("expected %q once in EventTypes, found %d times", constantValue, counts[constantValue])
		}
	}
	if counts[eventadapters.EventTypeRunStarted] != 1 || counts[eventadapters.EventTypeAblationApplied] != 1 {
		t.Errorf("expected the old types to stay in EventTypes, got %v", eventadapters.EventTypes)
	}
}

// T3: each payload struct has the JSON keys of the spec, and nothing else.
func TestNewEventPayloadsHaveTheDocumentedKeys(t *testing.T) {
	cost := 0.5
	testCases := []struct {
		name         string
		payload      any
		expectedKeys []string
	}{
		{"phase_started", types.PhaseStartedData{Phase: "design"}, []string{"phase"}},
		{"phase_finished", types.PhaseFinishedData{Phase: "design", Result: "passed", DurationMS: 5}, []string{"phase", "result", "ms"}},
		{"progress", types.ProgressData{Label: "facets", Done: 1, Total: 6}, []string{"label", "done", "total"}},
		{"model_call", types.ModelCallData{Role: "judge", Provider: "codex", Model: "m", InputTokens: 1, OutputTokens: 2, ThinkingTokens: 3, ThinkingMS: 5, AnswerTokens: 4, DurationMS: 4, Result: "ok", CostUSD: &cost, CostSource: "openrouter_cost", ThinkingLevel: "high"},
			[]string{"role", "provider", "model", "input_tokens", "output_tokens", "thinking_tokens", "thinking_ms", "answer_tokens", "ms", "result", "cost_usd", "cost_source", "thinking_level"}},
		{"repair", types.RepairData{Cause: "c", Attempt: 2}, []string{"cause", "attempt"}},
		{"waiting_for_user", types.WaitingForUserData{QuestionID: "q1", State: "started"}, []string{"question_id", "state"}},
		{"framework_check", types.FrameworkCheckData{Stage: "build", Expected: "a", Found: "b", Source: "s", Result: "ok"}, []string{"stage", "expected", "found", "source", "result"}},
		{"tool_limit", types.ToolLimitData{Role: "researcher", Tool: "WebFetch", Count: 3}, []string{"role", "tool", "count"}},
		{"chat_tool", types.ChatToolData{SessionID: "s", Turn: 1, ToolUseID: "call_1", Tool: "run_build", Arguments: json.RawMessage(`{}`), IsError: true, Error: "e", ResultLength: 1, DurationMS: 2},
			[]string{"session_id", "turn", "tool_use_id", "tool", "arguments", "is_error", "error", "result_length", "ms"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			encoded, err := json.Marshal(testCase.payload)
			if err != nil {
				t.Fatalf("could not encode: %v", err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatalf("could not decode: %v", err)
			}
			for _, key := range testCase.expectedKeys {
				if _, found := fields[key]; !found {
					t.Errorf("expected the key %q in %s", key, encoded)
				}
			}
			if len(fields) != len(testCase.expectedKeys) {
				t.Errorf("expected exactly %v, got %s", testCase.expectedKeys, encoded)
			}
		})
	}
}

// T5: a model_call whose price is unknown says cost_usd null, never 0.
func TestModelCallWithAnUnknownCostHasANullCostNotZero(t *testing.T) {
	data := types.ModelCallData{Role: "judge", Provider: "codex", Model: "gpt", InputTokens: 100, Result: eventadapters.ModelCallResultOK, CostSource: types.CostSourceUnknown}

	encoded, err := json.Marshal(data)

	if err != nil {
		t.Fatalf("could not encode: %v", err)
	}
	if !strings.Contains(string(encoded), `"cost_usd":null`) || !strings.Contains(string(encoded), `"cost_source":"unknown"`) {
		t.Errorf("expected cost_usd null and the source unknown, got %s", encoded)
	}
}

// T3, behaviour 6: a model_call keeps the tokens, time and level of thinking, and has no field that could hold its text.
func TestModelCallKeepsThinkingTokensAndLevelButNoThinkingText(t *testing.T) {
	data := types.ModelCallData{Role: "judge", ThinkingTokens: 300, ThinkingLevel: "high", Result: eventadapters.ModelCallResultOK}

	encoded, err := json.Marshal(data)

	if err != nil {
		t.Fatalf("could not encode: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("could not decode: %v", err)
	}
	if string(fields["thinking_tokens"]) != "300" || string(fields["thinking_level"]) != `"high"` {
		t.Errorf("expected thinking tokens and level, got %s", encoded)
	}
	for key := range fields {
		if strings.Contains(key, "thinking") && key != "thinking_tokens" && key != "thinking_level" && key != "thinking_ms" {
			t.Errorf("a field %q could hold thinking text", key)
		}
	}
}

// T1: the error event that replaces an event the redactor broke is a version 2 event too.
func TestJSONLEventSinkReplacementEventHasTheCurrentVersion(t *testing.T) {
	var standardOutput bytes.Buffer
	sink := eventadapters.NewJSONLEventSink(&standardOutput, jsonlSinkTestRedactor{word: jsonlSinkTestSecret, replacement: `"broken`})
	secretEvent := jsonlSinkTestEvent(t, eventadapters.EventTypeAnswer, types.AnswerData{QuestionID: "q1", Text: "token " + jsonlSinkTestSecret})

	_ = sink.Emit(secretEvent)

	lines := jsonlSinkTestLines(t, standardOutput.String())
	if len(lines) != 1 {
		t.Fatalf("expected one line, got %q", standardOutput.String())
	}
	replacement := jsonlSinkTestDecodeExecLine(t, lines[0])
	if replacement.Event == nil || replacement.Event.SchemaVersion != 2 {
		t.Errorf("expected a version 2 error event, got %s", lines[0])
	}
}
