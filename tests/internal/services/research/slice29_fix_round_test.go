package research_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// failingRecipeRepository fails every recipe load.
type failingRecipeRepository struct{}

func (failingRecipeRepository) ListRecipeSummaries() ([]intakemodels.RecipeSummary, error) {
	return nil, errors.New("recipe load exploded")
}
func (failingRecipeRepository) FindRecipe(string) (*intakemodels.Recipe, error) {
	return nil, errors.New("recipe load exploded")
}

// failingEarlierRepository fails every earlier workflow load.
type failingEarlierRepository struct{}

func (failingEarlierRepository) FindEarlierWorkflows() ([]researchmodels.EarlierWorkflow, error) {
	return nil, errors.New("earlier load exploded")
}

// TestSlice29FixSharedCacheRejectsProjectValuesEmailsURLsAndNonPlatformQuestions covers privacy leak fixes.
func TestSlice29FixSharedCacheRejectsProjectValuesEmailsURLsAndNonPlatformQuestions(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewSharedResearchCacheRepository(store)
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	intent.Goal = "Send Acme Secret Recipients daily Bob report to owner@example.com"
	intent.Inputs = []intakemodels.NamedSource{{Name: "Acme Secret Recipients", Value: "https://secret.example/feed", Settings: map[string]any{"secret_contact": "Bob"}}}
	intent.Outputs = []intakemodels.NamedSource{{Name: "recipient", Value: "bob@example.com"}}
	intent.SuccessCriteria = []intakemodels.SuccessCriterion{{ID: "SC1", Text: "Acme Secret Recipients get it", Rubric: "rubric/acme-secret.md"}}
	intent.FailurePolicy = intakemodels.FailurePolicy{Notify: "slack-acme-secret"}
	answer := researchmodels.ResearchAnswer{QuestionID: "Q1", Status: researchmodels.ResearchAnswerAnswered,
		Answer: "CrewAI returns used tokens in token_usage.", URL: "https://docs.crewai.com/tokens",
		Quote: "Used tokens come from the token_usage field.", Decides: "block:agent.task.cost"}
	version := research.CacheVersionForTarget(intakemodels.FrameworkCrewAI, intent.Target)

	publicQuestion := "How does CrewAI return used tokens in its result?"
	if err := research.SaveSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version,
		researchmodels.ResearchQuestion{ID: "Q1", Text: publicQuestion, Decides: "block:agent.task.cost"}, intent, answer, now); err != nil {
		t.Fatalf("public save: %v", err)
	}
	files, err := slice29ListAllFiles(store)
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one public cache file, got %v err=%v", files, err)
	}
	for _, rejected := range []string{
		"What does Acme Secret Recipients do with CrewAI?",
		"What does Bob do in CrewAI?",
		"How does CrewAI use owner@example.com?",
		"How does CrewAI read https://secret.example/feed?",
		"How does CrewAI use slack-acme-secret?",
		"How does CrewAI use rubric/acme-secret.md?",
	} {
		if _, cacheable := research.SanitizeQuestionForCache(rejected, intent); cacheable {
			t.Errorf("expected project data question rejected: %s", rejected)
		}
		if err := research.SaveSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version,
			researchmodels.ResearchQuestion{ID: "Q1", Text: rejected, Decides: "block:agent.task.cost"}, intent, answer, now); err != nil {
			t.Fatalf("rejected save %q: %v", rejected, err)
		}
	}
	for name, badAnswer := range map[string]researchmodels.ResearchAnswer{
		"project value in answer": withAnswer(answer, "Acme Secret Recipients use token_usage.", answer.Quote, answer.URL),
		"short value Bob":         withAnswer(answer, "Bob uses token_usage.", answer.Quote, answer.URL),
		"project value in quote":  withAnswer(answer, answer.Answer, "Bob returns token_usage.", answer.URL),
		"email in quote":          withAnswer(answer, answer.Answer, "Mail owner@example.com for tokens.", answer.URL),
		"non-intent URL in quote": withAnswer(answer, answer.Answer, "See https://elsewhere.example/x for tokens.", answer.URL),
	} {
		if err := research.SaveSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version,
			researchmodels.ResearchQuestion{ID: "Q1", Text: "How does CrewAI return tokens in this version?", Decides: "block:agent.task.cost"}, intent, badAnswer, now); err != nil {
			t.Fatalf("bad answer save %s: %v", name, err)
		}
	}
	filesAfter, _ := slice29ListAllFiles(store)
	if len(filesAfter) != 1 {
		t.Errorf("expected rejected project data answers not cached, got %v", filesAfter)
	}
	// A non-platform success-criterion question is never cached even with a clean answer and URL.
	fixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	fixture.fetcher.addPage(pageURL, "CrewAI returns used tokens in token_usage.")
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		input, err := json.Marshal(map[string]any{"url": pageURL, "question": "used tokens"})
		if err != nil {
			return types.AgentRunResult{}, err
		}
		if _, err := request.ToolExecutor(ctx, "read_page", input); err != nil {
			return types.AgentRunResult{}, err
		}
		return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer("Q1", researchmodels.ResearchAnswerAnswered, "Used tokens are in token_usage.", 1, pageURL, "success_criterion:SC1"))}, nil
	}
	cacheStore := storage.NewMemoryFileStore()
	cacheRepo := researchrepositories.NewSharedResearchCacheRepository(cacheStore)
	service := slice29FixtureService(fixture, cacheRepo, nil)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: "Where is usage accounting stored for CrewAI?",
		Decides: "success_criterion:SC1", AnsweredBy: researchmodels.AnsweredByWeb}
	if _, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question}); err != nil {
		t.Fatalf("RunQuestions: %v", err)
	}
	nonPlatformFiles, _ := slice29ListAllFiles(cacheStore)
	if len(nonPlatformFiles) != 0 {
		t.Errorf("expected project success-criterion question never cached, got %v", nonPlatformFiles)
	}
}

