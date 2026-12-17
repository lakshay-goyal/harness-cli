package verify_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/testutil"
)

// Needs verify.NewEvalSetGeneratorWithSink and ModelCallData (feature 012, slice 2).

// evalGeneratorModelCalls decodes the model_call events of a sink and counts the events of other types.
func evalGeneratorModelCalls(t *testing.T, sink *testutil.RecordingEventSink) ([]types.ModelCallData, int) {
	t.Helper()
	calls := []types.ModelCallData{}
	others := 0
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeModelCall {
			others++
			continue
		}
		var data types.ModelCallData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("event data is not ModelCallData: %s", event.Data)
		}
		calls = append(calls, data)
	}
	return calls, others
}

// T3 (S08-024): the golden run does not drop its events any more: they reach the sink the generator was given,
// followed by exactly one model_call for the run.
func TestGenerateEvalSetWithASinkKeepsTheRunEventsAndReportsOneModelCall(t *testing.T) {
	request := evalGeneratorRequest(t, "draft")
	core := &evalGeneratorFakeCore{result: evalGeneratorCompleted(t, []map[string]any{evalGeneratorRowCase("r1", "C15")})}
	sink := &testutil.RecordingEventSink{}
	generator := verify.NewEvalSetGeneratorWithSink(core, testutil.DiscardLogger(), sink, testutil.FixedClock())

	_, err := generator.GenerateEvalSet(context.Background(), request)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	calls, others := evalGeneratorModelCalls(t, sink)
	if others != 1 {
		t.Errorf("expected the core's one event to reach the sink, got %d other events", others)
	}
	if len(calls) != 1 || calls[0].Result != eventadapters.ModelCallResultOK || calls[0].Role == "" || calls[0].Model == "" {
		t.Errorf("expected one ok model_call with a role and a model, got %+v", calls)
	}
}

// T3: a golden run that fails still gives exactly one model_call, with the result error.
func TestGenerateEvalSetThatFailsStillReportsOneModelCall(t *testing.T) {
	request := evalGeneratorRequest(t, "draft")
	core := &evalGeneratorFakeCore{err: errors.New("the core is down")}
	sink := &testutil.RecordingEventSink{}
	generator := verify.NewEvalSetGeneratorWithSink(core, testutil.DiscardLogger(), sink, testutil.FixedClock())

	_, err := generator.GenerateEvalSet(context.Background(), request)

	if err == nil {
		t.Fatal("expected the run failure to come back")
	}
	calls, _ := evalGeneratorModelCalls(t, sink)
	if len(calls) != 1 || calls[0].Result != eventadapters.ModelCallResultError {
		t.Errorf("expected one model_call with result error, got %+v", calls)
	}
}
