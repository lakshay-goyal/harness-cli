package shared_test

import (
	"testing"

	"harness_cli/internal/types"
)

// qwenSearchTokens is qwenTokens with a number of web searches.
func qwenSearchTokens(inputTokens int, outputTokens int, webSearches int) types.SessionModelUsage {
	tokens := qwenTokens(inputTokens, outputTokens)
	tokens.WebSearchRequests = webSearches
	return tokens
}

// V01: OpenRouter charges a fee for every web search, on top of the tokens. The fee is the one of the price list, or
// the documented one of OpenRouter's own search when the model has none. It is always an estimate.
func TestPriceRunAddsTheFeeOfEveryWebSearch(t *testing.T) {
	modelWithOwnSearch := qwenListPrice()
	modelWithOwnSearch.WebSearchUSD = 0.01
	testCases := []struct {
		name           string
		price          types.ModelListPrice
		sessionTokens  types.SessionModelUsage
		saved          *types.SessionRecord
		reportedCost   *types.ReportedCost
		expectedRunUSD float64
		expectedSource string
	}{
		{name: "two searches of a model without its own search", price: qwenListPrice(), sessionTokens: qwenSearchTokens(1000000, 0, 2),
			expectedRunUSD: 0.1 + 2*0.007, expectedSource: "openrouter_list_price"},
		{name: "the price list names a fee", price: modelWithOwnSearch, sessionTokens: qwenSearchTokens(1000000, 0, 1),
			expectedRunUSD: 0.1 + 0.01, expectedSource: "openrouter_list_price"},
		{name: "the fee is not changed by the ratio of the run", price: qwenListPrice(), sessionTokens: qwenSearchTokens(2000000, 0, 1),
			reportedCost: qwenReportedCost(1000000, 0, 0.2), expectedRunUSD: 0.2 + 0.2 + 0.007, expectedSource: "openrouter_list_price"},
		{name: "searches of earlier runs are not paid again", price: qwenListPrice(), sessionTokens: qwenSearchTokens(2000000, 0, 3),
			saved: &types.SessionRecord{SessionID: "earlier", SessionModels: []types.SessionModelUsage{qwenSearchTokens(1000000, 0, 2)}}, expectedRunUSD: 0.1 + 0.007, expectedSource: "openrouter_list_price"},
		{name: "no search count", price: qwenListPrice(), sessionTokens: qwenTokens(1000000, 0), expectedRunUSD: 0.1, expectedSource: "openrouter_list_price"},
		{name: "a cost that covers every token has the fee in it", price: qwenListPrice(), sessionTokens: qwenSearchTokens(1000000, 0, 1),
			reportedCost: qwenReportedCost(1000000, 0, 0.3), expectedRunUSD: 0.3, expectedSource: "openrouter_cost"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			usage := types.Usage{SessionModels: []types.SessionModelUsage{testCase.sessionTokens}, ReportedCost: testCase.reportedCost}

			priced := newTestRunCostService(t, testCase.price).PriceRun(usage, testCase.saved)

			requireCostClose(t, "run cost", testCase.expectedRunUSD, priced.CostUSD)
			if priced.CostSource != testCase.expectedSource {
				t.Errorf("expected source %q, got %q", testCase.expectedSource, priced.CostSource)
			}
		})
	}
}

// V04: a cost of 0 for a model that is not free is a missing number.
func TestPriceRunTakesACostOfZeroOnlyForAFreeModel(t *testing.T) {
	freeModel := qwenListPrice()
	freeModel.InputPerMillionUSD, freeModel.OutputPerMillionUSD, freeModel.CacheReadPerMillionUSD = 0, 0, 0
	usage := types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1000000, 0)}, ReportedCost: qwenReportedCost(1000000, 0, 0)}

	paid := newTestRunCostService(t, qwenListPrice()).PriceRun(usage, nil)
	free := newTestRunCostService(t, freeModel).PriceRun(usage, nil)
	unlisted := newTestRunCostService(t).PriceRun(usage, nil)

	requireCostClose(t, "cost of the paid model", 0.1, paid.CostUSD)
	if paid.CostSource != types.CostSourceOpenRouterListPrice || free.CostSource != types.CostSourceOpenRouterCost || unlisted.CostSource != types.CostSourceUnknown {
		t.Errorf("expected an estimate, a real cost and unknown, got %q, %q and %q", paid.CostSource, free.CostSource, unlisted.CostSource)
	}
}

// V05 and V06: the session total remembers the weakest source of its runs, and a run keeps its own cost.
func TestPriceRunKeepsItsOwnCostWhateverTheSessionCost(t *testing.T) {
	testCases := []struct {
		name                  string
		savedSource           string
		savedSessionUSD       float64
		expectedSessionUSD    float64
		expectedSessionSource string
	}{
		{name: "an earlier run is unknown", savedSource: "unknown", expectedSessionUSD: 0, expectedSessionSource: "unknown"},
		{name: "an earlier run is an estimate", savedSource: "openrouter_list_price", savedSessionUSD: 0.5, expectedSessionUSD: 0.75, expectedSessionSource: "openrouter_list_price"},
		{name: "an earlier run is real", savedSource: "openrouter_cost", savedSessionUSD: 0.5, expectedSessionUSD: 0.75, expectedSessionSource: "openrouter_cost"},
		{name: "a record of an older Forge names no source", savedSessionUSD: 0.5, expectedSessionUSD: 0.75, expectedSessionSource: "openrouter_list_price"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			savedRecord := &types.SessionRecord{SessionID: "earlier", SessionModels: []types.SessionModelUsage{qwenTokens(1000, 0)},
				SessionCostUSD: testCase.savedSessionUSD, SessionCostSource: testCase.savedSource}
			usage := types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(3000, 0)}, ReportedCost: qwenReportedCost(2000, 0, 0.25)}

			priced := newTestRunCostService(t, qwenListPrice()).PriceRun(usage, savedRecord)

			requireCostClose(t, "run cost", 0.25, priced.CostUSD)
			requireCostClose(t, "session cost", testCase.expectedSessionUSD, priced.SessionCostUSD)
			if priced.CostSource != types.CostSourceOpenRouterCost || priced.SessionCostSource != testCase.expectedSessionSource {
				t.Errorf("expected openrouter_cost in a %q session, got %q and %q", testCase.expectedSessionSource, priced.CostSource, priced.SessionCostSource)
			}
		})
	}
}

// Validation 2: the host counts the main loop under one model. When two models took part, the tokens do not fit and
// nobody can say which model used what.
func TestPriceRunWithTwoModelsInOneMainLoopIsUnknown(t *testing.T) {
	usage := types.Usage{
		SessionModels: []types.SessionModelUsage{qwenTokens(600, 0), {Model: "claude-opus-5-5", InputTokens: 400}},
		ReportedCost:  qwenReportedCost(1000, 0, 0.5),
	}

	priced := newTestRunCostService(t, qwenListPrice(), opusListPrice()).PriceRun(usage, nil)

	if priced.CostSource != types.CostSourceUnknown || priced.UnknownCostTokens != 1000 {
		t.Errorf("expected unknown for 1000 tokens, got %q for %d", priced.CostSource, priced.UnknownCostTokens)
	}
}
