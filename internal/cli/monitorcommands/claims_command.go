package monitorcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/monitor"
	"harness_cli/internal/types"
)

// claimsListSeparator joins node and claim ids in the printed lines.
const claimsListSeparator = ", "

// NewClaimsCommand returns "forge claims" with its "recheck" sub-command.
func NewClaimsCommand(claimRecheckService types.ClaimRecheckService) *cobra.Command {
	claimsCommand := &cobra.Command{
		Use:   "claims",
		Short: "Work with the research claims",
	}
	claimsCommand.AddCommand(newClaimsRecheckCommand(claimRecheckService))
	return claimsCommand
}

// newClaimsRecheckCommand builds `forge claims recheck [--all]`.
func newClaimsRecheckCommand(claimRecheckService types.ClaimRecheckService) *cobra.Command {
	var recheckAll bool

	recheckCommand := &cobra.Command{
		Use:   "recheck",
		Short: "Re-research and re-verify research claims that are stale or older than 12 months",
		Args:  requireNoClaimsArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask the service to re-check the claims that are due.
			result, err := claimRecheckService.RecheckClaims(command.Context(), types.ClaimRecheckRequest{All: recheckAll})

			// 2. Print what happened, even when the service also returns "claims unconfirmed".
			if err == nil || len(result.Items) > 0 {
				printClaimRecheckResult(command.OutOrStdout(), result)
			}

			// 3. Errors are printed once by cli.Execute.
			return err
		},
	}

	recheckCommand.Flags().BoolVar(&recheckAll, "all", false, "re-check every claim that is not rejected")
	return recheckCommand
}

// requireNoClaimsArguments turns a positional argument into an invalid-input error (exit 2).
func requireNoClaimsArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) > 0 {
		return sharederrors.NewErrInvalidInput("arguments", "claims recheck takes no arguments")
	}
	return nil
}

// printClaimRecheckResult prints the result in the spec S65 §4.7 format.
func printClaimRecheckResult(output io.Writer, result types.ClaimRecheckResult) {
	if result.TotalClaims == 0 {
		fmt.Fprintln(output, "No research claims yet. Run \"forge research\" first.")
		return
	}
	if len(result.Items) == 0 {
		fmt.Fprintf(output, "All %d research claims are current. Nothing to re-check.\n", result.TotalClaims)
		return
	}
	fmt.Fprintf(output, "Re-checked %d of %d research claims.\n", len(result.Items), result.TotalClaims)
	for _, item := range result.Items {
		printClaimRecheckItem(output, item)
	}
	printClaimRecheckNextSteps(output, result)
}

// printClaimRecheckItem prints one claim line, and the old and new text when the claim changed.
func printClaimRecheckItem(output io.Writer, item types.ClaimRecheckItem) {
	line := item.ClaimID + "  " + item.Outcome
	if len(item.BoundNodes) > 0 {
		line += "  bound to: " + strings.Join(item.BoundNodes, claimsListSeparator)
	}
	if item.Reason != "" {
		line += "  " + item.Reason
	}
	fmt.Fprintln(output, line)
	if item.Outcome == monitor.ClaimRecheckOutcomeChanged {
		fmt.Fprintln(output, "  was: "+item.OldText)
		fmt.Fprintln(output, "  now: "+item.NewText)
	}
}

// printClaimRecheckNextSteps prints the nodes to re-verify and the update command, when a plan says so.
func printClaimRecheckNextSteps(output io.Writer, result types.ClaimRecheckResult) {
	if result.Plan == nil || result.Impact == nil || len(result.Impact.ImpactedNodes) == 0 {
		return
	}
	fmt.Fprintf(output, "Nodes to re-verify: %s (version bump: %s, re-accept: %s)\n",
		strings.Join(result.Impact.ImpactedNodes, claimsListSeparator), result.Plan.Bump, result.Plan.Reaccept)
	changedIDs := strings.Join(result.ChangedClaims, claimsListSeparator)
	fmt.Fprintf(output, "Next: forge update --trigger research_expiry --claims %s \"research claims %s changed\"\n", changedIDs, changedIDs)
}
