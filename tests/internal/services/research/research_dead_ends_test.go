package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The question of the real n8n run that dead-ended: a question about an outside API, not about n8n.
const deadEndOutsideQuestion = "Which HTTP endpoint (official HN Firebase API vs Algolia) returns the top 5 front page stories with URL and points?"

// deadEndPersonPrompter is a person who answers research questions from a script, in order.
type deadEndPersonPrompter struct {
	isPerson  bool
	replies   []sharedmodels.Answer
	questions []sharedmodels.Question
}

// Ask records the question and returns the next scripted reply, or a pressed Enter when the script is empty.
func (prompter *deadEndPersonPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if len(prompter.replies) == 0 {
		return sharedmodels.Answer{QuestionID: question.ID, Values: []string{question.Default}, UsedDefault: true}, nil
	}
	reply := prompter.replies[0]
	prompter.replies = prompter.replies[1:]
	reply.QuestionID = question.ID
	return reply, nil
}

// AsksPerson says whether a real person answers.
func (prompter *deadEndPersonPrompter) AsksPerson() bool { return prompter.isPerson }

// deadEndTypedReply is a reply the person typed.
func deadEndTypedReply(text string) sharedmodels.Answer {
	return sharedmodels.Answer{Values: []string{text}}
}

// deadEndUnknownCore answers every research question with an honest unknown.
func deadEndUnknownCore(fixture *focusedResearcherTestFixture) {
	fixture.core.answer = func(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
		questionID := questionIDFromFocusedPrompt(request.Prompt)
		return types.AgentRunResult{SessionID: "unknown", StopReason: coreadapters.StopReasonCompleted,
			StructuredOutputJSON: json.RawMessage(structuredAnswer(questionID, researchmodels.ResearchAnswerUnknown, "not found", 0, "", "decides"))}, nil
	}
}

// deadEndIntent is the signed test intent for one framework.
func deadEndIntent(framework string) *intakemodels.IntentContract {
	intent := researchFacetSignedIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework}
	return intent
}

// TestLookupPlanGivesOfficialLinksOnlyToFrameworkQuestions checks the rule: a web question about something outside
// the framework starts with a search and gets no framework docs home page; a question that names the framework,
// or one without answered_by, keeps the official links.
func TestLookupPlanGivesOfficialLinksOnlyToFrameworkQuestions(t *testing.T) {
	testCases := []struct {
		name          string
		question      researchmodels.ResearchQuestion
		wantOfficials bool
	}{
		{name: "web question about an outside API", wantOfficials: false, question: researchmodels.ResearchQuestion{
			ID: "Q3", Text: deadEndOutsideQuestion, Decides: "source:top_stories_endpoint", AnsweredBy: researchmodels.AnsweredByWeb}},
		{name: "framework name only inside a longer word", wantOfficials: false, question: researchmodels.ResearchQuestion{
			ID: "Q3", Text: "Which n8nx mirror lists the top stories?", Decides: "source:mirror", AnsweredBy: researchmodels.AnsweredByWeb}},
		{name: "web question with a block decision", wantOfficials: true, question: researchmodels.ResearchQuestion{
			ID: "Q3", Text: deadEndOutsideQuestion, Decides: "block:http.read.settings.url", AnsweredBy: researchmodels.AnsweredByWeb}},
		{name: "person decision", wantOfficials: false, question: researchmodels.ResearchQuestion{
			ID: "Q2", Text: "Which news source should the workflow read?", Decides: "intent:source", AnsweredBy: researchmodels.AnsweredByPerson}},
		{name: "web question naming the framework", wantOfficials: true, question: researchmodels.ResearchQuestion{
			ID: "Q1", Text: "What does removeDuplicates do before the email send in n8n?", Decides: "block:list.new_only", AnsweredBy: researchmodels.AnsweredByWeb}},
		{name: "web question whose decision names the framework", wantOfficials: true, question: researchmodels.ResearchQuestion{
			ID: "Q1", Text: "How does a workflow keep items it has already seen?", Decides: "framework:n8n.node_setting", AnsweredBy: researchmodels.AnsweredByWeb}},
		{name: "question without answered_by", wantOfficials: true, question: researchmodels.ResearchQuestion{
			ID: "Q1", Text: "What does email.send do?", Decides: "block:email.send"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			plan := research.BuildLookupPlan(testCase.question, "n8n")

			hasOfficials := len(plan.OfficialURLs) > 0
			if hasOfficials != testCase.wantOfficials {
				t.Fatalf("expected official links %v, got %v", testCase.wantOfficials, plan.OfficialURLs)
			}
			if hasOfficials && strings.Join(plan.OfficialURLs, ",") != strings.Join(assets.FrameworkOfficialURLs("n8n"), ",") {
				t.Errorf("expected the n8n official links, got %v", plan.OfficialURLs)
			}
		})
	}
}

