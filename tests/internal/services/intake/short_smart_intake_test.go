package intake_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/mappers/intakemappers"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
)

// failingPythonFinder is a finder that reports no fitting Python for a framework.
type failingPythonFinder struct{}

func (failingPythonFinder) FindPythonFor(_ context.Context, framework string) (types.FoundPython, error) {
	return types.FoundPython{}, sharederrors.NewErrFrameworkRuntimeMissing(framework, "no fitting Python was found", "uv python install 3.12")
}

func (failingPythonFinder) CheckForcedPython(_ context.Context, _ string) error { return nil }

func noLookPath(string) (string, error) { return "", errors.New("not found") }

// T1: the slot catalog carries ask, derive and specific fields per the S03 table.
func TestEmbeddedSlotCatalogHasAskDeriveSpecificAndNewSlots(t *testing.T) {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("embedded catalog must load: %v", err)
	}
	slots := map[string]intakemodels.IntentSlotDefinition{}
	for _, slot := range catalog.Slots {
		slots[slot.ID] = slot
	}
	wantAsk := map[string]string{
		"autonomy": "always", "framework": "never", "schedule": "when_unclear", "inputs": "when_unclear",
		"hosting": "when_unclear", "install_packages": "when_unclear", "processing": "when_unclear",
		"accounts": "when_unclear", "outputs": "when_unclear", "constraints": "when_unclear",
		"irreversible_actions": "never", "owner_timezone": "never", "budget": "never", "failure_notify": "never",
	}
	for slotID, want := range wantAsk {
		slot, found := slots[slotID]
		if !found {
			t.Fatalf("slot %q missing", slotID)
		}
		if slot.Ask != want {
			t.Errorf("slot %s ask = %q, want %q", slotID, slot.Ask, want)
		}
	}
	if slots["owner_timezone"].Derive != "machine_zone" {
		t.Errorf("owner_timezone derive = %q", slots["owner_timezone"].Derive)
	}
	if slots["framework"].Derive != "from_config" {
		t.Errorf("framework derive = %q", slots["framework"].Derive)
	}
	if slots["inputs"].Specific != "source" || slots["outputs"].Specific != "recipient" || slots["schedule"].Specific != "schedule" {
		t.Errorf("specific checks = %q %q %q", slots["inputs"].Specific, slots["outputs"].Specific, slots["schedule"].Specific)
	}
}

// T1: the demo request asks at most 5 questions; source, window and autonomy are asked; time zone and
// irreversible actions are not; prefills are not confirmed again.
func TestRunIntakeGoldenDemoUsesAtMostFiveQuestionsAndNoConfirmationRound(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskPropose, intakeReply(intakeProposalJSON(
		`[{"slot":"schedule","value":"every hour","evidence":"Every hour"},`+
			`{"slot":"outputs","value":"email me","evidence":"email me"}]`, `[]`)))
	harness.prompter.answers["inputs"] = []string{"Google News search for AI agents"}
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "A digest is sent", Check: "deterministic", Evidence: "email me a digest"},
	)))

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every hour, email me a digest of news from the past year."})

	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected a saved draft, got %v", err)
	}
	if len(harness.prompter.asked) > 5 {
		t.Errorf("asked %d questions, want at most 5: %v", len(harness.prompter.asked), harness.prompter.askedSlots())
	}
	if harness.prompter.askCount("inputs") == 0 {
		t.Errorf("source was not asked: %v", harness.prompter.askedSlots())
	}
	if harness.prompter.askCount("autonomy") == 0 {
		t.Errorf("autonomy was not asked: %v", harness.prompter.askedSlots())
	}
	if harness.prompter.askCount("contradiction.window_interval") == 0 {
		t.Errorf("window contradiction was not asked: %v", harness.prompter.askedSlots())
	}
	if harness.prompter.askCount("owner_timezone") != 0 || harness.prompter.askCount("irreversible_actions") != 0 {
		t.Errorf("timezone/irreversible must not be asked: %v", harness.prompter.askedSlots())
	}
	if harness.prompter.askCount("schedule") != 0 {
		t.Errorf("a prefilled schedule must not be confirmed again: %v", harness.prompter.askedSlots())
	}
	if harness.prompter.askCount("assumption_screen") != 1 {
		t.Errorf("assumption screen asked %d times, want 1", harness.prompter.askCount("assumption_screen"))
	}
	saved := harness.savedIntent(t)
	if zone := intakeFindAssumption(t, saved, "owner_timezone"); !zone.Assumed {
		t.Errorf("owner_timezone should be assumed, got %+v", zone)
	}
	if schedule := intakeFindAssumption(t, saved, "schedule"); !schedule.Assumed || schedule.Value != "every 1 hours" {
		t.Errorf("prefilled schedule = %+v, want assumed normalized every 1 hours", schedule)
	}
}

// T1: the budget is 5, and a must-have slot still open gets a sixth question with a warning.
func TestRunIntakeAsksMustHaveSixthQuestionWithWarningAfterBudget(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	recipeSlots := []intakemodels.RecipeSlot{}
	for number := 1; number <= 6; number++ {
		recipeSlots = append(recipeSlots, intakemodels.RecipeSlot{
			ID: "hard_" + string(rune('0'+number)), Question: "Must-have " + string(rune('0'+number)) + "?",
			Leverage: number, Required: true,
		})
	}
	harness.recipes.recipe = intakeTestRecipe(recipeSlots...)
	for number := 1; number <= 6; number++ {
		harness.prompter.answers["hard_"+string(rune('0'+number))] = []string{"answer"}
	}

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Post a report to my Slack channel daily at 09:00"})
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft or incomplete, got %v", err)
	}
	if len(harness.prompter.asked) <= 5 {
		t.Fatalf("expected a sixth must-have question, got %v", harness.prompter.askedSlots())
	}
	if harness.prompter.askCount("hard_6") == 0 {
		t.Errorf("hard_6 must-have was not asked: %v", harness.prompter.askedSlots())
	}
	if !strings.Contains(harness.logOutput.String(), "question budget spent") || !strings.Contains(harness.logOutput.String(), "level=WARN") {
		t.Errorf("expected a warning about the question budget, got %q", harness.logOutput.String())
	}
}

// T2: the three specificity checks accept real answers and reject generic ones.
func TestSpecificityGuardsSourceRecipientSchedule(t *testing.T) {
	sourcePass := []string{"https://example.com/feed.xml", "RSS feed from my blog", `search for "AI agents"`, "my Gmail under the label job-alerts", "Google News search for AI"}
	sourceFail := []string{"news feed", "news feed.", "the internet", "my data", ""}
	for _, value := range sourcePass {
		if !intake.IsSpecificValue("source", value) {
			t.Errorf("source %q should pass", value)
		}
	}
	for _, value := range sourceFail {
		if intake.IsSpecificValue("source", value) {
			t.Errorf("source %q should fail", value)
		}
	}
	for _, value := range []string{"me@example.com", "#general", "slack channel alerts", "me", "my inbox"} {
		if !intake.IsSpecificValue("recipient", value) {
			t.Errorf("recipient %q should pass", value)
		}
	}
	for _, value := range []string{"someone", "people", ""} {
		if intake.IsSpecificValue("recipient", value) {
			t.Errorf("recipient %q should fail", value)
		}
	}
	for _, value := range []string{"daily 09:00", "every hour", "weekday 08:00", "weekdays at 08:00", "every day at 9am", "daily at 09:30", "0 9 * * 1-5"} {
		if !intake.IsSpecificValue("schedule", value) {
			t.Errorf("schedule %q should pass", value)
		}
	}
	for _, value := range []string{"sometimes", "when I feel like it", ""} {
		if intake.IsSpecificValue("schedule", value) {
			t.Errorf("schedule %q should fail", value)
		}
	}
}

