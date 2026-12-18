package intake_test

import (
	"strings"
	"testing"
)

// Round 2 minor: task rules are instructions outside the forge-data warning block.
func TestSlice30Round2IntakeTaskRulesStayOutsideDataBlock(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	if _, err := harness.runIntake(intakeTestRequest()); err != nil {
		t.Fatalf("RunIntake: %v", err)
	}
	if len(harness.core.requests) == 0 {
		t.Fatal("expected intake requests")
	}
	foundRules := false
	for _, request := range harness.core.requests {
		if strings.Contains(request.Prompt, `<forge-data name="task_rules">`) {
			t.Errorf("task rules must not be inside forge-data (data not instructions): %q", request.Prompt)
		}
		if strings.Contains(request.Prompt, `<rules name="task_rules">`) {
			foundRules = true
		}
	}
	if !foundRules {
		t.Error("expected task rules outside data as <rules name=\"task_rules\">")
	}
}
