package intake_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The session where a file named report.md pulled in the report recipe and its six extra questions.
const hackerNewsReportFileGoal = "Every Monday at 9am, fetch the top 5 Hacker News stories from the front page and save them to the file /data/report.md in markdown, with no comparison to previous periods"

func TestMatchRecipeIgnoresAFileNameOrPathInTheGoal(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	testCases := []struct {
		goal       string
		expectedID string
	}{
		{goal: hackerNewsReportFileGoal, expectedID: ""},
		{goal: "Fetch the top stories and save them to report.md.", expectedID: ""},
		{goal: "Fetch the top 5 Hacker News stories and save them to out/report.md", expectedID: ""},
		{goal: `Fetch the top stories and write "C:\reports\daily.txt"`, expectedID: ""},
		{goal: "Send me a weekly report of new signups every Monday and save it to /data/report.md", expectedID: "reporting/weekly-report"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.goal, func(t *testing.T) {
			matched, err := recipeService.MatchRecipe(testCase.goal)

			requireNoError(t, err, "MatchRecipe")
			matchedID := ""
			if matched != nil {
				matchedID = matched.ID
			}
			if matchedID != testCase.expectedID {
				t.Errorf("matched %q, want %q", matchedID, testCase.expectedID)
			}
		})
	}
}

func TestWithoutFilePathsKeepsOrdinaryWordsAndSentenceEnds(t *testing.T) {
	got := intake.WithoutFilePaths("Save the report to /data/report.md, then email summary.txt to me. Done.")

	if got != "Save the report to then email to me. Done." {
		t.Errorf("WithoutFilePaths = %q", got)
	}
}

// The interviewer read data_sources and report_metrics from the person's earlier answers; Forge used to drop
// both because the evidence was not a quote of the goal, and asked the person again.
func TestPrefillMayQuoteAnEarlierAnswerOfThePerson(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(
		intakemodels.RecipeSlot{ID: "report_metrics", Question: "Which figures must be in the report?", Leverage: 84, Required: true},
		intakemodels.RecipeSlot{ID: "report_audience", Question: "Who reads the report?", Leverage: 76, Required: true},
	)
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[
		{"slot":"report_metrics","value":"Title, link and points of each story","evidence":"outputs: \"with the top 5 stories, their links and points\""},
		{"slot":"report_audience","value":"My whole company","evidence":"\"read by my whole company\"; \"send nothing\""}],"questions":[]}`))
	harness.prompter.answers["report_audience"] = []string{"just me"}
	request := intakeTestRequest()
	request.ChangeAnswers = []requests.IntakeAnswerChange{{Slot: "outputs", Answer: "a markdown file at /data/report.md with the top 5 stories, their links and points"}}

	_, err := harness.runIntake(request)

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("report_metrics") != 0 {
		t.Errorf("report_metrics was asked, want it filled from the outputs answer")
	}
	saved := harness.savedIntent(t)
	if metrics := intakeFindAssumption(t, saved, "report_metrics"); metrics.Value != "Title, link and points of each story" {
		t.Errorf("report_metrics = %+v, want the prefill", metrics)
	}
	if harness.prompter.askCount("report_audience") != 1 {
		t.Errorf("report_audience asked %d times, want once: its evidence is in no answer of the person", harness.prompter.askCount("report_audience"))
	}
}

func TestEvidenceQuotesDropLabelsAndQuoteMarks(t *testing.T) {
	quotes := intake.EvidenceQuotes(`fetch the TOP 5 stories; inputs: "the Hacker News front page";  `)

	if strings.Join(quotes, "|") != "fetch the top 5 stories|the hacker news front page" {
		t.Errorf("quotes = %q", quotes)
	}
}

func TestFreeTextSlotQuestionListsTheInterviewersLikelyAnswers(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "report_audience", Question: "Who reads the report?", Leverage: 76, Required: true})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"report_audience","text":"Who will read this file? For example: just me.","recommended":"Just me - the goal saves it locally","options":["Just me","My team","Just me"]}]}`))
	harness.prompter.answers["report_audience"] = []string{"my manager"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	asked := harness.prompter.askedQuestion(t, "report_audience")
	if asked.Kind != sharedmodels.QuestionKindSingleChoice || !asked.AllowOther {
		t.Fatalf("question = %+v, want a pick-one question that also takes a typed answer", asked)
	}
	if optionValues(asked) != "Just me|My team" || asked.Recommended != "Just me" {
		t.Errorf("options = %q, recommended = %q; want the distinct options and the one the recommendation names", optionValues(asked), asked.Recommended)
	}
	if asked.Text != "Who will read this file?" {
		t.Errorf("text = %q, want the example sentence dropped once choices are listed", asked.Text)
	}
	if audience := intakeFindAssumption(t, harness.savedIntent(t), "report_audience"); audience.Value != "my manager" {
		t.Errorf("report_audience = %+v, want the typed answer kept", audience)
	}
}

