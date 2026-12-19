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

// slice28FixRedactor redacts SECRET tokens for metadata tests.
type slice28FixRedactor struct{}

func (slice28FixRedactor) RedactText(text string) string {
	return strings.ReplaceAll(text, "SECRET", "[REDACTED]")
}

// Fix minor/blocker 2: saved copy keeps title and heading links (redacted and bounded) on a second PageReader.
func TestSlice28FixSavedCopyKeepsRedactedTitleAndHeadingLinks(t *testing.T) {
	store := newResearchFacetTestFixture().fileStore
	fetcher := newQuoteVerifierFakeFetcher()
	pageURL := "https://docs.crewai.com/guide"
	html := "<html><head><title>SECRET Guide " + strings.Repeat("x", 500) + "</title></head><body>" +
		"<h2 id=\"tokens\">SECRET headings " + strings.Repeat("y", 500) + "</h2><p>One useful paragraph for the question.</p><p>Two more words.</p><p>Third paragraph.</p></body></html>"
	fetcher.pages[pageURL] = types.FetchedPage{RequestedURL: pageURL, FinalURL: pageURL, StatusCode: 200, MediaType: "text/html", Content: html}
	first := research.NewPageReader(fetcher, webadapters.NewTextExtractor(nil),
		researchrepositories.NewPageCacheRepository(store), slice28FixRedactor{})
	result, err := first.ReadPage(context.Background(), pageURL, "tokens")
	if err != nil || result.Unreadable {
		t.Fatalf("first read failed: %+v err=%v", result, err)
	}
	second := research.NewPageReader(fetcher, webadapters.NewTextExtractor(nil),
		researchrepositories.NewPageCacheRepository(store), slice28FixRedactor{})
	resultSecond, err := second.ReadPage(context.Background(), pageURL, "tokens")
	if err != nil || resultSecond.Unreadable {
		t.Fatalf("second read failed: %+v err=%v", resultSecond, err)
	}
	if len(fetcher.fetchedURLs) != 1 {
		t.Errorf("expected saved copy, got fetches %v", fetcher.fetchedURLs)
	}
	if resultSecond.Title == "" || strings.Contains(resultSecond.Title, "SECRET") || len([]rune(resultSecond.Title)) > 200 {
		t.Errorf("expected redacted bounded title from cache, got %q", resultSecond.Title)
	}
	if len(resultSecond.HeadingLinks) == 0 || strings.Contains(resultSecond.HeadingLinks[0].Title, "SECRET") {
		t.Errorf("expected redacted heading links from cache, got %+v", resultSecond.HeadingLinks)
	}
}

// Fix major 8: an answer naming a URL never read through the tool must not cause a fetch outside gate/budget.
func TestSlice28FixUnreadURLAnswerIsUnknownWithoutFetch(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	unreadURL := "https://docs.crewai.com/unread"
	fixture.fetcher.addPage(unreadURL, "CrewAI returns used tokens in token_usage.\nMore text.\nThird paragraph.")
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai",
		Text: "How does the CrewAI runtime return used tokens in its result object for each task?", Decides: "block:agent.task.cost"}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		output := structuredAnswer("Q1", researchmodels.ResearchAnswerAnswered, "Used tokens are in token_usage.", 1, unreadURL, "block:agent.task.cost")
		return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted, StructuredOutputJSON: json.RawMessage(output)}, nil
	}
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	answers, err := fixture.service().RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if len(fixture.fetcher.fetchedURLs) != 0 {
		t.Errorf("expected no fetch outside the gate/budget, got %v", fixture.fetcher.fetchedURLs)
	}
	if len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerUnknown {
		t.Errorf("expected unknown without a saved page, got %+v", answers)
	}
}

// Fix major 11: concurrent identical searches run once.
type slice28BlockingSearcher struct {
	mutex   sync.Mutex
	calls   int
	release chan struct{}
}

func (searcher *slice28BlockingSearcher) Search(context.Context, string) ([]types.WebSearchResult, error) {
	searcher.mutex.Lock()
	searcher.calls++
	searcher.mutex.Unlock()
	<-searcher.release
	return []types.WebSearchResult{{Title: "Official", URL: "https://docs.crewai.com/a", Snippet: "x"}}, nil
}

