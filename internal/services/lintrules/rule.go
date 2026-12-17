// Package lintrules holds the L0 lint rules: fast, deterministic checks of a workflow spec.
//
// Each rule lives in its own file as one unexported struct plus one New…Rule() constructor.
// A rule only reads its LintInput and returns findings: no I/O, no logging and no panics.
// The lint service (internal/services/design/spec_lint_service.go) runs the rules it is given.
package lintrules

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
)

// DisplayName is shared.DisplayName: every piece of spec text in a message goes through it.
func DisplayName(text string) string {
	return shared.DisplayName(text)
}

// newLintFinding builds one finding.
func newLintFinding(ruleID string, severity string, nodeID string, path string, message string) designmodels.LintFinding {
	return designmodels.LintFinding{RuleID: ruleID, Severity: severity, NodeID: nodeID, Path: path, Message: message}
}

// nodePath is the path of the node at index, for example "nodes[4]".
func nodePath(index int) string {
	return fmt.Sprintf("nodes[%d]", index)
}

// isBlank reports whether text is empty or only spaces.
func isBlank(text string) bool {
	return strings.TrimSpace(text) == ""
}

// containsText reports whether texts holds wanted.
func containsText(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}
