package designcommands

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/mappers/designmappers"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/design"
)

// NewLintCommand builds `forge lint [--file <path>] [--json]`.
// It prints the report whenever the service produced one (also when lint failed), then returns the
// service error unchanged, so Execute prints one error line and exits with its code.
func NewLintCommand(specLintService design.SpecLintService) *cobra.Command {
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
			reportDTO := designmappers.ToLintReportDTO(report)
			if printJSON {
				if printErr := sharedcommands.PrintIndentedJSON(command.OutOrStdout(), reportDTO); printErr != nil {
					return printErr
				}
				return err
			}
			printLintReportText(command.OutOrStdout(), reportDTO)
			return err
		},
	}

	lintCommand.Flags().StringVar(&filePath, "file", designmodels.DefaultSpecPath, "the spec file, relative to the forge folder")
	lintCommand.Flags().BoolVar(&printJSON, "json", false, "print the lint report as JSON")
	return lintCommand
}

// requireNoLintArguments refuses positional arguments: the spec is chosen with --file.
func requireNoLintArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", "forge lint takes no arguments (use --file)")
}

// printLintReportText prints the header line, then one "<severity> <rule_id> <path>: <message>" line per finding.
func printLintReportText(output io.Writer, reportDTO designdtos.LintReportDTO) {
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
