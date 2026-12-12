package lintrules

import (
	"fmt"
	"math"
	"sort"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// CostBudgetRuleID is the id of the rule that checks the projected monthly cost against the budget.
const CostBudgetRuleID = "L0-08"

// costBudgetRuleTitle is the short name of L0-08.
const costBudgetRuleTitle = "projected-cost-within-budget"

// costBudgetWarningPercent is the share of the budget above which the rule warns.
const costBudgetWarningPercent = 80

// costBudgetRecheckDays is the re-check period of the price table, shown in the stale-price warning.
const costBudgetRecheckDays = 365

// maxCostBudgetCents keeps whole-cent maths far away from int64 overflow.
const maxCostBudgetCents = math.MaxInt64 / 1000

// MonthlyCostProjector projects a spec's monthly run cost. services.CostService satisfies it.
type MonthlyCostProjector interface {
	ProjectMonthlyCost(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (sharedmodels.CostProjection, error)
}

// costBudgetRule is L0-08: the projected monthly cost stays within the intent's budget (PRD §10.1).
type costBudgetRule struct {
	projector MonthlyCostProjector
}

// NewCostBudgetRule returns rule L0-08. A nil projector makes every check fail closed unless CostKnown is set.
func NewCostBudgetRule(projector MonthlyCostProjector) Rule {
	return costBudgetRule{projector: projector}
}

// ID returns "L0-08".
func (rule costBudgetRule) ID() string { return CostBudgetRuleID }

// Title returns "projected-cost-within-budget".
func (rule costBudgetRule) Title() string { return costBudgetRuleTitle }

// Check compares the projected monthly cost with the budget. Anything unknown is an error (fail closed), except
// a trigger that has no schedule: a run-on-demand workflow cannot be projected, so it gets a warning instead.
func (rule costBudgetRule) Check(input LintInput) []designmodels.LintFinding {
	// 1. There must be an intent with a usable budget.
	if finding, found := checkCostBudgetIntent(input.Intent); found {
		return []designmodels.LintFinding{finding}
	}
	// 2. A manual or webhook trigger without a known cost cannot be projected: warn and stop.
	if finding, found := checkTriggerHasNoSchedule(input); found {
		return []designmodels.LintFinding{finding}
	}
	// 3. Get the projection: the known cost, or ask the projector once.
	projection, finding, found := rule.findProjection(input)
	if found {
		return []designmodels.LintFinding{finding}
	}
	// 4. The projected cost must be a real amount.
	if finding, found := checkProjectedCostIsValid(projection); found {
		return []designmodels.LintFinding{finding}
	}
	// 5. Compare in whole cents: error over budget, warning near it, then the stale-price warning.
	findings := compareCostWithBudget(input, projection, !input.CostKnown)
	if projection.PricesStale {
		findings = append(findings, stalePriceWarning(projection))
	}
	return findings
}

// checkProjectedCostIsValid returns an error finding when the projected cost is NaN, infinite or negative.
func checkProjectedCostIsValid(projection sharedmodels.CostProjection) (designmodels.LintFinding, bool) {
	total := projection.TotalUSDPerMonth
	if math.IsNaN(total) || math.IsInf(total, 0) || total < 0 {
		return costBudgetError("", "spec", "cannot check the cost: the projected cost is not a valid amount"), true
	}
	return designmodels.LintFinding{}, false
}

// stalePriceWarning builds the warning that the price table is old.
func stalePriceWarning(projection sharedmodels.CostProjection) designmodels.LintFinding {
	message := fmt.Sprintf("the price table is from %s, more than %d days ago; re-check the prices", projection.PricesAsOf, costBudgetRecheckDays)
	return newLintFinding(CostBudgetRuleID, designmodels.LintSeverityWarning, "", "budget", message)
}

// checkCostBudgetIntent returns an error finding when the intent is missing or its budget is not a number above 0.
func checkCostBudgetIntent(intent *intakemodels.IntentContract) (designmodels.LintFinding, bool) {
	if intent == nil {
		return costBudgetError("", "intent", "cannot check the cost: intent.yaml is missing, so there is no budget"), true
	}
	budget := intent.Budget.LLMUSDPerMonth
	if math.IsNaN(budget) || math.IsInf(budget, 0) || budget <= 0 {
		message := "cannot check the cost: the intent's monthly LLM budget must be a number above 0"
		return costBudgetError("", "intent.budget.llm_usd_per_month", message), true
	}
	return designmodels.LintFinding{}, false
}

// checkTriggerHasNoSchedule returns a warning when the cost is unknown and the trigger is manual or a webhook,
// because such a workflow has no runs per month to project. A known cost is still checked.
func checkTriggerHasNoSchedule(input LintInput) (designmodels.LintFinding, bool) {
	if input.CostKnown || input.Spec == nil {
		return designmodels.LintFinding{}, false
	}
	triggerType := input.Spec.Trigger.Type
	if triggerType != designmodels.SpecTriggerManual && triggerType != designmodels.SpecTriggerWebhook {
		return designmodels.LintFinding{}, false
	}
	message := fmt.Sprintf("cost not checked against the budget: a %q trigger has no schedule, so runs per month are unknown", triggerType)
	return newLintFinding(CostBudgetRuleID, designmodels.LintSeverityWarning, "", "trigger", message), true
}

// findProjection returns the projection to judge. When it cannot, it returns an error finding and true.
func (rule costBudgetRule) findProjection(input LintInput) (sharedmodels.CostProjection, designmodels.LintFinding, bool) {
	if input.CostKnown {
		return sharedmodels.CostProjection{TotalUSDPerMonth: input.ProjectedMonthlyCostUSD}, designmodels.LintFinding{}, false
	}
	if rule.projector == nil {
		finding := costBudgetError("", "spec", "cannot check the cost: no cost projector is configured")
		return sharedmodels.CostProjection{}, finding, true
	}
	projection, err := rule.projector.ProjectMonthlyCost(input.Spec, input.Intent)
	if err != nil {
		return sharedmodels.CostProjection{}, costBudgetError("", "spec", "cannot check the cost: "+err.Error()), true
	}
	return projection, designmodels.LintFinding{}, false
}

// compareCostWithBudget returns the over-budget error or the near-budget warning, or nothing.
func compareCostWithBudget(input LintInput, projection sharedmodels.CostProjection, projectorRan bool) []designmodels.LintFinding {
	costCents := toCents(projection.TotalUSDPerMonth)
	budgetCents := toCents(input.Intent.Budget.LLMUSDPerMonth)
	costText := formatUSD(projection.TotalUSDPerMonth)
	budgetText := formatUSD(input.Intent.Budget.LLMUSDPerMonth)

	if costCents > budgetCents {
		message := fmt.Sprintf("projected cost %s per month is over the budget of %s", costText, budgetText)
		nodeID, hasNode := mostExpensiveNode(projection.PerNode)
		if !projectorRan || !hasNode {
			return []designmodels.LintFinding{costBudgetError("", "budget", message)}
		}
		message += fmt.Sprintf(" (most expensive node: %s at %s)", DisplayName(nodeID), formatUSD(projection.PerNode[nodeID]))
		return []designmodels.LintFinding{costBudgetError(nodeID, costNodePath(input.Spec, nodeID), message)}
	}
	if costCents*100 > budgetCents*costBudgetWarningPercent {
		message := fmt.Sprintf("projected cost %s per month is over %d%% of the budget of %s", costText, costBudgetWarningPercent, budgetText)
		return []designmodels.LintFinding{newLintFinding(CostBudgetRuleID, designmodels.LintSeverityWarning, "", "budget", message)}
	}
	return nil
}

// costBudgetError builds one L0-08 error finding.
func costBudgetError(nodeID string, path string, message string) designmodels.LintFinding {
	return newLintFinding(CostBudgetRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// toCents turns USD into whole cents, rounded, and never larger than maxCostBudgetCents.
func toCents(valueUSD float64) int64 {
	cents := math.Round(valueUSD * 100)
	if cents > float64(maxCostBudgetCents) {
		return maxCostBudgetCents
	}
	return int64(cents)
}

// formatUSD writes an amount as "$12.50".
func formatUSD(valueUSD float64) string {
	return fmt.Sprintf("$%.2f", valueUSD)
}

// mostExpensiveNode returns the id with the highest cost (a tie goes to the smaller id), or false for an empty map.
func mostExpensiveNode(perNode map[string]float64) (string, bool) {
	nodeIDs := make([]string, 0, len(perNode))
	for nodeID := range perNode {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Strings(nodeIDs)
	if len(nodeIDs) == 0 {
		return "", false
	}
	bestID := nodeIDs[0]
	for _, nodeID := range nodeIDs[1:] {
		if perNode[nodeID] > perNode[bestID] {
			bestID = nodeID
		}
	}
	return bestID, true
}

// costNodePath is "nodes[i]" of the first node with that id, else "nodes".
func costNodePath(spec *designmodels.WorkflowSpec, nodeID string) string {
	if spec == nil {
		return "nodes"
	}
	for index, node := range spec.Nodes {
		if node.ID == nodeID {
			return nodePath(index)
		}
	}
	return "nodes"
}
