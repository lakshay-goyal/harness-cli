package intake_test

import (
	"reflect"
	"testing"

	intake "harness_cli/internal/services/intake"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// slotEngineHandBuiltState makes one open state for a hand-built slot.
func slotEngineHandBuiltState(id string, leverage int, required bool) intakemodels.SlotState {
	slot := intakemodels.RecipeSlot{ID: id, Question: id + "?", Leverage: leverage, Required: required}
	return intakemodels.SlotState{Slot: slot, Confidence: intakemodels.SlotConfidenceLow}
}

// slotEngineQuestionIDs lists the ids of the questions in order.
func slotEngineQuestionIDs(questions []sharedmodels.Question) []string {
	ids := []string{}
	for _, question := range questions {
		ids = append(ids, question.ID)
	}
	return ids
}

// T13 (R07, E43)
func TestNextQuestionsAsksRequiredSlotsFirstByLeverage(t *testing.T) {
	engine := slotEngineNewEngine(t)

	questions := engine.NextQuestions(engine.OpenSlots(slotEngineNewIntent(), nil), 20)

	want := []string{"framework", "autonomy", "irreversible_actions", "accounts", "goal", "schedule", "outputs", "budget", "owner_timezone"}
	if !reflect.DeepEqual(slotEngineQuestionIDs(questions), want) {
		t.Errorf("ids = %v, want %v", slotEngineQuestionIDs(questions), want)
	}

	handBuilt := []intakemodels.SlotState{
		slotEngineHandBuiltState("optional_high", 99, false),
		slotEngineHandBuiltState("b_tie", 5, true),
		slotEngineHandBuiltState("a_tie", 5, true),
		slotEngineHandBuiltState("c_top", 6, true),
	}
	tieOrder := slotEngineQuestionIDs(engine.NextQuestions(handBuilt, 20))
	wantTies := []string{"c_top", "a_tie", "b_tie", "optional_high"}
	if !reflect.DeepEqual(tieOrder, wantTies) {
		t.Errorf("tie order = %v, want %v", tieOrder, wantTies)
	}
}

// T14 (R07, E17, E18, E42)
func TestNextQuestionsNeverReturnsMoreThanTheBudget(t *testing.T) {
	engine := slotEngineNewEngine(t)
	states := engine.OpenSlots(slotEngineNewIntent(), nil)
	cases := []struct {
		name   string
		states []intakemodels.SlotState
		budget int
		want   int
	}{
		{"zero", states, 0, 0},
		{"negative", states, -1, 0},
		{"one", states, 1, 1},
		{"three", states, 3, 3},
		{"twenty with 12 open", states, 20, 9},
		{"nil states", nil, 5, 0},
		{"empty states", []intakemodels.SlotState{}, 5, 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := len(engine.NextQuestions(testCase.states, testCase.budget)); got != testCase.want {
				t.Errorf("got %d questions, want %d", got, testCase.want)
			}
		})
	}
	if intake.RoundOneQuestionBudget != 9 {
		t.Errorf("RoundOneQuestionBudget = %d, want 9", intake.RoundOneQuestionBudget)
	}
}

// T15 (R07)
func TestNextQuestionsSkipsFilledAndAssumedSlots(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := &intakemodels.IntentContract{
		Goal:          "Send digest",
		OwnerTimezone: "UTC",
		Assumptions:   []intakemodels.Assumption{{Slot: "accounts", Value: "my gmail", Assumed: true}},
	}

	ids := slotEngineQuestionIDs(engine.NextQuestions(engine.OpenSlots(intent, nil), 20))

	for _, skipped := range []string{"goal", "owner_timezone", "accounts"} {
		for _, id := range ids {
			if id == skipped {
				t.Errorf("slot %s is filled and must not be asked", skipped)
			}
		}
	}
	if len(ids) == 0 {
		t.Errorf("open slots must still be asked")
	}
}

