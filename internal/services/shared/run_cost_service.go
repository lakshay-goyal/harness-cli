package shared

import (
	"errors"
	"io/fs"
	"log/slog"

	"harness_cli/internal/types"
)

type runCostService struct {
	modelPrices types.ModelPriceLookup
}

// NewRunCostService builds the one place that turns the tokens of an agent run into US dollars.
func NewRunCostService(modelPrices types.ModelPriceLookup) types.RunCostService {
	return &runCostService{modelPrices: modelPrices}
}

// PriceRun works out the cost of one run and of its whole session from tokens and list prices. The Agent SDK's own
// cost figure is never used: it has Claude prices only, and it adds up over a resumed session.
func (service *runCostService) PriceRun(usage types.Usage, savedRecord *types.SessionRecord) types.Usage {
	// 1. Find the tokens per model: of this run alone, and of the whole session.
	runModels := runModelsOf(usage, savedRecord)
	sessionModels := usage.SessionModels
	if len(sessionModels) == 0 {
		sessionModels = runModels
	}

	// 2. Price both. One model without a price, or a run without any token, makes the whole cost unknown.
	runCostUSD, costSource := service.priceModels(runModels)
	sessionCostUSD, sessionCostSource := service.priceModels(sessionModels)
	if costSource == types.CostSourceUnknown || sessionCostSource == types.CostSourceUnknown {
		usage.CostUSD = 0
		usage.SessionCostUSD = 0
		usage.CostSource = types.CostSourceUnknown
		return usage
	}

	// 3. Fill in the known costs.
	usage.CostUSD = runCostUSD
	usage.SessionCostUSD = sessionCostUSD
	usage.CostSource = costSource
	return usage
}

// runModelsOf returns the tokens per model of this run alone. The SDK gives totals of the whole session, so the totals
// saved after the previous run are subtracted. Without session totals the usage itself is this run.
func runModelsOf(usage types.Usage, savedRecord *types.SessionRecord) []types.SessionModelUsage {
	if len(usage.SessionModels) == 0 {
		return []types.SessionModelUsage{sessionModelOfUsage(usage)}
	}
	savedModels := savedModelsOf(savedRecord)
	runModels := []types.SessionModelUsage{}
	for _, sessionModel := range usage.SessionModels {
		runModels = append(runModels, subtractSavedTokens(sessionModel, savedModels))
	}
	return runModels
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
		if savedModel.Model != sessionModel.Model {
			continue
		}
		if startedAgain(sessionModel, savedModel) {
			return sessionModel
		}
		sessionModel.InputTokens -= savedModel.InputTokens
		sessionModel.OutputTokens -= savedModel.OutputTokens
		sessionModel.ThinkingTokens = max(0, sessionModel.ThinkingTokens-savedModel.ThinkingTokens)
		sessionModel.CacheReadTokens -= savedModel.CacheReadTokens
		sessionModel.CacheWriteTokens -= savedModel.CacheWriteTokens
		return sessionModel
	}
	return sessionModel
}

// startedAgain reports whether any token total is smaller than the saved one.
func startedAgain(sessionModel types.SessionModelUsage, savedModel types.SessionModelUsage) bool {
	return sessionModel.InputTokens < savedModel.InputTokens ||
		sessionModel.OutputTokens < savedModel.OutputTokens ||
		sessionModel.CacheReadTokens < savedModel.CacheReadTokens ||
		sessionModel.CacheWriteTokens < savedModel.CacheWriteTokens
}

// priceModels adds up the cost of every model and says where the prices come from. The source is "unknown" when a model
// with tokens has no price, or when there are no tokens at all. Thinking tokens are already part of the output tokens.
func (service *runCostService) priceModels(models []types.SessionModelUsage) (float64, string) {
	totalUSD := 0.0
	costSource := types.CostSourceUnknown
	for _, model := range models {
		if sessionModelTokens(model) == 0 {
			continue
		}
		price, found := service.modelPrices.FindModelPrice(model.Model)
		if !found {
			return 0, types.CostSourceUnknown
		}
		totalUSD += priceTokens(price, model.InputTokens, model.OutputTokens, model.CacheReadTokens, model.CacheWriteTokens)
		// One model from the embedded list is enough to call the sum a Claude list price.
		if costSource != types.CostSourceClaudeListPrice {
			costSource = price.Source
		}
	}
	return totalUSD, costSource
}

// sessionModelTokens counts the tokens of one model. Thinking tokens are part of the output tokens.
func sessionModelTokens(model types.SessionModelUsage) int {
	return model.InputTokens + model.OutputTokens + model.CacheReadTokens + model.CacheWriteTokens
}

// UsageTokens counts every token of a usage, cached tokens included.
func UsageTokens(usage types.Usage) int {
	return sessionModelTokens(sessionModelOfUsage(usage))
}

// UnknownCostTokensOf returns the tokens of a usage whose price is unknown, and 0 for a usage with a known cost.
func UnknownCostTokensOf(usage types.Usage) int {
	if usage.CostSource != types.CostSourceUnknown {
		return 0
	}
	return UsageTokens(usage)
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
	logger            *slog.Logger
}

// NewRunUsagePricer builds the pricer the sidecar core calls: it loads the resumed session's record and prices the run.
func NewRunUsagePricer(runCostService types.RunCostService, sessionRepository types.SessionRepository, logger *slog.Logger) types.RunUsagePricer {
	return &runUsagePricer{runCostService: runCostService, sessionRepository: sessionRepository, logger: logger}
}

// PriceReportedUsage prices one run. A resumed session whose record cannot be read has an unknown cost, because
// nobody can say which tokens were counted before.
func (pricer *runUsagePricer) PriceReportedUsage(usage types.Usage, resumedSessionID string) types.Usage {
	if resumedSessionID == "" {
		return pricer.runCostService.PriceRun(usage, nil)
	}
	savedRecord, err := pricer.sessionRepository.FindSession(resumedSessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return pricer.runCostService.PriceRun(usage, nil)
	}
	if err != nil {
		pricer.logger.Warn("the resumed session record cannot be read; the run cost is unknown", "session_id", resumedSessionID, "error", err)
		usage.CostUSD = 0
		usage.CostSource = types.CostSourceUnknown
		return usage
	}
	return pricer.runCostService.PriceRun(usage, savedRecord)
}
