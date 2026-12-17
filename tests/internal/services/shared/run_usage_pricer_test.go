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
	pricer := shared.NewRunUsagePricer(newTestRunCostService(t, opusListPrice()), sessionRepository, &fakeGenerationCostReader{}, &testutil.RecordingEventSink{}, testutil.DiscardLogger(), time.Now)

	resumed := pricer.PriceReportedUsage(context.Background(), opusSessionUsage(1_500_000), "sess-1")
	newSession := pricer.PriceReportedUsage(context.Background(), opusSessionUsage(1_500_000), "")

	requireCostClose(t, "resumed run cost", 2, resumed.CostUSD)
	requireCostClose(t, "resumed session cost", 6, resumed.SessionCostUSD)
	requireCostClose(t, "new session cost", 6, newSession.CostUSD)
}

// Validation finding 4: the saved record of a resumed session is missing, so nobody knows what was counted before.
func TestPriceReportedUsageIsUnknownWhenTheResumedSessionHasNoRecord(t *testing.T) {
	sessionRepository := sharedrepositories.NewSessionRepository(storage.NewMemoryFileStore())
	pricer := shared.NewRunUsagePricer(newTestRunCostService(t, opusListPrice()), sessionRepository, &fakeGenerationCostReader{}, &testutil.RecordingEventSink{}, testutil.DiscardLogger(), time.Now)

	priced := pricer.PriceReportedUsage(context.Background(), opusSessionUsage(1_500_000), "sess-2")

	if priced.CostSource != types.CostSourceUnknown || priced.CostUSD != 0 || priced.UnknownCostTokens != 1_500_000 {
		t.Errorf("expected an unknown cost for 1500000 tokens, got %+v", priced)
	}
}

// A forked session starts counting at zero, so its first run is priced whole and is known.
func TestPriceReportedUsageOfAForkedSessionIsKnown(t *testing.T) {
	sessionRepository := sharedrepositories.NewSessionRepository(storage.NewMemoryFileStore())
	pricer := shared.NewRunUsagePricer(newTestRunCostService(t, opusListPrice()), sessionRepository, &fakeGenerationCostReader{}, &testutil.RecordingEventSink{}, testutil.DiscardLogger(), time.Now)

	pricer.RecordForkedSession("sess-1", "sess-fork")
	priced := pricer.PriceReportedUsage(context.Background(), opusSessionUsage(1_000_000), "sess-fork")

	requireCostClose(t, "first run of the fork", 4, priced.CostUSD)
	requireCostClose(t, "session cost of the fork", 4, priced.SessionCostUSD)
	if priced.CostSource != types.CostSourceClaudeListPrice {
		t.Errorf("expected a known source, got %q", priced.CostSource)
	}
}

// T3: when the saved session cannot be read, nobody knows which tokens were counted before, so the cost is unknown.
func TestPriceReportedUsageIsUnknownWhenTheSessionCannotBeRead(t *testing.T) {
	sessionRepository := sharedrepositories.NewSessionRepository(testutil.FailingFileStore{})
	pricer := shared.NewRunUsagePricer(newTestRunCostService(t, opusListPrice()), sessionRepository, &fakeGenerationCostReader{}, &testutil.RecordingEventSink{}, testutil.DiscardLogger(), time.Now)

	priced := pricer.PriceReportedUsage(context.Background(), opusSessionUsage(1000), "sess-1")

	if priced.CostSource != types.CostSourceUnknown || priced.CostUSD != 0 {
		t.Errorf("expected an unknown cost of 0, got %+v", priced)
	}
}
