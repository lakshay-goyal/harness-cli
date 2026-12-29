package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice29NewsIntent is the demo news email request signed with the research test hash for each framework.
func slice29NewsIntent(framework string) *intakemodels.IntentContract {
	intent := testutil.NewNewsEmailIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Version: slice29Version(framework)}
	intent.Outputs = []intakemodels.NamedSource{{Name: "digest", Value: "email to owner@example.com"}}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: researchFacetTestHash}
	return intent
}

// slice29Version gives each framework a target version for shared cache isolation tests.
func slice29Version(framework string) string {
	if framework == intakemodels.FrameworkCrewAI {
		return "1.15.52"
	}
	if framework == intakemodels.FrameworkLangGraph {
		return "1.3.4"
	}
	return ""
}

// slice29TemplateMatcher builds the real matcher with the embedded recipes and the fixture store's earlier workflows.
func slice29TemplateMatcher(store types.FileStore) types.TemplateMatchService {
	recipes := intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
	earlier := researchrepositories.NewEarlierWorkflowRepository(store)
	return research.NewTemplateMatchService(recipes, earlier, testutil.DiscardLogger())
}

// slice29FixtureService builds the focused service with the slice 29 dependencies.
func slice29FixtureService(fixture *focusedResearcherTestFixture, cache types.SharedResearchCacheRepository,
	change types.FrameworkChangeService) types.FocusedResearcherService {
	dependencies := types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService,
		ProfileService: fixture.base.profiles, CoreAdapter: fixture.core, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(), WebSearcher: fixture.searcher,
		LookupBlocks: fixture.blocks, FrameworkChangeService: change, SharedCache: cache,
		TemplateMatcher:           slice29TemplateMatcher(fixture.base.fileStore),
		RecipeRepository:          intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory),
		EarlierWorkflowRepository: researchrepositories.NewEarlierWorkflowRepository(fixture.base.fileStore),
	}
	return research.NewFocusedResearcherService(dependencies, types.FocusedResearcherSettings{
		WorkingDirectory: researchFacetTestWorkingDirectory, CallTimeout: 2 * time.Second,
	}, fixture.base.logger, fixture.advancingClock())
}

// slice29TemplateSpec loads the real feed-digest-email template spec.
func slice29TemplateSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()
	catalogue, err := definitions.DefaultTemplateCatalogue()
	if err != nil {
		t.Fatalf("template catalogue: %v", err)
	}
	template, found := catalogue.Template("feed-digest-email")
	if !found {
		t.Fatalf("feed-digest-email template missing")
	}
	copied := *template.Spec
	return &copied
}

// Feature 013 (live run): "no email" in the goal is no email output, so design is told that the email template differs.
func TestTemplateMatchingIgnoresARefusedOutput(t *testing.T) {
	matcher := slice29TemplateMatcher(storage.NewMemoryFileStore())
	intent := slice29NewsIntent(intakemodels.FrameworkTypeScript)
	intent.Goal = "Every Monday save a news summary to out/report.md. No email, no accounts."
	intent.Outputs = []intakemodels.NamedSource{{Name: "report", Value: "out/report.md"}}
	intent.SuccessCriteria = []intakemodels.SuccessCriterion{{ID: "SC1", Text: "The workflow sends zero emails"}}

	matches, err := matcher.MatchTemplates(context.Background(), intent, intent.Target)

	if err != nil {
		t.Fatalf("MatchTemplates: %v", err)
	}
	for _, match := range matches {
		if match.TemplateID != "feed-digest-email" {
			continue
		}
		if slices.Contains(match.Matched, "output:email") || !slices.Contains(match.Diff, "output: email not in request") {
			t.Errorf("matched %v, differs %v; want the email output as a difference", match.Matched, match.Diff)
		}
		return
	}
	t.Fatal("the feed-digest-email template was not scored")
}

