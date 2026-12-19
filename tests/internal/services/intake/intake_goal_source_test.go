package intake_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	intake "harness_cli/internal/services/intake"
)

// googleNewsSourceAnswer is the source answer that contradicted the Hacker News goal in the real session.
const googleNewsSourceAnswer = `Google News search for "AI news"`

// goalSourceIntent is an intent with the given goal and one source answer.
func goalSourceIntent(goal string, source string) *intakemodels.IntentContract {
	intent := &intakemodels.IntentContract{Goal: goal}
	if source != "" {
		intent.Inputs = []intakemodels.NamedSource{{Name: "source", Value: source}}
	}
	return intent
}

func TestGoalNamedSourcesListsKnownSitesAndSystemsAsWholeWords(t *testing.T) {
	testCases := []struct {
		goal string
		want string
	}{
		{hackerNewsWeeklyGoal, "hacker news"},
		{"Read news.ycombinator.com every day", "hacker news"},
		{"Watch Product Hunt and producthunt launches", "product hunt"},
		{"Summarize new GitHub issues and post to Slack", "github"},
		{"Watch my Slack channel #alerts every hour", "slack"},
		{"Read my Slack messages every day", "slack"},
		{"Get notified in Slack when a GitHub issue opens", "github"},
		{"Read from Slack and save a summary to Notion", "slack"},
		{"Email me a digest of Reddit posts", "reddit"},
		{"Watch youtu.be links and x.com mentions", "twitter,youtube"},
		{"Check github trending daily", "github trending"},
		{"Post the Reddit top posts to a file", "reddit"},
		{"Read my rss feed and save it", "rss feed"},
	}
	for _, testCase := range testCases {
		got := strings.Join(intake.GoalNamedSources(testCase.goal), ",")
		if got != testCase.want {
			t.Errorf("GoalNamedSources(%q) = %q, want %q", testCase.goal, got, testCase.want)
		}
	}
}

func TestGoalNamedSourcesIgnoresWordsThatAreNotClearlyASource(t *testing.T) {
	for _, goal := range []string{
		"Email me a summary of my folder every day",
		"Call the weather api and send alerts to me",
		"Send job alerts from my database to a file",
		"Give medium rare steak recipes",
		"Fit a nonlinear model and a regression",
		"Move dev to prod notes into the blog folder",
		"Fetch the top 5 stories and save them to a markdown file",
		"Summarize AI news and post it to Slack",
		"Save the top stories to Notion",
		"Append each result to Google Sheets",
		"Open a Jira ticket for every failed build",
		"Send a Discord message when the build breaks",
		"Create a page in Notion and a Linear issue",
		"Export the report into my Github repo",
	} {
		if sources := intake.GoalNamedSources(goal); len(sources) != 0 {
			t.Errorf("GoalNamedSources(%q) = %v, want none", goal, sources)
		}
	}
}

func TestGuardSourceAgainstGoalAsksWhenTheAnswerNamesNoneOfTheGoalsSources(t *testing.T) {
	question := intake.GuardSourceAgainstGoal(goalSourceIntent(hackerNewsWeeklyGoal, googleNewsSourceAnswer))

	if question == nil {
		t.Fatal("expected a question: the goal names Hacker News and the answer is Google News")
	}
	if !strings.Contains(question.Text, "Hacker News") || !strings.Contains(question.Text, googleNewsSourceAnswer) {
		t.Errorf("question text = %q, want both sources named", question.Text)
	}
	if question.Kind != sharedmodels.QuestionKindSingleChoice || len(question.Options) != 2 {
		t.Fatalf("question = %+v, want a single choice with two options", question)
	}
	goalOption := question.Options[0]
	if question.Default != goalOption.Value || question.Recommended != goalOption.Value {
		t.Errorf("default %q and recommended %q, want the goal's source %q", question.Default, question.Recommended, goalOption.Value)
	}
	if !intake.IsSpecificValue("source", goalOption.Value) || !strings.Contains(goalOption.Value, "Hacker News") {
		t.Errorf("goal source %q must be specific and name Hacker News", goalOption.Value)
	}
	if strings.Contains(goalOption.Value, "markdown") {
		t.Errorf("goal source %q must not carry the output part of the goal", goalOption.Value)
	}
	if question.Options[1].Value != googleNewsSourceAnswer {
		t.Errorf("answer option value = %q, want the answer kept", question.Options[1].Value)
	}
}

