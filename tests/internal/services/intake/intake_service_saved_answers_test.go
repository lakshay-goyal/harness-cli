package intake_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// intakeTestAnswersFileName is where the saved answers live in the forge folder.
const intakeTestAnswersFileName = "config.json"

// intakeSavedAnswersOf reads the saved answers from config.json in the harness store.
func (harness *intakeTestHarness) intakeSavedAnswersOf(t *testing.T) intakemodels.SavedAnswers {
	t.Helper()
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(harness.fileBytes(t, intakeTestAnswersFileName), &config); err != nil {
		t.Fatalf("config.json is not JSON: %v", err)
	}
	saved := intakemodels.SavedAnswers{SchemaVersion: intakemodels.CurrentSavedAnswersSchemaVersion, Answers: []intakemodels.SavedAnswer{}}
	for _, answer := range config.Answers {
		saved.Answers = append(saved.Answers, intakemodels.SavedAnswer{
			Slot: answer.Slot, Goal: answer.Goal, Question: answer.Question, Values: answer.Values,
			Assumed: answer.Assumed, AnsweredAt: answer.AnsweredAt,
		})
	}
	return saved
}

// intakeSavedAnswerOfSlot finds the saved answer of one slot.
func intakeSavedAnswerOfSlot(t *testing.T, saved intakemodels.SavedAnswers, slotID string) intakemodels.SavedAnswer {
	t.Helper()
	for _, answer := range saved.Answers {
		if answer.Slot == slotID {
			return answer
		}
	}
	t.Fatalf("no saved answer for slot %q in %+v", slotID, saved.Answers)
	return intakemodels.SavedAnswer{}
}

// intakeAnswersWriteFailingStore is a memory store whose WriteFile fails only for answers.json.
type intakeAnswersWriteFailingStore struct {
	*storage.MemoryFileStore
}

func (store intakeAnswersWriteFailingStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == intakeTestAnswersFileName {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

func TestRunIntakeSavesEveryAnswerWithTheQuestionAndWhetherItWasTheDefault(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})

	_, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	saved := harness.intakeSavedAnswersOf(t)
	schedule := intakeSavedAnswerOfSlot(t, saved, "schedule")
	if strings.Join(schedule.Values, ",") != "daily 09:00" || schedule.Assumed || schedule.Question == "" || schedule.AnsweredAt == "" {
		t.Errorf("schedule = %+v, want the typed answer, its question and time, not assumed", schedule)
	}
	framework := intakeFindAssumption(t, harness.savedIntent(t), "framework")
	if framework.Value != "typescript" || !framework.Assumed {
		t.Errorf("framework = %+v, want the derived typescript assumption", framework)
	}
	if saved.SchemaVersion != intakemodels.CurrentSavedAnswersSchemaVersion {
		t.Errorf("schema version = %d", saved.SchemaVersion)
	}
}

func TestRunIntakeAgainAsksNoQuestionTheUserAlreadyAnswered(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, firstError := harness.runIntake(intakeTestRequest())
	requireNoError(t, firstError, "first RunIntake")
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{})
	harness.policy.prompter = harness.prompter

	intent, secondError := harness.runIntake(intakeTestRequest())

	requireNoError(t, secondError, "second RunIntake")
	if asked := harness.prompter.askedSlots(); len(asked) != 0 {
		t.Fatalf("asked %v again, want no question: every answer is saved", asked)
	}
	if intent.Trigger.Every != "daily 09:00" || intent.Autonomy != intakemodels.AutonomyApproveEach {
		t.Errorf("trigger = %+v, autonomy = %q; want the saved answers reused", intent.Trigger, intent.Autonomy)
	}
}

func TestRunIntakeWithForgetAnswersAsksThoseSlotsAgainAndSavesTheNewAnswer(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, firstError := harness.runIntake(intakeTestRequest())
	requireNoError(t, firstError, "first RunIntake")
	savedBefore := harness.intakeSavedAnswersOf(t)
	newAnswers := intakeCompleteAnswers()
	newAnswers["schedule"] = []string{"every hour"}
	harness.prompter = newIntakeScriptedPrompter(newAnswers)
	harness.policy.prompter = harness.prompter
	request := intakeTestRequest()
	request.ForgetAnswers = []string{"schedule"}

	intent, secondError := harness.runIntake(request)

	requireNoError(t, secondError, "second RunIntake")
	if harness.prompter.askCount("schedule") != 1 {
		t.Fatalf("schedule asked %d times, want once", harness.prompter.askCount("schedule"))
	}
	for _, savedAnswer := range savedBefore.Answers {
		if savedAnswer.Slot != "schedule" && harness.prompter.askCount(savedAnswer.Slot) != 0 {
			t.Errorf("slot %q was asked again although its answer is saved", savedAnswer.Slot)
		}
	}
	if intent.Trigger.Every != "every 1 hours" {
		t.Errorf("trigger = %+v, want the new normalized answer", intent.Trigger)
	}
	schedule := intakeSavedAnswerOfSlot(t, harness.intakeSavedAnswersOf(t), "schedule")
	if strings.Join(schedule.Values, ",") != "every 1 hours" {
		t.Errorf("saved schedule = %+v, want the new answer", schedule)
	}
}

