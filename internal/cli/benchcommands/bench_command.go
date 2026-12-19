package benchcommands

import (
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/types"
)

// benchSummaryColumnGap is the space between two columns of the bench run summary.
const benchSummaryColumnGap = "  "

// benchSummaryNoDetail is shown when a task has neither an exit code nor an infra reason.
const benchSummaryNoDetail = "-"

// NewBenchCommand returns `forge bench` with its `run` sub-command; wiring adds `score` (S66) and `ab` (S70).
// On its own it prints help that lists the sub-commands.
func NewBenchCommand(benchRunnerService types.BenchRunnerService) *cobra.Command {
	benchCommand := &cobra.Command{
		Use:   "bench",
		Short: "Run the ForgeBench tasks and keep their results",
	}

	benchCommand.AddCommand(newBenchRunCommand(benchRunnerService))
	return benchCommand
}

// newBenchRunCommand builds `forge bench run [--tasks dir] [--filter text] [--out dir] [--parallel n]
// [--task-timeout dur] [--binary path] [--label name]`.
func newBenchRunCommand(benchRunnerService types.BenchRunnerService) *cobra.Command {
	options := benchmodels.BenchRunOptions{}
	var maxCostUSD float64

	runCommand := &cobra.Command{
		Use:   "run",
		Short: "Run every ForgeBench task through forge exec, one isolated folder per task",
		Args:  requireNoBenchArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			if command.Flags().Changed("max-cost") {
				options.MaxCostUSD = &maxCostUSD
			}
			// 1. Call the service; it checks the options, loads the tasks and runs them.
			run, err := benchRunnerService.RunBench(command.Context(), options)

			// 2. Print the summary whenever a run came back, even with an error;
			//    Execute then prints the error once and exits with its code.
			if run != nil {
				printBenchRunSummary(command.OutOrStdout(), newBenchRunSummary(run))
			}
			return err
		},
	}

	flags := runCommand.Flags()
	flags.StringVar(&options.TasksDirectory, "tasks", "", "folder of bench tasks (default: the embedded seed tasks)")
	flags.StringVar(&options.Filter, "filter", "", "comma list of task ids or categories to run (default: all)")
	flags.StringVar(&options.OutputDirectory, "out", bench.DefaultBenchOutputDirectory, "output folder, relative to the project folder")
	flags.IntVar(&options.Parallelism, "parallel", bench.DefaultBenchParallelism, "how many tasks run at once, 1 to 8")
	flags.DurationVar(&options.TaskTimeout, "task-timeout", bench.DefaultBenchTaskTimeout, "longest time one task may run, 1m to 6h")
	flags.StringVar(&options.BinaryPath, "binary", "", "forge binary to run each task with (default: this forge)")
	flags.StringVar(&options.Label, "label", "", "optional run label, e.g. baseline")
	flags.IntVar(&options.Repetitions, "repetitions", 1, "how many times each request runs, 1 to 5")
	flags.StringVar(&options.Models, "models", "", "comma list of model ids to run each request with")
	flags.Float64Var(&maxCostUSD, "max-cost", 0, "stop starting new runs at this known cost in US dollars; required with --models")
	return runCommand
}

// requireNoBenchArguments refuses any positional argument with ErrInvalidInput (exit 2).
func requireNoBenchArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", "forge bench "+command.Name()+" takes no arguments (use the flags)")
}

// benchRunSummary is what forge bench run prints about a run.
type benchRunSummary struct {
	RunID       string
	TaskCount   int
	Counts      benchmodels.BenchRunCounts
	Rows        []benchRunSummaryRow
	ResultsPath string
}

// benchRunSummaryRow is one task line of the summary.
type benchRunSummaryRow struct {
	TaskID string
	Status string
	Detail string // "exit n", or the infra reason
	Wall   string // "250s"
}

// newBenchRunSummary builds the printed summary from the returned run.
func newBenchRunSummary(run *benchmodels.BenchRun) benchRunSummary {
	rows := []benchRunSummaryRow{}
	for _, taskRun := range run.Tasks {
		rowName := taskRun.TaskID
		if taskRun.CombinationID != "" {
			rowName = taskRun.CombinationID
		}
		if taskRun.Model != "" {
			rowName += " [" + taskRun.Model + "]"
		}
		if taskRun.Repetition > 1 {
			rowName += fmt.Sprintf(" #%d", taskRun.Repetition)
		}
		rows = append(rows, benchRunSummaryRow{
			TaskID: rowName,
			Status: string(taskRun.Status),
			Detail: benchTaskDetail(taskRun),
			Wall:   strconv.FormatFloat(taskRun.WallSeconds, 'f', 0, 64) + "s",
		})
	}
	return benchRunSummary{
		RunID:       run.RunID,
		TaskCount:   len(run.Tasks),
		Counts:      run.Counts,
		Rows:        rows,
		ResultsPath: bench.BenchRunFilePath(run.OutputDirectory, run.RunID),
	}
}

// benchTaskDetail is the infra reason of an error_infra task, or "exit n" for a task whose child exited.
func benchTaskDetail(taskRun benchmodels.BenchTaskRun) string {
	if taskRun.Status == benchmodels.BenchTaskStatusErrorInfra || taskRun.Status == benchmodels.BenchTaskStatusNotRun {
		return string(taskRun.InfraReason)
	}
	if taskRun.ExitCode < 0 {
		return benchSummaryNoDetail
	}
	return "exit " + strconv.Itoa(taskRun.ExitCode)
}

// printBenchRunSummary prints the headline, one aligned line per task and where run.json is.
func printBenchRunSummary(output io.Writer, summary benchRunSummary) {
	if summary.Counts.NotRun > 0 {
		fmt.Fprintf(output, "Bench run %s: %d tasks · %d completed · %d error_infra · %d cancelled · %d not_run\n",
			summary.RunID, summary.TaskCount, summary.Counts.Completed, summary.Counts.ErrorInfra, summary.Counts.Cancelled, summary.Counts.NotRun)
	} else {
		fmt.Fprintf(output, "Bench run %s: %d tasks · %d completed · %d error_infra · %d cancelled\n",
			summary.RunID, summary.TaskCount, summary.Counts.Completed, summary.Counts.ErrorInfra, summary.Counts.Cancelled)
	}

	taskIDWidth, statusWidth, detailWidth := benchSummaryColumnWidths(summary.Rows)
	for _, row := range summary.Rows {
		fmt.Fprintf(output, "  %-*s%s%-*s%s%-*s%s%s\n",
			taskIDWidth, row.TaskID, benchSummaryColumnGap,
			statusWidth, row.Status, benchSummaryColumnGap,
			detailWidth, row.Detail, benchSummaryColumnGap, row.Wall)
	}
	fmt.Fprintf(output, "Results: %s\n", summary.ResultsPath)
}

// benchSummaryColumnWidths returns the longest task id, status and detail, so the columns line up.
func benchSummaryColumnWidths(rows []benchRunSummaryRow) (taskIDWidth int, statusWidth int, detailWidth int) {
	for _, row := range rows {
		taskIDWidth = max(taskIDWidth, len(row.TaskID))
		statusWidth = max(statusWidth, len(row.Status))
		detailWidth = max(detailWidth, len(row.Detail))
	}
	return taskIDWidth, statusWidth, detailWidth
}
