package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/services"
)

// newLintCommand builds `forge lint [--file <path>] [--json]`.
// It prints the report whenever the service produced one (also when lint failed), then returns the
// service error unchanged, so Execute prints one error line and exits with its code.
func newLintCommand(specLintService services.SpecLintService) *cobra.Command {
	var filePath string
	var printJSON bool

	lintCommand := &cobra.Command{
		Use:   "lint",
		Short: "Run the L0 lint rules on the workflow spec",
		Args:  requireNoLintArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service: it checks the path, loads the spec and runs every rule.
			report, err := specLintService.LintSpec(filePath)

			// 2. No rule ran (bad path, no spec, load failure): print nothing but the error.
			if report.RulesRun == 0 {
				return err
			}

			// 3. Map to a DTO and print it as JSON or as text, then hand back the service's verdict.
			reportDTO := mappers.ToLintReportDTO(report)
			if printJSON {
				if printErr := printLintReportJSON(command.OutOrStdout(), reportDTO); printErr != nil {
					return printErr
				}
				return err
			}
			printLintReportText(command.OutOrStdout(), reportDTO)
			return err
		},
	}

	lintCommand.Flags().StringVar(&filePath, "file", models.DefaultSpecPath, "the spec file, relative to the forge folder")
	lintCommand.Flags().BoolVar(&printJSON, "json", false, "print the lint report as JSON")
	return lintCommand
}

// requireNoLintArguments refuses positional arguments: the spec is chosen with --file.
func requireNoLintArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return apperrors.NewErrInvalidInput("arguments", "forge lint takes no arguments (use --file)")
}

// printLintReportText prints the header line, then one "<severity> <rule_id> <path>: <message>" line per finding.
func printLintReportText(output io.Writer, reportDTO dtos.LintReportDTO) {
	verdict := "FAIL"
	if reportDTO.Passed {
		verdict = "PASS"
	}
	fmt.Fprintf(output, "Lint %s: %s · %s · %s · %s\n", reportDTO.SpecPath, verdict,
		lintCountWithNoun(reportDTO.ErrorCount, "error"),
		lintCountWithNoun(reportDTO.WarningCount, "warning"),
		lintCountWithNoun(reportDTO.RulesRun, "rule"))
	for _, findingDTO := range reportDTO.Findings {
		fmt.Fprintf(output, "%s %s %s: %s\n", findingDTO.Severity, findingDTO.RuleID, findingDTO.Path, findingDTO.Message)
	}
}

// lintCountWithNoun writes "1 error" or "2 errors": the noun gets an "s" unless the count is exactly one.
func lintCountWithNoun(count int, noun string) string {
	if count == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

// printLintReportJSON prints the DTO as indented JSON and nothing else.
func printLintReportJSON(output io.Writer, reportDTO dtos.LintReportDTO) error {
	encoded, err := json.MarshalIndent(reportDTO, "", "  ")
	// The DTO holds only strings, ints and bools, so this cannot fail today; the error is still returned, never ignored.
	if err != nil {
		return err
	}
	fmt.Fprintf(output, "%s\n", encoded)
	return nil
}
