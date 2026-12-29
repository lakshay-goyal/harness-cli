package research_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/types"
)

// The runs of three Forge processes on one project.
const (
	stoppedRunID = "run-20261218T090000-aaaaaa"
	laterRunID   = "run-20261218T100000-bbbbbb"
	lastRunID    = "run-20261218T110000-cccccc"
)

const resumePageURL = "https://docs.crewai.com/tokens"

// startLaterProcess gives the fixture the answer repository of another Forge process on the same project.
func startLaterProcess(fixture *focusedResearcherTestFixture, runID string) {
	fixture.answersRepository = researchrepositories.NewResearchAnswerRepository(fixture.base.fileStore, runID)
}

// askedQuestionIDs runs research and returns the questions the web researcher was asked, in order.
func askedQuestionIDs(t *testing.T, fixture *focusedResearcherTestFixture, questions []researchmodels.ResearchQuestion, framework string) []string {
	t.Helper()
	asked := []string{}
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
		asked = append(asked, questionIDFromFocusedPrompt(request.Prompt))
		return answerFromPage(ctx, request, resumePageURL)
	}
	intent := crewAIIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework}
	if _, err := fixture.service().RunQuestions(context.Background(), intent, questions); err != nil {
		t.Fatalf("research failed: %v", err)
	}
	return asked
}

// projectWithAStoppedResearch returns a project whose first process answered Q1 from the web and then failed at Q2.
func projectWithAStoppedResearch(t *testing.T) *focusedResearcherTestFixture {
	t.Helper()
	fixture := newFocusedResearcherTestFixture(t)
	fixture.fetcher.addPage(resumePageURL, "CrewAI returns used tokens in token_usage.")
	startLaterProcess(fixture, stoppedRunID)
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
		if questionIDFromFocusedPrompt(request.Prompt) == "Q2" {
			return types.AgentRunResult{StopReason: coreadapters.StopReasonError}, sharederrors.NewErrCoreUpstream("402 insufficient credits")
		}
		return answerFromPage(ctx, request, resumePageURL)
	}
	if _, err := fixture.service().RunQuestions(context.Background(), crewAIIntent(), crewAIWebQuestions()); err == nil || !strings.Contains(err.Error(), "402") {
		t.Fatalf("expected the first process to stop with the 402 error, got %v", err)
	}
	return fixture
}

// 013: the person adds credit and starts Forge again. Only the question without an answer is paid for.
func TestResearchInALaterProcessAsksOnlyTheUnansweredQuestion(t *testing.T) {
	fixture := projectWithAStoppedResearch(t)
	startLaterProcess(fixture, laterRunID)

	asked := askedQuestionIDs(t, fixture, crewAIWebQuestions(), "crewai")

	if !slices.Equal(asked, []string{"Q2"}) {
		t.Errorf("expected only Q2 to be asked again, got %v", asked)
	}
	startLaterProcess(fixture, lastRunID)
	if asked := askedQuestionIDs(t, fixture, crewAIWebQuestions(), "crewai"); len(asked) != 0 {
		t.Errorf("expected no question to be asked once both have an answer, got %v", asked)
	}
}

// 013: an earlier answer is not used after a start from scratch, for a changed question or for another framework.
func TestResearchInALaterProcessNeverReusesAnAnswerThatDoesNotFit(t *testing.T) {
	changedQuestions := crewAIWebQuestions()
	changedQuestions[0].Text = "How does the CrewAI runtime return the price of each task?"
	otherFrameworkQuestions := crewAIWebQuestions()
	for index := range otherFrameworkQuestions {
		otherFrameworkQuestions[index].Framework = "langgraph"
	}
	testCases := []struct {
		name      string
		questions []researchmodels.ResearchQuestion
		framework string
		resets    bool
	}{
		{name: "research starts from scratch", questions: crewAIWebQuestions(), framework: "crewai", resets: true},
		{name: "the question changed", questions: changedQuestions, framework: "crewai"},
		{name: "the framework changed", questions: otherFrameworkQuestions, framework: "langgraph"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := projectWithAStoppedResearch(t)
			startLaterProcess(fixture, laterRunID)
			if testCase.resets {
				if err := fixture.answersRepository.ClearAnswers(); err != nil {
					t.Fatal(err)
				}
			}

			asked := askedQuestionIDs(t, fixture, testCase.questions, testCase.framework)

			if !slices.Equal(asked, []string{"Q1", "Q2"}) {
				t.Errorf("expected both questions to be asked, got %v", asked)
			}
		})
	}
}

