package research_test

import (
	"errors"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// S08-018: the gap analysis sends one model_call, with the result error when the call failed or stopped early.
func TestAnalyzeGapsSendsOneModelCall(t *testing.T) {
	testCases := []struct {
		name       string
		change     func(core *fakeGapCoreAdapter)
		wantResult string
	}{
		{"the call works", func(*fakeGapCoreAdapter) {}, eventadapters.ModelCallResultOK},
		{"the call fails", func(core *fakeGapCoreAdapter) { core.err = errors.New("the core is down") }, eventadapters.ModelCallResultError},
		{"the call stops early", func(core *fakeGapCoreAdapter) { core.result.StopReason = coreadapters.StopReasonMaxTurns }, eventadapters.ModelCallResultError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newGapTestHarness(t, gapTestOptions{})
			harness.seedVerifiedClaims(t, "C1", "C2")
			harness.core.result.Usage = types.Usage{Model: "researcher-model", InputTokens: 70, OutputTokens: 7}
			testCase.change(harness.core)

			_, _ = harness.analyze()

			modelCall := testutil.RequireOneModelCall(t, harness.sink.Events, types.ModelRoleGapAnalysis, eventadapters.ModelProviderCore, testCase.wantResult)
			if testCase.name != "the call fails" && (modelCall.Model == "" || modelCall.InputTokens != 70 || modelCall.OutputTokens != 7) {
				t.Errorf("expected the model and its tokens, got %+v", modelCall)
			}
		})
	}
}
