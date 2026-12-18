package intake_test

import (
	"strings"
	"testing"

	"harness_cli/internal/services/shared"
)

// T5 (S07-067, 070, 071, 075): intake prompts stay under 4000 tokens and have the task first and last.
func TestSlice30IntakePromptsStayWithinLimit(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, err := harness.runIntake(intakeTestRequest())
	if err != nil {
		t.Fatalf("RunIntake: %v", err)
	}
	if len(harness.core.requests) == 0 {
		t.Fatal("expected intake requests")
	}
	for index, request := range harness.core.requests {
		tokens := shared.EstimatePromptTokens(request.Prompt)
		if tokens > shared.PromptTokenLimitIntake {
			t.Errorf("intake request %d has %d tokens, over %d", index, tokens, shared.PromptTokenLimitIntake)
		}
		lines := strings.Split(strings.TrimSpace(request.Prompt), "\n")
		if !strings.HasPrefix(lines[0], "TASK: ") || !strings.HasPrefix(lines[len(lines)-1], "TASK: ") {
			t.Errorf("intake request %d must start and end with TASK, got %q / %q", index, lines[0], lines[len(lines)-1])
		}
	}
}
