package adopt_test

import (
	"errors"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// S08-018: every call that turns a script into a spec sends one model_call, the repair call and a failed call included.
func TestInferSpecFromScriptSendsOneModelCallForEveryCall(t *testing.T) {
	harness := newAdoptTestHarness(t)

	_, err := adoptTestInfer(t, harness, []adoptCoreReply{{structuredOutput: "not json"}, {structuredOutput: adoptTestValidProposalText()}})

	if err != nil {
		t.Fatalf("expected the repaired proposal to pass, got %v", err)
	}
	modelCalls, _ := testutil.SplitModelCalls(t, harness.sink.Events)
	if len(modelCalls) != 2 || len(harness.core.requests) != 2 {
		t.Fatalf("expected 2 calls with one model_call each, got %d and %+v", len(harness.core.requests), modelCalls)
	}
	for _, modelCall := range modelCalls {
		if modelCall.Role != types.ModelRoleAdoptInference || modelCall.Provider != eventadapters.ModelProviderCore || modelCall.Model == "" {
			t.Errorf("expected the role, the provider and the model, got %+v", modelCall)
		}
	}
}

// S08-018: a failed call has the result error.
func TestInferSpecFromScriptSendsTheModelCallOfAFailedCall(t *testing.T) {
	harness := newAdoptTestHarness(t)

	_, err := adoptTestInfer(t, harness, []adoptCoreReply{{err: errors.New("the core is down")}})

	if err == nil {
		t.Fatal("expected the failure to come back")
	}
	testutil.RequireOneModelCall(t, harness.sink.Events, types.ModelRoleAdoptInference, eventadapters.ModelProviderCore, eventadapters.ModelCallResultError)
}
