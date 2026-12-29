package shared_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

const summaryRunID = "run-counted"

// summaryOfEvents saves the events as one run and builds its summary.
func summaryOfEvents(t *testing.T, runError error, events ...types.Event) *sharedmodels.RunSummary {
	t.Helper()
	store := storage.NewMemoryFileStore()
	eventRepository := sharedrepositories.NewEventRepository(store)
	for index, event := range events {
		event.Seq = int64(index + 1)
		if err := eventRepository.AppendEvent(event); err != nil {
			t.Fatalf("append event %d: %v", index, err)
		}
	}
	service := shared.NewRunSummaryService(types.RunSummaryDependencies{
		SummaryRepository: sharedrepositories.NewRunSummaryRepository(store), EventRepository: eventRepository,
	})
	summary, err := service.BuildRunSummary(summaryRunID, runError)
	if err != nil {
		t.Fatalf("BuildRunSummary: %v", err)
	}
	return summary
}

// finishedCoreRun is the run_finished event of one agent run that used 100 tokens in and 10 out.
func finishedCoreRun(t *testing.T, costUSD float64, costSource string) types.Event {
	t.Helper()
	usage := types.Usage{Model: "m", InputTokens: 100, OutputTokens: 10, CostUSD: costUSD, CostSource: costSource}
	return summaryTestEvent(t, summaryRunID, 0, 0, eventadapters.EventTypeRunFinished,
		types.RunFinishedData{ProfileName: "builder", SessionID: "s", StopReason: "completed", Usage: usage})
}

// modelCallOf is the model_call event of one call of the provider.
func modelCallOf(t *testing.T, provider string, inputTokens int, outputTokens int, costUSD *float64, costSource string) types.Event {
	t.Helper()
	return summaryTestEvent(t, summaryRunID, 0, 0, eventadapters.EventTypeModelCall, types.ModelCallData{Role: "any", Provider: provider,
		Model: "m", InputTokens: inputTokens, OutputTokens: outputTokens, Result: eventadapters.ModelCallResultOK, CostUSD: costUSD, CostSource: costSource})
}