// TestOutsideAPIQuestionStartsWithSearchAndNeverTheFrameworkHomePage runs the dead-end question of the real run:
// the researcher gets search_web and read_page and no n8n docs link to start from.
func TestOutsideAPIQuestionStartsWithSearchAndNeverTheFrameworkHomePage(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.searcher = facetNoopSearcher{}
	deadEndUnknownCore(fixture)
	questions := []researchmodels.ResearchQuestion{{ID: "Q1", Framework: "n8n", Text: deadEndOutsideQuestion,
		Decides: "source:top_stories_endpoint", AnsweredBy: researchmodels.AnsweredByWeb}}

	_, err := fixture.service().RunQuestions(context.Background(), deadEndIntent("n8n"), questions)

	if err != nil {
		t.Fatalf("expected the run to succeed, got %v", err)
	}
	if fixture.core.totalCalls() != 1 {
		t.Fatalf("expected one researcher call, got %d", fixture.core.totalCalls())
	}
	request := fixture.core.requests[0]
	if strings.Join(request.AllowedTools, ",") != "search_web,read_page" {
		t.Errorf("expected search_web then read_page, got %v", request.AllowedTools)
	}
	if strings.Contains(request.Prompt, "docs.n8n.io") || strings.Contains(request.Prompt, "<official_urls>") {
		t.Errorf("expected no n8n docs link for an outside API question, got:\n%s", request.Prompt)
	}
}

// TestOfficialLinkQuestionMayFollowLinksAndSearchBeforeUnknown checks a framework question: it starts from the
// official links, may also search, and the prompt says to follow a deeper link or search before answering unknown.
func TestOfficialLinkQuestionMayFollowLinksAndSearchBeforeUnknown(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	fixture.searcher = facetNoopSearcher{}
	deadEndUnknownCore(fixture)
	questions := []researchmodels.ResearchQuestion{{ID: "Q1", Framework: "n8n",
		Text: "How does the n8n Execute Sub-workflow node pass its items to the called flow?", Decides: "block:flow.call", AnsweredBy: researchmodels.AnsweredByWeb}}

	_, err := fixture.service().RunQuestions(context.Background(), deadEndIntent("n8n"), questions)

	if err != nil {
		t.Fatalf("expected the run to succeed, got %v", err)
	}
	if fixture.core.totalCalls() != 1 {
		t.Fatalf("expected one researcher call, got %d", fixture.core.totalCalls())
	}
	request := fixture.core.requests[0]
	if strings.Join(request.AllowedTools, ",") != "read_page,search_web" {
		t.Errorf("expected read_page and search_web for an official-link question, got %v", request.AllowedTools)
	}
	for _, wanted := range []string{
		"<official_urls>",
		"https://docs.n8n.io/llms.txt",
		"Start with the official links",
		"read a deeper link it lists (Related headings) or use search_web to find a better page",
		"follow a deeper link it lists or search for another page before you answer unknown",
	} {
		if !strings.Contains(request.Prompt, wanted) {
			t.Errorf("expected the prompt to contain %q, got:\n%s", wanted, request.Prompt)
		}
	}
	if strings.Contains(request.Prompt, "from one official page") || strings.Contains(request.Prompt, "read one page and answer only") {
		t.Errorf("expected no one-page-only instruction, got:\n%s", request.Prompt)
	}
}

