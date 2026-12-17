package shared_test

import (
	"math"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// runCostTolerance absorbs float rounding in sums of token prices.
const runCostTolerance = 1e-9

// fakeModelPriceLookup is a price list held in a map, keyed by the model id of the usage.
type fakeModelPriceLookup struct {
	prices map[string]types.ModelListPrice
}

// FindModelPrice returns the listed price of the model, or false.
func (lookup fakeModelPriceLookup) FindModelPrice(model string) (types.ModelListPrice, bool) {
	price, found := lookup.prices[model]
	return price, found
}

// opusListPrice is the Claude Opus 5.5 list price of the demo: $4 input, $20 output, $0.20 cached read, $5 cache write.
func opusListPrice() types.ModelListPrice {
	return types.ModelListPrice{Model: "claude-opus-5-5", InputPerMillionUSD: 4, OutputPerMillionUSD: 20, CacheReadPerMillionUSD: 0.20, CacheWritePerMillionUSD: 5, Source: "claude_list_price"}
}

// qwenListPrice is a made-up OpenRouter list price for the Qwen model of the demo.
func qwenListPrice() types.ModelListPrice {
	return types.ModelListPrice{Model: "qwen/qwen4-35b-a3b", InputPerMillionUSD: 0.10, OutputPerMillionUSD: 0.40, CacheReadPerMillionUSD: 0.01, Source: "openrouter_list_price"}
}

// newTestRunCostService builds the pricer on a fixed price list.
func newTestRunCostService(t *testing.T, prices ...types.ModelListPrice) types.RunCostService {
	t.Helper()
	return shared.NewRunCostService(newTestCostService(t, prices...))
}

// newTestCostService builds the real cost service on a fixed price list.
func newTestCostService(t *testing.T, prices ...types.ModelListPrice) types.CostService {
	t.Helper()
	lookup := fakeModelPriceLookup{prices: map[string]types.ModelListPrice{}}
	for _, price := range prices {
		lookup.prices[price.Model] = price
	}
	return testutil.NewCostServiceWithPrices(t, lookup)
}

func requireCostClose(t *testing.T, name string, expected float64, actual float64) {
	t.Helper()
	if math.Abs(expected-actual) > runCostTolerance {
		t.Errorf("expected %s %v, got %v", name, expected, actual)
	}
}

// T1: the demo numbers. Run "a" costs 0.4703936. Run "a-lint-repair" resumes it and costs 0.629404 on its own,
// while the session total is 1.0997976. The SDK figures (0.4703936 and 1.0997976) are cumulative and never used as the run cost.
func TestPriceRunOfTheDemoResumedSessionSplitsRunAndSessionCost(t *testing.T) {
	service := newTestRunCostService(t, opusListPrice())
	firstRun := types.Usage{
		Model: "claude-opus-5-5", InputTokens: 55093, OutputTokens: 11879, CacheReadTokens: 62208, CostUSD: 0.4703936,
		SessionModels: []types.SessionModelUsage{{Model: "claude-opus-5-5", InputTokens: 55093, OutputTokens: 11879, CacheReadTokens: 62208}},
	}
	resumedRun := types.Usage{
		Model: "claude-opus-5-5", InputTokens: 66921, OutputTokens: 18086, CostUSD: 1.0997976,
		SessionModels: []types.SessionModelUsage{{Model: "claude-opus-5-5", InputTokens: 122014, OutputTokens: 29965, CacheReadTokens: 62208}},
	}

	pricedFirst := service.PriceRun(firstRun, nil)
	savedRecord := &types.SessionRecord{SessionID: "a", SessionModels: pricedFirst.SessionModels, SessionCostUSD: pricedFirst.SessionCostUSD}
	pricedResumed := service.PriceRun(resumedRun, savedRecord)

	requireCostClose(t, "first run cost", 0.4703936, pricedFirst.CostUSD)
	requireCostClose(t, "first session cost", 0.4703936, pricedFirst.SessionCostUSD)
	requireCostClose(t, "resumed run cost", 0.629404, pricedResumed.CostUSD)
	requireCostClose(t, "resumed session cost", 1.0997976, pricedResumed.SessionCostUSD)
	if pricedResumed.CostSource != "claude_list_price" {
		t.Errorf("expected claude_list_price, got %q", pricedResumed.CostSource)
	}
}

// T2: Qwen tokens with a known Qwen price give that price, never the SDK figure.
func TestPriceRunOfANonClaudeModelUsesItsOwnListPrice(t *testing.T) {
	service := newTestRunCostService(t, qwenListPrice(), opusListPrice())
	usage := types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 1000000, OutputTokens: 500000, CacheReadTokens: 2000000, CostUSD: 9.99}

	priced := service.PriceRun(usage, nil)

	requireCostClose(t, "run cost", 0.10+0.20+0.02, priced.CostUSD)
	if priced.CostSource != "openrouter_list_price" {
		t.Errorf("expected openrouter_list_price, got %q", priced.CostSource)
	}
}

