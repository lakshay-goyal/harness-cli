package simulatemappers_test

import (
	"strings"
	"testing"

	"harness_cli/internal/mappers/simulatemappers"
	"harness_cli/internal/models/verifymodels"
)

// T6: the mapper puts the proof sheet in the DTO, cleaning every text and keeping not-done rows not done.
func TestSimulationMapperMapsTheProofSheet(t *testing.T) {
	run := simulationMapperRun()
	run.Proof = &verifymodels.ProofSheet{
		SchemaVersion: 1, Product: "CrewAI project", Framework: "crewai", FrameworkSteps: 2,
		Rows: []verifymodels.ProofRow{
			{ID: verifymodels.ProofRowFullRun, Label: "Full run with sample news", Status: verifymodels.ProofStatusPassed, Detail: "ok\x1bline"},
			{ID: verifymodels.ProofRowRealEmail, Label: verifymodels.ProofRealEmailLabel, Status: verifymodels.ProofStatusNotDone, Detail: verifymodels.ProofRealEmailDetail},
		},
		Notes: []string{verifymodels.ProofSpeedNote},
	}

	dto := simulatemappers.ToSimulationDTO(run)

	if dto.Proof == nil || dto.Proof.Framework != "crewai" || dto.Proof.FrameworkSteps != 2 {
		t.Fatalf("expected the proof sheet in the DTO, got %+v", dto.Proof)
	}
	if !strings.Contains(dto.Proof.Header, "Product tested: CrewAI project") || !strings.Contains(dto.Proof.Header, "framework_steps: 2") {
		t.Errorf("unexpected proof header %q", dto.Proof.Header)
	}
	if len(dto.Proof.Rows) != 2 || dto.Proof.Rows[0].Status != "passed" || dto.Proof.Rows[0].Detail != "ok?line" {
		t.Errorf("expected the cleaned passing row, got %+v", dto.Proof.Rows)
	}
	if dto.Proof.Rows[1].Status != "not_done" || !strings.Contains(dto.Proof.Rows[1].Detail, "send one test") {
		t.Errorf("expected the real-email row not done, got %+v", dto.Proof.Rows[1])
	}
	if len(dto.Proof.Notes) != 1 || dto.Proof.Notes[0] != verifymodels.ProofSpeedNote {
		t.Errorf("unexpected proof notes %v", dto.Proof.Notes)
	}
	// A run without a proof sheet leaves the DTO proof nil.
	if simulatemappers.ToSimulationDTO(simulationMapperRun()).Proof != nil {
		t.Errorf("expected no proof in an old DTO")
	}
}
