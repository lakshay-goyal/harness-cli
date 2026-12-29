package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// crewAIWebQuestions returns two must-have questions that only a web researcher can answer.
func crewAIWebQuestions() []researchmodels.ResearchQuestion {
	return []researchmodels.ResearchQuestion{
		{ID: "Q1", Framework: "crewai", Text: "How does the CrewAI runtime return used tokens in its result object for each task?",
			Decides: "block:agent.task.cost", MustHave: true},
		{ID: "Q2", Framework: "crewai", Text: "Which JSON field in the CrewAI result object carries the used tokens for each run?",
			Decides: "block:agent.task.settings", MustHave: true},
	}
}

// crewAIIntent returns the signed test intent with CrewAI as its framework.
func crewAIIntent() *intakemodels.IntentContract {
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	return intent
}

// countQuestionEvents counts the questions research sent to the person.
func countQuestionEvents(sink *recordingFacetSink) int {
	count := 0
	for _, event := range sink.events {
		if event.Type == eventadapters.EventTypeQuestion {
			count++
		}
	}
	return count
}

// 013 SR-1: a researcher that could not run at all is a failure, never the answer "unknown".
func TestFocusedResearchReturnsTheErrorOfAResearcherThatCouldNotRun(t *testing.T) {
	upstreamError := sharederrors.NewErrCoreUpstream("402 insufficient credits")
	testCases := []struct {
		name          string
		result        types.AgentRunResult
		runError      error
		expectedError string
	}{
		{name: "no credit", result: types.AgentRunResult{StopReason: coreadapters.StopReasonError}, runError: upstreamError, expectedError: "402 insufficient credits"},
		{name: "the helper cannot start", runError: sharederrors.NewErrSidecarUnavailable("typescript", "no node", nil), expectedError: "no node"},
		{name: "a stop with an error and no reason", result: types.AgentRunResult{StopReason: coreadapters.StopReasonError}, expectedError: "stopped at error"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFocusedResearcherTestFixture(t)
			fixture.core.answer = func(context.Context, types.AgentRunRequest, types.EventSink) (types.AgentRunResult, error) {
				return testCase.result, testCase.runError
			}

			_, err := fixture.service().RunQuestions(context.Background(), crewAIIntent(), crewAIWebQuestions())

			if err == nil || !strings.Contains(err.Error(), testCase.expectedError) {
				t.Fatalf("expected an error with %q, got %v", testCase.expectedError, err)
			}
			if testCase.runError != nil && !errors.Is(err, testCase.runError) {
				t.Errorf("expected the researcher's own error, got %T", err)
			}
			if fixture.core.totalCalls() != 1 {
				t.Errorf("expected research to stop at the first failure, got %d calls", fixture.core.totalCalls())
			}
			if count := countQuestionEvents(fixture.base.sink); count != 0 {
				t.Errorf("expected no question for the person, got %d", count)
			}
			if saved, _ := fixture.answersRepository.FindAnswers(); len(saved) != 0 {
				t.Errorf("expected no answer saved for a question that was never researched, got %+v", saved)
			}
			if !strings.Contains(fixture.base.logBuffer.String(), testCase.expectedError) {
				t.Errorf("expected the failure in the log, got %s", fixture.base.logBuffer.String())
			}
		})
	}
}

// 013 SR-1: an answer that was found before the failure stays saved, so a retry does not pay for it again.
func TestFocusedResearchKeepsEarlierAnswersWhenALaterResearcherCannotRun(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	fixture.fetcher.addPage(pageURL, "CrewAI returns used tokens in token_usage.")
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
		if questionIDFromFocusedPrompt(request.Prompt) == "Q2" {
			return types.AgentRunResult{StopReason: coreadapters.StopReasonError}, sharederrors.NewErrCoreUpstream("402 insufficient credits")
		}
		return answerFromPage(ctx, request, pageURL)
	}

	answers, err := fixture.service().RunQuestions(context.Background(), crewAIIntent(), crewAIWebQuestions())

	if err == nil || !strings.Contains(err.Error(), "402") {
		t.Fatalf("expected the 402 error, got %v", err)
	}
	if len(answers) != 1 || answers[0].QuestionID != "Q1" {
		t.Errorf("expected the finished answer returned with the error, got %+v", answers)
	}
	saved, loadErr := fixture.answersRepository.FindAnswers()
	if loadErr != nil || len(saved) != 1 || saved[0].Status != researchmodels.ResearchAnswerAnswered {
		t.Errorf("expected the finished answer saved, got %+v, %v", saved, loadErr)
	}
}