func TestGuardSourceAgainstGoalStaysQuietWhenThereIsNothingToContradict(t *testing.T) {
	testCases := []struct {
		name   string
		goal   string
		source string
	}{
		{"answer names the site", hackerNewsWeeklyGoal, "Hacker News front page, top 5 stories"},
		{"answer uses the site's address", hackerNewsWeeklyGoal, "news.ycombinator.com top stories"},
		{"goal names no source", "Fetch the top 5 stories and save them", googleNewsSourceAnswer},
		{"no inputs", hackerNewsWeeklyGoal, ""},
		{"no-source answer", hackerNewsWeeklyGoal, "none"},
		{"goal posts to slack", "Summarize AI news and post it to Slack", googleNewsSourceAnswer},
		{"goal saves to notion", "Save the top stories to Notion", googleNewsSourceAnswer},
		{"goal appends to google sheets", "Append each result to Google Sheets", googleNewsSourceAnswer},
		{"goal opens a jira ticket", "Open a Jira ticket for every failed build", googleNewsSourceAnswer},
		{"reddit goal and reddit answer", "Email me a digest of Reddit posts", "Reddit r/x top posts"},
		{"reddit goal and r/ answer", "Email me a digest of Reddit posts", "r/golang top posts"},
		{"twitter goal and x.com answer", "Read Twitter mentions every day", "x.com search for our brand"},
		{"slack goal and #channel answer", "Watch my Slack channel every day", "#alerts channel history"},
		{"gmail goal and inbox answer", "Summarize my Gmail every day", `inbox search "label:invoices"`},
	}
	for _, testCase := range testCases {
		if question := intake.GuardSourceAgainstGoal(goalSourceIntent(testCase.goal, testCase.source)); question != nil {
			t.Errorf("%s: asked %+v, want no question", testCase.name, question)
		}
	}
}

// goalSourceHarness is an n8n harness whose schedule answer agrees with the goal and whose source answer is Google News.
func goalSourceHarness(t *testing.T) *intakeTestHarness {
	t.Helper()
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["schedule"] = []string{"every monday at 9am"}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.prompter.answers["inputs"] = []string{googleNewsSourceAnswer}
	return harness
}

func TestRunIntakeAsksTheGoalSourceQuestionOnceAndAppliesTheGoalsSourceOnEnter(t *testing.T) {
	harness := goalSourceHarness(t)
	person := &intakePersonPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}, person)

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("contradiction.goal_source") != 1 {
		t.Fatalf("asked %v, want the goal-source question once", harness.prompter.askedSlots())
	}
	inputs := intakeFindAssumption(t, intent, "inputs")
	if !strings.Contains(inputs.Value, "Hacker News") || len(intent.Inputs) != 1 || intent.Inputs[0].Value != inputs.Value {
		t.Errorf("inputs assumption %q and inputs %+v, want the goal's Hacker News source", inputs.Value, intent.Inputs)
	}
	saved := intakeSavedAnswerOfSlot(t, harness.intakeSavedAnswersOf(t), "inputs")
	if len(saved.Values) != 1 || saved.Values[0] != inputs.Value {
		t.Errorf("saved inputs = %+v, want %q", saved, inputs.Value)
	}
}