// TestPersonAnswerToMustHaveUnknownBecomesAnsweredAnswerAndClaim checks that a must-have question research could
// not answer is asked once, and the typed answer is saved as an answered answer from the person.
func TestPersonAnswerToMustHaveUnknownBecomesAnsweredAnswerAndClaim(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	deadEndUnknownCore(fixture)
	person := &deadEndPersonPrompter{isPerson: true, replies: []sharedmodels.Answer{deadEndTypedReply("Write report.md with one row per story")}}
	questions := []researchmodels.ResearchQuestion{{ID: "Q1", Framework: "n8n", MustHave: true, AnsweredBy: researchmodels.AnsweredByWeb,
		Text:    "How should the workflow meet this success criterion: a file report.md with at least one row exists after each run?",
		Decides: "success_criterion:SC1"}}
	ctx := shared.WithPrompter(context.Background(), person)

	answers, err := fixture.service().RunQuestions(ctx, deadEndIntent("n8n"), questions)

	if err != nil {
		t.Fatalf("expected the run to succeed, got %v", err)
	}
	if len(person.questions) != 1 {
		t.Fatalf("expected one question to the person, got %+v", person.questions)
	}
	wantText := "Research could not find: How should the workflow meet this success criterion: a file report.md with at least one row exists after each run. Do you know the answer?"
	asked := person.questions[0]
	if asked.Text != wantText || asked.Kind != sharedmodels.QuestionKindSingleChoice || !asked.AllowOther {
		t.Errorf("expected a pick-one question that also takes the person's own answer, got %+v", asked)
	}
	if len(asked.Options) != 1 || asked.Options[0].Value != "unknown" || asked.Default != "unknown" {
		t.Errorf("expected \"I don't know\" as the only choice and the default, got %+v", asked)
	}
	if len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerAnswered ||
		answers[0].Place != researchmodels.LookupPlacePerson || answers[0].Answer != "Write report.md with one row per story" ||
		answers[0].Decides != "success_criterion:SC1" {
		t.Fatalf("expected an answered answer from the person, got %+v", answers)
	}
	saved, err := fixture.answersRepository.FindAnswers()
	if err != nil || len(saved) != 2 || saved[1].Place != researchmodels.LookupPlacePerson {
		t.Errorf("expected the unknown answer and then the person's answer saved, got %+v err=%v", saved, err)
	}
	unanswered, err := fixture.answersRepository.FindUnanswered()
	if err != nil || len(unanswered) != 0 {
		t.Errorf("expected no unanswered question left, got %+v err=%v", unanswered, err)
	}
	claims := research.ClaimsFromAnswers(answers, "2026-12-18")
	if len(claims) != 1 || claims[0].Status != researchmodels.ClaimStatusQuoteChecked || len(claims[0].Sources) != 1 ||
		claims[0].Sources[0].Source != "person" || claims[0].Sources[0].Quote != answers[0].Answer || claims[0].Fact != answers[0].Answer ||
		claims[0].Confidence != researchmodels.ClaimConfidenceLow {
		t.Errorf("expected one quote_checked claim from the person, got %+v", claims)
	}
}