// CB-4: each kind of call is counted from one kind of event, the known sum stays, and the weakest source names the sum.
func TestRunSummaryCountsEachKindOfCallFromOneEvent(t *testing.T) {
	const billed, listPrice, unknown = types.CostSourceOpenRouterCost, types.CostSourceOpenRouterListPrice, types.CostSourceUnknown
	const core, chat, codex = eventadapters.ModelProviderCore, eventadapters.ModelProviderOpenRouter, eventadapters.ModelProviderCodex
	refusedChatCall := summaryTestEvent(t, summaryRunID, 0, 0, eventadapters.EventTypeModelCall,
		types.ModelCallData{Role: types.ModelRoleChat, Provider: chat, Result: eventadapters.ModelCallResultError, CostSource: unknown})
	testCases := []struct {
		name        string
		events      []types.Event
		wantCostUSD *float64
		wantSource  string
		wantTokens  sharedmodels.RunTokenCounts
		wantUnknown int // tokens of an unknown cost
		wantCodex   [2]int
	}{
		{"a retried core call has two runs and one model_call",
			[]types.Event{finishedCoreRun(t, 0.4, billed), finishedCoreRun(t, 0.1, billed), modelCallOf(t, core, 200, 20, floatPointer(0.5), billed)},
			floatPointer(0.5), billed, sharedmodels.RunTokenCounts{Input: 200, Output: 20}, 0, [2]int{}},
		{"a Codex call has no price and keeps the known sum",
			[]types.Event{finishedCoreRun(t, 2.5, billed), modelCallOf(t, codex, 1000, 200, nil, unknown)},
			floatPointer(2.5), billed, sharedmodels.RunTokenCounts{Input: 100, Output: 10}, 0, [2]int{1, 1200}},
		{"an estimate makes the sum an estimate, also when a real cost follows",
			[]types.Event{finishedCoreRun(t, 1, listPrice), finishedCoreRun(t, 1, billed)},
			floatPointer(2), listPrice, sharedmodels.RunTokenCounts{Input: 200, Output: 20}, 0, [2]int{}},
		{"an unknown run keeps the known sum and adds its tokens",
			[]types.Event{finishedCoreRun(t, 0.5, billed), finishedCoreRun(t, 0, unknown)},
			floatPointer(0.5), unknown, sharedmodels.RunTokenCounts{Input: 200, Output: 20}, 110, [2]int{}},
		{"a chat call adds its own cost",
			[]types.Event{finishedCoreRun(t, 3, billed), modelCallOf(t, chat, 40, 2, floatPointer(0.02), billed)},
			floatPointer(3.02), billed, sharedmodels.RunTokenCounts{Input: 140, Output: 12}, 0, [2]int{}},
		{"a chat call without a cost adds its tokens",
			[]types.Event{modelCallOf(t, chat, 40, 2, floatPointer(0.02), billed), modelCallOf(t, chat, 7, 1, nil, unknown)},
			floatPointer(0.02), unknown, sharedmodels.RunTokenCounts{Input: 47, Output: 3}, 8, [2]int{}},
		{"a refused chat call costs nothing",
			[]types.Event{modelCallOf(t, chat, 40, 2, floatPointer(0.02), billed), refusedChatCall},
			floatPointer(0.02), billed, sharedmodels.RunTokenCounts{Input: 40, Output: 2}, 0, [2]int{}},
		{"only unknown runs have no sum", []types.Event{finishedCoreRun(t, 0, unknown)},
			nil, unknown, sharedmodels.RunTokenCounts{Input: 100, Output: 10}, 110, [2]int{}},
		{"no call at all", nil, nil, unknown, sharedmodels.RunTokenCounts{}, 0, [2]int{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := summaryOfEvents(t, nil, testCase.events...)

			hasWantedCost := (summary.CostUSD == nil) == (testCase.wantCostUSD == nil) &&
				(summary.CostUSD == nil || *summary.CostUSD == *testCase.wantCostUSD)
			if !hasWantedCost || summary.CostSource != testCase.wantSource || summary.UnknownCostTokens != testCase.wantUnknown {
				t.Errorf("cost = %v from %s and %d unknown tokens, want %v from %s and %d", textOfCost(summary.CostUSD), summary.CostSource,
					summary.UnknownCostTokens, textOfCost(testCase.wantCostUSD), testCase.wantSource, testCase.wantUnknown)
			}
			if summary.Tokens != testCase.wantTokens || [2]int{summary.CodexCalls, summary.CodexTokens} != testCase.wantCodex {
				t.Errorf("tokens = %+v, Codex = %d calls and %d tokens, want %+v and %v", summary.Tokens, summary.CodexCalls,
					summary.CodexTokens, testCase.wantTokens, testCase.wantCodex)
			}
		})
	}
}

// textOfCost returns the number behind the pointer, or nil, for a readable failure.
func textOfCost(costUSD *float64) any {
	if costUSD == nil {
		return nil
	}
	return *costUSD
}

// CB-4: the role of a model call is no tool name, so the research_facet role is no web call.
func TestRunSummaryCountsNoWebCallForAResearchRole(t *testing.T) {
	call := summaryTestEvent(t, summaryRunID, 0, 0, eventadapters.EventTypeModelCall,
		types.ModelCallData{Role: types.ModelRoleResearchFacet, Provider: eventadapters.ModelProviderCore, Result: eventadapters.ModelCallResultOK})

	if summary := summaryOfEvents(t, nil, call); summary.WebCalls != 0 {
		t.Errorf("web calls = %d, want 0", summary.WebCalls)
	}
}

// CB-4: a summary.json of version 1 still loads. The new counts are then 0.
func TestFindRunSummaryStillReadsVersionOne(t *testing.T) {
	store := storage.NewMemoryFileStore()
	oldSummary := `{"schema_version":1,"run_id":"run-old","result":"ready","cost_usd":0.31,"cost_source":"openrouter_cost","tokens":{"input":5,"output":1,"cached":0}}`
	if err := store.WriteFile(sharedrepositories.RunSummaryPath("run-old"), []byte(oldSummary)); err != nil {
		t.Fatal(err)
	}

	summary, err := sharedrepositories.NewRunSummaryRepository(store).FindRunSummary("run-old")

	if err != nil || summary.SchemaVersion != 1 || summary.CostUSD == nil || *summary.CostUSD != 0.31 || summary.CodexCalls != 0 {
		t.Errorf("summary = %+v (%v), want the old values", summary, err)
	}
}

