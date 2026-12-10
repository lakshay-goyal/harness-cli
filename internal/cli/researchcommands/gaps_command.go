package researchcommands

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/researchdtos"
	"harness_cli/internal/mappers/researchmappers"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
)

// gapsAnswersFlag is the flag of `forge gaps decide` that names a headless answer file.
const gapsAnswersFlag = "answers"

// The last line of `forge gaps` (S37 §4.7).
const (
	gapsNextStepLine       = "Next: forge gaps decide"
	gapsResearchPassedLine = "Research passed."
)

// NewGapsCommand builds `forge gaps [--json] [--refresh]` and adds its `decide` sub-command.
func NewGapsCommand(gapService research.GapService) *cobra.Command {
	var printAsJSON bool
	var refresh bool

	gapsCommand := &cobra.Command{
		Use:   "gaps",
		Short: "Show the reference workflow and the gaps between it and your request",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service: it analyses when nothing is saved or --refresh is given.
			analysis, err := gapService.LoadOrAnalyzeGaps(command.Context(), refresh)
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as text.
			analysisDTO := researchmappers.ToGapAnalysisDTO(analysis.Reference, analysis.Gaps, analysis.Analyzed)
			if printAsJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), analysisDTO)
			}
			printGapsText(command.OutOrStdout(), analysisDTO, analysis.ResearchPassed)
			return nil
		},
	}

	gapsCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the analysis as JSON")
	gapsCommand.Flags().BoolVar(&refresh, "refresh", false, "run the gap analysis again (discards earlier gap decisions)")
	gapsCommand.AddCommand(newGapsDecideCommand(gapService))
	return gapsCommand
}

// newGapsDecideCommand builds `forge gaps decide [--answers <file>]`.
func newGapsDecideCommand(gapService research.GapService) *cobra.Command {
	var answersPath string

	decideCommand := &cobra.Command{
		Use:   "decide",
		Short: "Adopt, reject or defer each open gap and record the gaps_acknowledged gate",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask from the answer file when one is given, else in the terminal.
			prompter, err := chooseGapsPrompter(command, answersPath)
			if err != nil {
				return err
			}

			// 2. Call the service; it asks every question and records the gate.
			if err := gapService.DecideGaps(prompter); err != nil {
				return err
			}

			// 3. Read back only the saved decisions (never an analysis) and print the summary.
			gapList, err := gapService.LoadSavedGaps()
			if err != nil {
				return err
			}
			printGapsDecidedLine(command.OutOrStdout(), researchmappers.ToGapDecisionCountsDTO(gapList))
			return nil
		},
	}

	decideCommand.Flags().StringVar(&answersPath, gapsAnswersFlag, "", "answer the gap questions from a JSON or YAML answer file instead of the terminal")
	return decideCommand
}

// chooseGapsPrompter returns the answer-file prompter for --answers (its errors unchanged, also for a blank
// path), else the terminal prompter.
func chooseGapsPrompter(command *cobra.Command, answersPath string) (shared.Prompter, error) {
	if !command.Flags().Changed(gapsAnswersFlag) {
		return sharedcommands.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout()), nil
	}
	answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(answersPath)
	if err != nil {
		return nil, err
	}
	return answerFilePrompter, nil
}

// printGapsText prints the reference steps, the gap rows and the next step (S37 §4.7). The mapper has
// already removed control characters from every text.
func printGapsText(output io.Writer, analysisDTO researchdtos.GapAnalysisDTO, researchPassed bool) {
	stepWord := "steps"
	if len(analysisDTO.Reference) == 1 {
		stepWord = "step"
	}
	fmt.Fprintf(output, "Reference workflow (%d %s):\n", len(analysisDTO.Reference), stepWord)
	for _, step := range analysisDTO.Reference {
		fmt.Fprintf(output, "  %d. %s  [%s]\n", step.Order, step.Text, strings.Join(step.ClaimIDs, ", "))
	}
	fmt.Fprintf(output, "Gaps vs your request: must %d · should %d · could %d\n",
		analysisDTO.Counts.Must, analysisDTO.Counts.Should, analysisDTO.Counts.Could)
	for _, gap := range analysisDTO.Gaps {
		rowStart := fmt.Sprintf("  %-2s  %-6s  %-7s  ", gap.ID, gap.Severity, gap.Decision)
		fmt.Fprintf(output, "%srequest: %s\n", rowStart, gap.RequestSays)
		// Indent by the row start's own width, so "practice:" lines up under "request:" even for a long id or decision.
		practiceIndent := strings.Repeat(" ", utf8.RuneCountInString(rowStart))
		fmt.Fprintf(output, "%spractice: %s  [%s]\n", practiceIndent, gap.PracticeSays, strings.Join(gap.ClaimIDs, ", "))
	}
	if analysisDTO.Pending == 0 && researchPassed {
		fmt.Fprintln(output, gapsResearchPassedLine)
		return
	}
	fmt.Fprintln(output, gapsNextStepLine)
}

// printGapsDecidedLine prints the one summary line of a passed `forge gaps decide` (R25).
func printGapsDecidedLine(output io.Writer, countsDTO researchdtos.GapDecisionCountsDTO) {
	fmt.Fprintf(output, "Gaps decided: adopted %d · rejected %d (%d override) · deferred %d. Research passed (gate gaps_acknowledged approved).\n",
		countsDTO.Adopted, countsDTO.Rejected, countsDTO.Overrides, countsDTO.Deferred)
}
