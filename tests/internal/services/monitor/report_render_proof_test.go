package monitor_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/verifymodels"
	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/testutil"
)

// T6: the HTML report renders the proof sheet rows, header and not-done reason.
func TestReportRendersTheProofSheet(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	layer := report.Layers[verifymodels.LayerL3]
	layer.Simulation.Proof = &verifymodels.ProofSheet{
		SchemaVersion: 1, Product: "TypeScript project", Framework: "typescript", FrameworkSteps: 1,
		Rows: []verifymodels.ProofRow{
			{ID: verifymodels.ProofRowFullRun, Label: "Full run with sample news", Status: verifymodels.ProofStatusPassed, Detail: "every step ran"},
			{ID: verifymodels.ProofRowSourceFails, Label: "News site is down", Status: verifymodels.ProofStatusFailed, Detail: "failure logged 0 times"},
			{ID: verifymodels.ProofRowRealEmail, Label: verifymodels.ProofRealEmailLabel, Status: verifymodels.ProofStatusNotDone, Detail: verifymodels.ProofRealEmailDetail},
		},
		Notes: []string{verifymodels.ProofSpeedNote},
	}
	report.Layers[verifymodels.LayerL3] = layer
	view := monitor.BuildReportPageView(report)
	section, found := reportRenderFindSection(view, verifymodels.LayerL3)
	if !found || section.Simulation == nil || section.Simulation.Proof == nil {
		t.Fatalf("expected the proof sheet view on L3, got %+v", section.Simulation)
	}
	proof := section.Simulation.Proof
	if !strings.Contains(proof.Header, "framework_steps: 1") || len(proof.Rows) != 3 || proof.Rows[0].Status != "passed" || proof.Rows[1].Status != "failed" || proof.Rows[2].Status != "not_done" {
		t.Errorf("unexpected proof view %+v", proof)
	}
	page := reportRenderPage(t, report)
	for _, want := range []string{"Proof sheet", "framework_steps: 1", "Full run with sample news", "News site is down", "One real email to you", "not done", "send one test", verifymodels.ProofSpeedNote} {
		if !strings.Contains(page, want) {
			t.Errorf("expected %q in the rendered report", want)
		}
	}
}
