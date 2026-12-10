package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/services"
)

// The words `forge runs` prints.
const (
	runsNoRunsText       = "No runs yet."
	runsNotAFireTimeText = "not a fire time"
	runsCanaryWord       = "canary"
)

// newRunsCommand builds `forge runs` without failure notifications (S51's shape).
func newRunsCommand(runQueryService services.RunQueryService, deployService services.DeployService) *cobra.Command {
	return newRunsCommandWithNotifications(runQueryService, deployService, nil)
}

// newRunsCommandWithNotifications builds `forge runs [--limit n] [--json]` and its sub-command
// `forge runs start [--scheduled]`. A nil notification service means no notifications are shown.
func newRunsCommandWithNotifications(runQueryService services.RunQueryService, deployService services.DeployService,
	notificationQueryService services.FailureNotificationQueryService) *cobra.Command {
	var limit int
	var printAsJSON bool

	runsCommand := &cobra.Command{
		Use:   "runs",
		Short: "List the deployed workflow's runs, newest first",
		Args:  requireNoDeployArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once; it checks the limit.
			entries, err := runQueryService.ListRuns(limit)
			if err != nil {
				return err
			}

			// 2. Map to a DTO, with the notifications the user has not seen yet.
			runListDTO := mappers.ToRunListDTO(entries)
			runListDTO.Notifications = takeUnseenNotificationDTOs(command, notificationQueryService)

			// 3. Print it as JSON or as one row per run, then the notification block.
			if printAsJSON {
				return printDeployJSON(command.OutOrStdout(), runListDTO)
			}
			printRunListText(command.OutOrStdout(), runListDTO)
			printNotificationBlock(command.OutOrStdout(), runListDTO.Notifications)
			return nil
		},
	}

	runsCommand.Flags().IntVar(&limit, "limit", services.DefaultRunListLimit, "how many runs to show, 1 to 1000")
	runsCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the runs as JSON")
	runsCommand.SetFlagErrorFunc(deployFlagError)
	runsCommand.AddCommand(newRunsStartCommand(deployService))
	return runsCommand
}

// newRunsStartCommand builds `forge runs start [--scheduled]`, the command the scheduler entry runs.
func newRunsStartCommand(deployService services.DeployService) *cobra.Command {
	var scheduled bool

	startCommand := &cobra.Command{
		Use:   "start",
		Short: "Run the deployed workflow once (--scheduled: only when a fire time is due)",
		Args:  requireNoDeployArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once.
			outcome, err := deployService.StartRun(command.Context(), scheduled)
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print one line.
			fmt.Fprintln(command.OutOrStdout(), runsOutcomeText(mappers.ToRunOutcomeDTO(outcome)))
			return nil
		},
	}

	startCommand.Flags().BoolVar(&scheduled, "scheduled", false, "started by the scheduler: run only when a fire time is due")
	startCommand.SetFlagErrorFunc(deployFlagError)
	return startCommand
}

// printRunListText prints one row per run, or "No runs yet.".
func printRunListText(output io.Writer, runListDTO dtos.RunListDTO) {
	if len(runListDTO.Runs) == 0 {
		fmt.Fprintln(output, runsNoRunsText)
		return
	}
	for _, runRow := range runListDTO.Runs {
		fmt.Fprintln(output, runsRowText(runRow))
	}
}

// runsRowText is "run-… succeeded schedule canary 2026-11-30T12:00:02Z", with the error code at the end when set.
func runsRowText(runRow dtos.RunRowDTO) string {
	parts := []string{runRow.RunID, runRow.Status, runRow.Trigger}
	if runRow.Canary {
		parts = append(parts, runsCanaryWord)
	}
	parts = append(parts, runRow.StartedAt)
	if runRow.ErrorCode != "" {
		parts = append(parts, runRow.ErrorCode)
	}
	return statusPrintableText(strings.Join(parts, " "))
}

// runsOutcomeText is the one line `runs start`, `approve` and `reject` print about a run:
// "not a fire time", "Run run-… skipped: <reason>" or "Run run-… <status> (<error code>) (canary g of n)".
func runsOutcomeText(outcomeDTO dtos.RunOutcomeDTO) string {
	if outcomeDTO.RunID == "" {
		return runsNotAFireTimeText
	}
	text := "Run " + outcomeDTO.RunID + " " + outcomeDTO.Status
	if outcomeDTO.Status == models.RunStatusSkipped || outcomeDTO.Status == models.RunStatusRefused {
		return statusPrintableText(text + ": " + outcomeDTO.Reason)
	}
	if outcomeDTO.ErrorCode != "" {
		text += " (" + outcomeDTO.ErrorCode + ")"
	}
	if outcomeDTO.Canary && outcomeDTO.DeploymentStatus == models.DeploymentStatusCanary {
		text += fmt.Sprintf(" (canary %d of %d)", outcomeDTO.GoodCanaryRuns, outcomeDTO.CanaryRunsRequired)
	}
	return statusPrintableText(text)
}

// takeUnseenNotificationDTOs asks the notification service once for the unseen notifications. A failure is a
// `warning:` line on the error output and never changes the exit code (R25). A nil service asks for nothing.
func takeUnseenNotificationDTOs(command *cobra.Command, notificationQueryService services.FailureNotificationQueryService) []dtos.NotificationDTO {
	if notificationQueryService == nil {
		return nil
	}
	notifications, err := notificationQueryService.TakeUnseenNotifications(command.Context())
	if err != nil {
		fmt.Fprintf(command.ErrOrStderr(), "warning: %v\n", err)
	}
	return mappers.ToNotificationDTOs(notifications)
}

// printNotificationBlock prints the "Notifications (n new):" block, or nothing when there are none (§4.6).
func printNotificationBlock(output io.Writer, notificationDTOs []dtos.NotificationDTO) {
	if len(notificationDTOs) == 0 {
		return
	}
	countText := fmt.Sprintf("%d new", len(notificationDTOs))
	if len(notificationDTOs) >= services.MaxUnseenNotificationsShown {
		countText += ", more to come"
	}
	fmt.Fprintf(output, "Notifications (%s):\n", countText)
	for _, notificationDTO := range notificationDTOs {
		fmt.Fprintf(output, "  %s  %s (%s)  %s\n", notificationDTO.At, notificationDTO.Event, notificationDTO.Channel, notificationDTO.Message)
	}
}