// T1: template matching scores trigger/source/output/processing/keywords and returns the differing parts.
func TestSlice29TemplateMatchingScoresDiffsAndSources(t *testing.T) {
	store := storage.NewMemoryFileStore()
	earlierSpec := slice29TemplateSpec(t)
	earlierSpec.ID = "my-earlier-news-digest"
	earlierSpec.Target = &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript}
	if err := designrepositories.NewSpecRepository(store).SaveSpec("spec.yaml", earlierSpec); err != nil {
		t.Fatalf("seed earlier workflow: %v", err)
	}
	matcher := slice29TemplateMatcher(store)
	intent := slice29NewsIntent(intakemodels.FrameworkTypeScript)

	matches, err := matcher.MatchTemplates(context.Background(), intent, intent.Target)

	if err != nil {
		t.Fatalf("MatchTemplates: %v", err)
	}
	if len(matches) < 3 {
		t.Fatalf("expected template, recipe and earlier workflow matches, got %+v", matches)
	}
	best := matches[0]
	if best.TemplateID != "feed-digest-email" || best.Kind != researchmodels.TemplateMatchKindTemplate {
		t.Fatalf("expected feed-digest-email as best match, got %+v", best)
	}
	if best.Score < researchmodels.StrongMatchThreshold || !best.Strong || best.BaseDesign == nil {
		t.Errorf("expected a strong template match with a base design, got score=%d strong=%v base=%v", best.Score, best.Strong, best.BaseDesign != nil)
	}
	if len(best.Matched) == 0 || !strings.Contains(strings.Join(best.Matched, ","), "trigger:schedule") {
		t.Errorf("expected matched tags to include trigger:schedule, got %v", best.Matched)
	}
	if !strings.Contains(strings.Join(best.Diff, "\n"), "source") {
		t.Errorf("expected the missing feed/rss source tag in the diff, got %v", best.Diff)
	}
	foundWorkflow, foundRecipe := false, false
	for _, match := range matches[1:] {
		if matches[0].Score < match.Score {
			t.Errorf("expected matches sorted by score, got %d before %d", matches[0].Score, match.Score)
		}
		if match.Kind == researchmodels.TemplateMatchKindWorkflow && match.TemplateID == "my-earlier-news-digest" {
			foundWorkflow = true
		}
		if match.Kind == researchmodels.TemplateMatchKindRecipe {
			foundRecipe = true
		}
	}
	if !foundWorkflow || !foundRecipe {
		t.Errorf("expected earlier workflow=%v and recipe=%v matches, got %+v", foundWorkflow, foundRecipe, matches)
	}
}

// T1/S04-062: the same request in all six frameworks finds the same template; only the framework questions differ.
func TestSlice29SameRequestAllSixFrameworksFindsSameTemplateWithDifferentFrameworkQuestions(t *testing.T) {
	questionTexts := map[string]string{}
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			fixture := newFocusedResearcherTestFixture(t)
			service := slice29FixtureService(fixture, nil, &testutil.FakeFrameworkChangeService{})
			intent := slice29NewsIntent(framework)
			matcher := slice29TemplateMatcher(fixture.base.fileStore)
			match, err := matcher.MatchTemplate(context.Background(), intent, intent.Target)
			if err != nil || match == nil || match.TemplateID != "feed-digest-email" {
				t.Fatalf("expected the same feed-digest-email template for %s, got %+v err=%v", framework, match, err)
			}
			sources := research.LookupSources{Blocks: fixture.blocks, FrameworkPages: map[string]string{framework: assets.FrameworkPage(framework)}}
			questions := research.BuildGoQuestions(intent, framework, match, sources)
			if len(questions) != 1 {
				t.Fatalf("expected only the framework question for a complete template, got %+v", questions)
			}
			if questions[0].AnsweredBy != researchmodels.AnsweredByFrameworkPage {
				t.Errorf("expected framework question answered from the framework page, got %q", questions[0].AnsweredBy)
			}
			questionTexts[framework] = questions[0].Text
			answers, answerErr := service.RunQuestions(context.Background(), intent, questions)
			if answerErr != nil {
				t.Fatalf("RunQuestions framework question: %v", answerErr)
			}
			if len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerAnswered {
				t.Errorf("expected the framework question answered from the framework page for %s, got %+v", framework, answers)
			}
			claims, err := service.RunResearch(context.Background(), intent)
			if err != nil {
				t.Fatalf("RunResearch: %v", err)
			}
			if fixture.core.totalCalls() != 0 || len(fixture.fetcher.fetchedURLs) != 0 {
				t.Errorf("expected zero model and web calls for a matching template, got model=%d web=%v", fixture.core.totalCalls(), fixture.fetcher.fetchedURLs)
			}
			templateFactFound, quoteChecked := false, false
			for _, claim := range claims {
				for _, source := range claim.Sources {
					if source.Source == "template" && strings.HasPrefix(source.URL, "forge://template/feed-digest-email") {
						templateFactFound = true
						if claim.Status == researchmodels.ClaimStatusQuoteChecked && claim.CheckedAt != nil {
							quoteChecked = true
						}
					}
				}
			}
			if !templateFactFound || !quoteChecked {
				t.Errorf("expected template facts with source template and quote_checked, got %+v", claims)
			}
			saved, err := researchrepositories.NewResearchRepository(fixture.base.fileStore).FindTemplateMatch()
			if err != nil || saved == nil || !saved.Strong || saved.BaseDesign == nil || saved.TemplateID != "feed-digest-email" {
				t.Errorf("expected saved strong template match with base design, got %+v err=%v", saved, err)
			}
		})
	}
	seen := map[string]string{}
	for framework, text := range questionTexts {
		for other, otherText := range seen {
			if text == otherText {
				t.Errorf("frameworks %s and %s have the same framework question %q", framework, other, text)
			}
		}
		seen[framework] = text
	}
}

