package research_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/types"
)

// countingSearcher records every search call and returns a fixed list of results.
type countingSearcher struct {
	mutex   sync.Mutex
	calls   int
	results []types.WebSearchResult
}

func (searcher *countingSearcher) Search(context.Context, string) ([]types.WebSearchResult, error) {
	searcher.mutex.Lock()
	defer searcher.mutex.Unlock()
	searcher.calls++
	return searcher.results, nil
}

// T5/S10-026: the saved page copy is used without a second download, and the same search is run once.
func TestSlice28SavedCopyAndSameSearchAreLoadedOnce(t *testing.T) {
	store := newResearchFacetTestFixture().fileStore
	fetcher := newQuoteVerifierFakeFetcher()
	pageURL := "https://docs.crewai.com/tokens"
	fetcher.addPage(pageURL, "CrewAI returns used tokens in token_usage.\nThe field is read from the result.")
	reader := research.NewPageReader(fetcher, webadapters.NewTextExtractor(nil),
		researchrepositories.NewPageCacheRepository(store), nil)
	first, err := reader.ReadPage(context.Background(), pageURL, "used tokens")
	if err != nil || first.Unreadable {
		t.Fatalf("first read failed: %+v err=%v", first, err)
	}
	secondReader := research.NewPageReader(fetcher, webadapters.NewTextExtractor(nil),
		researchrepositories.NewPageCacheRepository(store), nil)
	second, err := secondReader.ReadPage(context.Background(), pageURL, "result field")
	if err != nil || second.Unreadable {
		t.Fatalf("saved copy read failed: %+v err=%v", second, err)
	}
	if len(fetcher.fetchedURLs) != 1 {
		t.Errorf("expected the saved page copy to avoid a second download, got %v", fetcher.fetchedURLs)
	}

	searcher := &countingSearcher{results: []types.WebSearchResult{
		{Title: "Official docs", URL: "https://docs.crewai.com/tokens", Snippet: "short text"},
		{Title: "Blog", URL: "https://blog.example.com/a", Snippet: "short text"},
	}}
	toolbox := research.NewResearchToolbox(reader, searcher, []string{"https://docs.crewai.com/"})
	firstSearch, err := toolbox.Execute(context.Background(), "search_web", json.RawMessage(`{"query":"CrewAI used tokens"}`))
	if err != nil || !strings.Contains(firstSearch, "Official docs") || strings.Contains(strings.ToLower(firstSearch), "summary:") {
		t.Fatalf("unexpected search result %q err=%v", firstSearch, err)
	}
	secondSearch, err := toolbox.Execute(context.Background(), "search_web", json.RawMessage(`{"query":"  crewai   used tokens "}`))
	if err != nil || secondSearch != firstSearch {
		t.Fatalf("expected the saved search answer %q, got %q err=%v", firstSearch, secondSearch, err)
	}
	if searcher.calls != 1 {
		t.Errorf("expected the same search to run once, got %d calls", searcher.calls)
	}
}

// T4: a stale framework page is not used to answer in Go; Forge starts from the official page instead, and may
// search (WebSearch without a search_web provider) when that page does not answer (feature 012).
func TestSlice28StaleFrameworkPageIsNotUsedForGoAnswer(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.baseTime = time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	// The question names CrewAI, so it is a framework question that starts from the official links (feature 012).
	questions := []researchmodels.ResearchQuestion{
		{ID: "Q1", Framework: "crewai", Text: "How does an approval, a check or a send end the CrewAI crew?", Decides: "block:approval.ask.resume"},
	}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		if strings.Join(request.AllowedTools, ",") != "read_page,WebSearch" {
			t.Errorf("expected the stale page question to use read_page then WebSearch, got %v", request.AllowedTools)
		}
		return types.AgentRunResult{SessionID: "stale", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer("Q1", researchmodels.ResearchAnswerUnknown, "not found", 0, "", "block:approval.ask.resume"))}, nil
	}
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	answers, err := fixture.service().RunQuestions(context.Background(), intent, questions)
	if err != nil {
		t.Fatalf("expected stale answer run to succeed, got %v", err)
	}
	if fixture.core.totalCalls() != 1 || len(answers) != 1 || answers[0].Place == researchmodels.LookupPlaceFrameworkPage {
		t.Errorf("expected the stale framework page not to answer in Go, got %+v calls=%d", answers, fixture.core.totalCalls())
	}
}

// T3: when the SDK lacks custom tools the run uses WebSearch fallback and records that mode in an event.
func TestSlice28CustomToolFallbackIsRecorded(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai",
		Text: "How does the CrewAI runtime return used tokens in its result object for each task?", Decides: "block:agent.task.cost"}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		if strings.Join(request.AllowedTools, ",") != "WebFetch,WebSearch" {
			t.Errorf("expected SDK WebFetch and WebSearch fallback for an official-link question, got %v", request.AllowedTools)
		}
		return types.AgentRunResult{SessionID: "fallback", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer("Q1", researchmodels.ResearchAnswerUnknown, "not found", 0, "", "block:agent.task.cost"))}, nil
	}
	service := research.NewFocusedResearcherService(types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService,
		ProfileService: fixture.base.profiles, CoreAdapter: fixture.core, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(),
	}, types.FocusedResearcherSettings{WorkingDirectory: researchFacetTestWorkingDirectory, CustomToolsUnavailable: true},
		fixture.base.logger, fixture.advancingClock())
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	if _, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question}); err != nil {
		t.Fatalf("fallback run failed: %v", err)
	}
	recorded := false
	for _, event := range fixture.base.sink.events {
		if event.Type == "assistant_text" && strings.Contains(string(event.Data), "sdk_web_fallback") {
			recorded = true
		}
	}
	if !recorded {
		t.Errorf("expected the sdk_web_fallback mode recorded in an event, got %+v", fixture.base.sink.events)
	}
}

// T4/T5: a run that exceeds its total time limit stops cleanly with unknown items and keeps finished answers.
func TestSlice28TotalTimeLimitStopsCleanlyWithUnknown(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai",
		Text: "How does the CrewAI runtime return used tokens in its result object for each task?", Decides: "block:agent.task.cost"}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		<-ctx.Done()
		return types.AgentRunResult{}, ctx.Err()
	}
	service := research.NewFocusedResearcherService(types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService,
		ProfileService: fixture.base.profiles, CoreAdapter: fixture.core, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(),
	}, types.FocusedResearcherSettings{WorkingDirectory: researchFacetTestWorkingDirectory,
		CallTimeout: 2 * time.Second, TotalTimeout: 20 * time.Millisecond}, fixture.base.logger, fixture.advancingClock())
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	answers, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err != nil {
		t.Fatalf("expected a time limit stop to succeed, got %v", err)
	}
	if len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerUnknown {
		t.Errorf("expected unknown at the time limit, got %+v", answers)
	}
}
