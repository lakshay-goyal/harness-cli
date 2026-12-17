package build_test

import (
	"strings"
	"testing"

	"harness_cli/internal/types"
)

// M6: the line "build finished" in the log keeps the cost marks of the build.
func TestBuildLogLineKeepsTheCostMarks(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.coreAdapter.costSource = types.CostSourceUnknown

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected a passing build, got %v", err)
	}
	if !result.HasUnknownCost {
		t.Fatalf("arrange: expected the result to have an unknown cost, got %+v", result.CostQuality)
	}
	if !strings.Contains(fixture.logOutput.String(), "has_unknown_cost=true") {
		t.Errorf("expected has_unknown_cost=true in the log, got %q", fixture.logOutput.String())
	}
}
