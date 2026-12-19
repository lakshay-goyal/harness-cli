package intake_test

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	intake "harness_cli/internal/services/intake"
)

// The goal of the session where Forge asked the same questions again and again.
const hackerNewsWeeklyGoal = "Every Monday at 9am, fetch the top 5 Hacker News stories and save them to a markdown file"

// hackerNewsWeeklySchedule is the cron line "Every Monday at 9am" normalizes to.
const hackerNewsWeeklySchedule = "0 9 * * 1"

// intakePersonPrompter is the scripted prompter that says a person answers, like the TUI and the terminal.
type intakePersonPrompter struct {
	*intakeScriptedPrompter
}

// AsksPerson says a person reads the questions.
func (prompter *intakePersonPrompter) AsksPerson() bool { return true }

func TestNormalizeScheduleReadsWeeklyPhrasesAsCron(t *testing.T) {
	testCases := []struct {
		phrase string
		want   string
	}{
		{phrase: "every monday at 9am", want: "0 9 * * 1"},
		{phrase: "Every Monday at 9am (UTC)", want: "0 9 * * 1"},
		{phrase: "Every Monday at 9:00 UTC", want: "0 9 * * 1"},
		{phrase: "every monday at 9am gmt", want: "0 9 * * 1"},
		{phrase: "Every Monday at 9am", want: "0 9 * * 1"},
		{phrase: "mondays at 09:00", want: "0 9 * * 1"},
		{phrase: "Mondays at 09:00", want: "0 9 * * 1"},
		{phrase: "monday 9am", want: "0 9 * * 1"},
		{phrase: "weekly on monday at 9:30", want: "30 9 * * 1"},
		{phrase: "every mon and thu at 8am", want: "0 8 * * 1,4"},
		{phrase: "every week on friday 17:00", want: "0 17 * * 5"},
		{phrase: "every sunday at 12pm", want: "0 12 * * 0"},
		{phrase: "tuesdays and fridays at 6:15 pm", want: "15 18 * * 2,5"},
		{phrase: "weekly", want: "0 9 * * 1"},
		{phrase: "every week", want: "0 9 * * 1"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.phrase, func(t *testing.T) {
			normalized, isReadable := intake.NormalizeSchedule(testCase.phrase)

			if !isReadable || normalized != testCase.want {
				t.Fatalf("NormalizeSchedule(%q) = %q, %v; want %q", testCase.phrase, normalized, isReadable, testCase.want)
			}
			if !intake.IsSpecificValue("schedule", testCase.phrase) {
				t.Errorf("schedule %q must pass the specificity check", testCase.phrase)
			}
		})
	}
}

func TestNormalizeScheduleWeeklyIsOnceAWeekNotEveryWeekday(t *testing.T) {
	for _, phrase := range []string{"weekly", "every week", "Weekly"} {
		normalized, _ := intake.NormalizeSchedule(phrase)

		if normalized == "weekday 09:00" || normalized != "0 9 * * 1" {
			t.Errorf("NormalizeSchedule(%q) = %q, want once a week on Monday (0 9 * * 1), not every weekday", phrase, normalized)
		}
	}
}

func TestNormalizeScheduleNeverGuessesAMissingWeeklyTime(t *testing.T) {
	for _, phrase := range []string{"every monday", "mondays", "every monday unless it is a holiday at 9am", "monday 25:00", "monday 13pm"} {
		if normalized, isReadable := intake.NormalizeSchedule(phrase); isReadable {
			t.Errorf("NormalizeSchedule(%q) = %q, want unreadable", phrase, normalized)
		}
	}
}

