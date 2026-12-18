package intake_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
)

// Fix 1: over-limit intake prompt drops whole blocks and logs; no cut JSON reaches the model.
func TestSlice30FixIntakePromptDropsBlockAndLogs(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	huge := strings.Repeat("very long slot question ", 3000)
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{
		ID: "huge", Question: huge, Default: "x", Leverage: 90, Required: true,
	})
	_, _ = harness.runIntake(intakeTestRequest())
	if len(harness.core.requests) == 0 {
		t.Fatal("expected an intake request")
	}
	foundUnder := false
	for _, request := range harness.core.requests {
		if shared.EstimatePromptTokens(request.Prompt) <= shared.PromptTokenLimitIntake {
			foundUnder = true
		}
		if strings.Contains(request.Prompt, "<forge_data>") && !strings.Contains(request.Prompt, "</forge_data>") {
			t.Error("intake data JSON was cut in the middle")
		}
	}
	if !foundUnder {
		t.Errorf("no intake prompt under %d tokens; log=%s", shared.PromptTokenLimitIntake, harness.logOutput.String())
	}
	if !strings.Contains(harness.logOutput.String(), "dropped block") {
		t.Errorf("expected dropped block logged, got %q", harness.logOutput.String())
	}
}