// T2: "news feed." triggers exactly one follow-up; a second vague answer saves the slot unresolved and blocks signing.
func TestRunIntakeVagueSourceGetsOneFollowUpAndBlocksSigning(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"news feed.", "news feed."}

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am, email me news from a feed."})

	incomplete := intakeRequireDraftIncomplete(t, err)
	if problem := intakeProblemWithPrefix(incomplete.Problems, "slot inputs: unresolved source"); problem == "" {
		t.Errorf("expected unresolved source problem, got %v", incomplete.Problems)
	}
	if harness.prompter.askCount("inputs") != 2 {
		t.Fatalf("expected the question and exactly one follow-up for inputs, got %d: %v", harness.prompter.askCount("inputs"), harness.prompter.askedSlots())
	}
	var followUp sharedmodels.Question
	for _, question := range harness.prompter.asked {
		if question.Slot == "inputs" {
			followUp = question
		}
	}
	// Without valid model options the follow-up offers no canned choices: it is free text with examples and no default.
	if len(followUp.Options) != 0 || followUp.Kind != sharedmodels.QuestionKindFreeText || followUp.Default != "" {
		t.Errorf("follow-up = %+v, want free text without options or default", followUp)
	}
	if !strings.Contains(followUp.Text, "For example:") {
		t.Errorf("follow-up text = %q, want examples in the text", followUp.Text)
	}
	saved := harness.savedIntent(t)
	inputs := intakeFindAssumption(t, saved, "inputs")
	if !inputs.Unresolved {
		t.Errorf("expected unresolved inputs assumption, got %+v", inputs)
	}
	_, signErr := harness.signIntent()
	if !errors.As(signErr, new(*intakeerrors.ErrIntentNotSignable)) {
		t.Fatalf("expected SignIntent refused, got %v", signErr)
	}
}

// T2: follow-up options are Go-checked: count 2-4, length 1-120, URL form, and feed addresses known or marked.
func TestValidateFollowUpOptionsChecksCountLengthURLAndFeedList(t *testing.T) {
	if _, ok := intake.ValidateFollowUpOptions("inputs", []string{"only one"}); ok {
		t.Errorf("one option must fail")
	}
	if _, ok := intake.ValidateFollowUpOptions("inputs", []string{"a", "b", "c", "d", "e"}); ok {
		t.Errorf("five options must fail")
	}
	if _, ok := intake.ValidateFollowUpOptions("inputs", []string{"short", strings.Repeat("x", 121)}); ok {
		t.Errorf("121-rune option must fail")
	}
	if _, ok := intake.ValidateFollowUpOptions("inputs", []string{"http://", "valid"}); ok {
		t.Errorf("a bad URL must fail")
	}
	if _, ok := intake.ValidateFollowUpOptions("inputs", []string{"https://invented.example/feed.xml", "a feed"}); ok {
		t.Errorf("an invented feed address must fail without a not checked yet note")
	}
	if _, ok := intake.ValidateFollowUpOptions("inputs", []string{"https://invented.example/feed.xml (not checked yet)", "a feed"}); !ok {
		t.Errorf("a feed marked not checked yet must pass")
	}
	known := []string{`https://news.google.com/rss/search?q=%22AI+agents%22`, "a feed I type"}
	if _, ok := intake.ValidateFollowUpOptions("inputs", known); !ok {
		t.Errorf("a feed address from the block/recipe list must pass")
	}
	for _, testCase := range []struct {
		slot  string
		check string
	}{
		{slot: "inputs", check: "source"},
		{slot: "outputs", check: "recipient"},
		{slot: "schedule", check: "schedule"},
	} {
		for _, example := range intake.FollowUpExamples(testCase.slot) {
			if !intake.IsSpecificValue(testCase.check, example) {
				t.Errorf("%s follow-up example %q must be a concrete specific value", testCase.slot, example)
			}
		}
	}
	for _, testCase := range []struct{ slot, check string }{{"outputs", "recipient"}, {"schedule", "schedule"}} {
		for _, option := range intake.FollowUpDefaultOptions(testCase.slot, "") {
			if !intake.IsSpecificValue(testCase.check, option) {
				t.Errorf("default %s option %q must be a concrete specific value", testCase.slot, option)
			}
		}
	}
	if options := intake.FollowUpDefaultOptions("inputs", ""); len(options) != 0 {
		t.Errorf("inputs follow-up default options = %v, want none", options)
	}
	for _, value := range []string{
		"Google News search for the topic", "a feed address you give me", "suggest three feeds (not checked yet)",
		"search", "google news", "query", "news updates", "the internet", "my data",
	} {
		if intake.IsSpecificValue("source", value) {
			t.Errorf("source placeholder or bare keyword %q must fail", value)
		}
	}
	for _, value := range []string{"an email address you give me", "a channel you name", "me (the account owner)"} {
		if intake.IsSpecificValue("recipient", value) {
			t.Errorf("recipient placeholder %q must fail", value)
		}
	}
}

// T3: the four pure contradiction guards return a question only on conflict.
func TestContradictionGuardsReturnPlainQuestionsOnlyOnConflict(t *testing.T) {
	windowIntent := &intakemodels.IntentContract{
		Goal:    "Send me news from the past year every hour",
		Trigger: intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "every hour"},
	}
	window := intake.GuardWindowLongerThanInterval(windowIntent)
	if window == nil || !strings.Contains(window.Text, "catch-up") || !strings.Contains(window.Text, "updates") {
		t.Errorf("window guard = %+v", window)
	}
	if intake.GuardWindowLongerThanInterval(&intakemodels.IntentContract{Goal: "Send news", Trigger: intakemodels.IntentTrigger{Type: "schedule", Every: "daily 09:00"}}) != nil {
		t.Errorf("no window conflict must return nil")
	}

	autonomyIntent := &intakemodels.IntentContract{Goal: "Post automatically with no approval", Autonomy: intakemodels.AutonomyApproveEach}
	if q := intake.GuardAutonomyAgainstWording(autonomyIntent); q == nil {
		t.Errorf("expected autonomy wording conflict")
	}
	if intake.GuardAutonomyAgainstWording(&intakemodels.IntentContract{Goal: "Post daily", Autonomy: intakemodels.AutonomyApproveEach}) != nil {
		t.Errorf("no wording conflict must return nil")
	}

	onlyMe := &intakemodels.IntentContract{
		Goal: "Send the report", Constraints: []string{"only me"},
		Assumptions: []intakemodels.Assumption{{Slot: "outputs", Value: "team@example.com"}},
	}
	if q := intake.GuardRecipientOutsideOnlyMe(onlyMe); q == nil {
		t.Errorf("expected recipient conflict")
	}
	onlyMe.Assumptions[0].Value = "me"
	if intake.GuardRecipientOutsideOnlyMe(onlyMe) != nil {
		t.Errorf("recipient me is inside only me")
	}

	sole := &intakemodels.IntentContract{Goal: "Email me a digest every day", Autonomy: intakemodels.AutonomyApproveEach}
	guardN8n := intake.GuardApprovalEveryRunForSoleRecipient(sole, "n8n")
	if guardN8n == nil || !strings.Contains(guardN8n.Text, "168 approvals per week") || !strings.Contains(guardN8n.Text, "two emails per digest") {
		t.Errorf("n8n approval guard = %+v", guardN8n)
	}
	guardOther := intake.GuardApprovalEveryRunForSoleRecipient(sole, "typescript")
	if guardOther == nil || !strings.Contains(guardOther.Text, "168 approvals per week") {
		t.Errorf("typescript approval guard = %+v", guardOther)
	}
	if !hasQuestionOption(guardN8n, "send_direct") {
		t.Errorf("n8n approval guard must offer direct send")
	}
	if hasQuestionOption(guardOther, "send_direct") {
		t.Errorf("non-n8n approval guard must not offer direct send")
	}
}

func hasQuestionOption(question *sharedmodels.Question, value string) bool {
	for _, option := range question.Options {
		if option.Value == value {
			return true
		}
	}
	return false
}

