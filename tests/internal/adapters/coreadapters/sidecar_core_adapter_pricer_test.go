package coreadapters_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	coreadapters "harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/types"
)

// sidecarCoreFakePricer answers a fixed price and records what it was asked.
type sidecarCoreFakePricer struct {
	costUSD           float64
	sessionCostUSD    float64
	costSource        string
	reportedUsage     types.Usage
	resumedSessionID  string
	forkedSessionIDs  []string
	sessionCostSource string // blank: the same as costSource
	duringPricing     func() // what happens while the pricer waits for costs, or nil
	contextError      error  // whether the context had ended when the price was ready
}

// RecordForkedSession keeps the id of the new session.
func (pricer *sidecarCoreFakePricer) RecordForkedSession(_ string, forkedSessionID string) {
	pricer.forkedSessionIDs = append(pricer.forkedSessionIDs, forkedSessionID)
}

// PriceReportedUsage fills the fixed price into the usage.
func (pricer *sidecarCoreFakePricer) PriceReportedUsage(ctx context.Context, usage types.Usage, resumedSessionID string) types.Usage {
	pricer.reportedUsage = usage
	pricer.resumedSessionID = resumedSessionID
	if pricer.duringPricing != nil {
		pricer.duringPricing()
	}
	pricer.contextError = ctx.Err()
	usage.CostUSD = pricer.costUSD
	usage.SessionCostUSD = pricer.sessionCostUSD
	usage.CostSource = pricer.costSource
	usage.SessionCostSource = pricer.sessionCostSource
	if usage.SessionCostSource == "" {
		usage.SessionCostSource = pricer.costSource
	}
	return usage
}

// runSidecarCoreWithPricer runs one resumed run on an adapter with the pricer and returns the result and its run_finished data.
func runSidecarCoreWithPricer(t *testing.T, pricer types.RunUsagePricer) (types.AgentRunResult, types.RunFinishedData) {
	t.Helper()
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: sidecarCoreSessionModelsResultJSON}
	adapter := coreadapters.NewSidecarCoreAdapterWithPricer(fixture.starter, fixture.decider, pricer)
	request := sidecarCoreBuilderRequest()
	request.ResumeSessionID = "sess-1"
	sink := &sidecarCoreRecordingSink{}

	result, err := adapter.Run(context.Background(), request, sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return result, sidecarCoreLastRunFinished(t, sink.recordedEvents())
}

// T4: with a pricer the result and run_finished carry the priced usage, not the SDK's own cost figure.
func TestRunReturnsThePricedUsage(t *testing.T) {
	pricer := &sidecarCoreFakePricer{costUSD: 0.5, sessionCostUSD: 2, costSource: types.CostSourceOpenRouterListPrice}

	result, finished := runSidecarCoreWithPricer(t, pricer)

	if result.Usage.CostUSD != 0.5 || result.Usage.CostSource != types.CostSourceOpenRouterListPrice {
		t.Errorf("expected the priced usage, got %+v", result.Usage)
	}
	if pricer.resumedSessionID != "sess-1" || len(pricer.reportedUsage.SessionModels) != 2 {
		t.Errorf("expected the pricer to get the session id and both models, got %q and %+v", pricer.resumedSessionID, pricer.reportedUsage)
	}
	if finished.RunCostUSD == nil || *finished.RunCostUSD != 0.5 || finished.SessionCostUSD == nil || *finished.SessionCostUSD != 2 {
		t.Errorf("expected run cost 0.5 and session cost 2, got %v and %v", finished.RunCostUSD, finished.SessionCostUSD)
	}
}

// T4: an unknown price is null in run_finished, never 0.
func TestRunWritesNullForAnUnknownPrice(t *testing.T) {
	_, finished := runSidecarCoreWithPricer(t, &sidecarCoreFakePricer{costSource: types.CostSourceUnknown})

	if finished.RunCostUSD != nil || finished.SessionCostUSD != nil {
		t.Errorf("expected no costs, got %v and %v", finished.RunCostUSD, finished.SessionCostUSD)
	}
}

// T4: without a pricer the sidecar's own figure stays, as before.
func TestRunWithoutAPricerKeepsTheReportedCost(t *testing.T) {
	result, _ := runSidecarCoreWithPricer(t, nil)

	if result.Usage.CostUSD != 0.25 || result.Usage.CostSource != "" {
		t.Errorf("expected the reported cost 0.25 without a source, got %+v", result.Usage)
	}
}

// V05: a run in a session with an unknown cost still has its own cost in run_finished; only the session cost is null.
func TestRunFinishedKeepsTheRunCostOfAnUnknownSession(t *testing.T) {
	pricer := &sidecarCoreFakePricer{costUSD: 0.5, costSource: types.CostSourceOpenRouterCost, sessionCostSource: types.CostSourceUnknown}

	_, finished := runSidecarCoreWithPricer(t, pricer)

	if finished.RunCostUSD == nil || *finished.RunCostUSD != 0.5 || finished.SessionCostUSD != nil {
		t.Errorf("expected run cost 0.5 and no session cost, got %v and %v", finished.RunCostUSD, finished.SessionCostUSD)
	}
}

