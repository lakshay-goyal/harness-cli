package services

import (
	"reflect"
	"testing"

	"harness_cli/internal/models"
)

// slotEngineHandBuiltState makes one open state for a hand-built slot.
func slotEngineHandBuiltState(id string, leverage int, required bool) models.SlotState {
	slot := models.RecipeSlot{ID: id, Question: id + "?", Leverage: leverage, Required: required}
	return models.SlotState{Slot: slot, Confidence: models.SlotConfidenceLow}
}

// slotEngineQuestionIDs lists the ids of the questions in order.
func slotEngineQuestionIDs(questions []models.Question) []string {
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

	want := []string{"autonomy", "irreversible_actions", "accounts", "goal", "schedule", "outputs", "budget", "owner_timezone"}
	if !reflect.DeepEqual(slotEngineQuestionIDs(questions), want) {
		t.Errorf("ids = %v, want %v", slotEngineQuestionIDs(questions), want)
	}

	handBuilt := []models.SlotState{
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
		states []models.SlotState
		budget int
		want   int
	}{
		{"zero", states, 0, 0},
		{"negative", states, -1, 0},
		{"one", states, 1, 1},
		{"three", states, 3, 3},
		{"twenty with 11 open", states, 20, 8},
		{"nil states", nil, 5, 0},
		{"empty states", []models.SlotState{}, 5, 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := len(engine.NextQuestions(testCase.states, testCase.budget)); got != testCase.want {
				t.Errorf("got %d questions, want %d", got, testCase.want)
			}
		})
	}
	if RoundOneQuestionBudget != 8 {
		t.Errorf("RoundOneQuestionBudget = %d, want 8", RoundOneQuestionBudget)
	}
}

// T15 (R07)
func TestNextQuestionsSkipsFilledAndAssumedSlots(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := &models.IntentContract{
		Goal:          "Send digest",
		OwnerTimezone: "UTC",
		Assumptions:   []models.Assumption{{Slot: "accounts", Value: "my gmail", Assumed: true}},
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
	wantAutonomy := models.Question{
		ID: "autonomy", Slot: "autonomy", Text: autonomySlot.Question, Kind: "single_choice",
		Options: []models.QuestionOption{{Value: "L0", Label: "L0"}, {Value: "L1", Label: "L1"}, {Value: "L2", Label: "L2"}, {Value: "L3", Label: "L3"}},
		Default: "L1", Recommended: "L1", Why: "Forge needs this before it can design the workflow.",
	}
	if !reflect.DeepEqual(questions[0], wantAutonomy) {
		t.Errorf("autonomy question = %+v\nwant %+v", questions[0], wantAutonomy)
	}
	accounts := questions[2]
	if accounts.ID != "accounts" || accounts.Kind != "free_text" || len(accounts.Options) != 0 || accounts.Default != "" {
		t.Errorf("accounts question = %+v", accounts)
	}
	optionalQuestions := engine.NextQuestions([]models.SlotState{slotEngineFindState(t, states, "inputs")}, 5)
	if optionalQuestions[0].Why != "Optional. Choose the default to skip it." || optionalQuestions[0].Recommended != "none" {
		t.Errorf("optional question = %+v", optionalQuestions[0])
	}
}

// T17 (R08)
func TestNextQuestionsConfirmsLowConfidenceValues(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := &models.IntentContract{Goal: "Send digest", Autonomy: models.AutonomyApproveFirstRuns}
	states := engine.OpenSlots(intent, nil)
	for position := range states {
		states[position].Confidence = models.SlotConfidenceLow
	}

	questions := engine.NextQuestions(states, 20)

	var goalQuestion, autonomyQuestion models.Question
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
	recipe := slotEngineRecipeWith(models.RecipeSlot{ID: "autonomy", Options: []string{"L2", "L3", "l2"}})

	questions := engine.NextQuestions(engine.OpenSlots(nil, recipe), RoundOneQuestionBudget)

	autonomyQuestion := slotEngineFindQuestion(t, questions, "autonomy")
	if autonomyQuestion.Default != "" || autonomyQuestion.Recommended != "" {
		t.Errorf("default %q and recommended %q must be dropped", autonomyQuestion.Default, autonomyQuestion.Recommended)
	}
	if len(autonomyQuestion.Options) != 2 {
		t.Errorf("options = %+v, want L2 and L3 once each", autonomyQuestion.Options)
	}
}

// slotEngineFindQuestion returns the question for the slot id or fails the test.
func slotEngineFindQuestion(t *testing.T, questions []models.Question, slotID string) models.Question {
	t.Helper()
	for _, question := range questions {
		if question.ID == slotID {
			return question
		}
	}
	t.Fatalf("no question for slot %q", slotID)
	return models.Question{}
}