func TestNormalizeScheduleKeepsTheExistingShorthands(t *testing.T) {
	testCases := []struct{ phrase, want string }{
		{"every hour", "every 1 hours"},
		{"daily at 9:30pm", "daily 21:30"},
		{"weekdays at 08:00", "weekday 08:00"},
		{"every 15 minutes", "every 15 minutes"},
		{"0 9 * * 1-5", "0 9 * * 1-5"},
	}
	for _, testCase := range testCases {
		if normalized, isReadable := intake.NormalizeSchedule(testCase.phrase); !isReadable || normalized != testCase.want {
			t.Errorf("NormalizeSchedule(%q) = %q, %v; want %q", testCase.phrase, normalized, isReadable, testCase.want)
		}
	}
}

func TestSourceSpecificityAcceptsANamedPublicSiteWithWhatToRead(t *testing.T) {
	for _, value := range []string{
		"Hacker News, read the top 5 stories",
		"Hacker News front page — the current top 5 stories with links and points",
		"Hacker News front page, top 5 stories",
		"news.ycombinator.com top stories",
		"Product Hunt top products of the day",
		"Stack Overflow newest questions tagged go",
		"arxiv new papers in cs.AI",
	} {
		if !intake.IsSpecificValue("source", value) {
			t.Errorf("source %q names a public site and what to read; it must pass", value)
		}
	}
}

func TestSourceSpecificityStillRefusesGenericAnswers(t *testing.T) {
	for _, value := range []string{"the front page", "medium rare steak recipes", "dev to prod deploy notes", "news", "the internet", "news feed please", "search the internet please", "my data", "stuff"} {
		if intake.IsSpecificValue("source", value) {
			t.Errorf("generic source %q must still fail", value)
		}
	}
}

func TestRunIntakeAppliesAWeeklySchedulePrefillAndDoesNotAskTheSchedule(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.core.script(intakeTestTaskPropose, intakeReply(intakeProposalJSON(
		`[{"slot":"schedule","value":"Every Monday at 9am (UTC)","evidence":"Every Monday at 9am"},`+
			`{"slot":"inputs","value":"Hacker News front page — the current top 5 stories with links and points","evidence":"the top 5 Hacker News stories"}]`,
		`[]`)))

	intent, err := harness.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal})

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("schedule") != 0 || harness.prompter.askCount("inputs") != 0 {
		t.Fatalf("asked %v, want neither schedule nor inputs: the goal states both", harness.prompter.askedSlots())
	}
	if intent.Trigger.Every != hackerNewsWeeklySchedule {
		t.Errorf("trigger.every = %q, want %q", intent.Trigger.Every, hackerNewsWeeklySchedule)
	}
	if harness.prompter.askCount("contradiction.goal_schedule") != 0 {
		t.Errorf("the prefilled schedule agrees with the goal; no contradiction question may be asked")
	}
}

func TestFollowUpWithoutModelOptionsOffersNoCannedChoices(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["schedule"] = []string{"every monday at 9am"}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.prompter.answers["inputs"] = []string{"news", "Hacker News, read the top 5 stories"}

	intent, err := harness.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal})

	requireNoError(t, err, "RunIntake")
	followUp := harness.prompter.askedQuestion(t, "inputs")
	if followUp.ID != "inputs.followup" {
		t.Fatalf("last inputs question = %q, want the follow-up", followUp.ID)
	}
	if len(followUp.Options) != 0 || followUp.Default != "" || followUp.Recommended != "" || followUp.Kind != sharedmodels.QuestionKindFreeText {
		t.Errorf("follow-up = %+v, want free text with no options, default or recommendation", followUp)
	}
	if strings.Contains(followUp.Default, "Google News") {
		t.Errorf("follow-up default %q is a canned answer unrelated to the goal", followUp.Default)
	}
	inputs := intakeFindAssumption(t, intent, "inputs")
	if inputs.Value != "Hacker News, read the top 5 stories" || inputs.Unresolved {
		t.Errorf("inputs = %+v, want the typed Hacker News source", inputs)
	}
	if options := intake.FollowUpOptions("inputs", nil, hackerNewsWeeklyGoal); len(options) != 0 {
		t.Errorf("FollowUpOptions for inputs without model options = %v, want none", options)
	}
}

