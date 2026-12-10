// Package lintrules holds the L0 lint rules: fast, deterministic checks of a workflow spec.
//
// Each rule lives in its own file as one unexported struct plus one New…Rule() constructor.
// A rule only reads its LintInput and returns findings: no I/O, no logging and no panics.
// The lint service (internal/services/design/spec_lint_service.go) runs the rules it is given.
package lintrules

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
)

// LintInput is everything a rule may look at. The lint service builds it once per run.
type LintInput struct {
	Spec                    *designmodels.WorkflowSpec
	Intent                  *intakemodels.IntentContract // nil when intent.yaml does not exist
	Claims                  []researchmodels.Claim       // empty when claims.jsonl does not exist
	Now                     time.Time
	ProjectedMonthlyCostUSD float64
	CostKnown               bool
	TestIndex               map[string][]string // SC id → test ids; empty before build
}

// Rule is one L0 lint rule. Check must be pure: no I/O, no logging, no panics.
type Rule interface {
	// ID is the rule's id, for example "L0-01".
	ID() string
	// Title is the rule's short name, for example "dag-acyclic-and-reachable".
	Title() string
	// Check returns every problem the rule finds in the input, always in the same order.
	Check(input LintInput) []designmodels.LintFinding
}

// DisplayName returns text unchanged when it is non-empty and uses only [A-Za-z0-9_.-], otherwise strconv.Quote(text).
// Every piece of spec text in a message goes through it, so spec text cannot inject terminal control characters.
func DisplayName(text string) string {
	if text == "" {
		return strconv.Quote(text)
	}
	for _, character := range text {
		if !isSimpleNameCharacter(character) {
			return strconv.Quote(text)
		}
	}
	return text
}

// isSimpleNameCharacter reports whether the character is an ASCII letter, a digit, '_', '.' or '-'.
func isSimpleNameCharacter(character rune) bool {
	isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
	isDigit := character >= '0' && character <= '9'
	return isLetter || isDigit || character == '_' || character == '.' || character == '-'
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
