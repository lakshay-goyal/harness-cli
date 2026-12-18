package monitor_test

import (
	"errors"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// S08-018: the re-check of one claim sends one model_call, with the result error when the researcher failed or stopped.
func TestRecheckClaimsSendsOneModelCallForEveryClaim(t *testing.T) {
	testCases := []struct {
		name       string
		answer     claimRecheckCoreAnswer
		wantResult string
	}{
		{"the researcher answers", claimRecheckCoreAnswer{}, eventadapters.ModelCallResultOK},
		{"the researcher stops early", claimRecheckCoreAnswer{stopReason: coreadapters.StopReasonMaxTurns}, eventadapters.ModelCallResultError},
		{"the core fails", claimRecheckCoreAnswer{err: errors.New("the core is down")}, eventadapters.ModelCallResultError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			claims := []researchmodels.Claim{claimRecheckTestDueClaim("C7", claimRecheckTestOldText)}
			fixture := newClaimRecheckFixture(t, claims, nil)
			fixture.core.answers["C7"] = testCase.answer

			_, _ = claimRecheckRun(fixture, types.ClaimRecheckRequest{})

			modelCall := testutil.RequireOneModelCall(t, fixture.sink.Events, types.ModelRoleClaimRecheck, eventadapters.ModelProviderCore, testCase.wantResult)
			if modelCall.Model == "" {
				t.Errorf("expected the model that was asked, got %+v", modelCall)
			}
		})
	}
}
