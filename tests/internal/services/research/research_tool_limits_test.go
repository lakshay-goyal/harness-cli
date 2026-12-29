package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// searchingFacetCore is a fake model that searches for ever until the budget stops it, then never answers until the
// last turn without tools. It also feeds the budget like the sidecar gate does.
type searchingFacetCore struct {
	mutex         sync.Mutex
	allowedWeb    int
	requests      []types.AgentRunRequest
	failLastTurns map[string]bool
	// lastTurnOutputs and lastTurnErrors replace the normal answer of a facet's last turn.
	lastTurnOutputs map[string]string
	lastTurnErrors  map[string]error
}

func (core *searchingFacetCore) Run(_ context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.mutex.Lock()
	core.requests = append(core.requests, request)
	core.mutex.Unlock()
	if len(request.AllowedTools) == 0 {
		return core.answerLastTurn(request, sink)
	}
	facet := researchFacetFromPrompt(request.Prompt)
	if facet == "" {
		return types.AgentRunResult{}, errors.New("fake searching core: no facet in prompt")
	}
	core.searchUntilStopped(request, facet, sink)
	return types.AgentRunResult{SessionID: "session-" + facet, StopReason: coreadapters.StopReasonMaxTurns}, nil
}

func (core *searchingFacetCore) searchUntilStopped(request types.AgentRunRequest, facet string, sink types.EventSink) {
	budget, _ := request.ToolBudget.(*shared.ToolBudget)
	if budget == nil {
		return
	}
	for counter := 0; ; counter++ {
		input := json.RawMessage(fmt.Sprintf(`{"query":"experts run this process by hand %s %d"}`, facet, counter))
		decision, notices := budget.CheckCall("WebSearch", input)
		emitNotices(request.RunID, notices, sink)
		if !decision.Allow {
			return
		}
		core.mutex.Lock()
		core.allowedWeb++
		core.mutex.Unlock()
		budget.ObserveToolCall(fmt.Sprintf("call-%s-%d", facet, counter), "WebSearch", input)
		// A useful answer text has words of the facet's question, so only the limit stops the fake model.
		text := "How experts run this process by hand: cadence, sequencing, personalization depth, follow-up timing."
		more := budget.ObserveToolResult(fmt.Sprintf("call-%s-%d", facet, counter), false, text)
		emitNotices(request.RunID, more, sink)
	}
}

func (core *searchingFacetCore) answerLastTurn(request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	facet := strings.TrimPrefix(request.ResumeSessionID, "session-")
	if request.ResumeSessionID == "" {
		return types.AgentRunResult{}, errors.New("last turn has no session id")
	}
	if core.failLastTurns[facet] {
		return types.AgentRunResult{SessionID: request.ResumeSessionID, StopReason: coreadapters.StopReasonError, FinalText: ""}, nil
	}
	if err := core.lastTurnErrors[facet]; err != nil {
		return types.AgentRunResult{SessionID: request.ResumeSessionID, StopReason: coreadapters.StopReasonError}, err
	}
	if output := core.lastTurnOutputs[facet]; output != "" {
		return types.AgentRunResult{SessionID: request.ResumeSessionID, StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(output)}, nil
	}
	output := `{"facet":"` + facet + `","claims":[{"fact":"final claim for ` + facet + `","meaning":"final meaning for ` + facet + `","level":"must","applies_to":["draft"],"sources":[{"url":"https://example.com/doc","quote":"quote","primary":true}]}]}`
	emitNotices(request.RunID, nil, sink)
	return types.AgentRunResult{SessionID: request.ResumeSessionID, StopReason: coreadapters.StopReasonCompleted, FinalText: "final answer",
		StructuredOutputJSON: json.RawMessage(output)}, nil
}

func (core *searchingFacetCore) Fork(context.Context, string) (string, error) { return "", nil }

func emitNotices(runID string, notices []types.ToolLimitData, sink types.EventSink) {
	for _, notice := range notices {
		event, err := eventadapters.NewEvent(runID, eventadapters.EventTypeToolLimit, notice)
		if err == nil {
			_ = sink.Emit(event)
		}
	}
}

// T3: a fake model that searches for ever makes at most 12 web calls in the whole research run and still answers.
func TestResearchStopsAFakeModelThatSearchesForEver(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fake := &searchingFacetCore{failLastTurns: map[string]bool{}}
	fixture.coreOverride = shared.NewToolLimitCoreAdapter(fake)

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected the research phase to succeed, got %v", err)
	}
	if fake.allowedWeb > 12 || fake.allowedWeb == 0 {
		t.Errorf("expected at most 12 web actions in the whole run, got %d", fake.allowedWeb)
	}
	if len(claims) != len(researchFacetTestOrder()) {
		t.Errorf("expected one answer per facet, got %d claims", len(claims))
	}
	lastTurns := 0
	for _, request := range fake.requests {
		if len(request.AllowedTools) == 0 {
			lastTurns++
		}
	}
	if lastTurns != len(researchFacetTestOrder()) {
		t.Errorf("expected one last answer turn per facet, got %d", lastTurns)
	}
}

