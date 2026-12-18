package shared

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/types"
)

// The longest waits for the cost records of one run. They appear 6 to 11 seconds late.
const (
	helperCostWaitLimit = 15 * time.Second
	// shortHelperCostWaitLimit is the limit after a lookup that ran out of time, so a slow OpenRouter does not stop the
	// user again after every run (D98).
	shortHelperCostWaitLimit = 2 * time.Second
)

// helperCostWaitNotice tells the user why Forge stands still after a run.
const helperCostWaitNotice = "Forge is waiting up to 15 seconds for OpenRouter to tell the real cost of the web pages and searches. It does this after each step that used the web."

type runUsagePricer struct {
	runCostService    types.RunCostService
	sessionRepository types.SessionRepository
	generationCosts   types.GenerationCostReader
	eventSink         types.EventSink
	logger            *slog.Logger
	currentTime       func() time.Time

	mutex              sync.Mutex // guards the two fields below, because runs can end at the same time (ADR 0005)
	userKnowsAboutWait bool
	lastLookupRanOut   bool
}

// NewRunUsagePricer builds the pricer the sidecar core calls: it asks for the real cost of helper calls, loads the
// resumed session's record and prices the run.
func NewRunUsagePricer(runCostService types.RunCostService, sessionRepository types.SessionRepository, generationCosts types.GenerationCostReader,
	eventSink types.EventSink, logger *slog.Logger, currentTime func() time.Time) types.RunUsagePricer {
	return &runUsagePricer{runCostService: runCostService, sessionRepository: sessionRepository, generationCosts: generationCosts, eventSink: eventSink, logger: logger, currentTime: currentTime}
}

// PriceReportedUsage prices one run. What the sidecar said about its helper calls is only needed for the price, so it is
// removed.
func (pricer *runUsagePricer) PriceReportedUsage(ctx context.Context, usage types.Usage, resumedSessionID string) types.Usage {
	if len(usage.HelperCalls) > 0 {
		usage.HelperCosts = pricer.readHelperCosts(ctx, usage.HelperCalls)
	}
	pricedUsage := pricer.priceInSession(usage, resumedSessionID)
	pricedUsage.HelperCalls = nil
	pricedUsage.HasUnreadableHelperCalls = false
	return pricedUsage
}

// priceInSession prices the run as a part of its session. A resumed session whose record is missing or cannot be read has
// an unknown cost, because nobody can say which tokens were counted before.
func (pricer *runUsagePricer) priceInSession(usage types.Usage, resumedSessionID string) types.Usage {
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

// readHelperCosts asks OpenRouter what the helper calls cost. A cost nobody could read stays an estimate. After an abort
// there is no wait, so the user is not told about one.
func (pricer *runUsagePricer) readHelperCosts(ctx context.Context, helperCalls []types.HelperCall) []types.ReportedCost {
	if ctx.Err() != nil {
		return nil
	}
	waitLimit, isFirstWait := pricer.startWait()
	if isFirstWait {
		pricer.tellUserAboutWait()
	}
	lookup := pricer.generationCosts.ReadGenerationCosts(ctx, helperCalls, waitLimit)
	pricer.rememberLookup(lookup)
	if len(lookup.Costs) < len(helperCalls) {
		pricer.logger.Info("OpenRouter has no cost yet for some helper calls; their cost is an estimate", "helper_calls", len(helperCalls), "costs_found", len(lookup.Costs))
	}
	return lookup.Costs
}

// startWait returns how long the next lookup may wait, and whether it is the first one of this process.
func (pricer *runUsagePricer) startWait() (time.Duration, bool) {
	pricer.mutex.Lock()
	defer pricer.mutex.Unlock()
	isFirstWait := !pricer.userKnowsAboutWait
	pricer.userKnowsAboutWait = true
	if pricer.lastLookupRanOut {
		return shortHelperCostWaitLimit, isFirstWait
	}
	return helperCostWaitLimit, isFirstWait
}

// rememberLookup notes whether the lookup ran out of time. One that found nothing, because OpenRouter refused or the user
// stopped Forge, says nothing about the time.
func (pricer *runUsagePricer) rememberLookup(lookup types.GenerationCostLookup) {
	pricer.mutex.Lock()
	defer pricer.mutex.Unlock()
	if lookup.RanOutOfTime || len(lookup.Costs) > 0 {
		pricer.lastLookupRanOut = lookup.RanOutOfTime
	}
}

// tellUserAboutWait shows why Forge stands still. A failure is only logged: the price matters more.
func (pricer *runUsagePricer) tellUserAboutWait() {
	now := pricer.currentTime()
	runID, err := NewPolicyRunID(now)
	if err == nil {
		err = EmitNotice(pricer.eventSink, runID, now, helperCostWaitNotice)
	}
	if err != nil {
		pricer.logger.Warn("could not tell the user about the wait for the real cost", "error", err)
	}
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
