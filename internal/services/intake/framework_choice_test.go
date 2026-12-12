package intake

import (
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
)

func TestFrameworkOfReadsTheAnswerOrDefaultsToTypeScript(t *testing.T) {
	testCases := []struct {
		name   string
		intent *intakemodels.IntentContract
		want   string
	}{
		{name: "no intent", intent: nil, want: "typescript"},
		{name: "intent from before the question", intent: &intakemodels.IntentContract{}, want: "typescript"},
		{name: "blank answer", intent: intentWithFramework("  "), want: "typescript"},
		{name: "answer is trimmed and lower-cased", intent: intentWithFramework(" CrewAI "), want: "crewai"},
		{name: "unknown answer is kept for the caller to refuse", intent: intentWithFramework("cobol"), want: "cobol"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			framework := FrameworkOf(testCase.intent)

			if framework != testCase.want {
				t.Errorf("expected %q, got %q", testCase.want, framework)
			}
		})
	}
}

func TestFrameworkFamiliesMatchTheSlotOptions(t *testing.T) {
	catalog, err := LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		t.Fatalf("could not load the embedded catalog: %v", err)
	}
	frameworkOptions := []string{}
	for _, slot := range catalog.Slots {
		if slot.ID == intakemodels.FrameworkSlot {
			frameworkOptions = slot.Options
		}
	}
	if len(frameworkOptions) != len(KnownFrameworks()) {
		t.Fatalf("expected the slot options %v to match the known frameworks %v", frameworkOptions, KnownFrameworks())
	}
	for index, option := range frameworkOptions {
		if option != KnownFrameworks()[index] || !IsKnownFramework(option) {
			t.Errorf("option %d: %q is not the known framework %q", index, option, KnownFrameworks()[index])
		}
	}
	for _, framework := range KnownFrameworks() {
		wantPython := framework == "python" || framework == "crewai" || framework == "langgraph"
		if IsPythonFamilyFramework(framework) != wantPython {
			t.Errorf("%s: expected python family %v", framework, wantPython)
		}
	}
	if IsKnownFramework("cobol") {
		t.Errorf("expected cobol to be unknown")
	}
}

// intentWithFramework is an intent whose only assumption is the framework answer.
func intentWithFramework(value string) *intakemodels.IntentContract {
	return &intakemodels.IntentContract{Assumptions: []intakemodels.Assumption{{Slot: intakemodels.FrameworkSlot, Value: value}}}
}
