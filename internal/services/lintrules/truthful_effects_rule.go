package lintrules

import (
	"fmt"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// TruthfulEffectsRuleID is the id of the rule that checks declared effects match the block catalogue.
const TruthfulEffectsRuleID = "L0-16"

// truthfulEffectsRuleTitle is the short name of L0-16.
const truthfulEffectsRuleTitle = "truthful-effects"

// truthfulEffectsRule is L0-16: a step that says effects none cannot use a block that writes or logs.
type truthfulEffectsRule struct{}

// NewTruthfulEffectsRule builds the L0-16 rule.
func NewTruthfulEffectsRule() types.Rule {
	return truthfulEffectsRule{}
}

// ID returns "L0-16".
func (rule truthfulEffectsRule) ID() string { return TruthfulEffectsRuleID }

// Title returns "truthful-effects".
func (rule truthfulEffectsRule) Title() string { return truthfulEffectsRuleTitle }

// Check reports steps with effects none whose block writes or logs according to the block catalogue.
func (rule truthfulEffectsRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil || !hasNoneEffectBlockNode(spec) {
		return nil
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		message := fmt.Sprintf("cannot check truthful effects: the block catalogue is broken: %s", err.Error())
		return []designmodels.LintFinding{newS05Finding(TruthfulEffectsRuleID, spec, "", "blocks", message)}
	}
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if node.Effects != designmodels.NodeEffectNone || node.Block == "" {
			continue
		}
		definition, found := catalogue.Definition(node.Block)
		if !found {
			continue
		}
		if definition.Effects != designmodels.NodeEffectWrite && definition.Effects != designmodels.NodeEffectExternalWrite {
			continue
		}
		message := fmt.Sprintf("step %s says effects none, but block %s has effects %s; set effects: %s or use a block that does not write", DisplayName(node.ID), DisplayName(node.Block), definition.Effects, definition.Effects)
		findings = append(findings, newS05Finding(TruthfulEffectsRuleID, spec, node.ID, nodePath(index)+".effects", message))
	}
	return findings
}

// hasNoneEffectBlockNode reports whether any node claims effects none while naming a block.
func hasNoneEffectBlockNode(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if node.Effects == designmodels.NodeEffectNone && node.Block != "" {
			return true
		}
	}
	return false
}
