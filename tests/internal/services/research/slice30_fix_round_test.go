package research_test

import (
	"strings"
	"testing"

	"harness_cli/internal/services/shared"
)

// Fix 1: over-limit research prompt drops the whole intent_data block, logs it and stays under limit.
func TestSlice30FixResearchPromptDropsIntentDataAndLogs(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	intent := researchFacetSignedIntent()
	intent.Goal = strings.Repeat("very long research goal ", 6000)
	if _, err := fixture.service().RunFacets(t.Context(), intent); err != nil {
		t.Fatalf("RunFacets: %v", err)
	}
	for index := range researchFacetTestOrder() {
		prompt := fixture.core.requests[index].Prompt
		if tokens := shared.EstimatePromptTokens(prompt); tokens > shared.PromptTokenLimitResearch {
			t.Errorf("research prompt %d has %d tokens, over %d; snippet=%.200s ... %s", index, tokens, shared.PromptTokenLimitResearch, prompt, prompt[max(0, len(prompt)-200):])
		}
	}
	if !strings.Contains(fixture.logBuffer.String(), "dropped block") || !strings.Contains(fixture.logBuffer.String(), "intent_data") {
		t.Errorf("expected intent_data dropped and logged, got %s", fixture.logBuffer.String())
	}
}
