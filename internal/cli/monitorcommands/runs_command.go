package monitorcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/mappers/deploymappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/types"
)

// The words `forge runs` prints.
const (
	runsNoRunsText       = "No runs yet."
	runsNotAFireTimeText = "not a fire time"
	runsCanaryWord       = "canary"
)

// NewRunsCommand builds `forge runs` without failure notifications (S51's shape).
func NewRunsCommand(runQueryService types.RunQueryService, deployService types.DeployService) *cobra.Command {
	return NewRunsCommandWithNotifications(runQueryService, deployService, nil)
}

// NewRunsCommandWithNotifications builds `forge runs [--limit n] [--json]` and its sub-command
// `forge runs start [--scheduled]`. A nil notification service means no notifications are shown.
func NewRunsCommandWithNotifications(runQueryService types.RunQueryService, deployService types.DeployService,
	notificationQueryService types.FailureNotificationQueryService) *cobra.Command {
	var limit int
	var printAsJSON bool

	runsCommand := &cobra.Command{
		Use:   "runs",
		Short: "List the deployed workflow's runs, newest first",
		Args:  sharedcommands.RequireNoCommandArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once; it checks the limit.
			entries, err := runQueryService.ListRuns(limit)
			if err != nil {
				return err
			}

			// 2. Map to a DTO, with the notifications the user has not seen yet.
			runListDTO := deploymappers.ToRunListDTO(entries)
			runListDTO.Notifications = takeUnseenNotificationDTOs(command, notificationQueryService)

			// 3. Print it as JSON or as one row per run, then the notification block.
			if printAsJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), runListDTO)
			}
			printRunListText(command.OutOrStdout(), runListDTO)
			printNotificationBlock(command.OutOrStdout(), runListDTO.Notifications)
			return nil
		},
	}

	runsCommand.Flags().IntVar(&limit, "limit", deploy.DefaultRunListLimit, "how many runs to show, 1 to 1000")
	runsCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the runs as JSON")
	runsCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	runsCommand.AddCommand(newRunsStartCommand(deployService))
	return runsCommand
}

// newRunsStartCommand builds `forge runs start [--scheduled]`, the command the scheduler entry runs.
func newRunsStartCommand(deployService types.DeployService) *cobra.Command {
	var scheduled bool

	startCommand := &cobra.Command{
		Use:   "start",
		Short: "Run the deployed workflow once (--scheduled: only when a fire time is due)",
		Args:  sharedcommands.RequireNoCommandArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once.
			outcome, err := deployService.StartRun(command.Context(), scheduled)
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print one line, and one more when something did not work.
			outcomeDTO := deploymappers.ToRunOutcomeDTO(outcome)
			fmt.Fprintln(command.OutOrStdout(), runsOutcomeText(outcomeDTO))
			sharedcommands.PrintWarning(command.OutOrStdout(), outcomeDTO.Warning)
			return nil
		},
	}

	startCommand.Flags().BoolVar(&scheduled, "scheduled", false, "started by the scheduler: run only when a fire time is due")
	startCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return startCommand
}

// printRunListText prints one row per run, or "No runs yet.".
func printRunListText(output io.Writer, runListDTO deploydtos.RunListDTO) {
	if len(runListDTO.Runs) == 0 {
		fmt.Fprintln(output, runsNoRunsText)
		return
	}
	for _, runRow := range runListDTO.Runs {
		fmt.Fprintln(output, runsRowText(runRow))
	}
}

// runsRowText is "run-… succeeded schedule canary 2026-11-30T12:00:02Z", with the error code and the reason of a refused run
// at the end when set.
func runsRowText(runRow deploydtos.RunRowDTO) string {
	parts := []string{runRow.RunID, runRow.Status, runRow.Trigger}
	if runRow.Canary {
		parts = append(parts, runsCanaryWord)
	}
	parts = append(parts, runRow.StartedAt)
	if runRow.ErrorCode != "" {
		parts = append(parts, runRow.ErrorCode)
	}
	text := strings.Join(parts, " ")
	if runRow.Reason != "" {
		text += ": " + runRow.Reason
	}
	return sharedcommands.StatusPrintableText(text)
}

// runsOutcomeText is the one line `runs start`, `approve` and `reject` print about a run:
// "not a fire time", "Run run-… skipped: <reason>" or "Run run-… <status> (<error code>) (canary g of n)".
func runsOutcomeText(outcomeDTO deploydtos.RunOutcomeDTO) string {
	if outcomeDTO.RunID == "" {
		return runsNotAFireTimeText
	}
	text := "Run " + outcomeDTO.RunID + " " + outcomeDTO.Status
	if outcomeDTO.Status == deploymodels.RunStatusSkipped || outcomeDTO.Status == deploymodels.RunStatusRefused {
		return sharedcommands.StatusPrintableText(text + ": " + outcomeDTO.Reason)
	}
	if outcomeDTO.ErrorCode != "" {
		text += " (" + outcomeDTO.ErrorCode + ")"
	}
	if outcomeDTO.Canary && outcomeDTO.DeploymentStatus == deploymodels.DeploymentStatusCanary {
		text += fmt.Sprintf(" (canary %d of %d)", outcomeDTO.GoodCanaryRuns, outcomeDTO.CanaryRunsRequired)
	}
	return sharedcommands.StatusPrintableText(text)
}
