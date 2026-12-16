package shared_test

import (
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// opusSessionUsage is a usage whose session totals are the given input tokens on Opus.
func opusSessionUsage(inputTokens int) types.Usage {
	return types.Usage{Model: "claude-opus-5-5", InputTokens: inputTokens, CostUSD: 99,
		SessionModels: []types.SessionModelUsage{{Model: "claude-opus-5-5", InputTokens: inputTokens}}}
}

// T3, T4: the pricer the core adapter calls subtracts the totals saved for the resumed session.
func TestPriceReportedUsageSubtractsTheSavedSession(t *testing.T) {
	sessionRepository := sharedrepositories.NewSessionRepository(storage.NewMemoryFileStore())
	savedRecord := &types.SessionRecord{SessionID: "sess-1", SessionModels: opusSessionUsage(1_000_000).SessionModels}
	if err := sessionRepository.SaveSession(savedRecord); err != nil {
		t.Fatalf("save the session: %v", err)
	}
	pricer := shared.NewRunUsagePricer(newTestRunCostService(opusListPrice()), sessionRepository, testutil.DiscardLogger())

	resumed := pricer.PriceReportedUsage(opusSessionUsage(1_500_000), "sess-1")
	newSession := pricer.PriceReportedUsage(opusSessionUsage(1_500_000), "")
	missingRecord := pricer.PriceReportedUsage(opusSessionUsage(1_500_000), "sess-2")

	requireCostClose(t, "resumed run cost", 2, resumed.CostUSD)
	requireCostClose(t, "resumed session cost", 6, resumed.SessionCostUSD)
	requireCostClose(t, "new session cost", 6, newSession.CostUSD)
	requireCostClose(t, "cost without a saved record", 6, missingRecord.CostUSD)
}

// T3: when the saved session cannot be read, nobody knows which tokens were counted before, so the cost is unknown.
func TestPriceReportedUsageIsUnknownWhenTheSessionCannotBeRead(t *testing.T) {
	sessionRepository := sharedrepositories.NewSessionRepository(testutil.FailingFileStore{})
	pricer := shared.NewRunUsagePricer(newTestRunCostService(opusListPrice()), sessionRepository, testutil.DiscardLogger())

	priced := pricer.PriceReportedUsage(opusSessionUsage(1000), "sess-1")

	if priced.CostSource != types.CostSourceUnknown || priced.CostUSD != 0 {
		t.Errorf("expected an unknown cost of 0, got %+v", priced)
	}
}