func TestSlotQuestionStaysFreeTextWhenFewerThanTwoChoicesAreUsable(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "report_audience", Question: "Who reads the report?", Leverage: 76, Required: true})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"report_audience","text":"Who will read this file?","options":["Just me","my password is hunter2"]}]}`))
	harness.prompter.answers["report_audience"] = []string{"just me"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if asked := harness.prompter.askedQuestion(t, "report_audience"); asked.Kind != sharedmodels.QuestionKindFreeText || len(asked.Options) != 0 {
		t.Errorf("question = %+v, want free text: an option asking for a credential is never offered", asked)
	}
}

// compare_with was assumed "previous period" although the goal said "with no comparison to previous periods".
func TestUnaskedOptionalSlotTakesTheInterviewersRecommendationNotTheFixedDefault(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "compare_with", Question: "What should each figure be compared with?",
		Options: []string{"previous period", "no comparison"}, Default: "previous period", Leverage: 55})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"compare_with","text":"Compare with anything?","recommended":"No comparison - the goal asks for this week only"}]}`))

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("compare_with") != 0 {
		t.Fatalf("compare_with was asked; this test needs it left for the assumptions")
	}
	compare := intakeFindAssumption(t, harness.savedIntent(t), "compare_with")
	if compare.Value != "no comparison" || !compare.Assumed {
		t.Errorf("compare_with = %+v, want the recommended option, shown as an assumption", compare)
	}
}

func TestRecipeSlotThatRepeatsInputsIsFilledFromTheInputsAnswer(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(
		intakemodels.RecipeSlot{ID: "data_sources", Question: "Which sources hold the figures?", Leverage: 86, Required: true},
		intakemodels.RecipeSlot{ID: "delivery_channel", Question: "Where should the report be delivered?",
			Options: []string{"email", "chat message", "other"}, Leverage: 70, Required: true},
	)
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("data_sources") != 0 || harness.prompter.askCount("delivery_channel") != 0 {
		t.Errorf("asked %v, want data_sources and delivery_channel filled from inputs and outputs", harness.prompter.askedSlots())
	}
	saved := harness.savedIntent(t)
	if sources := intakeFindAssumption(t, saved, "data_sources"); sources.Value != "Gmail job alerts" {
		t.Errorf("data_sources = %+v, want the inputs answer", sources)
	}
	if channel := intakeFindAssumption(t, saved, "delivery_channel"); channel.Value != "x.com/me" {
		t.Errorf("delivery_channel = %+v, want the outputs answer (the other option takes any value)", channel)
	}
}

func TestSlotOptionOtherBecomesATypedAnswerBox(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "report_format", Question: "Which format?",
		Options: []string{"markdown", "other"}, Leverage: 70, Required: true})
	harness.prompter.answers["report_format"] = []string{"a PDF"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	asked := harness.prompter.askedQuestion(t, "report_format")
	if !asked.AllowOther || optionValues(asked) != "markdown" {
		t.Errorf("question = %+v, want markdown listed and other turned into the typed-answer box", asked)
	}
	if format := intakeFindAssumption(t, harness.savedIntent(t), "report_format"); format.Value != "a PDF" {
		t.Errorf("report_format = %+v, want the typed answer", format)
	}
}

