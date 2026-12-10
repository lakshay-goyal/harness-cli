package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/services"
)

// The phase table layout (spec §4.6): columns padded by two spaces.
const (
	statusTableMinimumWidth = 0
	statusTableTabWidth     = 0
	statusTablePadding      = 2
	statusTablePadCharacter = ' '
	statusTableFlags        = 0
)

// The phase statuses that get their own line below the table (models.PhaseStatusBlocked and Running).
const (
	statusBlocked = "blocked"
	statusRunning = "running"
)

// statusEmptyCell is shown in the table for monitor, which has no gate.
const statusEmptyCell = "-"

// statusResumeHint ends every Running: line but the deploy phase's.
const statusResumeHint = "If no forge command is still running, it stopped early; run the phase command again to resume."

// statusDeployRunningHint ends the deploy phase's Running: line. After forge deploy the phase stays running until the
// canary passes, so the resume hint would send the user to a command that refuses (branch review B14).
const statusDeployRunningHint = "The canary is running: forge runs shows its runs, and deploy passes when enough of them succeed in a row."

// statusDeployPhase is the phase whose running state means "canary in progress".
const statusDeployPhase = "deploy"

// statusUnknownTime is shown when a running phase has no start time (a hand-edited file).
const statusUnknownTime = "an unknown time"

// statusPrintableCharacter replaces every control character in stored text.
const statusPrintableCharacter = '?'

// newStatusCommand builds `forge status [--json]`.
func newStatusCommand(projectService services.ProjectService) *cobra.Command {
	var printAsJSON bool

	statusCommand := &cobra.Command{
		Use:   "status",
		Short: "Show the forge project in the current folder",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service.
			state, err := projectService.GetProjectStatus()
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as text.
			statusDTO := mappers.ToProjectStatusDTO(state)
			if printAsJSON {
				return printStatusJSON(command.OutOrStdout(), statusDTO)
			}
			return printStatusText(command.OutOrStdout(), statusDTO)
		},
	}

	statusCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the status as JSON")
	return statusCommand
}

// printStatusJSON prints only the DTO as indented JSON. JSON escapes control characters itself.
func printStatusJSON(output io.Writer, statusDTO dtos.ProjectStatusDTO) error {
	data, err := json.MarshalIndent(statusDTO, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", data)
	return err
}

// printStatusText prints the four project lines, the build cost, the phase table and a line
// for every blocked or running phase.
func printStatusText(output io.Writer, statusDTO dtos.ProjectStatusDTO) error {
	fmt.Fprintf(output, "Project: %s\n", statusPrintableText(statusDTO.Name))
	fmt.Fprintf(output, "Goal:    %s\n", statusPrintableText(statusDTO.Goal))
	fmt.Fprintf(output, "Phase:   %s\n", statusPrintableText(statusDTO.Phase))
	fmt.Fprintf(output, "Created: %s\n", statusDTO.CreatedAt)
	fmt.Fprintf(output, "Build cost: $%.2f\n", statusDTO.BuildCostUSD)
	fmt.Fprintln(output)

	if err := printPhaseTable(output, statusDTO.Phases); err != nil {
		return err
	}
	printBlockedAndRunningLines(output, statusDTO.Phases)
	return nil
}

// printPhaseTable prints one aligned row per phase, in pipeline order.
func printPhaseTable(output io.Writer, phaseRows []dtos.PhaseStatusDTO) error {
	table := tabwriter.NewWriter(output, statusTableMinimumWidth, statusTableTabWidth, statusTablePadding, statusTablePadCharacter, statusTableFlags)
	fmt.Fprintln(table, "PHASE\tSTATUS\tATTEMPTS\tGATE\tLATEST DECISION")
	for _, phaseRow := range phaseRows {
		fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\n",
			statusPrintableText(phaseRow.Phase),
			statusPrintableText(phaseRow.Status),
			phaseRow.Attempts,
			cellOrDash(statusPrintableText(phaseRow.Gate)),
			cellOrDash(statusPrintableText(phaseRow.LatestDecision)),
		)
	}
	return table.Flush()
}

// printBlockedAndRunningLines adds a Blocked: line with the reason, or a Running: line with
// the start time, the attempt and the resume hint, for each phase in pipeline order.
func printBlockedAndRunningLines(output io.Writer, phaseRows []dtos.PhaseStatusDTO) {
	for _, phaseRow := range phaseRows {
		if phaseRow.Status == statusBlocked {
			fmt.Fprintf(output, "Blocked: %s - %s\n", phaseRow.Phase, statusPrintableText(phaseRow.BlockedReason))
		}
		if phaseRow.Status == statusRunning {
			startedAt := phaseRow.StartedAt
			if startedAt == "" {
				startedAt = statusUnknownTime
			}
			fmt.Fprintf(output, "Running: %s since %s (attempt %d). %s\n", phaseRow.Phase, startedAt, phaseRow.Attempts, runningHintFor(phaseRow.Phase))
		}
	}
}

// runningHintFor is the text that ends a phase's Running: line.
func runningHintFor(phase string) string {
	if phase == statusDeployPhase {
		return statusDeployRunningHint
	}
	return statusResumeHint
}

// cellOrDash shows "-" for an empty table cell.
func cellOrDash(cell string) string {
	if cell == "" {
		return statusEmptyCell
	}
	return cell
}

// statusPrintableText replaces every control character (below 0x20, 0x7f and 0x80-0x9f) with
// "?", so text from state.json cannot send escape sequences to the terminal.
func statusPrintableText(text string) string {
	var cleaned strings.Builder
	for _, character := range text {
		if isControlCharacter(character) {
			cleaned.WriteRune(statusPrintableCharacter)
			continue
		}
		cleaned.WriteRune(character)
	}
	return cleaned.String()
}

// isControlCharacter reports whether a character is a C0 or C1 control character or DEL.
func isControlCharacter(character rune) bool {
	return character < 0x20 || character == 0x7f || (character >= 0x80 && character <= 0x9f)
}
