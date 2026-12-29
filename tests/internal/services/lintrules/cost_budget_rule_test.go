package lintrules_test

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// costFakeProjector is a cost projector that returns a fixed answer and counts its calls.
type costFakeProjector struct {
	projection sharedmodels.CostProjection
	err        error
	callCount  int
	seenSpec   *designmodels.WorkflowSpec
	seenIntent *intakemodels.IntentContract
	// pricedModels are the models with a price; nil means that every model has one.
	pricedModels []string
}

// FindModelPrice finds a price for the models of the fake's list.
func (projector *costFakeProjector) FindModelPrice(model string) (types.ModelListPrice, bool) {
	isPriced := projector.pricedModels == nil || slices.Contains(projector.pricedModels, model)
	return types.ModelListPrice{Model: model}, isPriced
}

// ProjectMonthlyCost counts the call and returns the fixed answer.
func (projector *costFakeProjector) ProjectMonthlyCost(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (sharedmodels.CostProjection, error) {
	projector.callCount++
	projector.seenSpec = spec
	projector.seenIntent = intent
	return projector.projection, projector.err
}

// costBudgetIntent returns the job-search intent with the given monthly budget.
func costBudgetIntent(budget float64) *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Budget.LLMUSDPerMonth = budget
	return intent
}

// costBudgetSpec returns a daily scheduled spec with llm nodes of the given ids.
func costBudgetSpec(nodeIDs ...string) *designmodels.WorkflowSpec {
	spec := &designmodels.WorkflowSpec{Version: designmodels.CurrentWorkflowSpecVersion, ID: "cost-rule", Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *"}}
	for _, nodeID := range nodeIDs {
		spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: nodeID, Kind: designmodels.NodeKindLLM})
	}
	return spec
}

// costBudgetFinding builds one expected L0-08 finding.
func costBudgetFinding(severity string, nodeID string, path string, message string) designmodels.LintFinding {
	return designmodels.LintFinding{RuleID: "L0-08", Severity: severity, NodeID: nodeID, Path: path, Message: message}
}

// costBudgetCheck runs a rule and fails the test if it panics.
func costBudgetCheck(t *testing.T, rule types.Rule, input types.LintInput) []designmodels.LintFinding {
	t.Helper()

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("the rule panicked: %v", recovered)
		}
	}()
	return rule.Check(input)
}

// costBudgetExpect fails the test unless the findings are exactly the expected ones.
func costBudgetExpect(t *testing.T, expected []designmodels.LintFinding, actual []designmodels.LintFinding) {
	t.Helper()

	if len(expected) == 0 && len(actual) == 0 {
		return
	}
	if !reflect.DeepEqual(expected, actual) {
		t.Errorf("expected findings %+v, got %+v", expected, actual)
	}
}

// T13 (R14, R15, E26): a known cost is used as it is and the projector is never called.
func TestCostBudgetRuleUsesAKnownCostWithoutCallingTheProjector(t *testing.T) {
	projector := &costFakeProjector{}
	rule := lintrules.NewCostBudgetRule(projector)

	findings := costBudgetCheck(t, rule, types.LintInput{
		Spec: costBudgetSpec("draft"), Intent: costBudgetIntent(15), CostKnown: true, ProjectedMonthlyCostUSD: 5,
	})

	costBudgetExpect(t, nil, findings)
	if projector.callCount != 0 {
		t.Errorf("expected the projector never to be called, got %d calls", projector.callCount)
	}
	if rule.ID() != "L0-08" || lintrules.CostBudgetRuleID != "L0-08" || rule.Title() != "projected-cost-within-budget" {
		t.Errorf("unexpected id %q or title %q", rule.ID(), rule.Title())
	}
}

