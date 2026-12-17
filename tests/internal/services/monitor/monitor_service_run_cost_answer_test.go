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

// What the spec of the test project looks like.
const (
	specMissing    = "missing"
	specUnreadable = "unreadable"
	specReadable   = "readable"
)

// answerRun is one run of the month and its spans.
type answerRun struct {
	status string
	spans  []deploymodels.TraceSpan
}

// answerCase is one month of a product.
type answerCase struct {
	name     string
	spec     string
	nodes    []designmodels.SpecNode
	runs     []answerRun
	expected string // the status of llm_cost
}

// answerSpan is a span of a node. cost is its known dollars; source is its cost source ("" for none).
func answerSpan(nodeID string, status string, cost float64, source string) deploymodels.TraceSpan {
	span := monitorTestSpan("", nodeID, "null", cost)
	span.Status = status
	span.CostSource = source
	return span
}

// answerCheck runs the monitor on the case and returns llm_cost. The budget is $15.00.
func answerCheck(t *testing.T, testCase answerCase) monitormodels.MonitorCheck {
	t.Helper()
	harness := newMonitorTestHarness(t)
	harness.saveDeployment(t, deploymodels.DeploymentStatusLive, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	harness.modelPrices = testutil.FakeModelPrices{
		monitorCheapModel: {Model: monitorCheapModel, InputPerMillionUSD: 1, OutputPerMillionUSD: 2, Source: types.CostSourceOpenRouterListPrice},
	}
	switch testCase.spec {
	case specReadable:
		spec := &designmodels.WorkflowSpec{ID: "x-posting", Nodes: testCase.nodes}
		if err := designrepositories.NewSpecRepository(harness.store).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
			t.Fatalf("arrange the spec: %v", err)
		}
	case specUnreadable:
		if err := harness.store.WriteFile(designmodels.DefaultSpecPath, []byte("id: [broken\n\t:::")); err != nil {
			t.Fatalf("arrange the spec: %v", err)
		}
	}
	for index, run := range testCase.runs {
		runID := "run-nov-" + string(rune('a'+index))
		spans := []deploymodels.TraceSpan{}
		for _, span := range run.spans {
			span.RunID = runID
			spans = append(spans, span)
		}
		started := time.Date(2026, 11, 2+index, 9, 0, 0, 0, time.UTC)
		harness.addRun(monitorTestRun(runID, run.status, started, monitorTestRunDuration, ""), spans...)
	}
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

// R01, R02: one answer per run: no AI step ran (a real $0), priced, or unknown.
func TestCheckMonitorsAnswersOncePerRunWhetherItsCostIsKnown(t *testing.T) {
	llmNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: monitorCheapModel}
	blankModelNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}
	agentNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindAgent}
	branchNode := designmodels.SpecNode{ID: "pick", Kind: designmodels.NodeKindBranch}
	actionNode := designmodels.SpecNode{ID: "publish", Kind: designmodels.NodeKindAction}
	ok, unknown := monitormodels.MonitorStatusOK, monitormodels.MonitorStatusUnknown
	succeeded, failed, running := deploymodels.RunStatusSucceeded, deploymodels.RunStatusFailed, deploymodels.RunStatusRunning
	pricedRun := answerRun{succeeded, []deploymodels.TraceSpan{answerSpan("pick", "ok", 0, ""), answerSpan("draft", "ok", 0.5, types.CostSourceOpenRouterListPrice)}}
	testCases := []answerCase{
		{name: "AI step priced", spec: specReadable, nodes: []designmodels.SpecNode{llmNode}, runs: []answerRun{pricedRun}, expected: ok},
		{name: "AI step skipped by a branch", spec: specReadable, nodes: []designmodels.SpecNode{branchNode, llmNode},
			runs: []answerRun{{succeeded, []deploymodels.TraceSpan{answerSpan("pick", "ok", 0, ""), answerSpan("draft", "skipped", 0, "")}}}, expected: ok},
		{name: "run in progress", spec: specReadable, nodes: []designmodels.SpecNode{branchNode, llmNode},
			runs: []answerRun{{running, []deploymodels.TraceSpan{answerSpan("pick", "ok", 0, "")}}}, expected: ok},
		{name: "run failed before the AI step", spec: specReadable, nodes: []designmodels.SpecNode{actionNode, llmNode},
			runs: []answerRun{{failed, []deploymodels.TraceSpan{answerSpan("publish", "error", 0, "")}}}, expected: ok},
		{name: "AI step ran without a cost source", spec: specReadable, nodes: []designmodels.SpecNode{llmNode},
			runs: []answerRun{{succeeded, []deploymodels.TraceSpan{answerSpan("draft", "ok", 0, "")}}}, expected: unknown},
		{name: "finished run without a trace", spec: specReadable, nodes: []designmodels.SpecNode{llmNode},
			runs: []answerRun{{succeeded, nil}}, expected: unknown},
		{name: "AI step with a blank model, no cost source", spec: specReadable, nodes: []designmodels.SpecNode{blankModelNode},
			runs: []answerRun{{succeeded, []deploymodels.TraceSpan{answerSpan("draft", "ok", 0, "")}}}, expected: unknown},
		{name: "agent step without a cost source", spec: specReadable, nodes: []designmodels.SpecNode{agentNode},
			runs: []answerRun{{succeeded, []deploymodels.TraceSpan{answerSpan("draft", "ok", 0, "")}}}, expected: unknown},
		{name: "product without AI steps", spec: specReadable, nodes: []designmodels.SpecNode{actionNode},
			runs: []answerRun{{succeeded, []deploymodels.TraceSpan{answerSpan("publish", "ok", 0, "")}}}, expected: ok},
		{name: "spec missing", spec: specMissing, runs: []answerRun{{succeeded, []deploymodels.TraceSpan{answerSpan("draft", "ok", 0, "")}}}, expected: unknown},
		{name: "spec unreadable", spec: specUnreadable, runs: []answerRun{{succeeded, []deploymodels.TraceSpan{answerSpan("draft", "ok", 0, "")}}}, expected: unknown},
		{name: "running run without any span", spec: specReadable, nodes: []designmodels.SpecNode{llmNode}, runs: []answerRun{{running, nil}}, expected: ok},
		{name: "failed run without any span", spec: specReadable, nodes: []designmodels.SpecNode{llmNode}, runs: []answerRun{{failed, nil}}, expected: unknown},
		{name: "product without AI steps and without a trace", spec: specReadable, nodes: []designmodels.SpecNode{actionNode}, runs: []answerRun{{succeeded, nil}}, expected: ok},
		{name: "month of priced, skipped and in-progress runs", spec: specReadable, nodes: []designmodels.SpecNode{branchNode, llmNode}, runs: []answerRun{
			pricedRun,
			{succeeded, []deploymodels.TraceSpan{answerSpan("pick", "ok", 0, ""), answerSpan("draft", "skipped", 0, "")}},
			{running, []deploymodels.TraceSpan{answerSpan("pick", "ok", 0, "")}},
		}, expected: ok},
		{name: "month with one finished run without a trace", spec: specReadable, nodes: []designmodels.SpecNode{llmNode}, runs: []answerRun{
			pricedRun, {succeeded, nil},
		}, expected: unknown},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			costCheck := answerCheck(t, testCase)

			if costCheck.Status != testCase.expected {
				t.Errorf("expected %s, got %+v", testCase.expected, costCheck)
			}
			if testCase.expected == unknown && strings.Contains(costCheck.Value, "$0.00 of") && !strings.Contains(costCheck.Value, "unknown") {
				t.Errorf("an unknown spend must not read as $0.00, got %q", costCheck.Value)
			}
		})
	}
}

