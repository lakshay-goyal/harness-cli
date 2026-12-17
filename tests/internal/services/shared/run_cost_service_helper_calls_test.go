package shared_test

import (
	"context"
	"testing"
	"time"

	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// fakeGenerationCostReader returns fixed costs and keeps the calls it was asked for and the time it was given.
type fakeGenerationCostReader struct {
	costs        []types.ReportedCost
	ranOutOfTime bool
	askedCalls   []types.HelperCall
	waitLimits   []time.Duration
	duringLookup func() // what happens while the reader waits, or nil
	contextError error  // whether the context of the last lookup had ended at its end
}

// ReadGenerationCosts returns the fixed costs.
func (reader *fakeGenerationCostReader) ReadGenerationCosts(ctx context.Context, calls []types.HelperCall, waitLimit time.Duration) types.GenerationCostLookup {
	reader.askedCalls = append(reader.askedCalls, calls...)
	reader.waitLimits = append(reader.waitLimits, waitLimit)
	if reader.duringLookup != nil {
		reader.duringLookup()
	}
	reader.contextError = ctx.Err()
	return types.GenerationCostLookup{Costs: reader.costs, RanOutOfTime: reader.ranOutOfTime}
}

// oneQwenHelperCall is one helper call on the cheap test model.
var oneQwenHelperCall = []types.HelperCall{{GenerationID: "gen-1", Model: "qwen/qwen4-35b-a3b"}}

// helperCost is the recorded cost of one helper call on the cheap test model.
func helperCost(inputTokens int, webSearches int, costUSD float64) types.ReportedCost {
	cost := *qwenReportedCost(inputTokens, 0, costUSD)
	cost.WebSearchRequests = webSearches
	return cost
}

// priceWithHelperCosts prices a usage whose two helper calls have the given records.
func priceWithHelperCosts(t *testing.T, usage types.Usage, costs []types.ReportedCost) types.Usage {
	t.Helper()
	usage.HelperCalls = []types.HelperCall{{GenerationID: "gen-1", Model: "qwen/qwen4-35b-a3b"}, {GenerationID: "gen-2", Model: "qwen/qwen4-35b-a3b"}}
	sessionRepository := sharedrepositories.NewSessionRepository(storage.NewMemoryFileStore())
	pricer := shared.NewRunUsagePricer(newTestRunCostService(t, qwenListPrice()), sessionRepository, &fakeGenerationCostReader{costs: costs}, &testutil.RecordingEventSink{}, testutil.DiscardLogger(), time.Now)
	return pricer.PriceReportedUsage(context.Background(), usage, "")
}

// V02: the main loop used 1,000,000 tokens for $0.20 (twice the list price) and two helpers used 2,000,000 with one search.
func TestPriceReportedUsageUsesTheRecordedCostOfHelperCalls(t *testing.T) {
	testCases := []struct {
		name           string
		costs          []types.ReportedCost
		expectedRunUSD float64
		expectedSource string
	}{
		{name: "every record found: exact, and the search fee is not added again", costs: []types.ReportedCost{helperCost(500000, 1, 0.05), helperCost(1500000, 0, 0.4)},
			expectedRunUSD: 0.2 + 0.05 + 0.4, expectedSource: "openrouter_cost"},
		{name: "no record: estimate with the fee", expectedRunUSD: 0.2 + 0.4 + 0.007, expectedSource: "openrouter_list_price"},
		{name: "only the record with the search", costs: []types.ReportedCost{helperCost(500000, 1, 0.05)},
			expectedRunUSD: 0.2 + 0.05 + 0.3, expectedSource: "openrouter_list_price"},
		{name: "only the record without the search", costs: []types.ReportedCost{helperCost(1500000, 0, 0.4)},
			expectedRunUSD: 0.2 + 0.4 + 0.1 + 0.007, expectedSource: "openrouter_list_price"},
		{name: "more tokens than the session used: the records are not for this run", costs: []types.ReportedCost{helperCost(3000000, 0, 9)},
			expectedRunUSD: 0.2 + 0.4 + 0.007, expectedSource: "openrouter_list_price"},
		{name: "a record of a model the session does not know", costs: []types.ReportedCost{{Model: "other/model", InputTokens: 1, CostUSD: 9}},
			expectedRunUSD: 0.2 + 0.4 + 0.007, expectedSource: "openrouter_list_price"},
		{name: "a record with a cost of 0", costs: []types.ReportedCost{helperCost(2000000, 1, 0)},
			expectedRunUSD: 0.2 + 0.4 + 0.007, expectedSource: "openrouter_list_price"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			usage := types.Usage{SessionModels: []types.SessionModelUsage{qwenSearchTokens(3000000, 0, 1)}, ReportedCost: qwenReportedCost(1000000, 0, 0.2)}

			priced := priceWithHelperCosts(t, usage, testCase.costs)

			requireCostClose(t, "run cost", testCase.expectedRunUSD, priced.CostUSD)
			if priced.CostSource != testCase.expectedSource || len(priced.HelperCalls) != 0 {
				t.Errorf("expected source %q and no ids left, got %q and %+v", testCase.expectedSource, priced.CostSource, priced.HelperCalls)
			}
		})
	}
}