func TestFollowUpWithoutModelOptionsOffersChoicesWithADefaultForScheduleAndOutputs(t *testing.T) {
	scheduleOptions := intake.FollowUpOptions("schedule", nil, hackerNewsWeeklyGoal)
	wantSchedule := []string{"0 9 * * 1", "daily 09:00", "every 1 hours", "weekday 08:00"}
	if strings.Join(scheduleOptions, "|") != strings.Join(wantSchedule, "|") {
		t.Errorf("schedule options = %v, want the goal's schedule first, then %v", scheduleOptions, wantSchedule[1:])
	}
	plainOptions := intake.FollowUpOptions("schedule", nil, "Fetch the top 5 stories")
	if strings.Join(plainOptions, "|") != "daily 09:00|every 1 hours|weekday 08:00" {
		t.Errorf("schedule options without a goal schedule = %v", plainOptions)
	}
	outputOptions := intake.FollowUpOptions("outputs", nil, hackerNewsWeeklyGoal)
	if strings.Join(outputOptions, "|") != "me|#alerts|me@example.com" {
		t.Errorf("outputs options = %v, want me, #alerts, me@example.com", outputOptions)
	}
}

func TestScheduleFollowUpHasChoicesAndADefaultSoDelegatingResolvesIt(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["schedule"] = []string{"No preference; use your best judgement."}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.prompter.answers["inputs"] = []string{"Hacker News, read the top 5 stories"}
	person := &followUpDefaultPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), requests.IntakeRequest{Goal: "Send me the top 5 Hacker News stories"}, person)

	requireNoError(t, err, "RunIntake")
	followUp := harness.prompter.askedQuestion(t, "schedule")
	if followUp.ID != "schedule.followup" || followUp.Kind != sharedmodels.QuestionKindSingleChoice || followUp.Default != "daily 09:00" || len(followUp.Options) != 3 {
		t.Fatalf("schedule follow-up = %+v, want single choice with default daily 09:00", followUp)
	}
	if schedule := intakeFindAssumption(t, intent, "schedule"); schedule.Unresolved {
		t.Errorf("schedule = %+v, want it resolved by the offered default", schedule)
	}
}

func TestRunIntakeRefusesAChangedScheduleItCannotReadBeforeAsking(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	request := intakeTestRequest()
	request.ChangeAnswers = []requests.IntakeAnswerChange{{Slot: "schedule", Answer: "whenever it feels right"}}

	_, err := harness.runIntake(request)

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || invalidInput.Field != "change_answers.answer" {
		t.Fatalf("err = %v, want ErrInvalidInput for change_answers.answer", err)
	}
	if !strings.Contains(invalidInput.Reason, "every monday at 9am") || !strings.Contains(invalidInput.Reason, "daily 09:00") {
		t.Errorf("reason = %q, want the accepted schedule forms listed", invalidInput.Reason)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	if len(harness.prompter.asked) != 0 {
		t.Errorf("asked %v, want the change refused before any question", harness.prompter.askedSlots())
	}
	harness.requireNoIntentFile(t)
}

func TestRunIntakeSavesAWeeklyScheduleChangeNormalizedAndDoesNotAskAgain(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	request := requests.IntakeRequest{Goal: hackerNewsWeeklyGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "schedule", Answer: "Every Monday at 9am"}}}

	intent, err := intakeRunTwice(t, harness, map[string][]string{}, request)

	requireNoError(t, err, "second RunIntake")
	if harness.prompter.askCount("schedule") != 0 {
		t.Fatalf("asked %v, want the changed schedule used without asking", harness.prompter.askedSlots())
	}
	if intent.Trigger.Every != hackerNewsWeeklySchedule {
		t.Errorf("trigger.every = %q, want %q", intent.Trigger.Every, hackerNewsWeeklySchedule)
	}
	saved := intakeSavedAnswerOfSlot(t, harness.intakeSavedAnswersOf(t), "schedule")
	if len(saved.Values) != 1 || saved.Values[0] != hackerNewsWeeklySchedule {
		t.Errorf("saved schedule = %+v, want the normalized %q", saved, hackerNewsWeeklySchedule)
	}
}

