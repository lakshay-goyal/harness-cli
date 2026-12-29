package intake_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

func configProjectOf(t *testing.T, harness *intakeTestHarness) sharedmodels.ProjectConfig {
	t.Helper()
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(harness.fileBytes(t, "config.json"), &config); err != nil {
		t.Fatalf("config.json is not JSON: %v", err)
	}
	return config
}

func TestRunIntakeUsesTheFrameworkFromConfigAndNeverAsksIt(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": "python", "model": "deepseek/deepseek-v4.1-flash"}), "saving login preferences")

	intent, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("framework") != 0 {
		t.Fatalf("framework was asked %d times, want 0: it was chosen at login and saved in config.json", harness.prompter.askCount("framework"))
	}
	if framework, frameworkErr := intake.FrameworkOf(intent); frameworkErr != nil || framework != "python" {
		t.Fatalf("framework = %q, err = %v; want python", framework, frameworkErr)
	}
	config := configProjectOf(t, harness)
	if config.Framework != "python" || config.Model != sharedmodels.DefaultAgentModel {
		t.Errorf("config = %+v, want the saved framework and model", config)
	}
}

func TestRunIntakeAppliesSavedConfigAnswersBeforeAskingAndStillMirrorsAnswers(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": "python"}), "saving framework")
	requireNoError(t, harness.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "schedule", Question: "How often?", Values: []string{"every hour"}}), "saving schedule")
	requireNoError(t, harness.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "autonomy", Question: "How much can it do?", Values: []string{"L0"}}), "saving autonomy")
	requireNoError(t, harness.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "budget", Question: "Budget?", Values: []string{"15"}}), "saving budget")
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["budget"] = []string{"20"}

	intent, err := harness.runIntake(requests.IntakeRequest{Goal: "draft a different report every hour"})

	requireNoError(t, err, "RunIntake")
	for _, slotID := range []string{"framework", "schedule", "autonomy", "budget"} {
		if harness.prompter.askCount(slotID) != 0 {
			t.Errorf("slot %q was asked %d times, want 0: its value is in config.json", slotID, harness.prompter.askCount(slotID))
		}
	}
	if intent.Trigger.Every != "every 1 hours" || intent.Autonomy != intakemodels.AutonomyDraftOnly || intent.Budget.LLMUSDPerMonth != 15 {
		t.Fatalf("intent = trigger %+v autonomy %q budget %v; want the config values", intent.Trigger, intent.Autonomy, intent.Budget.LLMUSDPerMonth)
	}
	config := configProjectOf(t, harness)
	questions := []string{}
	for _, answer := range config.Answers {
		questions = append(questions, answer.Slot)
	}
	if !strings.Contains(strings.Join(questions, ","), "outputs") || !strings.Contains(strings.Join(questions, ","), "accounts") {
		t.Errorf("config answers = %v, want the new interview answers mirrored", questions)
	}
}

func TestRunIntakeForgetAnswersStillAsksEvenWhenConfigHasTheAnswer(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "schedule", Question: "How often?", Values: []string{"every hour"}}), "saving schedule")
	request := intakeTestRequest()
	request.ForgetAnswers = []string{"schedule"}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("schedule") != 1 {
		t.Fatalf("schedule asked %d times, want once after forget_answers", harness.prompter.askCount("schedule"))
	}
	if intent.Trigger.Every != "daily 09:00" {
		t.Fatalf("trigger = %+v, want the new answer", intent.Trigger)
	}
}

func TestRunIntakeFromAnAnswersFileTakesOnlyTheFrameworkFromTheConfig(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": "python"}), "saving framework")
	request := intakeTestRequest()
	request.AnswersFlagGiven = true
	request.AnswersPath = intakeTestAnswersPath
	answers := intakeCompleteAnswers()
	answers["framework"] = []string{"typescript"}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake")
	framework, frameworkErr := intake.FrameworkOf(intent)
	if frameworkErr != nil || framework != "python" || harness.prompter.askCount("framework") != 0 {
		t.Fatalf("framework = %q, err = %v, asked %d; want python from the login, never asked", framework, frameworkErr, harness.prompter.askCount("framework"))
	}
	if intent.Trigger.Every != "daily 09:00" {
		t.Errorf("trigger = %+v, want daily 09:00 from the answers file", intent.Trigger)
	}
	if harness.prompter.askCount("schedule") != 0 {
		t.Errorf("schedule asked %d times, want 0: the answers file applies before interview", harness.prompter.askCount("schedule"))
	}
	wantNotice := "Framework: python (from your login). A framework in the answers file is not used."
	if !hasNotice(harness.sink.Events, wantNotice) {
		t.Errorf("events = %+v, want the notice %q", harness.sink.Events, wantNotice)
	}
}

// hasNotice reports whether Forge itself sent the line to the user.
func hasNotice(events []types.Event, line string) bool {
	for _, event := range events {
		var data types.AssistantTextData
		if event.Type == "assistant_text" && json.Unmarshal(event.Data, &data) == nil && data.Notice && data.Text == line {
			return true
		}
	}
	return false
}

