package designcommands

import (
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/services/design"
)

// diagramHashDisplayLength must equal the service constant of the same name, so the command and the report agree.
const diagramHashDisplayLength = 12

// NewDiagramCommand builds `forge diagram`. The wiring spec registers it.
func NewDiagramCommand(specDiagramService design.SpecDiagramService) *cobra.Command {
	var variant string
	var outputFile string

	diagramCommand := &cobra.Command{
		Use:   "diagram",
		Short: "Draw the workflow spec as a Mermaid flowchart",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the flags. A flag given empty still counts as given, so the service can reject it.
			options := design.SpecDiagramOptions{
				Variant:         variant,
				VariantGiven:    command.Flags().Changed("variant"),
				OutputFile:      outputFile,
				OutputFileGiven: command.Flags().Changed("out"),
			}

			// 2. Call the service.
			result, err := specDiagramService.RenderDiagram(options)
			if err != nil {
				return err
			}

			// 3. Print the source, or where it was written.
			if result.OutputPath == "" {
				fmt.Fprint(command.OutOrStdout(), result.Source)
				return nil
			}
			fmt.Fprintf(command.OutOrStdout(), "Diagram written to %s (spec hash %s).\n", result.DisplayPath, firstDiagramHashCharacters(result.SpecHash))
			return nil
		},
	}

	diagramCommand.Flags().StringVar(&variant, "variant", "", "draw design variant a, b or c (default: the picked spec)")
	diagramCommand.Flags().StringVar(&outputFile, "out", "", "write the source to this .mmd file, relative to the project folder (default: print it)")
	return diagramCommand
}

// firstDiagramHashCharacters shortens a hash for display; a short or blank hash is shown as it is.
func firstDiagramHashCharacters(hash string) string {
	if len(hash) <= diagramHashDisplayLength {
		return hash
	}
	return hash[:diagramHashDisplayLength]
}