func TestRunIntakeIgnoresSavedAnswerThatNoLongerFitsAndUsesTheAssumedDefault(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	notABudget := intakemodels.SavedAnswer{Slot: "budget", Question: "budget?", Values: []string{"lots"}}
	requireNoError(t, harness.savedAnswers.RememberAnswer(notABudget), "saving a bad budget")

	intent, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	if harness.prompter.askCount("budget") != 0 {
		t.Fatalf("budget must not be asked (ask never); got %d", harness.prompter.askCount("budget"))
	}
	if budget := intakeFindAssumption(t, intent, "budget"); budget.Value != "5" || !budget.Assumed {
		t.Errorf("budget = %+v, want the assumed default 5", budget)
	}
}

func TestRunIntakeStopsWithSavedAnswersErrorWhenTheFileIsBroken(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	requireNoError(t, harness.memoryStore.WriteFile(intakeTestAnswersFileName, []byte("{")), "writing a broken file")

	_, err := harness.runIntake(intakeTestRequest())

	var savedAnswersError *intakeerrors.ErrSavedAnswers
	if !errors.As(err, &savedAnswersError) || savedAnswersError.Operation != "load" {
		t.Fatalf("expected ErrSavedAnswers on load, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if len(harness.prompter.asked) != 0 {
		t.Errorf("asked %d questions, want none", len(harness.prompter.asked))
	}
}

func TestRunIntakeStopsWithSavedAnswersErrorWhenAnAnswerCannotBeSaved(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
		return intakeAnswersWriteFailingStore{MemoryFileStore: memoryStore}
	}})

	_, err := harness.runIntake(intakeTestRequest())

	var savedAnswersError *intakeerrors.ErrSavedAnswers
	if !errors.As(err, &savedAnswersError) || savedAnswersError.Operation != "save" {
		t.Fatalf("expected ErrSavedAnswers on save, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the disk error wrapped, got %v", err)
	}
	harness.requireNoIntentFile(t)
}

func TestRunIntakeRejectsABlankSlotToForget(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})

	_, err := harness.runIntake(requests.IntakeRequest{Goal: intakeTestGoal, ForgetAnswers: []string{" "}})

	requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	if len(harness.prompter.asked) != 0 {
		t.Errorf("asked %d questions, want none", len(harness.prompter.asked))
	}
}

// intakeRunTwice runs the intake with the complete answers, then again with a fresh prompter giving secondAnswers.
func intakeRunTwice(t *testing.T, harness *intakeTestHarness, secondAnswers map[string][]string, secondRequest requests.IntakeRequest) (*intakemodels.IntentContract, error) {
	t.Helper()
	_, firstError := harness.runIntake(intakeTestRequest())
	requireNoError(t, firstError, "first RunIntake")
	harness.prompter = newIntakeScriptedPrompter(secondAnswers)
	harness.policy.prompter = harness.prompter
	return harness.runIntake(secondRequest)
}

func TestRunIntakeKeepsAnAnswerWithACommaAsOneValue(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers["accounts"] = []string{"Gmail, Slack"}

	intent, err := intakeRunTwice(t, harness, map[string][]string{}, intakeTestRequest())

	requireNoError(t, err, "second RunIntake")
	saved := intakeSavedAnswerOfSlot(t, harness.intakeSavedAnswersOf(t), "accounts")
	if len(saved.Values) != 1 || saved.Values[0] != "Gmail, Slack" {
		t.Fatalf("saved accounts = %+v, want one value", saved)
	}
	reused, isRecorded := intake.FindAssumption(intent, "accounts")
	if !isRecorded || reused.Value != "Gmail, Slack" || reused.Assumed {
		t.Fatalf("reused = %+v, want the one answer unchanged", reused)
	}
}

