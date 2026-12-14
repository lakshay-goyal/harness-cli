package verifymappers_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	verifymappers "harness_cli/internal/mappers/verifymappers"

	"harness_cli/internal/dtos/verifydtos"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// verifyMapperRunID is the L3 run id added to the canonical report.
const verifyMapperRunID = "run-20261128T090000-a1b2c3"

// verifyMapperReport returns the canonical S21 report with an L3 run id, a skipped optional L2 and notes on L0 and L2.
func verifyMapperReport() *verifymodels.VerifyReport {
	report := testutil.NewTestVerifyReport()
	simulationLayer := report.Layers[verifymodels.LayerL3]
	simulationLayer.Simulation.RunID = verifyMapperRunID
	report.Layers[verifymodels.LayerL3] = simulationLayer
	lintLayer := report.Layers[verifymodels.LayerL0]
	lintLayer.Notes = []string{"cost projection unavailable: price table missing"}
	report.Layers[verifymodels.LayerL0] = lintLayer
	report.Layers[verifymodels.LayerL2] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusSkipped, Notes: []string{"no data edges"}}
	return report
}

// T24 (R24, §4.6; spec E48): the DTO lists layers in ladder order with summaries, problems and notes.
func TestToVerifyReportDTOSummarisesLayersProblemsAndNotes(t *testing.T) {
	report := verifyMapperReport()

	reportDTO := verifymappers.ToVerifyReportDTO(report, "reports/verify-2026-11-28T09-00.json", "reports/verify-2026-11-28T09-00.html", true)

	expectedLayers := []verifydtos.VerifyLayerDTO{
		{Layer: "L0", Status: "pass", Mandatory: true, Summary: "14 rules"},
		{Layer: "L1", Status: "pass", Mandatory: true, Summary: "3/3 nodes pass"},
		{Layer: "L2", Status: "skipped", Mandatory: false, Summary: "skipped"},
		{Layer: "L3", Status: "pass", Mandatory: true, Summary: "7d simulation " + verifyMapperRunID},
		{Layer: "L4", Status: "warn", Mandatory: true, Summary: "1/2 criteria pass"},
	}
	if !reflect.DeepEqual(reportDTO.Layers, expectedLayers) {
		t.Errorf("expected layers %+v, got %+v", expectedLayers, reportDTO.Layers)
	}
	if len(reportDTO.Problems) != 1 {
		t.Fatalf("expected one problem (SC3), got %+v", reportDTO.Problems)
	}
	problem := reportDTO.Problems[0]
	if problem.Layer != "L4" || problem.Subject != "SC3" || problem.Message != "2/12 drafts below voice rubric" {
		t.Errorf("unexpected problem %+v", problem)
	}
	expectedNotes := []string{"cost projection unavailable: price table missing", "no data edges"}
	if !reflect.DeepEqual(reportDTO.Notes, expectedNotes) {
		t.Errorf("expected notes %v, got %v", expectedNotes, reportDTO.Notes)
	}
	if reportDTO.Workflow != "x-scheduled-posts" || reportDTO.SpecHash != "9f2c" || reportDTO.Verdict != verifymodels.VerdictPassWithWarnings {
		t.Errorf("unexpected header %+v", reportDTO)
	}
	if reportDTO.BuildUSD != 1.42 || reportDTO.ProjectedRunUSDMonth != 3.10 || reportDTO.JudgeFellBack {
		t.Errorf("unexpected cost or judge flag %+v", reportDTO)
	}
	if reportDTO.ReportPath != "reports/verify-2026-11-28T09-00.json" || reportDTO.HTMLReportPath != "reports/verify-2026-11-28T09-00.html" || !reportDTO.GateRecorded {
		t.Errorf("unexpected paths or gate %+v", reportDTO)
	}
}

