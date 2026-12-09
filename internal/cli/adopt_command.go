package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/services"
)

// adoptNextStepText is the last line of the summary.
const adoptNextStepText = "next: review the assumed values in intent.yaml, then continue with forge build and forge verify"

// adoptOutcomeOutput is the --json shape (snake_case tags), built from models.AdoptOutcome in this file.
type adoptOutcomeOutput struct {
	SourcePath    string                `json:"source_path"`
	Kind          string                `json:"kind"`
	SourceName    string                `json:"source_name"`
	SpecID        string                `json:"spec_id"`
	NodeCount     int                   `json:"node_count"`
	EdgeCount     int                   `json:"edge_count"`
	Assumptions   []models.Assumption   `json:"assumptions"`
	NotImported   []models.AdoptFinding `json:"not_imported"`
	WrittenFiles  []string              `json:"written_files"`
	VerifyVerdict string                `json:"verify_verdict"`
	ReportPath    string                `json:"report_path"`
}

// newAdoptCommand builds `forge adopt <path>`.
func newAdoptCommand(adoptService services.AdoptService) *cobra.Command {
	var kind, name string
	var printAsJSON bool

	adoptCommand := &cobra.Command{
		Use:   "adopt <path>",
		Short: "Import an n8n export or a script, infer a spec and run the first check (L0)",
		Args:  requireOneAdoptArgument,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the argument and the flags into one request.
			request := services.AdoptRequest{SourcePath: arguments[0], Kind: kind, Name: name}

			// 2. Call the service once. An L0 failure comes back together with the outcome.
			outcome, err := adoptService.Adopt(command.Context(), request)
			if outcome.SpecID == "" {
				return err
			}

			// 3. Print the summary first, then return the error so its line comes last.
			if printError := printAdoptOutcome(command.OutOrStdout(), outcome, printAsJSON); printError != nil {
				return printError
			}
			return err
		},
	}

	adoptCommand.Flags().StringVar(&kind, "kind", services.AdoptKindAuto, "what the file is: auto, n8n or script")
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
	return apperrors.NewErrInvalidInput("arguments", "forge adopt takes exactly one argument: the path of the file to adopt")
}

// adoptFlagError turns a flag that cannot be parsed into ErrInvalidInput (exit 2).
func adoptFlagError(command *cobra.Command, err error) error {
	return apperrors.NewErrInvalidInput("flags", err.Error())
}

// printAdoptOutcome prints the outcome as indented JSON or as the §4.6 text.
func printAdoptOutcome(output io.Writer, outcome models.AdoptOutcome, printAsJSON bool) error {
	if printAsJSON {
		data, err := json.MarshalIndent(mapAdoptOutcomeToOutput(outcome), "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "%s\n", data)
		return err
	}
	printAdoptText(output, outcome)
	return nil
}

// mapAdoptOutcomeToOutput copies the outcome and turns empty lists into [] so JSON never shows null.
func mapAdoptOutcomeToOutput(outcome models.AdoptOutcome) adoptOutcomeOutput {
	output := adoptOutcomeOutput{
		SourcePath: outcome.SourcePath, Kind: outcome.Kind, SourceName: outcome.SourceName, SpecID: outcome.SpecID,
		NodeCount: outcome.NodeCount, EdgeCount: outcome.EdgeCount,
		Assumptions: outcome.Assumptions, NotImported: outcome.NotImported, WrittenFiles: outcome.WrittenFiles,
		VerifyVerdict: outcome.VerifyVerdict, ReportPath: outcome.ReportPath,
	}
	if output.Assumptions == nil {
		output.Assumptions = []models.Assumption{}
	}
	if output.NotImported == nil {
		output.NotImported = []models.AdoptFinding{}
	}
	if output.WrittenFiles == nil {
		output.WrittenFiles = []string{}
	}
	return output
}

// printAdoptText prints the summary lines. Lines about empty lists are left out.
func printAdoptText(output io.Writer, outcome models.AdoptOutcome) {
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
	if kind == services.AdoptKindN8n {
		return "n8n workflow"
	}
	return kind
}

// oneLineAdoptText puts text on one line, so a value from a file cannot break the summary.
func oneLineAdoptText(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// joinAdoptAssumptions writes "slot = value; slot = value".
func joinAdoptAssumptions(assumptions []models.Assumption) string {
	parts := []string{}
	for _, assumption := range assumptions {
		parts = append(parts, assumption.Slot+" = "+oneLineAdoptText(assumption.Value))
	}
	return strings.Join(parts, "; ")
}

// joinAdoptFindings writes "part: reason; part: reason".
func joinAdoptFindings(findings []models.AdoptFinding) string {
	parts := []string{}
	for _, finding := range findings {
		parts = append(parts, oneLineAdoptText(finding.Part)+": "+oneLineAdoptText(finding.Reason))
	}
	return strings.Join(parts, "; ")
}

// describeAdoptVerification writes the L0 line: the verdict and the report path.
func describeAdoptVerification(outcome models.AdoptOutcome) string {
	if outcome.VerifyVerdict == "" {
		return "L0: not run"
	}
	line := "L0: " + outcome.VerifyVerdict
	if outcome.ReportPath != "" {
		line += " — report: " + outcome.ReportPath
	}
	return line
}