// T2/S04-026..030/S04-061: open questions carry the JSON fields, are built in Go for missing settings, drop
// questions without decides/other frameworks/legal when not allowed, dedupe and stop at five, and the small model
// call adds at most two.
func TestSlice29OpenQuestionsShapeGoBuildFilterDedupeAndModelLimit(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.blocks = []researchmodels.LookupBlock{{Name: "email.send", Says: "Send one email through the configured mailbox.", Settings: []string{"to", "subject", "body"}}}
	intent := slice29NewsIntent(intakemodels.FrameworkAgentSDK)
	matcher := slice29TemplateMatcher(fixture.base.fileStore)
	match, err := matcher.MatchTemplate(context.Background(), intent, intent.Target)
	if err != nil || match == nil {
		t.Fatalf("match template: %v %+v", err, match)
	}
	delete(match.BaseDesign.Nodes[6].Settings, "to") // email.send node required setting to
	sources := research.LookupSources{Blocks: fixture.blocks, FrameworkPages: map[string]string{"agent-sdk": assets.FrameworkPage("agent-sdk")}}
	questions := research.BuildGoQuestions(intent, "agent-sdk", match, sources)
	missingFound := false
	for _, question := range questions {
		if question.Decides == "block:email.send.settings.to" {
			missingFound = true
		}
		if question.ID == "" || question.Framework != "agent-sdk" || question.Text == "" || question.Decides == "" || question.AnsweredBy == "" {
			t.Errorf("expected full question JSON fields, got %+v", question)
		}
	}
	if !missingFound {
		t.Errorf("expected a Go-built question for the unfilled required setting, got %+v", questions)
	}
	encoded, err := json.Marshal(questions[0])
	if err != nil {
		t.Fatalf("marshal question: %v", err)
	}
	for _, field := range []string{`"id"`, `"framework"`, `"text"`, `"decides"`, `"answered_by"`} {
		if !strings.Contains(string(encoded), field) {
			t.Errorf("expected question JSON to carry %s, got %s", field, encoded)
		}
	}

	filtered := research.FilterResearchQuestions([]researchmodels.ResearchQuestion{
		{ID: "Q1", Framework: "agent-sdk", Text: "How does block A work?", Decides: "block:email.send.settings.to"},
		{ID: "Q2", Framework: "agent-sdk", Text: "Dropped without decision"},
		{ID: "Q3", Framework: "crewai", Text: "Another framework question", Decides: "framework:crewai.connector"},
		{ID: "Q4", Framework: "agent-sdk", Text: "How does block A work?", Decides: "duplicate"},
		{ID: "Q5", Framework: "agent-sdk", Text: "Is this legal under GDPR consent rules?", Decides: "legal:gdpr"},
		{ID: "Q6", Framework: "agent-sdk", Text: "How does tool limits work?", Decides: "framework:agent-sdk.tool_limits"},
	}, "agent-sdk", intent)
	if len(filtered) != 2 {
		t.Fatalf("expected duplicate/no-decides/other-framework/legal dropped, got %+v", filtered)
	}
	intent.RegulatedDomain = "finance"
	legalKept := research.FilterResearchQuestions([]researchmodels.ResearchQuestion{
		{ID: "Q1", Framework: "agent-sdk", Text: "Is this legal under GDPR consent rules?", Decides: "legal:gdpr"},
	}, "agent-sdk", intent)
	if len(legalKept) != 1 {
		t.Errorf("expected legal question allowed for a regulated domain, got %+v", legalKept)
	}

	noTemplateFixture := newFocusedResearcherTestFixture(t)
	noTemplateFixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		if strings.Contains(request.Prompt, "research_questions:") {
			payload := `{"questions":[
				{"id":"M1","framework":"agent-sdk","text":"How does the connector read one page?","decides":"block:http.read.settings.url","answered_by":"web"},
				{"id":"M2","framework":"agent-sdk","text":"How does the agent stop at the step cap?","decides":"block:agent.task.settings.step_cap","answered_by":"web"},
				{"id":"M3","framework":"agent-sdk","text":"Third model question over the limit","decides":"block:log.write.settings.level","answered_by":"web"},
				{"id":"M4","framework":"agent-sdk","text":"Dropped model question without decides","answered_by":"web"},
				{"id":"M5","framework":"crewai","text":"Other framework model question","decides":"framework:crewai.x","answered_by":"web"},
				{"id":"M6","framework":"agent-sdk","text":"Is this legal advice?","decides":"legal:advice","answered_by":"web"}]}`
			return types.AgentRunResult{SessionID: "questions", StopReason: coreadapters.StopReasonCompleted, StructuredOutputJSON: json.RawMessage(payload)}, nil
		}
		questionID := questionIDFromFocusedPrompt(request.Prompt)
		return types.AgentRunResult{SessionID: "research", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer(questionID, researchmodels.ResearchAnswerUnknown, "not found", 0, "", "block:http.read.settings.url"))}, nil
	}
	// No template matcher and no recipe repository here: the fallback success-criteria Go question plus at most 2 model questions.
	noTemplateFixture.base.profiles.profile.AllowedTools = append([]string{}, noTemplateFixture.base.profiles.profile.AllowedTools...)
	deps := types.FocusedResearcherDependencies{
		PhaseService: noTemplateFixture.base.phase, IntentService: noTemplateFixture.base.intentService,
		ProfileService: noTemplateFixture.base.profiles, CoreAdapter: noTemplateFixture.core, EventSink: noTemplateFixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(noTemplateFixture.base.fileStore),
		AnswerRepository:   noTemplateFixture.answersRepository, PageReader: noTemplateFixture.pageReader(),
	}
	noTemplateService := research.NewFocusedResearcherService(deps, types.FocusedResearcherSettings{
		WorkingDirectory: researchFacetTestWorkingDirectory, CallTimeout: 2 * time.Second,
	}, noTemplateFixture.base.logger, noTemplateFixture.advancingClock())
	noTemplateIntent := slice29NewsIntent(intakemodels.FrameworkAgentSDK)
	noTemplateIntent.SuccessCriteria = noTemplateIntent.SuccessCriteria[:1]
	if _, err := noTemplateService.RunResearch(context.Background(), noTemplateIntent); err != nil {
		t.Fatalf("RunResearch with model questions: %v", err)
	}
	answers, err := noTemplateFixture.answersRepository.FindAnswers()
	if err != nil {
		t.Fatalf("FindAnswers: %v", err)
	}
	if len(answers) > 5 || len(answers) < 3 {
		t.Fatalf("expected at most 5 questions and only 2 model-added (at least 3 answers), got %d: %+v", len(answers), answers)
	}
	joined := ""
	for _, answer := range answers {
		joined += answer.Question + "\n"
	}
	if strings.Contains(joined, "Third model question over the limit") || strings.Contains(joined, "Dropped model question without decides") ||
		strings.Contains(joined, "Other framework model question") || strings.Contains(joined, "Is this legal advice?") {
		t.Errorf("expected over-limit/dropped model questions filtered, got:\n%s", joined)
	}
}

