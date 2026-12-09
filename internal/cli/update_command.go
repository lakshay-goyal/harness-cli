package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/services"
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

// updateResultOutput is the --json shape, built from models.UpdateResult in this file (D16).
type updateResultOutput struct {
	UpdateID           string                   `json:"update_id"`
	Status             string                   `json:"status"`
	LiveVersion        string                   `json:"live_version"`
	CandidateVersion   string                   `json:"candidate_version"`
	Bump               string                   `json:"bump"`
	ChangedNodeIDs     []string                 `json:"changed_node_ids"`
	ScopedNodeIDs      []string                 `json:"scoped_node_ids"`
	ReportPath         string                   `json:"report_path"`
	Shadow             *models.ShadowComparison `json:"shadow"`
	CanaryRunsRequired int                      `json:"canary_runs_required"`
	GoodCanaryRuns     int                      `json:"good_canary_runs"`
	Cause              string                   `json:"cause"`
	Reasons            []string                 `json:"reasons"`
}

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

// newUpdateCommand builds `forge update`: ship a change through shadow and canary, check or abort the running
// update, or reinstall the version `forge rollback` made live.
func newUpdateCommand(updateService services.UpdateService) *cobra.Command {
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
			prompter := NewTerminalPrompter(command.InOrStdin(), command.ErrOrStderr())
			result, err := runUpdateAction(command, updateService, action, arguments, options, prompter)

			// 3. A rollback prints its result before the error; any other error prints nothing (R41).
			var rolledBack *apperrors.ErrUpdateRolledBack
			if err != nil && !errors.As(err, &rolledBack) {
				return err
			}
			if printError := printUpdateResult(command.OutOrStdout(), action, result, options.json); printError != nil {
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
	updateCommand.Flags().BoolVar(&options.reinstall, updateReinstallFlagName, false, "deploy the version forge rollback made live")
	updateCommand.Flags().BoolVar(&options.json, "json", false, "print the result as one JSON object")
	// Flag errors are ErrInvalidInput (exit 2), shared with forge deploy.
	updateCommand.SetFlagErrorFunc(deployFlagError)
	return updateCommand
}

// updateActionOf picks the one action the arguments ask for, or returns ErrInvalidInput field arguments.
func updateActionOf(command *cobra.Command, arguments []string, options *updateCommandOptions) (string, error) {
	invalidArguments := apperrors.NewErrInvalidInput(updateArgumentsField, updateArgumentsReason)
	if len(arguments) > updateMaximumPositionalArgs {
		return "", invalidArguments
	}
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
	if len(actions) != 1 {
		return "", invalidArguments
	}
	changeFlagsUsed := command.Flags().Changed(updateTriggerFlagName) || command.Flags().Changed(updateDetailFlagName) || command.Flags().Changed(updateClaimsFlagName)
	if changeFlagsUsed && actions[0] != updateActionChange {
		return "", invalidArguments
	}
	return actions[0], nil
}

// runUpdateAction calls the one service method of the action.
func runUpdateAction(command *cobra.Command, updateService services.UpdateService, action string, arguments []string, options *updateCommandOptions, prompter services.Prompter) (models.UpdateResult, error) {
	switch action {
	case updateActionCheck:
		return updateService.CheckUpdate(command.Context())
	case updateActionAbort:
		return updateService.AbortUpdate(command.Context())
	case updateActionReinstall:
		return updateService.ReinstallLiveVersion(command.Context())
	}
	request := services.UpdateRequest{Change: arguments[0], TriggerKind: options.triggerKind, TriggerDetail: options.triggerDetail}
	if command.Flags().Changed(updateClaimsFlagName) {
		request.ChangedClaims = strings.Split(options.claims, updateClaimsSeparator)
	}
	return updateService.UpdateWithRequest(command.Context(), request, prompter)
}

// printUpdateResult prints the result as JSON or as the text of the action.
func printUpdateResult(output io.Writer, action string, result models.UpdateResult, asJSON bool) error {
	if asJSON {
		encoded, err := json.MarshalIndent(toUpdateResultOutput(result), "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintf(output, "%s\n", encoded)
		return nil
	}
	switch {
	case action == updateActionChange:
		printUpdateCanarySummary(output, result)
	case result.Status == models.UpdateStatusRolledBack:
		printUpdateRollback(output, result)
	default:
		fmt.Fprint(output, updateStatusLine(result))
	}
	return nil
}

// toUpdateResultOutput copies the result into the --json shape.
func toUpdateResultOutput(result models.UpdateResult) updateResultOutput {
	return updateResultOutput{
		UpdateID:           result.UpdateID,
		Status:             result.Status,
		LiveVersion:        result.LiveVersion,
		CandidateVersion:   result.CandidateVersion,
		Bump:               result.Bump,
		ChangedNodeIDs:     result.ChangedNodeIDs,
		ScopedNodeIDs:      result.ScopedNodeIDs,
		ReportPath:         result.ReportPath,
		Shadow:             result.Shadow,
		CanaryRunsRequired: result.CanaryRunsRequired,
		GoodCanaryRuns:     result.GoodCanaryRuns,
		Cause:              result.Cause,
		Reasons:            result.Reasons,
	}
}

// printUpdateCanarySummary prints the six lines after an update reached its canary.
func printUpdateCanarySummary(output io.Writer, result models.UpdateResult) {
	fmt.Fprintf(output, updateCanaryHeadlineFormat, statusPrintableText(result.UpdateID), statusPrintableText(result.CandidateVersion), statusPrintableText(result.Bump),
		result.GoodCanaryRuns, result.CanaryRunsRequired, statusPrintableText(result.LiveVersion))
	fmt.Fprintf(output, updateChangedLineFormat, updateListText(result.ChangedNodeIDs))
	fmt.Fprintf(output, updateScopedLineFormat, updateListText(result.ScopedNodeIDs))
	fmt.Fprintf(output, updateReportLineFormat, statusPrintableText(result.ReportPath))
	if result.Shadow == nil {
		fmt.Fprint(output, updateNoShadowLine)
	} else {
		fmt.Fprintf(output, updateShadowLineFormat, result.Shadow.ExpectedDifferences, result.Shadow.UnexpectedDifferences)
	}
	fmt.Fprint(output, updateNextLine)
}

// printUpdateRollback prints the rollback line and one line per reason.
func printUpdateRollback(output io.Writer, result models.UpdateResult) {
	fmt.Fprintf(output, updateRolledBackFormat, statusPrintableText(result.CandidateVersion), statusPrintableText(result.Cause), statusPrintableText(result.LiveVersion))
	for _, reason := range result.Reasons {
		fmt.Fprintf(output, updateReasonFormat, statusPrintableText(reason))
	}
}

// updateStatusLine is the one line of --check, --abort and --reinstall for every other status.
func updateStatusLine(result models.UpdateResult) string {
	candidateVersion := statusPrintableText(result.CandidateVersion)
	liveVersion := statusPrintableText(result.LiveVersion)
	switch result.Status {
	case models.UpdateStatusPromoted:
		return fmt.Sprintf(updatePromotedFormat, candidateVersion, liveVersion)
	case models.UpdateStatusAborted:
		return fmt.Sprintf(updateAbortedFormat, statusPrintableText(result.UpdateID), liveVersion)
	case models.UpdateStatusReinstalled:
		return fmt.Sprintf(updateReinstalledFormat, candidateVersion, result.CanaryRunsRequired, statusPrintableText(result.ReportPath))
	case models.UpdateStatusUpToDate:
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
		printable = append(printable, statusPrintableText(value))
	}
	return strings.Join(printable, updateListSeparator)
}