func TestGuardScheduleAgainstGoalAsksOnlyWhenTheyDiffer(t *testing.T) {
	differing := &intakemodels.IntentContract{Goal: hackerNewsWeeklyGoal, Trigger: intakemodels.IntentTrigger{Type: "schedule", Every: "every 1 hours"}}
	sameMeaning := &intakemodels.IntentContract{Goal: hackerNewsWeeklyGoal, Trigger: intakemodels.IntentTrigger{Type: "schedule", Every: "mondays at 09:00"}}
	noGoalSchedule := &intakemodels.IntentContract{Goal: "Fetch the top 5 Hacker News stories", Trigger: intakemodels.IntentTrigger{Type: "schedule", Every: "every 1 hours"}}

	question := intake.GuardScheduleAgainstGoal(differing)

	if question == nil {
		t.Fatal("expected a question when the goal says Monday 9am and the answer says every hour")
	}
	if !strings.Contains(question.Text, "Every Monday at 9am") || !strings.Contains(question.Text, "every 1 hours") {
		t.Errorf("question text = %q, want both schedules named", question.Text)
	}
	if question.Kind != sharedmodels.QuestionKindSingleChoice || question.Default != "goal" || question.Recommended != "goal" {
		t.Errorf("question = %+v, want single choice with the goal's schedule recommended", question)
	}
	if intake.GuardScheduleAgainstGoal(sameMeaning) != nil {
		t.Error("the same schedule in other words must not be asked about")
	}
	if intake.GuardScheduleAgainstGoal(noGoalSchedule) != nil {
		t.Error("a goal without a schedule must not be asked about")
	}
}

func TestRunIntakeAsksWhenTheScheduleAnswerContradictsTheGoalAndAppliesTheChoice(t *testing.T) {
	testCases := []struct {
		name   string
		choice []string
		want   string
	}{
		{name: "one Enter keeps the goal's schedule", choice: nil, want: hackerNewsWeeklySchedule},
		{name: "picking the answer keeps the answer", choice: []string{"answer"}, want: "every 1 hours"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newFixedFrameworkHarness(t, "n8n")
			harness.prompter.answers["autonomy"] = []string{"L1"}
			harness.prompter.answers["schedule"] = []string{"every hour"}
			harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
			harness.prompter.answers["inputs"] = []string{"Hacker News, read the top 5 stories"}
			harness.prompter.answers["contradiction.goal_schedule"] = testCase.choice

			intent, err := harness.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal})

			requireNoError(t, err, "RunIntake")
			if harness.prompter.askCount("contradiction.goal_schedule") != 1 {
				t.Fatalf("asked %v, want the goal-schedule question once", harness.prompter.askedSlots())
			}
			if intent.Trigger.Every != testCase.want {
				t.Errorf("trigger.every = %q, want %q", intent.Trigger.Every, testCase.want)
			}
			if schedule := intakeFindAssumption(t, intent, "schedule"); schedule.Value != testCase.want {
				t.Errorf("schedule assumption = %q, want %q", schedule.Value, testCase.want)
			}
			saved := intakeSavedAnswerOfSlot(t, harness.intakeSavedAnswersOf(t), "schedule")
			if saved.Values[0] != testCase.want {
				t.Errorf("saved schedule = %v, want %q so the next interview keeps the choice", saved.Values, testCase.want)
			}
		})
	}
}

