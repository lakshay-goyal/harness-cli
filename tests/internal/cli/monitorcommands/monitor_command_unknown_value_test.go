package monitorcommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/cli/monitorcommands"
	"harness_cli/internal/models/monitormodels"
)

// T02: an unknown check with a value prints the value and the message, so the known dollars are visible in the text.
func TestMonitorCommandPrintsTheValueAndTheMessageOfAnUnknownCheck(t *testing.T) {
	report := monitorCommandReport()
	report.Checks[0] = monitormodels.MonitorCheck{
		Name: monitormodels.MonitorCheckLLMCost, Status: monitormodels.MonitorStatusUnknown, Threshold: "<= $15.00",
		Value: "$4.00 of $15.00 + unknown (the cost of a run is not known)", Message: "the cost of a run cannot be told",
	}
	monitorService := &monitorCommandFakeService{report: report}

	result := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(monitorService), "")

	if !strings.Contains(result.Stdout, "$4.00 of $15.00") || !strings.Contains(result.Stdout, "the cost of a run cannot be told") {
		t.Errorf("expected the known dollars and the message in the text, got %q", result.Stdout)
	}
}
