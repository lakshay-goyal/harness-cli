package research_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/sharedmodels"
)

// T1: a real research facet call sends the level for the number and names the card framework.
func TestResearchFacetCallsSendTheThinkingLevelForTheNumber(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.phase.difficulty = &sharedmodels.ComplexityScore{Number: 5}
	_, err := fixture.service().RunFacets(context.Background(), researchFacetSignedIntent())
	if err != nil {
		t.Fatalf("RunFacets: %v", err)
	}
	for index := range fixture.core.requests {
		request := fixture.core.requests[index]
		if request.ThinkingLevel != "medium" {
			t.Errorf("research question at number 5 must send medium, got %q", request.ThinkingLevel)
		}
	}
}

// T1/T9: the gap analysis call sends plan_design level for the saved number and starts with its task card.
func TestGapAnalysisCallSendsTheThinkingLevelForTheNumber(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.seedVerifiedClaims(t, "C1", "C2")
	if err := harness.phaseService.SetDifficulty(sharedmodels.ComplexityScore{Number: 4, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("set difficulty: %v", err)
	}
	_, err := harness.analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(harness.core.requests) == 0 || harness.core.requests[0].ThinkingLevel != "high" {
		t.Fatalf("gap analysis at number 4 must send high, got %+v", harness.core.requests)
	}
}
