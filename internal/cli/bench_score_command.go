package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/services"
)

// The words and limits of the printed scorecard.
const (
	benchScoreLatencyTargetText = "15 min"
	benchScoreNotAvailableText  = "n/a"
)

// newBenchScoreCommand returns "score", which S68 adds under S67's "forge bench" command.
func newBenchScoreCommand(benchScorecardService services.BenchScorecardService) *cobra.Command {
	var tasksDirectory string
	var taskIDs []string
	var skipCitationCheck bool

	scoreCommand := &cobra.Command{
		Use:   "score <run-dir>",
		Short: "Turn a ForgeBench run into a scorecard",
		// No Args validator: Cobra's own error would exit 1, and the spec wants exit 2.
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Check the argument count.
			if len(arguments) != 1 {
				return apperrors.NewErrInvalidInput("arguments", "expected exactly one run directory")
			}
			// 2. Read the input into a request and call the service once.
			request := services.ScoreRunRequest{
				RunDirectory:      arguments[0],
				TasksDirectory:    tasksDirectory,
				TaskIDs:           taskIDs,
				SkipCitationCheck: skipCitationCheck,
			}
			scorecard, err := benchScorecardService.ScoreRun(command.Context(), request)
			if err != nil {
				return err
			}
			// 3. Map to a DTO and print it.
			scorecardDTO := mappers.ToScorecardDTO(scorecard)
			printScorecard(command.OutOrStdout(), scorecardDTO)
			// 4. A withheld headline is printed first, then it is reported as an error (exit 7).
			if !scorecardDTO.HeadlinePublished {
				return apperrors.NewErrScorecardHeadlineWithheld(scorecardDTO.BlockedTaskIDs)
			}
			return nil
		},
	}

	scoreCommand.Flags().StringVar(&tasksDirectory, "tasks", "", "folder of ForgeBench tasks (default: the embedded tasks)")
	scoreCommand.Flags().StringArrayVar(&taskIDs, "task", nil, "score only this task id (repeatable)")
	scoreCommand.Flags().BoolVar(&skipCitationCheck, "skip-citation-check", false, "do not re-check citations (no network)")
	return scoreCommand
}

// printScorecard writes the header, one line per task, and the headline (or the withheld line).
func printScorecard(output io.Writer, scorecardDTO dtos.ScorecardDTO) {
	fmt.Fprintf(output, "ForgeBench scorecard: %s (%d tasks: %d scored, %d blocked)\n",
		scorecardDTO.RunDirectory, len(scorecardDTO.Tasks), scorecardDTO.ScoredCount, scorecardDTO.BlockedCount)
	for _, taskDTO := range scorecardDTO.Tasks {
		fmt.Fprintln(output, formatScorecardTaskLine(taskDTO, scorecardDTO.CitationCheck))
	}
	if scorecardDTO.Headline == nil {
		fmt.Fprintf(output, "Headline withheld: %s blocked by infrastructure (fail-closed).\n", countTasksText(scorecardDTO.BlockedCount))
		return
	}
	printScorecardHeadline(output, *scorecardDTO.Headline, scorecardDTO.CitationCheck)
}

// countTasksText writes "1 task" or "2 tasks".
func countTasksText(taskCount int) string {
	if taskCount == 1 {
		return "1 task"
	}
	return fmt.Sprintf("%d tasks", taskCount)
}

// formatScorecardTaskLine writes the one line of a task.
func formatScorecardTaskLine(taskDTO dtos.ScorecardTaskDTO, citationCheck string) string {
	if taskDTO.Status == models.ScorecardTaskInfraBlocked {
		return fmt.Sprintf("%s: BLOCKED (%s)", taskDTO.TaskID, taskDTO.BlockedReason)
	}
	citationsText := "citations " + formatRatioText(taskDTO.Citations)
	if citationCheck == models.ScorecardCitationCheckSkipped {
		citationsText = "citations skipped"
	}
	parts := []string{
		"recall " + formatRatioText(taskDTO.Recall),
		fmt.Sprintf("questions %d", taskDTO.QuestionsAsked),
		"gaps found " + formatRatioText(taskDTO.GapRecall),
		"gap precision " + formatRatioText(taskDTO.GapPrecision),
		citationsText,
		"spec valid " + formatRatioText(taskDTO.SpecValidity),
		"verified " + yesNoText(taskDTO.Verified, "yes", "no"),
		formatOracleText(taskDTO),
		"false pass " + yesNoText(taskDTO.FalsePass, "YES", "no"),
		fmt.Sprintf("$%.2f", taskDTO.CostUSD),
		formatWallTimeText(taskDTO),
	}
	return taskDTO.TaskID + ": " + strings.Join(parts, " · ")
}

