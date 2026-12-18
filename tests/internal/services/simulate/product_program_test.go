package simulate_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T5: simulate gets the Python product's program and folder from productProgram, not the fixed src/main.ts.
func TestSimulatePythonUsesTheProductProgramAndReportsTheTestedFolder(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	if err := fixture.projectStore.WriteFile("exports/python/main.py", []byte("# main\n")); err != nil {
		t.Fatal(err)
	}
	fixture.environmentCheck = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/project/exports/python/.venv/bin/python"}}

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected the python simulation to pass, got %v", err)
	}
	if len(fixture.nodeRunner.runRequests) != 1 {
		t.Fatalf("expected one harness run, got %d", len(fixture.nodeRunner.runRequests))
	}
	request := fixture.nodeRunner.runRequests[0]
	if request.Program != "/project/exports/python/.venv/bin/python" || request.Directory != simulationTestProjectDirectory+"/exports/python" {
		t.Errorf("expected the python program and exports/python folder, got %q %q", request.Program, request.Directory)
	}
	if len(request.Arguments) != 0 && (request.Arguments[0] != "main.py" || request.Arguments[1] != "--simulate") {
		t.Errorf("expected main.py --simulate..., got %v", request.Arguments)
	}
	run := fixture.savedRun(t, runID)
	if run.TestedFolder != "exports/python" || run.TestStatus != shared.TestStatusTested {
		t.Errorf("expected tested folder exports/python (tested), got %q %q", run.TestedFolder, run.TestStatus)
	}
	if !strings.Contains(strings.Join(layer.Notes, "|"), "tested folder: exports/python (tested)") {
		t.Errorf("expected the tested folder note, got %v", layer.Notes)
	}
}

// T5: the Agent SDK product is built directly in exports/agent-sdk since slice 22 and reports tested there.
func TestSimulateAgentSDKUsesTheDirectProductProgram(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	if err := fixture.projectStore.WriteFile("exports/agent-sdk/src/main.ts", []byte("// main\n")); err != nil {
		t.Fatal(err)
	}

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected the Agent SDK simulation to pass, got %v", err)
	}
	run := fixture.savedRun(t, runID)
	if run.TestStatus != shared.TestStatusTested || run.TestedFolder != "exports/agent-sdk" {
		t.Errorf("expected exports/agent-sdk (tested), got %q %q", run.TestedFolder, run.TestStatus)
	}
	request := fixture.nodeRunner.runRequests[0]
	if !reflect.DeepEqual(request.Arguments[:2], []string{"src/main.ts", "--simulate"}) || request.Program != "" {
		t.Errorf("expected the Agent SDK product harness, got %q %v", request.Program, request.Arguments)
	}
}
