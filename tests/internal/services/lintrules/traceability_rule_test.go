package lintrules_test

import (
	"testing"

	lintrules "harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// traceabilityTestCase is one lint input and the exact L0-07 findings it must give.
type traceabilityTestCase struct {
	name     string
	input    types.LintInput
	expected []designmodels.LintFinding
}

// traceabilityError builds one expected L0-07 error.
func traceabilityError(nodeID string, path string, message string) designmodels.LintFinding {
	return policyFinding(lintrules.TraceabilityRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// traceabilityRunCases checks every case with a freshly built L0-07 rule.
func traceabilityRunCases(t *testing.T, testCases []traceabilityTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := lintrules.NewTraceabilityRule()

			findings := policyCheckWithoutPanic(t, rule, testCase.input)

			policyAssertFindings(t, testCase.expected, findings)
		})
	}
}

// traceabilityValidInput is the lint input of the valid x-posting spec.
func traceabilityValidInput(t *testing.T) types.LintInput {
	t.Helper()

	return policyTestInput(t, "x_posting_valid.yaml")
}

// traceabilityInputWithIndex is the valid x-posting input with this test index.
func traceabilityInputWithIndex(t *testing.T, testIndex map[string][]string) types.LintInput {
	t.Helper()

	input := traceabilityValidInput(t)
	input.TestIndex = testIndex
	return input
}

// T14 (R14, E05, E31; finder EC10): without an intent or without criteria the rule reports one error and nothing else.
func TestTraceabilityRuleFailsClosedWithoutCriteria(t *testing.T) {
	rule := lintrules.NewTraceabilityRule()
	inputWithoutIntent := traceabilityValidInput(t)
	inputWithoutIntent.Intent = nil
	inputWithNilCriteria := policyTestInput(t, "lint_l0_07_criterion_uncovered.yaml")
	inputWithNilCriteria.Intent.SuccessCriteria = nil
	inputWithEmptyCriteria := traceabilityValidInput(t)
	inputWithEmptyCriteria.Intent.SuccessCriteria = []intakemodels.SuccessCriterion{}
	noCriteria := traceabilityError("", "intent.success_criteria", "the intent has no success criteria")

	if rule.ID() != "L0-07" || lintrules.TraceabilityRuleID != "L0-07" {
		t.Errorf("expected rule id L0-07, got %q (constant %q)", rule.ID(), lintrules.TraceabilityRuleID)
	}
	if rule.Title() != "success-criteria-traceable" {
		t.Errorf("expected title success-criteria-traceable, got %q", rule.Title())
	}
	traceabilityRunCases(t, []traceabilityTestCase{
		{
			name:  "intent missing",
			input: inputWithoutIntent,
			expected: []designmodels.LintFinding{
				traceabilityError("", "intent", "cannot check traceability: intent.yaml is missing, so the success criteria are unknown"),
			},
		},
		{name: "nil criteria", input: inputWithNilCriteria, expected: []designmodels.LintFinding{noCriteria}},
		{name: "empty criteria", input: inputWithEmptyCriteria, expected: []designmodels.LintFinding{noCriteria}},
	})
}

// T15 (R15, R16, E32, E33): unknown covers come first, then at most one finding per criterion.
func TestTraceabilityRuleReportsUnknownAndUncoveredCriteria(t *testing.T) {
	inputWithUnknownCover := traceabilityValidInput(t)
	inputWithUnknownCover.Spec.Nodes[0].Covers = []string{"SC1", "SC9"}
	inputWithoutDraftVerify := traceabilityValidInput(t)
	inputWithoutDraftVerify.Spec.Nodes[1].Verify = designmodels.NodeVerify{}
	inputWithBoth := policyTestInput(t, "lint_l0_07_criterion_uncovered.yaml")
	inputWithBoth.Spec.Nodes[5].Covers = []string{"SC9"}
	uncoveredSC3 := traceabilityError("", "intent.success_criteria[2]", "success criterion SC3 is not covered by any node")

	traceabilityRunCases(t, []traceabilityTestCase{
		{name: "valid spec", input: traceabilityValidInput(t), expected: nil},
		{
			name:     "seeded spec where nothing covers SC3",
			input:    policyTestInput(t, "lint_l0_07_criterion_uncovered.yaml"),
			expected: []designmodels.LintFinding{uncoveredSC3},
		},
		{
			name:  "cover of an unknown criterion",
			input: inputWithUnknownCover,
			expected: []designmodels.LintFinding{
				traceabilityError("next_post", "nodes[0].covers[1]", "next_post covers SC9, which is not a success criterion of the intent"),
			},
		},
		{
			name:  "SC3 covered only by a node without verify",
			input: inputWithoutDraftVerify,
			expected: []designmodels.LintFinding{
				traceabilityError("", "intent.success_criteria[2]", "success criterion SC3 is covered by draft, but none of them has a verify block"),
			},
		},
		{
			name:  "unknown covers come before criterion findings",
			input: inputWithBoth,
			expected: []designmodels.LintFinding{
				traceabilityError("record", "nodes[5].covers[0]", "record covers SC9, which is not a success criterion of the intent"),
				uncoveredSC3,
			},
		},
	})
}

