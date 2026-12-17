package lintrules_test

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/app"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	lintrules "harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"
)

// These tests are slice 8 of feature 012 (rule L0-17). They are red until lintrules.NewCanBeBuiltRule,
// types.SpecBuildChecker and the third parameter of app.NewLintRules exist.

// canBeBuiltFakeChecker answers for the frameworks in problemsByFramework and errors for any other.
type canBeBuiltFakeChecker struct {
	problemsByFramework map[string][]designmodels.SpecValidationProblem
	askedFrameworks     []string
}

func (checker *canBeBuiltFakeChecker) CheckSpecForFramework(framework string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) ([]designmodels.SpecValidationProblem, error) {
	checker.askedFrameworks = append(checker.askedFrameworks, framework)
	problems, isKnown := checker.problemsByFramework[framework]
	if !isKnown {
		return nil, errors.New("no checker for " + framework)
	}
	return problems, nil
}

// canBeBuiltInput is the x-posting lint input with the framework slot set (blank means no framework answer).
func canBeBuiltInput(t *testing.T, framework string) types.LintInput {
	t.Helper()

	input := policyTestInput(t, "x_posting_valid.yaml")
	if framework != "" {
		input.Intent.Assumptions = append(input.Intent.Assumptions, intakemodels.Assumption{Slot: intakemodels.FrameworkSlot, Value: framework})
	}
	return input
}

// T6: the rule is L0-17 and turns every problem of the chosen framework's checker into an error finding, in order.
func TestCanBeBuiltRuleReportsEveryProblemOfTheChosenFramework(t *testing.T) {
	checker := &canBeBuiltFakeChecker{problemsByFramework: map[string][]designmodels.SpecValidationProblem{
		"n8n":        {{Path: "nodes[2].kind", Message: "map nodes have no n8n form; use typescript"}, {Path: "trigger.type", Message: "poll triggers have no n8n form"}},
		"typescript": {},
	}}
	rule := lintrules.NewCanBeBuiltRule(checker)

	findings := policyCheckWithoutPanic(t, rule, canBeBuiltInput(t, "n8n"))

	if rule.ID() != "L0-17" || lintrules.CanBeBuiltRuleID != "L0-17" {
		t.Errorf("expected rule id L0-17, got %s", rule.ID())
	}
	expected := []designmodels.LintFinding{
		policyFinding("L0-17", designmodels.LintSeverityError, "", "nodes[2].kind", "map nodes have no n8n form; use typescript"),
		policyFinding("L0-17", designmodels.LintSeverityError, "", "trigger.type", "poll triggers have no n8n form"),
	}
	policyAssertFindings(t, expected, findings)
	if len(checker.askedFrameworks) != 1 || checker.askedFrameworks[0] != "n8n" {
		t.Errorf("expected one question about n8n, got %v", checker.askedFrameworks)
	}
}

// T6: with no framework answer the framework is typescript, and a spec the checker accepts gives no finding.
func TestCanBeBuiltRuleUsesTypeScriptWhenTheIntentHasNoFramework(t *testing.T) {
	checker := &canBeBuiltFakeChecker{problemsByFramework: map[string][]designmodels.SpecValidationProblem{"typescript": {}}}

	findings := policyCheckWithoutPanic(t, lintrules.NewCanBeBuiltRule(checker), canBeBuiltInput(t, ""))

	policyAssertFindings(t, nil, findings)
	if len(checker.askedFrameworks) != 1 || checker.askedFrameworks[0] != "typescript" {
		t.Errorf("expected one question about typescript, got %v", checker.askedFrameworks)
	}
}

// T6: an unknown framework is one error finding that names it, never "passed".
func TestCanBeBuiltRuleReportsAnUnknownFrameworkAsAFinding(t *testing.T) {
	checker := &canBeBuiltFakeChecker{problemsByFramework: map[string][]designmodels.SpecValidationProblem{"typescript": {}}}

	findings := policyCheckWithoutPanic(t, lintrules.NewCanBeBuiltRule(checker), canBeBuiltInput(t, "cobol"))

	if len(findings) != 1 {
		t.Fatalf("expected exactly one finding, got %+v", findings)
	}
	if findings[0].RuleID != "L0-17" || findings[0].Severity != designmodels.LintSeverityError || !strings.Contains(findings[0].Message, "cobol") {
		t.Errorf("expected an L0-17 error that names cobol, got %+v", findings[0])
	}
}

// T6: a known framework whose checker is missing (the checker answers with an error) is a finding too.
func TestCanBeBuiltRuleReportsAMissingCheckerAsAFinding(t *testing.T) {
	checker := &canBeBuiltFakeChecker{problemsByFramework: map[string][]designmodels.SpecValidationProblem{}}

	findings := policyCheckWithoutPanic(t, lintrules.NewCanBeBuiltRule(checker), canBeBuiltInput(t, "crewai"))

	if len(findings) != 1 || findings[0].RuleID != "L0-17" || findings[0].Severity != designmodels.LintSeverityError || !strings.Contains(findings[0].Message, "crewai") {
		t.Errorf("expected one L0-17 error that names crewai, got %+v", findings)
	}
}

// T6: no checker at all (nil) is one error finding and never a panic.
func TestCanBeBuiltRuleWithoutACheckerFailsClosed(t *testing.T) {
	findings := policyCheckWithoutPanic(t, lintrules.NewCanBeBuiltRule(nil), canBeBuiltInput(t, "typescript"))

	if len(findings) != 1 || findings[0].RuleID != "L0-17" || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("expected one L0-17 error, got %+v", findings)
	}
}

// T6: a nil spec is not checked and gives no finding, like the other rules.
func TestCanBeBuiltRuleWithANilSpecGivesNoFinding(t *testing.T) {
	findings := policyCheckWithoutPanic(t, lintrules.NewCanBeBuiltRule(&canBeBuiltFakeChecker{}), types.LintInput{})

	policyAssertFindings(t, nil, findings)
}

// T6: the rule list of the application includes L0-17, so both lint paths (design and lint_spec) run it.
func TestNewLintRulesIncludesTheCanBeBuiltRule(t *testing.T) {
	rules := app.NewLintRules(nil, substringSecretFinder{marker: "x"}, &canBeBuiltFakeChecker{})

	found := false
	for _, rule := range rules {
		if rule.ID() == "L0-17" {
			found = true
		}
	}
	if len(rules) != 18 || !found || rules[len(rules)-1].ID() != "L0-18" {
		t.Errorf("expected eighteen rules including L0-17 and ending with L0-18, got %d", len(rules))
	}
}
