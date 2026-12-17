package lintrules

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// CanBeBuiltRuleID is the id of the rule that asks the builder whether it can build the design.
const CanBeBuiltRuleID = "L0-17"

// canBeBuiltRuleTitle is the short name of L0-17.
const canBeBuiltRuleTitle = "can-be-built"

// canBeBuiltFrameworkPath is where the chosen framework is stored, for a finding about the framework itself.
const canBeBuiltFrameworkPath = "intent.framework"

// canBeBuiltRule is L0-17: the chosen framework's compile target can build the design. The target's own check
// answers, so a design that passes lint is never refused by the build.
type canBeBuiltRule struct {
	checker types.SpecBuildChecker
}

// NewCanBeBuiltRule returns rule L0-17. A nil checker makes every check fail closed.
func NewCanBeBuiltRule(checker types.SpecBuildChecker) types.Rule {
	return canBeBuiltRule{checker: checker}
}

// ID returns "L0-17".
func (rule canBeBuiltRule) ID() string { return CanBeBuiltRuleID }

// Title returns "can-be-built".
func (rule canBeBuiltRule) Title() string { return canBeBuiltRuleTitle }

// Check reports every part of the design the build for the chosen framework would refuse.
func (rule canBeBuiltRule) Check(input types.LintInput) []designmodels.LintFinding {
	if input.Spec == nil {
		return nil
	}
	framework, err := intake.FrameworkOf(input.Intent)
	if err != nil {
		return []designmodels.LintFinding{canBeBuiltError(canBeBuiltFrameworkPath, "the design cannot be checked: "+err.Error())}
	}
	if rule.checker == nil {
		return []designmodels.LintFinding{canBeBuiltError(canBeBuiltFrameworkPath,
			"the design cannot be checked for "+DisplayName(framework)+": the build check is missing")}
	}
	problems, err := rule.checker.CheckSpecForFramework(framework, input.Spec, input.Intent)
	if err != nil {
		return []designmodels.LintFinding{canBeBuiltError(canBeBuiltFrameworkPath,
			fmt.Sprintf("the design cannot be checked for %s: %v", DisplayName(framework), err))}
	}
	findings := []designmodels.LintFinding{}
	for _, problem := range problems {
		if problem.Warning {
			findings = append(findings, canBeBuiltFinding(designmodels.LintSeverityWarning, problem.Path, problem.Message))
			continue
		}
		findings = append(findings, canBeBuiltError(problem.Path, problem.Message))
	}
	return findings
}

// canBeBuiltError builds one L0-17 error. The path names the place, so no node id is needed.
func canBeBuiltError(path string, message string) designmodels.LintFinding {
	return canBeBuiltFinding(designmodels.LintSeverityError, path, message)
}

// canBeBuiltFinding builds one L0-17 finding. A warning is a refusal the build does not make for an older spec.
func canBeBuiltFinding(severity string, path string, message string) designmodels.LintFinding {
	return newLintFinding(CanBeBuiltRuleID, severity, "", printableText(path), printableText(message))
}

// printableText replaces every character a terminal would act on with a space, because the build check quotes ids
// and names from the spec as they are.
func printableText(text string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsPrint(character) {
			return character
		}
		return ' '
	}, text)
}