// T4: the last turn request has the session id and no tools, and its answer is kept.
func TestResearchLastTurnUsesTheSameSessionWithoutToolsAndKeepsItsAnswer(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fake := &searchingFacetCore{failLastTurns: map[string]bool{}}
	fixture.coreOverride = shared.NewToolLimitCoreAdapter(fake)

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if len(claims) == 0 {
		t.Fatalf("expected the last turn's answers kept")
	}
	lastTurnFound := false
	for _, request := range fake.requests {
		if len(request.AllowedTools) != 0 {
			continue
		}
		lastTurnFound = true
		if request.ResumeSessionID == "" || !strings.HasPrefix(request.ResumeSessionID, "session-") {
			t.Errorf("expected the session id of the first run, got %q", request.ResumeSessionID)
		}
		if request.Prompt != shared.ToolBudgetLastTurnPrompt {
			t.Errorf("expected the last-turn prompt, got %q", request.Prompt)
		}
		if request.MaxTurns != 7 {
			t.Errorf("expected max_turns rounds + 2 (7), got %d", request.MaxTurns)
		}
	}
	if !lastTurnFound {
		t.Errorf("expected a last answer turn without tools")
	}
}

// T4: when the last turn fails too, earlier topics stay and this one is unknown; the phase succeeds.
func TestResearchLastTurnFailureKeepsEarlierTopicsAndMakesOneUnknown(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fake := &searchingFacetCore{failLastTurns: map[string]bool{researchmodels.ClaimFacetPlatform: true}}
	fixture.coreOverride = shared.NewToolLimitCoreAdapter(fake)

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected the phase to succeed with an unknown facet, got %v", err)
	}
	if len(claims) != len(researchFacetTestOrder())-1 {
		t.Errorf("expected the other five facets' claims kept, got %d", len(claims))
	}
	for _, claim := range claims {
		if claim.Facet == researchmodels.ClaimFacetPlatform {
			t.Errorf("expected platform to be unknown with no claim, got %+v", claim)
		}
	}
	progress, loadErr := fixture.progressRepositoryForChecks().FindFacetProgress()
	if loadErr != nil {
		t.Fatalf("expected saved progress, got %v", loadErr)
	}
	if record := researchFacetRecord(t, progress, researchmodels.ClaimFacetPlatform); record.ClaimCount != 0 || record.FailureCode != "" ||
		(record.Status != researchmodels.FacetStatusStaged && record.Status != researchmodels.FacetStatusAppended) {
		t.Errorf("expected the failed facet kept as unknown with no claims, got %+v", record)
	}
	// 013 SR-2: the reason of the empty result is in the log.
	if logText := fixture.logBuffer.String(); !strings.Contains(logText, "gave no answer") || !strings.Contains(logText, "stopped at error") {
		t.Errorf("expected the reason of the missing answer in the log, got %s", logText)
	}
}

// T10: a resumed facet starts its tool count from the saved progress, not from zero.
func TestResearchResumeContinuesTheSavedToolCount(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fake := &searchingFacetCore{failLastTurns: map[string]bool{}}
	fixture.coreOverride = shared.NewToolLimitCoreAdapter(fake)
	progress := researchFacetPendingProgress()
	for index := range progress.Facets {
		if progress.Facets[index].Facet != researchmodels.ClaimFacetPlatform {
			continue
		}
		progress.Facets[index].Status = researchmodels.FacetStatusRunning
		progress.Facets[index].Attempts = 1
		progress.Facets[index].RunID = "run-20261128T090000-ffffff"
		progress.Facets[index].WebCallsUsed = 2
		progress.Facets[index].ToolCallsUsed = 2
	}
	researchFacetSeedProgress(t, fixture.memoryStore, progress)

	_, err := fixture.runFacets()
	if err != nil {
		t.Fatalf("expected the resumed run to succeed, got %v", err)
	}
	seenResume := false
	for _, request := range fake.requests {
		if len(request.AllowedTools) == 0 || !strings.Contains(request.Prompt, "Research facet: "+researchmodels.ClaimFacetPlatform) {
			continue
		}
		seenResume = true
		budget, ok := request.ToolBudget.(*shared.ToolBudget)
		if !ok || budget == nil {
			t.Fatalf("expected a budget on the resumed run")
		}
		if budget.Stats().WebCalls < 2 || budget.Stats().TotalToolCalls < 2 {
			t.Errorf("expected the resumed budget to continue from 2 web calls, got %+v", budget.Stats())
		}
	}
	if !seenResume {
		t.Errorf("expected the resumed facet to run")
	}
}

