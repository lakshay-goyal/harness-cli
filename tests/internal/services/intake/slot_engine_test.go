package intake_test

import (
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// slotEngineNewIntent returns an empty intent.
func slotEngineNewIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{}
}

// slotEngineFindState picks one state by slot id.
func slotEngineFindState(t *testing.T, states []intakemodels.SlotState, slotID string) intakemodels.SlotState {
	t.Helper()
	for _, state := range states {
		if state.Slot.ID == slotID {
			return state
		}
	}
	t.Fatalf("no state for slot %q", slotID)
	return intakemodels.SlotState{}
}

// slotEngineStateIDs lists the slot ids of the states in order.
func slotEngineStateIDs(states []intakemodels.SlotState) []string {
	ids := []string{}
	for _, state := range states {
		ids = append(ids, state.Slot.ID)
	}
	return ids
}

// slotEngineRecipeWith returns a recipe that holds the given slots.
func slotEngineRecipeWith(slots ...intakemodels.RecipeSlot) *intakemodels.Recipe {
	return &intakemodels.Recipe{ID: "social/demo", Slots: slots}
}

// slotEngineFieldRecipe adds one optional free-text slot for each intent field the base catalog does not use.
func slotEngineFieldRecipe() *intakemodels.Recipe {
	return slotEngineRecipeWith(
		intakemodels.RecipeSlot{ID: "trigger_kind", Question: "Kind?", IntentField: "trigger.type"},
		intakemodels.RecipeSlot{ID: "cron_text", Question: "Cron?", IntentField: "trigger.cron"},
		intakemodels.RecipeSlot{ID: "canary", Question: "Canary?", IntentField: "canary_runs"},
	)
}

// slotEngineApply applies an answer to the slot with the given id, found through OpenSlots.
func slotEngineApply(t *testing.T, engine types.SlotEngine, intent *intakemodels.IntentContract, recipe *intakemodels.Recipe, slotID string, answer sharedmodels.Answer) error {
	t.Helper()
	states := engine.OpenSlots(intent, recipe)
	return engine.ApplyAnswer(intent, slotEngineFindState(t, states, slotID).Slot, answer)
}

// slotEngineFilledIntent is an intent with some fields and one assumption, used to prove "unchanged".
func slotEngineFilledIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		Goal:        "Send digest",
		Constraints: []string{"no DMs"},
		Assumptions: []intakemodels.Assumption{{Slot: "accounts", Value: "my gmail", Assumed: false}},
	}
}

// T05 (R04)
func TestOpenSlotsWithoutRecipeReturnsBaseSlotsInOrder(t *testing.T) {
	engine := slotEngineNewEngine(t)

	states := engine.OpenSlots(slotEngineNewIntent(), nil)

	want := []string{"framework", "autonomy", "irreversible_actions", "accounts", "goal", "schedule", "hosting", "outputs", "install_packages", "processing", "inputs", "budget", "owner_timezone", "failure_notify", "constraints"}
	if !reflect.DeepEqual(slotEngineStateIDs(states), want) {
		t.Errorf("ids = %v, want %v", slotEngineStateIDs(states), want)
	}
}

// T06 (R04)
func TestOpenSlotsAppendsNewRecipeSlotsAfterBaseSlots(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(
		intakemodels.RecipeSlot{ID: "account_tier", Question: "Tier?", Leverage: 50},
		intakemodels.RecipeSlot{ID: "approvals", Question: "Approvals?", Leverage: 40},
	)

	states := engine.OpenSlots(slotEngineNewIntent(), recipe)

	ids := slotEngineStateIDs(states)
	if len(ids) != 17 || ids[15] != "account_tier" || ids[16] != "approvals" {
		t.Errorf("ids = %v", ids)
	}
	if ids[0] != "framework" || ids[14] != "constraints" {
		t.Errorf("base slots moved: %v", ids)
	}
}