// T14 (R15, R16, E24, E25, E27, E28): unknown cost or budget gives exactly one error and stops.
func TestCostBudgetRuleFailsClosedWhenCostOrBudgetIsUnknown(t *testing.T) {
	unknownModelError := &sharederrors.ErrUnknownModelPrice{Model: "gpt-x", NodeID: "draft", KnownNames: []string{"claude-opus-5-5"}}
	budgetFinding := costBudgetFinding("error", "", "intent.budget.llm_usd_per_month",
		"cannot check the cost: the intent's monthly LLM budget must be a number above 0")
	testCases := []struct {
		name      string
		rule      types.Rule
		input     types.LintInput
		expected  designmodels.LintFinding
		wantCalls int
	}{
		{"intent nil", lintrules.NewCostBudgetRule(&costFakeProjector{}), types.LintInput{Spec: costBudgetSpec("a"), CostKnown: true, ProjectedMonthlyCostUSD: 1},
			costBudgetFinding("error", "", "intent", "cannot check the cost: intent.yaml is missing, so there is no budget"), 0},
		{"budget zero", lintrules.NewCostBudgetRule(&costFakeProjector{}), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(0)}, budgetFinding, 0},
		{"budget negative", lintrules.NewCostBudgetRule(&costFakeProjector{}), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(-1)}, budgetFinding, 0},
		{"budget NaN", lintrules.NewCostBudgetRule(&costFakeProjector{}), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(math.NaN())}, budgetFinding, 0},
		{"budget +Inf", lintrules.NewCostBudgetRule(&costFakeProjector{}), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(math.Inf(1))}, budgetFinding, 0},
		{"budget -Inf", lintrules.NewCostBudgetRule(&costFakeProjector{}), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(math.Inf(-1))}, budgetFinding, 0},
		{"no projector", lintrules.NewCostBudgetRule(nil), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)},
			costBudgetFinding("error", "", "spec", "cannot check the cost: no cost projector is configured"), 0},
		{"projector error", lintrules.NewCostBudgetRule(&costFakeProjector{err: unknownModelError}), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)},
			costBudgetFinding("error", "", "spec", "cannot check the cost: "+unknownModelError.Error()), 1},
		{"projected NaN", lintrules.NewCostBudgetRule(&costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: math.NaN()}}), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)},
			costBudgetFinding("error", "", "spec", "cannot check the cost: the projected cost is not a valid amount"), 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			findings := costBudgetCheck(t, testCase.rule, testCase.input)

			costBudgetExpect(t, []designmodels.LintFinding{testCase.expected}, findings)
		})
	}
}

// A manual or webhook trigger has no schedule, so the monthly cost cannot be projected. That is a warning, not an
// error: a run-on-demand workflow must still be designable. A known cost is still checked against the budget.
func TestCostBudgetRuleWarnsWithoutFailingWhenTheTriggerHasNoSchedule(t *testing.T) {
	testCases := []struct {
		name        string
		triggerType string
	}{
		{name: "manual trigger", triggerType: designmodels.SpecTriggerManual},
		{name: "webhook trigger", triggerType: designmodels.SpecTriggerWebhook},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projector := &costFakeProjector{err: sharederrors.NewErrCostNotProjectable("no schedule", nil)}
			spec := costBudgetSpec("draft")
			spec.Trigger = designmodels.SpecTrigger{Type: testCase.triggerType}

			findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(projector), types.LintInput{Spec: spec, Intent: costBudgetIntent(15)})

			expected := costBudgetFinding("warning", "", "trigger",
				"cost not checked against the budget: a \""+testCase.triggerType+"\" trigger has no schedule, so runs per month are unknown")
			costBudgetExpect(t, []designmodels.LintFinding{expected}, findings)
			if projector.callCount != 0 {
				t.Errorf("expected the projector not to be called, got %d calls", projector.callCount)
			}
		})
	}

	t.Run("known cost over budget is still an error", func(t *testing.T) {
		spec := costBudgetSpec("draft")
		spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}

		findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(nil), types.LintInput{Spec: spec, Intent: costBudgetIntent(15), CostKnown: true, ProjectedMonthlyCostUSD: 20})

		if len(findings) != 1 || findings[0].Severity != "error" {
			t.Errorf("expected one over-budget error, got %+v", findings)
		}
	})
}

// costBudgetNoPriceMessage is the text for a step whose model has no price.
func costBudgetNoPriceMessage(model string, nodeID string) string {
	return "Forge has no price for the model \"" + model + "\" of step " + nodeID +
		", so its cost is not checked; if the name is wrong, the step fails in its first run"
}

