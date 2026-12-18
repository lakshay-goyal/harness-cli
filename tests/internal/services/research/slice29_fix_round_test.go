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
	if err := research.SaveSharedCachedAnswer(repository, intakemodels.FrameworkCrewAI, version, publicQuestion, intent, answer, now); err != nil {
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
		if err := research.SaveSharedCachedAnswer(repository, intakemodels.FrameworkCrewAI, version, rejected, intent, answer, now); err != nil {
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
		if err := research.SaveSharedCachedAnswer(repository, intakemodels.FrameworkCrewAI, version,
			"How does CrewAI return tokens in this version?", intent, badAnswer, now); err != nil {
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
		input, _ := json.Marshal(map[string]any{"url": pageURL, "question": "used tokens"})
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
	change := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"research end": endErr}}
	fixture := newFocusedResearcherTestFixture(t)
	service := slice29FixtureService(fixture, nil, change)
	intent := slice29NewsIntent(intakemodels.FrameworkCrewAI)
	question, _ := research.FrameworkOpenQuestion(intakemodels.FrameworkCrewAI)
	_, err := service.RunQuestions(context.Background(), intent, []researchmodels.ResearchQuestion{question})
	if err == nil || !errors.Is(err, endErr) {
		t.Fatalf("expected end framework guard error, got %v", err)
	}
	if saved, _ := fixture.answersRepository.FindAnswers(); len(saved) != 0 {
		t.Errorf("expected no answers written after end guard error, got %+v", saved)
	}
	if unanswered, _ := fixture.answersRepository.FindUnanswered(); len(unanswered) != 0 {
		t.Errorf("expected no unanswered written after end guard error, got %+v", unanswered)
	}

	runFixture := newFocusedResearcherTestFixture(t)
	runChange := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"research end": endErr}}
	runService := slice29FixtureService(runFixture, nil, runChange)
	if _, err := runService.RunResearch(context.Background(), intent); err == nil || !errors.Is(err, endErr) {
		t.Fatalf("expected RunResearch end guard error, got %v", err)
	}
	researchRepo := researchrepositories.NewResearchRepository(runFixture.base.fileStore)
	if _, err := researchRepo.FindTemplateMatch(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected no template match saved after end guard error, got err=%v", err)
	}
	if claims, _ := researchRepo.FindClaims(); len(claims) != 0 {
		t.Errorf("expected no claims saved after end guard error, got %+v", claims)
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
		TotalTimeout: 80 * time.Millisecond, HelperModel: "small-helper-7",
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
		TotalTimeout: 80 * time.Millisecond, HelperModel: "small-helper-7",
	}, runFixture.base.logger, runFixture.advancingClock())
	startRun := time.Now()
	_, _ = runService.RunResearch(callerContext, intent)
	if time.Since(startRun) > 300*time.Millisecond {
		t.Errorf("expected RunResearch question model call to share the research budget, elapsed %v", time.Since(startRun))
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