func withAnswer(answer researchmodels.ResearchAnswer, text string, quote string, url string) researchmodels.ResearchAnswer {
	answer.Answer = text
	answer.Quote = quote
	answer.URL = url
	return answer
}

// TestSlice29FixAnsweredByValidationStalePageBlockAndMissingSetting covers preset validation and block settings.
func TestSlice29FixAnsweredByValidationStalePageBlockAndMissingSetting(t *testing.T) {
	t.Run("stale framework page does not answer and starts researcher", func(t *testing.T) {
		fixture := newFocusedResearcherTestFixture(t)
		fixture.baseTime = time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
		fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
			questionID := questionIDFromFocusedPrompt(request.Prompt)
			return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted,
				StructuredOutputJSON: json.RawMessage(structuredAnswer(questionID, researchmodels.ResearchAnswerUnknown, "not found", 0, "", "block:agent.task.cost"))}, nil
		}
		service := slice29FixtureService(fixture, nil, nil)
		intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
		if _, err := service.RunResearch(context.Background(), intent); err != nil {
			t.Fatalf("RunResearch: %v", err)
		}
		if fixture.core.totalCalls() == 0 {
			t.Errorf("expected stale framework page question to reclassify web and call the researcher")
		}
	})

	t.Run("preset block with no local answer starts researcher", func(t *testing.T) {
		fixture := newFocusedResearcherTestFixture(t)
		fixture.blocks = []researchmodels.LookupBlock{{Name: "email.send", Says: "Send one email through the configured mailbox.", Settings: []string{"to"}}}
		service := slice29FixtureService(fixture, nil, nil)
		intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
		question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: "What is the capital of France?",
			Decides: "block:email.send.settings.to", AnsweredBy: researchmodels.AnsweredByBlock}
		answers, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
		if err != nil {
			t.Fatalf("RunQuestions: %v", err)
		}
		if fixture.core.totalCalls() != 1 {
			t.Errorf("expected reclassified web question to call researcher once, got %d", fixture.core.totalCalls())
		}
		if len(answers) != 1 || answers[0].Place == researchmodels.LookupPlaceBlocks {
			t.Errorf("expected no generic block Says answer for .settings., got %+v", answers)
		}
	})

	t.Run("preset cache miss starts researcher", func(t *testing.T) {
		fixture := newFocusedResearcherTestFixture(t)
		service := slice29FixtureService(fixture, researchrepositories.NewSharedResearchCacheRepository(storage.NewMemoryFileStore()), nil)
		intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
		question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: "What is the retry budget for CrewAI workers?",
			Decides: "block:agent.task.cost", AnsweredBy: researchmodels.AnsweredByCache}
		if _, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question}); err != nil {
			t.Fatalf("RunQuestions: %v", err)
		}
		if fixture.core.totalCalls() != 1 {
			t.Errorf("expected cache miss reclassified web and researcher called, got %d", fixture.core.totalCalls())
		}
	})

	t.Run("missing required setting is must-have and not answered by generic block Says", func(t *testing.T) {
		fixture := newFocusedResearcherTestFixture(t)
		fixture.blocks = []researchmodels.LookupBlock{{Name: "email.send", Says: "Send one email through the configured mailbox.", Settings: []string{"to"}}}
		intent := slice29NewsIntent(intakemodels.FrameworkAgentSDK)
		matcher := slice29TemplateMatcher(fixture.base.fileStore)
		match, err := matcher.MatchTemplate(context.Background(), intent, intent.Target)
		if err != nil || match == nil {
			t.Fatalf("match: %v %+v", err, match)
		}
		delete(match.BaseDesign.Nodes[6].Settings, "to")
		sources := research.LookupSources{Blocks: fixture.blocks, FrameworkPages: map[string]string{"agent-sdk": "how to do unrelated things\n"}}
		questions := research.BuildGoQuestions(intent, "agent-sdk", match, sources)
		found := false
		for _, question := range questions {
			if question.Decides != "block:email.send.settings.to" {
				continue
			}
			found = true
			if !question.MustHave {
				t.Errorf("expected missing setting question marked MustHave, got %+v", question)
			}
			if question.AnsweredBy != researchmodels.AnsweredByWeb {
				t.Errorf("expected generic block Says not to answer .settings., got answered_by=%q", question.AnsweredBy)
			}
		}
		if !found {
			t.Errorf("expected missing setting question, got %+v", questions)
		}
	})
}