// OB-4: without an error the result comes from the phases of the run, not from how the person left the screen.
func TestRunSummaryResultComesFromThePhasesOfTheRun(t *testing.T) {
	started := func(phase string) types.Event {
		event := summaryTestEvent(t, summaryRunID, 0, 0, eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: phase})
		event.Phase = phase
		return event
	}
	finished := func(phase string, result string) types.Event {
		event := summaryTestEvent(t, summaryRunID, 0, 0, eventadapters.EventTypePhaseFinished, types.PhaseFinishedData{Phase: phase, Result: result})
		event.Phase = phase
		return event
	}
	const passed, failed, cancelled = eventadapters.PhaseResultPassed, eventadapters.PhaseResultFailed, eventadapters.PhaseResultCancelled
	testCases := []struct {
		name     string
		runError error
		events   []types.Event
		want     string
	}{
		{"the last phase passed", nil, []types.Event{started("design"), finished("design", failed), started("design"), finished("design", passed)}, sharedmodels.RunResultReady},
		{"the last phase failed", nil, []types.Event{started("design"), finished("design", passed), started("build"), finished("build", failed)}, sharedmodels.RunResultFailed},
		{"a phase still waits", nil, []types.Event{started("intake"), finished("intake", passed), started("design")}, sharedmodels.RunResultNeedsYou},
		{"the person stopped the last phase", nil, []types.Event{started("build"), finished("build", cancelled)}, sharedmodels.RunResultNeedsYou},
		{"a chat without a phase", nil, nil, sharedmodels.RunResultReady},
		{"an error of the command wins", errors.New("boom"), []types.Event{started("build"), finished("build", passed)}, sharedmodels.RunResultFailed},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := summaryOfEvents(t, testCase.runError, testCase.events...)

			if summary.Result != testCase.want {
				t.Errorf("result = %q, want %q", summary.Result, testCase.want)
			}
		})
	}
}

// OB-4: a phase that waited since an earlier run gets no second phase_started. When this run worked on it, it needs the
// person until it ends; when the person only chatted, the run is ready.
func TestRunSummaryResultKnowsAPhaseOfAnEarlierRun(t *testing.T) {
	type savedEvent struct{ eventType, data string }
	testCases := []struct {
		name   string
		events []savedEvent
		result string
	}{
		{"the phase goes on and still waits", []savedEvent{
			{eventadapters.EventTypeProgress, `{"label":"interview","done":1,"total":2}`},
		}, sharedmodels.RunResultNeedsYou},
		{"only the start check of the phase ran", []savedEvent{
			{eventadapters.EventTypeFrameworkCheck, `{"result":"ok"}`},
		}, sharedmodels.RunResultNeedsYou},
		{"the phase goes on and passes", []savedEvent{
			{eventadapters.EventTypeProgress, `{"label":"interview","done":2,"total":2}`},
			{eventadapters.EventTypePhaseFinished, `{"phase":"intake","result":"passed"}`},
		}, sharedmodels.RunResultReady},
		{"the person only chats", []savedEvent{
			{eventadapters.EventTypeModelCall, `{"role":"chat","provider":"openrouter","result":"ok","input_tokens":9,"cost_usd":0.1}`},
			{eventadapters.EventTypeWaitingForUser, `{"question_id":"idle","state":"ended","waited_ms":900}`},
		}, sharedmodels.RunResultReady},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			clock := newSteppingClock(0)
			firstProcess := startForgeProcess(fileStore, clock)
			requireAllWorked(t, firstProcess.phases.StartPhase(sharedmodels.PhaseIntake))
			firstProcess.phases.EndRun(context.Background(), nil)
			service := shared.NewRunSummaryService(types.RunSummaryDependencies{
				SummaryRepository: sharedrepositories.NewRunSummaryRepository(fileStore), EventRepository: sharedrepositories.NewEventRepository(fileStore),
			})

			laterProcess := startForgeProcess(fileStore, clock)
			requireAllWorked(t, laterProcess.phases.ContinuePhase(sharedmodels.PhaseIntake)) // it sends no event, because the phase is open
			for _, event := range testCase.events {
				emitOfType(t, laterProcess.events, "run-two", event.eventType, event.data)
			}

			summary, err := service.BuildRunSummary("run-two", nil)
			if err != nil || summary.Result != testCase.result {
				t.Errorf("result = %+v (%v), want %q", summary, err, testCase.result)
			}
		})
	}
}