// V02: a run stopped by its budget has no session totals, so the tokens of its helper calls are added to the counted ones.
func TestPriceReportedUsageAddsTheHelperCallsOfAnEarlyEnd(t *testing.T) {
	usage := types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 1000, ReportedCost: qwenReportedCost(1000, 0, 0.2)}

	priced := priceWithHelperCosts(t, usage, []types.ReportedCost{helperCost(500, 0, 0.05)})

	requireCostClose(t, "run cost", 0.25, priced.CostUSD)
	if priced.InputTokens != 1500 || priced.CostSource != types.CostSourceOpenRouterListPrice {
		t.Errorf("expected 1500 tokens and an estimate, got %d and %q", priced.InputTokens, priced.CostSource)
	}
}

// V02: only a run with helper calls asks OpenRouter, and Forge works without a reader.
func TestPriceReportedUsageAsksOnlyForHelperCalls(t *testing.T) {
	sessionRepository := sharedrepositories.NewSessionRepository(storage.NewMemoryFileStore())
	reader := &fakeGenerationCostReader{}
	pricer := shared.NewRunUsagePricer(newTestRunCostService(t, qwenListPrice()), sessionRepository, reader, &testutil.RecordingEventSink{}, testutil.DiscardLogger(), time.Now)

	pricer.PriceReportedUsage(context.Background(), types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(10, 0)}}, "")

	if reader.askedCalls != nil {
		t.Errorf("expected no question to OpenRouter, got %+v", reader.askedCalls)
	}
}

// D98 (2): the totals of the session do not hold the tokens of the second helper call, so nothing is left to estimate. The
// run is still not exact, because the cost of that call is not in the sum.
func TestPriceReportedUsageIsNeverExactWhenAHelperCostIsMissing(t *testing.T) {
	testCases := []struct {
		name           string
		sessionTokens  int
		costs          []types.ReportedCost
		expectedRunUSD float64
		expectedSource string
	}{
		{name: "no record", sessionTokens: 1000000, expectedRunUSD: 0.2, expectedSource: "openrouter_list_price"},
		{name: "one record of two", sessionTokens: 1500000, costs: []types.ReportedCost{helperCost(500000, 0, 0.05)},
			expectedRunUSD: 0.25, expectedSource: "openrouter_list_price"},
		{name: "records that do not fit the totals", sessionTokens: 1000000, costs: []types.ReportedCost{helperCost(500000, 0, 0.05), helperCost(500000, 0, 0.05)},
			expectedRunUSD: 0.2, expectedSource: "openrouter_list_price"},
		{name: "a record with a cost of 0", sessionTokens: 1500000, costs: []types.ReportedCost{helperCost(500000, 0, 0.05), helperCost(0, 0, 0)},
			expectedRunUSD: 0.25, expectedSource: "openrouter_list_price"},
		{name: "every cost is in the sum", sessionTokens: 2000000, costs: []types.ReportedCost{helperCost(500000, 0, 0.05), helperCost(500000, 0, 0.05)},
			expectedRunUSD: 0.3, expectedSource: "openrouter_cost"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			usage := types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(testCase.sessionTokens, 0)}, ReportedCost: qwenReportedCost(1000000, 0, 0.2)}

			priced := priceWithHelperCosts(t, usage, testCase.costs)

			requireCostClose(t, "run cost", testCase.expectedRunUSD, priced.CostUSD)
			if priced.CostSource != testCase.expectedSource || priced.SessionCostSource != testCase.expectedSource {
				t.Errorf("expected source %q for the run and the session, got %q and %q", testCase.expectedSource, priced.CostSource, priced.SessionCostSource)
			}
		})
	}
}