// T2: a question answered_by block/framework_page/cache does not start a web researcher.
func TestSlice29NonWebQuestionDoesNotStartResearchModelOrWeb(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.blocks = []researchmodels.LookupBlock{{Name: "email.send", Says: "Send one email through the configured mailbox.", Settings: []string{"subject"}}}
	service := slice29FixtureService(fixture, nil, nil)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: "What does email.send do?",
		Decides: "block:email.send", AnsweredBy: researchmodels.AnsweredByBlock}
	answers, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err != nil {
		t.Fatalf("RunQuestions: %v", err)
	}
	if fixture.core.totalCalls() != 0 || len(fixture.fetcher.fetchedURLs) != 0 {
		t.Errorf("expected zero model/web calls for a local block answer, got model=%d web=%v", fixture.core.totalCalls(), fixture.fetcher.fetchedURLs)
	}
	if len(answers) != 1 || answers[0].Place != researchmodels.LookupPlaceBlocks {
		t.Errorf("expected a block answer, got %+v", answers)
	}
}

// T2/S04-025: the framework validator runs before listing questions and again before saving; its error stops research.
func TestSlice29FrameworkValidatorRunsBeforeAndAfterResearch(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	change := &testutil.FakeFrameworkChangeService{}
	service := slice29FixtureService(fixture, nil, change)
	intent := slice29NewsIntent(intakemodels.FrameworkAgentSDK)
	if _, err := service.RunResearch(context.Background(), intent); err != nil {
		t.Fatalf("RunResearch: %v", err)
	}
	if len(change.ContinueCalls) < 2 {
		t.Fatalf("expected framework validator before questions and before saving, got %v", change.ContinueCalls)
	}
	for _, call := range change.ContinueCalls {
		if call != "research" {
			t.Errorf("expected every continuation check to be for research, got %v", change.ContinueCalls)
		}
	}

	blocked := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"research start": errors.New("wrong framework")}}
	blockedFixture := newFocusedResearcherTestFixture(t)
	blockedService := slice29FixtureService(blockedFixture, nil, blocked)
	if _, err := blockedService.RunResearch(context.Background(), intent); err == nil {
		t.Fatalf("expected start framework error")
	}
	if blockedFixture.core.totalCalls() != 0 || len(blockedFixture.fetcher.fetchedURLs) != 0 {
		t.Errorf("expected no model or web calls after framework error")
	}
}

