package monitorcommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/cli/clitest"
	monitorcommands "harness_cli/internal/cli/monitorcommands"
	"harness_cli/internal/types"
)

// T6: forge logs shows the tokens of a model call without a known price in the place of the dollars.
func TestLogsCommandShowsAnUnknownSpanCost(t *testing.T) {
	runLog := deployCommandRunLog()
	runLog.Spans[0].CostUSD = 0
	runLog.Spans[0].CostSource = types.CostSourceUnknown
	runLog.Spans[0].Tokens = 1200

	result := clitest.RunCommand(t, monitorcommands.NewLogsCommand(&deployCommandFakeRunQueryService{runLog: runLog}), "", deployCommandRunID)

	if !strings.Contains(result.Stdout, "draft ok 1840ms unknown (1200 tokens)") {
		t.Errorf("expected the unknown cost of the draft span, got\n%s", result.Stdout)
	}
}
