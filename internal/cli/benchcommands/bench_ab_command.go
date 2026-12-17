package benchcommands

import (
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/mappers/benchmappers"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The column layout of the `forge bench ab` summary (spec S70 §4.7).
const (
	benchABColumnGap           = "  "
	benchABFirstArmColumnWidth = len("candidate")                 // the longer arm name
	benchABStatusColumnWidth   = len("error_infra")               // the longest arm status
	benchABMetricColumnWidth   = len("hidden_requirement_recall") // the longest metric name
	benchABValueColumnWidth    = len("baseline")
	benchABCandidateValueWidth = len("candidate")
	benchABUnavailableValue    = "n/a"
)

// NewBenchABCommand builds `forge bench ab --baseline <binary> --candidate <binary> [--tasks dir]
// [--filter text] [--out dir] [--task-timeout dur] [--workers n] [--ablation name] [--json]`; wiring adds it under `forge bench`.
func NewBenchABCommand(benchABService types.BenchABService) *cobra.Command {
	request := requests.BenchABRequest{}
	printAsJSON := false
	var maxCostUSD float64

	abCommand := &cobra.Command{
		Use:   "ab",
		Short: "Run two Forge builds on the same ForgeBench tasks and say whether the candidate may ship",
		Args:  requireNoBenchArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			if command.Flags().Changed("max-cost") {
				request.MaxCostUSD = &maxCostUSD
			}
			// 1. Check the shape of the input.
			if err := request.Validate(); err != nil {
				return err
			}

			// 2. Call the service; it runs both arms and applies the ship rule.
			result, err := benchABService.RunAB(command.Context(), request)

			// 3. Print the result whenever one came back, even with an error;
			//    Execute then prints the error once and exits with its code.
			if result != nil {
				resultDTO := benchmappers.ToABResultDTO(result)
				if printError := printBenchABResult(command.OutOrStdout(), resultDTO, printAsJSON); printError != nil {
					return printError
				}
			}
			return err
		},
	}
	abCommand.SetFlagErrorFunc(benchABFlagError)
	addBenchABFlags(abCommand, &request, &maxCostUSD, &printAsJSON)
	return abCommand
}

// addBenchABFlags registers the flags of `forge bench ab`; they fill the request, --max-cost and the --json switch.
func addBenchABFlags(abCommand *cobra.Command, request *requests.BenchABRequest, maxCostUSD *float64, printAsJSON *bool) {
	flags := abCommand.Flags()
	flags.StringVar(&request.BaselineBinary, "baseline", "", "the Forge binary to compare against (required)")
	flags.StringVar(&request.CandidateBinary, "candidate", "", "the Forge binary that wants to ship (required)")
	flags.StringVar(&request.TaskDirectory, "tasks", "", "folder of bench tasks (default: the embedded seed tasks)")
	flags.StringVar(&request.Filter, "filter", "", "comma list of task ids or categories to run (default: all)")
	flags.StringVar(&request.OutputDirectory, "out", bench.DefaultBenchOutputDirectory, "output folder, relative to the project folder")
	flags.DurationVar(&request.TaskTimeout, "task-timeout", bench.DefaultBenchTaskTimeout, "longest time one task may run, 1m to 6h")
	flags.IntVar(&request.Workers, "workers", requests.DefaultBenchABWorkers, "how many pairs run at once, 1 to 8")
	flags.StringVar(&request.Ablation, "ablation", "", "switch off one part of Forge for the candidate arm: "+shared.AblationNameList())
	flags.IntVar(&request.Repetitions, "repetitions", 1, "how many times each request runs, 1 to 5")
	flags.StringVar(&request.Models, "models", "", "comma list of model ids to run each request with")
	flags.Float64Var(maxCostUSD, "max-cost", 0, "stop starting new runs at this known cost in US dollars; required when a paid model may be used")
	flags.BoolVar(printAsJSON, "json", false, "print the result as JSON")
}

// benchABFlagError turns a flag Cobra cannot parse (e.g. --workers many) into bad input (exit 2).
func benchABFlagError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput("flags", err.Error())
}

// printBenchABResult prints the DTO as indented JSON or as the text summary.
func printBenchABResult(output io.Writer, resultDTO benchdtos.ABResultDTO, printAsJSON bool) error {
	if !printAsJSON {
		printBenchABSummary(output, resultDTO)
		return nil
	}
	return sharedcommands.PrintIndentedJSON(output, resultDTO)
}