// answerFromPage reads one page like a real researcher and answers with its first paragraph.
func answerFromPage(ctx context.Context, request types.AgentRunRequest, pageURL string) (types.AgentRunResult, error) {
	input := json.RawMessage(`{"url":"` + pageURL + `","question":"tokens"}`)
	if _, err := request.ToolExecutor(ctx, "read_page", input); err != nil {
		return types.AgentRunResult{}, err
	}
	questionID := questionIDFromFocusedPrompt(request.Prompt)
	answer := structuredAnswer(questionID, researchmodels.ResearchAnswerAnswered, "Used tokens are in token_usage.", 1, pageURL, "tokens")
	return types.AgentRunResult{SessionID: "session-" + questionID, StopReason: coreadapters.StopReasonCompleted,
		StructuredOutputJSON: json.RawMessage(answer)}, nil
}

// 013 SR-1 and S10: a reached limit is a normal result. The question is unknown and research goes on.
func TestFocusedResearchKeepsUnknownForAReachedLimit(t *testing.T) {
	testCases := []struct {
		name   string
		ctx    context.Context
		result types.AgentRunResult
		hangs  bool
	}{
		{name: "the thinking limit", ctx: shared.WithThinkingTimeLimitOverride(context.Background(), 10*time.Millisecond), hangs: true},
		{name: "the question's own deadline", ctx: context.Background(), hangs: true},
		{name: "the turn limit", ctx: context.Background(), result: types.AgentRunResult{StopReason: coreadapters.StopReasonMaxTurns}},
		{name: "the token budget", ctx: context.Background(), result: types.AgentRunResult{StopReason: coreadapters.StopReasonBudget}},
		{name: "an empty answer at the output limit", ctx: context.Background(), result: types.AgentRunResult{StopReason: coreadapters.StopReasonLength}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFocusedResearcherTestFixture(t)
			fixture.settings.CallTimeout = 50 * time.Millisecond
			fixture.core.answer = func(ctx context.Context, _ types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
				if testCase.hangs {
					<-ctx.Done()
					return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted}, ctx.Err()
				}
				return testCase.result, nil
			}

			answers, err := fixture.service().RunQuestions(testCase.ctx, crewAIIntent(), crewAIWebQuestions())

			if err != nil {
				t.Fatalf("expected a reached limit to be no error, got %v", err)
			}
			if len(answers) != 2 || answers[0].Status != researchmodels.ResearchAnswerUnknown || answers[1].Status != researchmodels.ResearchAnswerUnknown {
				t.Errorf("expected both questions unknown, got %+v", answers)
			}
		})
	}
}

// 013 SR-1: a person who stops Forge gets the cancel error, and the stopped question is not saved as unknown.
func TestFocusedResearchCancelledDuringAQuestionReturnsTheCancelError(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture.core.answer = func(callContext context.Context, _ types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
		cancel()
		<-callContext.Done()
		return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted}, callContext.Err()
	}

	_, err := fixture.service().RunQuestions(ctx, crewAIIntent(), crewAIWebQuestions()[:1])

	var cancelledError *researcherrors.ErrResearchCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrResearchCancelled, got %v", err)
	}
	if saved, _ := fixture.answersRepository.FindAnswers(); len(saved) != 0 {
		t.Errorf("expected nothing saved for the stopped question, got %+v", saved)
	}
}

// 013 SR-1: the optional call that lists open questions logs its error, and research goes on without its questions.
func TestTheOpenQuestionCallLogsItsErrorAndResearchGoesOn(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	fixture.fetcher.addPage(pageURL, "CrewAI returns used tokens in token_usage.")
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
		if questionIDFromFocusedPrompt(request.Prompt) == "" {
			return types.AgentRunResult{StopReason: coreadapters.StopReasonError}, sharederrors.NewErrCoreUpstream("503 overloaded")
		}
		return answerFromPage(ctx, request, pageURL)
	}

	claims, err := fixture.service().RunResearch(context.Background(), crewAIIntent())

	if err != nil {
		t.Fatalf("expected research to go on without the optional call, got %v", err)
	}
	if len(claims) == 0 {
		t.Error("expected the questions Forge made itself to be answered")
	}
	if !strings.Contains(fixture.base.logBuffer.String(), "503 overloaded") {
		t.Errorf("expected the reason in the log, got %s", fixture.base.logBuffer.String())
	}
}

// platformAnswerWithBadLevels returns a platform answer with two claims. The second one has a level Forge does not
// know, and with firstIsBad the first one too.
func platformAnswerWithBadLevels(firstIsBad bool) string {
	output := researchFacetTestOutput(researchmodels.ClaimFacetPlatform, 2)
	output.Claims[1].Level = "maybe"
	if firstIsBad {
		output.Claims[0].Level = "maybe"
	}
	return researchFacetMarshalOutput(output)
}

