package monitor_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/designrepositories"
	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// monitorEdgeCostCheck runs the monitor on one run of this month with the given spans and returns llm_cost.
// The budget is $15.00 a month, the dearest price of the list is $20 per million tokens (token limit 750000).
// withAISpec saves a spec with one llm node.
func monitorEdgeCostCheck(t *testing.T, withAISpec bool, spans ...deploymodels.TraceSpan) monitormodels.MonitorCheck {
	t.Helper()
	harness := newMonitorTestHarness(t)
	harness.saveDeployment(t, deploymodels.DeploymentStatusLive, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	harness.modelPrices = testutil.FakeModelPrices{
		monitorCheapModel: {Model: monitorCheapModel, InputPerMillionUSD: 1, OutputPerMillionUSD: 2, Source: types.CostSourceOpenRouterListPrice},
	}
	if withAISpec {
		spec := &designmodels.WorkflowSpec{ID: "x-posting", Nodes: []designmodels.SpecNode{{ID: "draft", Kind: designmodels.NodeKindLLM, Model: monitorCheapModel}}}
		if err := designrepositories.NewSpecRepository(harness.store).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
			t.Fatalf("arrange the spec: %v", err)
		}
	}
	harness.addRun(monitorTestRun("run-nov-a", deploymodels.RunStatusSucceeded, time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), monitorTestRunDuration, ""), spans...)
	settings := monitorTestSettings()
	settings.HighestPricePerMillionUSD = 20
	service, err := monitor.NewMonitorService(harness.dependencies(t), settings, monitor.DefaultMonitorThresholds())
	if err != nil {
		t.Fatalf("expected the monitor service to build, got %v", err)
	}
	report, err := service.CheckMonitors(context.Background())
	var trippedError *monitorerrors.ErrMonitorTripped
	if err != nil && !errors.As(err, &trippedError) {
		t.Fatalf("expected a report, got %v", err)
	}
	return monitorCheckByName(t, report, monitormodels.MonitorCheckLLMCost)
}

// D73: a run of a product with AI steps and no priced span is unknown, never "$0.00 of $15.00" and ok.
func TestCheckMonitorsIsUnknownForARunWithAISpecAndNoPricedSpan(t *testing.T) {
	costCheck := monitorEdgeCostCheck(t, true, monitorTestSpan("run-nov-a", "draft", "null", 0))

	if costCheck.Status != monitormodels.MonitorStatusUnknown {
		t.Errorf("expected unknown for a run without a priced span, got %+v", costCheck)
	}
	if strings.Contains(costCheck.Value, "$0.00") && !strings.Contains(costCheck.Value, "unknown") {
		t.Errorf("a spend nobody knows must not read as $0.00, got %q", costCheck.Value)
	}
}

// D73: a product without AI steps that spends nothing is still fine.
func TestCheckMonitorsStaysOkForARunWithoutAISteps(t *testing.T) {
	actionNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindAction}
	costCheck := answerCheck(t, answerCase{spec: specReadable, nodes: []designmodels.SpecNode{actionNode}, runs: []answerRun{
		{deploymodels.RunStatusSucceeded, []deploymodels.TraceSpan{monitorTestSpan("", "draft", "null", 0)}},
	}})

	if costCheck.Status != monitormodels.MonitorStatusOK {
		t.Errorf("expected ok without AI steps, got %+v", costCheck)
	}
}

// D73: a run with a priced span is not unknown.
func TestCheckMonitorsStaysOkForARunWithAPricedSpan(t *testing.T) {
	costCheck := monitorEdgeCostCheck(t, true, monitorTestSpan("run-nov-a", "draft", "null", 0.5))

	if costCheck.Status != monitormodels.MonitorStatusOK {
		t.Errorf("expected ok with a priced span, got %+v", costCheck)
	}
}

// D74 (M1): known dollars and unpriced tokens add up as shares of the limit: 10/15 + 450000/750000 is above 1.
func TestCheckMonitorsAddsTheKnownShareAndTheUnpricedTokenShare(t *testing.T) {
	knownSpan := monitorTestSpan("run-nov-a", "draft", "null", 10)
	unknownSpan := monitorUnknownCostSpan("run-nov-a", 450000)

	costCheck := monitorEdgeCostCheck(t, false, knownSpan, unknownSpan)

	if costCheck.Status != monitormodels.MonitorStatusTripped {
		t.Errorf("expected tripped when the two shares add up above 1, got %+v", costCheck)
	}
}

// D74 (M1): two shares that add up below 1 do not trip.
func TestCheckMonitorsDoesNotTripWhenTheTwoSharesStayBelowOne(t *testing.T) {
	knownSpan := monitorTestSpan("run-nov-a", "draft", "null", 3)
	unknownSpan := monitorUnknownCostSpan("run-nov-a", 300000)

	costCheck := monitorEdgeCostCheck(t, false, knownSpan, unknownSpan)

	if costCheck.Status == monitormodels.MonitorStatusTripped {
		t.Errorf("expected no trip at 0.2 + 0.4, got %+v", costCheck)
	}
}

// M4: a call without tokens next to an unpriced call with tokens keeps the unknown mark.
func TestCheckMonitorsKeepsACallWithoutTokensNextToAnUnpricedCall(t *testing.T) {
	span := monitorUnknownCostSpan("run-nov-a", 1000)
	span.ModelCalls = []deploymodels.ModelCall{{Model: monitorUnpricedModel, InputTokens: 1000}, {Model: monitorCheapModel}}

	costCheck := monitorEdgeCostCheck(t, false, span)

	if costCheck.Status != monitormodels.MonitorStatusUnknown {
		t.Errorf("expected unknown because one call has no token count, got %+v", costCheck)
	}
}