// T3: stricter choices stay unless the user changes them; n8n direct send happens only on yes.
func TestRunIntakeKeepsStricterChoiceUnlessChanged(t *testing.T) {
	t.Run("stricter stays by default", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "typescript")
		harness.prompter.answers["autonomy"] = []string{"L1"}
		harness.prompter.answers["accounts"] = []string{"Gmail"}
		harness.prompter.answers["schedule"] = []string{"daily 09:00"}
		harness.prompter.answers["outputs"] = []string{"me"}
		harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
		_, _ = harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest, automatically with no approval."})
		saved := harness.savedIntent(t)
		if saved.Autonomy != intakemodels.AutonomyApproveEach {
			t.Errorf("autonomy = %q, want stricter L1 kept", saved.Autonomy)
		}
	})
	t.Run("n8n direct only when the user says yes", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "n8n")
		harness.prompter.answers["autonomy"] = []string{"L1"}
		harness.prompter.answers["accounts"] = []string{"Gmail"}
		harness.prompter.answers["schedule"] = []string{"daily 09:00"}
		harness.prompter.answers["outputs"] = []string{"me"}
		harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
		harness.prompter.answers["hosting"] = []string{"n8n_cloud"}
		harness.prompter.answers["contradiction.approval_sole_recipient"] = []string{"send_direct"}
		_, _ = harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest."})
		saved := harness.savedIntent(t)
		if saved.Autonomy != intakemodels.AutonomyAutomatic {
			t.Errorf("autonomy = %q, want L3 after direct send yes on n8n", saved.Autonomy)
		}
	})
}

// T3: framework fit warnings cover all six frameworks using the block catalogue and runtime checks.
func TestFrameworkFitChecksCoverAllSixFrameworks(t *testing.T) {
	webhookGoal := "Run when a webhook arrives and email me the event"
	nonAIGoal := "Copy files from one folder to another every day"
	for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "agent-sdk"} {
		warnings := intake.CheckFrameworkFit(context.Background(), framework, webhookGoal, nil, noLookPath)
		if !strings.Contains(strings.Join(warnings, " "), "webhook") {
			t.Errorf("%s should warn about webhook, got %v", framework, warnings)
		}
	}
	if warnings := intake.CheckFrameworkFit(context.Background(), "n8n", webhookGoal, nil, func(string) (string, error) { return "/usr/bin/n8n", nil }); len(warnings) != 0 {
		t.Errorf("n8n supports webhook, got %v", warnings)
	}
	n8nWarnings := intake.CheckFrameworkFit(context.Background(), "n8n", "Send a report daily", failingPythonFinder{}, noLookPath)
	n8nWarningText := strings.Join(n8nWarnings, " ")
	if !strings.Contains(n8nWarningText, "n8n was not found") || !strings.Contains(n8nWarningText, "Forge builds workflow.json") || !strings.Contains(n8nWarningText, "Docker") {
		t.Errorf("n8n missing warning should say Forge builds without local n8n and checks in Docker, got %v", n8nWarnings)
	}
	if strings.Contains(n8nWarningText, "install n8n before the build") {
		t.Errorf("n8n missing warning must not tell the user to install n8n before a direct build, got %v", n8nWarnings)
	}
	for _, framework := range []string{"crewai", "agent-sdk"} {
		warnings := intake.CheckFrameworkFit(context.Background(), framework, nonAIGoal, nil, noLookPath)
		if !strings.Contains(strings.Join(warnings, " "), "no step") {
			t.Errorf("%s should warn that no step needs AI, got %v", framework, warnings)
		}
	}
	if warnings := intake.CheckFrameworkFit(context.Background(), "python", nonAIGoal, nil, noLookPath); strings.Contains(strings.Join(warnings, " "), "no step") {
		t.Errorf("python should not warn about AI need, got %v", warnings)
	}
	for _, framework := range []string{"crewai", "langgraph"} {
		warnings := intake.CheckFrameworkFit(context.Background(), framework, "Summarize news daily", failingPythonFinder{}, noLookPath)
		if !strings.Contains(strings.Join(warnings, " "), "fitting Python") {
			t.Errorf("%s should warn about missing Python, got %v", framework, warnings)
		}
	}
	alwaysOn := intake.CheckFrameworkFit(context.Background(), "typescript", "Run while my computer is off", nil, noLookPath)
	if !strings.Contains(strings.Join(alwaysOn, " "), "cannot run while this computer is off") {
		t.Errorf("always-on warning expected, got %v", alwaysOn)
	}
}

// T4: the assumption screen records assumptions with assumed true and lets the user change one by name.
func TestAssumptionScreenShowsOneQuestionAndChangesNamedAssumption(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	harness.prompter.answers["assumption_screen"] = []string{"change owner_timezone"}
	harness.prompter.answers["owner_timezone"] = []string{"Europe/Berlin"}

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts."})
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	screen := harness.prompter.askedQuestion(t, "assumption_screen")
	if !strings.HasPrefix(screen.Text, "I will assume: ") || screen.Kind != sharedmodels.QuestionKindSingleChoice || !screen.AllowOther {
		t.Errorf("assumption screen = %+v, want a pick-one list of the assumptions that also takes typed text", screen)
	}
	if !questionHasOption(screen, "looks right") || !questionHasOption(screen, "change owner_timezone") {
		t.Errorf("assumption screen options = %+v, want looks right and one change choice per assumption", screen.Options)
	}
	saved := harness.savedIntent(t)
	zone := intakeFindAssumption(t, saved, "owner_timezone")
	if zone.Value != "Europe/Berlin" || zone.Assumed {
		t.Errorf("owner_timezone = %+v, want Europe/Berlin changed by user", zone)
	}
	if saved.OwnerTimezone != "Europe/Berlin" {
		t.Errorf("intent owner_timezone = %q", saved.OwnerTimezone)
	}
	assumed := intakeFindAssumption(t, saved, "failure_notify")
	if !assumed.Assumed {
		t.Errorf("failure_notify should be recorded assumed true, got %+v", assumed)
	}
	dto := intakemappers.ToIntakeResultDTO(saved)
	foundAssumption := false
	for _, item := range dto.Assumptions {
		if item.Slot == "failure_notify" && item.Value == shared.DefaultFailureNotify && item.Assumed {
			foundAssumption = true
		}
	}
	if !foundAssumption {
		t.Errorf("final report must repeat assumptions with values: %+v", dto.Assumptions)
	}
}

// T4: criteria drafting is split into two short calls with good and bad examples in each.
func TestCriteriaDraftingSplitsIntoTwoCallsWithGoodAndBadExamples(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskListQuotes, intakeReply(`{"quotes":[{"ask":"email a daily digest","quote":"email me a digest every day"}]}`))
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "At most 1 digest is sent per day", Check: "deterministic",
			Evidence: "email me a digest every day"},
	)))
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}

	_, _ = harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts."})
	quotesCalls := harness.core.callsFor(intakeTestTaskListQuotes)
	draftCalls := harness.core.callsFor(intakeTestTaskDraft)
	if len(quotesCalls) != 1 || len(draftCalls) != 1 {
		t.Fatalf("expected one quotes call and one draft call, got %d and %d (tasks %v)", len(quotesCalls), len(draftCalls), harness.core.tasks)
	}
	if quotesCalls[0].Prompt >= draftCalls[0].Prompt && draftCalls[0].Prompt == "" {
		t.Errorf("expected two prompts")
	}
	for _, call := range []types.AgentRunRequest{quotesCalls[0], draftCalls[0]} {
		if !strings.Contains(call.Prompt, "Good example:") || !strings.Contains(call.Prompt, "Bad example:") {
			t.Errorf("prompt for %v must give one good and one bad example", call.Prompt[:min(len(call.Prompt), 80)])
		}
	}
	if string(quotesCalls[0].OutputSchemaJSON) != string(assets.CriterionQuotesSchemaJSON) {
		t.Errorf("first criteria call must use criterion_quotes schema")
	}
	if string(draftCalls[0].OutputSchemaJSON) != string(assets.CriterionRewriteSchemaJSON) {
		t.Errorf("second criteria call must use criterion_rewrite schema")
	}
}