// requireIntakeDraft accepts a saved draft, complete or not; any other error fails the test.
func requireIntakeDraft(t *testing.T, err error) {
	t.Helper()
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected a draft, got %v", err)
	}
}

// optionValues joins the option values of a question with "|".
func optionValues(question sharedmodels.Question) string {
	values := []string{}
	for _, option := range question.Options {
		values = append(values, option.Value)
	}
	return strings.Join(values, "|")
}

func TestMatchingChoiceNamesAChoiceOnlyWhenAReasonFollowsIt(t *testing.T) {
	choices := []string{"previous period", "no comparison"}
	testCases := []struct {
		recommendation string
		want           string
	}{
		{recommendation: "No comparison", want: "no comparison"},
		{recommendation: "No comparison - the goal asks for this week only", want: "no comparison"},
		{recommendation: "previous period (week before)", want: "previous period"},
		{recommendation: "previous period is not needed", want: ""},
		{recommendation: "no comparisons at all", want: ""},
		{recommendation: "", want: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.recommendation, func(t *testing.T) {
			if got := intake.MatchingChoice(testCase.recommendation, choices); got != testCase.want {
				t.Errorf("MatchingChoice(%q) = %q, want %q", testCase.recommendation, got, testCase.want)
			}
		})
	}
}

func TestWithoutExampleSentenceKeepsTheSentencesAroundTheExample(t *testing.T) {
	testCases := []struct {
		text string
		want string
	}{
		{text: "What should it read? For example: a sheet, a feed or Gmail replies. Type none if nothing.", want: "What should it read? Type none if nothing."},
		{text: "How often should it run? For example: every hour, daily 09:30, or weekdays at 08:00.", want: "How often should it run?"},
		{text: "Who reads the report?", want: "Who reads the report?"},
	}
	for _, testCase := range testCases {
		if got := intake.WithoutExampleSentence(testCase.text); got != testCase.want {
			t.Errorf("WithoutExampleSentence(%q) = %q, want %q", testCase.text, got, testCase.want)
		}
	}
}

func TestMatchRecipeStillReadsWebAddressesAndDomains(t *testing.T) {
	testCases := []struct {
		text string
		want string
	}{
		{text: "Post my content calendar to x.com", want: "Post my content calendar to x.com"},
		{text: "watch https://docs.google.com/spreadsheets/d/1 for rows", want: "watch https://docs.google.com/spreadsheets/d/1 for rows"},
		{text: "copy ./out/notes.txt and ~/data.csv", want: "copy and"},
	}
	for _, testCase := range testCases {
		if got := intake.WithoutFilePaths(testCase.text); got != testCase.want {
			t.Errorf("WithoutFilePaths(%q) = %q, want %q", testCase.text, got, testCase.want)
		}
	}
}

// A slot default (or a saved answer offered again) stays the choice under the cursor once choices are listed.
func TestChoiceQuestionKeepsTheDefaultAsTheRecommendedChoice(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "follow_up_days", Question: "After how many days?", Default: "7", Leverage: 89, Required: true})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"follow_up_days","text":"After how many days should it follow up?","options":["3","5","14"]}]}`))

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	asked := harness.prompter.askedQuestion(t, "follow_up_days")
	if optionValues(asked) != "7|3|5|14" || asked.Recommended != "7" {
		t.Errorf("options = %q, recommended = %q; want the default first and under the cursor", optionValues(asked), asked.Recommended)
	}
	if days := intakeFindAssumption(t, harness.savedIntent(t), "follow_up_days"); days.Value != "7" {
		t.Errorf("follow_up_days = %+v, want the default kept by one Enter", days)
	}
}

// A choice the slot would refuse (canary_runs must be a whole number) is never offered.
func TestChoiceThatTheIntentFieldWouldRefuseIsNotOffered(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "canary_runs", Question: "How many first runs need your approval?",
		Leverage: 89, Required: true, IntentField: "canary_runs"})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"canary_runs","text":"How many first runs should you approve?","options":["the first 5","3","4"]}]}`))
	harness.prompter.answers["canary_runs"] = []string{"3"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if asked := harness.prompter.askedQuestion(t, "canary_runs"); optionValues(asked) != "3|4" {
		t.Errorf("options = %q, want only the whole numbers", optionValues(asked))
	}
}