func TestRunIntakeAsksThePersonForACriterionWhenTheDraftReturnsUnknown(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"schedule is contradictory"}`))
	ownWords := "a markdown file with 5 Hacker News stories exists after each Monday run"
	harness.prompter.answers["success_criteria"] = []string{ownWords}
	person := &intakePersonPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), intakeTestRequest(), person)

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("success_criteria") != 1 {
		t.Fatalf("asked %v, want one success criterion question", harness.prompter.askedSlots())
	}
	if question := harness.prompter.askedQuestion(t, "success_criteria"); !strings.HasPrefix(question.Text, "How will you know it worked?") {
		t.Errorf("question text = %q", question.Text)
	}
	want := intakemodels.SuccessCriterion{
		ID: "SC1", Text: ownWords, Check: intakemodels.CriterionCheckDeterministic,
		Origin: intakemodels.CriterionOriginUser, Evidence: ownWords,
	}
	if len(intent.SuccessCriteria) != 1 || intent.SuccessCriteria[0] != want {
		t.Fatalf("criteria = %+v, want exactly %+v", intent.SuccessCriteria, want)
	}
	for _, problem := range harness.intentService.CheckIntent(intent) {
		if strings.HasPrefix(problem.Path, "success_criteria") {
			t.Errorf("criterion problem %s: %s", problem.Path, problem.Message)
		}
	}
}

func TestRunIntakeWithoutAPersonKeepsNoCriterionWhenTheDraftReturnsUnknown(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"schedule is contradictory"}`))

	intent, err := harness.runIntake(intakeTestRequest())

	if harness.prompter.askCount("success_criteria") != 0 {
		t.Fatalf("asked %v, want no criterion question without a person", harness.prompter.askedSlots())
	}
	if intent != nil && len(intent.SuccessCriteria) != 0 {
		t.Errorf("criteria = %+v, want none", intent.SuccessCriteria)
	}
	incomplete := intakeRequireDraftIncomplete(t, err)
	if intakeProblemWithPrefix(incomplete.Problems, "success_criteria") == "" {
		t.Errorf("problems = %v, want the missing success criterion reported", incomplete.Problems)
	}
}

func TestGoalSchedulePhraseReadsOnlyAnExplicitTime(t *testing.T) {
	testCases := []struct {
		goal     string
		wantCron string
	}{
		{goal: "Send the top 10 every Monday at 9", wantCron: "0 9 * * 1"},
		{goal: "Send me the top 5 on Monday"},
		{goal: "Every Monday, 5 new jobs from Indeed"},
		{goal: "Post on Saturday 10 photos"},
		{goal: "Every Monday at 9am, fetch the top 10 stories", wantCron: "0 9 * * 1"},
		{goal: "Post every day at 17:30 the top 10 photos", wantCron: "30 17 * * *"},
		{goal: "Check every 2 hours, then save the top 3", wantCron: "every 2 hours"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.goal, func(t *testing.T) {
			phrase, schedule, found := intake.GoalSchedulePhrase(testCase.goal)

			if testCase.wantCron == "" && found {
				t.Fatalf("GoalSchedulePhrase(%q) = %q, %q; want no schedule: no explicit time", testCase.goal, phrase, schedule)
			}
			if testCase.wantCron != "" && (!found || !isSameCronMeaning(schedule, testCase.wantCron)) {
				t.Fatalf("GoalSchedulePhrase(%q) = %q, %q, %v; want %q", testCase.goal, phrase, schedule, found, testCase.wantCron)
			}
		})
	}
}

// isSameCronMeaning says whether the schedule is the wanted one, or the shorthand for it ("daily 17:30").
func isSameCronMeaning(schedule string, wanted string) bool {
	if schedule == wanted {
		return true
	}
	return wanted == "30 17 * * *" && schedule == "daily 17:30"
}

func TestGoalSchedulePhraseGivesNothingForTwoSchedules(t *testing.T) {
	for _, goal := range []string{
		"Every Monday at 9am and every Friday at 5pm, send the report",
		"Send the report every Monday at 9am and every Friday at 5pm",
		"Every Monday at 9am, and on Fridays at 5pm send a recap",
	} {
		if phrase, schedule, found := intake.GoalSchedulePhrase(goal); found {
			t.Errorf("GoalSchedulePhrase(%q) = %q, %q; want none, the goal names two schedules", goal, phrase, schedule)
		}
	}
}

