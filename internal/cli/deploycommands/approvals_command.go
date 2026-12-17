package deploycommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/mappers/deploymappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/types"
)

// The words `forge approvals` prints.
const (
	approvalsNoneText      = "No pending approvals."
	approvalsExpiredWord   = " [expired]"
	rejectNeedsAReasonText = "forge reject needs --reason"
	approveCommandVerb     = "Approved"
	rejectCommandVerb      = "Rejected"
	approvalNodeFlagUsage  = "the human node to decide (needed when the run waits at more than one)"
)

// NewApprovalsCommand builds `forge approvals [--json]`.
func NewApprovalsCommand(approvalService types.ApprovalService) *cobra.Command {
	var printAsJSON bool

	approvalsCommand := &cobra.Command{
		Use:   "approvals",
		Short: "List the approvals deployed runs are waiting for",
		Args:  sharedcommands.RequireNoCommandArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once.
			pending, err := approvalService.ListPendingApprovals()
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as one line per approval.
			approvalListDTO := deploymappers.ToApprovalListDTO(pending)
			if printAsJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), approvalListDTO)
			}
			printApprovalListText(command.OutOrStdout(), approvalListDTO)
			return nil
		},
	}

	approvalsCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the approvals as JSON")
	approvalsCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return approvalsCommand
}

// NewApproveCommand builds `forge approve <run-id> [--node <id>]`.
func NewApproveCommand(deployService types.DeployService) *cobra.Command {
	var nodeID string

	approveCommand := &cobra.Command{
		Use:   "approve <run-id>",
		Short: "Approve a waiting run and let it go on",
		Args:  sharedcommands.RequireOneRunID,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once with a cli approval.
			decision := deploymodels.ApprovalDecision{RunID: arguments[0], NodeID: nodeID, Decision: deploymodels.ApprovalStatusApproved, DecidedBy: deploymodels.ApprovalDeciderCLI}
			outcome, err := deployService.DecideRun(command.Context(), decision)
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print one line.
			outcomeDTO := deploymappers.ToRunOutcomeDTO(outcome)
			fmt.Fprintln(command.OutOrStdout(), approvalDecidedRunText(approveCommandVerb, decision, outcomeDTO))
			sharedcommands.PrintWarning(command.OutOrStdout(), outcomeDTO.Warning)
			return nil
		},
	}

	approveCommand.Flags().StringVar(&nodeID, "node", "", approvalNodeFlagUsage)
	approveCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return approveCommand
}

// NewRejectCommand builds `forge reject <run-id> --reason <text> [--node <id>]`.
func NewRejectCommand(deployService types.DeployService) *cobra.Command {
	var nodeID string
	var reason string

	rejectCommand := &cobra.Command{
		Use:   "reject <run-id>",
		Short: "Reject a waiting run's approval; the run ends without the effect",
		Args:  sharedcommands.RequireOneRunID,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. A reject needs a reason; the service checks its length and shape.
			if strings.TrimSpace(reason) == "" {
				return sharederrors.NewErrInvalidInput("reason", rejectNeedsAReasonText)
			}

			// 2. Call the service once with a cli rejection.
			decision := deploymodels.ApprovalDecision{RunID: arguments[0], NodeID: nodeID, Decision: deploymodels.ApprovalStatusRejected,
				DecidedBy: deploymodels.ApprovalDeciderCLI, Reason: reason}
			outcome, err := deployService.DecideRun(command.Context(), decision)
			if err != nil {
				return err
			}

			// 3. Map to a DTO and print one line.
			outcomeDTO := deploymappers.ToRunOutcomeDTO(outcome)
			fmt.Fprintln(command.OutOrStdout(), approvalDecidedRunText(rejectCommandVerb, decision, outcomeDTO))
			sharedcommands.PrintWarning(command.OutOrStdout(), outcomeDTO.Warning)
			return nil
		},
	}

	rejectCommand.Flags().StringVar(&reason, "reason", "", "why the approval is rejected (one line, at most 500 characters)")
	rejectCommand.Flags().StringVar(&nodeID, "node", "", approvalNodeFlagUsage)
	rejectCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return rejectCommand
}

// printApprovalListText prints one line per pending approval, or "No pending approvals.".
func printApprovalListText(output io.Writer, approvalListDTO deploydtos.ApprovalListDTO) {
	if len(approvalListDTO.Approvals) == 0 {
		fmt.Fprintln(output, approvalsNoneText)
		return
	}
	for _, approvalRow := range approvalListDTO.Approvals {
		line := fmt.Sprintf("%s %s %s %q (expires %s)", approvalRow.RunID, approvalRow.NodeID, approvalRow.Channel, approvalRow.Summary, approvalRow.TimeoutAt)
		if approvalRow.Expired {
			line += approvalsExpiredWord
		}
		fmt.Fprintln(output, sharedcommands.StatusPrintableText(line))
	}
}

// approvalDecidedRunText is "Approved run-…/approve; run succeeded" or "Rejected run-…/approve; run failed (approval_rejected)".
func approvalDecidedRunText(verb string, decision deploymodels.ApprovalDecision, outcomeDTO deploydtos.RunOutcomeDTO) string {
	decidedItem := decision.RunID
	if decision.NodeID != "" {
		decidedItem += "/" + decision.NodeID
	}
	text := verb + " " + decidedItem + "; run " + outcomeDTO.Status
	if outcomeDTO.ErrorCode != "" {
		text += " (" + outcomeDTO.ErrorCode + ")"
	}
	return sharedcommands.StatusPrintableText(text)
}
