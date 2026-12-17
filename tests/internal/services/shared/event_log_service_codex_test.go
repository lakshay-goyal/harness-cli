package shared_test

import (
	"encoding/json"
	"slices"
	"testing"

	shared "harness_cli/internal/services/shared"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// newEventLogServiceWithRecorder builds the real service with a recorder the test can read.
func newEventLogServiceWithRecorder(fileStore types.FileStore, recorder types.BuildCostRecorder) types.EventLogService {
	return shared.NewEventLogService(sharedrepositories.NewEventRepository(fileStore), sharedrepositories.NewSessionRepository(fileStore),
		recorder, shared.NewPassThroughEventRedactor(), sharedrepositories.NewEventTextRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
}

// Feature 012 slice 2 (D91 point 3): the event log counts the tokens of every Codex call, and only of those.
func TestEmitCountsTheTokensOfCodexCallsOnly(t *testing.T) {
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newEventLogServiceWithRecorder(storage.NewMemoryFileStore(), recorder)

	emitOfType(t, service, testRunID, eventadapters.EventTypeModelCall, `{"role":"quote_verifier","provider":"codex","input_tokens":100,"output_tokens":20,"cost_usd":null}`)
	emitOfType(t, service, testRunID, eventadapters.EventTypeModelCall, `{"role":"quote_verifier","provider":"core","input_tokens":7,"output_tokens":7,"cost_usd":0.1}`)

	if !slices.Equal(recorder.CodexTokens, []int{120}) {
		t.Errorf("expected one Codex call of 120 tokens, got %v", recorder.CodexTokens)
	}
	if len(recorder.AddedCostsUSD) != 0 || len(recorder.UnknownCostTokens) != 0 {
		t.Errorf("a model_call must not add a cost, got %v and %v", recorder.AddedCostsUSD, recorder.UnknownCostTokens)
	}
}

// D97: a helper call of the core gives a run_finished and a model_call event. They describe the same call, so its cost
// and its tokens are counted once, from run_finished.
func TestEmitCountsAHelperCallOfTheCoreOnce(t *testing.T) {
	testCases := []struct {
		name              string
		usage             string
		modelCallCost     string
		wantCosts         []float64
		wantUnknownTokens []int
	}{
		{"known cost", `{"model":"m","input_tokens":10,"output_tokens":5,"cost_usd":0.5,"cost_source":"openrouter_cost"}`, `0.5`, []float64{0.5}, nil},
		{"unknown cost", `{"model":"m","input_tokens":10,"output_tokens":5,"cost_usd":0,"cost_source":"unknown","unknown_cost_tokens":15}`, `null`, nil, []int{15}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := &testutil.RecordingBuildCostRecorder{}
			service := newEventLogServiceWithRecorder(storage.NewMemoryFileStore(), recorder)

			emitOfType(t, service, testRunID, eventadapters.EventTypeRunFinished, `{"session_id":"s","stop_reason":"completed","usage":`+testCase.usage+`}`)
			emitOfType(t, service, testRunID, eventadapters.EventTypeModelCall,
				`{"role":"interviewer","provider":"core","input_tokens":10,"output_tokens":5,"cost_usd":`+testCase.modelCallCost+`}`)

			if !slices.Equal(recorder.AddedCostsUSD, testCase.wantCosts) || !slices.Equal(recorder.UnknownCostTokens, testCase.wantUnknownTokens) {
				t.Errorf("expected costs %v and unknown tokens %v once, got %v and %v", testCase.wantCosts, testCase.wantUnknownTokens, recorder.AddedCostsUSD, recorder.UnknownCostTokens)
			}
			if len(recorder.CodexTokens) != 0 {
				t.Errorf("a core call is no Codex call, got %v", recorder.CodexTokens)
			}
		})
	}
}

// Feature 012 slice 2: an event another program recorded gets the next number, but never a second cost.
func TestAppendEventNumbersTheEventWithoutCountingItsCost(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newEventLogServiceWithRecorder(fileStore, recorder)
	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"first"}`)

	err := service.AppendEvent(types.Event{RunID: "eval-1", Type: eventadapters.EventTypeRunFinished,
		Data: json.RawMessage(`{"session_id":"s","stop_reason":"completed","usage":{"model":"m","cost_usd":0.5,"cost_source":"reported"},"run_cost_usd":0.5,"session_cost_usd":0.5}`)})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	lines := readEventLogLines(t, fileStore)
	if len(lines) != 2 || decodeEventLine(t, lines[1]).Seq != 2 {
		t.Errorf("expected the event as line 2 with seq 2, got %v", lines)
	}
	if len(recorder.AddedCostsUSD) != 0 {
		t.Errorf("expected no added cost, got %v", recorder.AddedCostsUSD)
	}
}

// Feature 012 slice 2: a log an older Forge wrote has no numbers; the first new event starts at 1 and the next is 2.
func TestEmitStartsNumberingAfterAnOldLog(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	oldLine := `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{"text":"old"},"schema_version":1}`
	if err := fileStore.WriteFile("events.jsonl", []byte(oldLine+"\n")); err != nil {
		t.Fatalf("could not write the log: %v", err)
	}
	service := newClockedEventLogService(fileStore, testutil.FixedClock())

	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"one"}`)
	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"two"}`)

	lines := readEventLogLines(t, fileStore)
	if lines[0] != oldLine || decodeEventLine(t, lines[1]).Seq != 1 || decodeEventLine(t, lines[2]).Seq != 2 {
		t.Errorf("expected the old line unchanged and then seq 1 and 2, got %v", lines)
	}
}
