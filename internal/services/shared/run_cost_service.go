package shared

import (
	"context"
	"log/slog"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// openRouterWebSearchUSD is the fee of one search with OpenRouter's own search (Exa, up to 10 results): $0.007, from
// https://openrouter.ai/docs/guides/features/plugins/web-search (read on 2026-12-17; three measured searches agree).
const openRouterWebSearchUSD = 0.007

type runCostService struct {
	modelPrices types.ModelPriceLookup
}

// NewRunCostService builds the one place that turns the tokens of an agent run into US dollars.
func NewRunCostService(modelPrices types.ModelPriceLookup) types.RunCostService {
	return &runCostService{modelPrices: modelPrices}
}

// PriceRun works out the cost of one run and of its whole session. The cost OpenRouter named in its answers is used as
// it is; only the tokens it named no cost for are priced with the list. The Agent SDK's own cost figure is never used:
// it has Claude prices only, and it adds up over a resumed session.
func (service *runCostService) PriceRun(usage types.Usage, savedRecord *types.SessionRecord) types.Usage {
	// 1. Find the tokens per model of this run alone, and the cost of the session before this run.
	usage = withHelperTokensOfAnEarlyEnd(usage)
	runModels := runModelsOf(usage, savedRecord)
	earlierCostUSD, earlierCostSource := service.earlierSessionCost(usage, runModels, savedRecord)

	// 2. Price the run. One model without a price, or a run without any token, makes the whole cost unknown.
	mainLoopCost := service.usableReportedCost(usage.ReportedCost)
	helperCosts := service.usableHelperCosts(usage.HelperCosts, runModels, mainLoopCost)
	runCostUSD, costSource := service.priceRunModels(runModels, mainLoopCost, helperCosts)
	if costSource == types.CostSourceUnknown {
		return usageWithUnknownCost(usage, runModels)
	}

	// 3. A run that ended early reported no totals. A call that was still running is missing, so it is an estimate.
	if len(usage.SessionModels) == 0 && costSource == types.CostSourceOpenRouterCost {
		costSource = types.CostSourceOpenRouterListPrice
	}

	// 4. Fill in the cost of the run. The session total is only as good as its weakest run.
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
	return usage
}

// weakestCostSource returns the source of a sum of two costs. A blank source belongs to a part without any cost.
func weakestCostSource(firstSource string, secondSource string) string {
	sourcesFromWeakest := []string{
		types.CostSourceUnknown, types.CostSourceClaudeListPrice, types.CostSourceOpenRouterListPrice, types.CostSourceOpenRouterCost,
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
	earlierModels := earlierModelsOf(usage, runModels, savedRecord)
	if len(earlierModels) == 0 {
		return 0, ""
	}
	if savedRecord != nil && savedRecord.SessionCostUSD > 0 {
		return savedRecord.SessionCostUSD, types.CostSourceOpenRouterListPrice // an older record: take it as an estimate
	}
	return service.priceRunModels(earlierModels, nil, nil)
}

// usableReportedCost returns the reported cost, or nil when it is 0 for a model that is not free: then the provider
// just did not name the cost.
func (service *runCostService) usableReportedCost(reportedCost *types.ReportedCost) *types.ReportedCost {
	if reportedCost == nil || reportedCost.CostUSD > 0 {
		return reportedCost
	}
	price, found := service.modelPrices.FindModelPrice(reportedCost.Model)
	if !found || HighestPriceOf(price) > 0 {
		return nil
	}
	return reportedCost
}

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

// priceRunModels adds up the real costs and the list price of every token they do not cover, and says where the cost
// comes from. The source is "unknown" when such tokens have no list price, when there are no tokens at all, or when the
// reported cost does not fit the models.
func (service *runCostService) priceRunModels(models []types.SessionModelUsage, mainLoopCost *types.ReportedCost, helperCosts []types.ReportedCost) (float64, string) {
	totalUSD := 0.0
	costSource := types.CostSourceUnknown
	if mainLoopUsedTwoModels(models, mainLoopCost) {
		return totalUSD, costSource
	}
	realCosts := helperCosts
	if mainLoopCost != nil {
		realCosts = append([]types.ReportedCost{*mainLoopCost}, helperCosts...)
	}
	for _, realCost := range realCosts {
		totalUSD += realCost.CostUSD
		costSource = types.CostSourceOpenRouterCost
	}
	for _, model := range models {
		for _, realCost := range realCosts {
			model = withoutReportedTokens(model, &realCost)
		}
		if sessionModelTokens(model) == 0 {
			continue
		}
		price, found := service.modelPrices.FindModelPrice(model.Model)
		if !found {
			return 0, types.CostSourceUnknown
		}
		totalUSD += listPriceOf(price, model) * realToListRatio(price, model.Model, mainLoopCost)
		totalUSD += float64(model.WebSearchRequests) * webSearchFeeOf(price)
		// One model from the embedded list is enough to call the sum a Claude list price.
		if costSource != types.CostSourceClaudeListPrice {
			costSource = price.Source
		}
	}
	return totalUSD, costSource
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

// webSearchFeeOf returns the fee of one web search. A model without a search of its own uses OpenRouter's search.
func webSearchFeeOf(price types.ModelListPrice) float64 {
	if price.WebSearchUSD > 0 {
		return price.WebSearchUSD
	}
	return openRouterWebSearchUSD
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
func realToListRatio(price types.ModelListPrice, model string, reportedCost *types.ReportedCost) float64 {
	if reportedCost == nil || !isSameModel(model, reportedCost.Model) {
		return 1
	}
	reportedListUSD := listPriceOf(price, reportedModelOf(*reportedCost))
	if reportedListUSD <= 0 || reportedCost.CostUSD <= 0 {
		return 1
	}
	return reportedCost.CostUSD / reportedListUSD
}

// listPriceOf returns the list price of the tokens. Thinking tokens are already part of the output tokens.
func listPriceOf(price types.ModelListPrice, model types.SessionModelUsage) float64 {
	return priceTokens(price, model.InputTokens, model.OutputTokens, model.CacheReadTokens, model.CacheWriteTokens)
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

// UnknownCostTokensOf returns the tokens of a usage whose cost is unknown, helper calls included when the pricer counted
// them, and 0 for a usage with a known cost.
func UnknownCostTokensOf(usage types.Usage) int {
	if usage.CostSource != types.CostSourceUnknown {
		return 0
	}
	if usage.UnknownCostTokens > 0 {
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

type runUsagePricer struct {
	runCostService    types.RunCostService
	sessionRepository types.SessionRepository
	generationCosts   types.GenerationCostReader
	logger            *slog.Logger
	currentTime       func() time.Time
}

// NewRunUsagePricer builds the pricer the sidecar core calls: it asks for the real cost of helper calls, loads the
// resumed session's record and prices the run.
func NewRunUsagePricer(runCostService types.RunCostService, sessionRepository types.SessionRepository, generationCosts types.GenerationCostReader,
	logger *slog.Logger, currentTime func() time.Time) types.RunUsagePricer {
	return &runUsagePricer{runCostService: runCostService, sessionRepository: sessionRepository, generationCosts: generationCosts, logger: logger, currentTime: currentTime}
}

// PriceReportedUsage prices one run. A resumed session whose record is missing or cannot be read has an unknown cost,
// because nobody can say which tokens were counted before.
func (pricer *runUsagePricer) PriceReportedUsage(ctx context.Context, usage types.Usage, resumedSessionID string) types.Usage {
	usage = pricer.withHelperCosts(ctx, usage)
	if resumedSessionID == "" {
		return pricer.runCostService.PriceRun(usage, nil)
	}
	savedRecord, err := pricer.sessionRepository.FindSession(resumedSessionID)
	if err != nil {
		pricer.logger.Warn("the resumed session record cannot be read; the run cost is unknown", "session_id", resumedSessionID, "error", err)
		// The session totals may hold earlier runs, so only the main calls of this run are counted.
		return usageWithUnknownCost(usage, []types.SessionModelUsage{sessionModelOfUsage(usage)})
	}
	return pricer.runCostService.PriceRun(usage, savedRecord)
}

// withHelperCosts replaces the ids of the helper calls by their real costs. A cost nobody could read stays an estimate.
func (pricer *runUsagePricer) withHelperCosts(ctx context.Context, usage types.Usage) types.Usage {
	if len(usage.HelperCalls) == 0 {
		return usage
	}
	usage.HelperCosts = pricer.generationCosts.ReadGenerationCosts(ctx, usage.HelperCalls)
	if len(usage.HelperCosts) < len(usage.HelperCalls) {
		pricer.logger.Info("OpenRouter has no cost yet for some helper calls; their cost is an estimate", "helper_calls", len(usage.HelperCalls), "costs_found", len(usage.HelperCosts))
	}
	usage.HelperCalls = nil
	return usage
}

// RecordForkedSession saves an empty record for a forked session, because the Agent SDK counts its tokens from zero.
// Without a record its first run would have an unknown cost. A failure is only logged: it must not stop the work.
func (pricer *runUsagePricer) RecordForkedSession(sourceSessionID string, forkedSessionID string) {
	now := pricer.currentTime()
	record := &types.SessionRecord{
		SchemaVersion:        coreadapters.CurrentSessionRecordSchemaVersion,
		SessionID:            forkedSessionID,
		ResumedFromSessionID: sourceSessionID,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := pricer.sessionRepository.SaveSession(record); err != nil {
		pricer.logger.Warn("saving the record of a forked session failed; its first run has an unknown cost", "session_id", forkedSessionID, "error", err)
	}
}