func TestSlice28FixConcurrentSameSearchRunsOnce(t *testing.T) {
	searcher := &slice28BlockingSearcher{release: make(chan struct{})}
	toolbox := research.NewResearchToolbox(nil, searcher, []string{"https://docs.crewai.com/"})
	results := make([]string, 2)
	var wait sync.WaitGroup
	wait.Add(2)
	for index := 0; index < 2; index++ {
		go func(slot int) {
			defer wait.Done()
			text, err := toolbox.Execute(context.Background(), "search_web", json.RawMessage(`{"query":"  CrewAI  used tokens "}`))
			if err != nil {
				t.Errorf("search failed: %v", err)
			}
			results[slot] = text
		}(index)
	}
	time.Sleep(20 * time.Millisecond)
	close(searcher.release)
	wait.Wait()
	if searcher.calls != 1 {
		t.Errorf("expected one search call for the same query, got %d", searcher.calls)
	}
	if results[0] == "" || results[0] != results[1] {
		t.Errorf("expected both callers to get the same results, got %q / %q", results[0], results[1])
	}
}

// Fix major 12: final summary names answers by place and the per-question line matches S10-037.
func TestSlice28FixSummaryLinesIncludeAnswersByPlace(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.blocks = []researchmodels.LookupBlock{{Name: "email.send", Says: "Send one email through the configured mailbox."}}
	questions := []researchmodels.ResearchQuestion{
		{ID: "Q1", Framework: "crewai", Text: "What does email.send do?", Decides: "block:email.send"},
		{ID: "Q2", Framework: "crewai", Text: "How does an approval, a check or a send end the crew?", Decides: "block:approval.ask.resume"},
	}
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	if _, err := fixture.service().RunQuestions(context.Background(), intent, questions); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	lines := []string{}
	for _, event := range fixture.base.sink.events {
		if event.Type == "assistant_text" {
			var data types.AssistantTextData
			if json.Unmarshal(event.Data, &data) == nil {
				lines = append(lines, data.Text)
			}
		}
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Question 1 of 2 answered from blocks. Web actions: 0 of 12.") {
		t.Errorf("expected the S10-037 per-question line, got notices:\n%s", joined)
	}
	if !strings.Contains(joined, "Answers by place: blocks=1, framework_page=1") {
		t.Errorf("expected answers by place in the final summary, got notices:\n%s", joined)
	}
}

// Fix major 8 helper: ClaimsFromAnswers marks Go-copied quotes so the verifier skips old page checks.
func TestSlice28FixClaimsFromAnswersMarkQuoteCopied(t *testing.T) {
	answers := []researchmodels.ResearchAnswer{{QuestionID: "Q1", Status: researchmodels.ResearchAnswerAnswered,
		Answer: "CrewAI returns used tokens in token_usage", Paragraph: 1, URL: "https://docs.crewai.com/tokens",
		Decides: "block:agent.task.cost", Quote: "CrewAI returns used tokens in the result token_usage field"}}
	claims := research.ClaimsFromAnswers(answers, "2026-12-18")
	if len(claims) != 1 || len(claims[0].Sources) != 1 || !claims[0].Sources[0].QuoteCopied || claims[0].Sources[0].Quote != answers[0].Quote {
		t.Errorf("expected a claim with a copied quote, got %+v", claims)
	}
}

// Fix major 7: a core that reports no custom tools gets SDK WebSearch/WebFetch, an aligned prompt and a notice.
type slice28NoCustomCore struct {
	*focusedFakeCore
}

func (slice28NoCustomCore) SupportsCustomTools(context.Context) bool { return false }