// 013: an answer Forge looked up itself is looked up again, because the block, the framework page or the shared cache
// entry it came from can be out of date by now.
func TestResearchInALaterProcessLooksUpFreeAnswersAgain(t *testing.T) {
	question := crewAIWebQuestions()[0]
	for _, place := range []string{researchmodels.LookupPlaceBlocks, researchmodels.LookupPlaceFrameworkPage, researchmodels.LookupPlaceCache} {
		t.Run(place, func(t *testing.T) {
			fixture := newFocusedResearcherTestFixture(t)
			fixture.fetcher.addPage(resumePageURL, "CrewAI returns used tokens in token_usage.")
			startLaterProcess(fixture, stoppedRunID)
			if err := fixture.answersRepository.AppendAnswer(researchmodels.ResearchAnswer{QuestionID: question.ID, Question: question.Text,
				Framework: "crewai", Status: researchmodels.ResearchAnswerAnswered, Answer: "an old answer", Place: place}); err != nil {
				t.Fatal(err)
			}
			startLaterProcess(fixture, laterRunID)

			asked := askedQuestionIDs(t, fixture, []researchmodels.ResearchQuestion{question}, "crewai")

			if !slices.Equal(asked, []string{question.ID}) {
				t.Errorf("expected the question to be researched again, got %v", asked)
			}
		})
	}
}

// 013: once every question has an answer, the unanswered list of the earlier process no longer counts.
func TestResearchThatAnswersEverythingReplacesTheUnansweredListOfAnEarlierProcess(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.fetcher.addPage(resumePageURL, "CrewAI returns used tokens in token_usage.")
	startLaterProcess(fixture, stoppedRunID)
	if _, err := fixture.service().RunQuestions(context.Background(), crewAIIntent(), crewAIWebQuestions()); err != nil {
		t.Fatalf("the first research failed: %v", err)
	}
	startLaterProcess(fixture, laterRunID)
	if unanswered, err := fixture.answersRepository.FindUnanswered(); err != nil || len(unanswered) != 2 {
		t.Fatalf("expected both questions unanswered after the first process, got %+v, %v", unanswered, err)
	}

	askedQuestionIDs(t, fixture, crewAIWebQuestions(), "crewai")

	if unanswered, err := fixture.answersRepository.FindUnanswered(); err != nil || len(unanswered) != 0 {
		t.Errorf("expected no unanswered question left, got %+v, %v", unanswered, err)
	}
}

// researchFirstQuestion runs the whole focused research for one question and returns its claims.
func researchFirstQuestion(t *testing.T, fixture *focusedResearcherTestFixture, frameworkVersion string) []researchmodels.Claim {
	t.Helper()
	intent := crewAIIntent()
	intent.Target.Version = frameworkVersion
	answers, err := fixture.service().RunQuestions(context.Background(), intent, crewAIWebQuestions()[:1])
	if err != nil {
		t.Fatalf("research failed: %v", err)
	}
	return research.ClaimsFromAnswers(answers, fixture.baseTime.Format(research.ResearchDateLayout))
}

