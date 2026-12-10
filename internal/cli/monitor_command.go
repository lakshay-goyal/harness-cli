package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/services/monitor"
)

// The layout of the `forge monitor` text output (§4.6).
const (
	monitorHeaderFormat       = "monitors for spec %s (%s, %d runs since deploy)\n"
	monitorCheckLineFormat    = "  %-12s  %-7s  %-34s  %s\n"
	monitorShortSpecHashChars = 12
	monitorFixturesHeading    = "regression fixtures captured:"
	monitorNotesHeading       = "notes:"
	monitorListItemFormat     = "  %s\n"
	monitorAlertsFormat       = "alerts written: %d\n"
)

// newMonitorCommand builds `forge monitor` without failure notifications (S55's shape).
func newMonitorCommand(monitorService monitor.MonitorService) *cobra.Command {
	return newMonitorCommandWithNotifications(monitorService, nil)
}

// newMonitorCommandWithNotifications builds `forge monitor [--json]`. A nil notification service means no
// notifications are shown.
func newMonitorCommandWithNotifications(monitorService monitor.MonitorService,
	notificationQueryService monitor.FailureNotificationQueryService) *cobra.Command {
	var printAsJSON bool

	monitorCommand := &cobra.Command{
		Use:   "monitor",
		Short: "Check the deployed workflow's monitors and capture failed runs as regression fixtures",
		Args:  requireNoCommandArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once. A tripped monitor still returns the full report with its error.
			report, err := monitorService.CheckMonitors(command.Context())
			if len(report.Checks) == 0 {
				return err
			}

			// 2. Map to a DTO, with the notifications the user has not seen yet.
			reportDTO := mappers.ToMonitorReportDTO(report)
			reportDTO.Notifications = takeUnseenNotificationDTOs(command, notificationQueryService)

			// 3. Print it, then return the service's error (exit 6 when a monitor tripped).
			if printAsJSON {
				if printError := printIndentedJSON(command.OutOrStdout(), reportDTO); printError != nil {
					return printError
				}
				return err
			}
			printMonitorReportText(command.OutOrStdout(), reportDTO)
			printNotificationBlock(command.OutOrStdout(), reportDTO.Notifications)
			return err
		},
	}

	monitorCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the report as JSON")
	monitorCommand.SetFlagErrorFunc(commandFlagError)
	return monitorCommand
}

// printMonitorReportText prints the header, one line per check, the new fixtures, the notes and the alert count.
func printMonitorReportText(output io.Writer, reportDTO dtos.MonitorReportDTO) {
	fmt.Fprintf(output, monitorHeaderFormat, monitorShortSpecHash(reportDTO.SpecHash), reportDTO.DeploymentStatus, reportDTO.RunsSinceDeploy)
	for _, check := range reportDTO.Checks {
		fmt.Fprintf(output, monitorCheckLineFormat, check.Name, check.Status, statusPrintableText(monitorShownValue(check)), statusPrintableText(check.Threshold))
	}
	printMonitorList(output, monitorFixturesHeading, reportDTO.NewRegressionFixtures)
	printMonitorList(output, monitorNotesHeading, reportDTO.Notes)
	fmt.Fprintf(output, monitorAlertsFormat, reportDTO.AlertsWritten)
}

// monitorShownValue is the check's value, or its message when the check is unknown (it has no value to show).
func monitorShownValue(check dtos.MonitorCheckDTO) string {
	if check.Status == models.MonitorStatusUnknown {
		return check.Message
	}
	return check.Value
}

// printMonitorList prints a heading and one indented line per item; an empty list prints nothing.
func printMonitorList(output io.Writer, heading string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(output, heading)
	for _, item := range items {
		fmt.Fprintf(output, monitorListItemFormat, statusPrintableText(item))
	}
}

// monitorShortSpecHash is the first 12 characters of the spec hash, the way Forge shows a spec.
func monitorShortSpecHash(specHash string) string {
	if len(specHash) <= monitorShortSpecHashChars {
		return specHash
	}
	return specHash[:monitorShortSpecHashChars]
}
