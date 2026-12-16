package buildcommands_test

import (
	"strings"
	"testing"

	buildcommands "harness_cli/internal/cli/buildcommands"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/sharedmodels"
)

// T6: forge build shows a node and a build whose model has no known price as unknown, with their tokens.
func TestBuildCommandShowsAnUnknownCost(t *testing.T) {
	buildResult := buildCommandSuccessResult()
	buildResult.Nodes[1].CostUSD = 0
	buildResult.Nodes[1].UnknownCostTokens = 700
	buildResult.CostUSD = 0.31
	buildResult.UnknownCostTokens = 700
	buildService := &buildCommandFakeService{result: buildResult}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

	for _, expected := range []string{"1 run  unknown (700 tokens)", "Builder cost this run: $0.31 + unknown (700 tokens)"} {
		if !strings.Contains(result.Stdout, expected) {
			t.Errorf("expected %q in\n%s", expected, result.Stdout)
		}
	}
}

// D51: a build cost with a list price in it says so, and a cost that is unknown without any counted token is never $0.00.
func TestBuildCommandMarksAnEstimateAndAnUnknownCostWithoutTokens(t *testing.T) {
	testCases := []struct {
		name     string
		costUSD  float64
		quality  sharedmodels.CostQuality
		expected string
	}{
		{name: "estimate", costUSD: 0.31, quality: sharedmodels.CostQuality{CostIsEstimate: true}, expected: "Builder cost this run: $0.31 (estimate) · "},
		{name: "unknown without tokens", quality: sharedmodels.CostQuality{HasUnknownCost: true}, expected: "Builder cost this run: unknown · "},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buildResult := buildCommandSuccessResult()
			buildResult.CostUSD = testCase.costUSD
			buildResult.CostQuality = testCase.quality

			result := clitest.RunCommand(t, buildcommands.NewBuildCommand(&buildCommandFakeService{result: buildResult}), "")

			if !strings.Contains(result.Stdout, testCase.expected) {
				t.Errorf("expected %q in\n%s", testCase.expected, result.Stdout)
			}
		})
	}
}