// TestPersonAnswerClaimLetsTheGapAnalysisRun checks that the gap analysis uses a person's answer as evidence, so
// it no longer fails with no_verified_claims when that answer is the only claim, and that the prompt marks the
// claim as the person's (origin person) and the brief names it as the person's own answer.
func TestPersonAnswerClaimLetsTheGapAnalysisRun(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	answers := []researchmodels.ResearchAnswer{{QuestionID: "Q1", Status: researchmodels.ResearchAnswerAnswered,
		Answer: "Write report.md with one row per story", Decides: "success_criterion:SC1", Place: researchmodels.LookupPlacePerson}}
	claims := research.ClaimsFromAnswers(answers, "2026-12-18")
	if _, err := research.AppendClaimsWithIDs(harness.researchRepository, claims); err != nil {
		t.Fatalf("saving the claim failed: %v", err)
	}

	_, err := harness.analyze()

	var noClaimsError *researcherrors.ErrNoVerifiedClaims
	if errors.As(err, &noClaimsError) {
		t.Fatalf("expected the person's answer to count as evidence, got %v", err)
	}
	if len(harness.core.requests) != 1 {
		t.Fatalf("expected the gap analysis call to run, got %d calls (err %v)", len(harness.core.requests), err)
	}
	if !strings.Contains(harness.core.requests[0].Prompt, `"fact":"Write report.md with one row per story"`) ||
		!strings.Contains(harness.core.requests[0].Prompt, `"origin":"person"`) {
		t.Errorf("expected the person's claim marked origin person in the prompt, got:\n%s", harness.core.requests[0].Prompt)
	}
	brief, readErr := harness.store.ReadFile("research.md")
	if readErr != nil || !strings.Contains(string(brief), "Write report.md with one row per story Source: your own answer") {
		t.Errorf("expected the brief to name the person's own answer, got %q err=%v", brief, readErr)
	}
}

// TestPressingEnterLeavesTheResearchQuestionUnknown checks that the default reply keeps today's unknown answer.
func TestPressingEnterLeavesTheResearchQuestionUnknown(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	deadEndUnknownCore(fixture)
	person := &deadEndPersonPrompter{isPerson: true}
	questions := []researchmodels.ResearchQuestion{{ID: "Q1", Framework: "n8n", MustHave: true, AnsweredBy: researchmodels.AnsweredByWeb,
		Text: "How should the workflow meet SC1?", Decides: "success_criterion:SC1"}}

	answers, err := fixture.service().RunQuestions(shared.WithPrompter(context.Background(), person), deadEndIntent("n8n"), questions)

	if err != nil {
		t.Fatalf("expected the run to succeed, got %v", err)
	}
	if len(person.questions) != 1 || len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerUnknown {
		t.Errorf("expected one question and the answer left unknown, got questions=%d answers=%+v", len(person.questions), answers)
	}
}

// TestNoPersonMeansResearchAsksNothing checks a headless run: no prompter, or one that is not a person, asks
// nothing and keeps the unknown answer.
func TestNoPersonMeansResearchAsksNothing(t *testing.T) {
	testCases := []struct {
		name   string
		person *deadEndPersonPrompter
	}{
		{name: "no prompter", person: nil},
		{name: "prompter that is not a person", person: &deadEndPersonPrompter{isPerson: false,
			replies: []sharedmodels.Answer{deadEndTypedReply("an answer nobody should be asked for")}}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFocusedResearcherTestFixture(t)
			deadEndUnknownCore(fixture)
			ctx := context.Background()
			if testCase.person != nil {
				ctx = shared.WithPrompter(ctx, testCase.person)
			}
			questions := []researchmodels.ResearchQuestion{{ID: "Q1", Framework: "n8n", MustHave: true, AnsweredBy: researchmodels.AnsweredByWeb,
				Text: "How should the workflow meet SC1?", Decides: "success_criterion:SC1"}}

			answers, err := fixture.service().RunQuestions(ctx, deadEndIntent("n8n"), questions)

			if err != nil {
				t.Fatalf("expected the run to succeed, got %v", err)
			}
			if testCase.person != nil && len(testCase.person.questions) != 0 {
				t.Errorf("expected no question, got %+v", testCase.person.questions)
			}
			if len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerUnknown {
				t.Errorf("expected the answer to stay unknown, got %+v", answers)
			}
		})
	}
}

