package intake_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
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
	if schedule := intakeFindAssumption(t, saved, "schedule"); !schedule.Assumed || schedule.Value != "every hour" {
		t.Errorf("prefilled schedule = %+v, want assumed every hour", schedule)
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
	for _, value := range []string{"daily 09:00", "every hour", "weekday 08:00", "0 9 * * 1-5"} {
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
	if len(followUp.Options) < 2 || len(followUp.Options) > 4 {
		t.Errorf("follow-up options = %d, want 2 to 4", len(followUp.Options))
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
	defaults := intake.FollowUpDefaultOptions("inputs")
	if !strings.Contains(strings.Join(defaults, " "), "not checked yet") {
		t.Errorf("default source options must mark suggested feeds as not checked yet: %v", defaults)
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
	if !strings.Contains(strings.Join(n8nWarnings, " "), "n8n was not found") {
		t.Errorf("n8n missing warning expected, got %v", n8nWarnings)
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
	if !strings.Contains(screen.Text, "looks right") || !strings.Contains(screen.Text, "change") {
		t.Errorf("assumption screen text = %q", screen.Text)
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
		if item.Slot == "failure_notify" && item.Value == "forge status" && item.Assumed {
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
	if quotesCalls[0].Prompt >= draftCalls[0].Prompt && len(draftCalls[0].Prompt) == 0 {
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
	sameIntent := *intent
	sameIntent.SuccessCriteria = append([]intakemodels.SuccessCriterion{}, intent.SuccessCriteria...)
	sameIntent.SuccessCriteria[0].Origin = ""
	sameIntent.SuccessCriteria[0].Evidence = ""
	if newHash := hashIntentForTest(t, intentService, &sameIntent); newHash != oldHash {
		t.Errorf("old intent hash changed: %s != %s", oldHash, newHash)
	}
	canonical, err := intake.CanonicalIntentJSON(intent)
	requireNoError(t, err, "canonical JSON")
	if strings.Contains(string(canonical), "origin") || strings.Contains(string(canonical), "evidence") {
		t.Errorf("empty origin/evidence must be omitted from canonical JSON: %s", canonical)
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
