package monitorcommands

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/mappers/monitormappers"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/types"
)

// The lines forge update prints (spec S63 §4.8).
const (
	updateCanaryHeadlineFormat  = "Update %s: %s (%s) is in canary, %d of %d good runs; %s stays pinned.\n"
	updateChangedLineFormat     = "changed: %s\n"
	updateScopedLineFormat      = "re-verified in L1: %s\n"
	updateReportLineFormat      = "report: %s\n"
	updateShadowLineFormat      = "shadow: %d expected differences, %d unexpected\n"
	updateNextLine              = "next: forge update --check\n"
	updateWaitingFormat         = "Canary of %s: %d of %d good runs; no monitor tripped.\n"
	updatePromotedFormat        = "Promoted %s: it is live (was %s).\n"
	updateRolledBackFormat      = "Rolled back: %s was stopped (%s); %s serves again.\n"
	updateReasonFormat          = "- %s\n"
	updateAbortedFormat         = "Aborted update %s; %s serves.\n"
	updateReinstalledFormat     = "Reinstalled %s: it is deployed again (canary of %d runs); report: %s.\n"
	updateUpToDateFormat        = "Nothing to reinstall: %s is already deployed.\n"
	updateRepairedLine          = "Installed the Python packages of the deployed version again; its next run can start.\n"
	updateEmptyListText         = "none"
	updateNoShadowLine          = "shadow: not run\n"
	updateArgumentsField        = "arguments"
	updateArgumentsReason       = "give exactly one of a change, --check, --abort or --reinstall; --trigger, --detail and --claims need a change"
	updateClaimsSeparator       = ","
	updateListSeparator         = ", "
	updateCheckFlagName         = "check"
	updateAbortFlagName         = "abort"
	updateReinstallFlagName     = "reinstall"
	updateTriggerFlagName       = "trigger"
	updateDetailFlagName        = "detail"
	updateClaimsFlagName        = "claims"
	updateMaximumPositionalArgs = 1
)

// updateCommandOptions are the flags of forge update.
type updateCommandOptions struct {
	triggerKind   string
	triggerDetail string
	claims        string
	check         bool
	abort         bool
	reinstall     bool
	json          bool
}

// The four actions of forge update; the printed text depends on which one ran.
const (
	updateActionChange    = "change"
	updateActionCheck     = "check"
	updateActionAbort     = "abort"
	updateActionReinstall = "reinstall"
)

// NewUpdateCommand builds `forge update`: ship a change through shadow and canary, check or abort the running
// update, or reinstall the version `forge rollback` made live.
func NewUpdateCommand(updateService types.UpdateService) *cobra.Command {
	options := &updateCommandOptions{}

	updateCommand := &cobra.Command{
		Use:   `update ["<change>"]`,
		Short: "Change a deployed workflow safely: new spec, scoped re-verify, shadow run, canary, promote or roll back",
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Exactly one action, and the change flags only with a change (R40).
			action, err := updateActionOf(command, arguments, options)
			if err != nil {
				return err
			}

			// 2. Run the action; questions go to stderr so --json keeps stdout clean (R41).
			prompter := sharedcommands.NewTerminalPrompter(command.Context(), command.InOrStdin(), command.ErrOrStderr())
			result, err := runUpdateAction(command, updateService, action, arguments, options, prompter)

			// 3. A rollback prints its result before the error; any other error prints nothing (R41).
			var rolledBack *monitorerrors.ErrUpdateRolledBack
			if err != nil && !errors.As(err, &rolledBack) {
				return err
			}
			if printError := printUpdateResult(command.OutOrStdout(), action, monitormappers.ToUpdateResultDTO(result), options.json); printError != nil {
				return printError
			}
			return err
		},
	}

	updateCommand.Flags().StringVar(&options.triggerKind, updateTriggerFlagName, "", "what asked for the change: user_request, monitor_alert or research_expiry")
	updateCommand.Flags().StringVar(&options.triggerDetail, updateDetailFlagName, "", "one line about the trigger (default: the change on one line)")
	updateCommand.Flags().StringVar(&options.claims, updateClaimsFlagName, "", "research claims that changed, for example C7,C12")
	updateCommand.Flags().BoolVar(&options.check, updateCheckFlagName, false, "check the running canary: wait, promote or roll back")
	updateCommand.Flags().BoolVar(&options.abort, updateAbortFlagName, false, "stop the running update and put the previous version back")
	updateCommand.Flags().BoolVar(&options.reinstall, updateReinstallFlagName, false, "deploy the version forge rollback made live, or install the deployed version's Python packages again")
	updateCommand.Flags().BoolVar(&options.json, "json", false, "print the result as one JSON object")
	// Flag errors are ErrInvalidInput (exit 2), shared with forge deploy.
	updateCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return updateCommand
}

// updateActionOf picks the one action the arguments ask for, or returns ErrInvalidInput field arguments.
func updateActionOf(command *cobra.Command, arguments []string, options *updateCommandOptions) (string, error) {
	invalidArguments := sharederrors.NewErrInvalidInput(updateArgumentsField, updateArgumentsReason)
	if len(arguments) > updateMaximumPositionalArgs {
		return "", invalidArguments
	}
	actions := requestedUpdateActions(arguments, options)
	if len(actions) != 1 {
		return "", invalidArguments
	}
	if changeFlagsUsed(command) && actions[0] != updateActionChange {
		return "", invalidArguments
	}
	return actions[0], nil
}

// requestedUpdateActions lists every action the arguments and flags ask for, in a fixed order.
func requestedUpdateActions(arguments []string, options *updateCommandOptions) []string {
	actions := []string{}
	if len(arguments) == 1 {
		actions = append(actions, updateActionChange)
	}
	if options.check {
		actions = append(actions, updateActionCheck)
	}
	if options.abort {
		actions = append(actions, updateActionAbort)
	}
	if options.reinstall {
		actions = append(actions, updateActionReinstall)
	}
	return actions
}

