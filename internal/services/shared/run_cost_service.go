package shared

import (
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

type runCostService struct {
	costService types.CostService
}

// NewRunCostService builds the one place that turns the tokens of an agent run into US dollars.
func NewRunCostService(costService types.CostService) types.RunCostService {
	return &runCostService{costService: costService}
}

// PriceRun works out the cost of one run and of its whole session. The cost OpenRouter named in its answers is used as
// it is; only the tokens it named no cost for are priced with the list. The Agent SDK's own cost figure is never used:
// it has Claude prices only, and it adds up over a resumed session.
func (service *runCostService) PriceRun(usage types.Usage, savedRecord *types.SessionRecord) types.Usage {
	// 1. Find the tokens per model of this run alone, and the cost of the session before this run.
	usage = withHelperTokensOfAnEarlyEnd(usage)
	runModels := runModelsOf(usage, savedRecord)
	earlierCostUSD, earlierCostSource := service.earlierSessionCost(usage, runModels, savedRecord)

	// 2. A record of an older Forge after several runs cannot be subtracted, so the run is unknown too.
	if len(usage.SessionModels) > 0 && recordMissesEarlierRuns(savedRecord) {
		return usageWithUnknownCost(usage, runModels)
	}

	// 3. Price the run. One model without a price, or a run without any token, makes the whole cost unknown.
	mainLoopCost := service.usableReportedCost(usage.ReportedCost)
	helperCosts := service.usableHelperCosts(usage.HelperCosts, runModels, mainLoopCost)
	runCostUSD, costSource := service.priceRunModels(runModels, mainLoopCost, helperCosts)
	if costSource == types.CostSourceUnknown {
		return usageWithUnknownCost(usage, runModels)
	}

	// 4. The sum is an estimate when a cost is missing in it: of a call that was still running when the run ended early
	// (such a run reports no totals), or of a helper call that was seen (D98).
	costIsMissing := len(usage.SessionModels) == 0 || len(helperCosts) < len(usage.HelperCalls) || usage.HasUnreadableHelperCalls
	if costIsMissing && costSource == types.CostSourceOpenRouterCost {
		costSource = types.CostSourceOpenRouterListPrice
	}

	// 5. Fill in the cost of the run. The session total is only as good as its weakest run.
	usage.CostUSD = runCostUSD
	usage.CostSource = costSource
	usage.SessionCostSource = weakestCostSource(earlierCostSource, costSource)
	usage.SessionCostUSD = 0
	if usage.SessionCostSource != types.CostSourceUnknown {
		usage.SessionCostUSD = earlierCostUSD + runCostUSD
	}
	return usage
}

// usageWithUnknownCost returns the usage without any cost, and with the tokens of this run that nobody can price.
func usageWithUnknownCost(usage types.Usage, runModels []types.SessionModelUsage) types.Usage {
	usage.CostUSD = 0
	usage.SessionCostUSD = 0
	usage.CostSource = types.CostSourceUnknown
	usage.SessionCostSource = types.CostSourceUnknown
	usage.UnknownCostTokens = 0
	for _, runModel := range runModels {
		usage.UnknownCostTokens += sessionModelTokens(runModel)
	}
	usage.UnknownCostTokensKnown = true
	return usage
}

// weakestCostSource returns the source of a sum of two costs. A blank source belongs to a part without any cost.
func weakestCostSource(firstSource string, secondSource string) string {
	sourcesFromWeakest := []string{
		types.CostSourceUnknown, types.CostSourceLegacySDK, types.CostSourceClaudeListPrice, types.CostSourceOpenRouterListPrice,
		types.CostSourceOpenRouterCost,
	}
	for _, costSource := range sourcesFromWeakest {
		if firstSource == costSource || secondSource == costSource {
			return costSource
		}
	}
	return ""
}

// earlierSessionCost returns what the session cost before this run, and where that number comes from: the saved session
// cost, or the list price of the earlier tokens when the record has none. The source is blank for a new session.
func (service *runCostService) earlierSessionCost(usage types.Usage, runModels []types.SessionModelUsage, savedRecord *types.SessionRecord) (float64, string) {
	if savedRecord != nil && savedRecord.SessionCostSource != "" {
		return savedRecord.SessionCostUSD, savedRecord.SessionCostSource
	}
	if recordMissesEarlierRuns(savedRecord) {
		return 0, types.CostSourceUnknown
	}
	earlierModels := earlierModelsOf(usage, runModels, savedRecord)
	if len(earlierModels) == 0 {
		return 0, ""
	}
	if savedRecord != nil && savedRecord.SessionCostUSD > 0 {
		return savedRecord.SessionCostUSD, types.CostSourceOpenRouterListPrice // an older record: take it as an estimate
	}
	return service.priceRunModels(earlierModels, nil, nil)
}

// recordMissesEarlierRuns reports whether the record is one of an older Forge after several runs. It holds the usage of
// its latest run only, so the earlier runs cannot be told apart and the session cost is unknown.
func recordMissesEarlierRuns(savedRecord *types.SessionRecord) bool {
	if savedRecord == nil || len(savedRecord.SessionModels) > 0 || savedRecord.SessionCostUSD > 0 {
		return false
	}
	return savedRecord.RunCount > 1
}

// usableReportedCost returns the reported cost, or nil when it is 0 for a model that is not free: then the provider
// just did not name the cost.
func (service *runCostService) usableReportedCost(reportedCost *types.ReportedCost) *types.ReportedCost {
	if reportedCost == nil || reportedCost.CostUSD > 0 {
		return reportedCost
	}
	price, found := service.costService.FindModelPrice(reportedCost.Model)
	if !found || HighestPriceOf(price) > 0 {
		return nil
	}
	return reportedCost
}

// earlierModelsOf returns the tokens per model that the session had before this run, without models that had none.
func earlierModelsOf(usage types.Usage, runModels []types.SessionModelUsage, savedRecord *types.SessionRecord) []types.SessionModelUsage {
	candidates := []types.SessionModelUsage{}
	if len(usage.SessionModels) == 0 {
		candidates = savedModelsOf(savedRecord)
	}
	for index, sessionModel := range usage.SessionModels {
		candidates = append(candidates, subtractTokens(sessionModel, runModels[index]))
	}
	earlierModels := []types.SessionModelUsage{}
	for _, candidate := range candidates {
		if sessionModelTokens(candidate) > 0 {
			earlierModels = append(earlierModels, candidate)
		}
	}
	return earlierModels
}

// runModelsOf returns the tokens per model of this run alone. The SDK gives totals of the whole session, so the totals
// saved after the previous run are subtracted. Without session totals the usage itself is this run.
func runModelsOf(usage types.Usage, savedRecord *types.SessionRecord) []types.SessionModelUsage {
	if len(usage.SessionModels) == 0 {
		return []types.SessionModelUsage{countedModelOf(usage)}
	}
	savedModels := savedModelsOf(savedRecord)
	runModels := []types.SessionModelUsage{}
	for _, sessionModel := range usage.SessionModels {
		runModels = append(runModels, subtractSavedTokens(sessionModel, savedModels))
	}
	return runModels
}

// countedModelOf returns the tokens counted in a run that ended early, under the model id the sidecar used.
func countedModelOf(usage types.Usage) types.SessionModelUsage {
	countedModel := sessionModelOfUsage(usage)
	if usage.ReportedCost != nil {
		countedModel.Model = usage.ReportedCost.Model
	}
	return countedModel
}

// savedModelsOf returns the totals saved with the session, or none for a new session. A record saved without totals
// (by an older Forge) still holds the usage of its latest run, which is the only part known to be counted already.
func savedModelsOf(savedRecord *types.SessionRecord) []types.SessionModelUsage {
	if savedRecord == nil {
		return nil
	}
	if len(savedRecord.SessionModels) > 0 {
		return savedRecord.SessionModels
	}
	return []types.SessionModelUsage{sessionModelOfUsage(savedRecord.Usage)}
}

// subtractSavedTokens returns the tokens the model used since the saved totals. A total smaller than the saved one means
// the session started counting again, so it is taken whole.
func subtractSavedTokens(sessionModel types.SessionModelUsage, savedModels []types.SessionModelUsage) types.SessionModelUsage {
	for _, savedModel := range savedModels {
		if !isSameModel(savedModel.Model, sessionModel.Model) {
			continue
		}
		if hasSmallerTotal(sessionModel, savedModel) {
			return sessionModel
		}
		return subtractTokens(sessionModel, savedModel)
	}
	return sessionModel
}

// subtractTokens returns the tokens of the model without the given part. No count becomes negative.
func subtractTokens(model types.SessionModelUsage, part types.SessionModelUsage) types.SessionModelUsage {
	model.InputTokens = max(0, model.InputTokens-part.InputTokens)
	model.OutputTokens = max(0, model.OutputTokens-part.OutputTokens)
	model.ThinkingTokens = max(0, model.ThinkingTokens-part.ThinkingTokens)
	model.CacheReadTokens = max(0, model.CacheReadTokens-part.CacheReadTokens)
	model.CacheWriteTokens = max(0, model.CacheWriteTokens-part.CacheWriteTokens)
	model.WebSearchRequests = max(0, model.WebSearchRequests-part.WebSearchRequests)
	return model
}

// isSameModel reports whether two ids name the same model: claude-opus-5-5 is anthropic/claude-opus-5.5.
func isSameModel(firstModel string, secondModel string) bool {
	return openrouteradapters.ToOpenRouterModel(firstModel) == openrouteradapters.ToOpenRouterModel(secondModel)
}

// hasSmallerTotal reports whether any token total is smaller than the other one.
func hasSmallerTotal(sessionModel types.SessionModelUsage, savedModel types.SessionModelUsage) bool {
	return sessionModel.InputTokens < savedModel.InputTokens ||
		sessionModel.OutputTokens < savedModel.OutputTokens ||
		sessionModel.CacheReadTokens < savedModel.CacheReadTokens ||
		sessionModel.CacheWriteTokens < savedModel.CacheWriteTokens
}

// priceRunModels adds up the real costs and the price of every token they do not cover, and says where the cost comes
// from. The source is "unknown" when such tokens have no price, when there are no tokens at all, or when the reported
// cost does not fit the models.
func (service *runCostService) priceRunModels(models []types.SessionModelUsage, mainLoopCost *types.ReportedCost, helperCosts []types.ReportedCost) (float64, string) {
	if mainLoopUsedTwoModels(models, mainLoopCost) {
		return 0, types.CostSourceUnknown
	}
	// 1. Add the real costs.
	realCosts := helperCosts
	if mainLoopCost != nil {
		realCosts = append([]types.ReportedCost{*mainLoopCost}, helperCosts...)
	}
	totalUSD := 0.0
	costSource := types.CostSourceUnknown
	for _, realCost := range realCosts {
		totalUSD += realCost.CostUSD
		costSource = types.CostSourceOpenRouterCost
	}
	// 2. Add an estimate for the tokens of each model that no real cost covers.
	for _, model := range models {
		for _, realCost := range realCosts {
			model = withoutReportedTokens(model, &realCost)
		}
		if sessionModelTokens(model) == 0 {
			continue
		}
		estimateUSD, estimateSource := service.estimateCost(model, mainLoopCost)
		if estimateSource == types.CostSourceUnknown {
			return 0, types.CostSourceUnknown
		}
		totalUSD += estimateUSD
		// One model from the embedded list is enough to call the sum a Claude list price.
		if costSource != types.CostSourceClaudeListPrice {
			costSource = estimateSource
		}
	}
	return totalUSD, costSource
}

// estimateCost prices tokens without a real cost: the list price, corrected by what the main loop really paid, plus the
// fee of each web search. It returns the list the price comes from, or "unknown" without a price.
func (service *runCostService) estimateCost(model types.SessionModelUsage, mainLoopCost *types.ReportedCost) (float64, string) {
	listUSD, err := service.costService.PriceUsage(usageOfModel(model))
	price, found := service.costService.FindModelPrice(model.Model)
	if err != nil || !found {
		return 0, types.CostSourceUnknown
	}
	searchUSD := float64(model.WebSearchRequests) * webSearchFeeOf(price)
	return listUSD*service.realToListRatio(model.Model, mainLoopCost) + searchUSD, price.Source
}

// mainLoopUsedTwoModels reports whether the reported cost covers more tokens of its model than that model used. The host
// counts the whole main loop under one model, so then another model made some of the calls.
func mainLoopUsedTwoModels(models []types.SessionModelUsage, reportedCost *types.ReportedCost) bool {
	if reportedCost == nil || len(models) < 2 {
		return false
	}
	for _, model := range models {
		if isSameModel(model.Model, reportedCost.Model) && hasSmallerTotal(model, reportedModelOf(*reportedCost)) {
			return true
		}
	}
	return false
}

// withoutReportedTokens returns the tokens of the model that the reported cost does not cover.
func withoutReportedTokens(model types.SessionModelUsage, reportedCost *types.ReportedCost) types.SessionModelUsage {
	if reportedCost == nil || !isSameModel(model.Model, reportedCost.Model) {
		return model
	}
	return subtractTokens(model, reportedModelOf(*reportedCost))
}

// realToListRatio returns how much more or less than its list price the model really cost in this run. Every provider
// of a model has its own price, so the calls without a cost are priced like the ones with a cost. It is 1 when unknown.
func (service *runCostService) realToListRatio(model string, reportedCost *types.ReportedCost) float64 {
	if reportedCost == nil || !isSameModel(model, reportedCost.Model) {
		return 1
	}
	reportedListUSD, err := service.costService.PriceUsage(usageOfModel(reportedModelOf(*reportedCost)))
	if err != nil || reportedListUSD <= 0 || reportedCost.CostUSD <= 0 {
		return 1
	}
	return reportedCost.CostUSD / reportedListUSD
}

// reportedModelOf writes the tokens of a reported cost as one model's tokens.
func reportedModelOf(reportedCost types.ReportedCost) types.SessionModelUsage {
	return types.SessionModelUsage{
		Model:             reportedCost.Model,
		InputTokens:       reportedCost.InputTokens,
		OutputTokens:      reportedCost.OutputTokens,
		CacheReadTokens:   reportedCost.CacheReadTokens,
		CacheWriteTokens:  reportedCost.CacheWriteTokens,
		WebSearchRequests: reportedCost.WebSearchRequests,
	}
}

// sessionModelTokens counts the tokens of one model. Thinking tokens are part of the output tokens.
func sessionModelTokens(model types.SessionModelUsage) int {
	return model.InputTokens + model.OutputTokens + model.CacheReadTokens + model.CacheWriteTokens
}

// UsageTokens counts every token of a usage, cached tokens included.
func UsageTokens(usage types.Usage) int {
	return sessionModelTokens(sessionModelOfUsage(usage))
}

// UnknownCostTokensOf returns the tokens of a usage whose cost is unknown, and 0 for a usage with a known cost. When
// nobody counted them (a usage of an older Forge), these are all tokens of the usage.
func UnknownCostTokensOf(usage types.Usage) int {
	if usage.CostSource != types.CostSourceUnknown {
		return 0
	}
	if usage.UnknownCostTokensKnown || usage.UnknownCostTokens > 0 {
		return usage.UnknownCostTokens
	}
	return UsageTokens(usage)
}

// CostQualityOf says whether the cost of a usage is unknown or only an estimate. A usage without a source (from an
// older Forge) is neither.
func CostQualityOf(usage types.Usage) sharedmodels.CostQuality {
	return sharedmodels.CostQuality{
		HasUnknownCost: usage.CostSource == types.CostSourceUnknown,
		CostIsEstimate: usage.CostSource == types.CostSourceOpenRouterListPrice || usage.CostSource == types.CostSourceClaudeListPrice,
	}
}

// MergeCostQuality returns the quality of a sum: it has an unknown part, or is an estimate, when either part is.
func MergeCostQuality(first sharedmodels.CostQuality, second sharedmodels.CostQuality) sharedmodels.CostQuality {
	return sharedmodels.CostQuality{
		HasUnknownCost: first.HasUnknownCost || second.HasUnknownCost,
		CostIsEstimate: first.CostIsEstimate || second.CostIsEstimate,
	}
}

// sessionModelOfUsage writes the tokens of a usage as one model's tokens.
func sessionModelOfUsage(usage types.Usage) types.SessionModelUsage {
	return types.SessionModelUsage{
		Model:            usage.Model,
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		ThinkingTokens:   usage.ThinkingTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
	}
}

// usageOfModel writes one model's tokens as a usage, the form PriceUsage takes.
func usageOfModel(model types.SessionModelUsage) types.Usage {
	return types.Usage{
		Model:            model.Model,
		InputTokens:      model.InputTokens,
		OutputTokens:     model.OutputTokens,
		ThinkingTokens:   model.ThinkingTokens,
		CacheReadTokens:  model.CacheReadTokens,
		CacheWriteTokens: model.CacheWriteTokens,
	}
}