// T5: origin and evidence; the number rule marks a number not in the evidence or schedule as forge; forge
// criteria are shown separately and dropped unless accepted.
func TestCriteriaOriginEvidenceNumberRuleAndForgeAcceptance(t *testing.T) {
	goal := "Every day at 9am email me a digest of job alerts from my Gmail."
	answers := map[string][]string{
		"autonomy": {"L1"}, "accounts": {"Gmail"}, "schedule": {"daily 09:00"},
		"outputs": {"me"}, "inputs": {"Gmail job alerts"},
	}
	criteriaJSON := intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "At most 1 digest is sent per day", Check: "deterministic", Evidence: "Every day at 9am"},
		intakeTestCriterion{ID: "SC2", Text: "At most 2 outbound actions", Check: "deterministic", Evidence: "email me a digest"},
		intakeTestCriterion{ID: "SC3", Text: "Each digest reads from Gmail", Check: "deterministic", Evidence: "from my Gmail"},
	)
	t.Run("forge dropped by default", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "typescript")
		for slot, values := range answers {
			harness.prompter.answers[slot] = values
		}
		harness.core.script(intakeTestTaskDraft, intakeReply(criteriaJSON))
		_, err := harness.runIntake(requests.IntakeRequest{Goal: goal})
		if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
			t.Fatalf("expected draft, got %v", err)
		}
		saved := harness.savedIntent(t)
		if len(saved.SuccessCriteria) != 2 {
			t.Fatalf("expected 2 user criteria, got %+v", saved.SuccessCriteria)
		}
		for _, criterion := range saved.SuccessCriteria {
			if criterion.Origin != intakemodels.CriterionOriginUser || criterion.Evidence == "" {
				t.Errorf("criterion must be user with evidence: %+v", criterion)
			}
			if strings.Contains(criterion.Text, "2 outbound") {
				t.Errorf("forge criterion must be dropped: %+v", criterion)
			}
		}
		if harness.prompter.askCount("forge_criteria") != 1 {
			t.Errorf("forge criteria must be shown separately once, got %d", harness.prompter.askCount("forge_criteria"))
		}
		asked := harness.prompter.askedQuestion(t, "forge_criteria")
		if asked.Kind != sharedmodels.QuestionKindSingleChoice || !asked.AllowOther || optionValues(asked) != "accept all|drop" || asked.Default != "drop" {
			t.Errorf("forge criteria question = %+v, want keep all / drop choices, drop as default, and typed accept <number>", asked)
		}
	})
	t.Run("user accepts forge criterion", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "typescript")
		for slot, values := range answers {
			harness.prompter.answers[slot] = values
		}
		harness.prompter.answers["forge_criteria"] = []string{"accept all"}
		harness.core.script(intakeTestTaskDraft, intakeReply(criteriaJSON))
		_, err := harness.runIntake(requests.IntakeRequest{Goal: goal})
		if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
			t.Fatalf("expected draft, got %v", err)
		}
		saved := harness.savedIntent(t)
		if len(saved.SuccessCriteria) != 3 {
			t.Fatalf("expected 3 criteria after accepting forge, got %+v", saved.SuccessCriteria)
		}
		foundForge := false
		for _, criterion := range saved.SuccessCriteria {
			if criterion.Origin == intakemodels.CriterionOriginForge && strings.Contains(criterion.Text, "2 outbound") {
				foundForge = true
			}
		}
		if !foundForge {
			t.Errorf("accepted forge criterion missing: %+v", saved.SuccessCriteria)
		}
	})
	t.Run("answers run keeps forge as notes without blocking", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "typescript")
		for slot, values := range answers {
			harness.prompter.answers[slot] = values
		}
		harness.core.script(intakeTestTaskDraft, intakeReply(criteriaJSON))
		request := requests.IntakeRequest{Goal: goal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath}
		intent, err := harness.runIntake(request)
		requireNoError(t, err, "RunIntake with answers")
		foundForge := false
		for _, criterion := range intent.SuccessCriteria {
			if criterion.Origin == intakemodels.CriterionOriginForge {
				foundForge = true
			}
		}
		if !foundForge {
			t.Errorf("answers run must keep forge criteria as notes: %+v", intent.SuccessCriteria)
		}
		if harness.prompter.askCount("forge_criteria") != 0 {
			t.Errorf("answers run must not ask to accept forge criteria")
		}
		_, signErr := harness.signIntent()
		requireNoError(t, signErr, "SignIntent with answers notes")
	})
}

// T5: numbers in evidence are accepted; a number derivable from the schedule is accepted; an invented number is forge.
func TestCriterionOriginEvidenceExactOccurrencesAndNumberRule(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "At most 1 digest is sent per day", Check: "deterministic", Evidence: "EVERY  DAY at 9am"},
		intakeTestCriterion{ID: "SC2", Text: "At most 2 outbound actions", Check: "deterministic", Evidence: "email me a digest"},
		intakeTestCriterion{ID: "SC3", Text: "The digest mentions 3 things", Check: "deterministic", Evidence: "email me a digest"},
		intakeTestCriterion{ID: "SC4", Text: "The digest mentions 1 thing", Check: "deterministic", Evidence: "email me a digest"},
	)))
	for slot, values := range map[string][]string{
		"autonomy": {"L1"}, "accounts": {"Gmail"}, "schedule": {"daily 09:00"},
		"outputs": {"me"}, "inputs": {"Gmail job alerts"},
	} {
		harness.prompter.answers[slot] = values
	}
	harness.prompter.answers["forge_criteria"] = []string{"accept all"}
	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts from my Gmail."})
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	saved := harness.savedIntent(t)
	origins := map[string]string{}
	for _, criterion := range saved.SuccessCriteria {
		origins[criterion.Text] = criterion.Origin
	}
	if origins["At most 1 digest is sent per day"] != intakemodels.CriterionOriginUser {
		t.Errorf("schedule-derived 1 should be user: %v", origins)
	}
	if origins["At most 2 outbound actions"] != intakemodels.CriterionOriginForge {
		t.Errorf("invented 2 should be forge: %v", origins)
	}
	if origins["The digest mentions 3 things"] != intakemodels.CriterionOriginForge {
		t.Errorf("invented 3 should be forge: %v", origins)
	}
	if origins["The digest mentions 1 thing"] != intakemodels.CriterionOriginForge {
		t.Errorf("1 without an explicit period must be forge, not derived from a daily fire count: %v", origins)
	}
}

// T5: old intent.yaml files without Origin/Evidence load with the same content hash.
func TestOldIntentWithoutOriginAndEvidenceLoadsWithSameHash(t *testing.T) {
	oldYAML := `schema_version: 1
goal: Post my content calendar to X every day at 9am
owner_timezone: UTC
trigger:
  type: schedule
  every: daily 09:00
autonomy: L1
success_criteria:
  - id: SC1
    text: At most 3 posts are published per day
    check: deterministic
budget:
  llm_usd_per_month: 20
failure_policy:
  notify: forge status
  on:
    - run_failed
`
	intent := loadIntentFromYAMLForTest(t, oldYAML)
	if intent.SuccessCriteria[0].Origin != "" || intent.SuccessCriteria[0].Evidence != "" {
		t.Errorf("old criteria should have empty new fields: %+v", intent.SuccessCriteria[0])
	}
	intentService := newTestIntentService(storage.NewMemoryFileStore())
	oldHash := hashIntentForTest(t, intentService, intent)
	wantCanonical := `{"autonomy":"L1","budget":{"llm_usd_per_month":20},"failure_policy":{"notify":"forge status","on":["run_failed"]},"goal":"Post my content calendar to X every day at 9am","owner_timezone":"UTC","schema_version":1,"success_criteria":[{"check":"deterministic","id":"SC1","text":"At most 3 posts are published per day"}],"trigger":{"every":"daily 09:00","type":"schedule"}}`
	wantHash := "6a729414a4e11db8d191da1570ed5ebae73e8142b9c2dc174bcd2f99e55ca92b"
	canonical, err := intake.CanonicalIntentJSON(intent)
	requireNoError(t, err, "canonical JSON")
	if string(canonical) != wantCanonical {
		t.Errorf("old intent canonical JSON changed:\n got %s\nwant %s", canonical, wantCanonical)
	}
	if oldHash != wantHash {
		t.Errorf("old intent hash changed: %s != pre-feature %s", oldHash, wantHash)
	}
}