// TestSlice29FixFrameworkEndGuardErrorWritesNothing covers the framework check before every durable save.
func TestSlice29FixFrameworkEndGuardErrorWritesNothing(t *testing.T) {
	endErr := errors.New("framework changed during research")
	change := &testutil.FakeFrameworkChangeService{PassingChecks: 1, CheckError: endErr}
	fixture := newFocusedResearcherTestFixture(t)
	service := slice29FixtureService(fixture, nil, change)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	question, _ := research.FrameworkOpenQuestion(intakemodels.FrameworkCrewAI)
	_, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err == nil || !errors.Is(err, endErr) {
		t.Fatalf("expected framework continuation check error, got %v", err)
	}
	if len(change.ContinueCalls) != 2 {
		t.Errorf("expected one check before questions and one before saving, got %v", change.ContinueCalls)
	}
	if saved, _ := fixture.answersRepository.FindAnswers(); len(saved) != 0 {
		t.Errorf("expected no answers written after framework check error, got %+v", saved)
	}
	if unanswered, _ := fixture.answersRepository.FindUnanswered(); len(unanswered) != 0 {
		t.Errorf("expected no unanswered written after framework check error, got %+v", unanswered)
	}

	runFixture := newFocusedResearcherTestFixture(t)
	runChange := &testutil.FakeFrameworkChangeService{PassingChecks: 1, CheckError: endErr}
	runService := slice29FixtureService(runFixture, nil, runChange)
	if _, err := runService.RunResearch(context.Background(), intent); err == nil || !errors.Is(err, endErr) {
		t.Fatalf("expected RunResearch framework continuation check error, got %v", err)
	}
	if len(runChange.ContinueCalls) != 2 {
		t.Errorf("expected one check before questions and one before saving in RunResearch, got %v", runChange.ContinueCalls)
	}
	researchRepo := researchrepositories.NewResearchRepository(runFixture.base.fileStore)
	if _, err := researchRepo.FindTemplateMatch(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected no template match saved after framework check error, got err=%v", err)
	}
	if claims, _ := researchRepo.FindClaims(); len(claims) != 0 {
		t.Errorf("expected no claims saved after framework check error, got %+v", claims)
	}
}

// TestSlice29FixTemplateMatcherErrorsLoggedAndWeakMatchNil covers error logging and the MatchTemplate nil contract.
func TestSlice29FixTemplateMatcherErrorsLoggedAndWeakMatchNil(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	intent := slice29NewsIntent(intakemodels.FrameworkTypeScript)
	repoErrMatcher := research.NewTemplateMatchService(failingRecipeRepository{}, nil, logger)
	if _, err := repoErrMatcher.MatchTemplates(context.Background(), intent, intent.Target); err == nil {
		t.Errorf("expected recipe repository error")
	}
	if !strings.Contains(logs.String(), "recipe load exploded") {
		t.Errorf("expected template matcher load error logged, got %q", logs.String())
	}
	earlierErrMatcher := research.NewTemplateMatchService(nil, failingEarlierRepository{}, logger)
	if _, err := earlierErrMatcher.MatchTemplates(context.Background(), intent, intent.Target); err == nil {
		t.Errorf("expected earlier workflow repository error")
	}
	if !strings.Contains(logs.String(), "earlier load exploded") {
		t.Errorf("expected earlier workflow load error logged, got %q", logs.String())
	}
	matcher := research.NewTemplateMatchService(nil, nil, logger)
	weakIntent := slice29NewsIntent(intakemodels.FrameworkTypeScript)
	weakIntent.Goal = "Tell me a joke about the weather"
	weakIntent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerManual}
	weakIntent.Outputs = nil
	weakIntent.SuccessCriteria = nil
	match, err := matcher.MatchTemplate(context.Background(), weakIntent, weakIntent.Target)
	if err != nil || match != nil {
		t.Errorf("expected nil match below threshold, got %+v err=%v", match, err)
	}
}

