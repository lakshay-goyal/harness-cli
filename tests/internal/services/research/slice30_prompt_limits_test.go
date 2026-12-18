package research_test

import (
	"strings"
	"testing"

	"harness_cli/internal/services/shared"
)

// T5 (S07-067, 070, 071, 075): research prompts stay under the design limit and have the task first and last.
func TestSlice30ResearchPromptsStayWithinLimit(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	if _, err := fixture.runFacets(); err != nil {
		t.Fatalf("runFacets: %v", err)
	}
	for index := range researchFacetTestOrder() {
		prompt := fixture.core.requests[index].Prompt
		tokens := shared.EstimatePromptTokens(prompt)
		if tokens > shared.PromptTokenLimitDesign {
			t.Errorf("research request %d has %d tokens, over %d", index, tokens, shared.PromptTokenLimitDesign)
		}
		lines := strings.Split(strings.TrimSpace(prompt), "\n")
		if !strings.HasPrefix(lines[0], "TASK: ") || !strings.HasPrefix(lines[len(lines)-1], "TASK: ") {
			t.Errorf("research request %d must start and end with TASK, got %q / %q", index, lines[0], lines[len(lines)-1])
		}
	}
}