// formatOracleText writes "oracle 2/2 pass", "oracle 1/2 fail (O2)" or "oracle n/a" for a task without checks.
func formatOracleText(taskDTO dtos.ScorecardTaskDTO) string {
	if taskDTO.OracleChecks.Denominator == 0 {
		return "oracle " + benchScoreNotAvailableText
	}
	oracleText := "oracle " + formatRatioText(taskDTO.OracleChecks) + " pass"
	if !taskDTO.OracleSuccess {
		oracleText = "oracle " + formatRatioText(taskDTO.OracleChecks) + " fail"
		if len(taskDTO.OracleFailedCheckIDs) > 0 {
			oracleText += " (" + strings.Join(taskDTO.OracleFailedCheckIDs, ", ") + ")"
		}
	}
	return oracleText
}

// formatWallTimeText writes "11.5 min", plus "(over 15 min)" when the task missed the latency target.
func formatWallTimeText(taskDTO dtos.ScorecardTaskDTO) string {
	wallTimeText := fmt.Sprintf("%.1f min", taskDTO.WallMinutes)
	if !taskDTO.WithinLatencyTarget {
		wallTimeText += " (over " + benchScoreLatencyTargetText + ")"
	}
	return wallTimeText
}

// yesNoText picks one of two words.
func yesNoText(isTrue bool, trueText string, falseText string) string {
	if isTrue {
		return trueText
	}
	return falseText
}

// formatRatioText writes a rate as "n/d".
func formatRatioText(rate dtos.ScorecardRateDTO) string {
	return fmt.Sprintf("%d/%d", rate.Numerator, rate.Denominator)
}

// formatHeadlineRateText writes a rate as "0.75 (3/4)" or "n/a (0/0)".
func formatHeadlineRateText(rate dtos.ScorecardRateDTO) string {
	if rate.Value == nil {
		return fmt.Sprintf("%s (%s)", benchScoreNotAvailableText, formatRatioText(rate))
	}
	return fmt.Sprintf("%.2f (%s)", *rate.Value, formatRatioText(rate))
}

// printScorecardHeadline writes the headline lines.
func printScorecardHeadline(output io.Writer, headline dtos.ScorecardHeadlineDTO, citationCheck string) {
	citationText := formatHeadlineRateText(headline.CitationSupportRate)
	if citationCheck == models.ScorecardCitationCheckSkipped {
		citationText = "not run"
	}
	fmt.Fprintf(output, "Hidden-requirement recall: %s\n", formatHeadlineRateText(headline.HiddenRequirementRecall))
	fmt.Fprintf(output, "Question efficiency: %s\n", formatHeadlineRateText(headline.QuestionEfficiency))
	fmt.Fprintf(output, "Gap recall: %s\n", formatHeadlineRateText(headline.GapRecall))
	fmt.Fprintf(output, "Gap precision: %s\n", formatHeadlineRateText(headline.GapPrecision))
	fmt.Fprintf(output, "Citation support: %s\n", citationText)
	fmt.Fprintf(output, "Spec validity on first emit: %s\n", formatHeadlineRateText(headline.SpecValidityRate))
	fmt.Fprintf(output, "Verified rate: %s\n", formatHeadlineRateText(headline.VerifiedRate))
	fmt.Fprintf(output, "Oracle success: %s\n", formatHeadlineRateText(headline.OracleSuccessRate))
	fmt.Fprintf(output, "False-pass rate: %s\n", formatHeadlineRateText(headline.FalsePassRate))
	fmt.Fprintf(output, "Cost: $%.2f total, $%.2f per task\n", headline.TotalCostUSD, headline.MeanCostUSD)
	fmt.Fprintf(output, "Wall time: %.1f min mean, %.1f min max\n", headline.MeanWallMinutes, headline.MaxWallMinutes)
	fmt.Fprintf(output, "Under %s (easy tasks): %s\n", benchScoreLatencyTargetText, formatHeadlineRateText(headline.LatencyTargetMetRate))
}