// A required recipe slot keeps its conservative default; the interviewer's recommendation never widens a permission.
func TestUnaskedRequiredSlotKeepsItsDefaultOverTheRecommendation(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "mail_access", Question: "What may it do in your mailbox?",
		Options: []string{"read only", "read and send"}, Default: "read only", Leverage: 1, Required: true})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"mail_access","text":"What may it do?","recommended":"read and send"}]}`))

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("mail_access") != 0 {
		t.Fatalf("mail_access was asked; this test needs it left for the defaults (asked %v)", harness.prompter.askedSlots())
	}
	if access := intakeFindAssumption(t, harness.savedIntent(t), "mail_access"); access.Value != "read only" {
		t.Errorf("mail_access = %+v, want the recipe's default", access)
	}
}

func TestPrefillWithOneInventedQuoteIsDropped(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "report_audience", Question: "Who reads the report?", Leverage: 76, Required: true})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[
		{"slot":"report_audience","value":"My whole company","evidence":"\"Post my content calendar\"; \"read by my whole company\""}],"questions":[]}`))
	harness.prompter.answers["report_audience"] = []string{"just me"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("report_audience") != 1 {
		t.Errorf("report_audience asked %d times, want it asked: one quote is not the person's words", harness.prompter.askCount("report_audience"))
	}
}

// When the round has no room for inputs, the slot that repeats it asks inputs instead of its own question.
func TestRepeatingSlotAsksItsBaseSlotFirstWhenTheRoundHadNoRoomForIt(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	slots := []intakemodels.RecipeSlot{{ID: "data_sources", Question: "Which sources hold the figures?", Leverage: 86, Required: true}}
	for index, slotID := range []string{"metric_a", "metric_b", "metric_c", "metric_d", "metric_e"} {
		slots = append(slots, intakemodels.RecipeSlot{ID: slotID, Question: "Which figure " + slotID + "?", Leverage: 85 - index, Required: true})
		harness.prompter.answers[slotID] = []string{"signups"}
	}
	harness.recipes.recipe = intakeTestRecipe(slots...)
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("data_sources") != 0 || harness.prompter.askCount("inputs") != 1 {
		t.Errorf("asked %v, want inputs asked once and data_sources filled from it", harness.prompter.askedSlots())
	}
	if sources := intakeFindAssumption(t, harness.savedIntent(t), "data_sources"); sources.Value != "Gmail job alerts" {
		t.Errorf("data_sources = %+v, want the inputs answer", sources)
	}
}