// T07 (R04, E04)
func TestOpenSlotsRecipeOverrideNeverMakesARequiredSlotOptional(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(intakemodels.RecipeSlot{
		ID: "autonomy", Question: "How free should it be?", Options: []string{"L0", "L1"}, Default: "L0", Leverage: 77, Required: false, IntentField: "",
	})

	states := engine.OpenSlots(slotEngineNewIntent(), recipe)

	if len(states) != 15 {
		t.Fatalf("a replaced slot must not add a state, got %d", len(states))
	}
	slot := slotEngineFindState(t, states, "autonomy").Slot
	if slot.Question != "How free should it be?" || slot.Default != "L0" || slot.Leverage != 77 || !reflect.DeepEqual(slot.Options, []string{"L0", "L1"}) {
		t.Errorf("override not applied: %+v", slot)
	}
	if !slot.Required || slot.IntentField != "autonomy" {
		t.Errorf("required and intent_field must stay: %+v", slot)
	}
	if states[1].Slot.ID != "autonomy" {
		t.Errorf("replaced slot must keep its base position")
	}
}

// T08 (R04, E05, E06)
func TestOpenSlotsSkipsBlankAndRepeatedRecipeSlotIDs(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(
		intakemodels.RecipeSlot{ID: "account_tier", Question: "First?"},
		intakemodels.RecipeSlot{ID: "", Question: "Blank?"},
		intakemodels.RecipeSlot{ID: "  ", Question: "Spaces?"},
		intakemodels.RecipeSlot{ID: "account_tier", Question: "Second?"},
	)

	states := engine.OpenSlots(slotEngineNewIntent(), recipe)

	if len(states) != 16 {
		t.Fatalf("want 16 states, got %v", slotEngineStateIDs(states))
	}
	if slotEngineFindState(t, states, "account_tier").Slot.Question != "First?" {
		t.Errorf("the first repeated recipe slot must win")
	}
}

// T09 (R05, E07, E08)
func TestOpenSlotsReadsFilledValuesFromTheIntent(t *testing.T) {
	cases := []struct {
		name       string
		intent     *intakemodels.IntentContract
		slotID     string
		wantFilled bool
		checkValue bool
		wantValue  string
	}{
		{"goal", &intakemodels.IntentContract{Goal: "Send digest"}, "goal", true, true, "Send digest"},
		{"goal blank", &intakemodels.IntentContract{Goal: "   "}, "goal", false, false, ""},
		{"timezone", &intakemodels.IntentContract{OwnerTimezone: "Europe/Berlin"}, "owner_timezone", true, true, "Europe/Berlin"},
		{"trigger every", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Type: "schedule", Every: "weekday 08:00"}}, "schedule", true, true, "weekday 08:00"},
		{"trigger cron only", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Cron: "0 8 * * 1"}}, "schedule", true, false, ""},
		{"manual trigger (E07)", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Type: "manual"}}, "schedule", true, false, ""},
		{"trigger type", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Type: "webhook"}}, "trigger_kind", true, true, "webhook"},
		{"trigger cron", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Cron: "0 8 * * 1"}}, "cron_text", true, true, "0 8 * * 1"},
		{"autonomy", &intakemodels.IntentContract{Autonomy: intakemodels.AutonomyApproveFirstRuns}, "autonomy", true, true, "L2"},
		{"canary runs", &intakemodels.IntentContract{CanaryRuns: 3}, "canary", true, true, "3"},
		{"constraints", &intakemodels.IntentContract{Constraints: []string{"no DMs", "max 3 a day"}}, "constraints", true, true, "no DMs; max 3 a day"},
		{"empty field with assumption", &intakemodels.IntentContract{Assumptions: []intakemodels.Assumption{{Slot: "accounts", Value: "my gmail"}}}, "accounts", true, true, "my gmail"},
		{"empty field with blank assumption", &intakemodels.IntentContract{Assumptions: []intakemodels.Assumption{{Slot: "accounts", Value: " "}}}, "accounts", false, false, ""},
		{"intent field wins over assumption (E08)", &intakemodels.IntentContract{Assumptions: []intakemodels.Assumption{{Slot: "goal", Value: "x"}}}, "goal", false, false, ""},
		{"nothing set", slotEngineNewIntent(), "autonomy", false, false, ""},
	}
	engine := slotEngineNewEngine(t)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			state := slotEngineFindState(t, engine.OpenSlots(testCase.intent, slotEngineFieldRecipe()), testCase.slotID)

			if state.Filled != testCase.wantFilled {
				t.Errorf("filled = %v, want %v", state.Filled, testCase.wantFilled)
			}
			if testCase.checkValue && state.Value != testCase.wantValue {
				t.Errorf("value = %q, want %q", state.Value, testCase.wantValue)
			}
			wantConfidence := intakemodels.SlotConfidenceLow
			if testCase.wantFilled {
				wantConfidence = intakemodels.SlotConfidenceHigh
			}
			if state.Confidence != wantConfidence {
				t.Errorf("confidence = %q, want %q", state.Confidence, wantConfidence)
			}
		})
	}
}

