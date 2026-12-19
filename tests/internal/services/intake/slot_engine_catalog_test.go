package intake_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
)

// slotEngineCatalogField is the Field every catalog error must carry (spec §4.5).
const slotEngineCatalogField = "intent_slots.yaml"

// slotEngineGoodSlotJSON is one correct slot, used to build documents that break one rule.
const slotEngineGoodSlotJSON = `{"id": "goal", "question": "Q?", "options": [], "default": "", "leverage": 1, "required": true, "intent_field": "goal"}`

// slotEngineDocumentWithSlots builds a catalog document around the given slots JSON.
func slotEngineDocumentWithSlots(slotsJSON string) string {
	return `{"schema_version": 1, "slots": [` + slotsJSON + `], "vague_terms": ["good"]}`
}

// slotEngineAssertInvalidInput checks that err is an ErrInvalidInput with the field and a reason part.
func slotEngineAssertInvalidInput(t *testing.T, err error, wantField string, wantReasonPart string) {
	t.Helper()
	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if invalidInput.Field != wantField {
		t.Errorf("field = %q, want %q", invalidInput.Field, wantField)
	}
	if !strings.Contains(invalidInput.Reason, wantReasonPart) {
		t.Errorf("reason = %q, want it to contain %q", invalidInput.Reason, wantReasonPart)
	}
	if invalidInput.ExitCode() != 2 {
		t.Errorf("exit code = %d, want 2", invalidInput.ExitCode())
	}
}

// slotEngineNewEngine builds the engine from the embedded catalog.
func slotEngineNewEngine(t *testing.T) types.SlotEngine {
	t.Helper()
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("embedded catalog must load: %v", err)
	}
	return intake.NewSlotEngine(catalog)
}

// T01 (R01)
func TestLoadIntentSlotCatalogKeepsSlotAndTermOrder(t *testing.T) {
	document := `{"schema_version": 1, "slots": [
		{"id": "zeta", "question": "Z?", "options": ["a", "b"], "default": "a", "leverage": 5, "required": true, "intent_field": "goal"},
		{"id": "alpha", "question": "A?", "options": [], "default": "", "leverage": 9, "required": false, "intent_field": ""}],
		"vague_terms": ["good", "high quality"]}`

	catalog, err := intake.LoadIntentSlotCatalog([]byte(document))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if catalog.SchemaVersion != intakemodels.CurrentIntentSlotCatalogSchemaVersion {
		t.Errorf("schema version = %d", catalog.SchemaVersion)
	}
	if len(catalog.Slots) != 2 || catalog.Slots[0].ID != "zeta" || catalog.Slots[1].ID != "alpha" {
		t.Fatalf("slots out of order: %+v", catalog.Slots)
	}
	if !reflect.DeepEqual(catalog.Slots[0].Options, []string{"a", "b"}) || catalog.Slots[0].Default != "a" ||
		catalog.Slots[0].Leverage != 5 || !catalog.Slots[0].Required || catalog.Slots[0].IntentField != "goal" {
		t.Errorf("first slot decoded wrongly: %+v", catalog.Slots[0])
	}
	if !reflect.DeepEqual(catalog.VagueTerms, []string{"good", "high quality"}) {
		t.Errorf("vague terms = %v", catalog.VagueTerms)
	}
}

// T02 (R02, E01, E02, E03)
func TestLoadIntentSlotCatalogRejectsBrokenDocuments(t *testing.T) {
	cases := []struct {
		name       string
		document   string
		wantReason string
	}{
		{"bad json", `{not json`, "is not a valid slot catalog"},
		{"unknown key", `{"schema_version": 1, "why": "x", "slots": [` + slotEngineGoodSlotJSON + `], "vague_terms": []}`, `unknown field "why"`},
		{"unknown key inside a slot", slotEngineDocumentWithSlots(`{"id": "goal", "question": "Q?", "options": [], "default": "", "leverage": 1, "required": true, "intent_field": "goal", "why": "x"}`), `unknown field "why"`},
		{"version zero", `{"schema_version": 0, "slots": [` + slotEngineGoodSlotJSON + `], "vague_terms": []}`, "schema_version must be 1, got 0"},
		{"no slots", `{"schema_version": 1, "slots": [], "vague_terms": []}`, "has no slots"},
		{"bad id", slotEngineDocumentWithSlots(`{"id": "Goal", "question": "Q?", "options": [], "default": "", "leverage": 1, "required": true, "intent_field": "goal"}`), `slots[0] (Goal): id "Goal" does not match`},
		{"repeated id", slotEngineDocumentWithSlots(slotEngineGoodSlotJSON + "," + slotEngineGoodSlotJSON), `slots[1] (goal): id "goal" is repeated`},
		{"blank question", slotEngineDocumentWithSlots(`{"id": "goal", "question": "  ", "options": [], "default": "", "leverage": 1, "required": true, "intent_field": "goal"}`), "slots[0] (goal): question is blank"},
		{"unknown intent field", slotEngineDocumentWithSlots(`{"id": "goal", "question": "Q?", "options": [], "default": "", "leverage": 1, "required": true, "intent_field": "colour"}`), `slots[0] (goal): unknown intent field "colour"`},
		{"default not in options", slotEngineDocumentWithSlots(`{"id": "goal", "question": "Q?", "options": ["a", "b"], "default": "c", "leverage": 1, "required": true, "intent_field": "goal"}`), `slots[0] (goal): default "c" is not one of the options`},
		{"negative leverage", slotEngineDocumentWithSlots(`{"id": "goal", "question": "Q?", "options": [], "default": "", "leverage": -1, "required": true, "intent_field": "goal"}`), "slots[0] (goal): leverage must not be negative"},
		{"blank vague term", `{"schema_version": 1, "slots": [` + slotEngineGoodSlotJSON + `], "vague_terms": ["good", " "]}`, "vague_terms[1] is blank"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := intake.LoadIntentSlotCatalog([]byte(testCase.document))
			slotEngineAssertInvalidInput(t, err, slotEngineCatalogField, testCase.wantReason)
		})
	}
}

