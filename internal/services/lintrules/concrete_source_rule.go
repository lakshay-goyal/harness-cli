package lintrules

import (
	"fmt"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// ConcreteSourceRuleID is the id of the rule that checks a read step names its source.
const ConcreteSourceRuleID = "L0-10"

// concreteSourceRuleTitle is the short name of L0-10.
const concreteSourceRuleTitle = "concrete-source"

// concreteSourceRule is L0-10: a read step has an address, query or resource in its settings.
type concreteSourceRule struct{}

// NewConcreteSourceRule builds the L0-10 rule.
func NewConcreteSourceRule() types.Rule {
	return concreteSourceRule{}
}

// ID returns "L0-10".
func (rule concreteSourceRule) ID() string { return ConcreteSourceRuleID }

// Title returns "concrete-source".
func (rule concreteSourceRule) Title() string { return concreteSourceRuleTitle }

// Check reports every read step whose settings name no source address, query or resource.
func (rule concreteSourceRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}
	catalogue, catalogueErr := definitions.DefaultBlockCatalogue()
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if !nodeReadsSource(node, catalogue, catalogueErr == nil) {
			continue
		}
		if hasConcreteSource(node.Settings) {
			continue
		}
		message := fmt.Sprintf("read step %s names no address, query or resource in settings; add settings.url (for example https://news.google.com/rss), settings.query or settings.resource", DisplayName(node.ID))
		findings = append(findings, newS05Finding(ConcreteSourceRuleID, spec, node.ID, nodePath(index)+".settings", message))
	}
	return findings
}

// nodeReadsSource reports whether a node is a read step: its effects are read or its block has read effects.
func nodeReadsSource(node designmodels.SpecNode, catalogue definitions.BlockCatalogue, catalogueOK bool) bool {
	if node.Kind == designmodels.NodeKindTrigger {
		return false
	}
	if node.Effects == designmodels.NodeEffectRead {
		return true
	}
	if catalogueOK && node.Block != "" {
		if definition, found := catalogue.Definition(node.Block); found && definition.Effects == designmodels.NodeEffectRead {
			return true
		}
	}
	return false
}

// concreteSourceKeys are the setting names that name where a read step gets its data.
var concreteSourceKeys = []string{"url", "uri", "address", "query", "resource", "endpoint", "feed", "source", "path", "href", "rss", "search"}

// hasConcreteSource reports whether settings holds a non-blank concrete-source key at any depth.
func hasConcreteSource(settings map[string]any) bool {
	if len(settings) == 0 {
		return false
	}
	for key, value := range settings {
		if isConcreteSourceKey(key) && !isBlankLintValue(value) {
			return true
		}
		if hasNestedConcreteSource(value) {
			return true
		}
	}
	return false
}

// isConcreteSourceKey reports whether key names a source address, query or resource.
func isConcreteSourceKey(key string) bool {
	lowerKey := strings.ToLower(strings.TrimSpace(key))
	for _, wanted := range concreteSourceKeys {
		if lowerKey == wanted {
			return true
		}
	}
	return false
}

// hasNestedConcreteSource checks maps and lists inside one setting for a concrete source.
func hasNestedConcreteSource(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		return hasConcreteSource(typed)
	case []any:
		for _, item := range typed {
			if child, ok := item.(map[string]any); ok && hasConcreteSource(child) {
				return true
			}
		}
	}
	return false
}

// isBlankLintValue reports whether a setting value is nil or a blank string.
func isBlankLintValue(value any) bool {
	if value == nil {
		return true
	}
	if text, isText := value.(string); isText {
		return isBlank(text)
	}
	return false
}

// newS05Finding builds a finding of a new S05 rule: an error for a spec with a target, a warning for an older one.
func newS05Finding(ruleID string, spec *designmodels.WorkflowSpec, nodeID string, path string, message string) designmodels.LintFinding {
	severity := designmodels.LintSeverityError
	if spec == nil || spec.Target == nil {
		severity = designmodels.LintSeverityWarning
	}
	return newLintFinding(ruleID, severity, nodeID, path, message)
}