func TestNormalizeScheduleRefusesASecondDayAfterTheTimeButReadsATimeBeforeTheDay(t *testing.T) {
	if normalized, isReadable := intake.NormalizeSchedule("every monday at 9am and every friday at 5pm"); isReadable {
		t.Errorf("two schedules read as one line %q", normalized)
	}
	if normalized, isReadable := intake.NormalizeSchedule("at 9am every monday and friday"); !isReadable || normalized != "0 9 * * 1,5" {
		t.Errorf("NormalizeSchedule(time before days) = %q, %v; want 0 9 * * 1,5", normalized, isReadable)
	}
}

func TestGoalSchedulePhraseIgnoresOrdinaryWordsThatLookLikeSchedules(t *testing.T) {
	for _, goal := range []string{
		"Compute my hourly rate from invoices",
		"Find every 2 hours of video",
		"Collect 5 headlines and thus 2 reports",
		"Get 3 of the Sun headlines",
	} {
		if phrase, schedule, found := intake.GoalSchedulePhrase(goal); found {
			t.Errorf("GoalSchedulePhrase(%q) = %q, %q; want none", goal, phrase, schedule)
		}
	}
	if _, isReadable := intake.NormalizeSchedule("mon and thus 8am"); isReadable {
		t.Error("\"thus\" must not be read as Thursday")
	}
}

func TestRunIntakeDoesNotAskTheGoalScheduleQuestionAgainAfterThePersonPickedTheAnswer(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["schedule"] = []string{"every hour"}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.prompter.answers["inputs"] = []string{"Hacker News, read the top 5 stories"}
	harness.prompter.answers["contradiction.goal_schedule"] = []string{"answer"}
	request := requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}
	_, firstError := harness.runIntake(request)
	requireNoError(t, firstError, "first RunIntake")
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{"outputs": {"a markdown file other.md"}})
	harness.policy.prompter = harness.prompter
	request.ForgetAnswers = []string{"outputs"}

	intent, err := harness.service.RunIntake(t.Context(), request, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})

	requireNoError(t, err, "second RunIntake")
	if harness.prompter.askCount("contradiction.goal_schedule") != 0 {
		t.Fatalf("asked %v, want the decided goal-schedule question not asked again", harness.prompter.askedSlots())
	}
	if intent.Trigger.Every != "every 1 hours" {
		t.Errorf("trigger.every = %q, want the picked answer kept", intent.Trigger.Every)
	}
}

func TestRunIntakeAsksTheGoalScheduleQuestionForAStaleSavedScheduleEvenWhenNothingElseIsAsked(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	for slot, value := range map[string]string{
		"schedule": "every hour", "autonomy": "L1", "outputs": "a markdown file hn.md",
		"inputs": "Hacker News, read the top 5 stories",
	} {
		requireNoError(t, harness.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: slot, Question: slot + "?", Values: []string{value}}), "saving "+slot)
	}
	harness.prompter.answers["contradiction.goal_schedule"] = []string{"goal"}
	person := &intakePersonPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}, person)

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("contradiction.goal_schedule") != 1 {
		t.Fatalf("asked %v, want the goal-schedule question once for the stale saved schedule", harness.prompter.askedSlots())
	}
	if intent.Trigger.Every != hackerNewsWeeklySchedule {
		t.Errorf("trigger.every = %q, want the goal's %q", intent.Trigger.Every, hackerNewsWeeklySchedule)
	}
}

