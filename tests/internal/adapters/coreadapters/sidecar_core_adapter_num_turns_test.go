package coreadapters_test

import (
	"context"
	"encoding/json"
	"testing"

	"harness_cli/internal/types"
)

// T6 (S08-025): the sidecar's num_turns reaches the AgentRunResult and the run_finished event. Before slice 2 the
// Go wire struct dropped it and NumTurns stayed 0.
func TestRunTakesNumTurnsFromTheSidecarResult(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"done","num_turns":7,"usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":3,"cache_write_tokens":2,"cost_usd":0.25},"stop_reason":"completed"}`}
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.NumTurns != 7 {
		t.Errorf("expected NumTurns 7 in the result, got %d", result.NumTurns)
	}
	events := sink.recordedEvents()
	var runFinished types.RunFinishedData
	decodeEventData(t, events[len(events)-1], &runFinished)
	if runFinished.NumTurns != 7 {
		t.Errorf("expected num_turns 7 in run_finished, got %d", runFinished.NumTurns)
	}
}

// T6: a sidecar that does not say the turns (a run without an SDK result, or an older sidecar) never becomes "0 turns".
func TestRunLeavesNumTurnsOutOfTheEventWhenTheSidecarDoesNotSendIt(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"done","usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":3,"cache_write_tokens":2,"cost_usd":0.25},"stop_reason":"completed"}`}
	sink := &sidecarCoreRecordingSink{}

	_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	events := sink.recordedEvents()
	var fields map[string]json.RawMessage
	decodeEventData(t, events[len(events)-1], &fields)
	if turns, found := fields["num_turns"]; found {
		t.Errorf("expected no num_turns in run_finished, got %s", turns)
	}
}