// T10 (R05)
func TestOpenSlotsMarksAssumedOnlyForAssumedEntries(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := &intakemodels.IntentContract{
		Goal: "Send digest",
		Assumptions: []intakemodels.Assumption{
			{Slot: "accounts", Value: "my gmail", Assumed: true},
			{Slot: "outputs", Value: "a sheet", Assumed: false},
			{Slot: "goal", Value: "Send digest", Assumed: true},
			{Slot: "budget", Value: "", Assumed: true},
		},
	}

	states := engine.OpenSlots(intent, nil)

	if !slotEngineFindState(t, states, "accounts").Assumed {
		t.Errorf("accounts must be assumed")
	}
	if slotEngineFindState(t, states, "outputs").Assumed {
		t.Errorf("outputs was answered, not assumed")
	}
	if !slotEngineFindState(t, states, "goal").Assumed {
		t.Errorf("a filled slot with an assumed entry must be assumed")
	}
	budget := slotEngineFindState(t, states, "budget")
	if budget.Filled || budget.Assumed {
		t.Errorf("an unfilled slot is never assumed: %+v", budget)
	}
}

// T11 (R05, E26)
func TestOpenSlotsWithNilIntentLeavesEverySlotOpen(t *testing.T) {
	engine := slotEngineNewEngine(t)

	states := engine.OpenSlots(nil, nil)

	if len(states) != 15 {
		t.Fatalf("want 15 states, got %d", len(states))
	}
	for _, state := range states {
		if state.Filled || state.Assumed || state.Confidence != intakemodels.SlotConfidenceLow {
			t.Errorf("slot %s must be open: %+v", state.Slot.ID, state)
		}
	}
}

// slotEngineStatesAfter returns fresh base states with one state changed.
func slotEngineStatesAfter(t *testing.T, engine types.SlotEngine, slotID string, change func(*intakemodels.SlotState)) []intakemodels.SlotState {
	t.Helper()
	states := engine.OpenSlots(slotEngineNewIntent(), nil)
	for position := range states {
		if states[position].Slot.ID == slotID {
			change(&states[position])
		}
	}
	return states
}

// T12 (R06)
func TestAmbiguityScoreCountsRequiredSlotsThatAreOpenOrLowConfidence(t *testing.T) {
	engine := slotEngineNewEngine(t)
	cases := []struct {
		name   string
		slotID string
		change func(*intakemodels.SlotState)
		want   int
	}{
		{"all open", "goal", func(*intakemodels.SlotState) {}, 10},
		{"required filled high", "goal", func(state *intakemodels.SlotState) { state.Filled = true; state.Confidence = "high" }, 9},
		{"optional filled low is not counted", "constraints", func(state *intakemodels.SlotState) { state.Filled = true; state.Confidence = "low" }, 10},
		{"optional open is not counted", "constraints", func(state *intakemodels.SlotState) { state.Filled = false }, 10},
		{"required filled low counts", "goal", func(state *intakemodels.SlotState) { state.Filled = true; state.Confidence = "low" }, 10},
		{"required filled blank confidence counts", "goal", func(state *intakemodels.SlotState) { state.Filled = true; state.Confidence = "" }, 10},
		{"assumed counts as filled", "goal", func(state *intakemodels.SlotState) {
			state.Filled = true
			state.Assumed = true
			state.Confidence = "high"
		}, 9},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			states := slotEngineStatesAfter(t, engine, testCase.slotID, testCase.change)

			if got := engine.AmbiguityScore(states); got != testCase.want {
				t.Errorf("score = %d, want %d", got, testCase.want)
			}
		})
	}
}