// CF-2: without a schedule nothing is priced, so a model without a price needs its own warning. It stays a warning,
// because a model that exists can have no price.
func TestCostBudgetRuleWarnsAboutAModelWithoutAPriceWhenTheTriggerHasNoSchedule(t *testing.T) {
	projector := &costFakeProjector{pricedModels: []string{"claude-opus-5-5"}}
	spec := &designmodels.WorkflowSpec{Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}, Nodes: []designmodels.SpecNode{
		{ID: "known", Kind: designmodels.NodeKindLLM, Model: "claude-opus-5-5"},
		{ID: "default", Kind: designmodels.NodeKindLLM},
		{ID: "invented", Kind: designmodels.NodeKindLLM, Block: "text.write", Model: "claude-opus-5-5", Settings: map[string]any{"model": "no/such-model"}},
		{ID: "agent", Kind: designmodels.NodeKindAgent, Model: "also/invented"},
		{ID: "code", Kind: designmodels.NodeKindTransform, Model: "never/called"},
	}}

	findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(projector), types.LintInput{Spec: spec, Intent: costBudgetIntent(15)})

	costBudgetExpect(t, []designmodels.LintFinding{
		costBudgetFinding("warning", "", "trigger",
			"cost not checked against the budget: a \"manual\" trigger has no schedule, so runs per month are unknown"),
		costBudgetFinding("warning", "invented", "nodes[2]",
			costBudgetNoPriceMessage("no/such-model", "invented")),
		costBudgetFinding("warning", "agent", "nodes[3]",
			costBudgetNoPriceMessage("also/invented", "agent")),
	}, findings)
}

// CF-2: a model without a price is a warning for a scheduled workflow too, wherever the step names it. The other steps
// are still checked against the budget.
func TestCostBudgetRuleWarnsAboutAModelWithoutAPriceAndStillChecksTheOtherSteps(t *testing.T) {
	newSpec := func() *designmodels.WorkflowSpec {
		spec := costBudgetSpec("in-settings", "on-step", "priced")
		spec.Nodes[0].Block, spec.Nodes[0].Settings = "text.write", map[string]any{"model": "openrouter/auto"}
		spec.Nodes[1].Model = "qwen/unlisted"
		spec.Nodes[2].Model = "claude-opus-5-5"
		return spec
	}
	warnings := []designmodels.LintFinding{
		costBudgetFinding("warning", "in-settings", "nodes[0]", costBudgetNoPriceMessage("openrouter/auto", "in-settings")),
		costBudgetFinding("warning", "on-step", "nodes[1]", costBudgetNoPriceMessage("qwen/unlisted", "on-step")),
	}
	check := func(projection sharedmodels.CostProjection) []designmodels.LintFinding {
		projector := &costFakeProjector{pricedModels: []string{"claude-opus-5-5"}, projection: projection}
		spec := newSpec()

		findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(projector), types.LintInput{Spec: spec, Intent: costBudgetIntent(15)})

		if projector.callCount != 1 || len(projector.seenSpec.Nodes) != 1 || projector.seenSpec.Nodes[0].ID != "priced" {
			t.Errorf("expected one projection of the priced step only, got %d calls with %+v", projector.callCount, projector.seenSpec)
		}
		if !reflect.DeepEqual(spec, newSpec()) {
			t.Errorf("the rule changed its input: %+v", spec)
		}
		return findings
	}

	costBudgetExpect(t, warnings, check(sharedmodels.CostProjection{TotalUSDPerMonth: 5}))
	costBudgetExpect(t, append(slices.Clone(warnings), costBudgetFinding("error", "priced", "nodes[2]",
		"projected cost $20.00 per month is over the budget of $15.00 (most expensive node: priced at $20.00)")),
		check(sharedmodels.CostProjection{TotalUSDPerMonth: 20, PerNode: map[string]float64{"priced": 20}}))
}

// CF-1: no model has the name tier:smart, so it stays an error of the step, with and without a schedule.
func TestCostBudgetRuleRefusesAnUnknownShortModelName(t *testing.T) {
	for _, triggerType := range []string{designmodels.SpecTriggerSchedule, designmodels.SpecTriggerManual} {
		t.Run(triggerType, func(t *testing.T) {
			spec := costBudgetSpec("draft")
			spec.Trigger.Type = triggerType
			spec.Nodes[0].Model = "tier:smart"

			findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(&costFakeProjector{pricedModels: []string{}}), types.LintInput{Spec: spec, Intent: costBudgetIntent(15)})

			expected := costBudgetFinding("error", "draft", "nodes[0]",
				"step draft: \"tier:smart\" is not a short model name Forge knows (known: tier:fast)")
			if !slices.Contains(findings, expected) {
				t.Errorf("expected %+v, got %+v", expected, findings)
			}
		})
	}
}