// TestSlice29FixQuestionModelUsesHelperModelAndSharedBudget covers the small model choice and 120s shared budget.
func TestSlice29FixQuestionModelUsesHelperModelAndSharedBudget(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.baseTime = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	var sawHelper bool
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		if strings.Contains(request.Prompt, "research_questions:") {
			if request.Model == "small-helper-7" {
				sawHelper = true
			}
			<-ctx.Done()
			return types.AgentRunResult{}, ctx.Err()
		}
		return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer(questionIDFromFocusedPrompt(request.Prompt), researchmodels.ResearchAnswerUnknown, "not found", 0, "", "goal"))}, nil
	}
	deps := types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService,
		ProfileService: fixture.base.profiles, CoreAdapter: fixture.core, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(),
	}
	service := research.NewFocusedResearcherService(deps, types.FocusedResearcherSettings{
		WorkingDirectory: researchFacetTestWorkingDirectory, CallTimeout: 5 * time.Second,
		TotalTimeout: 80 * time.Millisecond, HelperModel: fixedHelperModel("small-helper-7"),
	}, fixture.base.logger, fixture.advancingClock())
	intent := slice29NewsIntent(intakemodels.FrameworkAgentSDK)
	intent.SuccessCriteria = intent.SuccessCriteria[:1]
	callerContext, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := service.RunResearch(callerContext, intent)
	elapsed := time.Since(start)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("RunResearch budget: %v", err)
	}
	if elapsed > 300*time.Millisecond {
		t.Errorf("expected shared research budget to stop the question model call quickly, elapsed %v", elapsed)
	}
	if !sawHelper {
		t.Errorf("expected the question list model call to use the configured helper model small-helper-7")
	}
	// A hanging question-list call inside RunResearch must respect the same shared budget.
	runFixture := newFocusedResearcherTestFixture(t)
	runFixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		<-ctx.Done()
		return types.AgentRunResult{}, ctx.Err()
	}
	runDeps := types.FocusedResearcherDependencies{
		PhaseService: runFixture.base.phase, IntentService: runFixture.base.intentService,
		ProfileService: runFixture.base.profiles, CoreAdapter: runFixture.core, EventSink: runFixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(runFixture.base.fileStore),
		AnswerRepository:   runFixture.answersRepository, PageReader: runFixture.pageReader(),
	}
	runService := research.NewFocusedResearcherService(runDeps, types.FocusedResearcherSettings{
		WorkingDirectory: researchFacetTestWorkingDirectory, CallTimeout: 5 * time.Second,
		TotalTimeout: 80 * time.Millisecond, HelperModel: fixedHelperModel("small-helper-7"),
	}, runFixture.base.logger, runFixture.advancingClock())
	startRun := time.Now()
	_, _ = runService.RunResearch(callerContext, intent)
	if time.Since(startRun) > 300*time.Millisecond {
		t.Errorf("expected RunResearch question model call to share the research budget, elapsed %v", time.Since(startRun))
	}
}

// CF-3: the model of the question list is read at each call, so a login during a session reaches the next research.
func TestTheOpenQuestionsReadTheHelperModelAtEachCall(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	questionModels := []string{}
	fixture.core.answer = func(_ context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
		if strings.Contains(request.Prompt, "research_questions:") {
			questionModels = append(questionModels, request.Model)
		}
		return types.AgentRunResult{StopReason: coreadapters.StopReasonMaxTurns}, nil // a reached limit: no answer
	}
	currentModel := "first/model"
	service := research.NewFocusedResearcherService(types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService,
		ProfileService: fixture.base.profiles, CoreAdapter: fixture.core, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(),
	}, types.FocusedResearcherSettings{WorkingDirectory: researchFacetTestWorkingDirectory,
		HelperModel: func() string { return currentModel }}, fixture.base.logger, fixture.advancingClock())
	intent := slice29NewsIntent(intakemodels.FrameworkAgentSDK)

	_, firstError := service.RunResearch(context.Background(), intent)
	currentModel = "second/model"
	_, secondError := service.RunResearch(context.Background(), intent)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no error, got %v and %v", firstError, secondError)
	}
	if strings.Join(questionModels, " ") != "first/model second/model" {
		t.Errorf("expected the model of each moment, got %v", questionModels)
	}
}