func TestRunIntakeReplaysCanaryRunsAfterTheSavedAutonomyOpensIt(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers["autonomy"] = []string{"L2"}
	harness.prompter.answers["canary_runs"] = []string{"5"}

	intent, err := intakeRunTwice(t, harness, map[string][]string{}, intakeTestRequest())

	requireNoError(t, err, "second RunIntake")
	if asked := harness.prompter.askedSlots(); len(asked) != 0 {
		t.Fatalf("asked %v, want nothing: autonomy and canary_runs are saved", asked)
	}
	if intent.Autonomy != intakemodels.AutonomyApproveFirstRuns || intent.CanaryRuns != 5 {
		t.Fatalf("autonomy = %q, canary runs = %d; want L2 and 5", intent.Autonomy, intent.CanaryRuns)
	}
}

func TestRunIntakeForANewGoalOffersTheSavedAutonomyAsTheDefaultAndReusesTheRest(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.prompter.answers["autonomy"] = []string{"L0"}

	secondAnswers := map[string][]string{"irreversible_actions": {"publish posts"}, "failure_notify": {"email me"}, "constraints": {"never post at night"}}
	intent, err := intakeRunTwice(t, harness, secondAnswers, requests.IntakeRequest{Goal: "draft one mail to my manager"})

	requireNoError(t, err, "second RunIntake")
	asked := harness.prompter.askedSlots()
	if harness.prompter.askCount("autonomy") != 1 || harness.prompter.askCount("irreversible_actions") != 0 || harness.prompter.askCount("framework") != 0 || harness.prompter.askCount("schedule") != 0 {
		t.Fatalf("asked %v, want only the safety slot autonomy asked again", asked)
	}
	if offered := harness.prompter.askedQuestion(t, "autonomy"); offered.Default != "L0" {
		t.Fatalf("autonomy default = %q, want the saved L0 offered", offered.Default)
	}
	if intent.Autonomy != intakemodels.AutonomyDraftOnly {
		t.Fatalf("autonomy = %q, want L0 kept with one Enter", intent.Autonomy)
	}
}

func TestRunIntakeFromAnAnswersFileNeitherReadsNorWritesSavedAnswers(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	savedSchedule := intakemodels.SavedAnswer{Slot: "schedule", Question: "When?", Values: []string{"every hour"}}
	requireNoError(t, harness.savedAnswers.RememberAnswer(savedSchedule), "saving a schedule")
	before := harness.fileBytes(t, intakeTestAnswersFileName)
	request := intakeTestRequest()
	request.AnswersFlagGiven = true
	request.AnswersPath = intakeTestAnswersPath

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake")
	if intent.Trigger.Every != "daily 09:00" || harness.prompter.askCount("schedule") != 0 {
		t.Fatalf("trigger = %+v, want the file's answer applied before interview, not the saved one", intent.Trigger)
	}
	if after := harness.fileBytes(t, intakeTestAnswersFileName); !bytes.Equal(after, before) {
		t.Fatalf("answers.json changed:\n%s", after)
	}
}

func TestRunIntakeStopsWhenForgettingAnAnswerCannotBeSaved(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
		return intakeAnswersWriteFailingStore{MemoryFileStore: memoryStore}
	}})
	request := intakeTestRequest()
	request.ForgetAnswers = []string{"schedule"}

	_, err := harness.runIntake(request)

	var savedAnswersError *intakeerrors.ErrSavedAnswers
	if !errors.As(err, &savedAnswersError) || savedAnswersError.Operation != "save" || len(harness.prompter.asked) != 0 {
		t.Fatalf("expected ErrSavedAnswers on save before any question, got %v", err)
	}
}

func TestRunIntakeRefusesAnswersWrittenByANewerForge(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	requireNoError(t, harness.memoryStore.WriteFile("answers.json", []byte(`{"schema_version":2,"answers":[]}`)), "writing a newer file")

	_, err := harness.runIntake(intakeTestRequest())

	var savedAnswersError *intakeerrors.ErrSavedAnswers
	if !errors.As(err, &savedAnswersError) || !strings.Contains(err.Error(), "newer Forge") {
		t.Fatalf("expected ErrSavedAnswers for a newer schema, got %v", err)
	}
}

// intakeChangedGoal is the goal reworded with the change the user asked for.
const intakeChangedGoal = "Post my content calendar to X every hour"

