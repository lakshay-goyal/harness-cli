package sharedcommands

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/types"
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

// NewStatusCommand builds `forge status [--json]` without the runs.
func NewStatusCommand(projectService types.ProjectService) *cobra.Command {
	return NewStatusCommandWithRuns(projectService, nil)
}

// NewStatusCommandWithRuns builds `forge status [--json]`; it also shows the last run when that run was stopped before
// it started. A nil run query service shows none.
func NewStatusCommandWithRuns(projectService types.ProjectService, runQueryService types.RunQueryService) *cobra.Command {
	return NewStatusCommandWithFramework(projectService, runQueryService, nil)
}

// NewStatusCommandWithFramework builds `forge status [--json]` that also shows the signed framework next to the one in
// config.json, and one line when they do not agree. A nil source shows none (it only decides what is shown, never a check).
func NewStatusCommandWithFramework(projectService types.ProjectService, runQueryService types.RunQueryService, frameworkNotice types.FrameworkNoticeSource) *cobra.Command {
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

			// The runs are extra: runs that cannot be read are reported, they never hide the project's status.
			newestRuns, runsError := newestRunOrNone(runQueryService)

			// 2. Map to a DTO and print it as JSON or as text.
			statusDTO := sharedmappers.ToProjectStatusDTO(state)
			statusDTO.StoppedRun = sharedmappers.ToStoppedRunDTO(newestRuns)
			if runsError != nil {
				statusDTO.RunsError = runsError.Error()
			}
			if frameworkNotice != nil {
				statusDTO.FrameworkNotice = frameworkNotice.FrameworkNotice()
			}
			if lineSource, hasLine := frameworkNotice.(types.FrameworkStatusLineSource); hasLine {
				statusDTO.FrameworkLine = lineSource.FrameworkStatusLine()
			}
			if printAsJSON {
				return PrintIndentedJSON(command.OutOrStdout(), statusDTO)
			}
			return printStatusText(command.OutOrStdout(), statusDTO)
		},
	}

	statusCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the status as JSON")
	return statusCommand
}

// printStatusText prints the four project lines, the build cost, the Codex calls, the phase table and a line
// for every blocked or running phase.
func printStatusText(output io.Writer, statusDTO shareddtos.ProjectStatusDTO) error {
	fmt.Fprintf(output, "Project: %s\n", StatusPrintableText(statusDTO.Name))
	fmt.Fprintf(output, "Goal:    %s\n", StatusPrintableText(statusDTO.Goal))
	fmt.Fprintf(output, "Phase:   %s\n", StatusPrintableText(statusDTO.Phase))
	fmt.Fprintf(output, "Created: %s\n", statusDTO.CreatedAt)
	fmt.Fprintf(output, "Build cost: %s\n", sharedmappers.CostText(sharedmappers.CostParts{KnownUSD: statusDTO.BuildCostUSD,
		UnknownTokens: statusDTO.UnknownCostTokens, HasUnknown: statusDTO.HasUnknownCost, IsEstimate: statusDTO.CostIsEstimate}))
	if statusDTO.CodexCalls > 0 {
		fmt.Fprintln(output, sharedmappers.CodexUsageText(statusDTO.CodexCalls, statusDTO.CodexTokens))
	}
	if statusDTO.LegacyBuildCostUSD > 0 {
		fmt.Fprintf(output, "Legacy build cost: %s\n", sharedmappers.LegacyCostText(statusDTO.LegacyBuildCostUSD))
	}
	fmt.Fprintln(output)

	if err := printPhaseTable(output, statusDTO.Phases); err != nil {
		return err
	}
	printBlockedAndRunningLines(output, statusDTO.Phases)
	printStoppedRunLine(output, statusDTO.StoppedRun)
	if statusDTO.FrameworkLine != "" {
		fmt.Fprintln(output, StatusPrintableText(statusDTO.FrameworkLine))
	}
	if statusDTO.FrameworkNotice != "" {
		fmt.Fprintln(output, StatusPrintableText(statusDTO.FrameworkNotice))
	}
	if statusDTO.RunsError != "" {
		fmt.Fprintf(output, "Runs:    could not be read: %s\n", StatusPrintableText(statusDTO.RunsError))
	}
	return nil
}

// newestRunOrNone asks for the newest run only. Without a run query service there is none.
func newestRunOrNone(runQueryService types.RunQueryService) ([]deploymodels.RunIndexEntry, error) {
	if runQueryService == nil {
		return nil, nil
	}
	return runQueryService.ListRuns(1)
}

// printStoppedRunLine says that the last run did not start, and why. Nobody reads the output of a scheduled run.
func printStoppedRunLine(output io.Writer, stoppedRun *shareddtos.StoppedRunDTO) {
	if stoppedRun == nil {
		return
	}
	fmt.Fprintf(output, "Stopped: %s at %s did not start: %s\n", StatusPrintableText(stoppedRun.RunID), stoppedRun.StartedAt, StatusPrintableText(stoppedRun.Reason))
}

// printPhaseTable prints one aligned row per phase, in pipeline order.
func printPhaseTable(output io.Writer, phaseRows []shareddtos.PhaseStatusDTO) error {
	table := tabwriter.NewWriter(output, statusTableMinimumWidth, statusTableTabWidth, statusTablePadding, statusTablePadCharacter, statusTableFlags)
	fmt.Fprintln(table, "PHASE\tSTATUS\tATTEMPTS\tGATE\tLATEST DECISION")
	for _, phaseRow := range phaseRows {
		fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\n",
			StatusPrintableText(phaseRow.Phase),
			StatusPrintableText(phaseRow.Status),
			phaseRow.Attempts,
			cellOrDash(StatusPrintableText(phaseRow.Gate)),
			cellOrDash(StatusPrintableText(phaseRow.LatestDecision)),
		)
	}
	return table.Flush()
}

// printBlockedAndRunningLines adds a Blocked: line with the reason, or a Running: line with
// the start time, the attempt and the resume hint, for each phase in pipeline order.
func printBlockedAndRunningLines(output io.Writer, phaseRows []shareddtos.PhaseStatusDTO) {
	for _, phaseRow := range phaseRows {
		if phaseRow.Status == statusBlocked {
			fmt.Fprintf(output, "Blocked: %s - %s\n", phaseRow.Phase, StatusPrintableText(phaseRow.BlockedReason))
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

// StatusPrintableText replaces every control character (below 0x20, 0x7f and 0x80-0x9f) with
// "?", so text from state.json cannot send escape sequences to the terminal.
func StatusPrintableText(text string) string {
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

// PrintWarning prints what does not work although the command succeeded, and nothing for "".
func PrintWarning(output io.Writer, warning string) {
	if warning == "" {
		return
	}
	fmt.Fprintf(output, "Warning: %s.\n", StatusPrintableText(warning))
}

// isControlCharacter reports whether a character is a C0 or C1 control character or DEL.
func isControlCharacter(character rune) bool {
	return character < 0x20 || character == 0x7f || (character >= 0x80 && character <= 0x9f)
}