// T18 (R09)
func TestApplyAnswerWritesTheIntentFieldAndRecordsTheAnswer(t *testing.T) {
	cases := []struct {
		name   string
		slotID string
		values []string
		check  func(*intakemodels.IntentContract) bool
		want   string
	}{
		{"goal", "goal", []string{"Send digest"}, func(i *intakemodels.IntentContract) bool { return i.Goal == "Send digest" }, "Send digest"},
		{"timezone", "owner_timezone", []string{"Europe/Berlin"}, func(i *intakemodels.IntentContract) bool { return i.OwnerTimezone == "Europe/Berlin" }, "Europe/Berlin"},
		{"trigger every", "schedule", []string{"weekday 08:00"}, func(i *intakemodels.IntentContract) bool {
			return i.Trigger.Every == "weekday 08:00" && i.Trigger.Type == "schedule"
		}, "weekday 08:00"},
		{"trigger type", "trigger_kind", []string{"webhook"}, func(i *intakemodels.IntentContract) bool { return i.Trigger.Type == "webhook" }, "webhook"},
		{"trigger cron", "cron_text", []string{"0 8 * * 1"}, func(i *intakemodels.IntentContract) bool {
			return i.Trigger.Cron == "0 8 * * 1" && i.Trigger.Type == "schedule"
		}, "0 8 * * 1"},
		{"autonomy", "autonomy", []string{"L2"}, func(i *intakemodels.IntentContract) bool { return i.Autonomy == intakemodels.AutonomyApproveFirstRuns }, "L2"},
		{"canary runs", "canary", []string{"3"}, func(i *intakemodels.IntentContract) bool { return i.CanaryRuns == 3 }, "3"},
		{"constraints", "constraints", []string{"no DMs", "max 3 a day"}, func(i *intakemodels.IntentContract) bool {
			return reflect.DeepEqual(i.Constraints, []string{"no DMs", "max 3 a day"})
		}, "no DMs, max 3 a day"},
		{"assumption only", "accounts", []string{"my gmail"}, func(i *intakemodels.IntentContract) bool { return true }, "my gmail"},
	}
	engine := slotEngineNewEngine(t)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := slotEngineNewIntent()

			err := slotEngineApply(t, engine, intent, slotEngineFieldRecipe(), testCase.slotID, sharedmodels.Answer{QuestionID: testCase.slotID, Values: testCase.values})

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !testCase.check(intent) {
				t.Errorf("intent field not written: %+v", intent)
			}
			wantAssumptions := []intakemodels.Assumption{{Slot: testCase.slotID, Value: testCase.want, Assumed: false}}
			if !reflect.DeepEqual(intent.Assumptions, wantAssumptions) {
				t.Errorf("assumptions = %+v, want %+v", intent.Assumptions, wantAssumptions)
			}
		})
	}
}

// T19 (R09, E13, E14)
func TestApplyAnswerTwiceKeepsOneAssumptionPerSlot(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineNewIntent()

	firstErr := slotEngineApply(t, engine, intent, nil, "goal", sharedmodels.Answer{Values: []string{"first"}})
	if firstErr != nil || intent.Goal != "first" {
		t.Fatalf("first answer: goal = %q, err = %v", intent.Goal, firstErr)
	}
	err := slotEngineApply(t, engine, intent, nil, "goal", sharedmodels.Answer{Values: []string{"second"}})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if intent.Goal != "second" || len(intent.Assumptions) != 1 || intent.Assumptions[0].Value != "second" {
		t.Errorf("second answer must replace the first: %+v", intent)
	}

	if err := slotEngineApply(t, engine, intent, nil, "constraints", sharedmodels.Answer{Values: []string{"no DMs"}}); err != nil {
		t.Fatalf("first constraints answer: %v", err)
	}
	if err := slotEngineApply(t, engine, intent, nil, "constraints", sharedmodels.Answer{Values: []string{"no DMs", "max 3 a day"}}); err != nil {
		t.Fatalf("second constraints answer: %v", err)
	}

	if !reflect.DeepEqual(intent.Constraints, []string{"no DMs", "max 3 a day"}) {
		t.Errorf("constraints = %v", intent.Constraints)
	}
	if len(intent.Assumptions) != 2 {
		t.Errorf("want one assumption per slot, got %+v", intent.Assumptions)
	}
}

