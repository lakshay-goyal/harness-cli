package app_test

import (
	"testing"
	"time"

	app "harness_cli/internal/app"

	"harness_cli/internal/assets"
	"harness_cli/internal/services/shared"
)

// T27 (E29, R02, D02), S28 T11 (R02, D01, E15, E16) and S07-052: newLintRules lists the L0 rules in rule-id order.
func TestNewLintRulesListsTheElevenRulesInRuleIdOrder(t *testing.T) {
	costService, err := shared.NewCostService(assets.ModelPricesJSON, time.Now)
	if err != nil {
		t.Fatalf("could not build the cost service: %v", err)
	}

	rules := app.NewLintRules(costService, shared.NewSecretScanner(), nil)

	expectedIDs := []string{"L0-01", "L0-02", "L0-03", "L0-04", "L0-05", "L0-06", "L0-07", "L0-08", "L0-09", "L0-10", "L0-11", "L0-12", "L0-13", "L0-14", "L0-15", "L0-16", "L0-17", "L0-18"}
	if len(rules) != len(expectedIDs) {
		t.Fatalf("expected %d rules, got %d", len(expectedIDs), len(rules))
	}
	for index, expectedID := range expectedIDs {
		if rules[index].ID() != expectedID {
			t.Errorf("rule %d: expected %s, got %s", index, expectedID, rules[index].ID())
		}
	}
}
