package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/services"
)

// emptyNameListText is printed when a contract has no inputs or no outputs.
const emptyNameListText = "(none)"

// newIntentCommand builds `forge intent`, the parent of `show` and `validate`.
// Run alone it prints its help. Intake (S29) adds `sign` to it later.
func newIntentCommand(intentService services.IntentService) *cobra.Command {
	intentCommand := &cobra.Command{
		Use:   "intent",
		Short: "Show and check the Intent Contract (.forge/intent.yaml)",
	}

	intentCommand.AddCommand(newIntentShowCommand(intentService))
	intentCommand.AddCommand(newIntentValidateCommand(intentService))
	return intentCommand
}

// newIntentShowCommand builds `forge intent show [--json]`.
func newIntentShowCommand(intentService services.IntentService) *cobra.Command {
	var printJSON bool

	showCommand := &cobra.Command{
		Use:   "show",
		Short: "Print the Intent Contract without validating it",
		Args:  requireNoIntentArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service.
			description, err := intentService.DescribeIntent()
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as text.
			intentDTO := mappers.ToIntentDTO(description)
			if printJSON {
				return printIntentJSON(command.OutOrStdout(), intentDTO)
			}
			printIntentText(command.OutOrStdout(), intentDTO)
			return nil
		},
	}

	showCommand.Flags().BoolVar(&printJSON, "json", false, "print the contract as JSON")
	return showCommand
}

// newIntentValidateCommand builds `forge intent validate`.
func newIntentValidateCommand(intentService services.IntentService) *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Check the Intent Contract and list every problem",
		Args:  requireNoIntentArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service; problems come back together with ErrIntentInvalid.
			problems, err := intentService.ValidateIntent()

			// 2. Print one line per problem, then let Execute print the error once.
			output := command.OutOrStdout()
			for _, problemDTO := range mappers.ToValidationProblemDTOs(problems) {
				fmt.Fprintf(output, "%s: %s\n", problemDTO.Path, problemDTO.Message)
			}
			if err != nil {
				return err
			}

			// 3. A valid contract: print the content hash a signature will carry.
			description, err := intentService.DescribeIntent()
			if err != nil {
				return err
			}
			fmt.Fprintf(output, "Intent contract is valid (content hash %s).\n", description.ContentHash)
			return nil
		},
	}
}

// requireNoIntentArguments refuses positional arguments with ErrInvalidInput, so the exit code is 2.
func requireNoIntentArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return apperrors.NewErrInvalidInput("arguments", command.CommandPath()+" takes no arguments")
}

// printIntentJSON prints only the indented DTO, so scripts can read stdout as JSON.
func printIntentJSON(output io.Writer, intentDTO dtos.IntentDTO) error {
	encodedDTO, err := json.MarshalIndent(intentDTO, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintf(output, "%s\n", encodedDTO)
	return nil
}

// printIntentText prints the contract as labelled lines (labels padded to 10 columns).
func printIntentText(output io.Writer, intentDTO dtos.IntentDTO) {
	fmt.Fprintf(output, "Intent:   %s\n", intentDTO.Location)
	fmt.Fprintf(output, "Goal:     %s\n", intentDTO.Goal)
	fmt.Fprintf(output, "Timezone: %s\n", intentDTO.OwnerTimezone)
	fmt.Fprintf(output, "Trigger:  %s\n", intentTriggerText(intentDTO))
	fmt.Fprintf(output, "Autonomy: %s (canary runs: %d)\n", intentDTO.Autonomy, intentDTO.CanaryRuns)
	fmt.Fprintf(output, "Inputs:   %s\n", nameListText(intentDTO.Inputs))
	fmt.Fprintf(output, "Outputs:  %s\n", nameListText(intentDTO.Outputs))
	fmt.Fprintf(output, "Budget:   %g USD per month\n", intentDTO.BudgetUSDPerMonth)
	fmt.Fprintf(output, "Criteria: %d\n", len(intentDTO.SuccessCriteria))
	for _, criterionDTO := range intentDTO.SuccessCriteria {
		fmt.Fprintf(output, "  %s\n", successCriterionText(criterionDTO))
	}
	fmt.Fprintf(output, "Signed:   %s\n", signatureText(intentDTO))
	fmt.Fprintf(output, "Hash:     %s\n", intentDTO.ContentHash)
}

// intentTriggerText is the trigger type, then its every or cron text when set.
func intentTriggerText(intentDTO dtos.IntentDTO) string {
	parts := []string{intentDTO.TriggerType}
	if intentDTO.TriggerEvery != "" {
		parts = append(parts, intentDTO.TriggerEvery)
	}
	if intentDTO.TriggerCron != "" {
		parts = append(parts, intentDTO.TriggerCron)
	}
	return strings.Join(parts, " ")
}

// nameListText joins source names with commas, or says there are none.
func nameListText(names []string) string {
	if len(names) == 0 {
		return emptyNameListText
	}
	return strings.Join(names, ", ")
}

// successCriterionText is "<id> <check> <text>", with the rubric in parentheses for a judge check.
func successCriterionText(criterionDTO dtos.SuccessCriterionDTO) string {
	if criterionDTO.Rubric == "" {
		return fmt.Sprintf("%s %s %s", criterionDTO.ID, criterionDTO.Check, criterionDTO.Text)
	}
	return fmt.Sprintf("%s %s (%s) %s", criterionDTO.ID, criterionDTO.Check, criterionDTO.Rubric, criterionDTO.Text)
}

// signatureText is "no", "yes, by <who> at <when>", plus a warning when the content changed after signing.
func signatureText(intentDTO dtos.IntentDTO) string {
	if !intentDTO.Signed {
		return "no"
	}
	text := fmt.Sprintf("yes, by %s at %s", intentDTO.SignedBy, intentDTO.SignedAt)
	if !intentDTO.SignatureMatches {
		text += " (changed since signing)"
	}
	return text
}