// T3: researcher_focused keeps found facts, marks the rest unknown at the 120-second limit, and shows events with
// distinct times while a model call waits; quote-only facts never satisfy a must rule.
func TestSlice29ResearcherFocusedLimitUnknownProgressAndQuoteOnlyMust(t *testing.T) {
	if research.DefaultFocusedResearchTimeout != 120*time.Second {
		t.Errorf("expected the focused research total limit to be 120 seconds, got %v", research.DefaultFocusedResearchTimeout)
	}
	fixture := newFocusedResearcherTestFixture(t)
	fixture.searcher = &countingSearcher{results: []types.WebSearchResult{{Title: "CrewAI docs", URL: "https://docs.crewai.com/tokens", Snippet: "tokens"}}}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		select {
		case <-time.After(40 * time.Millisecond):
		case <-ctx.Done():
			return types.AgentRunResult{}, ctx.Err()
		}
		questionID := questionIDFromFocusedPrompt(request.Prompt)
		return types.AgentRunResult{SessionID: "slow", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer(questionID, researchmodels.ResearchAnswerUnknown, "not found", 0, "", "block:agent.task.cost"))}, nil
	}
	customService := research.NewFocusedResearcherService(types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService,
		ProfileService: fixture.base.profiles, CoreAdapter: fixture.core, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(),
	}, types.FocusedResearcherSettings{WorkingDirectory: researchFacetTestWorkingDirectory,
		CallTimeout: time.Second, TotalTimeout: 2 * time.Second, PulseInterval: 5 * time.Millisecond},
		fixture.base.logger, fixture.advancingClock())
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai",
		Text: "How does the CrewAI runtime return used tokens in its result object for each task?", Decides: "block:agent.task.cost"}
	answers, err := customService.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err != nil {
		t.Fatalf("RunQuestions: %v", err)
	}
	if len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerUnknown {
		t.Errorf("expected the unanswered question marked unknown, got %+v", answers)
	}
	saved, err := fixture.answersRepository.FindAnswers()
	if err != nil || len(saved) != 1 {
		t.Errorf("expected the answer saved immediately, got %+v err=%v", saved, err)
	}
	seenTimes := map[int64]bool{}
	progressCount := 0
	var lastTime time.Time
	for _, event := range fixture.base.sink.events {
		if event.At.IsZero() {
			continue
		}
		seenTimes[event.At.UnixNano()] = true
		if event.Type == "progress" {
			progressCount++
		}
		if !lastTime.IsZero() && event.At.Sub(lastTime) > 15*time.Second {
			t.Errorf("expected no silence over 15 seconds, got %v", event.At.Sub(lastTime))
		}
		lastTime = event.At
	}
	if len(seenTimes) < 2 || progressCount == 0 {
		t.Errorf("expected distinct event times and progress during research, got %d times, %d progress", len(seenTimes), progressCount)
	}

	status, _, _ := research.DecideClaimStatus(true, []types.SourceCheck{{Outcome: research.SourceOutcomeQuoteChecked, Domain: "docs.crewai.com"}}, false)
	if status == researchmodels.ClaimStatusVerified || status == researchmodels.ClaimStatusQuoteChecked {
		t.Errorf("a quote-only fact must never satisfy a must rule or pass as checked, got %s", status)
	}
	shouldStatus, _, _ := research.DecideClaimStatus(false, []types.SourceCheck{{Outcome: research.SourceOutcomeQuoteChecked, Domain: "docs.crewai.com"}}, false)
	if shouldStatus != researchmodels.ClaimStatusQuoteChecked {
		t.Errorf("expected a non-load-bearing quote-only fact marked quote_checked, got %s", shouldStatus)
	}
}