// TestResearchAsksThePersonAtMostThreeQuestions checks the per-run limit with four must-have unknown questions.
func TestResearchAsksThePersonAtMostThreeQuestions(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	deadEndUnknownCore(fixture)
	person := &deadEndPersonPrompter{isPerson: true}
	questions := []researchmodels.ResearchQuestion{}
	for _, criterion := range []string{"SC1", "SC2", "SC3", "SC4"} {
		questions = append(questions, researchmodels.ResearchQuestion{ID: "Q" + criterion, Framework: "n8n", MustHave: true,
			AnsweredBy: researchmodels.AnsweredByWeb, Text: "How should the workflow meet " + criterion + "?", Decides: "success_criterion:" + criterion})
	}

	_, err := fixture.service().RunQuestions(shared.WithPrompter(context.Background(), person), deadEndIntent("n8n"), questions)

	if err != nil {
		t.Fatalf("expected the run to succeed, got %v", err)
	}
	if len(person.questions) != 3 {
		t.Errorf("expected at most three questions to the person, got %d", len(person.questions))
	}
}

// TestPersonDecisionSkipsWebResearchAndOffersToChangeAnAnswerForAConflict checks a question only the person can
// answer: no researcher call, one question, and a conflict (decides conflict:) says Forge can change the earlier
// answer. A question that is neither must-have nor the person's decision is never asked.
func TestPersonDecisionSkipsWebResearchAndOffersToChangeAnAnswerForAConflict(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	deadEndUnknownCore(fixture)
	person := &deadEndPersonPrompter{isPerson: true, replies: []sharedmodels.Answer{deadEndTypedReply("Use the Hacker News front page")}}
	questions := []researchmodels.ResearchQuestion{
		{ID: "Q1", Framework: "n8n", AnsweredBy: researchmodels.AnsweredByPerson, Decides: "conflict:input_source",
			Text: "The intent's input is a Google News search but the goal describes the Hacker News front page; which source should the workflow read?"},
		{ID: "Q2", Framework: "n8n", AnsweredBy: researchmodels.AnsweredByWeb, Decides: "source:top_stories_endpoint",
			Text: deadEndOutsideQuestion},
	}

	answers, err := fixture.service().RunQuestions(shared.WithPrompter(context.Background(), person), deadEndIntent("n8n"), questions)

	if err != nil {
		t.Fatalf("expected the run to succeed, got %v", err)
	}
	if fixture.core.totalCalls() != 1 {
		t.Errorf("expected only the web question to reach the researcher, got %d calls", fixture.core.totalCalls())
	}
	if len(person.questions) != 1 || !strings.HasSuffix(person.questions[0].Text, "Do you know the answer? You can also ask Forge to change your earlier answer.") {
		t.Fatalf("expected one question offering to change the earlier answer, got %+v", person.questions)
	}
	if len(answers) != 2 || answers[0].Place != researchmodels.LookupPlacePerson || answers[1].Status != researchmodels.ResearchAnswerUnknown {
		t.Errorf("expected the person decision answered and the optional web question left unknown, got %+v", answers)
	}
}

// TestOpenQuestionFilterKeepsPersonAnsweredBy checks that a planner question marked person stays person.
func TestOpenQuestionFilterKeepsPersonAnsweredBy(t *testing.T) {
	questions := []researchmodels.ResearchQuestion{{Framework: "n8n", Text: "Which news source should the workflow read?",
		Decides: "intent:input_source", AnsweredBy: researchmodels.AnsweredByPerson}}

	filtered := research.FilterResearchQuestionsWithClassify(questions, "n8n", researchFacetSignedIntent(), research.LookupSources{})

	if len(filtered) != 1 || filtered[0].AnsweredBy != researchmodels.AnsweredByPerson {
		t.Errorf("expected answered_by person to be kept, got %+v", filtered)
	}
}