// T15 (R17, R20, E29, E30, E34): over budget in cents is an error at the most expensive node.
func TestCostBudgetRuleReportsAnOverBudgetSpecAtItsMostExpensiveNode(t *testing.T) {
	t.Run("a tie goes to the smaller id", func(t *testing.T) {
		projector := &costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 80, PerNode: map[string]float64{"b": 40, "a": 40}}}
		spec := costBudgetSpec("b", "a")

		findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(projector), types.LintInput{Spec: spec, Intent: costBudgetIntent(15)})

		costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", "a", "nodes[1]",
			"projected cost $80.00 per month is over the budget of $15.00 (most expensive node: a at $40.00)")}, findings)
		if projector.callCount != 1 || projector.seenSpec != spec {
			t.Errorf("expected one call with the input spec, got %d calls", projector.callCount)
		}
	})
	t.Run("15.004 passes and 15.006 fails (whole cents)", func(t *testing.T) {
		passing := &costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 15.004, PerNode: map[string]float64{"a": 15.004}}}
		failing := &costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 15.006, PerNode: map[string]float64{"a": 15.006}}}

		passFindings := costBudgetCheck(t, lintrules.NewCostBudgetRule(passing), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)})
		failFindings := costBudgetCheck(t, lintrules.NewCostBudgetRule(failing), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)})

		for _, finding := range passFindings {
			if finding.Severity == "error" {
				t.Errorf("expected no error for 15.004, got %+v", passFindings)
			}
		}
		costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", "a", "nodes[0]",
			"projected cost $15.01 per month is over the budget of $15.00 (most expensive node: a at $15.01)")}, failFindings)
	})
	t.Run("a hostile node id is quoted", func(t *testing.T) {
		hostileID := "a\x1bb"
		projector := &costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 20, PerNode: map[string]float64{hostileID: 20}}}

		findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(projector), types.LintInput{Spec: costBudgetSpec(hostileID), Intent: costBudgetIntent(15)})

		expectedMessage := "projected cost $20.00 per month is over the budget of $15.00 (most expensive node: " + strconv.Quote(hostileID) + " at $20.00)"
		costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", hostileID, "nodes[0]", expectedMessage)}, findings)
	})
	t.Run("a known cost names no node", func(t *testing.T) {
		findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(nil), types.LintInput{
			Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15), CostKnown: true, ProjectedMonthlyCostUSD: 20,
		})

		costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", "", "budget",
			"projected cost $20.00 per month is over the budget of $15.00")}, findings)
	})
}

// T16 (R18, E31, E32, E33): a warning above 80% of the budget, a stale-price warning, and no change to the input.
func TestCostBudgetRuleWarnsNearTheBudgetAndOnStalePrices(t *testing.T) {
	staleMessage := "the price table is from 2026-11-03, more than 365 days ago; re-check the prices"
	nearBudgetMessage := "projected cost $12.50 per month is over 80% of the budget of $15.00"
	check := func(projection sharedmodels.CostProjection) []designmodels.LintFinding {
		rule := lintrules.NewCostBudgetRule(&costFakeProjector{projection: projection})
		return costBudgetCheck(t, rule, types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)})
	}

	costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("warning", "", "budget", nearBudgetMessage)},
		check(sharedmodels.CostProjection{TotalUSDPerMonth: 12.50}))
	costBudgetExpect(t, nil, check(sharedmodels.CostProjection{TotalUSDPerMonth: 12.00}))
	costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("warning", "", "budget", staleMessage)},
		check(sharedmodels.CostProjection{TotalUSDPerMonth: 5, PricesStale: true, PricesAsOf: "2026-11-03"}))
	costBudgetExpect(t, []designmodels.LintFinding{
		costBudgetFinding("warning", "", "budget", nearBudgetMessage),
		costBudgetFinding("warning", "", "budget", staleMessage),
	}, check(sharedmodels.CostProjection{TotalUSDPerMonth: 12.50, PricesStale: true, PricesAsOf: "2026-11-03"}))

	input := types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)}
	snapshot := types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)}
	rule := lintrules.NewCostBudgetRule(&costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 12.50}})
	first := costBudgetCheck(t, rule, input)
	second := costBudgetCheck(t, rule, input)
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(input, snapshot) {
		t.Errorf("expected the same findings twice and an unchanged input, got %+v and %+v", first, second)
	}
}

