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

// The models of these tests. The dearest model of the whole list costs $180 per million tokens, as on OpenRouter.
const (
	monitorCheapModel       = "cheap/model"      // $1 in, $2 out
	monitorSpecModel        = "dearer/model"     // $4 in, $20 out
	monitorUnpricedModel    = "nobody/knows"     // no price
	monitorDearestListPrice = 180.0              // the highest price of the whole list
	monitorModelPriceRunID  = "run-nov-a"        // the only run of the month
	monitorLoginModel       = "login/own-model"  // $10 in, $10 out
	monitorRealModel        = "claude-haiku-5-5" // $1 in, $5 out; the short name tier:fast stands for it
)

// monitorModelPriceCase is one month of one run with one span.
type monitorModelPriceCase struct {
	modelCalls []deploymodels.ModelCall
	specModels []string // "" leaves the project without a spec
	// settingsModel is the model in the block settings of every step; "" gives steps without a block.
	settingsModel string
	loginModel    string
}

// monitorModelPriceCheck runs the monitor on the case and returns llm_cost. The budget is $15.00 a month.
func monitorModelPriceCheck(t *testing.T, testCase monitorModelPriceCase) monitormodels.MonitorCheck {
	t.Helper()
	harness := newMonitorTestHarness(t)
	harness.saveDeployment(t, deploymodels.DeploymentStatusLive, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	harness.modelPrices = testutil.FakeModelPrices{
		monitorCheapModel: {Model: monitorCheapModel, InputPerMillionUSD: 1, OutputPerMillionUSD: 2, Source: types.CostSourceOpenRouterListPrice},
		monitorSpecModel:  {Model: monitorSpecModel, InputPerMillionUSD: 4, OutputPerMillionUSD: 20, Source: types.CostSourceOpenRouterListPrice},
		monitorRealModel:  {Model: monitorRealModel, InputPerMillionUSD: 1, OutputPerMillionUSD: 5, Source: types.CostSourceOpenRouterListPrice},
		monitorLoginModel: {Model: monitorLoginModel, InputPerMillionUSD: 10, OutputPerMillionUSD: 10, Source: types.CostSourceOpenRouterListPrice},
	}
	if len(testCase.specModels) > 0 {
		spec := &designmodels.WorkflowSpec{ID: "x-posting"}
		for _, model := range testCase.specModels {
			node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: model}
			if testCase.settingsModel != "" {
				node.Block = "text.write"
				node.Settings = map[string]any{"prompt": "Write one line.", "model": testCase.settingsModel}
			}
			spec.Nodes = append(spec.Nodes, node)
		}
		if err := designrepositories.NewSpecRepository(harness.store).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
			t.Fatalf("arrange the spec: %v", err)
		}
	}
	span := monitorTestSpan(monitorModelPriceRunID, "draft", "null", 0)
	span.CostSource = types.CostSourceUnknown
	span.ModelCalls = testCase.modelCalls
	for _, modelCall := range testCase.modelCalls {
		span.Tokens += modelCall.InputTokens + modelCall.OutputTokens
	}
	harness.addRun(monitorTestRun(monitorModelPriceRunID, deploymodels.RunStatusSucceeded, time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), monitorTestRunDuration, ""), span)
	settings := monitorTestSettings()
	settings.HighestPricePerMillionUSD = monitorDearestListPrice
	settings.LoginModel = testCase.loginModel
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

// D40: the validator's case. 100,000 tokens of a cheap model cost $0.11, far under $15, although the dearest model
// of the whole list costs $180 per million.
func TestCheckMonitorsPricesTheModelOfASpan(t *testing.T) {
	costCheck := monitorModelPriceCheck(t, monitorModelPriceCase{
		modelCalls: []deploymodels.ModelCall{{Model: monitorCheapModel, InputTokens: 90000, OutputTokens: 10000}}})

	if costCheck.Status == monitormodels.MonitorStatusTripped || !strings.HasPrefix(costCheck.Value, "$0.11 of $15.00") {
		t.Errorf("expected $0.11 of $15.00 and no trip, got %+v", costCheck)
	}
	if strings.Contains(costCheck.Value, "unknown") || !strings.HasSuffix(costCheck.Value, "(estimate)") {
		t.Errorf("expected a list price marked as an estimate, got %q", costCheck.Value)
	}
}

