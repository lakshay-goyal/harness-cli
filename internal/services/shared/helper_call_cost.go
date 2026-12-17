package shared

import "harness_cli/internal/types"

// This file takes the real costs of helper calls into a run. A helper call is one the Agent SDK makes on its own, such as
// reading a web page. Its tokens are in the session totals, but no answer names its cost. Forge asks OpenRouter for it
// (run_usage_pricer.go). A cost that was not found, or does not fit the run, is left out and stays an estimate.

// usableHelperCosts returns the real costs of helper calls, without a missing cost of 0. It returns none when they have
// more tokens than the run used next to its main loop: then they count something twice, and an estimate is safer.
func (service *runCostService) usableHelperCosts(helperCosts []types.ReportedCost, runModels []types.SessionModelUsage, mainLoopCost *types.ReportedCost) []types.ReportedCost {
	usableCosts := []types.ReportedCost{}
	helperTokens := map[string]types.SessionModelUsage{}
	for _, helperCost := range helperCosts {
		if service.usableReportedCost(&helperCost) != nil {
			usableCosts = append(usableCosts, helperCost)
			helperTokens[helperCost.Model] = sumTokens(helperTokens[helperCost.Model], reportedModelOf(helperCost))
		}
	}
	for model, tokens := range helperTokens {
		if !hasRoomFor(runModels, mainLoopCost, model, tokens) {
			return nil
		}
	}
	return usableCosts
}

// hasRoomFor reports whether the run used at least the given tokens of the model next to its main loop.
func hasRoomFor(runModels []types.SessionModelUsage, mainLoopCost *types.ReportedCost, model string, tokens types.SessionModelUsage) bool {
	for _, runModel := range runModels {
		if isSameModel(runModel.Model, model) {
			return !hasSmallerTotal(withoutReportedTokens(runModel, mainLoopCost), tokens)
		}
	}
	return false
}

// withHelperTokensOfAnEarlyEnd adds the tokens of the helper calls to a run that ended early. Without session totals its
// usage has only the main loop. Helper calls on another model are left out; the cost is an estimate anyway.
func withHelperTokensOfAnEarlyEnd(usage types.Usage) types.Usage {
	if len(usage.SessionModels) > 0 {
		return usage
	}
	for _, helperCost := range usage.HelperCosts {
		if isSameModel(helperCost.Model, countedModelOf(usage).Model) {
			usage.InputTokens += helperCost.InputTokens
			usage.OutputTokens += helperCost.OutputTokens
			usage.CacheReadTokens += helperCost.CacheReadTokens
		}
	}
	return usage
}