// TestSlice29FixLegalGatingNonOwnerRecipients covers legal research allowed for non-owner recipients.
func TestSlice29FixLegalGatingNonOwnerRecipients(t *testing.T) {
	intent := slice29NewsIntent(intakemodels.FrameworkTypeScript)
	intent.Outputs = []intakemodels.NamedSource{{Name: "recipients", Value: "customers@example.com"}}
	legal := researchmodels.ResearchQuestion{ID: "Q1", Framework: "typescript", Text: "What consent rule applies under GDPR?",
		Decides: "legal:gdpr", AnsweredBy: researchmodels.AnsweredByWeb}
	filtered := research.FilterResearchQuestions([]researchmodels.ResearchQuestion{legal}, "typescript", intent)
	if len(filtered) != 1 {
		t.Errorf("expected legal question kept for non-owner recipients, got %+v", filtered)
	}
	ownerOnly := slice29NewsIntent(intakemodels.FrameworkTypeScript)
	ownerOnly.Outputs = []intakemodels.NamedSource{{Name: "digest", Value: "owner@example.com"}}
	dropped := research.FilterResearchQuestions([]researchmodels.ResearchQuestion{legal}, "typescript", ownerOnly)
	if len(dropped) != 0 {
		t.Errorf("expected legal question dropped for owner-only output, got %+v", dropped)
	}
}

// TestSlice29FixRound2SettingsNeverAnsweredFromExampleSettings covers missing required settings never using
// example settings as defaults (Major 1).
func TestSlice29FixRound2SettingsNeverAnsweredFromExampleSettings(t *testing.T) {
	plan := research.BuildLookupPlan(researchmodels.ResearchQuestion{ID: "Q1", Framework: "n8n",
		Text: "What to should send_email use?", Decides: "block:email.send.settings.to"}, "n8n")
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "n8n",
		Text: "What to should send_email use?", Decides: "block:email.send.settings.to"}
	emptyDefaults := research.LookupSources{Blocks: []researchmodels.LookupBlock{{
		Name: "email.send", Says: "Send one email through the configured mailbox.", Settings: []string{"to"}}}}
	if answer, found := emptyDefaults.AnswerFromGo(plan, question); found {
		t.Errorf("expected no .settings. answer without a real schema default, got %+v", answer)
	}
	withDefault := research.LookupSources{Blocks: []researchmodels.LookupBlock{{
		Name: "email.send", Says: "Send check.", Settings: []string{"to"}, Defaults: `{"to":"default@example.com"}`}}}
	answer, found := withDefault.AnswerFromGo(plan, question)
	if !found || !strings.Contains(answer.Answer, "default@example.com") || strings.Contains(answer.Answer, "Send one email") {
		t.Errorf("expected a real schema default answer, got %+v found=%v", answer, found)
	}
}

// TestSlice29FixRound2StringCacheEntryPointsFailClosed covers Major 2: string entry points never cache.
func TestSlice29FixRound2StringCacheEntryPointsFailClosed(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewSharedResearchCacheRepository(store)
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	intent.Goal = "Run our sales pipeline"
	answer := researchmodels.ResearchAnswer{QuestionID: "Q1", Status: researchmodels.ResearchAnswerAnswered,
		Answer: "CrewAI returns used tokens in token_usage.", URL: "https://docs.crewai.com/tokens",
		Quote: "Used tokens come from the token_usage field.", Decides: "block:agent.task.cost"}
	version := research.CacheVersionForTarget(intakemodels.FrameworkCrewAI, intent.Target)
	if err := research.SaveSharedCachedAnswer(repository, intakemodels.FrameworkCrewAI, version,
		"What does our sales node need?", intent, answer, now); err != nil {
		t.Fatalf("string save: %v", err)
	}
	files, _ := slice29ListAllFiles(store)
	if len(files) != 0 {
		t.Errorf("expected string cache entry point to fail closed, got files %v", files)
	}
	if _, found := research.LookupSharedCachedAnswer(repository, intakemodels.FrameworkCrewAI, version,
		"What does our sales node need?", intent, now); found {
		t.Errorf("expected string lookup entry point to fail closed")
	}
	structured := researchmodels.ResearchQuestion{ID: "Q1", Text: "What does our sales node need?", Decides: "success_criterion:SC1"}
	if err := research.SaveSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version,
		structured, intent, answer, now); err != nil {
		t.Fatalf("structured non-platform save: %v", err)
	}
	if _, found := research.LookupSharedCachedAnswerForQuestion(repository, intakemodels.FrameworkCrewAI, version,
		structured, intent, now); found {
		t.Errorf("expected non-platform structured question not cached or found")
	}
	if files, _ := slice29ListAllFiles(store); len(files) != 0 {
		t.Errorf("expected no cache file for non-platform question, got %v", files)
	}
}