// D40: a priced span really counts against the budget: 8 million tokens at $2 are $16 of $15.
func TestCheckMonitorsTripsOnThePricedCostOfASpan(t *testing.T) {
	costCheck := monitorModelPriceCheck(t, monitorModelPriceCase{
		modelCalls: []deploymodels.ModelCall{{Model: monitorCheapModel, OutputTokens: 8000000}}})

	if costCheck.Status != monitormodels.MonitorStatusTripped || !strings.HasPrefix(costCheck.Value, "$16.00 of $15.00") {
		t.Errorf("expected tripped at $16.00 of $15.00, got %+v", costCheck)
	}
}

// D40: tokens without a price are limited with the dearest model the workflow names ($20, so 750,000 tokens), then with
// the model of the login ($10, so 1,500,000), and only then with the dearest model of the whole list ($180, so 83,333).
func TestCheckMonitorsLimitsUnpricedTokensWithTheWorkflowsOwnModels(t *testing.T) {
	testCases := []struct {
		name         string
		specModels   []string
		loginModel   string
		tokens       int
		expectedTrip bool
		expectedText string
	}{
		{name: "workflow model, under", specModels: []string{monitorCheapModel, monitorSpecModel, monitorUnpricedModel}, loginModel: monitorLoginModel, tokens: 700000},
		{name: "workflow model, over", specModels: []string{monitorCheapModel, monitorSpecModel, monitorUnpricedModel}, loginModel: monitorLoginModel, tokens: 800000,
			expectedTrip: true, expectedText: monitorSpecModel},
		{name: "no priced model in the workflow, under", specModels: []string{monitorUnpricedModel}, loginModel: monitorLoginModel, tokens: 1400000},
		{name: "no priced model in the workflow, over", specModels: []string{monitorUnpricedModel}, loginModel: monitorLoginModel, tokens: 1600000,
			expectedTrip: true, expectedText: monitorLoginModel},
		{name: "no spec, login model", loginModel: monitorLoginModel, tokens: 1400000},
		{name: "nothing priced: the whole list, under", loginModel: monitorUnpricedModel, tokens: 80000},
		{name: "nothing priced: the whole list, over", loginModel: monitorUnpricedModel, tokens: 90000, expectedTrip: true, expectedText: "$180.00"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			costCheck := monitorModelPriceCheck(t, monitorModelPriceCase{specModels: testCase.specModels, loginModel: testCase.loginModel,
				modelCalls: []deploymodels.ModelCall{{Model: monitorUnpricedModel, InputTokens: testCase.tokens}}})

			isTripped := costCheck.Status == monitormodels.MonitorStatusTripped
			if isTripped != testCase.expectedTrip || !strings.Contains(costCheck.Message, testCase.expectedText) {
				t.Errorf("expected tripped %v naming %q, got %+v", testCase.expectedTrip, testCase.expectedText, costCheck)
			}
		})
	}
}

// CF-2: a block step runs the model of its settings, so that model limits the tokens and not the one on the step.
func TestCheckMonitorsLimitsUnpricedTokensWithTheModelInTheBlockSettings(t *testing.T) {
	costCheck := monitorModelPriceCheck(t, monitorModelPriceCase{specModels: []string{monitorCheapModel}, settingsModel: monitorSpecModel,
		modelCalls: []deploymodels.ModelCall{{Model: monitorUnpricedModel, InputTokens: 800000}}})

	if costCheck.Status != monitormodels.MonitorStatusTripped || !strings.Contains(costCheck.Message, monitorSpecModel) {
		t.Errorf("expected tripped naming %q, got %+v", monitorSpecModel, costCheck)
	}
}

// CF-1: the message about the limit names the model that really runs, and not the short name of the spec.
func TestCheckMonitorsNamesTheRealModelOfAShortName(t *testing.T) {
	costCheck := monitorModelPriceCheck(t, monitorModelPriceCase{specModels: []string{"tier:fast"},
		modelCalls: []deploymodels.ModelCall{{Model: monitorUnpricedModel, InputTokens: 9000000}}})

	if costCheck.Status != monitormodels.MonitorStatusTripped || !strings.Contains(costCheck.Message, monitorRealModel) || strings.Contains(costCheck.Message, "tier:") {
		t.Errorf("expected tripped naming %s, got %+v", monitorRealModel, costCheck)
	}
}

// V03: a small spend is not shown as nothing.
func TestCheckMonitorsNeverShowsASmallSpendAsZero(t *testing.T) {
	costCheck := monitorModelPriceCheck(t, monitorModelPriceCase{
		modelCalls: []deploymodels.ModelCall{{Model: monitorCheapModel, InputTokens: 1000}}})

	if !strings.HasPrefix(costCheck.Value, "<$0.01 of $15.00") {
		t.Errorf("expected <$0.01 of $15.00, got %q", costCheck.Value)
	}
}
