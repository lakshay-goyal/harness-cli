package shared

import (
	"context"
	"log/slog"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/types"
)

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
