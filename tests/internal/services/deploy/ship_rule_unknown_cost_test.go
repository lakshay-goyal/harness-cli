package deploy_test

import (
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/models/benchmodels"
)

// T7: a candidate with a cost nobody knows never looks cheaper than the baseline, so it must not ship.
func TestEvaluateShipRuleDoesNotTakeAnUnknownCostAsFree(t *testing.T) {
	testCases := []struct {
		name   string
		change func(headline *benchmodels.ScorecardHeadline)
	}{
		{name: "tokens without a price", change: func(headline *benchmodels.ScorecardHeadline) { headline.UnknownCostTokens = 5000 }},
		{name: "cost of an older Forge", change: func(headline *benchmodels.ScorecardHeadline) { headline.LegacyCostUSD = 1 }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := shipRuleTestHeadline()
			candidate.TotalCostUSD = 0
			candidate.MeanCostUSD = 0
			testCase.change(&candidate)

			outcome := deploy.EvaluateShipRule(shipRuleTestHeadline(), candidate)

			if outcome.Verdict != benchmodels.ABVerdictMustNotShip || len(outcome.Reasons) != 2 {
				t.Errorf("expected must-not-ship for both cost metrics, got %s %v", outcome.Verdict, outcome.Reasons)
			}
		})
	}
}