// changeFlagsUsed reports whether the user set a flag that only a change can use.
func changeFlagsUsed(command *cobra.Command) bool {
	flags := command.Flags()
	return flags.Changed(updateTriggerFlagName) || flags.Changed(updateDetailFlagName) || flags.Changed(updateClaimsFlagName)
}

// runUpdateAction calls the one service method of the action.
func runUpdateAction(command *cobra.Command, updateService types.UpdateService, action string, arguments []string, options *updateCommandOptions, prompter types.Prompter) (monitormodels.UpdateResult, error) {
	switch action {
	case updateActionCheck:
		return updateService.CheckUpdate(command.Context())
	case updateActionAbort:
		return updateService.AbortUpdate(command.Context())
	case updateActionReinstall:
		return updateService.ReinstallLiveVersion(command.Context(), prompter)
	}
	request := types.UpdateRequest{Change: arguments[0], TriggerKind: options.triggerKind, TriggerDetail: options.triggerDetail}
	if command.Flags().Changed(updateClaimsFlagName) {
		request.ChangedClaims = strings.Split(options.claims, updateClaimsSeparator)
	}
	return updateService.UpdateWithRequest(command.Context(), request, prompter)
}

// printUpdateResult prints the result as JSON or as the text of the action.
func printUpdateResult(output io.Writer, action string, result monitordtos.UpdateResultDTO, asJSON bool) error {
	if asJSON {
		return sharedcommands.PrintIndentedJSON(output, result)
	}
	switch {
	case action == updateActionChange:
		printUpdateCanarySummary(output, result)
	case result.Status == monitormodels.UpdateStatusRolledBack:
		printUpdateRollback(output, result)
	default:
		fmt.Fprint(output, updateStatusLine(result))
	}
	sharedcommands.PrintWarning(output, result.Warning)
	return nil
}

// printUpdateCanarySummary prints the six lines after an update reached its canary, and one more when Forge corrected
// schema names.
func printUpdateCanarySummary(output io.Writer, result monitordtos.UpdateResultDTO) {
	fmt.Fprintf(output, updateCanaryHeadlineFormat, sharedcommands.StatusPrintableText(result.UpdateID), sharedcommands.StatusPrintableText(result.CandidateVersion), sharedcommands.StatusPrintableText(result.Bump),
		result.GoodCanaryRuns, result.CanaryRunsRequired, sharedcommands.StatusPrintableText(result.LiveVersion))
	fmt.Fprintf(output, updateChangedLineFormat, updateListText(result.ChangedNodeIDs))
	fmt.Fprintf(output, updateScopedLineFormat, updateListText(result.ScopedNodeIDs))
	fmt.Fprintf(output, updateReportLineFormat, sharedcommands.StatusPrintableText(result.ReportPath))
	if result.Shadow == nil {
		fmt.Fprint(output, updateNoShadowLine)
	} else {
		fmt.Fprintf(output, updateShadowLineFormat, result.Shadow.ExpectedDifferences, result.Shadow.UnexpectedDifferences)
	}
	if result.SchemaNote != "" {
		fmt.Fprintln(output, sharedcommands.StatusPrintableText(result.SchemaNote))
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(output, "Warning: %s\n", sharedcommands.StatusPrintableText(warning))
	}
	fmt.Fprint(output, updateNextLine)
}

// printUpdateRollback prints the rollback line and one line per reason.
func printUpdateRollback(output io.Writer, result monitordtos.UpdateResultDTO) {
	fmt.Fprintf(output, updateRolledBackFormat, sharedcommands.StatusPrintableText(result.CandidateVersion), sharedcommands.StatusPrintableText(result.Cause), sharedcommands.StatusPrintableText(result.LiveVersion))
	for _, reason := range result.Reasons {
		fmt.Fprintf(output, updateReasonFormat, sharedcommands.StatusPrintableText(reason))
	}
}

// updateStatusLine is the one line of --check, --abort and --reinstall for every other status.
func updateStatusLine(result monitordtos.UpdateResultDTO) string {
	candidateVersion := sharedcommands.StatusPrintableText(result.CandidateVersion)
	liveVersion := sharedcommands.StatusPrintableText(result.LiveVersion)
	switch result.Status {
	case monitormodels.UpdateStatusPromoted:
		return fmt.Sprintf(updatePromotedFormat, candidateVersion, liveVersion)
	case monitormodels.UpdateStatusAborted:
		return fmt.Sprintf(updateAbortedFormat, sharedcommands.StatusPrintableText(result.UpdateID), liveVersion)
	case monitormodels.UpdateStatusReinstalled:
		return fmt.Sprintf(updateReinstalledFormat, candidateVersion, result.CanaryRunsRequired, sharedcommands.StatusPrintableText(result.ReportPath))
	case monitormodels.UpdateStatusRepaired:
		return updateRepairedLine
	case monitormodels.UpdateStatusUpToDate:
		return fmt.Sprintf(updateUpToDateFormat, candidateVersion)
	}
	return fmt.Sprintf(updateWaitingFormat, candidateVersion, result.GoodCanaryRuns, result.CanaryRunsRequired)
}

// updateListText joins node ids for a text line, or says "none".
func updateListText(values []string) string {
	if len(values) == 0 {
		return updateEmptyListText
	}
	printable := []string{}
	for _, value := range values {
		printable = append(printable, sharedcommands.StatusPrintableText(value))
	}
	return strings.Join(printable, updateListSeparator)
}
