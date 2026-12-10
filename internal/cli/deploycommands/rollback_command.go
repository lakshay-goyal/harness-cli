package deploycommands

import (
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/deploy"
)

// The two lines forge rollback prints. The second says plainly that the deployed schedule did not change (D22).
const (
	rollbackDoneFormat     = "Rolled back: %s is live again (was %s).\n"
	rollbackScheduleFormat = "The deployed schedule still runs the installed project; forge update installs %s into it.\n"
)

// NewRollbackCommand builds `forge rollback [--to vX.Y.Z]`: move the live pointer back to an earlier version.
func NewRollbackCommand(versionService deploy.VersionService) *cobra.Command {
	var toVersion string

	rollbackCommand := &cobra.Command{
		Use:   "rollback",
		Short: "Make an earlier workflow version live again (a pointer swap, not a rebuild)",
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. forge rollback takes no positional arguments.
			if len(arguments) > 0 {
				return sharederrors.NewErrInvalidInput("arguments", "forge rollback takes no arguments (use --to vX.Y.Z)")
			}

			// 2. Call the service; a rollback the user asks for always has the cause "user".
			request := deploy.RollbackRequest{ToVersion: toVersion, Cause: deploymodels.RollbackCauseUser}
			change, err := versionService.Rollback(request)
			if err != nil {
				return err
			}

			// 3. Print what moved.
			fmt.Fprintf(command.OutOrStdout(), rollbackDoneFormat, sharedcommands.StatusPrintableText(change.ToVersion), sharedcommands.StatusPrintableText(change.FromVersion))
			fmt.Fprintf(command.OutOrStdout(), rollbackScheduleFormat, sharedcommands.StatusPrintableText(change.ToVersion))
			return nil
		},
	}

	rollbackCommand.Flags().StringVar(&toVersion, "to", "", "the version to make live, for example v1.2.0 (default: the newest earlier live version)")
	// Flag errors are ErrInvalidInput (exit 2), shared with forge deploy.
	rollbackCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return rollbackCommand
}