// TestSlice29FixRound2PublicReuseSurvivesGenericSlotAndSourceNames covers Major 3.
func TestSlice29FixRound2PublicReuseSurvivesGenericSlotAndSourceNames(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		framework string
		question  string
		decides   string
	}{
		{name: "schedule slot", framework: "n8n", question: "How does the n8n schedule trigger node work?", decides: "framework:n8n.node_setting"},
		{name: "framework slot", framework: "langgraph", question: "How does the LangGraph framework continue after approval?", decides: "framework:langgraph.resume"},
		{name: "source name", framework: "n8n", question: "How does the source field work in n8n?", decides: "block:list.new_only.settings.key"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := slice29NewsIntent(testCase.framework)
			intent.Goal = "Email me a daily digest"
			intent.Assumptions = []intakemodels.Assumption{
				{Slot: "schedule", Value: "daily 09:00"}, {Slot: "framework", Value: testCase.framework},
				{Slot: "source", Value: "email job alerts"}, {Slot: "destination", Value: "me"},
			}
			intent.Inputs = []intakemodels.NamedSource{{Name: "source", Value: "job alerts"}}
			intent.Outputs = []intakemodels.NamedSource{{Name: "destination", Value: "me"}}
			if key, cacheable := research.SanitizeQuestionForCache(testCase.question, intent); !cacheable {
				t.Fatalf("expected public question accepted despite generic slot/source names, got key=%q", key)
			}
			store := storage.NewMemoryFileStore()
			repository := researchrepositories.NewSharedResearchCacheRepository(store)
			version := research.CacheVersionForTarget(testCase.framework, intent.Target)
			answer := researchmodels.ResearchAnswer{QuestionID: "Q1", Status: researchmodels.ResearchAnswerAnswered,
				Answer: "The trigger starts the workflow.", URL: "https://docs.n8n.io/",
				Quote: "The trigger starts the workflow.", Decides: testCase.decides}
			question := researchmodels.ResearchQuestion{ID: "Q1", Text: testCase.question, Decides: testCase.decides}
			if err := research.SaveSharedCachedAnswerForQuestion(repository, testCase.framework, version,
				question, intent, answer, now); err != nil {
				t.Fatalf("save public question: %v", err)
			}
			if _, found := research.LookupSharedCachedAnswerForQuestion(repository, testCase.framework, version,
				question, intent, now.AddDate(0, 0, 30)); !found {
				t.Errorf("expected public question reused for 30 days")
			}
		})
	}
}

// TestSlice29FixRound2ProductionCatalogueNeverAnswersSettingsFromExamples covers catalogue-built LookupBlocks.
func TestSlice29FixRound2ProductionCatalogueNeverAnswersSettingsFromExamples(t *testing.T) {
	blocks := research.LookupBlocksFromCatalogue()
	if len(blocks) == 0 {
		t.Fatal("expected production catalogue lookup blocks")
	}
	for _, block := range blocks {
		if block.Name == "email.send" && strings.Contains(block.Defaults, "news@example.com") {
			t.Errorf("expected email.send defaults not built from ExampleSettings, got %q", block.Defaults)
		}
	}
	plan := research.BuildLookupPlan(researchmodels.ResearchQuestion{ID: "Q1", Framework: "n8n",
		Text: "What to should send_email use?", Decides: "block:email.send.settings.to"}, "n8n")
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "n8n",
		Text: "What to should send_email use?", Decides: "block:email.send.settings.to"}
	sources := research.LookupSources{Blocks: blocks}
	if answer, found := sources.AnswerFromGo(plan, question); found {
		t.Errorf("expected missing required setting not answered from catalogue examples, got %+v", answer)
	}
	classification := research.ClassifyQuestionAnsweredBy(question, "n8n", sources)
	if classification != researchmodels.AnsweredByWeb {
		t.Errorf("expected missing required setting to go to web/researcher, got answered_by=%q", classification)
	}
}

