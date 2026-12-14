package adoptcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/adoptdtos"
	"harness_cli/internal/mappers/adoptmappers"
	"harness_cli/internal/services/adopt"
	"harness_cli/internal/types"
)

// adoptNextStepText is the last line of the summary.
const adoptNextStepText = "next: review the assumed values in intent.yaml, then continue with forge build and forge verify"

// NewAdoptCommand builds `forge adopt <path>`.
func NewAdoptCommand(adoptService types.AdoptService) *cobra.Command {
	var kind, name string
	var printAsJSON bool

	adoptCommand := &cobra.Command{
		Use:   "adopt <path>",
		Short: "Import an n8n export or a script, infer a spec and run the first check (L0)",
		Args:  requireOneAdoptArgument,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the argument and the flags into one request.
			request := types.AdoptRequest{SourcePath: arguments[0], Kind: kind, Name: name}

			// 2. Call the service once. An L0 failure comes back together with the outcome.
			outcome, err := adoptService.Adopt(command.Context(), request)
			if outcome.SpecID == "" {
				return err
			}

			// 3. Map to the DTO and print the summary first, then return the error so its line comes last.
			if printError := printAdoptOutcome(command.OutOrStdout(), adoptmappers.ToAdoptOutcomeDTO(outcome), printAsJSON); printError != nil {
				return printError
			}
			return err
		},
	}

	adoptCommand.Flags().StringVar(&kind, "kind", adopt.AdoptKindAuto, "what the file is: auto, n8n or script")
	adoptCommand.Flags().StringVar(&name, "name", "", "the spec id (default: from the workflow name or the file name)")
	adoptCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the summary as JSON")
	adoptCommand.SetFlagErrorFunc(adoptFlagError)
	return adoptCommand
}

// requireOneAdoptArgument accepts exactly one argument, the path of the file to adopt.
func requireOneAdoptArgument(command *cobra.Command, arguments []string) error {
	if len(arguments) == 1 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", "forge adopt takes exactly one argument: the path of the file to adopt")
}

// adoptFlagError turns a flag that cannot be parsed into ErrInvalidInput (exit 2).
func adoptFlagError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput("flags", err.Error())
}

// printAdoptOutcome prints the outcome as indented JSON or as the §4.6 text.
func printAdoptOutcome(output io.Writer, outcomeDTO adoptdtos.AdoptOutcomeDTO, printAsJSON bool) error {
	if printAsJSON {
		return sharedcommands.PrintIndentedJSON(output, outcomeDTO)
	}
	printAdoptText(output, outcomeDTO)
	return nil
}

// printAdoptText prints the summary lines. Lines about empty lists are left out.
func printAdoptText(output io.Writer, outcome adoptdtos.AdoptOutcomeDTO) {
	fmt.Fprintf(output, "Adopted %s \"%s\" as %s: %d nodes, %d edges.\n", describeAdoptKind(outcome.Kind), oneLineAdoptText(outcome.SourceName), outcome.SpecID, outcome.NodeCount, outcome.EdgeCount)
	if len(outcome.Assumptions) > 0 {
		fmt.Fprintf(output, "assumed (%d): %s\n", len(outcome.Assumptions), joinAdoptAssumptions(outcome.Assumptions))
	}
	if len(outcome.NotImported) > 0 {
		fmt.Fprintf(output, "not imported (%d): %s\n", len(outcome.NotImported), joinAdoptFindings(outcome.NotImported))
	}
	if len(outcome.WrittenFiles) > 0 {
		fmt.Fprintf(output, "wrote: %s\n", strings.Join(outcome.WrittenFiles, ", "))
	}
	fmt.Fprintf(output, "%s\n", describeAdoptVerification(outcome))
	fmt.Fprintf(output, "%s\n", adoptNextStepText)
}

// describeAdoptKind names the kind of file for the first line.
func describeAdoptKind(kind string) string {
	if kind == adopt.AdoptKindN8n {
		return "n8n workflow"
	}
	return kind
}

// oneLineAdoptText puts text on one line, so a value from a file cannot break the summary.
func oneLineAdoptText(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// joinAdoptAssumptions writes "slot = value; slot = value".
func joinAdoptAssumptions(assumptions []adoptdtos.AdoptAssumptionDTO) string {
	parts := []string{}
	for _, assumption := range assumptions {
		parts = append(parts, assumption.Slot+" = "+oneLineAdoptText(assumption.Value))
	}
	return strings.Join(parts, "; ")
}

// joinAdoptFindings writes "part: reason; part: reason".
func joinAdoptFindings(findings []adoptdtos.AdoptFindingDTO) string {
	parts := []string{}
	for _, finding := range findings {
		parts = append(parts, oneLineAdoptText(finding.Part)+": "+oneLineAdoptText(finding.Reason))
	}
	return strings.Join(parts, "; ")
}

// describeAdoptVerification writes the L0 line: the verdict and the report path.
func describeAdoptVerification(outcome adoptdtos.AdoptOutcomeDTO) string {
	if outcome.VerifyVerdict == "" {
		return "L0: not run"
	}
	line := "L0: " + outcome.VerifyVerdict
	if outcome.ReportPath != "" {
		line += " — report: " + outcome.ReportPath
	}
	return line
}