func TestCriterionChoicesAreOfferedOnlyForAStoredResult(t *testing.T) {
	testCases := []struct {
		name        string
		outputs     string
		wantChoices bool
	}{
		{name: "a file", outputs: "a markdown file at /data/report.md", wantChoices: true},
		{name: "a recipient", outputs: "me", wantChoices: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"no check"}`))
			harness.prompter.answers["success_criteria"] = []string{"a file exists after each run"}
			request := intakeTestRequest()
			request.ChangeAnswers = []requests.IntakeAnswerChange{{Slot: "outputs", Answer: testCase.outputs}}
			person := &intakePersonPrompter{intakeScriptedPrompter: harness.prompter}

			_, err := harness.service.RunIntake(t.Context(), request, person)

			requireIntakeDraft(t, err)
			asked := harness.prompter.askedQuestion(t, "success_criteria")
			if hasChoices := len(asked.Options) > 0; hasChoices != testCase.wantChoices {
				t.Errorf("question = %+v, want choices %v", asked, testCase.wantChoices)
			}
			if testCase.wantChoices && !strings.HasPrefix(asked.Options[0].Value, "After each run, this result exists: ") {
				t.Errorf("first choice = %q", asked.Options[0].Value)
			}
		})
	}
}

func TestMatchingChoicePrefersAnExactChoiceOverAShorterOne(t *testing.T) {
	testCases := []struct {
		recommendation string
		choices        []string
		want           string
	}{
		{recommendation: "Hacker News, top stories", choices: []string{"Hacker News", "Hacker News, top stories"}, want: "Hacker News, top stories"},
		{recommendation: "3.5", choices: []string{"3", "3.5"}, want: "3.5"},
	}
	for _, testCase := range testCases {
		if got := intake.MatchingChoice(testCase.recommendation, testCase.choices); got != testCase.want {
			t.Errorf("MatchingChoice(%q) = %q, want %q", testCase.recommendation, got, testCase.want)
		}
	}
}

// Changing an assumption never offers or recommends the value the person wants to change.
func TestChangingAnAssumptionNeverOffersTheOldValue(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "post_target", Question: "Where should it post?", Leverage: 89, Required: true})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[
		{"slot":"post_target","value":"X","evidence":"Post my content calendar to X"}],"questions":[
		{"slot":"post_target","text":"Where should it post?","recommended":"X","options":["X","LinkedIn","Mastodon"]}]}`))
	harness.prompter.answers["assumption_screen"] = []string{"change post_target"}
	harness.prompter.answers["post_target"] = []string{"LinkedIn"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	asked := harness.prompter.askedQuestion(t, "post_target")
	if optionValues(asked) != "LinkedIn|Mastodon" || asked.Recommended != "" {
		t.Errorf("options = %q, recommended = %q; want the old value X neither offered nor recommended", optionValues(asked), asked.Recommended)
	}
	if target := intakeFindAssumption(t, harness.savedIntent(t), "post_target"); target.Value != "LinkedIn" || target.Assumed {
		t.Errorf("post_target = %+v, want the person's new value", target)
	}
}

// A default that cannot be a choice keeps the question free text, so Enter does the same in every screen.
func TestQuestionWhoseDefaultCannotBeAChoiceStaysFreeText(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "canary_runs", Question: "How many first runs need your approval?",
		Default: "the first few", Leverage: 89, Required: true, IntentField: "canary_runs"})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"canary_runs","text":"How many first runs?","options":["3","4"]}]}`))
	harness.prompter.answers["canary_runs"] = []string{"3"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if asked := harness.prompter.askedQuestion(t, "canary_runs"); asked.Kind != sharedmodels.QuestionKindFreeText {
		t.Errorf("question = %+v, want free text with its own default", asked)
	}
}

// An --answers run is answered by its file alone: the interviewer's recommendation never fills a slot.
func TestAnswersFileRunKeepsTheDefaultOfAnOptionalSlot(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "compare_with", Question: "Compare with?",
		Options: []string{"previous period", "no comparison"}, Default: "previous period", Leverage: 55})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"compare_with","text":"Compare with anything?","recommended":"no comparison"}]}`))

	_, err := harness.runIntake(requests.IntakeRequest{Goal: intakeTestGoal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath})

	requireIntakeDraft(t, err)
	if compare := intakeFindAssumption(t, harness.savedIntent(t), "compare_with"); compare.Value != "previous period" {
		t.Errorf("compare_with = %+v, want the slot default in an --answers run", compare)
	}
}