// T5: the request naming another framework gets no extra question, and the signed target.framework is the login one;
// saved answers and config answers prevent repeats.
func TestFrameworkLoginTargetAndSavedAnswersPreventRepeats(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "crewai")
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	harness.prompter.answers["install_packages"] = []string{"yes"}
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "A digest is sent", Check: "deterministic", Evidence: "email me a digest"},
	)))
	goal := "Build it in n8n: every day at 9am email me a digest of job alerts, and write it yourself."
	_, err := harness.runIntake(requests.IntakeRequest{Goal: goal})
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	if harness.prompter.askCount("framework") != 0 {
		t.Errorf("framework was asked %d times, want 0", harness.prompter.askCount("framework"))
	}
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{})
	harness.policy.prompter = harness.prompter
	_, secondErr := harness.runIntake(requests.IntakeRequest{Goal: goal})
	requireNoError(t, secondErr, "second RunIntake")
	if len(harness.prompter.asked) != 0 {
		t.Errorf("second intake asked %v, want none: saved answers and config must prevent repeats", harness.prompter.askedSlots())
	}
	_, signErr := harness.signIntent()
	requireNoError(t, signErr, "SignIntent")
	signed := harness.savedIntent(t)
	if signed.Target == nil || signed.Target.Framework != "crewai" {
		t.Errorf("signed target = %+v, want crewai from login", signed.Target)
	}
}

// T5: the bench task model reads must_ask and must_not_ask, and the job alert digest declares them.
func TestBenchTaskMustAskFieldsLoad(t *testing.T) {
	repository := benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
	task, err := repository.FindTask("job-alert-digest")
	if err != nil {
		t.Fatalf("loading job-alert-digest: %v", err)
	}
	if !reflect.DeepEqual(task.MustAsk, []string{"inputs", "schedule", "autonomy"}) {
		t.Errorf("must_ask = %v", task.MustAsk)
	}
	if !reflect.DeepEqual(task.MustNotAsk, []string{"owner_timezone", "irreversible_actions"}) {
		t.Errorf("must_not_ask = %v", task.MustNotAsk)
	}
}

// T4/S06-082: what happens when nothing is new is shown as an assumption with default send nothing.
func TestRunIntakeAssumesSendNothingWhenNothingIsNew(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, err := harness.runIntake(intakeTestRequest())
	requireNoError(t, err, "RunIntake")
	assumption := intakeFindAssumption(t, harness.savedIntent(t), "nothing_new")
	if assumption.Value != "send nothing" || !assumption.Assumed {
		t.Errorf("nothing_new = %+v, want assumed send nothing", assumption)
	}
}

// T1: framework extras are asked only when needed: n8n hosting, or package install for the Python family.
func TestRunIntakeAsksFrameworkExtraQuestionsOnlyWhenNeeded(t *testing.T) {
	t.Run("n8n asks hosting", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "n8n")
		harness.prompter.answers["hosting"] = []string{"n8n_cloud"}
		_, err := harness.runIntake(intakeTestRequest())
		requireNoError(t, err, "RunIntake")
		if harness.prompter.askCount("hosting") != 1 {
			t.Errorf("expected hosting asked once for n8n, got %v", harness.prompter.askedSlots())
		}
		if harness.prompter.askCount("install_packages") != 0 {
			t.Errorf("n8n must not ask install_packages")
		}
		_, signErr := harness.signIntent()
		requireNoError(t, signErr, "SignIntent")
		if target := harness.savedIntent(t).Target; target == nil || target.Hosting != "n8n_cloud" {
			t.Errorf("target = %+v, want n8n_cloud", target)
		}
	})
	t.Run("python asks install_packages once", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "python")
		harness.prompter.answers["install_packages"] = []string{"yes"}
		_, err := harness.runIntake(intakeTestRequest())
		requireNoError(t, err, "RunIntake")
		if harness.prompter.askCount("install_packages") != 1 {
			t.Errorf("expected install_packages asked once for python, got %v", harness.prompter.askedSlots())
		}
		if harness.prompter.askCount("hosting") != 0 {
			t.Errorf("python must not ask hosting")
		}
		assumption := intakeFindAssumption(t, harness.savedIntent(t), "install_packages")
		if assumption.Value != "yes" || assumption.Assumed {
			t.Errorf("install_packages = %+v, want yes answered", assumption)
		}
	})
	t.Run("typescript asks neither", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "typescript")
		_, err := harness.runIntake(intakeTestRequest())
		requireNoError(t, err, "RunIntake")
		if harness.prompter.askCount("hosting") != 0 || harness.prompter.askCount("install_packages") != 0 {
			t.Errorf("typescript asks no extra question, got %v", harness.prompter.askedSlots())
		}
	})
}

// M1: every answer in an --answers file is applied before Forge derives defaults or assumes Gmail.
func TestAnswersFileValuesApplyBeforeDerivedAssumptions(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	fileAnswers := map[string][]string{
		"autonomy": {"L1"}, "accounts": {"Notion"}, "schedule": {"daily 07:00"},
		"outputs": {"a page in my Notion workspace"}, "budget": {"$25 per month"},
		"owner_timezone": {"Europe/Berlin"}, "irreversible_actions": {"create a Notion page"},
		"failure_notify": {"email me"}, "processing": {"AI summary"}, "inputs": {"my Gmail inbox"},
		"constraints": {"Use only public weather data"},
	}
	harness.prompter.answers = fileAnswers
	request := requests.IntakeRequest{
		Goal: "Email me the Berlin weather forecast every morning", AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath,
	}
	_, err := harness.runIntake(request)
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	saved := harness.savedIntent(t)
	for _, expected := range []struct{ slot, value string }{
		{"accounts", "Notion"}, {"budget", "$25 per month"}, {"owner_timezone", "Europe/Berlin"},
		{"irreversible_actions", "create a Notion page"}, {"failure_notify", "email me"},
		{"processing", "AI summary"}, {"inputs", "my Gmail inbox"},
	} {
		assumption := intakeFindAssumption(t, saved, expected.slot)
		if assumption.Value != expected.value {
			t.Errorf("%s = %q, want file answer %q", expected.slot, assumption.Value, expected.value)
		}
		if assumption.Assumed {
			t.Errorf("%s should be a user answer, not assumed: %+v", expected.slot, assumption)
		}
	}
	if saved.Budget.LLMUSDPerMonth != 25 || saved.OwnerTimezone != "Europe/Berlin" {
		t.Errorf("budget %v timezone %q not from answers file", saved.Budget.LLMUSDPerMonth, saved.OwnerTimezone)
	}
	if len(saved.IrreversibleActions) != 1 || saved.IrreversibleActions[0].Action != "create a Notion page" {
		t.Errorf("irreversible_actions = %+v, want the file value", saved.IrreversibleActions)
	}
	if !reflect.DeepEqual(saved.Constraints, []string{"Use only public weather data"}) {
		t.Errorf("constraints = %v, want the file value", saved.Constraints)
	}
}

// M1: an unknown framework in an --answers file is refused, not silently replaced by typescript.
func TestAnswersFileUnknownFrameworkIsRefused(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers["framework"] = []string{"not-a-framework"}
	request := requests.IntakeRequest{Goal: intakeTestGoal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath}

	_, err := harness.runIntake(request)

	if errorCodeOf(err) != "unknown_framework" {
		t.Fatalf("err = %v, want unknown_framework", err)
	}
	harness.requireNoIntentFile(t)
}