// TestSlice29FixRound2StalePageWithProductionBlocksStartsResearcher covers Major 2 with catalogue blocks.
func TestSlice29FixRound2StalePageWithProductionBlocksStartsResearcher(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.baseTime = time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	fixture.blocks = research.LookupBlocksFromCatalogue()
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		questionID := questionIDFromFocusedPrompt(request.Prompt)
		return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer(questionID, researchmodels.ResearchAnswerUnknown, "not found", 0, "", "framework:crewai.result_shape"))}, nil
	}
	service := slice29FixtureService(fixture, nil, nil)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	if _, err := service.RunResearch(context.Background(), intent); err != nil {
		t.Fatalf("RunResearch: %v", err)
	}
	if fixture.core.totalCalls() == 0 {
		t.Errorf("expected stale framework page question to call researcher even with production blocks")
	}
}

// failingSharedCache is a shared cache whose write fails.
type failingSharedCache struct{}

func (failingSharedCache) FindSharedAnswer(string, string, string) (*researchmodels.SharedResearchAnswer, error) {
	return nil, errors.New("cache read missing")
}
func (failingSharedCache) SaveSharedAnswer(string, string, string, *researchmodels.SharedResearchAnswer) error {
	return errors.New("cache disk full")
}

// TestSlice29FixRound2SharedCacheWriteFailureDoesNotAbortResearch covers optional cache write errors.
func TestSlice29FixRound2SharedCacheWriteFailureDoesNotAbortResearch(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	fixture.fetcher.addPage(pageURL, "CrewAI returns used tokens in token_usage.")
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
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
	service := slice29FixtureService(fixture, failingSharedCache{}, nil)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: "Where is consumption accounting stored for CrewAI?",
		Decides: "block:agent.task.cost", AnsweredBy: researchmodels.AnsweredByWeb}
	answers, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err != nil {
		t.Fatalf("expected cache write failure not to abort research, got %v", err)
	}
	if len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerAnswered {
		t.Errorf("expected research answer kept despite cache write failure, got %+v", answers)
	}
	if !strings.Contains(fixture.base.logBuffer.String(), "saving a shared cache answer failed") {
		t.Errorf("expected cache write failure logged as a warning, got %q", fixture.base.logBuffer.String())
	}
}

// TestSlice29FixRound2EndGuardErrorBlocksCacheWrite covers end-guard failure before shared cache save.
func TestSlice29FixRound2EndGuardErrorBlocksCacheWrite(t *testing.T) {
	endErr := errors.New("framework changed during research")
	fixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	fixture.fetcher.addPage(pageURL, "CrewAI returns used tokens in token_usage.")
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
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
	cacheStore := storage.NewMemoryFileStore()
	cacheRepo := researchrepositories.NewSharedResearchCacheRepository(cacheStore)
	change := &testutil.FakeFrameworkChangeService{PassingChecks: 1, CheckError: endErr}
	service := slice29FixtureService(fixture, cacheRepo, change)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "crewai", Text: "Where is consumption accounting stored for CrewAI?",
		Decides: "block:agent.task.cost", AnsweredBy: researchmodels.AnsweredByWeb}
	_, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err == nil || !errors.Is(err, endErr) {
		t.Fatalf("expected framework continuation check error, got %v", err)
	}
	if len(change.ContinueCalls) != 2 {
		t.Errorf("expected one check before questions and one before saving, got %v", change.ContinueCalls)
	}
	if files, _ := slice29ListAllFiles(cacheStore); len(files) != 0 {
		t.Errorf("expected no shared cache write after framework check error, got %v", files)
	}
	if saved, _ := fixture.answersRepository.FindAnswers(); len(saved) != 0 {
		t.Errorf("expected no answers written after framework check error, got %+v", saved)
	}
}

// TestSlice29FixRound2GenericValuesDoNotBlockPublicReuse covers generic notify/source/short values.
func TestSlice29FixRound2GenericValuesDoNotBlockPublicReuse(t *testing.T) {
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	intent.FailurePolicy = intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error"}}
	intent.Outputs = []intakemodels.NamedSource{{Name: "digest", Value: "me"}}
	intent.Assumptions = []intakemodels.Assumption{{Slot: "schedule", Value: "x"}}
	for _, question := range []string{
		"How does email.send work in CrewAI?",
		"How does the digest template work in CrewAI?",
		"How does a CrewAI result work?",
	} {
		if key, cacheable := research.SanitizeQuestionForCache(question, intent); !cacheable {
			t.Errorf("expected public question accepted despite generic values %q, got key=%q", question, key)
		}
	}
}

