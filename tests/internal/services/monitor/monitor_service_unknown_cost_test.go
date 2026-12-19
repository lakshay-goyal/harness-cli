package monitor_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	monitor "harness_cli/internal/services/monitor"
)

// monitorUnknownCostSpan is a span whose cost has no price: cost_source unknown, the tokens it used, cost 0.
func monitorUnknownCostSpan(runID string, tokens int) deploymodels.TraceSpan {
	span := monitorTestSpan(runID, "draft", "null", 0)
	span.CostSource = "unknown"
	span.Tokens = tokens
	return span
}

// monitorUnknownCostCheck runs the monitor on one run this month with one unknown-cost span and returns llm_cost.
// The budget of the test intent is $15.00 a month; the highest known price is $20 per million tokens, so the
// token limit is 750000.
func monitorUnknownCostCheck(t *testing.T, tokens int, highestPricePerMillionUSD float64) monitormodels.MonitorCheck {
	t.Helper()
	harness := newMonitorTestHarness(t)
	harness.saveDeployment(t, deploymodels.DeploymentStatusLive, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	harness.addRun(monitorTestRun("run-nov-a", deploymodels.RunStatusSucceeded, time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), monitorTestRunDuration, ""),
		monitorUnknownCostSpan("run-nov-a", tokens))
	settings := monitorTestSettings()
	settings.HighestPricePerMillionUSD = highestPricePerMillionUSD
	service, err := monitor.NewMonitorService(harness.dependencies(t), settings, monitor.DefaultMonitorThresholds())
	if err != nil {
		t.Fatalf("expected the monitor service to build, got %v", err)
	}

	report, err := service.CheckMonitors(context.Background())

	// A tripped check comes back as the report together with ErrMonitorTripped (T16); any other error is a failure.
	var trippedError *monitorerrors.ErrMonitorTripped
	if err != nil && !errors.As(err, &trippedError) {
		t.Fatalf("expected a report, got %v", err)
	}
	return monitorCheckByName(t, report, monitormodels.MonitorCheckLLMCost)
}

// T7: unknown cost over the token limit (budget / highest known price per token) trips llm_cost.
func TestCheckMonitorsTripsWhenUnknownCostTokensPassTheTokenLimit(t *testing.T) {
	costCheck := monitorUnknownCostCheck(t, 800000, 20)

	if costCheck.Status != monitormodels.MonitorStatusTripped || !strings.Contains(costCheck.Value, "unknown (800000 tokens)") {
		t.Errorf("expected tripped and unknown (800000 tokens), got %+v", costCheck)
	}
}

// T7: unknown cost under the token limit does not alert, and the tokens are still shown.
func TestCheckMonitorsDoesNotTripWhenUnknownCostTokensAreUnderTheTokenLimit(t *testing.T) {
	costCheck := monitorUnknownCostCheck(t, 100000, 20)

	if costCheck.Status != monitormodels.MonitorStatusOK || !strings.Contains(costCheck.Value, "unknown (100000 tokens)") {
		t.Errorf("expected ok and unknown (100000 tokens), got %+v", costCheck)
	}
	if strings.Contains(costCheck.Value, "$0.00") {
		t.Errorf("a spend that is not known must not be shown as $0.00, got %q", costCheck.Value)
	}
}

// T7: unknown cost is never counted as free. Without any known price there is no token limit, so the check is unknown, not ok.
func TestCheckMonitorsIsUnknownWhenThereIsNoPriceToMakeATokenLimit(t *testing.T) {
	costCheck := monitorUnknownCostCheck(t, 100000, 0)

	if costCheck.Status != monitormodels.MonitorStatusUnknown || !strings.Contains(costCheck.Value+costCheck.Message, "unknown (100000 tokens)") {
		t.Errorf("expected unknown status naming 100000 tokens, got %+v", costCheck)
	}
}

// T7: a span with a blank cost_source (an old span) is counted by its cost_usd as before.
func TestCheckMonitorsStillCountsOldSpansByTheirCost(t *testing.T) {
	harness := newMonitorTestHarness(t)
	harness.saveDeployment(t, deploymodels.DeploymentStatusLive, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	harness.addRun(monitorTestRun("run-nov-a", deploymodels.RunStatusSucceeded, time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), monitorTestRunDuration, ""),
		monitorTestSpan("run-nov-a", "draft", "null", 16))
	settings := monitorTestSettings()
	settings.HighestPricePerMillionUSD = 20
	service, err := monitor.NewMonitorService(harness.dependencies(t), settings, monitor.DefaultMonitorThresholds())
	if err != nil {
		t.Fatalf("expected the monitor service to build, got %v", err)
	}

	report, err := service.CheckMonitors(context.Background())

	costCheck := monitorCheckByName(t, report, monitormodels.MonitorCheckLLMCost)
	var trippedError *monitorerrors.ErrMonitorTripped
	if !errors.As(err, &trippedError) || costCheck.Status != monitormodels.MonitorStatusTripped {
		t.Errorf("expected tripped on $16 of $15, got %+v (%v)", costCheck, err)
	}
}
