package buildcommands_test

import (
	"strings"
	"testing"

	buildcommands "harness_cli/internal/cli/buildcommands"
	"harness_cli/internal/cli/clitest"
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