// HE-7: neither the default failure notice nor the old default of a signed contract counts as private project data.
func TestDefaultFailureNoticesDoNotBlockPublicReuse(t *testing.T) {
	for _, notice := range []string{shared.DefaultFailureNotify, shared.OldDefaultFailureNotify} {
		intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
		intent.FailurePolicy = intakemodels.FailurePolicy{Notify: notice, On: []string{"run_failed"}}
		intent.Assumptions = []intakemodels.Assumption{{Slot: "failure_notify", Value: notice, Assumed: true}}

		_, cacheable := research.SanitizeQuestionForCache("How does CrewAI write to "+notice+"?", intent)

		if !cacheable {
			t.Errorf("expected the default notice %q to stay a public word", notice)
		}
	}
}

// TestSlice29FixRound2ModelCachePresetKeptWithSharedCache covers model answered_by cache classification.
func TestSlice29FixRound2ModelCachePresetKeptWithSharedCache(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	cacheStore := storage.NewMemoryFileStore()
	cacheRepo := researchrepositories.NewSharedResearchCacheRepository(cacheStore)
	intent := slice29NewsIntent(intakemodels.FrameworkAgentSDK)
	intent.SuccessCriteria = intent.SuccessCriteria[:1]
	version := research.CacheVersionForTarget(intakemodels.FrameworkAgentSDK, intent.Target)
	cacheQuestionText := "How does the Agent SDK result limit tools?"
	cacheAnswer := researchmodels.ResearchAnswer{QuestionID: "M1", Status: researchmodels.ResearchAnswerAnswered,
		Answer: "Agent SDK limits tools per step.", URL: "https://docs.claude.com/en/api/agent-sdk/overview",
		Quote: "Limits tools per step.", Decides: "block:agent.task.tools"}
	if err := research.SaveSharedCachedAnswerForQuestion(cacheRepo, intakemodels.FrameworkAgentSDK, version,
		researchmodels.ResearchQuestion{ID: "M1", Text: cacheQuestionText, Decides: "block:agent.task.tools"},
		intent, cacheAnswer, fixture.baseTime); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		if strings.Contains(request.Prompt, "research_questions:") {
			payload := `{"questions":[{"id":"M1","framework":"agent-sdk","text":"How does the Agent SDK result limit tools?","decides":"block:agent.task.tools","answered_by":"cache"}]}`
			return types.AgentRunResult{SessionID: "questions", StopReason: coreadapters.StopReasonCompleted, StructuredOutputJSON: json.RawMessage(payload)}, nil
		}
		questionID := questionIDFromFocusedPrompt(request.Prompt)
		return types.AgentRunResult{SessionID: "research", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer(questionID, researchmodels.ResearchAnswerUnknown, "not found", 0, "", "success_criterion:SC1"))}, nil
	}
	deps := types.FocusedResearcherDependencies{
		PhaseService: fixture.base.phase, IntentService: fixture.base.intentService,
		ProfileService: fixture.base.profiles, CoreAdapter: fixture.core, EventSink: fixture.base.sink,
		ResearchRepository: researchrepositories.NewResearchRepository(fixture.base.fileStore),
		AnswerRepository:   fixture.answersRepository, PageReader: fixture.pageReader(), SharedCache: cacheRepo,
	}
	service := research.NewFocusedResearcherService(deps, types.FocusedResearcherSettings{
		WorkingDirectory: researchFacetTestWorkingDirectory, CallTimeout: 2 * time.Second,
	}, fixture.base.logger, fixture.advancingClock())
	if _, err := service.RunResearch(context.Background(), intent); err != nil {
		t.Fatalf("RunResearch: %v", err)
	}
	// One question-list call and one success-criterion research call; the cache-preset question must not call research.
	if fixture.core.totalCalls() != 2 {
		t.Errorf("expected cached model question not to start researcher, got %d model calls", fixture.core.totalCalls())
	}
	answers, err := fixture.answersRepository.FindAnswers()
	if err != nil {
		t.Fatalf("FindAnswers: %v", err)
	}
	foundCache := false
	for _, answer := range answers {
		if answer.Question == cacheQuestionText && answer.Place == researchmodels.LookupPlaceCache {
			foundCache = true
		}
	}
	if !foundCache {
		t.Errorf("expected cached model-preset answer served from shared cache, got %+v", answers)
	}
}
