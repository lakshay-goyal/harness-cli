package lintrules

import (
	"fmt"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// TargetSupportedRuleID is the id of the rule that checks every block is supported by the chosen framework.
const TargetSupportedRuleID = "L0-11"

// targetSupportedRuleTitle is the short name of L0-11.
const targetSupportedRuleTitle = "target-supports-blocks"

// targetSupportedRule is L0-11: every block in the design has a writer for the chosen framework. A block marked
// "not yet" for that framework is refused with the block name and the frameworks that do support it.
type targetSupportedRule struct{}

// NewTargetSupportedRule returns rule L0-11.
func NewTargetSupportedRule() types.Rule {
	return targetSupportedRule{}
}

// ID returns "L0-11".
func (rule targetSupportedRule) ID() string { return TargetSupportedRuleID }

// Title returns "target-supports-blocks".
func (rule targetSupportedRule) Title() string { return targetSupportedRuleTitle }

// Check reports every block the chosen framework cannot build yet.
func (rule targetSupportedRule) Check(input types.LintInput) []designmodels.LintFinding {
	if input.Spec == nil {
		return nil
	}
	if findings := checkTargetDiffersFromIntent(input, rule); len(findings) > 0 {
		// Keep checking blocks too, so a spec with two problems gets both.
		return append(findings, rule.checkBlocks(input)...)
	}
	if !specHasBlock(input.Spec) {
		return nil
	}
	return rule.checkBlocks(input)
}

// checkTargetDiffersFromIntent reports a spec target whose framework is not the signed intent's framework.
func checkTargetDiffersFromIntent(input types.LintInput, rule targetSupportedRule) []designmodels.LintFinding {
	if input.Spec == nil || input.Spec.Target == nil || isBlank(input.Spec.Target.Framework) {
		return nil
	}
	framework, err := intake.FrameworkOf(input.Intent)
	if err != nil {
		return []designmodels.LintFinding{newLintFinding(TargetSupportedRuleID, designmodels.LintSeverityError, "", "intent.framework",
			printableText("the design target cannot be checked: "+err.Error()))}
	}
	if input.Spec.Target.Framework == framework {
		return nil
	}
	message := fmt.Sprintf("target framework %s differs from the signed intent framework %s; set target.framework to %s", input.Spec.Target.Framework, framework, framework)
	return []designmodels.LintFinding{newLintFinding(TargetSupportedRuleID, designmodels.LintSeverityError, "", "target.framework", printableText(message))}
}

// checkBlocks reports every block the chosen framework cannot build yet.
func (rule targetSupportedRule) checkBlocks(input types.LintInput) []designmodels.LintFinding {
	if input.Spec == nil || !specHasBlock(input.Spec) {
		return nil
	}
	framework, err := intake.FrameworkOf(input.Intent)
	if err != nil {
		return []designmodels.LintFinding{newLintFinding(TargetSupportedRuleID, designmodels.LintSeverityError, "", "intent.framework",
			printableText("the design cannot be checked: "+err.Error()))}
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return []designmodels.LintFinding{newLintFinding(TargetSupportedRuleID, designmodels.LintSeverityError, "", "blocks",
			printableText("the block catalogue is broken: "+err.Error()))}
	}
	findings := []designmodels.LintFinding{}
	for index, node := range input.Spec.Nodes {
		if node.Block == "" {
			continue
		}
		findings = append(findings, rule.nodeFindings(index, node, framework, catalogue, input.Spec)...)
	}
	return findings
}

// specHasBlock reports whether any node in the spec names a block.
func specHasBlock(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if node.Block != "" {
			return true
		}
	}
	return false
}

// nodeFindings reports the block problems of one node for the chosen framework.
func (rule targetSupportedRule) nodeFindings(index int, node designmodels.SpecNode, framework string, catalogue definitions.BlockCatalogue, spec *designmodels.WorkflowSpec) []designmodels.LintFinding {
	if _, found := catalogue.Definition(node.Block); !found {
		return []designmodels.LintFinding{newS05Finding(TargetSupportedRuleID, spec, node.ID,
			nodePath(index)+".block", printableText(fmt.Sprintf("unknown block %q; known blocks: %s", node.Block, strings.Join(catalogue.Names(), ", "))))}
	}
	if err := catalogue.SupportProblem(framework, node.Block); err != nil {
		return []designmodels.LintFinding{newS05Finding(TargetSupportedRuleID, spec, node.ID,
			nodePath(index)+".block", printableText(err.Error()+" ; choose a supported block or another framework listed above"))}
	}
	if node.Block == "code.custom" {
		if err := definitions.CodeCustomLanguageProblem(framework, node.Settings); err != nil {
			return []designmodels.LintFinding{newS05Finding(TargetSupportedRuleID, spec, node.ID,
				nodePath(index)+".settings.language", printableText(err.Error()+" ; set settings.language for this framework"))}
		}
	}
	return nil
}