// M2: Forge's own assumed defaults and nothing-new/budget text are not the user's words for criterion evidence.
func TestCriterionEvidenceIgnoresForgeAssumedDefaults(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers["forge_criteria"] = []string{"accept all"}
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"X"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"x.com/me"}
	harness.prompter.answers["inputs"] = []string{"none"}
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "At most 5 actions happen", Check: "deterministic", Evidence: "5"},
		intakeTestCriterion{ID: "SC2", Text: "The digest is empty", Check: "deterministic", Evidence: "send nothing"},
		intakeTestCriterion{ID: "SC3", Text: "Failures are quiet", Check: "deterministic", Evidence: "the failure log"},
	)))
	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Post my report to X daily at 09:00"})
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	for _, criterion := range harness.savedIntent(t).SuccessCriteria {
		if criterion.Origin != intakemodels.CriterionOriginForge {
			t.Errorf("criterion quoting a Forge default must be forge, got %+v", criterion)
		}
	}
}

// M3: rewrite data carries evidence and origin; a rewrite that changes a user criterion to forge is dropped.
func TestCriteriaRewriteCarriesEvidenceAndDropsNewForgeOrigin(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "posts are engaging", Check: "deterministic", Evidence: "Post my content calendar"},
	)))
	harness.core.script(intakeTestTaskRewrite, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "Each post gets 5 likes", Check: "deterministic", Evidence: "not in the request"},
	)))
	_, err := harness.runIntake(intakeTestRequest())
	if err == nil {
		t.Fatal("expected the original vague criterion to remain untestable")
	}
	rewriteCalls := harness.core.callsFor(intakeTestTaskRewrite)
	if len(rewriteCalls) == 0 {
		t.Fatal("expected a rewrite call")
	}
	if !strings.Contains(rewriteCalls[0].Prompt, `"evidence":"Post my content calendar"`) ||
		!strings.Contains(rewriteCalls[0].Prompt, `"origin":"user"`) {
		t.Errorf("rewrite prompt must carry evidence and origin: %q", rewriteCalls[0].Prompt)
	}
	intent := harness.savedIntent(t)
	for _, criterion := range intent.SuccessCriteria {
		if strings.Contains(criterion.Text, "5 likes") {
			t.Errorf("a rewrite that became forge must be dropped, got %+v", criterion)
		}
	}
}

// M3: a rewrite that keeps the user's evidence stays user and replaces the vague criterion.
func TestCriteriaRewriteKeepingEvidenceStaysUser(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "posts are engaging", Check: "deterministic", Evidence: "Post my content calendar"},
	)))
	harness.core.script(intakeTestTaskRewrite, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "Each post matches the Post my content calendar", Check: "deterministic", Evidence: "Post my content calendar"},
	)))
	_, err := harness.runIntake(intakeTestRequest())
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	saved := harness.savedIntent(t)
	if len(saved.SuccessCriteria) != 1 || saved.SuccessCriteria[0].Origin != intakemodels.CriterionOriginUser {
		t.Errorf("rewritten criterion = %+v, want user origin", saved.SuccessCriteria)
	}
}

// m2: the assumption screen hides framework and refuses to ask or change it.
func TestAssumptionScreenHidesAndRefusesFramework(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers["assumption_screen"] = []string{"change framework"}
	harness.prompter.answers["framework"] = []string{"n8n"}

	_, err := harness.runIntake(intakeTestRequest())
	requireNoError(t, err, "RunIntake")
	screen := harness.prompter.askedQuestion(t, "assumption_screen")
	if strings.Contains(screen.Text, "framework =") {
		t.Errorf("assumption screen must not list framework: %q", screen.Text)
	}
	if harness.prompter.askCount("framework") != 0 {
		t.Errorf("change framework must not ask the framework question: %v", harness.prompter.askedSlots())
	}
	framework := intakeFindAssumption(t, harness.savedIntent(t), "framework")
	if framework.Value != "typescript" || !framework.Assumed {
		t.Errorf("framework = %+v, want the untouched assumed typescript", framework)
	}
}

// m3: number derivation from the schedule is deterministic with the injected clock and needs an explicit period.
func TestCriterionNumberDerivationIsFixedTimeAndNeedsPeriod(t *testing.T) {
	for _, clockTime := range []time.Time{
		time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 28, 23, 30, 0, 0, time.UTC),
	} {
		harness := newTestIntakeService(t, intakeTestOptions{clock: func() time.Time { return clockTime }})
		harness.prompter.answers["schedule"] = []string{"daily 09:00"}
		harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
			intakeTestCriterion{ID: "SC1", Text: "At most 1 digest is sent per day", Check: "deterministic", Evidence: "email me a digest"},
			intakeTestCriterion{ID: "SC2", Text: "The digest mentions 1 thing", Check: "deterministic", Evidence: "email me a digest"},
		)))
		harness.prompter.answers["forge_criteria"] = []string{"accept all"}
		_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every morning email me a digest"})
		if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
			t.Fatalf("expected draft, got %v", err)
		}
		origins := map[string]string{}
		for _, criterion := range harness.savedIntent(t).SuccessCriteria {
			origins[criterion.Text] = criterion.Origin
		}
		if origins["At most 1 digest is sent per day"] != intakemodels.CriterionOriginUser {
			t.Errorf("clock %v: 1 per day should derive from daily schedule, got %v", clockTime, origins)
		}
		if origins["The digest mentions 1 thing"] != intakemodels.CriterionOriginForge {
			t.Errorf("clock %v: number without explicit period must be forge, got %v", clockTime, origins)
		}
	}
}

// BLOCKER: a valid follow-up answer (typed URL or default option) is accepted and signs, not saved unresolved.
func TestSpecificityFollowUpValidAnswerIsAcceptedAndSigns(t *testing.T) {
	t.Run("typed URL", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "typescript")
		harness.prompter.answers["autonomy"] = []string{"L1"}
		harness.prompter.answers["accounts"] = []string{"Gmail"}
		harness.prompter.answers["schedule"] = []string{"daily 09:00"}
		harness.prompter.answers["outputs"] = []string{"me"}
		harness.prompter.answers["inputs"] = []string{"news feed.", "https://example.com/feed.xml"}
		_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am, email me the news from a feed."})
		requireNoError(t, err, "RunIntake")
		if harness.prompter.askCount("inputs") != 2 {
			t.Fatalf("expected question plus follow-up, got %v", harness.prompter.askedSlots())
		}
		inputs := intakeFindAssumption(t, harness.savedIntent(t), "inputs")
		if inputs.Value != "https://example.com/feed.xml" || inputs.Unresolved || inputs.Assumed {
			t.Errorf("inputs = %+v, want accepted URL", inputs)
		}
		_, signErr := harness.signIntent()
		requireNoError(t, signErr, "SignIntent")
	})
	t.Run("default option stores the option not slot default", func(t *testing.T) {
		harness := newFixedFrameworkHarness(t, "typescript")
		harness.prompter.answers["autonomy"] = []string{"L1"}
		harness.prompter.answers["accounts"] = []string{"Gmail"}
		harness.prompter.answers["schedule"] = []string{"daily 09:00"}
		harness.prompter.answers["outputs"] = []string{"me"}
		harness.prompter.answers["inputs"] = []string{"news feed."}
		modelOptions := []string{`Google News search for "AI news"`, `my Gmail inbox`}
		harness.core.script(intakeTestTaskPropose, intakeReply(followUpOptionsProposalJSON(t, "inputs", modelOptions)))
		prompter := &followUpDefaultPrompter{intakeScriptedPrompter: harness.prompter}
		_, err := harness.service.RunIntake(context.Background(),
			requests.IntakeRequest{Goal: "Every day at 9am, email me the news from a feed."}, prompter)
		requireNoError(t, err, "RunIntake")
		wantOption := modelOptions[0]
		inputs := intakeFindAssumption(t, harness.savedIntent(t), "inputs")
		if inputs.Value != wantOption || inputs.Unresolved || inputs.Assumed {
			t.Errorf("inputs = %+v, want chosen option %q as user answer", inputs, wantOption)
		}
		_, signErr := harness.signIntent()
		requireNoError(t, signErr, "SignIntent")
	})
	t.Run("outputs and schedule default options", func(t *testing.T) {
		for _, testCase := range []struct {
			slot, vague, want string
			modelOptions      []string
		}{
			{slot: "outputs", vague: "someone", want: "me", modelOptions: []string{"me", "#alerts"}},
			{slot: "schedule", vague: "sometimes", want: "daily 09:00", modelOptions: []string{"daily 09:00", "every 1 hours"}},
		} {
			t.Run(testCase.slot, func(t *testing.T) {
				harness := newFixedFrameworkHarness(t, "typescript")
				harness.core.script(intakeTestTaskPropose, intakeReply(followUpOptionsProposalJSON(t, testCase.slot, testCase.modelOptions)))
				harness.prompter.answers["autonomy"] = []string{"L1"}
				harness.prompter.answers["accounts"] = []string{"Gmail"}
				if testCase.slot == "schedule" {
					harness.prompter.answers["schedule"] = []string{testCase.vague}
					harness.prompter.answers["outputs"] = []string{"me"}
				} else {
					harness.prompter.answers["schedule"] = []string{"daily 09:00"}
					harness.prompter.answers["outputs"] = []string{testCase.vague}
				}
				harness.prompter.answers["inputs"] = []string{"none"}
				prompter := &followUpDefaultPrompter{intakeScriptedPrompter: harness.prompter}
				_, err := harness.service.RunIntake(context.Background(),
					requests.IntakeRequest{Goal: "Email me the report daily at 09:00."}, prompter)
				requireNoError(t, err, "RunIntake")
				assumption := intakeFindAssumption(t, harness.savedIntent(t), testCase.slot)
				if assumption.Value != testCase.want || assumption.Unresolved || assumption.Assumed {
					t.Errorf("%s = %+v, want chosen default option %q", testCase.slot, assumption, testCase.want)
				}
				_, signErr := harness.signIntent()
				requireNoError(t, signErr, "SignIntent")
			})
		}
	})
}

