package simulate_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/mappers/simulatemappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

type proofServiceFake struct {
	sheet *verifymodels.ProofSheet
	err   error
	calls int
}

func (service *proofServiceFake) RunProof(context.Context) (*verifymodels.ProofSheet, error) {
	service.calls++
	return service.sheet, service.err
}

func proofSheetWithRow(status string) *verifymodels.ProofSheet {
	return &verifymodels.ProofSheet{
		SchemaVersion: 1, Product: "TypeScript project", Framework: "typescript", FrameworkSteps: 1,
		Rows: []verifymodels.ProofRow{
			{ID: verifymodels.ProofRowFullRun, Label: "Full run with sample news", Status: status, Detail: "checked"},
			{ID: verifymodels.ProofRowRealEmail, Label: verifymodels.ProofRealEmailLabel, Status: verifymodels.ProofStatusNotDone, Detail: verifymodels.ProofRealEmailDetail},
		},
		Notes: []string{verifymodels.ProofSpeedNote},
	}
}

// T7: a proof sheet that passes is attached to the run, the layer, the DTO and the render data.
func TestSimulationAttachesAPassingProofSheet(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Nodes[0].Block = "feed.read"
	fixture.proofService = &proofServiceFake{sheet: proofSheetWithRow(verifymodels.ProofStatusPassed)}

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())
	if err != nil {
		t.Fatalf("expected the simulation to pass, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusPass || layer.Simulation == nil || layer.Simulation.Proof == nil {
		t.Fatalf("expected the proof sheet on the passing layer, got %+v", layer)
	}
	run := fixture.savedRun(t, runID)
	if run.Proof == nil || run.Proof.FrameworkSteps != 1 {
		t.Fatalf("expected the proof sheet saved on the run, got %+v", run.Proof)
	}
	dto := simulatemappers.ToSimulationDTO(run)
	if dto.Proof == nil || !strings.Contains(dto.Proof.Header, "framework_steps: 1") || len(dto.Proof.Rows) != 2 {
		t.Fatalf("expected the proof sheet in the DTO, got %+v", dto.Proof)
	}
}

// T7: a failed proof row makes the layer fail and the simulate phase block, never report success.
func TestAFailedProofRowFailsTheSimulationAndBlocksThePhase(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Nodes[0].Block = "feed.read"
	fixture.proofService = &proofServiceFake{sheet: proofSheetWithRow(verifymodels.ProofStatusFailed)}

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err == nil {
		t.Fatal("expected a failed proof row to return an error")
	}
	if run == nil || run.Layer.Status != sharedmodels.CheckStatusFail {
		t.Fatalf("expected a failed layer, got %+v", run)
	}
	if len(fixture.phaseService.blockedPhases) != 1 || fixture.phaseService.blockedPhases[0] != sharedmodels.PhaseSimulate {
		t.Errorf("expected the simulate phase blocked, got %v", fixture.phaseService.blockedPhases)
	}
	if !strings.Contains(strings.Join(run.Layer.Notes, "|"), "proof sheet failed") {
		t.Errorf("expected a proof failure note, got %v", run.Layer.Notes)
	}
	foundAssertion := false
	for _, assertion := range run.Assertions {
		if assertion.ID == "proof_sheet" {
			foundAssertion = true
			if assertion.Status != sharedmodels.CheckStatusFail || !strings.Contains(assertion.Message, "checked") {
				t.Errorf("expected a failed proof_sheet assertion with its message, got %+v", assertion)
			}
		}
	}
	if !foundAssertion {
		t.Errorf("expected the failing proof sheet recorded in the run assertions, got %+v", run.Assertions)
	}
	if !strings.Contains(err.Error(), "proof sheet") || !strings.Contains(err.Error(), "checked") {
		t.Errorf("expected the error to name the proof failure, got %v", err)
	}
}

// F06: a proof sheet with unrun scenario rows leaves the layer unknown/inconclusive and blocks the phase.
func TestAnUnrunProofScenarioKeepsTheSimulationInconclusive(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Nodes[0].Block = "feed.read"
	sheet := proofSheetWithRow(verifymodels.ProofStatusNotDone)
	sheet.Rows[0].Detail = "not done: proof runner failed"
	fixture.proofService = &proofServiceFake{sheet: sheet}

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err == nil {
		t.Fatal("expected a not-done proof sheet to block the simulation")
	}
	if run == nil || run.Layer.Status != sharedmodels.CheckStatusUnknown {
		t.Fatalf("expected an unknown layer, got %+v", run.Layer)
	}
	if len(fixture.phaseService.blockedPhases) != 1 {
		t.Errorf("expected the simulate phase blocked, got %v", fixture.phaseService.blockedPhases)
	}
	if !strings.Contains(strings.Join(run.Layer.Notes, "|"), "proof sheet is not done") {
		t.Errorf("expected an unrun proof note, got %v", run.Layer.Notes)
	}
}

// The proof service runs only when configured and the workflow is built from blocks; otherwise it is skipped.
func TestProofServiceIsSkippedWithoutBlocks(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.proofService = &proofServiceFake{sheet: proofSheetWithRow(verifymodels.ProofStatusFailed)}
	if _, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest()); err != nil {
		t.Fatalf("expected the simulation to pass, got %v", err)
	}
	if fixture.proofService.(*proofServiceFake).calls != 0 {
		t.Errorf("expected no proof run without block nodes, got %d", fixture.proofService.(*proofServiceFake).calls)
	}
}
