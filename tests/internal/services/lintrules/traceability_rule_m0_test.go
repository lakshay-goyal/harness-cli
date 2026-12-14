package lintrules_test

import (
	"sort"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// policyM0SpecPath is where the M0 test puts each test-data spec inside the memory store.
const policyM0SpecPath = "spec.yaml"

// policyM0Error is one expected error finding of the M0 table: rule, node and path.
type policyM0Error struct {
	ruleID string
	nodeID string
	path   string
}

// policyM0Rules returns every L0 rule built so far except L0-08: S12's two graph rules and S23's six policy
// rules, with the real S13 secret scanner.
func policyM0Rules() []types.Rule {
	return []types.Rule{
		lintrules.NewDAGRule(),
		lintrules.NewBindingsRule(),
		lintrules.NewExternalWriteRule(),
		lintrules.NewAutonomyGateRule(),
		lintrules.NewLiteralSecretsRule(shared.NewSecretScanner()),
		lintrules.NewRateLimitClaimRule(),
		lintrules.NewTraceabilityRule(),
		lintrules.NewDataEgressRule(),
	}
}

// policyM0Input loads one test-data spec through the real repository and adds the x-posting intent and claims.
func policyM0Input(t *testing.T, fileName string) types.LintInput {
	t.Helper()

	fileStore := testutil.NewMemoryStoreWithSpec(t, fileName, policyM0SpecPath)
	spec, err := designrepositories.NewSpecRepository(fileStore).FindSpec(policyM0SpecPath)
	if err != nil {
		t.Fatalf("could not load spec test data %q: %v", fileName, err)
	}
	return types.LintInput{
		Spec:      spec,
		Intent:    testutil.NewXPostingIntent(),
		Claims:    testutil.NewXPostingClaims(),
		Now:       testutil.FixedTime,
		TestIndex: map[string][]string{},
	}
}

// policyM0ErrorsOf runs every rule and keeps only the error findings, as sorted rule · node · path triples.
func policyM0ErrorsOf(t *testing.T, input types.LintInput) []policyM0Error {
	t.Helper()

	var foundErrors []policyM0Error
	for _, rule := range policyM0Rules() {
		for _, finding := range lintCheckWithoutPanic(t, rule, input) {
			if finding.Severity != designmodels.LintSeverityError {
				continue
			}
			foundErrors = append(foundErrors, policyM0Error{ruleID: finding.RuleID, nodeID: finding.NodeID, path: finding.Path})
		}
	}
	policyM0SortErrors(foundErrors)
	return foundErrors
}

// policyM0SortErrors sorts the triples by rule id, then path, then node id.
func policyM0SortErrors(foundErrors []policyM0Error) {
	sort.SliceStable(foundErrors, func(first, second int) bool {
		left, right := foundErrors[first], foundErrors[second]
		if left.ruleID != right.ruleID {
			return left.ruleID < right.ruleID
		}
		if left.path != right.path {
			return left.path < right.path
		}
		return left.nodeID < right.nodeID
	})
}

// T20 (R20): the hand-written x-posting spec passes and each seeded defect fails with exactly its own errors (PRD §17 M0).
func TestPolicyAndGraphRulesPassTheXPostingSpecAndCatchEachSeededDefect(t *testing.T) {
	testCases := []struct {
		fileName string
		expected []policyM0Error
	}{
		{fileName: "x_posting_valid.yaml", expected: nil},
		{fileName: "lint_l0_03_external_write_unprotected.yaml", expected: []policyM0Error{
			{ruleID: "L0-03", nodeID: "publish", path: "nodes[4].idempotency_key"},
			{ruleID: "L0-03", nodeID: "publish", path: "nodes[4].replay"},
			{ruleID: "L0-03", nodeID: "publish", path: "nodes[4].retry"},
		}},
		{fileName: "lint_l0_04_missing_human_gate.yaml", expected: []policyM0Error{
			{ruleID: "L0-04", nodeID: "publish", path: "nodes[3]"},
		}},
		{fileName: "lint_l0_05_literal_secret.yaml", expected: []policyM0Error{
			{ruleID: "L0-05", nodeID: "", path: "secrets[2]"},
		}},
		{fileName: "lint_l0_06_rate_limit_unknown_claim.yaml", expected: []policyM0Error{
			{ruleID: "L0-06", nodeID: "publish", path: "nodes[4].rate_limit"},
		}},
		{fileName: "lint_l0_07_criterion_uncovered.yaml", expected: []policyM0Error{
			{ruleID: "L0-07", nodeID: "", path: "intent.success_criteria[2]"},
		}},
		{fileName: "lint_l0_09_egress_undeclared.yaml", expected: []policyM0Error{
			{ruleID: "L0-09", nodeID: "publish", path: "nodes[4].data_egress"},
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.fileName, func(t *testing.T) {
			input := policyM0Input(t, testCase.fileName)

			foundErrors := policyM0ErrorsOf(t, input)

			if len(foundErrors) != len(testCase.expected) {
				t.Fatalf("expected errors %+v, got %+v", testCase.expected, foundErrors)
			}
			for index := range foundErrors {
				if foundErrors[index] != testCase.expected[index] {
					t.Errorf("expected errors %+v, got %+v", testCase.expected, foundErrors)
					return
				}
			}
		})
	}

	secretFindings := lintrules.NewLiteralSecretsRule(shared.NewSecretScanner()).Check(policyM0Input(t, "lint_l0_05_literal_secret.yaml"))
	for _, finding := range secretFindings {
		if strings.Contains(finding.Message, "sk-ant") {
			t.Errorf("an L0-05 message must never hold the key text: %+v", finding)
		}
	}
}
