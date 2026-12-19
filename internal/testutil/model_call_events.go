package testutil

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// SplitModelCalls returns the data of every model_call event, and all other events in their order.
func SplitModelCalls(t *testing.T, events []types.Event) ([]types.ModelCallData, []types.Event) {
	t.Helper()
	modelCalls := []types.ModelCallData{}
	otherEvents := []types.Event{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeModelCall {
			otherEvents = append(otherEvents, event)
			continue
		}
		var modelCall types.ModelCallData
		if err := json.Unmarshal(event.Data, &modelCall); err != nil {
			t.Fatalf("event data is not ModelCallData: %s", event.Data)
		}
		modelCalls = append(modelCalls, modelCall)
	}
	return modelCalls, otherEvents
}

// RequireOneModelCall fails unless the events hold exactly one model_call with this role, provider and result.
func RequireOneModelCall(t *testing.T, events []types.Event, role string, provider string, result string) types.ModelCallData {
	t.Helper()
	modelCalls, _ := SplitModelCalls(t, events)
	if len(modelCalls) != 1 {
		t.Fatalf("expected one model_call, got %+v", modelCalls)
	}
	modelCall := modelCalls[0]
	if modelCall.Role != role || modelCall.Provider != provider || modelCall.Result != result {
		t.Errorf("expected role %q, provider %q and result %q, got %+v", role, provider, result, modelCall)
	}
	return modelCall
}
