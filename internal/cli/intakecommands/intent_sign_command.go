package intakecommands

import (
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/mappers/intakemappers"
	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

// NewIntentSignCommand builds `forge intent sign [--signed-by <name>]`. Wiring adds it under `forge intent`.
func NewIntentSignCommand(intakeService types.IntakeService) *cobra.Command {
	var signedBy string

	signCommand := &cobra.Command{
		Use:   "sign",
		Short: "Check the intent draft, re-run the use policy and sign it",
		Args:  requireNoIntentArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read input into a request and check its shape.
			request := requests.SignIntentRequest{SignedBy: signedBy}
			if err := request.Validate(); err != nil {
				return err
			}
			// Only when the contract and config.json name different frameworks does signing ask the person.
			request.Prompter = sharedcommands.NewTerminalPrompterWithContext(command.Context(), command.InOrStdin(), command.OutOrStdout())

			// 2. Call the service.
			intent, err := intakeService.SignIntent(command.Context(), request)
			if err != nil {
				return err
			}

			// 3. Map to a DTO and print.
			signedDTO := intakemappers.ToIntentSignedDTO(intent)
			output := command.OutOrStdout()
			fmt.Fprintf(output, "intent signed by %s at %s\n", signedDTO.SignedBy, signedDTO.SignedAt)
			fmt.Fprintf(output, "content hash: %s\n", signedDTO.ContentHash)
			fmt.Fprintf(output, "gate %s: approved\n", signedDTO.Gate)
			return nil
		},
	}

	signCommand.Flags().StringVar(&signedBy, "signed-by", requests.DefaultSignerName, "who signs the intent contract")
	return signCommand
}
