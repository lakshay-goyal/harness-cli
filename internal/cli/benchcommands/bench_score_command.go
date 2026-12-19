package benchcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/mappers/benchmappers"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/types"
)

// The words and limits of the printed scorecard.
const (
	benchScoreLatencyTargetText = "15 min"
	benchScoreNotAvailableText  = "n/a"
)

// NewBenchScoreCommand returns "score", which S68 adds under S67's "forge bench" command.
func NewBenchScoreCommand(benchScorecardService types.BenchScorecardService) *cobra.Command {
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
				return sharederrors.NewErrInvalidInput("arguments", "expected exactly one run directory")
			}
			// 2. Read the input into a request and call the service once.
			request := types.ScoreRunRequest{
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
			scorecardDTO := benchmappers.ToScorecardDTO(scorecard)
			printScorecard(command.OutOrStdout(), scorecardDTO)
			// 4. A withheld headline is printed first, then it is reported as an error (exit 7).
			if !scorecardDTO.HeadlinePublished {
				return bencherrors.NewErrScorecardHeadlineWithheld(scorecardDTO.BlockedTaskIDs)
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
func printScorecard(output io.Writer, scorecardDTO benchdtos.ScorecardDTO) {
	fmt.Fprintf(output, "ForgeBench scorecard: %s (%d tasks: %d scored, %d blocked)\n",
		scorecardDTO.RunDirectory, len(scorecardDTO.Tasks), scorecardDTO.ScoredCount, scorecardDTO.BlockedCount)
	for _, taskDTO := range scorecardDTO.Tasks {
		fmt.Fprintln(output, formatScorecardTaskLine(taskDTO, scorecardDTO.CitationCheck))
		if len(taskDTO.Measures) > 0 {
			fmt.Fprintln(output, formatScorecardMeasuresLine(taskDTO))
		}
	}
	if scorecardDTO.Headline == nil {
		fmt.Fprintf(output, "Headline withheld: %s blocked by infrastructure (fail-closed).\n", benchScoreCountTasksText(scorecardDTO.BlockedCount))
	} else {
		printScorecardHeadline(output, *scorecardDTO.Headline, scorecardDTO.CitationCheck)
	}
	if scorecardDTO.Summary != nil {
		printBenchScoreSummary(output, *scorecardDTO.Summary)
	}
}

// benchScoreCountTasksText writes "1 task" or "2 tasks".
func benchScoreCountTasksText(taskCount int) string {
	if taskCount == 1 {
		return "1 task"
	}
	return fmt.Sprintf("%d tasks", taskCount)
}

// formatScorecardTaskLine writes the one line of a task.
func formatScorecardTaskLine(taskDTO benchdtos.ScorecardTaskDTO, citationCheck string) string {
	if taskDTO.Status == benchmodels.ScorecardTaskInfraBlocked {
		return fmt.Sprintf("%s: BLOCKED (%s)", taskDTO.TaskID, taskDTO.BlockedReason)
	}
	citationsText := "citations " + benchScoreRatioText(taskDTO.Citations)
	if citationCheck == benchmodels.ScorecardCitationCheckSkipped {
		citationsText = "citations skipped"
	}
	parts := []string{
		"recall " + benchScoreRatioText(taskDTO.Recall),
		fmt.Sprintf("questions %d", taskDTO.QuestionsAsked),
		"gaps found " + benchScoreRatioText(taskDTO.GapRecall),
		"gap precision " + benchScoreRatioText(taskDTO.GapPrecision),
		citationsText,
		"spec valid " + benchScoreRatioText(taskDTO.SpecValidity),
		"verified " + benchScoreYesNoText(taskDTO.Verified, "yes", "no"),
		benchScoreOracleText(taskDTO),
		"false pass " + benchScoreYesNoText(taskDTO.FalsePass, "YES", "no"),
		sharedmappers.CostText(sharedmappers.CostParts{KnownUSD: taskDTO.CostUSD, UnknownTokens: taskDTO.UnknownCostTokens,
			HasUnknown: taskDTO.HasUnknownCost, IsEstimate: taskDTO.CostIsEstimate}),
		benchScoreWallTimeText(taskDTO),
	}
	line := taskDTO.TaskID + ": " + strings.Join(parts, " · ")
	if len(taskDTO.Measures) > 0 {
		if taskDTO.Passed {
			line += " · PASS"
		} else {
			line += " · FAIL"
		}
	}
	return line
}

// formatScorecardMeasuresLine prints each measure with its passed, failed or not_measured outcome and reason.
func formatScorecardMeasuresLine(taskDTO benchdtos.ScorecardTaskDTO) string {
	parts := []string{}
	for _, measure := range taskDTO.Measures {
		text := measure.Name + " " + measure.Outcome
		if measure.Reason != "" {
			text += " (" + measure.Reason + ")"
		}
		parts = append(parts, text)
	}
	identity := taskDTO.TaskID
	if taskDTO.CombinationID != "" {
		identity = taskDTO.CombinationID
	}
	if taskDTO.Model != "" {
		identity += " [" + taskDTO.Model + "]"
	}
	if taskDTO.Repetition > 1 {
		identity += " #" + fmt.Sprintf("%d", taskDTO.Repetition)
	}
	return "  " + identity + ": " + strings.Join(parts, " · ")
}

// printBenchScoreSummary prints results per request, framework, model and total.
func printBenchScoreSummary(output io.Writer, summary benchdtos.BenchScoreSummaryDTO) {
	fmt.Fprintf(output, "Pass rate: %.2f (%d/%d requests), %.2f runs (%d/%d), lowest %.2f highest %.2f, %d not run\n",
		summary.Total.PassRate, summary.Total.RequestsPassed, summary.Total.RequestsTotal, summary.Total.RunsPassRate,
		summary.Total.RunsPassed, summary.Total.RunsTotal, summary.Total.Lowest, summary.Total.Highest, summary.Total.NotRun)
	printBenchScoreGroup(output, "Request", summary.Requests)
	printBenchScoreGroup(output, "Framework", summary.Frameworks)
	printBenchScoreGroup(output, "Model", summary.Models)
}

// printBenchScoreGroup prints one group of summary rows.
func printBenchScoreGroup(output io.Writer, label string, rows []benchdtos.BenchScoreRowDTO) {
	for _, row := range rows {
		fmt.Fprintf(output, "%s %s: %.2f (%d/%d requests), %.2f runs (%d/%d), lowest %.2f highest %.2f",
			label, row.Key, row.PassRate, row.RequestsPassed, row.RequestsTotal, row.RunsPassRate, row.RunsPassed, row.RunsTotal,
			row.Lowest, row.Highest)
		if row.RequestsNotRun > 0 {
			fmt.Fprintf(output, ", %d request(s) not run", row.RequestsNotRun)
		}
		if row.NotRun > 0 {
			fmt.Fprintf(output, ", %d not run", row.NotRun)
		}
		fmt.Fprintln(output)
	}
}

// benchScoreOracleText writes "oracle 2/2 pass", "oracle 1/2 fail (O2)" or "oracle n/a" for a task without checks.
// When the simulation did not pass, the reason follows the failed check ids.
func benchScoreOracleText(taskDTO benchdtos.ScorecardTaskDTO) string {
	if taskDTO.OracleChecks.Denominator == 0 {
		return "oracle " + benchScoreNotAvailableText
	}
	oracleText := "oracle " + benchScoreRatioText(taskDTO.OracleChecks) + " pass"
	if !taskDTO.OracleSuccess {
		oracleText = "oracle " + benchScoreRatioText(taskDTO.OracleChecks) + " fail"
		if len(taskDTO.OracleFailedCheckIDs) > 0 {
			failedText := strings.Join(taskDTO.OracleFailedCheckIDs, ", ")
			if taskDTO.OracleReason != "" {
				failedText += ": " + taskDTO.OracleReason
			}
			oracleText += " (" + failedText + ")"
		}
	}
	return oracleText
}

// benchScoreWallTimeText writes "11.5 min", plus "(over 15 min)" when the task missed the latency target.
func benchScoreWallTimeText(taskDTO benchdtos.ScorecardTaskDTO) string {
	wallTimeText := fmt.Sprintf("%.1f min", taskDTO.WallMinutes)
	if !taskDTO.WithinLatencyTarget {
		wallTimeText += " (over " + benchScoreLatencyTargetText + ")"
	}
	return wallTimeText
}

// benchScoreYesNoText picks one of two words.
func benchScoreYesNoText(isTrue bool, trueText string, falseText string) string {
	if isTrue {
		return trueText
	}
	return falseText
}

// benchScoreRatioText writes a rate as "n/d".
func benchScoreRatioText(rate benchdtos.ScorecardRateDTO) string {
	return fmt.Sprintf("%d/%d", rate.Numerator, rate.Denominator)
}

// formatHeadlineRateText writes a rate as "0.75 (3/4)" or "n/a (0/0)".
func formatHeadlineRateText(rate benchdtos.ScorecardRateDTO) string {
	if rate.Value == nil {
		return fmt.Sprintf("%s (%s)", benchScoreNotAvailableText, benchScoreRatioText(rate))
	}
	return fmt.Sprintf("%.2f (%s)", *rate.Value, benchScoreRatioText(rate))
}

// printScorecardHeadline writes the headline lines.
func printScorecardHeadline(output io.Writer, headline benchdtos.ScorecardHeadlineDTO, citationCheck string) {
	citationText := formatHeadlineRateText(headline.CitationSupportRate)
	if citationCheck == benchmodels.ScorecardCitationCheckSkipped {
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
	printScorecardCost(output, headline)
	fmt.Fprintf(output, "Wall time: %.1f min mean, %.1f min max\n", headline.MeanWallMinutes, headline.MaxWallMinutes)
	fmt.Fprintf(output, "Under %s (easy tasks): %s\n", benchScoreLatencyTargetText, formatHeadlineRateText(headline.LatencyTargetMetRate))
}

// printScorecardCost writes the cost line. With tokens of unknown price there is no mean cost per task, because the
// total is not known. A cost recorded by an older Forge gets its own line.
func printScorecardCost(output io.Writer, headline benchdtos.ScorecardHeadlineDTO) {
	totalText := sharedmappers.CostText(sharedmappers.CostParts{KnownUSD: headline.TotalCostUSD, UnknownTokens: headline.UnknownCostTokens,
		HasUnknown: headline.HasUnknownCost, IsEstimate: headline.CostIsEstimate})
	meanText := sharedmappers.CostText(sharedmappers.CostParts{KnownUSD: headline.MeanCostUSD, IsEstimate: headline.CostIsEstimate})
	if headline.HasUnknownCost || headline.UnknownCostTokens > 0 {
		meanText = "unknown"
	}
	fmt.Fprintf(output, "Cost: %s total, %s per task\n", totalText, meanText)
	if headline.LegacyCostUSD > 0 {
		fmt.Fprintf(output, "Legacy cost: %s\n", sharedmappers.LegacyCostText(headline.LegacyCostUSD))
	}
}