func TestRunIntakeAsksForABetterCriterionOnceWhenTheFirstAnswerIsVague(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"no check"}`))
	harness.prompter.answers["success_criteria"] = []string{"I get good stories", "a file report.md with at least 1 row exists after each run"}
	person := &intakePersonPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), intakeTestRequest(), person)

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("success_criteria") != 2 {
		t.Fatalf("asked %v, want the criterion asked twice", harness.prompter.askedSlots())
	}
	if len(intent.SuccessCriteria) != 1 || intent.SuccessCriteria[0].Origin != intakemodels.CriterionOriginUser {
		t.Fatalf("criteria = %+v, want one user criterion", intent.SuccessCriteria)
	}
	if !strings.Contains(intent.SuccessCriteria[0].Text, "report.md") {
		t.Errorf("criterion = %q, want the second answer", intent.SuccessCriteria[0].Text)
	}
	for _, problem := range harness.intentService.CheckIntent(intent) {
		if strings.HasPrefix(problem.Path, "success_criteria") || strings.HasPrefix(problem.Path, "assumptions") {
			t.Errorf("problem %s: %s", problem.Path, problem.Message)
		}
	}
}

func TestRunIntakeKeepsAVagueCriterionAnswerAsTheUsersOwnWords(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"no check"}`))
	harness.prompter.answers["success_criteria"] = []string{"I get good stories", "I get good stories"}
	person := &intakePersonPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), intakeTestRequest(), person)

	if harness.prompter.askCount("success_criteria") != 2 {
		t.Fatalf("asked %v, want exactly two asks, not one per retry", harness.prompter.askedSlots())
	}
	if intent == nil || len(intent.SuccessCriteria) != 1 {
		t.Fatalf("intent = %+v, err = %v; want exactly one kept criterion", intent, err)
	}
	if criterion := intent.SuccessCriteria[0]; criterion.Origin != intakemodels.CriterionOriginUser || criterion.Text != "I get good stories" {
		t.Errorf("criterion = %+v, want the person's own words kept as a user criterion", criterion)
	}
	incomplete := intakeRequireDraftIncomplete(t, err)
	if intakeProblemWithPrefix(incomplete.Problems, "success_criteria") == "" {
		t.Errorf("problems = %v, want the vague criterion reported so the draft is not signable", incomplete.Problems)
	}
}

