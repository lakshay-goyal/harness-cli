package verifymappers

import (
	"fmt"

	"harness_cli/internal/dtos/verifydtos"
	"harness_cli/internal/models"
)

// maxVerifyProblems is how many problems the verify output lists.
const maxVerifyProblems = 50

// verifyLayerOrder is the order the verify output lists layers in.
var verifyLayerOrder = []string{models.LayerL0, models.LayerL1, models.LayerL2, models.LayerL3, models.LayerL4}

// ToVerifyReportDTO maps a saved report and its paths to the printed DTO.
func ToVerifyReportDTO(report *models.VerifyReport, reportPath string, htmlReportPath string, gateRecorded bool) verifydtos.VerifyReportDTO {
	reportDTO := verifydtos.VerifyReportDTO{
		Workflow:             report.Workflow,
		SpecHash:             report.SpecHash,
		Verdict:              report.Verdict,
		Layers:               []verifydtos.VerifyLayerDTO{},
		Problems:             []verifydtos.VerifyProblemDTO{},
		Notes:                []string{},
		JudgeFellBack:        report.JudgeFellBack,
		BuildUSD:             report.Cost.BuildUSD,
		ProjectedRunUSDMonth: report.Cost.ProjectedRunUSDMonth,
		ReportPath:           reportPath,
		HTMLReportPath:       htmlReportPath,
		GateRecorded:         gateRecorded,
	}
	for _, layerName := range verifyLayerOrder {
		layer, found := report.Layers[layerName]
		if !found {
			continue
		}
		reportDTO.Layers = append(reportDTO.Layers, verifydtos.VerifyLayerDTO{
			Layer:     layerName,
			Status:    string(layer.Status),
			Mandatory: verifyIsMandatoryLayer(report.MandatoryLayers, layerName),
			Summary:   verifyLayerSummary(layerName, layer),
		})
		reportDTO.Problems = append(reportDTO.Problems, verifyLayerProblems(layerName, layer)...)
		reportDTO.Notes = verifyAppendNewNotes(reportDTO.Notes, layer.Notes)
	}
	if len(reportDTO.Problems) > maxVerifyProblems {
		reportDTO.Problems = reportDTO.Problems[:maxVerifyProblems]
	}
	return reportDTO
}

// verifyAppendNewNotes adds the notes that are not listed yet, so a note several layers share (the fast path note)
// prints once.
func verifyAppendNewNotes(notes []string, newNotes []string) []string {
	for _, newNote := range newNotes {
		if !verifyHasNote(notes, newNote) {
			notes = append(notes, newNote)
		}
	}
	return notes
}

// verifyHasNote reports whether the note is in the list.
func verifyHasNote(notes []string, wantedNote string) bool {
	for _, note := range notes {
		if note == wantedNote {
			return true
		}
	}
	return false
}

// verifyIsMandatoryLayer reports whether the layer is in the mandatory list.
func verifyIsMandatoryLayer(mandatoryLayers []string, layerName string) bool {
	for _, mandatoryLayer := range mandatoryLayers {
		if mandatoryLayer == layerName {
			return true
		}
	}
	return false
}

// verifyLayerSummary is the short text of one layer: "14 rules", "5/6 nodes pass", "5/5 edges pass",
// "7d simulation run-…", "2/3 criteria pass", or "skipped".
func verifyLayerSummary(layerName string, layer models.LayerResult) string {
	if layer.Status == models.CheckStatusSkipped {
		return string(models.CheckStatusSkipped)
	}
	switch layerName {
	case models.LayerL0:
		return fmt.Sprintf("%d rules", layer.Rules)
	case models.LayerL1:
		statuses := []models.CheckStatus{}
		for _, node := range layer.Nodes {
			statuses = append(statuses, node.Status)
		}
		return verifyPassCountSummary(statuses, "nodes")
	case models.LayerL2:
		statuses := []models.CheckStatus{}
		for _, edge := range layer.Edges {
			statuses = append(statuses, edge.Status)
		}
		return verifyPassCountSummary(statuses, "edges")
	case models.LayerL3:
		if layer.Simulation == nil {
			return "simulation not run"
		}
		return layer.Simulation.Window + " simulation " + layer.Simulation.RunID
	default:
		statuses := []models.CheckStatus{}
		for _, criterion := range layer.Criteria {
			statuses = append(statuses, criterion.Status)
		}
		return verifyPassCountSummary(statuses, "criteria")
	}
}

// verifyPassCountSummary is "<passing>/<total> <things> pass".
func verifyPassCountSummary(statuses []models.CheckStatus, things string) string {
	passing := 0
	for _, status := range statuses {
		if status == models.CheckStatusPass {
			passing++
		}
	}
	return fmt.Sprintf("%d/%d %s pass", passing, len(statuses), things)
}

// verifyLayerProblems lists the layer's failures and every node, edge or criterion that is not pass or skipped.
// A node or edge with failures is listed through its failures; one without is listed by its status.
func verifyLayerProblems(layerName string, layer models.LayerResult) []verifydtos.VerifyProblemDTO {
	problems := verifyFailureProblems(layerName, layerName, layer.Failures)
	for _, node := range layer.Nodes {
		problems = append(problems, verifySubjectProblems(layerName, node.ID, node.Status, node.Failures, "")...)
	}
	for _, edge := range layer.Edges {
		problems = append(problems, verifySubjectProblems(layerName, edge.From+"->"+edge.To, edge.Status, edge.Failures, "")...)
	}
	if layer.Simulation != nil {
		problems = append(problems, verifyFailureProblems(layerName, layer.Simulation.RunID, layer.Simulation.Failures)...)
	}
	for _, criterion := range layer.Criteria {
		problems = append(problems, verifySubjectProblems(layerName, criterion.ID, criterion.Status, nil, criterion.Note)...)
	}
	return problems
}

// verifySubjectProblems lists one subject's failures, or one problem for its status when it has none.
func verifySubjectProblems(layerName string, subject string, status models.CheckStatus, failures []models.CheckFailure, note string) []verifydtos.VerifyProblemDTO {
	if len(failures) > 0 {
		return verifyFailureProblems(layerName, subject, failures)
	}
	if status == models.CheckStatusPass || status == models.CheckStatusSkipped {
		return []verifydtos.VerifyProblemDTO{}
	}
	message := note
	if message == "" {
		message = subject + " is " + string(status)
	}
	return []verifydtos.VerifyProblemDTO{{Layer: layerName, Subject: subject, Assertion: string(status), Message: message}}
}

// verifyFailureProblems turns failures into problems. A failure that names a node uses the node as its subject.
func verifyFailureProblems(layerName string, defaultSubject string, failures []models.CheckFailure) []verifydtos.VerifyProblemDTO {
	problems := []verifydtos.VerifyProblemDTO{}
	for _, failure := range failures {
		subject := defaultSubject
		if failure.NodeID != "" && defaultSubject == layerName {
			subject = failure.NodeID
		}
		problems = append(problems, verifydtos.VerifyProblemDTO{Layer: layerName, Subject: subject, Assertion: failure.Assertion, Message: failure.Message})
	}
	return problems
}
