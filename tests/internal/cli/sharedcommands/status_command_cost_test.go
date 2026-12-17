package sharedcommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
)

// T2, T6: forge status shows tokens without a price, and the cost of an older Forge on a line of its own.
func TestStatusShowsUnknownAndLegacyBuildCostApart(t *testing.T) {
	fileStore := newStatusTestStore(t)
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	state, err := projectRepository.FindProjectState()
	if err != nil {
		t.Fatalf("find state: %v", err)
	}
	state.LegacyBuildCostUSD = 0.42
	state.UnknownCostTokens = 2000
	if err := projectRepository.SaveProjectState(state); err != nil {
		t.Fatalf("save state: %v", err)
	}

	result := runStatus(t, fileStore)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d (%s)", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "\nBuild cost: unknown (2000 tokens)\nLegacy build cost: $0.42 ") {
		t.Errorf("expected the unknown cost, then the legacy cost, got\n%s", result.Stdout)
	}
	if strings.Contains(result.Stdout, "$0.00") {
		t.Errorf("an unknown cost must not be shown as $0.00, got\n%s", result.Stdout)
	}
}

// D51: a run that a budget stopped before any token was counted has an unknown cost, never $0.00; a list price is marked.
func TestStatusMarksAnEstimateAndAnUnknownCostWithoutTokens(t *testing.T) {
	testCases := []struct {
		name     string
		costUSD  float64
		quality  sharedmodels.CostQuality
		expected string
	}{
		{name: "unknown without tokens", quality: sharedmodels.CostQuality{HasUnknownCost: true}, expected: "\nBuild cost: unknown\n"},
		{name: "estimate", costUSD: 1.25, quality: sharedmodels.CostQuality{CostIsEstimate: true}, expected: "\nBuild cost: $1.25 (estimate)\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newStatusTestStore(t)
			projectRepository := sharedrepositories.NewProjectRepository(fileStore)
			state, err := projectRepository.FindProjectState()
			if err != nil {
				t.Fatalf("find state: %v", err)
			}
			state.BuildCostUSD = testCase.costUSD
			state.CostQuality = testCase.quality
			if err := projectRepository.SaveProjectState(state); err != nil {
				t.Fatalf("save state: %v", err)
			}

			result := runStatus(t, fileStore)

			if !strings.Contains(result.Stdout, testCase.expected) || strings.Contains(result.Stdout, "$0.00") {
				t.Errorf("expected %q and no $0.00, got\n%s", testCase.expected, result.Stdout)
			}
		})
	}
}
