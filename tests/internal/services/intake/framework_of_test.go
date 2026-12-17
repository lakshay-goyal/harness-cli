package intake_test

import (
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// intentWithTarget is an intent whose signed target names the framework; slotValue is the old assumption.
func intentWithTarget(targetFramework string, slotValue string) *intakemodels.IntentContract {
	intent := &intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: targetFramework}}
	if slotValue != "" {
		intent.Assumptions = []intakemodels.Assumption{{Slot: intakemodels.FrameworkSlot, Value: slotValue}}
	}
	return intent
}

// T7 (S01-021, 022): FrameworkOf reads the target first and refuses a missing or unknown framework.
func TestFrameworkOfReadsTheTargetFirstAndRefusesUnknownNames(t *testing.T) {
	testCases := []struct {
		name      string
		intent    *intakemodels.IntentContract
		want      string
		wantError bool
	}{
		{name: "target wins over the slot", intent: intentWithTarget("python", "n8n"), want: "python"},
		{name: "target is trimmed and lower-cased", intent: intentWithTarget(" CrewAI ", ""), want: "crewai"},
		{name: "unknown target", intent: intentWithTarget("cobol", "python"), wantError: true},
		{name: "blank target", intent: intentWithTarget("  ", ""), wantError: true},
		{name: "no intent", intent: nil, wantError: true},
		{name: "old intent with a slot value", intent: intentWithFramework("crewai"), want: "crewai"},
		{name: "old intent with an unknown slot value", intent: intentWithFramework("cobol"), wantError: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			framework, err := intake.FrameworkOf(testCase.intent)

			if testCase.wantError {
				if err == nil {
					t.Fatalf("framework = %q, want an error", framework)
				}
				return
			}
			if err != nil || framework != testCase.want {
				t.Errorf("framework = %q, err = %v; want %q", framework, err, testCase.want)
			}
		})
	}
}

// T7 (S01-021): an old intent without target and without an answer means TypeScript, and is not an error.
func TestFrameworkOfMeansTypeScriptOnlyForAnOldIntentWithoutTarget(t *testing.T) {
	framework, err := intake.FrameworkOf(&intakemodels.IntentContract{})

	if err != nil || framework != "typescript" {
		t.Errorf("framework = %q, err = %v; want typescript", framework, err)
	}
}

// T7: the error for an unknown target names the six frameworks the user can use.
func TestFrameworkOfListsTheSixNamesWhenTheTargetIsUnknown(t *testing.T) {
	_, err := intake.FrameworkOf(intentWithTarget("cobol", ""))

	if err == nil {
		t.Fatal("want an error")
	}
	for _, name := range intakemodels.FrameworkOptions() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not list %q", err.Error(), name)
		}
	}
}
