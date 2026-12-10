package deploycommands

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/deploy"
)

// The forge history layout (spec §4.10). There is no DTO and no --json: this spec owns no dtos file (D18).
const (
	historyNoVersionsText       = "No versions recorded yet."
	historyNoLiveVersionText    = "none"
	historySummaryFormat        = "%-7s %-11s %s  %-6s %-16s %s\n"
	historyIncompleteFormat     = "%-7s %s\n"
	historyTimeLayout           = "2006-01-02 15:04"
	historyTimeZoneSuffix       = " UTC"
	historyTriggerDetailFormat  = "        trigger:   %s\n"
	historyParentVersionFormat  = "        parent:    %s\n"
	historyDiffLocationFormat   = "        spec diff: %s\n"
	historyReportLocationFormat = "        report:    %s\n"
)

// NewHistoryCommand builds `forge history`: the timeline of every recorded version, newest first.
func NewHistoryCommand(versionService deploy.VersionService) *cobra.Command {
	historyCommand := &cobra.Command{
		Use:   "history",
		Short: "List every recorded workflow version, newest first, with its status",
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. forge history takes no positional arguments.
			if len(arguments) > 0 {
				return sharederrors.NewErrInvalidInput("arguments", "forge history takes no arguments")
			}

			// 2. Call the service.
			history, err := versionService.History()
			if err != nil {
				return err
			}

			// 3. Print the timeline.
			printVersionHistory(command.OutOrStdout(), history)
			return nil
		},
	}
	// Flag errors are ErrInvalidInput (exit 2), shared with forge deploy.
	historyCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return historyCommand
}

// printVersionHistory prints the header line, a blank line and every entry, or one line for an empty store.
func printVersionHistory(output io.Writer, history deploymodels.VersionHistory) {
	if len(history.Entries) == 0 {
		fmt.Fprintln(output, historyNoVersionsText)
		return
	}
	liveVersion := history.LiveVersion
	if liveVersion == "" {
		liveVersion = historyNoLiveVersionText
	}
	fmt.Fprintf(output, "Live version: %s\n\n", sharedcommands.StatusPrintableText(liveVersion))
	for _, entry := range history.Entries {
		printHistoryEntry(output, entry)
	}
}

// printHistoryEntry prints one summary line, then a detail line for every value that is set.
// Stored text goes through sharedcommands.StatusPrintableText, so a hand-edited file cannot send escape sequences.
func printHistoryEntry(output io.Writer, entry deploymodels.VersionHistoryEntry) {
	if entry.Status == deploymodels.VersionStatusIncomplete {
		fmt.Fprintf(output, historyIncompleteFormat, sharedcommands.StatusPrintableText(entry.Version), entry.Status)
		return
	}
	createdAt := entry.CreatedAt.UTC().Format(historyTimeLayout) + historyTimeZoneSuffix
	fmt.Fprintf(output, historySummaryFormat,
		sharedcommands.StatusPrintableText(entry.Version), sharedcommands.StatusPrintableText(entry.Status), createdAt,
		sharedcommands.StatusPrintableText(entry.Bump), sharedcommands.StatusPrintableText(entry.Trigger.Kind), sharedcommands.StatusPrintableText(entry.Verdict))
	printHistoryDetail(output, historyTriggerDetailFormat, entry.Trigger.Detail)
	printHistoryDetail(output, historyParentVersionFormat, entry.ParentVersion)
	printHistoryDetail(output, historyDiffLocationFormat, entry.DiffLocation)
	printHistoryDetail(output, historyReportLocationFormat, entry.ReportLocation)
}

// printHistoryDetail prints one indented detail line, only when the value is set.
func printHistoryDetail(output io.Writer, lineFormat string, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(output, lineFormat, sharedcommands.StatusPrintableText(value))
}
