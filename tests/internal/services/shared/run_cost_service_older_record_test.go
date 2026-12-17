package shared_test

import (
	"testing"

	"harness_cli/internal/types"
)

// M2: a record of an older Forge keeps only the usage of its latest run. After several runs the earlier ones cannot be
// subtracted, so the session cost is unknown instead of counting them twice.
func TestPriceRunSaysTheSessionCostIsUnknownForAnOlderRecordWithSeveralRuns(t *testing.T) {
	service := newTestRunCostService(t, opusListPrice())
	olderRecord := &types.SessionRecord{SessionID: "old", RunCount: 3, Usage: types.Usage{Model: "claude-opus-5-5", InputTokens: 1000000}}
	usage := types.Usage{Model: "claude-opus-5-5", InputTokens: 1, SessionModels: []types.SessionModelUsage{{Model: "claude-opus-5-5", InputTokens: 3000000}}}

	priced := service.PriceRun(usage, olderRecord)

	if priced.SessionCostSource != types.CostSourceUnknown || priced.SessionCostUSD != 0 {
		t.Errorf("expected an unknown session cost, got %v from %q", priced.SessionCostUSD, priced.SessionCostSource)
	}
}

// M2: an older record of one run is exact, because its saved usage is the whole session so far.
func TestPriceRunKnowsTheSessionCostForAnOlderRecordWithOneRun(t *testing.T) {
	service := newTestRunCostService(t, opusListPrice())
	olderRecord := &types.SessionRecord{SessionID: "old", RunCount: 1, Usage: types.Usage{Model: "claude-opus-5-5", InputTokens: 1000000}}
	usage := types.Usage{Model: "claude-opus-5-5", InputTokens: 1, SessionModels: []types.SessionModelUsage{{Model: "claude-opus-5-5", InputTokens: 3000000}}}

	priced := service.PriceRun(usage, olderRecord)

	requireCostClose(t, "session cost", 12, priced.SessionCostUSD)
}

// M2: the run is unknown too, because the totals of the earlier runs cannot be taken off. Its tokens stay visible.
func TestPriceRunSaysTheRunCostIsUnknownForAnOlderRecordWithSeveralRuns(t *testing.T) {
	service := newTestRunCostService(t, opusListPrice())
	olderRecord := &types.SessionRecord{SessionID: "old", RunCount: 3, Usage: types.Usage{Model: "claude-opus-5-5", InputTokens: 1000000}}
	usage := types.Usage{Model: "claude-opus-5-5", InputTokens: 1, SessionModels: []types.SessionModelUsage{{Model: "claude-opus-5-5", InputTokens: 3000000}}}

	priced := service.PriceRun(usage, olderRecord)

	if priced.CostSource != types.CostSourceUnknown || priced.CostUSD != 0 || priced.UnknownCostTokens != 2000000 {
		t.Errorf("expected an unknown run cost with 2000000 tokens, got %v from %q with %d tokens", priced.CostUSD, priced.CostSource, priced.UnknownCostTokens)
	}
}