// MINOR regression: a deep research resume seeds the shared web limiter from the saved progress, so five facets of
// 8 web actions already used all 40 and the resumed facet gets none.
func TestResearchDeepResumeSeedsTheSharedWebCap(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fake := &searchingFacetCore{failLastTurns: map[string]bool{}}
	fixture.coreOverride = shared.NewToolLimitCoreAdapter(fake)
	progress := researchFacetPendingProgress()
	for index := range progress.Facets {
		facet := progress.Facets[index].Facet
		if facet == researchmodels.ClaimFacetPlatform {
			progress.Facets[index].Status = researchmodels.FacetStatusRunning
			progress.Facets[index].Attempts = 1
			progress.Facets[index].RunID = "run-20261128T090000-ffffff"
			continue
		}
		progress.Facets[index].Status = researchmodels.FacetStatusAppended
		progress.Facets[index].RunID = "run-20261128T090000-00000" + string(rune('1'+index))
		progress.Facets[index].WebCallsUsed = 8
		progress.Facets[index].ToolCallsUsed = 8
	}
	researchFacetSeedProgress(t, fixture.memoryStore, progress)
	intent := researchFacetSignedIntent()
	intent.DeepResearch = true

	claims, err := fixture.service().RunFacets(shared.WithPersonRequest(context.Background(), true), intent)

	if err != nil {
		t.Fatalf("expected the deep resume to succeed, got %v", err)
	}
	if fake.allowedWeb != 0 {
		t.Errorf("expected no web actions allowed after 5 facets used the shared 40 cap, got %d", fake.allowedWeb)
	}
	if len(claims) != 1 {
		t.Errorf("expected the resumed facet's last-turn answer saved, got %d claims", len(claims))
	}
}

// MINOR regression: a resumed facet seeds every saved budget counter, including per-tool counts.
func TestResearchResumeSeedsAllSavedBudgetCounters(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fake := &searchingFacetCore{failLastTurns: map[string]bool{}}
	fixture.coreOverride = shared.NewToolLimitCoreAdapter(fake)
	progress := researchFacetPendingProgress()
	for index := range progress.Facets {
		if progress.Facets[index].Facet == researchmodels.ClaimFacetPlatform {
			progress.Facets[index].Status = researchmodels.FacetStatusRunning
			progress.Facets[index].Attempts = 1
			progress.Facets[index].RunID = "run-20261128T090000-ffffff"
			progress.Facets[index].WebCallsUsed = 1
			progress.Facets[index].ToolCallsUsed = 2
			progress.Facets[index].ToolCallsRefused = 1
			progress.Facets[index].ToolCallsRepeated = 1
			progress.Facets[index].ToolCallsByTool = map[string]int{"WebFetch": 1, "WebSearch": 1}
			continue
		}
		progress.Facets[index].Status = researchmodels.FacetStatusRunning
	}
	researchFacetSeedProgress(t, fixture.memoryStore, progress)

	_, err := fixture.runFacets()
	if err != nil {
		t.Fatalf("expected the resume to succeed, got %v", err)
	}
	var resumedBudget *shared.ToolBudget
	for _, request := range fake.requests {
		if len(request.AllowedTools) == 0 || !strings.Contains(request.Prompt, "Research facet: "+researchmodels.ClaimFacetPlatform) {
			continue
		}
		resumedBudget, _ = request.ToolBudget.(*shared.ToolBudget)
	}
	if resumedBudget == nil {
		t.Fatalf("expected the resumed facet budget")
	}
	stats := resumedBudget.Stats()
	if stats.Used < 3 || stats.TotalToolCalls < 3 || stats.WebCalls < 2 || stats.Repeated != 1 || stats.Refused < 2 {
		t.Errorf("expected all saved counters restored and continued, got %+v", stats)
	}
	if stats.CallsByTool["WebFetch"] != 1 || stats.CallsByTool["WebSearch"] != 2 {
		t.Errorf("expected the saved per-tool counts and the new search, got %+v", stats.CallsByTool)
	}
}

// M2 regression: a headless RunFacets must not trust deep_research saved in the intent file.
func TestResearchHeadlessIgnoresDeepResearchInIntent(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fake := &searchingFacetCore{failLastTurns: map[string]bool{}}
	fixture.coreOverride = shared.NewToolLimitCoreAdapter(fake)
	intent := researchFacetSignedIntent()
	intent.DeepResearch = true

	_, err := fixture.service().RunFacets(context.Background(), intent)

	if err != nil {
		t.Fatalf("expected headless research to finish, got %v", err)
	}
	foundFirst := false
	for _, request := range fake.requests {
		if len(request.AllowedTools) == 0 || !strings.Contains(request.Prompt, "Research facet: ") {
			continue
		}
		foundFirst = true
		budget, ok := request.ToolBudget.(*shared.ToolBudget)
		if !ok || budget == nil {
			t.Fatalf("expected a budget on the research request")
		}
		if budget.MaxWebCalls != 3 || budget.SharedWeb.Total() != 12 || budget.SharedWeb.PerQuestion() != 3 {
			t.Errorf("expected the normal 12/3 caps for headless research, got web=%d total=%d per=%d",
				budget.MaxWebCalls, budget.SharedWeb.Total(), budget.SharedWeb.PerQuestion())
		}
		break
	}
	if !foundFirst {
		t.Fatalf("expected a research facet request")
	}
}