// T4: shared cache path and key, 30-day reuse, framework/version isolation, public-facts-only, address/URL
// redaction and reuse before a web call.
func TestSlice29SharedCachePathKeyFreshnessIsolationAndRedaction(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewSharedResearchCacheRepository(store)
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	intent.Inputs = []intakemodels.NamedSource{{Name: "feed", Value: "https://secret.example/feed"}}
	intent.Goal = "Every hour email owner@example.com a private digest from https://secret.example/feed"
	question := "How does CrewAI return used tokens in its result?"

	if _, cacheable := research.SanitizeQuestionForCache("What does https://secret.example/feed return?", intent); cacheable {
		t.Errorf("expected a question holding an intent URL not cacheable")
	}
	if _, cacheable := research.SanitizeQuestionForCache("What does owner@example.com receive?", intent); cacheable {
		t.Errorf("expected a question holding an intent email not cacheable")
	}
	redactionIntent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	redactionIntent.Goal = "project alpha"
	if key, cacheable := research.SanitizeQuestionForCache("How does project alpha use CrewAI tokens?", redactionIntent); cacheable {
		t.Errorf("expected a question containing a project value rejected rather than redacted, got key %q", key)
	}
	answer := researchmodels.ResearchAnswer{QuestionID: "Q1", Status: researchmodels.ResearchAnswerAnswered,
		Answer: "CrewAI returns used tokens in token_usage.", URL: "https://docs.crewai.com/tokens",
		Quote: "Used tokens come from the token_usage field.", Decides: "block:agent.task.cost"}
	version := research.CacheVersionForTarget(intakemodels.FrameworkCrewAI, intent.Target)
	if version != "1.15.52" {
		t.Errorf("expected cache version from the target, got %q", version)
	}
	cacheQuestion := researchmodels.ResearchQuestion{ID: "Q1", Text: question, Decides: "block:agent.task.cost"}
	if err := research.SaveSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version, cacheQuestion, intent, answer, now); err != nil {
		t.Fatalf("SaveSharedCachedAnswerForQuestion: %v", err)
	}
	hash, _ := research.SharedCacheQuestionHash(question, intent)
	files, err := slice29ListAllFiles(store)
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one shared cache file, got %v err=%v", files, err)
	}
	wantPath := researchrepositories.SharedResearchCacheFileName(intakemodels.FrameworkCrewAI, version, hash)
	if files[0] != wantPath || !strings.HasPrefix(files[0], "cache/research/crewai-1.15.52/") || !strings.HasSuffix(files[0], ".json") {
		t.Errorf("expected cache path %s, got %s", wantPath, files[0])
	}
	data, _ := store.ReadFile(files[0])
	for _, marker := range []string{"owner@example.com", "secret.example", "private digest", question} {
		if strings.Contains(string(data), marker) {
			t.Errorf("shared cache must not hold project data %q: %s", marker, data)
		}
	}
	for _, marker := range []string{"docs.crewai.com", "token_usage", "2026-12-18"} {
		if !strings.Contains(string(data), marker) {
			t.Errorf("shared cache entry must hold source, quote and date %q: %s", marker, data)
		}
	}
	if _, found := research.LookupSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version, cacheQuestion, intent, now.AddDate(0, 0, 30)); !found {
		t.Errorf("expected cache reused on day 30")
	}
	if _, found := research.LookupSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version, cacheQuestion, intent, now.AddDate(0, 0, 31)); found {
		t.Errorf("expected cache expired after 30 days")
	}
	otherFramework := slice29NewsIntent(intakemodels.FrameworkLangGraph).Target
	otherVersion := research.CacheVersionForTarget(intakemodels.FrameworkLangGraph, otherFramework)
	if _, found := research.LookupSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkLangGraph, otherVersion, cacheQuestion, intent, now); found {
		t.Errorf("expected a CrewAI answer never reused for LangGraph")
	}
	if _, found := research.LookupSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, "2.0.0", cacheQuestion, intent, now); found {
		t.Errorf("expected a CrewAI answer never reused for another version")
	}

	leaky := answer
	leaky.Quote = "Email owner@example.com for the private digest."
	if err := research.SaveSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version,
		researchmodels.ResearchQuestion{ID: "Q2", Text: "Another public question about tokens?", Decides: "block:agent.task.cost"}, intent, leaky, now); err != nil {
		t.Fatalf("leaky save: %v", err)
	}
	filesAfter, _ := slice29ListAllFiles(store)
	if len(filesAfter) != len(files) {
		t.Errorf("expected an answer/quote with an intent email not cached, got files %v", filesAfter)
	}
	if err := research.SaveSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version,
		researchmodels.ResearchQuestion{ID: "Q3", Text: "What does https://secret.example/feed return?", Decides: "block:agent.task.cost"}, intent, answer, now); err != nil {
		t.Fatalf("url question save: %v", err)
	}
	filesAfterURL, _ := slice29ListAllFiles(store)
	if len(filesAfterURL) != len(files) {
		t.Errorf("expected a question with an intent URL not cached, got files %v", filesAfterURL)
	}
}