// The assumption screen offers to change the interview's own slots before Forge's fixed assumptions, and never
// offers a change for an assumption that is no slot.
func TestAssumptionScreenListsInterviewSlotsFirstAndOnlySlots(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{ID: "compare_with", Question: "Compare with?",
		Options: []string{"previous period", "no comparison"}, Default: "previous period", Leverage: 55})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[
		{"slot":"compare_with","text":"Compare with anything?","recommended":"no comparison"}]}`))

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	screen := harness.prompter.askedQuestion(t, "assumption_screen")
	values := optionValues(screen)
	compareAt, zoneAt := strings.Index(values, "change compare_with"), strings.Index(values, "change owner_timezone")
	if compareAt < 0 || zoneAt < 0 || compareAt > zoneAt {
		t.Errorf("options = %q, want change compare_with listed before Forge's fixed owner_timezone", values)
	}
	if _, isAssumed := intake.FindAssumption(harness.savedIntent(t), "nothing_new"); !isAssumed {
		t.Fatalf("this test needs nothing_new among the assumptions")
	}
	if strings.Contains(values, "change nothing_new") {
		t.Errorf("options = %q, want no change choice for nothing_new, which is no slot", values)
	}
}

// A slot waiting for its base slot takes no place in the round, so the round's five questions reach one slot more.
func TestWaitingSlotTakesNoPlaceInTheRound(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(
		intakemodels.RecipeSlot{ID: "data_sources", Question: "Which sources hold the figures?", Leverage: 86, Required: true},
		intakemodels.RecipeSlot{ID: "tone", Question: "Which tone?", Options: []string{"friendly", "formal"}, Default: "friendly", Leverage: 55, Required: true},
	)
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	harness.prompter.answers["tone"] = []string{"formal"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("tone") != 1 {
		t.Errorf("asked %v, want tone asked in the round instead of the waiting data_sources", harness.prompter.askedSlots())
	}
}

// Feature 013 (live run): the default was one sentence with a comma, and the list split it into two actions that read
// "treat every send" and "payment and deletion as undoable only by a person".
func TestTheDefaultIrreversibleActionIsOneWholeSentence(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	assumption := intakeFindAssumption(t, harness.savedIntent(t), "irreversible_actions")
	actions := harness.savedIntent(t).IrreversibleActions
	if !assumption.Assumed || len(actions) != 1 || actions[0].Action != assumption.Value || !actions[0].Financial {
		t.Errorf("actions = %+v from %+v, want the whole default as one action that counts as financial", actions, assumption)
	}
}

// A file the result is saved to is a destination: the goal's "/data/report.md" is no longer refused as a recipient.
func TestAFilePathIsASpecificDestination(t *testing.T) {
	for _, value := range []string{"/data/report.md as a markdown list with title, link and points", "out/report.md", "a markdown file at /data/report.md"} {
		if !intake.IsSpecificValue("recipient", value) {
			t.Errorf("IsSpecificValue(recipient, %q) = false, want a file destination accepted", value)
		}
	}
	if intake.IsSpecificValue("recipient", "someone") {
		t.Errorf("a vague recipient must still be refused")
	}
}

// "No AI summary" in the goal used to set processing to "AI summary" (the word summary was found, the "No" ignored).
func TestNoAIInTheGoalSetsProcessingToList(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every Monday at 9am fetch the top 5 Hacker News stories and save them to /data/report.md. No AI summary."})

	requireIntakeDraft(t, err)
	if processing := intakeFindAssumption(t, harness.savedIntent(t), "processing"); processing.Value != "list" {
		t.Errorf("processing = %+v, want list", processing)
	}
	if !intake.GoalAsksForNoAI("save the list, no AI summary") || intake.GoalAsksForNoAI("summarize with AI when there is no air data") {
		t.Errorf("GoalAsksForNoAI must match whole words only")
	}
}

// A prefill whose evidence is not the person's words does not fill the slot, but it is offered first, under the cursor,
// next to Forge's own "none" for accounts, so one key confirms it.
func TestAWeaklyProvedPrefillIsOfferedAsTheFirstChoice(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[
		{"slot":"accounts","value":"Hacker News (public, no account needed)","evidence":"no packages needed"}],"questions":[]}`))
	harness.prompter.answers["accounts"] = []string{"Hacker News (public, no account needed)"}

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	asked := harness.prompter.askedQuestion(t, "accounts")
	if !strings.HasPrefix(optionValues(asked), "Hacker News (public, no account needed)|") || !strings.Contains(optionValues(asked), "none") {
		t.Errorf("options = %q, want the suggested value first and none", optionValues(asked))
	}
	if asked.Recommended != "Hacker News (public, no account needed)" {
		t.Errorf("recommended = %q, want the suggested value", asked.Recommended)
	}
}