// TestPersonAnswerIsNotReplayedFromTheAnswerCacheOnTheNextRun runs research twice. The second run asks the person
// again instead of replaying the saved answer, and claims.jsonl keeps one claim per answer, still from the person,
// with no cache-origin copy.
func TestPersonAnswerIsNotReplayedFromTheAnswerCacheOnTheNextRun(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	deadEndUnknownCore(fixture)
	service := fixture.service()
	replies := []string{"Use the top stories API", "Skip stories without a URL", "Send it before 09:30"}
	firstPerson := &deadEndPersonPrompter{isPerson: true}
	secondPerson := &deadEndPersonPrompter{isPerson: true}
	for _, reply := range replies {
		firstPerson.replies = append(firstPerson.replies, deadEndTypedReply(reply))
		secondPerson.replies = append(secondPerson.replies, deadEndTypedReply(reply))
	}

	_, firstErr := service.RunResearch(shared.WithPrompter(context.Background(), firstPerson), deadEndIntent("n8n"))
	_, secondErr := service.RunResearch(shared.WithPrompter(context.Background(), secondPerson), deadEndIntent("n8n"))

	if firstErr != nil || secondErr != nil {
		t.Fatalf("expected both runs to succeed, got %v and %v", firstErr, secondErr)
	}
	if len(firstPerson.questions) != 3 || len(secondPerson.questions) != 3 {
		t.Errorf("expected the person asked again on the second run, got %d and %d questions",
			len(firstPerson.questions), len(secondPerson.questions))
	}
	claims, err := researchrepositories.NewResearchRepository(fixture.base.fileStore).FindClaims()
	if err != nil {
		t.Fatalf("reading claims: %v", err)
	}
	personClaims := 0
	for _, claim := range claims {
		if strings.HasPrefix(claim.Sources[0].URL, "forge://lookup/cache/") {
			t.Errorf("expected no cache-origin copy of a person's answer, got %+v", claim)
		}
		if research.ClaimOrigin(claim) == "person" {
			personClaims++
		}
	}
	if personClaims != len(replies) || len(claims) != len(replies) {
		t.Errorf("expected exactly %d person claims, got %d of %d claims: %+v", len(replies), personClaims, len(claims), claims)
	}
}

// TestCancelledResearchQuestionCountsAsUnknown checks that a person closing one question (closed input) leaves it
// unknown like Enter and research goes on, while a cancelled run still stops with ErrResearchCancelled.
func TestCancelledResearchQuestionCountsAsUnknown(t *testing.T) {
	questions := []researchmodels.ResearchQuestion{{ID: "Q1", Framework: "n8n", MustHave: true, AnsweredBy: researchmodels.AnsweredByWeb,
		Text: "How should the workflow meet SC1?", Decides: "success_criterion:SC1"}}
	t.Run("the person closes the question", func(t *testing.T) {
		fixture := newFocusedResearcherTestFixture(t)
		deadEndUnknownCore(fixture)
		closing := &deadEndClosingPrompter{}

		answers, err := fixture.service().RunQuestions(shared.WithPrompter(context.Background(), closing), deadEndIntent("n8n"), questions)

		if err != nil {
			t.Fatalf("expected research to go on, got %v", err)
		}
		if closing.asked != 1 || len(answers) != 1 || answers[0].Status != researchmodels.ResearchAnswerUnknown {
			t.Errorf("expected one closed question and an unknown answer, got asked=%d answers=%+v", closing.asked, answers)
		}
	})
	t.Run("the whole run is cancelled", func(t *testing.T) {
		fixture := newFocusedResearcherTestFixture(t)
		deadEndUnknownCore(fixture)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		closing := &deadEndClosingPrompter{cancelRun: cancel}

		_, err := fixture.service().RunQuestions(shared.WithPrompter(ctx, closing), deadEndIntent("n8n"), questions)

		var cancelledError *researcherrors.ErrResearchCancelled
		if !errors.As(err, &cancelledError) {
			t.Errorf("expected ErrResearchCancelled, got %v", err)
		}
	})
}