// T24 (R24, §4.6): every failure becomes a problem with its layer and subject.
func TestToVerifyReportDTOListsFailuresWithTheirSubjects(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	nodeLayer := report.Layers[verifymodels.LayerL1]
	nodeLayer.Nodes[0].Status = sharedmodels.CheckStatusFail
	nodeLayer.Nodes[0].Failures = []sharedmodels.CheckFailure{{Assertion: "threshold", Message: "rubric_pass 0.85 is below 0.9", NodeID: "draft"}}
	report.Layers[verifymodels.LayerL1] = nodeLayer
	report.Layers[verifymodels.LayerL2] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
		{From: "fetch", To: "draft", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "schema", Message: "title missing"}}},
	}}

	reportDTO := verifymappers.ToVerifyReportDTO(report, "reports/verify-2026-11-28T09-00.json", "", false)

	if !verifyMapperHasProblem(reportDTO.Problems, verifydtos.VerifyProblemDTO{Layer: "L1", Subject: "draft", Assertion: "threshold", Message: "rubric_pass 0.85 is below 0.9"}) {
		t.Errorf("expected the draft threshold problem, got %+v", reportDTO.Problems)
	}
	if !verifyMapperHasProblem(reportDTO.Problems, verifydtos.VerifyProblemDTO{Layer: "L2", Subject: "fetch->draft", Assertion: "schema", Message: "title missing"}) {
		t.Errorf("expected the edge problem, got %+v", reportDTO.Problems)
	}
	if len(reportDTO.Problems) == 0 || reportDTO.Problems[0].Layer != "L1" {
		t.Errorf("expected problems in layer order, got %+v", reportDTO.Problems)
	}
}

// T24 (R24, §4.6; spec E48): nil slices become [] and problems are capped at 50.
func TestToVerifyReportDTOUsesEmptyListsAndCapsProblems(t *testing.T) {
	t.Run("empty report", func(t *testing.T) {
		report := &verifymodels.VerifyReport{Workflow: "x", Verdict: verifymodels.VerdictBlocked}

		reportDTO := verifymappers.ToVerifyReportDTO(report, "reports/verify-2026-11-28T09-00.json", "", false)
		encoded, err := json.Marshal(reportDTO)

		if err != nil {
			t.Fatalf("could not encode the DTO: %v", err)
		}
		for _, emptyList := range []string{`"layers":[]`, `"problems":[]`, `"notes":[]`} {
			if !strings.Contains(string(encoded), emptyList) {
				t.Errorf("expected %s in %s", emptyList, encoded)
			}
		}
		if strings.Contains(string(encoded), "html_report_path") {
			t.Errorf("expected html_report_path left out when blank, got %s", encoded)
		}
	})

	t.Run("60 failing nodes", func(t *testing.T) {
		report := testutil.NewTestVerifyReport()
		nodes := []verifymodels.NodeResult{}
		for nodeNumber := 1; nodeNumber <= 60; nodeNumber++ {
			nodes = append(nodes, verifymodels.NodeResult{ID: fmt.Sprintf("node_%02d", nodeNumber), Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusFail})
		}
		report.Layers[verifymodels.LayerL1] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail, Nodes: nodes}

		reportDTO := verifymappers.ToVerifyReportDTO(report, "reports/verify-2026-11-28T09-00.json", "", false)

		if len(reportDTO.Problems) != 50 {
			t.Errorf("expected 50 problems, got %d", len(reportDTO.Problems))
		}
	})
}

// verifyMapperHasProblem reports whether the problem is in the list.
func verifyMapperHasProblem(problems []verifydtos.VerifyProblemDTO, expected verifydtos.VerifyProblemDTO) bool {
	for _, problem := range problems {
		if problem == expected {
			return true
		}
	}
	return false
}

// T24 (R08, R24): a note several layers share, like the fast path note, is listed once, in layer order.
func TestToVerifyReportDTOPrintsASharedNoteOnce(t *testing.T) {
	fastPathNote := "fast path: read-only, no llm or agent node, no irreversible action"
	report := testutil.NewTestVerifyReport()
	report.Layers[verifymodels.LayerL0] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Notes: []string{fastPathNote, "html report not written: no renderer configured"}}
	for _, layerName := range []string{verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4} {
		report.Layers[layerName] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusSkipped, Notes: []string{fastPathNote}}
	}

	reportDTO := verifymappers.ToVerifyReportDTO(report, "reports/verify-2026-11-28T09-00.json", "", false)

	expectedNotes := []string{fastPathNote, "html report not written: no renderer configured"}
	if !reflect.DeepEqual(reportDTO.Notes, expectedNotes) {
		t.Errorf("expected notes %v, got %v", expectedNotes, reportDTO.Notes)
	}
}
