package monitorcommands

import (
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/services/monitor"
)

// NewReportCommand builds `forge report`. The wiring spec registers it.
func NewReportCommand(reportRenderService monitor.ReportRenderService) *cobra.Command {
	var reportFile string
	var outputFile string

	reportCommand := &cobra.Command{
		Use:   "report",
		Short: "Write the verification report as a self-contained HTML page",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the flags. A flag given empty still counts as given, so the service can reject it.
			options := monitor.ReportRenderOptions{
				ReportFile:      reportFile,
				ReportFileGiven: command.Flags().Changed("file"),
				OutputFile:      outputFile,
				OutputFileGiven: command.Flags().Changed("out"),
			}

			// 2. Call the service.
			renderedReportFile, err := reportRenderService.RenderReportFile(options)
			if err != nil {
				return err
			}

			// 3. Print where the page was written.
			fmt.Fprintf(command.OutOrStdout(), "Report written to %s (verdict: %s).\n", renderedReportFile.DisplayPath, renderedReportFile.Verdict)
			return nil
		},
	}

	reportCommand.Flags().StringVar(&reportFile, "file", "", "report JSON to render, relative to the project folder (default: the latest report)")
	reportCommand.Flags().StringVar(&outputFile, "out", "", "page to write, relative to the project folder (default: next to the report)")
	return reportCommand
}