func TestRunIntakeDoesNotAskTheGoalSourceQuestionAgainAfterThePersonKeptTheirAnswer(t *testing.T) {
	harness := goalSourceHarness(t)
	harness.prompter.answers["contradiction.goal_source"] = []string{googleNewsSourceAnswer}
	request := requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}
	first, firstError := harness.service.RunIntake(t.Context(), request, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})
	requireNoError(t, firstError, "first RunIntake")
	if first.Inputs[0].Value != googleNewsSourceAnswer {
		t.Fatalf("inputs = %+v, want the kept answer", first.Inputs)
	}
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{"outputs": {"a markdown file other.md"}})
	harness.policy.prompter = harness.prompter
	request.ForgetAnswers = []string{"outputs"}

	intent, err := harness.service.RunIntake(t.Context(), request, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})

	requireNoError(t, err, "second RunIntake")
	if harness.prompter.askCount("contradiction.goal_source") != 0 {
		t.Fatalf("asked %v, want the decided goal-source question not asked again", harness.prompter.askedSlots())
	}
	if intent.Inputs[0].Value != googleNewsSourceAnswer {
		t.Errorf("inputs = %+v, want the kept answer", intent.Inputs)
	}
}

func TestRunIntakeDoesNotAskTheGoalSourceQuestionAgainAfterTheGoalsSourceWasApplied(t *testing.T) {
	harness := goalSourceHarness(t)
	request := requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}
	_, firstError := harness.service.RunIntake(t.Context(), request, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})
	requireNoError(t, firstError, "first RunIntake")
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{"outputs": {"a markdown file other.md"}})
	harness.policy.prompter = harness.prompter
	request.ForgetAnswers = []string{"outputs"}

	intent, err := harness.service.RunIntake(t.Context(), request, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})

	requireNoError(t, err, "second RunIntake")
	if harness.prompter.askCount("contradiction.goal_source") != 0 {
		t.Fatalf("asked %v, want no goal-source question on the next run", harness.prompter.askedSlots())
	}
	if !strings.Contains(intent.Inputs[0].Value, "Hacker News") {
		t.Errorf("inputs = %+v, want the goal's source kept", intent.Inputs)
	}
}

func TestRunIntakeDoesNotAskTheGoalSourceQuestionWhenTheAnswerNamesTheSite(t *testing.T) {
	harness := goalSourceHarness(t)
	harness.prompter.answers["inputs"] = []string{"Hacker News front page, top 5 stories"}

	_, err := harness.service.RunIntake(t.Context(), requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("contradiction.goal_source") != 0 {
		t.Errorf("asked %v, want no goal-source question", harness.prompter.askedSlots())
	}
}

func TestRunIntakeDoesNotAskTheGoalSourceQuestionWithoutAPersonOrInAnAnswersRun(t *testing.T) {
	harness := goalSourceHarness(t)
	_, plainError := harness.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal})
	requireNoError(t, plainError, "RunIntake without a person")
	if harness.prompter.askCount("contradiction.goal_source") != 1 {
		t.Fatalf("asked %v, want a questioned interview to ask the goal-source question once", harness.prompter.askedSlots())
	}

	saved := newFixedFrameworkHarness(t, "typescript")
	for slot, value := range map[string]string{
		"schedule": "every monday at 9am", "autonomy": "L1", "outputs": "a markdown file hn.md", "inputs": googleNewsSourceAnswer,
		"accounts": "none",
	} {
		requireNoError(t, saved.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: slot, Question: slot + "?", Values: []string{value}}), "saving "+slot)
	}
	_, quietError := saved.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal})
	requireNoError(t, quietError, "RunIntake with everything saved and no person")
	if saved.prompter.askCount("contradiction.goal_source") != 0 {
		t.Errorf("asked %v, want nothing asked when no person answers", saved.prompter.askedSlots())
	}

	answersRun := goalSourceHarness(t)
	_, answersError := answersRun.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath})
	if answersError != nil {
		t.Logf("answers run ended with %v", answersError)
	}
	if answersRun.prompter.askCount("contradiction.goal_source") != 0 {
		t.Errorf("asked %v, want no goal-source question in an --answers run", answersRun.prompter.askedSlots())
	}
}

