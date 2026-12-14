package lintrules

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// DataEgressRuleID is the id of the rule that checks nodes declare where their data goes.
const DataEgressRuleID = "L0-09"

// dataEgressRuleTitle is the short name of L0-09.
const dataEgressRuleTitle = "data-egress-declared"

// maxHostNameLength is the longest host name allowed, in bytes.
const maxHostNameLength = 253

// maxHostLabelLength is the longest part of a host name between two dots, in bytes.
const maxHostLabelLength = 63

// minHostLabelCount is how many dot-separated labels a host name needs at least ("api.x.com" has three).
const minHostLabelCount = 2

// dataEgressRule is L0-09: every node that sends data off the machine declares the hosts it sends to,
// and each declared entry is a host name (PRD §14 Data handling, D13, D14).
type dataEgressRule struct{}

// NewDataEgressRule builds the L0-09 rule.
func NewDataEgressRule() types.Rule {
	return dataEgressRule{}
}

// ID returns "L0-09".
func (rule dataEgressRule) ID() string { return DataEgressRuleID }

// Title returns "data-egress-declared".
func (rule dataEgressRule) Title() string { return dataEgressRuleTitle }

// Check looks at every node in order: a node that sends data off the machine needs a data_egress entry,
// and every entry must be a host name.
func (rule dataEgressRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}

	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		shownNodeID := DisplayName(node.ID)
		path := nodePath(index) + ".data_egress"
		// 1. A node that sends data off the machine must say where it goes (R18).
		if reason, sendsData := egressReason(node); sendsData && len(node.DataEgress) == 0 {
			message := fmt.Sprintf("%s sends data off the machine (%s) but declares no data_egress", shownNodeID, reason)
			findings = append(findings, newDataEgressError(node.ID, path, message))
		}
		// 2. Every entry must be a host name (R19).
		for entryIndex, entry := range node.DataEgress {
			if isHostName(entry) {
				continue
			}
			message := fmt.Sprintf("data_egress entry %s of %s is not a host name such as api.x.com", DisplayName(entry), shownNodeID)
			findings = append(findings, newDataEgressError(node.ID, fmt.Sprintf("%s[%d]", path, entryIndex), message))
		}
	}
	return findings
}

// newDataEgressError builds one L0-09 error finding.
func newDataEgressError(nodeID string, path string, message string) designmodels.LintFinding {
	return newLintFinding(DataEgressRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// egressReason returns why the node sends data off the machine, first that applies in the order llm, agent,
// external write, connector; false when it keeps its data local (a local filesystem read is not a connector).
func egressReason(node designmodels.SpecNode) (string, bool) {
	if node.Kind == designmodels.NodeKindLLM {
		return "it is an llm node", true
	}
	if node.Kind == designmodels.NodeKindAgent {
		return "it is an agent node", true
	}
	if node.Effects == designmodels.NodeEffectExternalWrite {
		return "it makes an external write", true
	}
	if node.Kind == designmodels.NodeKindAction && !isBlank(node.Uses) && !IsLocalFilesystemRead(node) {
		return "it calls a connector", true
	}
	return "", false
}

// localFilesystemUsesPrefix starts the uses value of an action that works on files of this machine.
const localFilesystemUsesPrefix = "mcp:filesystem/"

// IsLocalFilesystemRead reports whether an action only reads or checks local files (uses mcp:filesystem/<operation>,
// effects none or read). Such a node keeps its data on the machine. The data-handling summary uses the same rule.
func IsLocalFilesystemRead(node designmodels.SpecNode) bool {
	if node.Kind != designmodels.NodeKindAction || !strings.HasPrefix(node.Uses, localFilesystemUsesPrefix) {
		return false
	}
	return node.Effects == designmodels.NodeEffectRead || node.Effects == designmodels.NodeEffectNone
}

// isHostName reports whether entry is a lower-case host name: at most 253 bytes, at least two labels split
// on ".", each label 1–63 bytes of [a-z0-9-] that does not start or end with "-".
func isHostName(entry string) bool {
	if entry == "" || len(entry) > maxHostNameLength {
		return false
	}
	labels := strings.Split(entry, ".")
	if len(labels) < minHostLabelCount {
		return false
	}
	for _, label := range labels {
		if !isHostLabel(label) {
			return false
		}
	}
	return true
}

// isHostLabel reports whether label is 1–63 bytes of [a-z0-9-] and does not start or end with "-".
func isHostLabel(label string) bool {
	if label == "" || len(label) > maxHostLabelLength {
		return false
	}
	if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return false
	}
	for _, character := range label {
		if !isHostLabelCharacter(character) {
			return false
		}
	}
	return true
}

// isHostLabelCharacter reports whether a character is a lower-case letter, a digit or "-".
func isHostLabelCharacter(character rune) bool {
	isLowerCaseLetter := character >= 'a' && character <= 'z'
	isDigit := character >= '0' && character <= '9'
	return isLowerCaseLetter || isDigit || character == '-'
}