// The trial run: the model quoted "Every Monday at 9am; UTC". "UTC" is a one-word note, not an invented phrase, so the
// schedule is still filled from the goal; an invented phrase still drops the prefill.
func TestAOneWordNoteInTheEvidenceDoesNotDropAPrefill(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[
		{"slot":"schedule","value":"Every day at 9am","evidence":"every day at 9am; UTC"}],"questions":[]}`))

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("schedule") != 0 {
		t.Errorf("schedule was asked; want it filled from the goal")
	}
}

// The trial run: "The workflow runs on the schedule 0 9 * * 1" restated the person's own schedule; its 0 and 1 are
// not invented numbers, so the criterion stays the person's and is not shown as a Forge suggestion.
func TestACriterionQuotingTheScheduleExpressionIsThePersons(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	// The test interview answers the schedule "daily 09:00"; the criterion quotes it.
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(intakeTestCriterion{
		ID: "SC1", Text: "The workflow runs on the schedule daily 09:00, once a day", Check: "simulated-clock", Evidence: "every day at 9am"})))

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("forge_criteria") != 0 {
		t.Errorf("the schedule criterion was shown as a Forge suggestion")
	}
}

// The trial run: after a network error the agent called start_project again for the same goal, and the interview
// asked again. A complete unsigned draft for that goal is now returned without a question.
func TestStartingAgainForTheSameGoalKeepsACompleteDraft(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	draft, err := harness.runIntake(intakeTestRequest())
	requireNoError(t, err, "first intake")
	askedBefore := len(harness.prompter.asked)

	again, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "second intake")
	if len(harness.prompter.asked) != askedBefore {
		t.Errorf("asked %d more questions, want none", len(harness.prompter.asked)-askedBefore)
	}
	if again.Goal != draft.Goal || len(again.SuccessCriteria) != len(draft.SuccessCriteria) {
		t.Errorf("draft = %+v, want the saved draft", again)
	}
	other := intakeTestRequest()
	other.Goal = "Post my content calendar to X every day at 10am"
	if _, err := harness.runIntake(other); err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("intake for another goal: %v", err)
	}
	if len(harness.prompter.asked) == askedBefore {
		t.Errorf("another goal must run the interview again")
	}
}

// The trial run: when the schedule is asked anyway, the schedule the goal states is the recommended choice.
func TestTheGoalsScheduleIsTheRecommendedChoice(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[]}`))
	harness.prompter.answers["schedule"] = []string{"0 9 * * 1"}

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every Monday at 9am post my content calendar to X"})

	requireIntakeDraft(t, err)
	if asked := harness.prompter.askedQuestion(t, "schedule"); asked.Recommended != "0 9 * * 1" {
		t.Errorf("recommended = %q, want the goal's schedule (options %q)", asked.Recommended, optionValues(asked))
	}
}

// The trial run: "triggers on Mondays at 09:00 UTC" quoting "Every Monday at 9am" was shown as a Forge suggestion,
// because "09" and "00" were read as numbers the person never wrote. "09" is 9, and ":00" of a whole hour is no number.
func TestAWholeHourTimeIsTheSameNumberAsThePersonsHour(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(intakeTestCriterion{
		ID: "SC1", Text: "The workflow runs every day at 09:00", Check: "simulated-clock", Evidence: "every day at 9am"})))

	_, err := harness.runIntake(intakeTestRequest())

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("forge_criteria") != 0 {
		t.Errorf("the person's own time was shown as a Forge suggestion")
	}
}

