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
	"harness_cli/internal/models"
	"harness_cli/internal/services"
)

// specFileFlagUsage explains the --file flag of `forge spec show` and `forge spec validate`.
const specFileFlagUsage = "the spec file, relative to the forge folder"

// newSpecCommand builds `forge spec`, the parent of `show`, `validate` and `schema`.
// On its own it prints help that lists the sub-commands.
func newSpecCommand(specService services.SpecService) *cobra.Command {
	specCommand := &cobra.Command{
		Use:   "spec",
		Short: "Show, validate and describe the workflow spec (spec.yaml)",
	}

	specCommand.AddCommand(
		newSpecShowCommand(specService),
		newSpecValidateCommand(specService),
		newSpecSchemaCommand(specService),
	)
	return specCommand
}

// newSpecShowCommand builds `forge spec show [--file <path>] [--json]`.
func newSpecShowCommand(specService services.SpecService) *cobra.Command {
	var filePath string
	var printJSON bool

	showCommand := &cobra.Command{
		Use:   "show",
		Short: "Print a summary of the workflow spec (without validating it)",
		Args:  requireNoSpecArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service; it checks the path and loads the spec.
			description, err := specService.DescribeSpec(filePath)
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as text.
			specDTO := mappers.ToSpecDTO(description)
			if printJSON {
				return printSpecJSON(command.OutOrStdout(), specDTO)
			}
			printSpecText(command.OutOrStdout(), specDTO)
			return nil
		},
	}

	showCommand.Flags().StringVar(&filePath, "file", models.DefaultSpecPath, specFileFlagUsage)
	showCommand.Flags().BoolVar(&printJSON, "json", false, "print the spec summary as JSON")
	return showCommand
}

// newSpecValidateCommand builds `forge spec validate [--file <path>]`.
func newSpecValidateCommand(specService services.SpecService) *cobra.Command {
	var filePath string

	validateCommand := &cobra.Command{
		Use:   "validate",
		Short: "Check the workflow spec against every rule",
		Args:  requireNoSpecArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			output := command.OutOrStdout()

			// 1. Call the service. When the spec breaks rules, print one line per problem;
			//    Execute then prints the ErrSpecInvalid line and exits 2.
			problems, err := specService.ValidateSpec(filePath)
			if err != nil {
				printSpecProblems(output, mappers.ToSpecValidationProblemDTOs(problems))
				return err
			}

			// 2. The spec is valid: describe it to get its content hash, and print the OK line.
			description, err := specService.DescribeSpec(filePath)
			if err != nil {
				return err
			}
			specDTO := mappers.ToSpecDTO(description)
			fmt.Fprintf(output, "Spec is valid: %s (content hash %s).\n", specDTO.Path, specDTO.ContentHash)
			return nil
		},
	}

	validateCommand.Flags().StringVar(&filePath, "file", models.DefaultSpecPath, specFileFlagUsage)
	return validateCommand
}

// newSpecSchemaCommand builds `forge spec schema`. It needs no project.
func newSpecSchemaCommand(specService services.SpecService) *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the JSON Schema of spec.yaml",
		Args:  requireNoSpecArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			_, err := command.OutOrStdout().Write(specService.SchemaJSON())
			return err
		},
	}
}

// requireNoSpecArguments refuses any positional argument with ErrInvalidInput (exit 2).
func requireNoSpecArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return apperrors.NewErrInvalidInput("arguments", "forge spec "+command.Name()+" takes no arguments")
}

// printSpecJSON prints the DTO as indented JSON and nothing else.
func printSpecJSON(output io.Writer, specDTO dtos.SpecDTO) error {
	encoded, err := json.MarshalIndent(specDTO, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintf(output, "%s\n", encoded)
	return nil
}

// printSpecText prints the `forge spec show` text block, labels padded to 10 columns.
func printSpecText(output io.Writer, specDTO dtos.SpecDTO) {
	fmt.Fprintf(output, "%-10s%s\n", "Spec:", specDTO.Location)
	fmt.Fprintf(output, "%-10s%s (version %d)\n", "ID:", specDTO.ID, specDTO.Version)
	fmt.Fprintf(output, "%-10s%s\n", "Intent:", specDTO.Intent)
	fmt.Fprintf(output, "%-10s%s\n", "Trigger:", specTriggerText(specDTO))
	fmt.Fprintf(output, "%-10s%d\n", "Nodes:", len(specDTO.Nodes))
	for _, nodeDTO := range specDTO.Nodes {
		fmt.Fprintf(output, "  %s\n", specNodeText(nodeDTO))
	}
	fmt.Fprintf(output, "%-10s%d\n", "Edges:", len(specDTO.Edges))
	fmt.Fprintf(output, "%-10s%s\n", "Hash:", specDTO.ContentHash)
}

// specTriggerText is the trigger type, then the cron or every text when set, then "(<tz>)" when set.
func specTriggerText(specDTO dtos.SpecDTO) string {
	parts := []string{specDTO.TriggerType}
	if specDTO.TriggerCron != "" {
		parts = append(parts, specDTO.TriggerCron)
	}
	if specDTO.TriggerEvery != "" {
		parts = append(parts, specDTO.TriggerEvery)
	}
	if specDTO.TriggerTimezone != "" {
		parts = append(parts, "("+specDTO.TriggerTimezone+")")
	}
	return strings.Join(parts, " ")
}

// specNodeText is one node line: id, kind, effects, then uses when set.
func specNodeText(nodeDTO dtos.SpecNodeDTO) string {
	parts := []string{nodeDTO.ID, nodeDTO.Kind, nodeDTO.Effects}
	if nodeDTO.Uses != "" {
		parts = append(parts, nodeDTO.Uses)
	}
	return strings.Join(parts, " ")
}

// printSpecProblems prints one "<path>: <message>" line per problem.
func printSpecProblems(output io.Writer, problemDTOs []dtos.SpecValidationProblemDTO) {
	for _, problemDTO := range problemDTOs {
		fmt.Fprintf(output, "%s: %s\n", problemDTO.Path, problemDTO.Message)
	}
}