// R01: known dollars stay visible next to the unknown mark.
func TestCheckMonitorsShowsKnownDollarsNextToTheUnknownMark(t *testing.T) {
	llmNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: monitorCheapModel}
	costCheck := answerCheck(t, answerCase{spec: specReadable, nodes: []designmodels.SpecNode{llmNode}, runs: []answerRun{
		{deploymodels.RunStatusSucceeded, []deploymodels.TraceSpan{answerSpan("draft", "ok", 4, types.CostSourceOpenRouterListPrice)}},
		{deploymodels.RunStatusSucceeded, nil},
	}})

	if costCheck.Status != monitormodels.MonitorStatusUnknown || !strings.Contains(costCheck.Value, "$4.00 of $15.00") || !strings.Contains(costCheck.Value, "unknown") {
		t.Errorf("expected unknown with $4.00 of $15.00 still shown, got %+v", costCheck)
	}
}

// M11: the 80 percent warning looks at both shares: $9 of $15 is 0.6, and 240000 unpriced tokens of 750000 is 0.32.
func TestCheckMonitorsWarnsWhenBothSharesTogetherPassTheWarningFraction(t *testing.T) {
	known := monitorTestSpan("run-nov-a", "draft", "null", 9)
	costCheck := monitorEdgeCostCheck(t, false, known, monitorUnknownCostSpan("run-nov-a", 240000))

	if costCheck.Status != monitormodels.MonitorStatusWarn {
		t.Errorf("expected a warning at 0.92 of the limit, got %+v", costCheck)
	}
}