// Review F05: after the person forgets the schedule, the goal's old wording must not come back under the cursor.
func TestAForgottenScheduleIsNotRecommendedFromTheGoal(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[]}`))
	harness.prompter.answers["schedule"] = []string{"daily 10:00"}
	request := requests.IntakeRequest{Goal: "Every Monday at 9am post my content calendar to X", ForgetAnswers: []string{"schedule"}}

	_, err := harness.runIntake(request)

	requireIntakeDraft(t, err)
	if asked := harness.prompter.askedQuestion(t, "schedule"); asked.Recommended != "" {
		t.Errorf("recommended = %q after forgetting the schedule, want none", asked.Recommended)
	}
}

// Review F03: the schedule reader drops "UTC" from "9:00 UTC", so the zone must come from the person's words; on a
// machine in another zone the workflow would otherwise run at 9:00 local time. Not parallel: it sets time.Local.
func TestAScheduleWrittenInUTCRunsInUTCOnAMachineInAnotherZone(t *testing.T) {
	kolkata, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Skip("the time zone database is missing: " + err.Error())
	}
	machineZone := time.Local
	time.Local = kolkata
	t.Cleanup(func() { time.Local = machineZone })
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskPropose, intakeReply(`{"prefills":[],"questions":[]}`))
	harness.prompter.answers["schedule"] = []string{"0 9 * * 1"}

	_, err = harness.runIntake(requests.IntakeRequest{Goal: "Every Monday at 9:00 UTC post my content calendar to X"})

	requireIntakeDraft(t, err)
	if saved := harness.savedIntent(t); saved.OwnerTimezone != "UTC" {
		t.Errorf("owner time zone = %q, want UTC as the person wrote", saved.OwnerTimezone)
	}
}

// Review F04: ":00" of a whole hour is no number in the evidence either, so "09:00" proves no invented "0".
func TestAWholeHourInTheEvidenceDoesNotProveAZero(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(intakeTestCriterion{
		ID: "SC1", Text: "The workflow posts 0 duplicate items", Check: "deterministic", Evidence: "every day at 09:00"})))

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Post my content calendar to X every day at 09:00"})

	requireIntakeDraft(t, err)
	if harness.prompter.askCount("forge_criteria") != 1 {
		t.Errorf("the invented 0 was kept as the person's criterion; it must be shown as a Forge suggestion")
	}
}

// Feature 013: "no Gmail" and "don't email me" are no reason to assume a Gmail account.
func TestARefusedEmailAssumesNoGmailAccount(t *testing.T) {
	testCases := map[string]bool{
		"Every day at 9 email me the top 5 Hacker News stories":                                       true,
		"Every day at 9 save the top 5 Hacker News stories to a file, don't email me":                 false,
		"Every day at 9 save the top 5 Hacker News stories to a file. No Gmail, no Slack":             false,
		"Every day at 9 save the top 5 Hacker News stories to a file. Don't email me when it is done": false,
		"Every day at 9 save the top 5 Hacker News stories to a file. No need to email me":            false,
		"Every day at 9 save the top 5 Hacker News stories to a file. Don't use my Gmail":             false,
		"Every day at 9 save the top 5 Hacker News stories to a file. No Gmail if possible":           false,
	}
	for goal, wantGmail := range testCases {
		harness := newTestIntakeService(t, intakeTestOptions{})
		_, err := harness.runIntake(requests.IntakeRequest{Goal: goal})
		requireIntakeDraft(t, err)
		assumption, found := intake.FindAssumption(harness.savedIntent(t), "accounts")
		if hasGmail := found && assumption.Value == "Gmail"; hasGmail != wantGmail {
			t.Errorf("goal %q: accounts = %+v, want Gmail assumed = %v", goal, assumption, wantGmail)
		}
	}
}