// T16 (R08)
func TestNextQuestionsBuildsTypedQuestionsFromSlots(t *testing.T) {
	engine := slotEngineNewEngine(t)
	states := engine.OpenSlots(slotEngineNewIntent(), nil)

	questions := engine.NextQuestions(states, 20)

	autonomySlot := slotEngineFindState(t, states, "autonomy").Slot
	wantAutonomy := sharedmodels.Question{
		ID: "autonomy", Slot: "autonomy", Text: autonomySlot.Question, Kind: "single_choice",
		Options: []sharedmodels.QuestionOption{{Value: "L0", Label: "L0"}, {Value: "L1", Label: "L1"}, {Value: "L2", Label: "L2"}, {Value: "L3", Label: "L3"}},
		Default: "L1", Recommended: "L1", Why: "Forge needs this before it can design the workflow.",
	}
	wantFramework := sharedmodels.Question{
		ID: "framework", Slot: "framework", Text: slotEngineFindState(t, states, "framework").Slot.Question, Kind: "single_choice",
		Options: []sharedmodels.QuestionOption{{Value: "typescript", Label: "typescript"}, {Value: "python", Label: "python"}, {Value: "n8n", Label: "n8n"},
			{Value: "crewai", Label: "crewai"}, {Value: "langgraph", Label: "langgraph"}, {Value: "agent-sdk", Label: "agent-sdk"}},
		Default: "typescript", Recommended: "typescript", Why: "Forge needs this before it can design the workflow.",
	}
	if !reflect.DeepEqual(questions[0], wantFramework) {
		t.Errorf("framework question = %+v\nwant %+v", questions[0], wantFramework)
	}
	if !reflect.DeepEqual(questions[1], wantAutonomy) {
		t.Errorf("autonomy question = %+v\nwant %+v", questions[1], wantAutonomy)
	}
	accounts := questions[3]
	if accounts.ID != "accounts" || accounts.Kind != "free_text" || len(accounts.Options) != 0 || accounts.Default != "" {
		t.Errorf("accounts question = %+v", accounts)
	}
	optionalQuestions := engine.NextQuestions([]intakemodels.SlotState{slotEngineFindState(t, states, "inputs")}, 5)
	if optionalQuestions[0].Why != "Optional. Choose the default to skip it." || optionalQuestions[0].Recommended != "none" {
		t.Errorf("optional question = %+v", optionalQuestions[0])
	}
}

// T17 (R08)
func TestNextQuestionsConfirmsLowConfidenceValues(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := &intakemodels.IntentContract{Goal: "Send digest", Autonomy: intakemodels.AutonomyApproveFirstRuns}
	states := engine.OpenSlots(intent, nil)
	for position := range states {
		states[position].Confidence = intakemodels.SlotConfidenceLow
	}

	questions := engine.NextQuestions(states, 20)

	var goalQuestion, autonomyQuestion sharedmodels.Question
	for _, question := range questions {
		if question.ID == "goal" {
			goalQuestion = question
		}
		if question.ID == "autonomy" {
			autonomyQuestion = question
		}
	}
	wantWhy := `Forge read "Send digest" from your request. Confirm it or give the right value.`
	if goalQuestion.Why != wantWhy || goalQuestion.Recommended != "Send digest" {
		t.Errorf("goal question = %+v", goalQuestion)
	}
	if autonomyQuestion.Recommended != "L2" || autonomyQuestion.Default != "L1" {
		t.Errorf("autonomy question = %+v", autonomyQuestion)
	}
}

// T28 (R15, E27)
func TestSlotEngineResultsAreRepeatableAndDoNotChangeTheInput(t *testing.T) {
	engine := slotEngineNewEngine(t)
	states := engine.OpenSlots(slotEngineNewIntent(), nil)
	for left, right := 0, len(states)-1; left < right; left, right = left+1, right-1 {
		states[left], states[right] = states[right], states[left]
	}
	reference := engine.OpenSlots(slotEngineNewIntent(), nil)
	for left, right := 0, len(reference)-1; left < right; left, right = left+1, right-1 {
		reference[left], reference[right] = reference[right], reference[left]
	}

	first := engine.NextQuestions(states, 20)
	second := engine.NextQuestions(states, 20)

	if !reflect.DeepEqual(first, second) {
		t.Errorf("same input gave different questions")
	}
	if !reflect.DeepEqual(states, reference) {
		t.Errorf("the states slice was changed")
	}
	if !reflect.DeepEqual(engine.OpenSlots(slotEngineNewIntent(), nil), engine.OpenSlots(slotEngineNewIntent(), nil)) {
		t.Errorf("OpenSlots is not repeatable")
	}
}

// F06: a question never carries a default or recommendation that is not one of its options.
func TestNextQuestionsDropsDefaultOutsideOptionsAndRepeatedOptions(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(intakemodels.RecipeSlot{ID: "autonomy", Options: []string{"L2", "L3", "l2"}})

	questions := engine.NextQuestions(engine.OpenSlots(nil, recipe), intake.RoundOneQuestionBudget)

	autonomyQuestion := slotEngineFindQuestion(t, questions, "autonomy")
	if autonomyQuestion.Default != "" || autonomyQuestion.Recommended != "" {
		t.Errorf("default %q and recommended %q must be dropped", autonomyQuestion.Default, autonomyQuestion.Recommended)
	}
	if len(autonomyQuestion.Options) != 2 {
		t.Errorf("options = %+v, want L2 and L3 once each", autonomyQuestion.Options)
	}
}

// slotEngineFindQuestion returns the question for the slot id or fails the test.
func slotEngineFindQuestion(t *testing.T, questions []sharedmodels.Question, slotID string) sharedmodels.Question {
	t.Helper()
	for _, question := range questions {
		if question.ID == slotID {
			return question
		}
	}
	t.Fatalf("no question for slot %q", slotID)
	return sharedmodels.Question{}
}