// T20 (R10, E15)
func TestApplyAnswerWithUseDefaultRecordsAssumedTrue(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineNewIntent()

	err := slotEngineApply(t, engine, intent, nil, "autonomy", sharedmodels.Answer{QuestionID: "autonomy", Values: []string{"L3"}, UsedDefault: true})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if intent.Autonomy != intakemodels.AutonomyApproveEach {
		t.Errorf("autonomy = %q, want L1", intent.Autonomy)
	}
	want := []intakemodels.Assumption{{Slot: "autonomy", Value: "L1", Assumed: true}}
	if !reflect.DeepEqual(intent.Assumptions, want) {
		t.Errorf("assumptions = %+v", intent.Assumptions)
	}
}

// T21 (R11, E09, E16, E28)
func TestApplyAnswerRejectsBadAnswersAndLeavesTheIntentUnchanged(t *testing.T) {
	engine := slotEngineNewEngine(t)
	tierRecipe := slotEngineRecipeWith(intakemodels.RecipeSlot{ID: "tier", Question: "Tier?", Options: []string{"a", "b"}})
	cases := []struct {
		name       string
		recipe     *intakemodels.Recipe
		slotID     string
		answer     sharedmodels.Answer
		wantField  string
		wantReason string
	}{
		{"question id mismatch", nil, "accounts", sharedmodels.Answer{QuestionID: "budget", Values: []string{"x"}}, "answer.question_id", `"budget" does not belong to slot "accounts"`},
		{"default asked but none", nil, "accounts", sharedmodels.Answer{UsedDefault: true}, "answer.accounts", "has no default; please answer it"},
		{"blank value", nil, "accounts", sharedmodels.Answer{Values: []string{"  "}}, "answer.accounts", "an answer is required"},
		{"no values", nil, "accounts", sharedmodels.Answer{}, "answer.accounts", "an answer is required"},
		{"value not an option", tierRecipe, "tier", sharedmodels.Answer{Values: []string{"c"}}, "answer.tier", "must be one of: a, b"},
		{"two values for goal", nil, "goal", sharedmodels.Answer{Values: []string{"one", "two"}}, "answer.goal", "expects one value, got 2"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := slotEngineFilledIntent()

			err := slotEngineApply(t, engine, intent, testCase.recipe, testCase.slotID, testCase.answer)

			slotEngineAssertInvalidInput(t, err, testCase.wantField, testCase.wantReason)
			if !reflect.DeepEqual(intent, slotEngineFilledIntent()) {
				t.Errorf("intent changed: %+v", intent)
			}
		})
	}
	t.Run("nil intent", func(t *testing.T) {
		slot := slotEngineFindState(t, engine.OpenSlots(nil, nil), "goal").Slot
		slotEngineAssertInvalidInput(t, engine.ApplyAnswer(nil, slot, sharedmodels.Answer{Values: []string{"x"}}), "intent", "is required")
	})
	t.Run("blank slot id", func(t *testing.T) {
		intent := slotEngineFilledIntent()
		err := engine.ApplyAnswer(intent, intakemodels.RecipeSlot{}, sharedmodels.Answer{Values: []string{"x"}})
		slotEngineAssertInvalidInput(t, err, "slot", "is required")
		if !reflect.DeepEqual(intent, slotEngineFilledIntent()) {
			t.Errorf("intent changed")
		}
	})
}

