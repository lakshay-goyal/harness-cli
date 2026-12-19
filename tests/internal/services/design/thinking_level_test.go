package design_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/sharedmodels"
)

// T1: the real design call sites send the fixed table level for the saved number.
func TestDesignCallsSendTheThinkingLevelForTheNumber(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.phaseService.difficulty = &sharedmodels.ComplexityScore{Number: 4}
	_, err := harness.newService().ProposeVariants(context.Background(), 2)
	if err != nil {
		t.Fatalf("ProposeVariants: %v", err)
	}
	if len(harness.coreAdapter.requests) == 0 {
		t.Fatalf("expected design requests")
	}
	for _, request := range harness.coreAdapter.requests {
		if request.ThinkingLevel != "high" {
			t.Errorf("design plan at number 4 must send high, got %q in %s", request.ThinkingLevel, request.RunID)
		}
	}
}