// 013 SR-2: one bad claim is left out with a warning, and the good claims of its topic are kept. It makes no
// difference whether the topic used all its tool calls.
func TestDeepResearchKeepsTheGoodClaimsAndLogsTheBadOne(t *testing.T) {
	testCases := []struct {
		name  string
		setUp func(fixture *researchFacetTestFixture)
	}{
		{name: "below the tool limit", setUp: func(fixture *researchFacetTestFixture) {
			fixture.core.answers[researchmodels.ClaimFacetPlatform] = facetFakeAnswer{structuredOutput: platformAnswerWithBadLevels(false)}
		}},
		{name: "after the last allowed tool call", setUp: func(fixture *researchFacetTestFixture) {
			fixture.coreOverride = shared.NewToolLimitCoreAdapter(&searchingFacetCore{
				lastTurnOutputs: map[string]string{researchmodels.ClaimFacetPlatform: platformAnswerWithBadLevels(false)}})
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			testCase.setUp(fixture)

			claims, err := fixture.runFacets()

			if err != nil {
				t.Fatalf("expected research to succeed with the good claim, got %v", err)
			}
			platformClaims := 0
			for _, claim := range claims {
				if claim.Facet == researchmodels.ClaimFacetPlatform {
					platformClaims++
				}
			}
			if platformClaims != 1 {
				t.Errorf("expected the one good platform claim, got %d", platformClaims)
			}
			if logText := fixture.logBuffer.String(); !strings.Contains(logText, "claims[1].level") || !strings.Contains(logText, `"level":"WARN"`) {
				t.Errorf("expected a warning that names the bad claim, got %s", logText)
			}
		})
	}
}

// 013 SR-2: after the last allowed tool call a real failure still fails the topic, with its reason.
func TestDeepResearchReportsAFailureAfterTheLastAllowedToolCall(t *testing.T) {
	platform := researchmodels.ClaimFacetPlatform
	testCases := []struct {
		name           string
		core           *searchingFacetCore
		expectedCode   string
		expectedReason string
	}{
		{name: "the run returned an error", expectedCode: "adapter_error", expectedReason: "402 insufficient credits",
			core: &searchingFacetCore{lastTurnErrors: map[string]error{platform: sharederrors.NewErrCoreUpstream("402 insufficient credits")}}},
		{name: "every claim is bad", expectedCode: "invalid_output", expectedReason: "claims[0].level",
			core: &searchingFacetCore{lastTurnOutputs: map[string]string{platform: platformAnswerWithBadLevels(true)}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			fixture.coreOverride = shared.NewToolLimitCoreAdapter(testCase.core)

			_, err := fixture.runFacets()

			_ = researchFacetRequireFacetsFailed(t, err, []string{platform})
			record := researchFacetRecord(t, researchFacetRequireProgress(t, fixture.memoryStore), platform)
			if record.Status != researchmodels.FacetStatusFailed || record.FailureCode != testCase.expectedCode ||
				!strings.Contains(record.FailureReason, testCase.expectedReason) {
				t.Errorf("expected failed with %s and %q, got %+v", testCase.expectedCode, testCase.expectedReason, record)
			}
		})
	}
}

// 013 SR-1: a model that never gives its answer in the asked form did run. Only its own question stays unknown, like for
// an answer that breaks Forge's checks, and the next question is still answered.
func TestFocusedResearchKeepsUnknownForAnAnswerThatNeverGotTheAskedForm(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	pageURL := "https://docs.crewai.com/tokens"
	fixture.fetcher.addPage(pageURL, "CrewAI returns used tokens in token_usage.")
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
		if questionIDFromFocusedPrompt(request.Prompt) == "Q1" {
			return types.AgentRunResult{StopReason: coreadapters.StopReasonError}, sharederrors.NewErrCoreAnswerFormat("no valid structured output after 5 tries")
		}
		return answerFromPage(ctx, request, pageURL)
	}

	answers, err := fixture.service().RunQuestions(context.Background(), crewAIIntent(), crewAIWebQuestions())

	if err != nil {
		t.Fatalf("expected research to go on, got %v", err)
	}
	if len(answers) != 2 || answers[0].Status != researchmodels.ResearchAnswerUnknown || answers[1].Status != researchmodels.ResearchAnswerAnswered {
		t.Errorf("expected Q1 unknown and Q2 answered, got %+v", answers)
	}
	if !strings.Contains(fixture.base.logBuffer.String(), "no valid structured output after 5 tries") {
		t.Errorf("expected the reason in the log, got %s", fixture.base.logBuffer.String())
	}
}