// T22 (R12, E10, E11, E12)
func TestApplyAnswerRejectsValuesTheIntentFieldCannotHold(t *testing.T) {
	autonomyOverride := intakemodels.RecipeSlot{ID: "autonomy", Question: "Free?", Options: []string{"always", "first 10", "never"}}
	moodSlot := intakemodels.RecipeSlot{ID: "mood", Question: "Mood?", IntentField: "colour"}
	cases := []struct {
		name       string
		recipe     *intakemodels.Recipe
		slotID     string
		value      string
		wantReason string
	}{
		{"autonomy L9", nil, "autonomy", "L9", "must be one of: L0, L1, L2, L3"},
		{"autonomy overridden by recipe", slotEngineRecipeWith(autonomyOverride), "autonomy", "always", "must be one of: L0, L1, L2, L3"},
		{"trigger type email", slotEngineFieldRecipe(), "trigger_kind", "email", "must be one of: schedule, webhook, poll, manual"},
		{"canary abc", slotEngineFieldRecipe(), "canary", "abc", "must be a whole number of at least 1"},
		{"canary zero", slotEngineFieldRecipe(), "canary", "0", "must be a whole number of at least 1"},
		{"canary negative", slotEngineFieldRecipe(), "canary", "-3", "must be a whole number of at least 1"},
		{"unknown intent field", slotEngineRecipeWith(moodSlot), "mood", "happy", `unknown intent field "colour"`},
	}
	engine := slotEngineNewEngine(t)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := slotEngineFilledIntent()
			wantField := "answer." + testCase.slotID
			if testCase.slotID == "mood" {
				wantField = "slots.mood.intent_field"
			}

			err := slotEngineApply(t, engine, intent, testCase.recipe, testCase.slotID, sharedmodels.Answer{Values: []string{testCase.value}})

			slotEngineAssertInvalidInput(t, err, wantField, testCase.wantReason)
			if !reflect.DeepEqual(intent, slotEngineFilledIntent()) {
				t.Errorf("intent changed: %+v", intent)
			}
		})
	}
}

// T23 (R13, E19)
func TestAssumeDefaultsFillsOnlySlotsThatHaveDefaults(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineNewIntent()

	assumed, err := engine.AssumeDefaults(intent, engine.OpenSlots(intent, nil))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"framework", "autonomy", "irreversible_actions", "hosting", "install_packages", "processing", "inputs", "budget", "owner_timezone", "failure_notify"}
	if !reflect.DeepEqual(assumed, want) {
		t.Errorf("assumed = %v, want %v", assumed, want)
	}
	if len(intent.Assumptions) != 10 {
		t.Fatalf("assumptions = %+v", intent.Assumptions)
	}
	for _, assumption := range intent.Assumptions {
		if !assumption.Assumed {
			t.Errorf("%s must be assumed: true", assumption.Slot)
		}
	}
	if intent.Autonomy != intakemodels.AutonomyApproveEach || intent.OwnerTimezone != "UTC" {
		t.Errorf("fields not written: %+v", intent)
	}
	if score := engine.AmbiguityScore(engine.OpenSlots(intent, nil)); score != 4 {
		t.Errorf("score = %d, want 4", score)
	}
}

// T24 (R13, E20)
func TestAssumeDefaultsStopsAtTheFirstFailingDefault(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineNewIntent()
	recipe := slotEngineRecipeWith(intakemodels.RecipeSlot{ID: "canary", Question: "Canary?", Default: "many", IntentField: "canary_runs"})

	_, err := engine.AssumeDefaults(intent, engine.OpenSlots(intent, recipe))

	slotEngineAssertInvalidInput(t, err, "answer.canary", "must be a whole number of at least 1")
	if intent.Autonomy != intakemodels.AutonomyApproveEach {
		t.Errorf("defaults before the failing one must stay applied: %+v", intent)
	}
}

// slotEngineCriterion builds one success criterion.
func slotEngineCriterion(id string, text string, check string, rubric string) intakemodels.SuccessCriterion {
	return intakemodels.SuccessCriterion{ID: id, Text: text, Check: check, Rubric: rubric}
}