// MAJOR: "not sure", "no idea" and "whatever you think" are not specific sources.
func TestSpecificitySourceRejectsVaguePhrases(t *testing.T) {
	for _, value := range []string{"not sure", "no idea", "whatever you think", "anything", "whatever"} {
		if intake.IsSpecificValue("source", value) {
			t.Errorf("vague source %q must fail", value)
		}
	}
}

// MAJOR: after the forge acceptance screen, a user criterion rewritten into a forge origin is dropped.
func TestCriteriaRewriteBecomingForgeAfterForgeQuestionIsDropped(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "posts are engaging", Check: "deterministic", Evidence: "Post my content calendar"},
		intakeTestCriterion{ID: "SC2", Text: "At most 5 actions happen", Check: "deterministic", Evidence: "no matching words"},
	)))
	harness.core.script(intakeTestTaskRewrite, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "Each post gets at least 5 likes within 24 hours", Check: "deterministic", Evidence: "Post my content calendar"},
	)))
	harness.prompter.answers["forge_criteria"] = []string{"drop"}

	_, err := harness.runIntake(intakeTestRequest())
	if err == nil {
		t.Fatal("expected the original vague criterion to remain untestable")
	}
	if harness.prompter.askCount("forge_criteria") != 1 {
		t.Fatalf("expected the forge acceptance question once, got %d", harness.prompter.askCount("forge_criteria"))
	}
	for _, criterion := range harness.savedIntent(t).SuccessCriteria {
		if strings.Contains(criterion.Text, "5 likes") {
			t.Errorf("rewritten forge criterion must be dropped, got %+v", criterion)
		}
	}
}

// MAJOR: answering only_me on the recipient contradiction changes the recipient to me.
func TestContradictionOnlyMeResolutionUpdatesOutputs(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskPropose, intakeReply(intakeProposalJSON(
		`[{"slot":"constraints","value":"only me","evidence":"only me"}]`, `[]`)))
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"team@example.com"}
	harness.prompter.answers["inputs"] = []string{"none"}
	harness.prompter.answers["contradiction.recipient_only_me"] = []string{"only_me"}

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "Send the report daily at 09:00, only me."})
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	if harness.prompter.askCount("contradiction.recipient_only_me") != 1 {
		t.Fatalf("expected the recipient contradiction question")
	}
	saved := harness.savedIntent(t)
	if outputs := intakeFindAssumption(t, saved, "outputs"); outputs.Value != "me" || outputs.Assumed {
		t.Errorf("outputs = %+v, want chosen only_me recipient", outputs)
	}
	if len(saved.Outputs) != 1 || saved.Outputs[0].Value != "me" {
		t.Errorf("intent outputs = %+v, want me", saved.Outputs)
	}
	if len(saved.Constraints) != 1 || saved.Constraints[0] != "only me" {
		t.Errorf("constraints = %v, want only me kept", saved.Constraints)
	}
}

// followUpDefaultPrompter takes the default option on the source follow-up question.
// followUpOptionsProposalJSON is a propose_questions reply that offers follow-up options for one slot.
func followUpOptionsProposalJSON(t *testing.T, slot string, options []string) string {
	t.Helper()
	proposal := map[string]any{
		"prefills":  []any{},
		"questions": []map[string]any{{"slot": slot, "text": "Which one do you mean?", "options": options}},
	}
	encoded, err := json.Marshal(proposal)
	requireNoError(t, err, "encoding the proposal")
	return string(encoded)
}

type followUpDefaultPrompter struct {
	*intakeScriptedPrompter
}

func (prompter *followUpDefaultPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	if strings.HasSuffix(question.ID, ".followup") {
		prompter.asked = append(prompter.asked, question)
		return sharedmodels.Answer{QuestionID: question.ID, UsedDefault: true}, nil
	}
	return prompter.intakeScriptedPrompter.Ask(question)
}

// Residual minor: invalid ask-never values in an --answers file are refused with a typed error.
func TestAnswersFileInvalidAskNeverValuesAreRefused(t *testing.T) {
	for _, testCase := range []struct {
		name, slot, value, wantReason string
	}{
		{name: "bad budget", slot: "budget", value: "lots", wantReason: "budget must be a number"},
		{name: "bad timezone", slot: "owner_timezone", value: "Mars/Olympus_Mons", wantReason: "IANA time zone"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			harness.prompter.answers = map[string][]string{
				"autonomy": {"L1"}, "accounts": {"Gmail"}, "schedule": {"daily 09:00"},
				"outputs": {"me"}, "inputs": {"none"}, testCase.slot: {testCase.value},
			}
			request := requests.IntakeRequest{Goal: intakeTestGoal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath}

			_, err := harness.runIntake(request)

			var rejected *intakeerrors.ErrIntakeAnswerRejected
			if !errors.As(err, &rejected) || rejected.Slot != testCase.slot || !strings.Contains(rejected.Reason, testCase.wantReason) {
				t.Fatalf("err = %v, want ErrIntakeAnswerRejected for %s (%s)", err, testCase.slot, testCase.wantReason)
			}
			requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
			harness.requireNoIntentFile(t)
		})
	}
}

// Residual minor: schedule answers are converted from 12-hour text and stored normalized.
func TestScheduleAnswerIsNormalizedAndStored(t *testing.T) {
	for _, testCase := range []struct{ answer, want string }{
		{"every day at 9pm", "daily 21:00"},
		{"every day at 12am", "daily 00:00"},
		{"every day at 12pm", "daily 12:00"},
		{"daily at 9:30pm", "daily 21:30"},
		{"weekdays at 08:00", "weekday 08:00"},
		{"every hour", "every 1 hours"},
	} {
		t.Run(testCase.answer, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			harness.prompter.answers["schedule"] = []string{testCase.answer}
			// The goal says "every day at 9am"; the user keeps the schedule they answered.
			harness.prompter.answers["contradiction.goal_schedule"] = []string{"answer"}

			_, err := harness.runIntake(intakeTestRequest())
			requireNoError(t, err, "RunIntake")
			saved := harness.savedIntent(t)
			if saved.Trigger.Every != testCase.want {
				t.Errorf("trigger.every = %q, want normalized %q", saved.Trigger.Every, testCase.want)
			}
			assumption := intakeFindAssumption(t, saved, "schedule")
			if assumption.Value != testCase.want {
				t.Errorf("schedule assumption = %q, want normalized %q", assumption.Value, testCase.want)
			}
		})
	}
}