// T4: a fresh shared cache answer is used before any web or model call, and a model answer is cached without project data.
func TestSlice29SharedCacheUsedBeforeWebAndSavedAfterResearch(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	cacheStore := storage.NewMemoryFileStore()
	cacheRepository := researchrepositories.NewSharedResearchCacheRepository(cacheStore)
	questionText := "Where is consumption accounting stored for an agent run in CrewAI?"
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	version := research.CacheVersionForTarget(intakemodels.FrameworkCrewAI, intent.Target)
	answer := researchmodels.ResearchAnswer{QuestionID: "Q1", Status: researchmodels.ResearchAnswerAnswered,
		Answer: "CrewAI returns used tokens in token_usage.", URL: "https://docs.crewai.com/tokens",
		Quote: "Used tokens come from the token_usage field.", Decides: "block:agent.task.cost"}
	savedOn := fixture.baseTime.AddDate(0, 0, -20)
	if err := research.SaveSharedCachedAnswerForQuestion(cacheRepository, intakemodels.FrameworkCrewAI, version,
		researchmodels.ResearchQuestion{ID: "Q1", Text: questionText, Decides: "block:agent.task.cost"}, intent, answer, savedOn); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		return types.AgentRunResult{}, errors.New("model must not be called on a cache hit")
	}
	service := slice29FixtureService(fixture, cacheRepository, nil)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: questionText,
		Decides: "block:agent.task.cost", AnsweredBy: researchmodels.AnsweredByWeb}
	answers, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err != nil {
		t.Fatalf("RunQuestions cache hit: %v", err)
	}
	if fixture.core.totalCalls() != 0 || len(fixture.fetcher.fetchedURLs) != 0 {
		t.Errorf("expected cache used before model/web, got calls=%d web=%v", fixture.core.totalCalls(), fixture.fetcher.fetchedURLs)
	}
	if len(answers) != 1 || answers[0].Place != researchmodels.LookupPlaceCache || answers[0].Answer != answer.Answer || answers[0].Quote != answer.Quote {
		t.Errorf("expected the cached answer, got %+v", answers)
	}
	if len(answers) == 1 && answers[0].Retrieved != savedOn.UTC().Format("2006-01-02") {
		t.Errorf("retrieved = %q, want the day of the cache entry", answers[0].Retrieved)
	}

	// A fresh run after web research stores the answer with source, quote and date, never project data.
	saveFixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	pageText := "CrewAI returns used tokens in token_usage.\nOther text."
	saveFixture.fetcher.addPage(pageURL, pageText)
	saveFixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		input, err := json.Marshal(map[string]any{"url": pageURL, "question": "used tokens"})
		if err != nil {
			return types.AgentRunResult{}, err
		}
		if _, err := request.ToolExecutor(ctx, "read_page", input); err != nil {
			return types.AgentRunResult{}, err
		}
		return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer("Q1", researchmodels.ResearchAnswerAnswered, "Used tokens are in token_usage.", 1, pageURL, "block:agent.task.cost"))}, nil
	}
	saveService := slice29FixtureService(saveFixture, cacheRepository, nil)
	saveIntent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	saveIntent.Goal = "Every hour email owner@example.com a private digest"
	saveQuestion := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: questionText,
		Decides: "block:agent.task.cost", AnsweredBy: researchmodels.AnsweredByWeb}
	if _, err := saveService.RunQuestions(context.Background(), saveIntent, []researchmodels.ResearchQuestion{saveQuestion}); err != nil {
		t.Fatalf("RunQuestions save cache: %v", err)
	}
	files, err := slice29ListAllFiles(cacheStore)
	if err != nil || len(files) == 0 {
		t.Fatalf("expected a shared cache file after research, got %v err=%v", files, err)
	}
	for _, file := range files {
		data, _ := storeRead(t, cacheStore, file)
		if strings.Contains(string(data), "owner@example.com") || strings.Contains(string(data), "private digest") {
			t.Errorf("email or goal reached the shared cache: %s", data)
		}
		if !strings.Contains(string(data), pageURL) && !strings.Contains(string(data), "token_usage") {
			t.Errorf("expected shared cache source and quote, got %s", data)
		}
	}
}