// T36 (E10: very large inputs finish and are not cut)
func TestSlotEngineHandlesVeryLargeInputs(t *testing.T) {
	engine := slotEngineNewEngine(t)
	bigText := strings.Repeat("word ", 200000)
	intent := slotEngineNewIntent()

	err := slotEngineApply(t, engine, intent, nil, "goal", sharedmodels.Answer{Values: []string{bigText}})
	untestable := engine.FindUntestableCriteria(&intakemodels.IntentContract{SuccessCriteria: []intakemodels.SuccessCriterion{slotEngineCriterion("SC1", bigText, "deterministic", "")}})

	if err != nil || intent.Goal != bigText {
		t.Errorf("large answer must be kept whole: %v", err)
	}
	if len(untestable) != 0 {
		t.Errorf("large plain text is not vague: %+v", untestable)
	}
}

// T41 (E23)
func TestOpenSlotsTreatsRecipeIDsThatDifferByCaseAsNewSlots(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(intakemodels.RecipeSlot{ID: "Autonomy", Question: "Upper?"}, intakemodels.RecipeSlot{ID: " autonomy ", Question: "Spaced?"})

	states := engine.OpenSlots(slotEngineNewIntent(), recipe)

	if len(states) != 17 {
		t.Fatalf("exact id match only: want 17 states, got %v", slotEngineStateIDs(states))
	}
	if slotEngineFindState(t, states, "autonomy").Slot.Question == "Upper?" {
		t.Errorf("base autonomy must not be replaced")
	}
}

// T42 (E24: an override changes only what it sets; zero values mean "not set")
func TestOpenSlotsRecipeOverrideKeepsBaseValuesForFieldsItDoesNotSet(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(intakemodels.RecipeSlot{ID: "autonomy", Question: "Only the question changes."})

	slot := slotEngineFindState(t, engine.OpenSlots(slotEngineNewIntent(), recipe), "autonomy").Slot

	if slot.Question != "Only the question changes." {
		t.Errorf("question = %q", slot.Question)
	}
	if !reflect.DeepEqual(slot.Options, []string{"L0", "L1", "L2", "L3"}) || slot.Default != "L1" || slot.Leverage != 100 {
		t.Errorf("unset fields must keep the base values: %+v", slot)
	}
}

// T43 (E26: recipe options that exclude the base default)
func TestApplyAnswerWithUseDefaultFailsWhenARecipeDroppedTheDefaultFromTheOptions(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(intakemodels.RecipeSlot{ID: "autonomy", Options: []string{"L2", "L3"}})
	intent := slotEngineFilledIntent()

	err := slotEngineApply(t, engine, intent, recipe, "autonomy", sharedmodels.Answer{UsedDefault: true})

	slotEngineAssertInvalidInput(t, err, "answer.autonomy", "must be one of: L2, L3")
	if !reflect.DeepEqual(intent, slotEngineFilledIntent()) {
		t.Errorf("intent changed: %+v", intent)
	}
}

// T44 (E31, E32: boundaries of the filled rules)
func TestOpenSlotsFilledRuleBoundariesForTriggerAndCanaryRuns(t *testing.T) {
	engine := slotEngineNewEngine(t)
	cases := []struct {
		name       string
		intent     *intakemodels.IntentContract
		slotID     string
		wantFilled bool
	}{
		{"schedule type without every or cron", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Type: "schedule"}}, "schedule", false},
		{"cron only", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Cron: "0 8 * * 1"}}, "schedule", true},
		{"webhook type", &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Type: "webhook"}}, "schedule", true},
		{"negative canary runs", &intakemodels.IntentContract{CanaryRuns: -1}, "canary", false},
		{"zero canary runs", &intakemodels.IntentContract{CanaryRuns: 0}, "canary", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			state := slotEngineFindState(t, engine.OpenSlots(testCase.intent, slotEngineFieldRecipe()), testCase.slotID)

			if state.Filled != testCase.wantFilled {
				t.Errorf("filled = %v, want %v", state.Filled, testCase.wantFilled)
			}
		})
	}
}

