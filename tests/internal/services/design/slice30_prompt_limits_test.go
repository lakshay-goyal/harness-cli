package design_test

import (
	"strings"
	"testing"

	"harness_cli/internal/services/shared"
)

// T5 (S07-067, 070, 071, 075): design prompts stay under 15000 tokens and have the task first and last.
func TestSlice30DesignPromptsStayWithinLimit(t *testing.T) {
	harness := newDesignTestHarness(t)
	_, err := harness.newService().ProposeVariants(t.Context(), 2)
	if err != nil {
		t.Fatalf("ProposeVariants: %v", err)
	}
	if len(harness.coreAdapter.requests) == 0 {
		t.Fatal("expected design requests")
	}
	for index, request := range harness.coreAdapter.requests {
		tokens := shared.EstimatePromptTokens(request.Prompt)
		if tokens > shared.PromptTokenLimitDesign {
			t.Errorf("design request %d has %d tokens, over %d", index, tokens, shared.PromptTokenLimitDesign)
		}
		lines := strings.Split(strings.TrimSpace(request.Prompt), "\n")
		if !strings.HasPrefix(lines[0], "TASK: ") || !strings.HasPrefix(lines[len(lines)-1], "TASK: ") {
			t.Errorf("design request %d must start and end with TASK, got %q / %q", index, lines[0], lines[len(lines)-1])
		}
	}
}