func TestGuardSourceAgainstGoalIgnoresASourceTheOutputsName(t *testing.T) {
	intent := goalSourceIntent("Watch Reddit posts every day", googleNewsSourceAnswer)
	intent.Assumptions = []intakemodels.Assumption{{Slot: "outputs", Value: "Reddit r/mybot"}}

	if question := intake.GuardSourceAgainstGoal(intent); question != nil {
		t.Errorf("asked %+v, want no question: the outputs name Reddit", question)
	}
	intent.Assumptions = nil
	intent.Outputs = []intakemodels.NamedSource{{Name: "destination", Value: "a Reddit thread"}}
	if question := intake.GuardSourceAgainstGoal(intent); question != nil {
		t.Errorf("asked %+v, want no question: the outputs field names Reddit", question)
	}
}

func TestGuardSourceAgainstGoalCutsTheClauseAtTheWholeWordName(t *testing.T) {
	intent := goalSourceIntent("Nonlinear and robust fits: read from Linear issues and save notes", googleNewsSourceAnswer)

	question := intake.GuardSourceAgainstGoal(intent)

	if question == nil || !strings.HasSuffix(question.Options[0].Value, "Linear issues") {
		t.Fatalf("question = %+v, want a goal source ending at the whole word \"Linear issues\"", question)
	}
}

func TestGuardSourceAgainstGoalShowsNamesTheWayTheirOwnersWriteThem(t *testing.T) {
	for goal, want := range map[string]string{
		"Check the BBC headlines daily": "BBC", "Summarize new GitHub issues": "GitHub",
		"Read my rss feed every day": "RSS feed", "Watch YouTube videos about Go": "YouTube", "Summarize Hacker News top stories": "Hacker News",
	} {
		question := intake.GuardSourceAgainstGoal(goalSourceIntent(goal, googleNewsSourceAnswer))

		if question == nil || !strings.Contains(question.Text, "reads from "+want+" but") {
			t.Errorf("goal %q: question = %+v, want the name %q", goal, question, want)
		}
	}
}

func TestGuardSourceAgainstGoalKeepsSeveralInputsTogetherInTheAnswerOption(t *testing.T) {
	intent := goalSourceIntent(hackerNewsWeeklyGoal, "Google News search for AI")
	intent.Inputs = append(intent.Inputs, intakemodels.NamedSource{Name: "source", Value: "Bing News search for ML"})

	question := intake.GuardSourceAgainstGoal(intent)

	if question == nil || question.Options[1].Value != "Google News search for AI; Bing News search for ML" {
		t.Fatalf("question = %+v, want the answer option to hold both inputs", question)
	}
}

func TestRunIntakeKeepsTheInputsUntouchedWhenThePersonKeepsTheirAnswer(t *testing.T) {
	harness := goalSourceHarness(t)
	harness.prompter.answers["contradiction.goal_source"] = []string{googleNewsSourceAnswer}

	intent, err := harness.service.RunIntake(t.Context(), requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})

	requireNoError(t, err, "RunIntake")
	if len(intent.Inputs) != 1 || intent.Inputs[0].Value != googleNewsSourceAnswer {
		t.Errorf("inputs = %+v, want the kept answer unchanged", intent.Inputs)
	}
}

func TestGuardSourceAgainstGoalAsksForASlackReadGoalAndAnswerWithoutSlack(t *testing.T) {
	question := intake.GuardSourceAgainstGoal(goalSourceIntent("Read my Slack messages every day", googleNewsSourceAnswer))

	if question == nil || !strings.Contains(question.Text, "reads from Slack but") {
		t.Errorf("question = %+v, want a question about Slack", question)
	}
}

func TestGuardSourceAgainstGoalRecommendsTheGoalsHackerNewsClauseForTheRealGoal(t *testing.T) {
	goal := "Every Monday at 9am, fetch the top 5 Hacker News stories from the front page and save them to a markdown file"

	question := intake.GuardSourceAgainstGoal(goalSourceIntent(goal, googleNewsSourceAnswer))

	if question == nil {
		t.Fatal("expected a question for the real goal")
	}
	if question.Recommended != "fetch the top 5 Hacker News stories from the front page" || question.Default != question.Recommended {
		t.Errorf("recommended = %q, default = %q, want the Hacker News clause", question.Recommended, question.Default)
	}
}