// T45 (E37: trigger.every never overwrites an existing trigger type)
func TestApplyAnswerForTriggerEveryKeepsAnExistingTriggerType(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := &intakemodels.IntentContract{Trigger: intakemodels.IntentTrigger{Type: "poll"}}

	err := slotEngineApply(t, engine, intent, nil, "schedule", sharedmodels.Answer{Values: []string{"every 2 hours"}})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if intent.Trigger.Type != "poll" || intent.Trigger.Every != "every 2 hours" {
		t.Errorf("trigger = %+v", intent.Trigger)
	}
}

// T46 (E40)
func TestAssumeDefaultsSkipsFilledLowConfidenceSlotsAndHandlesEmptyAndNilInput(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := &intakemodels.IntentContract{OwnerTimezone: "Europe/Berlin"}
	states := engine.OpenSlots(intent, nil)
	for position := range states {
		if states[position].Slot.ID == "owner_timezone" {
			states[position].Confidence = intakemodels.SlotConfidenceLow
		}
	}

	assumed, err := engine.AssumeDefaults(intent, states)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(assumed) == 0 {
		t.Fatalf("other defaults must still be assumed: %v", assumed)
	}
	for _, slotID := range assumed {
		if slotID == "owner_timezone" {
			t.Errorf("a filled low-confidence slot must not be assumed")
		}
	}
	if intent.OwnerTimezone != "Europe/Berlin" {
		t.Errorf("filled value overwritten: %q", intent.OwnerTimezone)
	}
	emptyAssumed, emptyErr := engine.AssumeDefaults(slotEngineNewIntent(), nil)
	if emptyErr != nil || len(emptyAssumed) != 0 {
		t.Errorf("empty states: got %v, %v", emptyAssumed, emptyErr)
	}
	_, nilErr := engine.AssumeDefaults(nil, engine.OpenSlots(nil, nil))
	slotEngineAssertInvalidInput(t, nilErr, "intent", "is required")
}

// T47 (E41)
func TestAssumeDefaultsTwiceDoesNotAssumeAgain(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineNewIntent()
	if _, firstErr := engine.AssumeDefaults(intent, engine.OpenSlots(intent, nil)); firstErr != nil {
		t.Fatalf("first AssumeDefaults: %v", firstErr)
	}

	secondAssumed, err := engine.AssumeDefaults(intent, engine.OpenSlots(intent, nil))

	if err != nil || len(secondAssumed) != 0 {
		t.Errorf("second call: got %v, %v", secondAssumed, err)
	}
	if len(intent.Assumptions) != 10 {
		t.Errorf("assumptions duplicated: %+v", intent.Assumptions)
	}
}

// T48 (E44: returned slices never share memory with the engine's base slots)
func TestOpenSlotsAndNextQuestionsDoNotShareOptionsWithTheEngine(t *testing.T) {
	engine := slotEngineNewEngine(t)
	states := engine.OpenSlots(slotEngineNewIntent(), nil)
	slotEngineFindState(t, states, "autonomy").Slot.Options[0] = "CHANGED"
	questions := engine.NextQuestions(engine.OpenSlots(slotEngineNewIntent(), nil), 8)
	questions[0].Options[1].Value = "CHANGED"

	again := slotEngineFindState(t, engine.OpenSlots(slotEngineNewIntent(), nil), "autonomy").Slot

	if !reflect.DeepEqual(again.Options, []string{"L0", "L1", "L2", "L3"}) {
		t.Errorf("engine options were changed through a returned value: %v", again.Options)
	}
}

// F07: a recipe slot with an unknown intent field is blamed, not the multi-value answer.
func TestApplyAnswerBlamesUnknownIntentFieldBeforeValueCount(t *testing.T) {
	engine := slotEngineNewEngine(t)
	recipe := slotEngineRecipeWith(intakemodels.RecipeSlot{ID: "mood", Question: "Mood?", IntentField: "goall"})

	err := slotEngineApply(t, engine, slotEngineNewIntent(), recipe, "mood", sharedmodels.Answer{Values: []string{"a", "b"}})

	slotEngineAssertInvalidInput(t, err, "slots.mood.intent_field", "unknown intent field")
}