// T03 (R03)
func TestEmbeddedIntentSlotCatalogLoadsWithTheBaseSlots(t *testing.T) {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)

	if err != nil {
		t.Fatalf("embedded catalog must load: %v", err)
	}
	wantIDs := []string{"framework", "autonomy", "irreversible_actions", "accounts", "goal", "schedule", "hosting", "outputs", "install_packages", "processing", "inputs", "budget", "owner_timezone", "failure_notify", "constraints"}
	gotIDs := []string{}
	for _, slot := range catalog.Slots {
		gotIDs = append(gotIDs, slot.ID)
	}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Errorf("slot ids = %v, want %v", gotIDs, wantIDs)
	}
	if len(catalog.VagueTerms) != 26 {
		t.Errorf("vague terms = %d, want 26", len(catalog.VagueTerms))
	}
}

// T04 (S03): the framework is never asked; autonomy comes first, then accounts, goal, schedule and outputs.
func TestEmbeddedCatalogAsksAutonomyFirstAndNeverFramework(t *testing.T) {
	engine := slotEngineNewEngine(t)

	questions := engine.NextQuestions(engine.OpenSlots(nil, nil), intake.RoundOneQuestionBudget)

	if len(questions) < 5 {
		t.Fatalf("want at least 5 questions, got %d", len(questions))
	}
	wantFirstFive := []string{"autonomy", "accounts", "goal", "schedule", "outputs"}
	for position, wantID := range wantFirstFive {
		if questions[position].ID != wantID {
			t.Errorf("question %d = %q, want %q", position, questions[position].ID, wantID)
		}
	}
	for _, question := range questions {
		if question.ID == "framework" || question.ID == "irreversible_actions" || question.ID == "owner_timezone" {
			t.Errorf("slot %s must never be asked", question.ID)
		}
	}
}

// T31 (E01: empty, whitespace, null and array documents)
func TestLoadIntentSlotCatalogRejectsEmptyAndNonObjectDocuments(t *testing.T) {
	for _, document := range []string{"", "   \n\t", "null", "[]"} {
		_, err := intake.LoadIntentSlotCatalog([]byte(document))
		slotEngineAssertInvalidInput(t, err, slotEngineCatalogField, "")
	}
}

// T32 (E02: data after the JSON object)
func TestLoadIntentSlotCatalogRejectsTrailingData(t *testing.T) {
	document := slotEngineDocumentWithSlots(slotEngineGoodSlotJSON)

	_, err := intake.LoadIntentSlotCatalog([]byte(document + document))

	slotEngineAssertInvalidInput(t, err, slotEngineCatalogField, "")
}

// T33 (E04: newer or missing schema_version)
func TestLoadIntentSlotCatalogRejectsOtherSchemaVersions(t *testing.T) {
	slotsPart := `"slots": [` + slotEngineGoodSlotJSON + `], "vague_terms": []`

	_, newerErr := intake.LoadIntentSlotCatalog([]byte(`{"schema_version": 2, ` + slotsPart + `}`))
	_, missingErr := intake.LoadIntentSlotCatalog([]byte(`{` + slotsPart + `}`))

	slotEngineAssertInvalidInput(t, newerErr, slotEngineCatalogField, "schema_version must be 1, got 2")
	slotEngineAssertInvalidInput(t, missingErr, slotEngineCatalogField, "schema_version must be 1, got 0")
}

// T34 (E05: slot ids outside ^[a-z][a-z0-9_]*$)
func TestLoadIntentSlotCatalogRejectsIdsOutsideTheIdPattern(t *testing.T) {
	for _, badID := range []string{"", "1goal", "my goal", "büro", "_x", "Ziel", "go-al"} {
		slotJSON := `{"id": "` + badID + `", "question": "Q?", "options": [], "default": "", "leverage": 1, "required": true, "intent_field": ""}`

		_, err := intake.LoadIntentSlotCatalog([]byte(slotEngineDocumentWithSlots(slotJSON)))

		slotEngineAssertInvalidInput(t, err, slotEngineCatalogField, "slots[0]")
	}
}

// T35 (E06, E09: default without options and leverage 0 are allowed)
func TestLoadIntentSlotCatalogAllowsDefaultWithoutOptionsAndZeroLeverage(t *testing.T) {
	slotJSON := `{"id": "note", "question": "Q?", "options": [], "default": "treat as irreversible", "leverage": 0, "required": false, "intent_field": ""}`

	catalog, err := intake.LoadIntentSlotCatalog([]byte(slotEngineDocumentWithSlots(slotJSON)))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(catalog.Slots) != 1 || catalog.Slots[0].Leverage != 0 {
		t.Errorf("slot not loaded as written: %+v", catalog.Slots)
	}
}

// T49 (E08: the embedded options hold no comma and no question is multi_choice)
func TestEmbeddedCatalogOptionsHaveNoCommaAndQuestionsAreNeverMultiChoice(t *testing.T) {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("embedded catalog must load: %v", err)
	}
	for _, slot := range catalog.Slots {
		for _, option := range slot.Options {
			if strings.Contains(option, ",") {
				t.Errorf("slot %s option %q holds a comma", slot.ID, option)
			}
		}
	}
	engine := intake.NewSlotEngine(catalog)
	for _, question := range engine.NextQuestions(engine.OpenSlots(nil, nil), 100) {
		if question.Kind == "multi_choice" {
			t.Errorf("question %s is multi_choice", question.ID)
		}
	}
}