// T42 (R15, R16, E35): a known cost that is NaN, negative or infinite is not a valid amount.
func TestCostBudgetRuleRejectsAnInvalidKnownCost(t *testing.T) {
	for _, value := range []float64{math.NaN(), -1, math.Inf(1), math.Inf(-1)} {
		findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(nil), types.LintInput{
			Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15), CostKnown: true, ProjectedMonthlyCostUSD: value,
		})

		costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", "", "spec", "cannot check the cost: the projected cost is not a valid amount")}, findings)
	}
}

// T43 (R17, R18, E36): a budget that rounds to 0 cents passes only a cost that rounds to 0 cents.
func TestCostBudgetRuleComparesTinyBudgetsInWholeCents(t *testing.T) {
	checkCost := func(cost float64) []designmodels.LintFinding {
		return costBudgetCheck(t, lintrules.NewCostBudgetRule(nil), types.LintInput{
			Spec: costBudgetSpec("a"), Intent: costBudgetIntent(0.004), CostKnown: true, ProjectedMonthlyCostUSD: cost,
		})
	}

	costBudgetExpect(t, nil, checkCost(0))
	overFindings := checkCost(0.006)
	if len(overFindings) != 1 || overFindings[0].Severity != "error" {
		t.Errorf("expected one error for 0.006 against 0.004, got %+v", overFindings)
	}
}

// T44 (R18, E37): the 80% line is exact, so a cost on the line never warns, whatever float rounding says.
func TestCostBudgetRuleDoesNotWarnExactlyAtEightyPercent(t *testing.T) {
	testCases := []struct{ budget, cost float64 }{{15, 12.00}, {1.5, 1.20}, {7.35, 5.88}, {0.35, 0.28}, {3, 2.4}, {0.15, 0.12}}

	for _, testCase := range testCases {
		findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(nil), types.LintInput{
			Spec: costBudgetSpec("a"), Intent: costBudgetIntent(testCase.budget), CostKnown: true, ProjectedMonthlyCostUSD: testCase.cost,
		})

		if len(findings) != 0 {
			t.Errorf("budget %v cost %v: expected no finding, got %+v", testCase.budget, testCase.cost, findings)
		}
	}
	findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(nil), types.LintInput{
		Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15), CostKnown: true, ProjectedMonthlyCostUSD: 12.01,
	})
	if len(findings) != 1 || findings[0].Severity != "warning" {
		t.Errorf("expected one warning for 12.01 of 15, got %+v", findings)
	}
}

// T45 (R17, E38): over budget with no per-node costs names no node and points at the budget.
func TestCostBudgetRuleNamesNoNodeWhenThereAreNoNodeCosts(t *testing.T) {
	projector := &costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 20, PerNode: map[string]float64{}}}

	findings := costBudgetCheck(t, lintrules.NewCostBudgetRule(projector), types.LintInput{Spec: costBudgetSpec("a"), Intent: costBudgetIntent(15)})

	costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", "", "budget",
		"projected cost $20.00 per month is over the budget of $15.00")}, findings)
}

// T46 (R17, E39): the path is the first node with that id, or "nodes" when the spec has no such node.
func TestCostBudgetRuleFindsTheFirstNodeWithTheMostExpensiveID(t *testing.T) {
	duplicated := &costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 20, PerNode: map[string]float64{"a": 20}}}
	missing := &costFakeProjector{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 20, PerNode: map[string]float64{"ghost": 20}}}
	message := func(nodeID string) string {
		return "projected cost $20.00 per month is over the budget of $15.00 (most expensive node: " + nodeID + " at $20.00)"
	}

	duplicatedFindings := costBudgetCheck(t, lintrules.NewCostBudgetRule(duplicated), types.LintInput{Spec: costBudgetSpec("x", "a", "a"), Intent: costBudgetIntent(15)})
	missingFindings := costBudgetCheck(t, lintrules.NewCostBudgetRule(missing), types.LintInput{Spec: costBudgetSpec("x"), Intent: costBudgetIntent(15)})

	costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", "a", "nodes[1]", message("a"))}, duplicatedFindings)
	costBudgetExpect(t, []designmodels.LintFinding{costBudgetFinding("error", "ghost", "nodes", message("ghost"))}, missingFindings)
}
