package monitorcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/mappers/deploymappers"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/types"
)

// logsOutputSeparator comes before the run's node output.
const logsOutputSeparator = "--- output ---"

// NewLogsCommand builds `forge logs <run-id> [--json]`.
func NewLogsCommand(runQueryService types.RunQueryService) *cobra.Command {
	var printAsJSON bool

	logsCommand := &cobra.Command{
		Use:   "logs <run-id>",
		Short: "Show one run: its index entries, trace and redacted output",
		Args:  sharedcommands.RequireOneRunID,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once; it checks the run id.
			runLog, err := runQueryService.GetRunLog(arguments[0])
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as text.
			runLogDTO := deploymappers.ToRunLogDTO(runLog)
			if printAsJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), runLogDTO)
			}
			printRunLogText(command.OutOrStdout(), runLogDTO)
			return nil
		},
	}

	logsCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the log as JSON, with each span's output")
	logsCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return logsCommand
}

// printRunLogText prints the index rows, the version line, one row per span, then the output.
func printRunLogText(output io.Writer, runLogDTO deploydtos.RunLogDTO) {
	for _, runRow := range runLogDTO.Entries {
		fmt.Fprintln(output, runsRowText(runRow))
	}
	if runLogDTO.Version != "" || runLogDTO.SpecHash != "" {
		fmt.Fprintf(output, "Version: %s Spec: %s\n", sharedcommands.StatusPrintableText(runLogDTO.Version), sharedcommands.StatusPrintableText(runLogDTO.SpecHash))
	}
	for _, span := range runLogDTO.Spans {
		fmt.Fprintln(output, runLogSpanText(span))
	}
	fmt.Fprintln(output, logsOutputSeparator)
	for _, line := range strings.Split(strings.TrimSuffix(runLogDTO.Output, "\n"), "\n") {
		fmt.Fprintln(output, sharedcommands.StatusPrintableText(line))
	}
}

// runLogSpanText is "draft ok 1840ms $0.0123", with the error code at the end when set.
func runLogSpanText(span deploydtos.SpanDTO) string {
	text := fmt.Sprintf("%s %s %dms %s", span.NodeID, span.Status, span.LatencyMS, runLogSpanCostText(span))
	if span.ErrorCode != "" {
		text += " " + span.ErrorCode
	}
	return sharedcommands.StatusPrintableText(text)
}

// smallestLogsCostUSD is the smallest cost that does not round to $0.0000.
const smallestLogsCostUSD = 0.00005

// runLogSpanCostText is the cost of one span. A price from a list is marked as an estimate, and a model call without a
// known price shows "unknown (1200 tokens)", after the dollars of the calls that have one.
func runLogSpanCostText(span deploydtos.SpanDTO) string {
	dollarText := fmt.Sprintf("$%.4f", span.CostUSD)
	if span.CostUSD > 0 && span.CostUSD < smallestLogsCostUSD {
		dollarText = "<$0.0001"
	}
	if span.CostSource == "" {
		return dollarText // no model call, or a span of an older Forge
	}
	if span.CostSource != types.CostSourceUnknown {
		return dollarText + sharedmappers.EstimateSuffix
	}
	unknownText := sharedmappers.UnknownCostText(span.Tokens)
	if span.CostUSD <= 0 {
		return unknownText
	}
	return dollarText + sharedmappers.EstimateSuffix + " + " + unknownText
}