func TestSlice28FixCapabilityNegotiationFallsBackToSDKToolsAndPrompt(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai",
		Text: "How does the CrewAI runtime return used tokens in its result object for each task?", Decides: "block:agent.task.cost"}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		if strings.Join(request.AllowedTools, ",") != "WebFetch,WebSearch" {
			t.Errorf("expected SDK WebFetch and WebSearch fallback for an official-link question, got %v", request.AllowedTools)
		}
		if !strings.Contains(request.Prompt, "use WebFetch to read the best one") || !strings.Contains(request.Prompt, "use WebSearch to find a better page") ||
			strings.Contains(request.Prompt, "read_page") || strings.Contains(request.Prompt, "search_web") {
			t.Errorf("expected prompt aligned with fallback tools, got:\n%s", request.Prompt)
		}
		return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer("Q1", researchmodels.ResearchAnswerUnknown, "not found", 0, "", "block:agent.task.cost"))}, nil
	}
	dependencies := types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService, ProfileService: fixture.base.profiles,
		CoreAdapter: slice28NoCustomCore{fixture.core}, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(),
	}
	service := research.NewFocusedResearcherService(dependencies, types.FocusedResearcherSettings{WorkingDirectory: researchFacetTestWorkingDirectory},
		fixture.base.logger, fixture.advancingClock())
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	if _, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question}); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	recorded := false
	for _, event := range fixture.base.sink.events {
		if event.Type == "assistant_text" && strings.Contains(string(event.Data), "sdk_web_fallback") {
			recorded = true
		}
	}
	if !recorded {
		t.Errorf("expected sdk_web_fallback notice")
	}
}

// Fix minor: legacy facets align their prompt tool line with the fallback tools they actually send.
type slice28NoCustomFacetCore struct {
	*fakeFacetCore
}

func (slice28NoCustomFacetCore) SupportsCustomTools(context.Context) bool { return false }

func TestSlice28FixLegacyFacetPromptMatchesFallbackTools(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.coreOverride = slice28NoCustomFacetCore{fixture.core}
	_, err := fixture.runFacets()
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	for _, request := range fixture.core.requests {
		if strings.Join(request.AllowedTools, ",") != "WebSearch,WebFetch" {
			t.Errorf("expected SDK fallback tools, got %v", request.AllowedTools)
		}
		if !strings.Contains(request.Prompt, "Use WebSearch to find sources and WebFetch to read them.") || strings.Contains(request.Prompt, "search_web") {
			t.Errorf("expected prompt aligned with SDK tools, got:\n%s", request.Prompt)
		}
	}
}

// Fix major 3 end-to-end: the focused production path saves claims whose quote was copied by Go with QuoteCopied.
func TestSlice28FixFocusedRunResearchSavesCopiedQuoteClaims(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	pageText := "CrewAI returns used tokens in token_usage.\nOther page text."
	fixture.fetcher.addPage(pageURL, pageText)
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		input, err := json.Marshal(map[string]any{"url": pageURL, "question": "used tokens"})
		if err != nil {
			return types.AgentRunResult{}, err
		}
		if _, err := request.ToolExecutor(ctx, "read_page", input); err != nil {
			return types.AgentRunResult{}, err
		}
		output := structuredAnswer("Q1", researchmodels.ResearchAnswerAnswered, "CrewAI returns used tokens in token_usage.", 1, pageURL, "success_criterion:SC1")
		return types.AgentRunResult{SessionID: "sess", StopReason: coreadapters.StopReasonCompleted, StructuredOutputJSON: json.RawMessage(output)}, nil
	}
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	intent.SuccessCriteria = intent.SuccessCriteria[:1]
	intent.SuccessCriteria[0].ID = "SC1"
	claims, err := fixture.service().RunResearch(context.Background(), intent)
	if err != nil {
		t.Fatalf("RunResearch failed: %v", err)
	}
	if len(claims) != 1 || len(claims[0].Sources) != 1 || !claims[0].Sources[0].QuoteCopied ||
		claims[0].Sources[0].Quote != "CrewAI returns used tokens in token_usage." {
		t.Fatalf("expected one saved claim with Go-copied quote, got %+v", claims)
	}
	saved, err := researchrepositories.NewResearchRepository(fixture.base.fileStore).FindClaims()
	if err != nil || len(saved) != 1 || !saved[0].Sources[0].QuoteCopied {
		t.Fatalf("expected the copied-quote claim saved in claims.jsonl, got %+v err=%v", saved, err)
	}
}