// D103 (F05): the sidecar saw a helper call that it could not read. Its cost is not in the sum, so the run is an estimate,
// also when every other cost is known.
func TestPriceReportedUsageIsNeverExactWithAHelperCallNobodyCouldRead(t *testing.T) {
	testCases := []struct {
		name           string
		hasUnreadable  bool
		helperCalls    []types.HelperCall
		costs          []types.ReportedCost
		sessionTokens  int
		expectedRunUSD float64
		expectedSource string
	}{
		{name: "the only helper call", hasUnreadable: true, sessionTokens: 1000000, expectedRunUSD: 0.2, expectedSource: "openrouter_list_price"},
		{name: "next to a call with a cost", hasUnreadable: true, helperCalls: oneQwenHelperCall, costs: []types.ReportedCost{helperCost(500000, 0, 0.05)},
			sessionTokens: 1500000, expectedRunUSD: 0.25, expectedSource: "openrouter_list_price"},
		{name: "every call was readable", helperCalls: oneQwenHelperCall, costs: []types.ReportedCost{helperCost(500000, 0, 0.05)},
			sessionTokens: 1500000, expectedRunUSD: 0.25, expectedSource: "openrouter_cost"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			usage := types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(testCase.sessionTokens, 0)}, ReportedCost: qwenReportedCost(1000000, 0, 0.2),
				HelperCalls: testCase.helperCalls, HasUnreadableHelperCalls: testCase.hasUnreadable}
			pricer := newWaitingPricer(t, &fakeGenerationCostReader{costs: testCase.costs}, &testutil.RecordingEventSink{})

			priced := pricer.PriceReportedUsage(context.Background(), usage, "")

			requireCostClose(t, "run cost", testCase.expectedRunUSD, priced.CostUSD)
			if priced.CostSource != testCase.expectedSource || priced.HasUnreadableHelperCalls {
				t.Errorf("expected source %q and no mark left, got %q and %v", testCase.expectedSource, priced.CostSource, priced.HasUnreadableHelperCalls)
			}
		})
	}
}

// D113: the sidecar can lose a helper call without noticing it, for example when Forge stops the agent before it sent
// its last log. The run is not called exact then, although every call Forge knows about has its real cost.
func TestPriceReportedUsageIsNeverExactWhenAHelperCallWasLost(t *testing.T) {
	testCases := []struct {
		name           string
		usage          types.Usage
		expectedSource string
	}{
		{name: "the run was stopped early", usage: types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 1000000}, expectedSource: "openrouter_list_price"},
		{name: "the session totals hold tokens nobody reported", usage: types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1500000, 0)}}, expectedSource: "openrouter_list_price"},
		{name: "a normal end with nothing lost", usage: types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1000000, 0)}}, expectedSource: "openrouter_cost"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.usage.ReportedCost = qwenReportedCost(1000000, 0, 0.2)
			pricer := newWaitingPricer(t, &fakeGenerationCostReader{}, &testutil.RecordingEventSink{})

			priced := pricer.PriceReportedUsage(context.Background(), testCase.usage, "")

			if priced.CostSource != testCase.expectedSource {
				t.Errorf("expected source %q, got %q", testCase.expectedSource, priced.CostSource)
			}
		})
	}
}