// Final validation: generic filler-word answers are not specific sources and still block signing.
func TestSpecificitySourceRejectsGenericFillerAnswers(t *testing.T) {
	for _, testCase := range []struct {
		value string
		want  bool
	}{
		{"news feed please", false},
		{"search the internet please", false},
		{"feed please", false},
		{"rss feed please", false},
		{"news feed thanks", false},
		{"search online please", false},
		{"please", false},
		{"my Gmail inbox", true},
		{"https://example.com/feed.xml", true},
		{`Google News search for "AI news"`, true},
		{"Google News search for AI news", true},
		{"my Gmail under the label job-alerts", true},
		{"RSS feed from my blog", true},
		{"search the internet for AI agents", true},
	} {
		if got := intake.IsSpecificValue("source", testCase.value); got != testCase.want {
			t.Errorf("source %q = %v, want %v", testCase.value, got, testCase.want)
		}
	}
	for _, probe := range []string{"news feed please", "search the internet please"} {
		t.Run(probe, func(t *testing.T) {
			harness := newFixedFrameworkHarness(t, "typescript")
			harness.prompter.answers["autonomy"] = []string{"L1"}
			harness.prompter.answers["accounts"] = []string{"Gmail"}
			harness.prompter.answers["schedule"] = []string{"daily 09:00"}
			harness.prompter.answers["outputs"] = []string{"me"}
			harness.prompter.answers["inputs"] = []string{probe, probe}
			_, err := harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am, email me the news."})
			incomplete := intakeRequireDraftIncomplete(t, err)
			if intakeProblemWithPrefix(incomplete.Problems, "slot inputs: unresolved source") == "" {
				t.Errorf("expected unresolved source problem, got %v", incomplete.Problems)
			}
			inputs := intakeFindAssumption(t, harness.savedIntent(t), "inputs")
			if !inputs.Unresolved {
				t.Errorf("inputs = %+v, want unresolved", inputs)
			}
			_, signErr := harness.signIntent()
			if !errors.As(signErr, new(*intakeerrors.ErrIntentNotSignable)) {
				t.Errorf("expected signing refused, got %v", signErr)
			}
		})
	}
}

// m1: the rewrite rule only asks for fields the rewrite schema accepts; Go keeps origin from the original.
func TestCriteriaRewritePromptKeepsOnlySchemaFieldsAndGoKeepsOrigin(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "posts are engaging", Check: "deterministic", Evidence: "Post my content calendar"},
	)))
	harness.core.script(intakeTestTaskRewrite, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "Each post is published to X", Check: "deterministic", Evidence: "Post my content calendar"},
	)))

	_, err := harness.runIntake(intakeTestRequest())
	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected draft, got %v", err)
	}
	rewriteCalls := harness.core.callsFor(intakeTestTaskRewrite)
	if len(rewriteCalls) == 0 {
		t.Fatal("expected a rewrite call")
	}
	prompt := rewriteCalls[0].Prompt
	if strings.Contains(prompt, "and its origin") {
		t.Errorf("rewrite rule must not ask the model for origin, which the schema rejects: %q", prompt)
	}
	if !strings.Contains(prompt, "Keep its id, its intent and its evidence") {
		t.Errorf("rewrite rule must ask for the schema fields only: %q", prompt)
	}
	saved := harness.savedIntent(t)
	if len(saved.SuccessCriteria) != 1 || saved.SuccessCriteria[0].Text != "Each post is published to X" ||
		saved.SuccessCriteria[0].Origin != intakemodels.CriterionOriginUser {
		t.Errorf("rewritten criterion = %+v, want the rewrite kept with Go's user origin", saved.SuccessCriteria)
	}
}

// m2: an --answers file answer that opens another slot (autonomy L2 opens canary_runs) still applies in that run.
func TestAnswersFileAppliesCanaryRunsOpenedByAutonomy(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	answers := intakeCompleteAnswers()
	answers["autonomy"] = []string{"L2"}
	answers["canary_runs"] = []string{"5"}
	harness.prompter.answers = answers
	request := requests.IntakeRequest{
		Goal: intakeTestGoal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath,
	}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake from answers")
	if harness.prompter.askCount("canary_runs") != 0 {
		t.Errorf("canary_runs was asked %d times, want 0: its file answer applies after autonomy opens the slot",
			harness.prompter.askCount("canary_runs"))
	}
	if intent.Autonomy != intakemodels.AutonomyApproveFirstRuns || intent.CanaryRuns != 5 {
		t.Errorf("autonomy = %q, canary_runs = %d; want L2 and 5 from the file", intent.Autonomy, intent.CanaryRuns)
	}
}

// m4: loose words like each, within and by do not prove a number from the schedule expression; a number in the
// expression is not the number of fires per criterion period.
func TestCriterionLooseClauseDoesNotDeriveNumberFromSchedule(t *testing.T) {
	for _, criterionText := range []string{
		"At most 2 actions each run",
		"At most 2 actions within a minute",
		"At most 2 actions by hand",
		"At most 2 actions daily",
	} {
		t.Run(criterionText, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			harness.prompter.answers["schedule"] = []string{"every 2 hours"}
			harness.prompter.answers["forge_criteria"] = []string{"accept all"}
			harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
				intakeTestCriterion{ID: "SC1", Text: criterionText, Check: "deterministic", Evidence: "send me a digest"},
			)))

			_, err := harness.runIntake(requests.IntakeRequest{Goal: "send me a digest"})
			if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
				t.Fatalf("expected draft, got %v", err)
			}
			saved := harness.savedIntent(t)
			if len(saved.SuccessCriteria) != 1 || saved.SuccessCriteria[0].Origin != intakemodels.CriterionOriginForge {
				t.Errorf("criterion = %+v, want forge: the number 2 is not proved by a loose clause", saved.SuccessCriteria)
			}
		})
	}
}

// m6: an untestable forge note in an --answers run never blocks signing.
func TestAnswersRunUntestableForgeNoteDoesNotBlockSigning(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers = intakeCompleteAnswers()
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "posts are engaging", Check: "deterministic", Evidence: "not in the request"},
	)))
	request := requests.IntakeRequest{
		Goal: intakeTestGoal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath,
	}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake from answers")
	if _, signErr := harness.signIntent(); signErr != nil {
		t.Fatalf("SignIntent after answers run = %v, want nil: forge notes never block", signErr)
	}
	foundNote := false
	for _, criterion := range intent.SuccessCriteria {
		if criterion.Origin == intakemodels.CriterionOriginForge && criterion.Text == "posts are engaging" {
			foundNote = true
		}
	}
	if !foundNote {
		t.Errorf("forge note was not kept in the answers run: %+v", intent.SuccessCriteria)
	}
}

// m6: an accepted forge criterion that stays untestable after rewriting still blocks an interactive signing.
func TestInteractiveAcceptedUntestableForgeCriterionStillBlocksSigning(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers["forge_criteria"] = []string{"accept all"}
	vagueCriterion := intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "posts are engaging", Check: "deterministic", Evidence: "not in the request"},
	)
	harness.core.script(intakeTestTaskDraft, intakeReply(vagueCriterion))
	harness.core.script(intakeTestTaskRewrite, intakeReply(vagueCriterion))

	_, err := harness.runIntake(intakeTestRequest())
	incomplete := intakeRequireDraftIncomplete(t, err)
	if intakeProblemWithPrefix(incomplete.Problems, "success_criteria SC1:") == "" {
		t.Errorf("expected untestable criterion problem, got %v", incomplete.Problems)
	}
	_, signErr := harness.signIntent()
	if !errors.As(signErr, new(*intakeerrors.ErrIntentNotSignable)) {
		t.Errorf("expected signing refused for accepted forge criterion, got %v", signErr)
	}
}

// questionHasOption reports whether one of the question's options has the value.
func questionHasOption(question sharedmodels.Question, value string) bool {
	for _, option := range question.Options {
		if option.Value == value {
			return true
		}
	}
	return false
}
