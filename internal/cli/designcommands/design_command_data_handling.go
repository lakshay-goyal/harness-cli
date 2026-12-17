package designcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/mappers/designmappers"
	"harness_cli/internal/types"
)

// Fixed texts of the data-handling output (spec S80 §4.7).
const (
	dataHandlingBlockTitle        = "data handling"
	dataHandlingUndeclaredHosts   = "UNDECLARED"
	dataHandlingNoFieldsText      = "none bound"
	dataHandlingSpecHashRunes     = 12
	dataHandlingRecordedLineStart = "data handling recorded → "
)

// NewDisclosedDesignCommand builds `forge design` like S38, plus the data handling of every variant.
// It has the sub-commands `pick` and `data-handling`. S85 registers it instead of newDesignCommand.
func NewDisclosedDesignCommand(designService types.DisclosingDesignService) *cobra.Command {
	var variantCount int
	var answersPath string
	var noPick bool
	var printJSON bool

	designCommand := &cobra.Command{
		Use:   "design",
		Short: "Propose 2 or 3 spec variants, score them, show where data goes and pick one",
		Args:  requireNoDesignArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Check that the flags fit together.
			if err := checkDesignFlags(noPick, command.Flags().Changed(designAnswersFlag)); err != nil {
				return err
			}
			// 2. Choose who answers the pick question: nobody, an answer file or the terminal.
			prompter, err := chooseDesignPrompter(command, noPick, answersPath, printJSON)
			if err != nil {
				return err
			}
			// 3. Call the service once.
			disclosed, runError := designService.RunDesignDisclosed(command.Context(), variantCount, prompter)
			// 4. Nothing was proposed: print nothing but the error.
			if len(disclosed.DesignOutcome.Variants) == 0 {
				return runError
			}
			// 5. Map to a DTO and print it (also a partial result), then hand back the service's error.
			resultDTO := designmappers.ToDisclosedDesignResultDTO(disclosed)
			if printJSON {
				if printError := sharedcommands.PrintIndentedJSON(command.OutOrStdout(), resultDTO); printError != nil {
					return printError
				}
				return runError
			}
			printDesignResultText(command.OutOrStdout(), resultDTO.DesignResultDTO, isTerminalPrompter(prompter))
			printDataHandlingBlock(command.OutOrStdout(), resultDTO.DataHandling)
			return runError
		},
	}

	addDesignFlags(designCommand, &variantCount, &answersPath, &noPick, &printJSON)
	designCommand.AddCommand(newDisclosedDesignPickCommand(designService))
	designCommand.AddCommand(newDesignDataHandlingCommand(designService))
	return designCommand
}

// newDisclosedDesignPickCommand builds `forge design pick <letter> [--json]`: it records the data handling, then picks.
func newDisclosedDesignPickCommand(designService types.DisclosingDesignService) *cobra.Command {
	var printJSON bool

	pickCommand := &cobra.Command{
		Use:   "pick <letter>",
		Short: "Make one design variant the project's spec.yaml and record where its data goes",
		Args:  requireOneVariantLetter,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once: it records the data handling and picks the variant.
			record, err := designService.PickVariantDisclosed(arguments[0])
			if err != nil {
				return err
			}
			// 2. Map to a DTO and print.
			pickDTO := designmappers.ToDisclosedPickResultDTO(record)
			if printJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), pickDTO)
			}
			output := command.OutOrStdout()
			fmt.Fprintf(output, "picked variant %s → %s (gate %s approved)\n", pickDTO.Picked, pickDTO.SpecPath, pickDTO.Gate)
			fmt.Fprintf(output, "%s%s\n", dataHandlingRecordedLineStart, pickDTO.RecordedPath)
			printDataHandlingBlock(output, []designdtos.DataHandlingDTO{pickDTO.DataHandling})
			return nil
		},
	}

	pickCommand.Flags().BoolVar(&printJSON, "json", false, "print the result as JSON")
	return pickCommand
}

// newDesignDataHandlingCommand builds `forge design data-handling [--json]`: it shows the record of the picked spec.
func newDesignDataHandlingCommand(designService types.DisclosingDesignService) *cobra.Command {
	var printJSON bool

	dataHandlingCommand := &cobra.Command{
		Use:   "data-handling",
		Short: "Show where the data of the picked spec goes",
		Args:  requireNoDataHandlingArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once.
			record, err := designService.FindRecordedDataHandling()
			if err != nil {
				return err
			}
			// 2. Map to a DTO and print.
			recordDTO := designmappers.ToDataHandlingRecordDTO(record)
			if printJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), recordDTO)
			}
			fmt.Fprintf(command.OutOrStdout(), "%s · variant %s (%s) · spec %s · recorded %s\n", dataHandlingBlockTitle,
				recordDTO.Variant, recordDTO.Style, shortSpecHash(recordDTO.SpecHash), recordDTO.RecordedAt)
			printDataHandlingSection(command.OutOrStdout(), recordDTO)
			return nil
		},
	}

	dataHandlingCommand.Flags().BoolVar(&printJSON, "json", false, "print the result as JSON")
	return dataHandlingCommand
}

// requireNoDataHandlingArguments refuses positional arguments.
func requireNoDataHandlingArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", "forge design data-handling takes no arguments")
}

// shortSpecHash keeps the first 12 characters of a spec hash.
func shortSpecHash(specHash string) string {
	if len(specHash) > dataHandlingSpecHashRunes {
		return specHash[:dataHandlingSpecHashRunes]
	}
	return specHash
}

// printDataHandlingBlock prints the title and one section per variant.
func printDataHandlingBlock(output io.Writer, sections []designdtos.DataHandlingDTO) {
	fmt.Fprintln(output, dataHandlingBlockTitle)
	for _, section := range sections {
		printDataHandlingSection(output, section)
	}
}

// printDataHandlingSection prints one variant line and one line per node that sends data out.
func printDataHandlingSection(output io.Writer, section designdtos.DataHandlingDTO) {
	fmt.Fprintf(output, "  %s %s: %s\n", section.Variant, section.Style, section.Headline)
	for _, flow := range section.Flows {
		hostsText := dataHandlingUndeclaredHosts
		if len(flow.Hosts) > 0 {
			hostsText = strings.Join(flow.Hosts, ", ")
		}
		fieldsText := dataHandlingNoFieldsText
		if len(flow.Fields) > 0 {
			fieldsText = strings.Join(flow.Fields, ", ")
		}
		fmt.Fprintf(output, "    %s (%s, %s) -> %s · fields: %s\n", flow.NodeID, flow.NodeKind, flow.CategoryText, hostsText, fieldsText)
	}
}