// Validation finding 1: a cancelled run takes the usage counted so far from the answer to agent.abort, because Forge no
// longer waits for the run's own answer. An odd usage is ignored.
func TestCancelledRunKeepsTheUsageOfTheAbortAnswer(t *testing.T) {
	testCases := []struct {
		name           string
		abortResult    string
		expectedTokens int
	}{
		{name: "usage counted so far", expectedTokens: 165000,
			abortResult: `{"aborted":true,"usage":{"model":"qwen/qwen4","input_tokens":150000,"output_tokens":15000,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0,"reported_cost":{"model":"qwen/qwen4","input_tokens":150000,"output_tokens":15000,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.75}}}`},
		{name: "no usage", abortResult: `{"aborted":true}`},
		{name: "negative tokens", abortResult: `{"aborted":true,"usage":{"model":"qwen/qwen4","input_tokens":-5,"output_tokens":0}}`},
		{name: "negative overrun", abortResult: `{"aborted":true,"usage":{"model":"qwen/qwen4","input_tokens":5,"output_tokens":0,"over_budget_tokens":-1}}`},
		{name: "negative reported cost", abortResult: `{"aborted":true,"usage":{"model":"qwen/qwen4","input_tokens":5,"output_tokens":0,"reported_cost":{"model":"qwen/qwen4","cost_usd":-1}}}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{action: cancel}}, resultJSON: sidecarCoreDefaultResultJSON}
			fixture.client.abortResultJSON = testCase.abortResult
			pricer := &sidecarCoreFakePricer{costUSD: 0.75, costSource: types.CostSourceOpenRouterListPrice}
			adapter := coreadapters.NewSidecarCoreAdapterWithPricer(fixture.starter, fixture.decider, pricer)

			result, err := adapter.Run(ctx, sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

			assertAborted(t, result, err)
			if tokens := pricer.reportedUsage.InputTokens + pricer.reportedUsage.OutputTokens; tokens != testCase.expectedTokens {
				t.Errorf("expected the pricer to get %d tokens, got %d", testCase.expectedTokens, tokens)
			}
			if hasCost := pricer.reportedUsage.ReportedCost != nil; hasCost != (testCase.expectedTokens > 0) {
				t.Errorf("expected a reported cost only with usable usage, got %+v", pricer.reportedUsage.ReportedCost)
			}
		})
	}
}

// A fork is recorded with the pricer, so the first run of the new session has a known cost.
func TestForkRecordsTheNewSessionWithThePricer(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.forkResultJSON = `{"session_id":"sess-fork"}`
	pricer := &sidecarCoreFakePricer{}
	adapter := coreadapters.NewSidecarCoreAdapterWithPricer(fixture.starter, fixture.decider, pricer)

	_, err := adapter.Fork(context.Background(), "sess-1")

	if err != nil || len(pricer.forkedSessionIDs) != 1 || pricer.forkedSessionIDs[0] != "sess-fork" {
		t.Errorf("expected the fork recorded once, got %v (error %v)", pricer.forkedSessionIDs, err)
	}
}

// D103 (F01): Ctrl-C after the model has finished reaches the pricer, which can wait for the costs of helper calls.
func TestRunPassesAnAbortToThePricer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pricer := &sidecarCoreFakePricer{costSource: types.CostSourceOpenRouterListPrice, duringPricing: cancel}
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: sidecarCoreSessionModelsResultJSON}
	adapter := coreadapters.NewSidecarCoreAdapterWithPricer(fixture.starter, fixture.decider, pricer)

	if _, err := adapter.Run(ctx, sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{}); err != nil {
		t.Fatalf("expected the finished run, got %v", err)
	}

	if !errors.Is(pricer.contextError, context.Canceled) {
		t.Errorf("expected the pricer to see the abort, got %v", pricer.contextError)
	}
}

// D103 (F05): the pricer hears that the sidecar could not read a helper call.
func TestRunTellsThePricerAboutAHelperCallNobodyCouldRead(t *testing.T) {
	pricer := &sidecarCoreFakePricer{costSource: types.CostSourceOpenRouterListPrice}
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: strings.Replace(sidecarCoreSessionModelsResultJSON, `"cost_usd":0.25,`, `"cost_usd":0.25,"has_unreadable_helper_calls":true,`, 1)}
	adapter := coreadapters.NewSidecarCoreAdapterWithPricer(fixture.starter, fixture.decider, pricer)

	if _, err := adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{}); err != nil {
		t.Fatalf("expected the finished run, got %v", err)
	}

	if !pricer.reportedUsage.HasUnreadableHelperCalls {
		t.Errorf("expected the mark of the sidecar, got %+v", pricer.reportedUsage)
	}
}
