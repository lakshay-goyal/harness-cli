package simulatemappers

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/dtos/simulatedtos"
	"harness_cli/internal/mappers/intakemappers"
	"harness_cli/internal/models/verifymodels"
)

// simulationFolderPrefix is where a run's files live, as the user sees it.
const simulationFolderPrefix = ".forge/sim/"

// maxToolTimelineLines is how many timeline lines the agent's tool result shows.
const maxToolTimelineLines = 20

// ToSimulationDTO maps a saved simulation run to what `forge simulate` prints. Every text is cleaned:
// control characters become '?', so harness output cannot move the terminal.
func ToSimulationDTO(run *verifymodels.SimulationRun) simulatedtos.SimulationDTO {
	simulationDTO := simulatedtos.SimulationDTO{
		RunID:      simulationPrintableText(run.RunID),
		Window:     simulationPrintableText(run.Window),
		TimeZone:   simulationPrintableText(run.TimeZone),
		Seed:       run.Seed,
		Faults:     run.Faults,
		Status:     string(run.Layer.Status),
		ExitCode:   run.HarnessExitCode,
		Metrics:    map[string]string{},
		Timeline:   []string{},
		Assertions: []simulatedtos.SimulationAssertionDTO{},
		Notes:      []string{},
		Directory:  simulationFolderPrefix + simulationPrintableText(run.RunID) + "/",
	}
	if run.Layer.Simulation != nil {
		for key, value := range run.Layer.Simulation.Ledger {
			simulationDTO.Metrics[simulationPrintableText(key)] = simulationPrintableText(value)
		}
	}
	for _, entry := range run.Timeline {
		simulationDTO.Timeline = append(simulationDTO.Timeline, ToTimelineLine(entry))
	}
	for _, assertion := range run.Assertions {
		simulationDTO.Assertions = append(simulationDTO.Assertions, toSimulationAssertionDTO(assertion))
	}
	for _, note := range run.Layer.Notes {
		simulationDTO.Notes = append(simulationDTO.Notes, simulationPrintableText(note))
	}
	proof := run.Proof
	if proof == nil && run.Layer.Simulation != nil {
		proof = run.Layer.Simulation.Proof
	}
	if proof != nil {
		simulationDTO.Proof = toProofSheetDTO(proof)
	}
	return simulationDTO
}

// ToSimulationToolDTO maps a saved simulation run to what the agent's run_simulation tool returns: the printed facts in
// another order, the test status, the file with the whole result and the start of the timeline.
func ToSimulationToolDTO(run *verifymodels.SimulationRun) simulatedtos.SimulationToolDTO {
	printed := ToSimulationDTO(run)
	shownLines := min(len(printed.Timeline), maxToolTimelineLines)
	return simulatedtos.SimulationToolDTO{
		RunID:                printed.RunID,
		Status:               printed.Status,
		TestStatus:           simulationPrintableText(run.TestStatus),
		TestedFolder:         simulationPrintableText(run.TestedFolder),
		ResultPath:           printed.Directory + verifymodels.SimulationResultFileName,
		Assertions:           printed.Assertions,
		Proof:                printed.Proof,
		Notes:                printed.Notes,
		Metrics:              printed.Metrics,
		Window:               printed.Window,
		TimeZone:             printed.TimeZone,
		Faults:               printed.Faults,
		Timeline:             printed.Timeline[:shownLines],
		TimelineLinesLeftOut: len(printed.Timeline) - shownLines,
	}
}

// toProofSheetDTO maps the proof sheet, cleaning every text.
func toProofSheetDTO(sheet *verifymodels.ProofSheet) *simulatedtos.ProofSheetDTO {
	dto := &simulatedtos.ProofSheetDTO{
		Header:         simulationPrintableText(sheet.Header()),
		Product:        simulationPrintableText(sheet.Product),
		Framework:      simulationPrintableText(sheet.Framework),
		FrameworkSteps: sheet.FrameworkSteps,
		Rows:           []simulatedtos.ProofRowDTO{},
		Notes:          []string{},
	}
	for _, row := range sheet.Rows {
		dto.Rows = append(dto.Rows, simulatedtos.ProofRowDTO{
			ID: simulationPrintableText(row.ID), Label: simulationPrintableText(row.Label),
			Status: simulationPrintableText(row.Status), Detail: simulationPrintableText(row.Detail),
		})
	}
	for _, note := range sheet.Notes {
		dto.Notes = append(dto.Notes, simulationPrintableText(note))
	}
	return dto
}

// ToTimelineLine is "On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {…}", with control
// characters replaced by '?'.
func ToTimelineLine(entry verifymodels.TimelineEntry) string {
	line := fmt.Sprintf("On %s it would call %s.%s (node %s): %s", entry.LocalTime, entry.Connector, entry.Operation, entry.NodeID, entry.PayloadPreview)
	return simulationPrintableText(line)
}

// toSimulationAssertionDTO maps one ledger assertion, cleaning every text.
func toSimulationAssertionDTO(assertion verifymodels.LedgerAssertionResult) simulatedtos.SimulationAssertionDTO {
	return simulatedtos.SimulationAssertionDTO{
		ID:       simulationPrintableText(assertion.ID),
		Status:   string(assertion.Status),
		Text:     simulationPrintableText(assertion.Text),
		Observed: simulationPrintableText(assertion.Observed),
		Message:  simulationPrintableText(assertion.Message),
	}
}

// simulationPrintableText replaces every control character (such as ESC, a tab or a newline) with "?".
func simulationPrintableText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(intakemappers.ControlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