func TestRunIntakeFromAnAnswersFileSavesItsFrameworkWhenNoneIsSavedYet(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	request := intakeTestRequest()
	request.AnswersFlagGiven = true
	request.AnswersPath = intakeTestAnswersPath
	harness.prompter.answers["framework"] = []string{"langgraph"}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake")
	// D75, D89: the draft holds the file's answer but no target, and intake writes no framework; signing does both.
	if answer, found := intake.FindAssumption(intent, "framework"); intent.Target != nil || !found || answer.Value != "langgraph" {
		t.Errorf("draft: target = %+v, slot answer = %+v, want no target and langgraph as the answer", intent.Target, answer)
	}
	if exists, _ := harness.memoryStore.FileExists("config.json"); exists && configProjectOf(t, harness).Framework != "" {
		t.Errorf("config framework = %q, want nothing saved by the interview", configProjectOf(t, harness).Framework)
	}
	signed, err := harness.signIntent()
	requireNoError(t, err, "SignIntent")
	if signed.Target == nil || signed.Target.Framework != "langgraph" || configProjectOf(t, harness).Framework != "langgraph" {
		t.Errorf("after signing: target = %+v, config framework = %q, want langgraph, the file's first choice, saved", signed.Target, configProjectOf(t, harness).Framework)
	}
}

func TestRunIntakeWritesEveryAskedQuestionAndDecisionToConfig(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	recordingPrompter := shared.NewConfigPrompter(harness.prompter, harness.config, nil)

	intent, err := harness.service.RunIntake(context.Background(), intakeTestRequest(), recordingPrompter)

	requireNoError(t, err, "RunIntake")
	if intent == nil {
		t.Fatal("no intent")
	}
	config := configProjectOf(t, harness)
	foundScheduleAnswer := false
	for _, answer := range config.Answers {
		if answer.Slot == "schedule" && len(answer.Values) == 1 && answer.Values[0] == "daily 09:00" {
			foundScheduleAnswer = true
		}
	}
	if !foundScheduleAnswer {
		t.Fatalf("answers = %+v, want the schedule answer recorded once as an answer", config.Answers)
	}
	for _, decision := range config.Decisions {
		if decision.ID == "schedule" {
			t.Fatalf("decisions = %+v, want no duplicate schedule decision for an answer", config.Decisions)
		}
	}
}

// m3: a bad framework in an --answers file is refused even when config already saved a framework.
func TestAnswersFileUnknownFrameworkIsRefusedEvenWhenConfigHasAFramework(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "python")
	harness.prompter.answers = intakeCompleteAnswers()
	harness.prompter.answers["framework"] = []string{"bogus"}
	request := requests.IntakeRequest{
		Goal: intakeTestGoal, AnswersFlagGiven: true, AnswersPath: intakeTestAnswersPath,
	}

	_, err := harness.runIntake(request)

	if errorCodeOf(err) != "unknown_framework" {
		t.Fatalf("err = %v, want unknown_framework even with a saved config framework", err)
	}
	harness.requireNoIntentFile(t)
}

// m5: a config answer marked assumed uses the same normalized value as the intent trigger.
func TestRunIntakeAssumedConfigScheduleAssumptionMatchesNormalizedTrigger(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.RememberAnswer(sharedmodels.ConfigAnswer{
		Slot: "schedule", Question: "How often?", Values: []string{"every hour"}, Assumed: true,
	}), "saving assumed schedule")
	// The goal says "every day at 9am"; the user keeps the saved schedule.
	harness.prompter.answers["contradiction.goal_schedule"] = []string{"answer"}

	intent, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	if intent.Trigger.Every != "every 1 hours" {
		t.Fatalf("trigger = %+v, want the normalized every 1 hours", intent.Trigger)
	}
	schedule := intakeFindAssumption(t, intent, "schedule")
	if schedule.Value != "every 1 hours" || !schedule.Assumed {
		t.Errorf("schedule assumption = %+v, want normalized every 1 hours and assumed", schedule)
	}
}

func TestRunIntakeNeverSavesAKeyTypedAsAnInterviewAnswer(t *testing.T) {
	const key = "xoxb-1234567890-abcdefghijkl"
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	harness.prompter.answers["accounts"] = []string{"send with " + key, "Gmail"}

	_, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	// The answer with the key is refused, so the question comes back once.
	if harness.prompter.askCount("accounts") != 2 {
		t.Fatalf("accounts asked %d times, want twice", harness.prompter.askCount("accounts"))
	}
	savedText := string(harness.fileBytes(t, "config.json"))
	if strings.Contains(savedText, key) {
		t.Errorf("config.json holds the key:\n%s", savedText)
	}
	if !strings.Contains(savedText, "daily 09:00") {
		t.Errorf("config.json = %s, want the other answers saved", savedText)
	}
}
