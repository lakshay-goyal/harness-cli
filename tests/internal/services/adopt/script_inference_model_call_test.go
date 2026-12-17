package adopt_test

import (
	"encoding/json"
	"errors"
	"strings"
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

// D102 (m6): asking the model to repair its proposal sends one repair event with the first problem. A good first
// proposal sends none.
func TestInferSpecFromScriptSendsOneRepairEventForTheRepair(t *testing.T) {
	testCases := []struct {
		name            string
		replies         []adoptCoreReply
		expectedRepairs int
	}{
		{"the first proposal is good", []adoptCoreReply{{structuredOutput: adoptTestValidProposalText()}}, 0},
		{"the first proposal is broken", []adoptCoreReply{{structuredOutput: "not json"}, {structuredOutput: adoptTestValidProposalText()}}, 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newAdoptTestHarness(t)

			_, err := adoptTestInfer(t, harness, testCase.replies)

			if err != nil {
				t.Fatalf("expected the proposal to pass, got %v", err)
			}
			repairs := []types.RepairData{}
			for _, event := range harness.sink.Events {
				if event.Type != eventadapters.EventTypeRepair {
					continue
				}
				var repair types.RepairData
				if err := json.Unmarshal(event.Data, &repair); err != nil {
					t.Fatal(err)
				}
				repairs = append(repairs, repair)
			}
			if len(repairs) != testCase.expectedRepairs {
				t.Fatalf("expected %d repair events, got %+v", testCase.expectedRepairs, repairs)
			}
			if len(repairs) == 1 && (repairs[0].Attempt != 1 || !strings.HasPrefix(repairs[0].Cause, "script proposal: ")) {
				t.Errorf("expected the first repair with its cause, got %+v", repairs[0])
			}
		})
	}
}
