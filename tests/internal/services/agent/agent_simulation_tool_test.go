package agent_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// recordingSimulationService keeps the requests of SimulatePhase.
type recordingSimulationService struct {
	types.SimulationService
	requests []requests.SimulateRequest
}

// SimulatePhase records the request.
func (service *recordingSimulationService) SimulatePhase(_ context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	service.requests = append(service.requests, request)
	return &verifymodels.SimulationRun{}, nil
}

// D58: run_simulation without a window asks for the default window, which may move to the next planned run; a window
// the model names stays as given.
func TestRunSimulationToolKeepsTheDefaultWindowUnlessTheModelNamesOne(t *testing.T) {
	testCases := []struct {
		name             string
		arguments        string
		expectedWindow   string
		expectedExplicit bool
	}{
		{name: "no window", arguments: `{}`, expectedWindow: "7d", expectedExplicit: false},
		{name: "a blank window", arguments: `{"window":"  "}`, expectedWindow: "7d", expectedExplicit: false},
		{name: "a window", arguments: `{"window":"36h"}`, expectedWindow: "36h", expectedExplicit: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			simulationService := &recordingSimulationService{}
			toolbox := agent.NewToolbox(types.ToolboxDependencies{
				SimulationService: simulationService, FrameworkChangeService: &testutil.FakeFrameworkChangeService{}, Logger: testutil.DiscardLogger(),
			}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

			result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_simulation", Arguments: testCase.arguments}, &testutil.FakeQuestionPrompter{})

			if result.IsError || len(simulationService.requests) != 1 {
				t.Fatalf("result = %+v, requests = %+v", result, simulationService.requests)
			}
			request := simulationService.requests[0]
			if request.Window != testCase.expectedWindow || request.ExplicitWindow != testCase.expectedExplicit || !request.Faults {
				t.Errorf("expected window %q explicit %v with faults, got %+v", testCase.expectedWindow, testCase.expectedExplicit, request)
			}
		})
	}
}
