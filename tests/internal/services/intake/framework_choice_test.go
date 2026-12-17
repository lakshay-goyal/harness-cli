package intake_test

import (
	"testing"

	intake "harness_cli/internal/services/intake"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
)

func TestFrameworkOfReadsTheAnswerOrDefaultsToTypeScript(t *testing.T) {
	testCases := []struct {
		name      string
		intent    *intakemodels.IntentContract
		want      string
		wantError bool
	}{
		{name: "no intent", intent: nil, wantError: true},
		{name: "intent from before the question", intent: &intakemodels.IntentContract{}, want: "typescript"},
		{name: "blank answer", intent: intentWithFramework("  "), want: "typescript"},
		{name: "answer is trimmed and lower-cased", intent: intentWithFramework(" CrewAI "), want: "crewai"},
		{name: "unknown answer is refused", intent: intentWithFramework("cobol"), wantError: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			framework, err := intake.FrameworkOf(testCase.intent)

			if framework != testCase.want || (err != nil) != testCase.wantError {
				t.Errorf("expected %q (error %v), got %q, %v", testCase.want, testCase.wantError, framework, err)
			}
		})
	}
}

func TestFrameworkFamiliesMatchTheSlotOptions(t *testing.T) {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("could not load the embedded catalog: %v", err)
	}
	frameworkOptions := []string{}
	for _, slot := range catalog.Slots {
		if slot.ID == intakemodels.FrameworkSlot {
			frameworkOptions = slot.Options
		}
	}
	if len(frameworkOptions) != len(intake.KnownFrameworks()) {
		t.Fatalf("expected the slot options %v to match the known frameworks %v", frameworkOptions, intake.KnownFrameworks())
	}
	for index, option := range frameworkOptions {
		if option != intake.KnownFrameworks()[index] || !intake.IsKnownFramework(option) {
			t.Errorf("option %d: %q is not the known framework %q", index, option, intake.KnownFrameworks()[index])
		}
	}
	for _, framework := range intake.KnownFrameworks() {
		wantPython := framework == "python" || framework == "crewai" || framework == "langgraph"
		if intake.IsPythonFamilyFramework(framework) != wantPython {
			t.Errorf("%s: expected python family %v", framework, wantPython)
		}
	}
	if intake.IsKnownFramework("cobol") {
		t.Errorf("expected cobol to be unknown")
	}
}

// intentWithFramework is an intent whose only assumption is the framework answer.
func intentWithFramework(value string) *intakemodels.IntentContract {
	return &intakemodels.IntentContract{Assumptions: []intakemodels.Assumption{{Slot: intakemodels.FrameworkSlot, Value: value}}}
}

func TestWithFrameworkDefaultSetsTheSavedFrameworkAsTheSlotDefault(t *testing.T) {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("could not load the embedded catalog: %v", err)
	}

	changed := intake.WithFrameworkDefault(catalog, "python")

	if frameworkSlotDefault(changed) != "python" {
		t.Errorf("expected the python default, got %q", frameworkSlotDefault(changed))
	}
	if frameworkSlotDefault(catalog) != "typescript" {
		t.Errorf("the given catalog was changed: default %q", frameworkSlotDefault(catalog))
	}
	for index, slot := range changed.Slots {
		if slot.ID != intakemodels.FrameworkSlot && slot.Default != catalog.Slots[index].Default {
			t.Errorf("slot %s changed its default to %q", slot.ID, slot.Default)
		}
	}
}

func TestWithFrameworkDefaultKeepsTheCatalogForAnUnknownFramework(t *testing.T) {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("could not load the embedded catalog: %v", err)
	}

	for _, framework := range []string{"", "cobol", "Python"} {
		changed := intake.WithFrameworkDefault(catalog, framework)

		if frameworkSlotDefault(changed) != "typescript" {
			t.Errorf("%q: expected the typescript default, got %q", framework, frameworkSlotDefault(changed))
		}
	}
}

func TestSlotEngineTakesTheSavedFrameworkWhenTheDefaultIsUsed(t *testing.T) {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("could not load the embedded catalog: %v", err)
	}
	engine := intake.NewSlotEngine(intake.WithFrameworkDefault(catalog, "n8n"))
	intent := &intakemodels.IntentContract{Goal: "draft a mail every hour"}

	_, err = engine.AssumeDefaults(intent, engine.OpenSlots(intent, nil))

	framework, frameworkErr := intake.FrameworkOf(intent)
	if err != nil || frameworkErr != nil || framework != "n8n" {
		t.Fatalf("errors = %v, %v, framework = %q; want n8n", err, frameworkErr, framework)
	}
}

// frameworkSlotDefault is the default of the catalog's framework slot.
func frameworkSlotDefault(catalog intakemodels.IntentSlotCatalog) string {
	for _, slot := range catalog.Slots {
		if slot.ID == intakemodels.FrameworkSlot {
			return slot.Default
		}
	}
	return ""
}