// 013, S04-053: like the shared cache, an earlier web answer counts for 30 days and only for the same framework version.
// Its claim keeps the day the page was read.
func TestResearchInALaterProcessReusesAWebAnswerFor30DaysAndOneFrameworkVersion(t *testing.T) {
	testCases := []struct {
		name          string
		version       string
		daysLater     int
		wantCalls     int
		wantRetrieved string
	}{
		{name: "the same version after 30 days", version: "1.0.0", daysLater: 30, wantCalls: 1, wantRetrieved: "2026-12-18"},
		{name: "the same version after 31 days", version: "1.0.0", daysLater: 31, wantCalls: 2, wantRetrieved: "2027-01-18"},
		{name: "another version on the same day", version: "2.0.0", daysLater: 0, wantCalls: 2, wantRetrieved: "2026-12-18"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFocusedResearcherTestFixture(t)
			fixture.fetcher.addPage(resumePageURL, "CrewAI returns used tokens in token_usage.")
			fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
				return answerFromPage(ctx, request, resumePageURL)
			}
			startLaterProcess(fixture, stoppedRunID)
			researchFirstQuestion(t, fixture, "1.0.0")
			startLaterProcess(fixture, laterRunID)
			fixture.baseTime = fixture.baseTime.AddDate(0, 0, testCase.daysLater)

			claims := researchFirstQuestion(t, fixture, testCase.version)

			if calls := fixture.core.totalCalls(); calls != testCase.wantCalls {
				t.Errorf("expected %d researcher calls in both processes, got %d", testCase.wantCalls, calls)
			}
			if len(claims) != 1 || claims[0].Sources[0].Retrieved != testCase.wantRetrieved {
				t.Errorf("expected one claim retrieved on %s, got %+v", testCase.wantRetrieved, claims)
			}
		})
	}
}

// 013: a line an older Forge saved says neither when the page was read nor for which version, so it is asked again.
func TestResearchAsksAgainWhenAnEarlierAnswerHasNoDateAndVersion(t *testing.T) {
	question := crewAIWebQuestions()[0]
	fixture := newFocusedResearcherTestFixture(t)
	fixture.fetcher.addPage(resumePageURL, "CrewAI returns used tokens in token_usage.")
	startLaterProcess(fixture, stoppedRunID)
	if err := fixture.answersRepository.AppendAnswer(researchmodels.ResearchAnswer{QuestionID: question.ID, Question: question.Text,
		Framework: "crewai", Status: researchmodels.ResearchAnswerAnswered, Answer: "an old answer", URL: resumePageURL,
		Quote: "an old quote", Place: researchmodels.LookupPlaceOfficialPage}); err != nil {
		t.Fatal(err)
	}
	startLaterProcess(fixture, laterRunID)

	asked := askedQuestionIDs(t, fixture, []researchmodels.ResearchQuestion{question}, "crewai")

	if !slices.Equal(asked, []string{question.ID}) {
		t.Errorf("expected the question to be researched again, got %v", asked)
	}
}

// 013: focused research without any question leaves no open question, so the list of an earlier process does not count.
func TestResearchWithoutQuestionsForgetsTheUnansweredListOfAnEarlierProcess(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	savedUnanswered(t, researchrepositories.NewResearchAnswerRepository(fixture.base.fileStore, stoppedRunID))
	startLaterProcess(fixture, laterRunID)

	if _, err := fixture.service().RunQuestions(context.Background(), crewAIIntent(), nil); err != nil {
		t.Fatalf("research failed: %v", err)
	}

	if unanswered, err := fixture.answersRepository.FindUnanswered(); err != nil || len(unanswered) != 0 {
		t.Errorf("expected no unanswered question, got %+v, %v", unanswered, err)
	}
}

// 013: deep research asks none of the questions an earlier focused research left open, so they are not its result.
func TestDeepResearchForgetsTheUnansweredListOfAnEarlierProcess(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	savedUnanswered(t, researchrepositories.NewResearchAnswerRepository(fixture.fileStore, stoppedRunID))

	if _, err := fixture.runFacets(); err != nil {
		t.Fatalf("deep research failed: %v", err)
	}

	laterAnswers := researchrepositories.NewResearchAnswerRepository(fixture.fileStore, laterRunID)
	if unanswered, err := laterAnswers.FindUnanswered(); err != nil || len(unanswered) != 0 {
		t.Errorf("expected no unanswered question, got %+v, %v", unanswered, err)
	}
}