// deadEndClosingPrompter is a person who closes every question; cancelRun, when set, also cancels the run first.
type deadEndClosingPrompter struct {
	asked     int
	cancelRun context.CancelFunc
}

// Ask cancels the run when asked to, then answers with a closed input.
func (prompter *deadEndClosingPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.asked++
	if prompter.cancelRun != nil {
		prompter.cancelRun()
	}
	return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed(question.ID)
}

// AsksPerson is true: a person closed the question.
func (prompter *deadEndClosingPrompter) AsksPerson() bool { return true }

// TestQuestionIsIntentConflictNeedsTheMarkOrStrictWords checks the conflict rule: the conflict: decision mark, or
// the goal together with conflict, contradict or disagree; "goal" and "answer" alone are not enough.
func TestQuestionIsIntentConflictNeedsTheMarkOrStrictWords(t *testing.T) {
	testCases := []struct {
		name     string
		question researchmodels.ResearchQuestion
		want     bool
	}{
		{name: "conflict mark", want: true, question: researchmodels.ResearchQuestion{Text: "Which source should run?", Decides: "conflict:source"}},
		{name: "goal contradicts an answer", want: true, question: researchmodels.ResearchQuestion{Text: "The goal contradicts the input answer; which wins?", Decides: "intent:input"}},
		{name: "goal and answer only", want: false, question: researchmodels.ResearchQuestion{Text: "What answer does a working workflow need for this goal?", Decides: "goal"}},
		{name: "conflict without the goal", want: false, question: researchmodels.ResearchQuestion{Text: "Do two schedules conflict?", Decides: "block:trigger.schedule"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := research.QuestionIsIntentConflict(testCase.question)

			if got != testCase.want {
				t.Errorf("expected %v, got %v", testCase.want, got)
			}
		})
	}
}

// TestChangedIntentReanalysesGapsAndKeepsStillValidDecisions follows sign → research → reopen with a changed inputs
// answer → re-sign → research. The saved gaps carry the intent hash; the changed intent makes research analyse
// again, and the decision on a gap the new analysis finds again is kept. The same intent reuses the analysis.
func TestChangedIntentReanalysesGapsAndKeepsStillValidDecisions(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.intents.hashOf = func(intent *intakemodels.IntentContract) (string, error) {
		return "hash-of-" + intent.Inputs[0].Value, nil
	}
	harness.seedVerifiedClaims(t, "C1", "C2")
	first, err := harness.service.LoadOrAnalyzeGaps(context.Background(), false)
	requireNoError(t, err, "the first analysis")
	if first.Gaps.IntentHash != "hash-of-file://subscribers.csv" {
		t.Fatalf("expected the intent hash saved with the gaps, got %q", first.Gaps.IntentHash)
	}
	decided := *first.Gaps
	decided.Gaps = append([]researchmodels.Gap{}, first.Gaps.Gaps...)
	decided.Gaps[0].Decision = researchmodels.GapDecisionAdopted
	requireNoError(t, harness.researchRepository.SaveGaps(&decided), "saving the person's decision")
	keptGap := decided.Gaps[0]
	harness.intents.intent.Inputs = []intakemodels.NamedSource{{Name: "subscribers", Value: "google_sheets://Subscribers"}}
	harness.core.result = gapTestCompletedResult(gapTestProposalJSON(t, gapTestProposal{
		Steps: []gapTestProposalStep{{Text: "Read subscribers from the sheet.", ClaimIDs: []string{"C1"}}},
		Gaps: []gapTestProposalGap{
			{Severity: researchmodels.GapSeverityCould, RequestSays: "read the sheet", PracticeSays: "cache the sheet", ClaimIDs: []string{"C2"}},
			{Severity: keptGap.Severity, RequestSays: keptGap.RequestSays, PracticeSays: keptGap.PracticeSays, ClaimIDs: []string{"C1"}},
		},
	}))

	second, err := harness.service.LoadOrAnalyzeGaps(context.Background(), false)
	requireNoError(t, err, "the analysis after the reopen")
	third, err := harness.service.LoadOrAnalyzeGaps(context.Background(), false)
	requireNoError(t, err, "loading the analysis again")

	if len(harness.core.requests) != 2 {
		t.Fatalf("expected one new analysis for the changed intent and none for the same intent, got %d calls", len(harness.core.requests))
	}
	if second.Gaps.IntentHash != "hash-of-google_sheets://Subscribers" || third.Gaps.IntentHash != second.Gaps.IntentHash {
		t.Errorf("expected the new intent hash saved, got %q and %q", second.Gaps.IntentHash, third.Gaps.IntentHash)
	}
	decisionByRequest := map[string]string{}
	for _, gap := range second.Gaps.Gaps {
		decisionByRequest[gap.RequestSays] = gap.Decision
	}
	if len(second.Gaps.Gaps) != 2 || decisionByRequest["read the sheet"] != researchmodels.GapDecisionPending ||
		decisionByRequest[keptGap.RequestSays] != researchmodels.GapDecisionAdopted {
		t.Errorf("expected the new gap pending and the gap found again still adopted, got %+v", second.Gaps.Gaps)
	}
}

