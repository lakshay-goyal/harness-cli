package designcommands

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/mappers/designmappers"
	"harness_cli/internal/types"
)

// Flags and defaults of forge design.
const (
	designAnswersFlag         = "answers"
	designNoPickFlag          = "no-pick"
	designDefaultVariantCount = 1
)

// NewDesignCommand builds `forge design [--variants <n>] [--answers <file>] [--no-pick] [--json]`
// with `forge design pick <letter>` as its sub-command.
// It prints the outcome whenever variants were proposed (also before an error), then returns the
// service error unchanged, so Execute prints one error line and exits with its code.
func NewDesignCommand(designService types.DesignService) *cobra.Command {
	var variantCount int
	var answersPath string
	var noPick bool
	var printJSON bool

	designCommand := &cobra.Command{
		Use:   "design",
		Short: "Propose 1 to 3 spec variants, score them and pick one",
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

			// 3. Call the service.
			outcome, runError := designService.RunDesign(command.Context(), variantCount, prompter)

			// 4. Nothing was proposed: print nothing but the error.
			if len(outcome.Variants) == 0 {
				return runError
			}

			// 5. Map to a DTO and print it (also a partial outcome), then hand back the service's error.
			resultDTO := designmappers.ToDesignResultDTO(outcome)
			if printJSON {
				if printError := sharedcommands.PrintIndentedJSON(command.OutOrStdout(), resultDTO); printError != nil {
					return printError
				}
				return runError
			}
			printDesignResultText(command.OutOrStdout(), resultDTO, isTerminalPrompter(prompter))
			return runError
		},
	}

	addDesignFlags(designCommand, &variantCount, &answersPath, &noPick, &printJSON)
	designCommand.AddCommand(NewDesignPickCommand(designService))
	return designCommand
}

// addDesignFlags adds the flags of forge design. The plain and the disclosing command share it.
func addDesignFlags(designCommand *cobra.Command, variantCount *int, answersPath *string, noPick *bool, printJSON *bool) {
	designCommand.Flags().IntVar(variantCount, "variants", designDefaultVariantCount, "how many variants to propose (1 to 3)")
	designCommand.Flags().StringVar(answersPath, designAnswersFlag, "", "answer the pick question from a JSON or YAML answer file")
	designCommand.Flags().BoolVar(noPick, designNoPickFlag, false, "only propose the variants; pick later with forge design pick")
	designCommand.Flags().BoolVar(printJSON, "json", false, "print the result as JSON")
}

// NewDesignPickCommand builds `forge design pick <letter> [--json]`.
func NewDesignPickCommand(designService types.DesignService) *cobra.Command {
	var printJSON bool

	pickCommand := &cobra.Command{
		Use:   "pick <letter>",
		Short: "Make one design variant the project's spec.yaml",
		Args:  requireOneVariantLetter,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service: it checks the letter, the variant files, the hash and the lint.
			if err := designService.PickVariant(arguments[0]); err != nil {
				return err
			}

			// 2. Map to a DTO and print.
			pickDTO := designmappers.ToPickResultDTO(arguments[0])
			if printJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), pickDTO)
			}
			fmt.Fprintf(command.OutOrStdout(), "picked variant %s → %s (gate %s approved)\n", pickDTO.Picked, pickDTO.SpecPath, pickDTO.Gate)
			return nil
		},
	}

	pickCommand.Flags().BoolVar(&printJSON, "json", false, "print the result as JSON")
	return pickCommand
}

// requireNoDesignArguments refuses positional arguments: forge design is configured with flags only.
func requireNoDesignArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", "forge design takes no arguments (use forge design pick <letter> to pick)")
}

// requireOneVariantLetter accepts exactly one argument, the letter to pick.
func requireOneVariantLetter(command *cobra.Command, arguments []string) error {
	if len(arguments) == 1 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("variant", "forge design pick takes exactly one letter: a, b or c")
}

// checkDesignFlags refuses --answers together with --no-pick: with no pick there is no question to answer.
func checkDesignFlags(noPick bool, answersGiven bool) error {
	if noPick && answersGiven {
		return sharederrors.NewErrInvalidInput("answers", "cannot be used together with --no-pick")
	}
	return nil
}

// chooseDesignPrompter returns no prompter for --no-pick, the answer-file prompter for --answers
// (its errors unchanged), and otherwise the terminal prompter. With --json the questions go to stderr,
// so stdout stays one JSON document.
func chooseDesignPrompter(command *cobra.Command, noPick bool, answersPath string, printJSON bool) (types.Prompter, error) {
	if noPick {
		return nil, nil
	}
	if command.Flags().Changed(designAnswersFlag) {
		answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(answersPath)
		if err != nil {
			return nil, err
		}
		return answerFilePrompter, nil
	}
	questionOutput := command.OutOrStdout()
	if printJSON {
		questionOutput = command.ErrOrStderr()
	}
	return sharedcommands.NewTerminalPrompter(command.Context(), command.InOrStdin(), questionOutput), nil
}

// isTerminalPrompter reports whether a person reads the pick question: only the terminal prompter shows it. An answer
// file or no prompter shows nothing.
func isTerminalPrompter(prompter types.Prompter) bool {
	_, isTerminal := prompter.(*sharedcommands.TerminalPrompter)
	return isTerminal
}

// printDesignWarnings prints what the person must know before the build, one line each.
func printDesignWarnings(output io.Writer, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintln(output, "Note: "+warning)
	}
}

// printDesignResultText prints the flow story, framework note, checks line, warnings, variant table, recommendation and pick line.
func printDesignResultText(output io.Writer, resultDTO designdtos.DesignResultDTO, questionWasShown bool) {
	fmt.Fprintf(output, "design · %d variants · run %s\n", len(resultDTO.Variants), resultDTO.DesignRunID)
	if resultDTO.FlowStory != "" {
		fmt.Fprintln(output, resultDTO.FlowStory)
	}
	if resultDTO.FrameworkNote != "" {
		fmt.Fprintln(output, resultDTO.FrameworkNote)
	}
	if resultDTO.ChecksLine != "" {
		fmt.Fprintln(output, resultDTO.ChecksLine)
	}
	printDesignWarnings(output, resultDTO.Warnings)
	for _, summary := range resultDTO.Variants {
		// The pick question already showed the schema note, so the table shows it only when no question was shown to a person.
		schemaNote := summary.SchemaNote
		summary.SchemaNote = ""
		fmt.Fprintf(output, "  %s %-12s %s\n", summary.Letter, summary.Style, designmappers.ToVariantLineText(summary))
		if schemaNote != "" && !questionWasShown {
			fmt.Fprintf(output, "    %s\n", schemaNote)
		}
	}
	if resultDTO.Recommended != "" {
		fmt.Fprintf(output, "recommended: %s\n", resultDTO.Recommended)
	}
	if resultDTO.Picked != "" {
		fmt.Fprintf(output, "picked: %s → %s\n", resultDTO.Picked, resultDTO.SpecPath)
		return
	}
	if resultDTO.Recommended != "" {
		fmt.Fprintln(output, "pick one with: forge design pick <letter>")
	}
}