// T16 (R17, E34; finder EC38): once the test index is filled every criterion needs a test id.
func TestTraceabilityRuleChecksTestsOnlyWhenTheIndexExists(t *testing.T) {
	noTestForSC3 := traceabilityError("", "intent.success_criteria[2]", "success criterion SC3 has no test in the test index")

	traceabilityRunCases(t, []traceabilityTestCase{
		{name: "empty index means before build", input: traceabilityInputWithIndex(t, map[string][]string{}), expected: nil},
		{name: "nil index means before build", input: traceabilityInputWithIndex(t, nil), expected: nil},
		{
			name:     "SC3 missing from the index",
			input:    traceabilityInputWithIndex(t, map[string][]string{"SC1": {"t1"}, "SC2": {"t2"}}),
			expected: []designmodels.LintFinding{noTestForSC3},
		},
		{
			name:     "SC3 has an empty list and an unknown key is ignored",
			input:    traceabilityInputWithIndex(t, map[string][]string{"SC1": {"t1"}, "SC2": {"t2"}, "SC3": {}, "SC9": {"t9"}}),
			expected: []designmodels.LintFinding{noTestForSC3},
		},
		{
			name:     "every criterion has a test",
			input:    traceabilityInputWithIndex(t, map[string][]string{"SC1": {"t1"}, "SC2": {"t2"}, "SC3": {"t3"}}),
			expected: nil,
		},
	})
}

// T35 (R15, R16; finder EC36): duplicate criterion ids are each checked, a blank criterion id is never covered,
// and a blank covers entry is an unknown id.
func TestTraceabilityRuleHandlesDuplicateAndBlankCriterionIDs(t *testing.T) {
	inputWithDuplicateCriterion := traceabilityValidInput(t)
	inputWithDuplicateCriterion.Intent.SuccessCriteria = append(inputWithDuplicateCriterion.Intent.SuccessCriteria,
		intakemodels.SuccessCriterion{ID: "SC2", Text: "a second SC2", Check: intakemodels.CriterionCheckDeterministic})
	inputWithBlankCriterion := traceabilityValidInput(t)
	inputWithBlankCriterion.Intent.SuccessCriteria = append(inputWithBlankCriterion.Intent.SuccessCriteria,
		intakemodels.SuccessCriterion{ID: "", Text: "no id", Check: intakemodels.CriterionCheckDeterministic})
	inputWithBlankCover := traceabilityValidInput(t)
	inputWithBlankCover.Spec.Nodes[0].Covers = []string{"SC1", ""}

	traceabilityRunCases(t, []traceabilityTestCase{
		{name: "duplicate covered criterion", input: inputWithDuplicateCriterion, expected: nil},
		{
			name:  "blank criterion id",
			input: inputWithBlankCriterion,
			expected: []designmodels.LintFinding{
				traceabilityError("", "intent.success_criteria[3]", `success criterion "" is not covered by any node`),
			},
		},
		{
			name:  "blank covers entry",
			input: inputWithBlankCover,
			expected: []designmodels.LintFinding{
				traceabilityError("next_post", "nodes[0].covers[1]", `next_post covers "", which is not a success criterion of the intent`),
			},
		},
	})
}

// T36 (R16, D12; finder EC37): any covering node with a verify block is enough; each covering node is named once;
// thresholds and k alone are not a verify block.
func TestTraceabilityRuleAcceptsACriterionWhenAnyCoveringNodeHasVerify(t *testing.T) {
	inputWithMixedVerify := traceabilityValidInput(t)
	inputWithMixedVerify.Spec.Nodes[2].Covers = []string{"SC2", "SC3"}
	inputWithMixedVerify.Spec.Nodes[2].Verify = designmodels.NodeVerify{}
	inputWithRepeatedCover := traceabilityValidInput(t)
	inputWithRepeatedCover.Spec.Nodes[1].Covers = []string{"SC3", "SC3"}
	inputWithRepeatedCover.Spec.Nodes[1].Verify = designmodels.NodeVerify{}
	inputWithTwoUnverifiedNodes := traceabilityValidInput(t)
	inputWithTwoUnverifiedNodes.Spec.Nodes[1].Verify = designmodels.NodeVerify{}
	inputWithTwoUnverifiedNodes.Spec.Nodes[2].Covers = []string{"SC2", "SC3"}
	inputWithTwoUnverifiedNodes.Spec.Nodes[2].Verify = designmodels.NodeVerify{}
	inputWithThresholdsOnly := traceabilityValidInput(t)
	inputWithThresholdsOnly.Spec.Nodes[1].Verify = designmodels.NodeVerify{Thresholds: map[string]float64{"rubric_pass": 0.9}, K: 5}

	traceabilityRunCases(t, []traceabilityTestCase{
		{name: "one covering node with verify and one without", input: inputWithMixedVerify, expected: nil},
		{
			name:  "same criterion listed twice by one node",
			input: inputWithRepeatedCover,
			expected: []designmodels.LintFinding{
				traceabilityError("", "intent.success_criteria[2]", "success criterion SC3 is covered by draft, but none of them has a verify block"),
			},
		},
		{
			name:  "two covering nodes without verify",
			input: inputWithTwoUnverifiedNodes,
			expected: []designmodels.LintFinding{
				traceabilityError("", "intent.success_criteria[2]", "success criterion SC3 is covered by draft, guard, but none of them has a verify block"),
			},
		},
		{
			name:  "thresholds and k alone",
			input: inputWithThresholdsOnly,
			expected: []designmodels.LintFinding{
				traceabilityError("", "intent.success_criteria[2]", "success criterion SC3 is covered by draft, but none of them has a verify block"),
			},
		},
	})
}
