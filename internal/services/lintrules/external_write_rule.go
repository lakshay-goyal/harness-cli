package lintrules

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// ExternalWriteRuleID is the id of the rule that checks every external write is safe to retry.
const ExternalWriteRuleID = "L0-03"

// externalWriteRuleTitle is the short name of L0-03.
const externalWriteRuleTitle = "external-write-reliability"

// externalWriteRule is L0-03: every node with effects external_write has an idempotency key,
// declares replay and has a retry policy (PRD §10.1).
type externalWriteRule struct{}

// NewExternalWriteRule builds the L0-03 rule.
func NewExternalWriteRule() types.Rule {
	return externalWriteRule{}
}

// ID returns "L0-03".
func (rule externalWriteRule) ID() string { return ExternalWriteRuleID }

// Title returns "external-write-reliability".
func (rule externalWriteRule) Title() string { return externalWriteRuleTitle }

// Check looks at every external write in node order and reports each missing reliability field,
// then warns when the idempotency key changes between attempts.
func (rule externalWriteRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}

	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if node.Effects != designmodels.NodeEffectExternalWrite {
			continue
		}
		findings = append(findings, checkExternalWrite(index, node)...)
	}
	return findings
}

// checkExternalWrite returns the findings of one external write, in the §4.2 row order.
func checkExternalWrite(index int, node designmodels.SpecNode) []designmodels.LintFinding {
	shownNodeID := DisplayName(node.ID)
	path := nodePath(index)

	var findings []designmodels.LintFinding
	// 1. The idempotency key must be there.
	if isBlank(node.IdempotencyKey) {
		message := fmt.Sprintf("external write %s has no idempotency_key, so a retry could repeat the effect", shownNodeID)
		findings = append(findings, newExternalWriteError(node.ID, path+".idempotency_key", message))
	}
	// 2. Replay must be exactly safe or unsafe.
	if message := describeReplayProblem(shownNodeID, node.Replay); message != "" {
		findings = append(findings, newExternalWriteError(node.ID, path+".replay", message))
	}
	// 3. A retry block must be there.
	if node.Retry == nil {
		message := fmt.Sprintf("external write %s has no retry policy", shownNodeID)
		findings = append(findings, newExternalWriteError(node.ID, path+".retry", message))
	}
	// 4. The key must not change between attempts.
	if token, found := volatileKeyToken(node.IdempotencyKey); found {
		message := fmt.Sprintf("idempotency_key of %s uses %s, which changes between attempts; derive the key from the node's input", shownNodeID, token)
		findings = append(findings, newLintFinding(ExternalWriteRuleID, designmodels.LintSeverityWarning, node.ID, path+".idempotency_key", message))
	}
	return findings
}

// newExternalWriteError builds one L0-03 error finding.
func newExternalWriteError(nodeID string, path string, message string) designmodels.LintFinding {
	return newLintFinding(ExternalWriteRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// describeReplayProblem returns the message for a replay value that is not exactly safe or unsafe, or "" when it is.
func describeReplayProblem(shownNodeID string, replay string) string {
	if replay == designmodels.NodeReplaySafe || replay == designmodels.NodeReplayUnsafe {
		return ""
	}
	if isBlank(replay) {
		return fmt.Sprintf("external write %s does not declare replay (safe or unsafe)", shownNodeID)
	}
	return fmt.Sprintf("external write %s has replay %s; use safe or unsafe", shownNodeID, DisplayName(replay))
}

// volatileKeyToken returns the first of "now(", "uuid", "random" and "attempt" that the key contains, ignoring case.
// These give a different value on every attempt, and a key only protects retries when every retry sends the
// same key (D03).
func volatileKeyToken(idempotencyKey string) (string, bool) {
	volatileKeyTokens := []string{"now(", "uuid", "random", "attempt"}
	lowerCaseKey := strings.ToLower(idempotencyKey)
	for _, token := range volatileKeyTokens {
		if strings.Contains(lowerCaseKey, token) {
			return token, true
		}
	}
	return "", false
}