// T2: no price, no tokens, or one unknown model among several is "unknown" with cost 0, never the SDK figure.
func TestPriceRunWithoutAPriceOrTokensIsUnknown(t *testing.T) {
	testCases := []struct {
		name  string
		usage types.Usage
	}{
		{name: "model without a price", usage: types.Usage{Model: "mystery/model", InputTokens: 100, OutputTokens: 50, CostUSD: 3.5}},
		{name: "zero tokens everywhere", usage: types.Usage{Model: "qwen/qwen4-35b-a3b", CostUSD: 3.5}},
		{name: "one session model has no price", usage: types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 10, CostUSD: 3.5, SessionModels: []types.SessionModelUsage{
			{Model: "qwen/qwen4-35b-a3b", InputTokens: 10}, {Model: "mystery/helper", InputTokens: 5},
		}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestRunCostService(t, qwenListPrice())

			priced := service.PriceRun(testCase.usage, nil)

			if priced.CostSource != "unknown" || priced.CostUSD != 0 || priced.SessionCostUSD != 0 {
				t.Errorf("expected unknown with cost 0, got source %q cost %v session %v", priced.CostSource, priced.CostUSD, priced.SessionCostUSD)
			}
		})
	}
}

// T3: helper model tokens (web page reading, subagents) are counted, thinking tokens are not added twice,
// a resumed run subtracts the saved totals, and a smaller total means the session started again, so it is taken whole.
func TestPriceRunCountsHelperModelsAndSubtractsSavedTotals(t *testing.T) {
	helperPrice := types.ModelListPrice{Model: "helper/small", InputPerMillionUSD: 1, OutputPerMillionUSD: 2, Source: "openrouter_list_price"}
	testCases := []struct {
		name            string
		saved           []types.SessionModelUsage
		session         []types.SessionModelUsage
		expectedRunUSD  float64
		expectedSession float64
	}{
		{name: "helper model counted with the main model", session: []types.SessionModelUsage{
			{Model: "claude-opus-5-5", InputTokens: 1000000, ThinkingTokens: 400000},
			{Model: "helper/small", InputTokens: 1000000, OutputTokens: 1000000},
		}, expectedRunUSD: 4 + 1 + 2, expectedSession: 7},
		{name: "resumed run subtracts the saved totals per model", saved: []types.SessionModelUsage{
			{Model: "claude-opus-5-5", InputTokens: 1000000}, {Model: "helper/small", InputTokens: 1000000},
		}, session: []types.SessionModelUsage{
			{Model: "claude-opus-5-5", InputTokens: 1500000}, {Model: "helper/small", InputTokens: 1000000, OutputTokens: 500000},
		}, expectedRunUSD: 2 + 1, expectedSession: 6 + 1 + 1},
		{name: "a smaller total started again and is taken whole", saved: []types.SessionModelUsage{
			{Model: "claude-opus-5-5", InputTokens: 5000000},
		}, session: []types.SessionModelUsage{
			{Model: "claude-opus-5-5", InputTokens: 1000000},
		}, expectedRunUSD: 4, expectedSession: 4},
		{name: "a model new in the session is taken whole", saved: []types.SessionModelUsage{
			{Model: "claude-opus-5-5", InputTokens: 1000000},
		}, session: []types.SessionModelUsage{
			{Model: "claude-opus-5-5", InputTokens: 1000000}, {Model: "helper/small", OutputTokens: 1000000},
		}, expectedRunUSD: 2, expectedSession: 6},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestRunCostService(t, opusListPrice(), helperPrice)
			usage := types.Usage{Model: "claude-opus-5-5", InputTokens: 1, SessionModels: testCase.session}
			var savedRecord *types.SessionRecord
			if testCase.saved != nil {
				savedRecord = &types.SessionRecord{SessionID: "earlier", SessionModels: testCase.saved}
			}

			priced := service.PriceRun(usage, savedRecord)

			requireCostClose(t, "run cost", testCase.expectedRunUSD, priced.CostUSD)
			requireCostClose(t, "session cost", testCase.expectedSession, priced.SessionCostUSD)
		})
	}
}

// T3: without session models the usage is priced as it is, and the session cost equals the run cost.
func TestPriceRunWithoutSessionModelsUsesTheUsageAsItIs(t *testing.T) {
	service := newTestRunCostService(t, opusListPrice())
	usage := types.Usage{Model: "claude-opus-5-5", InputTokens: 1000000, CacheWriteTokens: 1000000}

	priced := service.PriceRun(usage, nil)

	requireCostClose(t, "run cost", 9, priced.CostUSD)
	requireCostClose(t, "session cost", 9, priced.SessionCostUSD)
}
