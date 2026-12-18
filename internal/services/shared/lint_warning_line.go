package shared

import "harness_cli/internal/models/designmodels"

// LintWarningLine is the line that shows one lint warning to the user: its rule, its place and its text. Verify and
// update show warnings the same way.
func LintWarningLine(finding designmodels.LintFinding) string {
	line := "lint warning " + finding.RuleID
	if finding.Path != "" {
		line += " " + finding.Path
	}
	return line + ": " + finding.Message
}
