package benchcommands_test

import (
	"strings"
	"testing"

	benchcommands "harness_cli/internal/cli/benchcommands"
	"harness_cli/internal/cli/clitest"
)

// T6: a scorecard with tokens of unknown price has no mean cost, and shows the cost of an older Forge apart.
func TestBenchScoreCommandShowsUnknownAndLegacyCost(t *testing.T) {
	scorecard := benchScoreCommandExampleScorecard()
	scorecard.Headline.TotalCostUSD = 2.4
	scorecard.Headline.UnknownCostTokens = 9000
	scorecard.Headline.LegacyCostUSD = 1.5
	fakeService := &benchScoreCommandFakeService{scorecard: scorecard}

	result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", "runs/run-1")

	if !strings.Contains(result.Stdout, "Cost: $2.40 + unknown (9000 tokens) total, unknown per task\nLegacy cost: $1.50 ") {
		t.Errorf("expected the unknown and the legacy cost, got\n%s", result.Stdout)
	}
}