// storeRead reads a file from a FileStore in a test helper.
func storeRead(t *testing.T, store types.FileStore, filePath string) ([]byte, error) {
	t.Helper()
	return store.ReadFile(filePath)
}

// slice29ListAllFiles lists every file under cache/research through the store's recursive lister when present.
func slice29ListAllFiles(store types.FileStore) ([]string, error) {
	if lister, ok := store.(interface {
		ListAllFiles(string) ([]string, error)
	}); ok {
		return lister.ListAllFiles("cache/research")
	}
	return store.ListFiles("cache/research")
}

// T5: S04-009/010 output lists open questions with status and ends with time and web actions; S04-032 each framework
// has its typical open question.
func TestSlice29ResearchOutputListsQuestionsTemplateTimeAndWebActions(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	service := slice29FixtureService(fixture, nil, nil)
	intent := slice29NewsIntent(intakemodels.FrameworkLangGraph)
	if _, err := service.RunResearch(context.Background(), intent); err != nil {
		t.Fatalf("RunResearch: %v", err)
	}
	joined := ""
	for _, event := range fixture.base.sink.events {
		var data types.AssistantTextData
		if json.Unmarshal(event.Data, &data) == nil {
			joined += data.Text + "\n"
		}
	}
	for _, wanted := range []string{"Found a matching template", "News digest by email", "langgraph", "Still open:", "Research finished in", "web actions"} {
		if !strings.Contains(joined, wanted) {
			t.Errorf("expected research output to contain %q, got:\n%s", wanted, joined)
		}
	}
	for _, framework := range intakemodels.FrameworkOptions() {
		question, found := research.FrameworkOpenQuestion(framework)
		if !found || question.Framework != framework || question.Text == "" || question.Decides == "" {
			t.Errorf("expected a typical open question for %s, got %+v found=%v", framework, question, found)
		}
	}
}

// Feature 013: the answer "no" to one question does not take the first word of the next answer away.
func TestTemplateMatchingKeepsTheAnswerAfterANo(t *testing.T) {
	matcher := slice29TemplateMatcher(storage.NewMemoryFileStore())
	scores := map[string]int{}
	for _, packagesAnswer := range []string{"yes", "no"} {
		intent := slice29NewsIntent(intakemodels.FrameworkTypeScript)
		intent.Goal = "Every morning read the news"
		intent.SuccessCriteria = nil
		intent.Outputs = nil
		intent.Assumptions = []intakemodels.Assumption{{Slot: "install_packages", Value: packagesAnswer}, {Slot: "accounts", Value: "digest account"}}
		matches, err := matcher.MatchTemplates(context.Background(), intent, intent.Target)
		if err != nil {
			t.Fatalf("MatchTemplates: %v", err)
		}
		for _, match := range matches {
			if match.TemplateID == "feed-digest-email" {
				scores[packagesAnswer] = match.Score
			}
		}
	}
	if scores["no"] == 0 || scores["no"] != scores["yes"] {
		t.Errorf("scores = %v, want the same score for both answers", scores)
	}
}

// Feature 013: an email refused in the goal or in the output's text gives the email template no better score.
func TestTemplateMatchingGivesNoPointsForARefusedEmail(t *testing.T) {
	matcher := slice29TemplateMatcher(storage.NewMemoryFileStore())
	scoreOf := func(goal string, output string) int {
		intent := slice29NewsIntent(intakemodels.FrameworkTypeScript)
		intent.Goal = goal
		intent.SuccessCriteria = nil
		intent.Outputs = []intakemodels.NamedSource{{Name: "result", Value: output}}
		matches, err := matcher.MatchTemplates(context.Background(), intent, intent.Target)
		if err != nil {
			t.Fatalf("MatchTemplates: %v", err)
		}
		for _, match := range matches {
			if match.TemplateID == "feed-digest-email" {
				return match.Score
			}
		}
		return 0
	}
	goal := "Every morning read the news and save it"
	withoutEmail := scoreOf(goal, "a markdown file")

	if wanted := scoreOf(goal, "a markdown file and an email"); wanted <= withoutEmail {
		t.Fatalf("score with a wanted email = %d, want more than %d", wanted, withoutEmail)
	}
	for _, refusal := range []string{"I don't want an email", "Don't e-mail me"} {
		if score := scoreOf(goal+". "+refusal, "a markdown file"); score > withoutEmail {
			t.Errorf("goal with %q: score = %d, want at most %d", refusal, score, withoutEmail)
		}
	}
	if score := scoreOf(goal, "a markdown file, no email"); score > withoutEmail {
		t.Errorf("output with no email: score = %d, want at most %d", score, withoutEmail)
	}
}