// TestPersonQuestionListsTheQuestionsOptionsThenIDontKnow checks that a person question offers the likely answers
// the question carries, then "I don't know", with the cursor on "I don't know" so Enter leaves it unknown.
func TestPersonQuestionListsTheQuestionsOptionsThenIDontKnow(t *testing.T) {
	fixture := newFocusedResearcherTestFixture(t)
	deadEndUnknownCore(fixture)
	person := &deadEndPersonPrompter{isPerson: true, replies: []sharedmodels.Answer{deadEndTypedReply("Hacker News front page")}}
	questions := []researchmodels.ResearchQuestion{{ID: "Q1", Framework: "n8n", AnsweredBy: researchmodels.AnsweredByPerson,
		Decides: "conflict:input_source", Text: "Which source should the workflow read?",
		Options: []string{"Hacker News front page", "Unknown", "Google News search"}}}

	answers, err := fixture.service().RunQuestions(shared.WithPrompter(context.Background(), person), deadEndIntent("n8n"), questions)

	if err != nil || len(person.questions) != 1 {
		t.Fatalf("expected one question to the person, got %v and %+v", err, person.questions)
	}
	asked := person.questions[0]
	values := []string{}
	for _, option := range asked.Options {
		values = append(values, option.Value)
	}
	if strings.Join(values, "|") != "Hacker News front page|Google News search|unknown" || asked.Default != "unknown" || !asked.AllowOther {
		t.Errorf("question = %+v, want the options, then unknown as the default, and a box for a typed answer", asked)
	}
	if len(answers) != 1 || answers[0].Answer != "Hacker News front page" {
		t.Errorf("expected the picked option kept as the person's answer, got %+v", answers)
	}
}

// TestFilterResearchQuestionsCleansTheOptionsOfAQuestion keeps at most four distinct, one-line, non-blank options.
func TestFilterResearchQuestionsCleansTheOptionsOfAQuestion(t *testing.T) {
	question := researchmodels.ResearchQuestion{ID: "Q1", Framework: "n8n", Text: "Which source?", Decides: "conflict:source",
		AnsweredBy: researchmodels.AnsweredByPerson,
		Options:    []string{" Hacker   News ", "hacker news", "", strings.Repeat("x", 121), "A", "B", "C", "D"}}

	filtered := research.FilterResearchQuestions([]researchmodels.ResearchQuestion{question}, "n8n", deadEndIntent("n8n"))

	if len(filtered) != 1 || strings.Join(filtered[0].Options, "|") != "Hacker News|A|B|C" {
		t.Errorf("expected the cleaned options, got %+v", filtered)
	}
}
