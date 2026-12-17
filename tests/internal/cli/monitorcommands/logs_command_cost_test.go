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

// D40: forge logs marks a list price as an estimate, and shows the known dollars next to the tokens without a price.
func TestLogsCommandMarksAPricedSpanAsAnEstimate(t *testing.T) {
	testCases := []struct {
		name, costSource, expected string
	}{
		{name: "every model has a price", costSource: types.CostSourceOpenRouterListPrice, expected: "draft ok 1840ms $0.0400 (estimate)\n"},
		{name: "one model has no price", costSource: types.CostSourceUnknown, expected: "draft ok 1840ms $0.0400 (estimate) + unknown (300 tokens)\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			runLog := deployCommandRunLog()
			runLog.Spans[0].CostUSD = 0.04
			runLog.Spans[0].CostSource = testCase.costSource
			runLog.Spans[0].Tokens = 300

			result := clitest.RunCommand(t, monitorcommands.NewLogsCommand(&deployCommandFakeRunQueryService{runLog: runLog}), "", deployCommandRunID)

			if !strings.Contains(result.Stdout, testCase.expected) {
				t.Errorf("expected %q, got\n%s", testCase.expected, result.Stdout)
			}
		})
	}
}

// V03: a very small span is not shown as $0.0000.
func TestLogsCommandNeverShowsASmallSpanAsZero(t *testing.T) {
	runLog := deployCommandRunLog()
	runLog.Spans[0].CostUSD = 0.00004
	runLog.Spans[0].CostSource = types.CostSourceOpenRouterListPrice

	result := clitest.RunCommand(t, monitorcommands.NewLogsCommand(&deployCommandFakeRunQueryService{runLog: runLog}), "", deployCommandRunID)

	if !strings.Contains(result.Stdout, "draft ok 1840ms <$0.0001 (estimate)\n") {
		t.Errorf("expected <$0.0001, got\n%s", result.Stdout)
	}
}
