package shared_test

import (
	"testing"

	"harness_cli/internal/types"
)

// qwenTokens writes tokens of the Qwen model as one model's totals.
func qwenTokens(inputTokens int, outputTokens int) types.SessionModelUsage {
	return types.SessionModelUsage{Model: "qwen/qwen4-35b-a3b", InputTokens: inputTokens, OutputTokens: outputTokens}
}

// qwenReportedCost is a cost the provider named for tokens of the Qwen model.
func qwenReportedCost(inputTokens int, outputTokens int, costUSD float64) *types.ReportedCost {
	return &types.ReportedCost{Model: "qwen/qwen4-35b-a3b", InputTokens: inputTokens, OutputTokens: outputTokens, CostUSD: costUSD}
}

// D51: the cost OpenRouter named wins over the list price. Calls it named no cost for (page reading) are estimated
// with the list price times the ratio real/list of this run. The list price of 1M + 1M Qwen tokens is $0.50.
func TestPriceRunUsesTheReportedCost(t *testing.T) {
	savedRecord := &types.SessionRecord{SessionID: "earlier", SessionModels: []types.SessionModelUsage{qwenTokens(500000, 0)}, SessionCostUSD: 0.3}
	testCases := []struct {
		name            string
		usage           types.Usage
		saved           *types.SessionRecord
		expectedRunUSD  float64
		expectedSession float64
		expectedSource  string
	}{
		{name: "every call has a cost", usage: types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1000000, 1000000)},
			ReportedCost: qwenReportedCost(1000000, 1000000, 1.25)}, expectedRunUSD: 1.25, expectedSession: 1.25, expectedSource: "openrouter_cost"},
		{name: "a resumed run adds to the saved session cost", usage: types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1500000, 1000000)},
			ReportedCost: qwenReportedCost(1000000, 1000000, 1.25)}, saved: savedRecord, expectedRunUSD: 1.25, expectedSession: 1.55, expectedSource: "openrouter_cost"},
		{name: "page reading is estimated with the ratio of the run", usage: types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(2000000, 1000000)},
			ReportedCost: qwenReportedCost(1000000, 1000000, 1)}, expectedRunUSD: 1 + 0.1*2, expectedSession: 1.2, expectedSource: "openrouter_list_price"},
		{name: "a run that ended early has only the counted calls", usage: types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 1000000, OutputTokens: 1000000,
			ReportedCost: qwenReportedCost(1000000, 1000000, 1.25)}, expectedRunUSD: 1.25, expectedSession: 1.25, expectedSource: "openrouter_list_price"},
		{name: "a free model costs nothing and is known", usage: types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(10, 10)},
			ReportedCost: qwenReportedCost(10, 10, 0)}, expectedRunUSD: 0, expectedSession: 0, expectedSource: "openrouter_cost"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			priced := newTestRunCostService(qwenListPrice()).PriceRun(testCase.usage, testCase.saved)

			requireCostClose(t, "run cost", testCase.expectedRunUSD, priced.CostUSD)
			requireCostClose(t, "session cost", testCase.expectedSession, priced.SessionCostUSD)
			if priced.CostSource != testCase.expectedSource {
				t.Errorf("expected source %q, got %q", testCase.expectedSource, priced.CostSource)
			}
		})
	}
}

// D51: a cost the provider named needs no list price, but the rest of the run does.
func TestPriceRunWithAReportedCostForAModelWithoutAListPrice(t *testing.T) {
	service := newTestRunCostService()

	complete := service.PriceRun(types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(100, 0)}, ReportedCost: qwenReportedCost(100, 0, 0.5)}, nil)
	partial := service.PriceRun(types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(150, 0)}, ReportedCost: qwenReportedCost(100, 0, 0.5)}, nil)

	requireCostClose(t, "complete cost", 0.5, complete.CostUSD)
	if partial.CostSource != types.CostSourceUnknown || partial.UnknownCostTokens != 150 {
		t.Errorf("expected unknown for 150 tokens, got %q for %d", partial.CostSource, partial.UnknownCostTokens)
	}
}

// Validation finding 5: the tokens of an unknown cost include the helper calls, and only this run.
func TestPriceRunCountsHelperTokensOfAnUnknownCost(t *testing.T) {
	usage := types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 100, SessionModels: []types.SessionModelUsage{qwenTokens(400, 50), {Model: "mystery/helper", InputTokens: 30, CacheReadTokens: 20}}}
	savedRecord := &types.SessionRecord{SessionID: "earlier", SessionModels: []types.SessionModelUsage{qwenTokens(200, 0)}}

	priced := newTestRunCostService(qwenListPrice()).PriceRun(usage, savedRecord)

	if priced.CostSource != types.CostSourceUnknown || priced.UnknownCostTokens != 300 {
		t.Errorf("expected unknown for 300 tokens, got %q for %d", priced.CostSource, priced.UnknownCostTokens)
	}
}