// printBenchABSummary prints the run line, both arms, the ablation (only when there is one), the pair table,
// the metric table (only with a headline), the verdict with its reasons, and where ab_result.json is.
func printBenchABSummary(output io.Writer, resultDTO benchdtos.ABResultDTO) {
	fmt.Fprintf(output, "A/B run %s: %d pairs (baseline first in %d, candidate first in %d)\n",
		resultDTO.RunID, len(resultDTO.Pairs), resultDTO.BaselineFirstCount, resultDTO.CandidateFirstCount)
	fmt.Fprintf(output, "baseline:  %s (%s)\n", resultDTO.Baseline.BinaryPath, resultDTO.Baseline.Version)
	fmt.Fprintf(output, "candidate: %s (%s)\n", resultDTO.Candidate.BinaryPath, resultDTO.Candidate.Version)
	if resultDTO.Ablation != "" {
		fmt.Fprintf(output, "ablation:  %s (candidate arm only)\n", resultDTO.Ablation)
	}

	printBenchABPairTable(output, resultDTO.Pairs)
	if resultDTO.TenComparison != nil {
		printBenchCompareTable(output, *resultDTO.TenComparison)
	}
	if resultDTO.Headline != nil {
		printBenchABMetricTable(output, resultDTO.Headline.Comparisons)
	}

	fmt.Fprintf(output, "Verdict: %s\n", resultDTO.Verdict)
	if len(resultDTO.Reasons) > 0 {
		fmt.Fprintln(output, "Reasons:")
		for _, reason := range resultDTO.Reasons {
			fmt.Fprintf(output, "- %s\n", reason)
		}
	}
	fmt.Fprintf(output, "Result: %s\n", resultDTO.ResultPath)
}

// printBenchABPairTable prints one aligned line per pair: index, task, first arm and both arm statuses.
func printBenchABPairTable(output io.Writer, pairs []benchdtos.ABPairDTO) {
	indexWidth, taskWidth := benchABPairColumnWidths(pairs)
	printBenchABPairLine(output, indexWidth, taskWidth, "pair", "task", "first", "baseline", "candidate")
	for _, pair := range pairs {
		printBenchABPairLine(output, indexWidth, taskWidth,
			strconv.Itoa(pair.Index), pair.TaskID, pair.FirstArm, pair.Baseline.Status, pair.Candidate.Status)
	}
}

// printBenchABPairLine prints one line of the pair table.
func printBenchABPairLine(output io.Writer, indexWidth int, taskWidth int, index string, taskID string, firstArm string, baselineStatus string, candidateStatus string) {
	fmt.Fprintf(output, "%-*s%s%-*s%s%-*s%s%-*s%s%s\n",
		indexWidth, index, benchABColumnGap,
		taskWidth, taskID, benchABColumnGap,
		benchABFirstArmColumnWidth, firstArm, benchABColumnGap,
		benchABStatusColumnWidth, baselineStatus, benchABColumnGap,
		candidateStatus)
}

// benchABPairColumnWidths returns the widths of the pair and task columns, at least as wide as their headers.
func benchABPairColumnWidths(pairs []benchdtos.ABPairDTO) (indexWidth int, taskWidth int) {
	indexWidth = len("pair")
	taskWidth = len("task")
	for _, pair := range pairs {
		indexWidth = max(indexWidth, len(strconv.Itoa(pair.Index)))
		taskWidth = max(taskWidth, len(pair.TaskID))
	}
	return indexWidth, taskWidth
}

// printBenchABMetricTable prints one aligned line per compared metric; an unavailable value prints n/a.
func printBenchABMetricTable(output io.Writer, comparisons []benchdtos.ABMetricComparisonDTO) {
	printBenchABMetricLine(output, "metric", "baseline", "candidate", "status")
	for _, comparison := range comparisons {
		baselineText := benchABMetricValueText(comparison.BaselineAvailable, comparison.BaselineValue)
		candidateText := benchABMetricValueText(comparison.CandidateAvailable, comparison.CandidateValue)
		printBenchABMetricLine(output, comparison.Name, baselineText, candidateText, comparison.Status)
	}
}

// printBenchABMetricLine prints one line of the metric table.
func printBenchABMetricLine(output io.Writer, name string, baselineText string, candidateText string, status string) {
	fmt.Fprintf(output, "%-*s%s%-*s%s%-*s%s%s\n",
		benchABMetricColumnWidth, name, benchABColumnGap,
		benchABValueColumnWidth, baselineText, benchABColumnGap,
		benchABCandidateValueWidth, candidateText, benchABColumnGap,
		status)
}

// benchABMetricValueText is the value with four decimals, or n/a when it is unavailable.
func benchABMetricValueText(available bool, value float64) string {
	if !available {
		return benchABUnavailableValue
	}
	return strconv.FormatFloat(value, 'f', 4, 64)
}

// printBenchCompareTable prints the ten-request before/after score table.
func printBenchCompareTable(output io.Writer, comparison benchdtos.BenchCompareDTO) {
	fmt.Fprintf(output, "Before/after: pass rate %.2f -> %.2f\n", comparison.BaselinePassRate, comparison.CandidatePassRate)
	printBenchABMetricLine(output, "measure", "before", "after", "status")
	for _, row := range comparison.Rows {
		printBenchABMetricLine(output, row.Name, row.Before, row.After, row.Status)
		if row.Reason != "" && row.Status == benchmodels.ABComparisonNotCompared {
			fmt.Fprintf(output, "  %s: %s\n", row.Name, row.Reason)
		}
	}
}