func TestRunIntakeRefusesATooLongCriterionAnswer(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"no check"}`))
	longAnswer := "a file report.md exists " + strings.Repeat("and has rows ", 40)
	harness.prompter.answers["success_criteria"] = []string{longAnswer, "a file report.md with at least 1 row exists"}
	person := &intakePersonPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), intakeTestRequest(), person)

	requireNoError(t, err, "RunIntake")
	if len(intent.SuccessCriteria) != 1 || len([]rune(intent.SuccessCriteria[0].Text)) > 300 {
		t.Errorf("criteria = %+v, want the short second answer", intent.SuccessCriteria)
	}
}

func TestRunIntakeDoesNotAskTheGoalScheduleQuestionAgainForAReWordedGoalWithTheSameSchedule(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["schedule"] = []string{"every hour"}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.prompter.answers["inputs"] = []string{"Hacker News, read the top 5 stories"}
	harness.prompter.answers["contradiction.goal_schedule"] = []string{"answer"}
	_, firstError := harness.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal})
	requireNoError(t, firstError, "first RunIntake")
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{})
	harness.policy.prompter = harness.prompter
	rewordedGoal := "Every Monday at 9am, collect the five best Hacker News stories into a markdown file"
	request := requests.IntakeRequest{Goal: rewordedGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "outputs", Answer: "a markdown file news.md"}}}

	intent, err := harness.service.RunIntake(t.Context(), request, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})

	requireNoError(t, err, "second RunIntake")
	if harness.prompter.askCount("contradiction.goal_schedule") != 0 {
		t.Fatalf("asked %v, want the decided question not asked for a reworded goal", harness.prompter.askedSlots())
	}
	if intent.Trigger.Every != "every 1 hours" {
		t.Errorf("trigger.every = %q, want the picked answer kept", intent.Trigger.Every)
	}
}

func TestRunIntakeAsksTheGoalScheduleQuestionAgainWhenTheGoalsScheduleChanged(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["schedule"] = []string{"every hour"}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.prompter.answers["inputs"] = []string{"Hacker News, read the top 5 stories"}
	harness.prompter.answers["contradiction.goal_schedule"] = []string{"answer"}
	_, firstError := harness.runIntake(requests.IntakeRequest{Goal: hackerNewsWeeklyGoal})
	requireNoError(t, firstError, "first RunIntake")
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{"contradiction.goal_schedule": {"goal"}})
	harness.policy.prompter = harness.prompter
	otherGoal := "Every Friday at 5pm, collect the five best Hacker News stories into a markdown file"

	intent, err := harness.service.RunIntake(t.Context(), requests.IntakeRequest{Goal: otherGoal}, &intakePersonPrompter{intakeScriptedPrompter: harness.prompter})

	requireNoError(t, err, "second RunIntake")
	if harness.prompter.askCount("contradiction.goal_schedule") != 1 {
		t.Fatalf("asked %v, want the question asked for the new goal schedule", harness.prompter.askedSlots())
	}
	if intent.Trigger.Every != "0 17 * * 5" {
		t.Errorf("trigger.every = %q, want the new goal's schedule", intent.Trigger.Every)
	}
}

func TestFollowUpDefaultOptionsPutTheGoalsScheduleFirstEvenWhenItIsADefault(t *testing.T) {
	testCases := []struct {
		goal      string
		wantFirst string
		wantCount int
	}{
		{goal: "Every hour, check the news", wantFirst: "every 1 hours", wantCount: 3},
		{goal: "Weekdays at 8am, check the news", wantFirst: "weekday 08:00", wantCount: 3},
		{goal: "Every Monday at 9am, check the news", wantFirst: "0 9 * * 1", wantCount: 4},
	}
	for _, testCase := range testCases {
		t.Run(testCase.goal, func(t *testing.T) {
			options := intake.FollowUpOptions("schedule", nil, testCase.goal)

			if len(options) != testCase.wantCount || options[0] != testCase.wantFirst {
				t.Errorf("options = %v, want %d options starting with %q and no duplicate", options, testCase.wantCount, testCase.wantFirst)
			}
		})
	}
}

func TestGoalScheduleOptionsShowTheGoalsOwnPhraseAndKeepTheCronAsValue(t *testing.T) {
	intent := &intakemodels.IntentContract{Goal: hackerNewsWeeklyGoal, Trigger: intakemodels.IntentTrigger{Type: "schedule", Every: "every 1 hours"}}

	question := intake.GuardScheduleAgainstGoal(intent)

	if question == nil || question.Options[0].Value != "goal" || question.Options[0].Label != "Every Monday at 9am" {
		t.Fatalf("question = %+v, want the goal option labelled with the goal's own phrase", question)
	}
	if !strings.Contains(question.Options[0].Description, "0 9 * * 1") {
		t.Errorf("description = %q, want the cron it runs as", question.Options[0].Description)
	}
}

func TestScheduleFollowUpShowsTheGoalsPhraseAndStoresTheCronOnEnter(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["schedule"] = []string{"sometimes"}
	harness.prompter.answers["outputs"] = []string{"a markdown file hn.md"}
	harness.prompter.answers["inputs"] = []string{"Hacker News, read the top 5 stories"}
	person := &followUpDefaultPrompter{intakeScriptedPrompter: harness.prompter}

	intent, err := harness.service.RunIntake(t.Context(), requests.IntakeRequest{Goal: hackerNewsWeeklyGoal}, person)

	requireNoError(t, err, "RunIntake")
	followUp := harness.prompter.askedQuestion(t, "schedule")
	if followUp.Options[0].Value != "0 9 * * 1" || followUp.Options[0].Label != "Every Monday at 9am" || followUp.Default != "0 9 * * 1" {
		t.Fatalf("follow-up = %+v, want the goal's phrase as label, cron as value and default", followUp)
	}
	if schedule := intakeFindAssumption(t, intent, "schedule"); schedule.Value != "0 9 * * 1" || schedule.Unresolved {
		t.Errorf("schedule = %+v, want the cron stored when Enter applies the shown option", schedule)
	}
}
