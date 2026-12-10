package services

import (
	"harness_cli/internal/models"
)

// Fixed texts of the "Workflow diagram" section (the spec's section 4.4).
const (
	diagramSectionIntroPrefix = "Diagram of the workflow spec (hash "
	diagramSectionIntroSuffix = "). It is Mermaid source for review only; paste it into a Mermaid viewer. This page runs no scripts."
	diagramNoReportHashWord   = "none"
)

// diagramSectionView is the "Workflow diagram" section of the page. A nil pointer means no section.
type diagramSectionView struct {
	Note        string // "" when the diagram is shown
	Intro       string
	Source      string
	Nodes       []diagramNodeRowView
	Connections []diagramConnectionRowView
}

// diagramNodeRowView is one row of the steps table.
type diagramNodeRowView struct {
	ID, Kind, Effects string
	Gate              string // "yes" or "no"
}

// diagramConnectionRowView is one row of the connections table.
type diagramConnectionRowView struct{ From, To string }

// buildDiagramSection loads the current spec and draws it for the report.
// It returns nil when the service has no diagram dependencies. A problem becomes a note and a warning, never an error.
func (service *reportRenderService) buildDiagramSection(report *models.VerifyReport) *diagramSectionView {
	if service.specService == nil || service.specDiagramService == nil {
		return nil
	}
	spec, err := service.specService.GetSpec("")
	if err != nil {
		return service.diagramNote("the spec could not be read", err)
	}
	specHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return service.diagramNote("the spec could not be read", err)
	}
	if specHash != report.SpecHash {
		return service.diagramHashNote(report.SpecHash, specHash)
	}
	result, err := service.specDiagramService.DrawSpec(spec)
	if err != nil {
		return service.diagramNote("the spec cannot be drawn", err)
	}
	return service.diagramShownView(result, specHash)
}

// diagramNote builds the note "Diagram not shown: <what> (<reason>)." and logs a warning.
func (service *reportRenderService) diagramNote(what string, cause error) *diagramSectionView {
	service.logger.Warn("the report diagram was left out", "reason", what, "error", cause)
	reason := service.viewBuilder.cleanText(cause.Error())
	return &diagramSectionView{Note: "Diagram not shown: " + what + " (" + reason + ")."}
}

// diagramHashNote builds the note for a report that belongs to another spec, and logs a warning.
func (service *reportRenderService) diagramHashNote(reportHash string, specHash string) *diagramSectionView {
	service.logger.Warn("the report diagram was left out: the spec changed since this report")
	shownReportHash := firstCharacters(service.viewBuilder.cleanText(reportHash), diagramHashDisplayLength)
	if shownReportHash == "" {
		shownReportHash = diagramNoReportHashWord
	}
	shownSpecHash := firstCharacters(specHash, diagramHashDisplayLength)
	return &diagramSectionView{Note: "Diagram not shown: the spec changed since this report (report hash " + shownReportHash + ", spec hash " + shownSpecHash + ")."}
}

// diagramShownView turns a drawn diagram into the section the page shows.
func (service *reportRenderService) diagramShownView(result SpecDiagramResult, specHash string) *diagramSectionView {
	view := &diagramSectionView{
		Intro:  diagramSectionIntroPrefix + firstCharacters(specHash, diagramHashDisplayLength) + diagramSectionIntroSuffix,
		Source: result.Source,
	}
	for _, node := range result.Nodes {
		gate := "no"
		if node.HumanGate {
			gate = "yes"
		}
		view.Nodes = append(view.Nodes, diagramNodeRowView{ID: node.SpecID, Kind: node.Kind, Effects: node.Effects, Gate: gate})
	}
	for _, connection := range result.Connections {
		view.Connections = append(view.Connections, diagramConnectionRowView{From: connection.From, To: connection.To})
	}
	return view
}