func TestRunIntakeWithAChangedAnswerUsesItWithoutAskingAndKeepsTheOtherAnswers(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	request := requests.IntakeRequest{Goal: intakeChangedGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "schedule", Answer: "every hour"}}}

	intent, err := intakeRunTwice(t, harness, map[string][]string{}, request)

	requireNoError(t, err, "second RunIntake")
	if asked := harness.prompter.askedSlots(); len(asked) != 0 {
		t.Fatalf("asked %v, want nothing: the change is the answer and the goal was only reworded", asked)
	}
	if intent.Trigger.Every != "every 1 hours" || intent.Goal != intakeChangedGoal {
		t.Fatalf("trigger = %q, goal = %q; want the normalized change and the reworded goal", intent.Trigger.Every, intent.Goal)
	}
	saved := intakeSavedAnswerOfSlot(t, harness.intakeSavedAnswersOf(t), "schedule")
	if saved.Values[0] != "every 1 hours" || saved.Assumed || saved.Goal != intakeChangedGoal {
		t.Fatalf("saved schedule = %+v, want the change saved as the user's answer", saved)
	}
	if autonomy := intakeSavedAnswerOfSlot(t, harness.intakeSavedAnswersOf(t), "autonomy"); autonomy.Goal != intakeChangedGoal {
		t.Fatalf("saved autonomy goal = %q, want it moved to the reworded goal", autonomy.Goal)
	}
}

func TestRunIntakeWithTwoChangedRulesSavesBoth(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	changes := []requests.IntakeAnswerChange{{Slot: "constraints", Answer: "only Go posts"}, {Slot: "constraints", Answer: "never email anyone but me"}}

	intent, err := intakeRunTwice(t, harness, map[string][]string{}, requests.IntakeRequest{Goal: intakeTestRequest().Goal, ChangeAnswers: changes})

	requireNoError(t, err, "second RunIntake")
	if len(intent.Constraints) != 2 || intent.Constraints[0] != "only Go posts" || intent.Constraints[1] != "never email anyone but me" {
		t.Fatalf("constraints = %v, want exactly the two changed rules", intent.Constraints)
	}
}

func TestRunIntakeOffersAChangedAutonomyAsTheDefaultToConfirm(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	request := requests.IntakeRequest{Goal: intakeTestRequest().Goal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "autonomy", Answer: "L0"}}}
	optionalAnswers := map[string][]string{"failure_notify": {"email me"}, "constraints": {"never post at night"}}

	intent, err := intakeRunTwice(t, harness, optionalAnswers, request)

	requireNoError(t, err, "second RunIntake")
	if harness.prompter.askCount("autonomy") != 1 || harness.prompter.askedQuestion(t, "autonomy").Default != "L0" {
		t.Fatalf("asked %v, want autonomy asked once with L0 as the default", harness.prompter.askedSlots())
	}
	if intent.Autonomy != intakemodels.AutonomyDraftOnly {
		t.Fatalf("autonomy = %q, want L0 kept with one Enter", intent.Autonomy)
	}
}

func TestRunIntakeRefusesAChangeToAnUnknownSlotBeforeAsking(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	request := intakeTestRequest()
	request.ChangeAnswers = []requests.IntakeAnswerChange{{Slot: "colour", Answer: "blue"}}

	_, err := harness.runIntake(request)

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || !strings.Contains(err.Error(), "schedule") || len(harness.prompter.asked) != 0 {
		t.Fatalf("expected ErrInvalidInput naming the known slots before any question, got %v", err)
	}
}

func TestRunIntakeNeverPrefillsOrRewordsAForgottenSlotFromTheGoal(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, firstError := harness.runIntake(intakeTestRequest())
	requireNoError(t, firstError, "first RunIntake")
	harness.prompter = newIntakeScriptedPrompter(map[string][]string{"schedule": {"every hour"}, "failure_notify": {"email me"}, "constraints": {"never post at night"}})
	harness.policy.prompter = harness.prompter
	proposal := intakeProposalJSON(`[{"slot":"schedule","value":"daily 09:00","evidence":"every day at 9am"}]`, `[{"slot":"schedule","text":"What time each day should it post?"}]`)
	harness.core.script(intakeTestTaskPropose, intakeReply(proposal))
	request := intakeTestRequest()
	request.ForgetAnswers = []string{"schedule"}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "second RunIntake")
	asked := harness.prompter.askedQuestion(t, "schedule")
	if asked.Default == "daily 09:00" || strings.Contains(asked.Text, "each day") {
		t.Fatalf("schedule asked as %+v, want the plain question without the goal's old value", asked)
	}
	if intent.Trigger.Every != "every 1 hours" {
		t.Fatalf("trigger = %q, want the normalized new answer", intent.Trigger.Every)
	}
}
