package lintrules

import (
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// policyTestSpecPath is where loadPolicyTestSpec puts the test-data file inside the memory store.
const policyTestSpecPath = "spec.yaml"

// policyFakeSecretRule is the rule id substringSecretFinder gives every match.
const policyFakeSecretRule = "fake_rule"

// loadPolicyTestSpec reads one S05 test-data spec through the real spec repository. Any error fails the test.
func loadPolicyTestSpec(t *testing.T, fileName string) *models.WorkflowSpec {
	t.Helper()

	fileStore := testutil.NewMemoryStoreWithSpec(t, fileName, policyTestSpecPath)
	spec, err := designrepositories.NewSpecRepository(fileStore).FindSpec(policyTestSpecPath)
	if err != nil {
		t.Fatalf("could not load spec test data %q: %v", fileName, err)
	}
	return spec
}

// policyTestInput is the lint input of the x-posting project: the spec file, its intent and claims, the fixed
// time and an empty test index (as before build).
func policyTestInput(t *testing.T, fileName string) LintInput {
	t.Helper()

	return LintInput{
		Spec:      loadPolicyTestSpec(t, fileName),
		Intent:    testutil.NewXPostingIntent(),
		Claims:    testutil.NewXPostingClaims(),
		Now:       testutil.FixedTime,
		TestIndex: map[string][]string{},
	}
}

// substringSecretFinder is a fake LiteralSecretFinder: every occurrence of marker is one match of rule "fake_rule".
type substringSecretFinder struct{ marker string }

// FindLiteralSecrets returns one match per occurrence of the marker, in text order.
func (finder substringSecretFinder) FindLiteralSecrets(text string) []models.SecretMatch {
	var matches []models.SecretMatch
	if finder.marker == "" {
		return matches
	}
	searchFrom := 0
	for {
		offset := strings.Index(text[searchFrom:], finder.marker)
		if offset < 0 {
			return matches
		}
		start := searchFrom + offset
		end := start + len(finder.marker)
		matches = append(matches, models.SecretMatch{Rule: policyFakeSecretRule, Start: start, End: end})
		searchFrom = end
	}
}

// policyFinding builds one expected finding.
func policyFinding(ruleID string, severity string, nodeID string, path string, message string) models.LintFinding {
	return models.LintFinding{RuleID: ruleID, Severity: severity, NodeID: nodeID, Path: path, Message: message}
}

// policyAssertFindings fails the test when the findings are not exactly the expected ones, in the same order.
// A nil and an empty list count as the same.
func policyAssertFindings(t *testing.T, expected []models.LintFinding, actual []models.LintFinding) {
	t.Helper()

	if len(expected) == 0 && len(actual) == 0 {
		return
	}
	if !reflect.DeepEqual(expected, actual) {
		t.Errorf("expected findings:\n%+v\ngot:\n%+v", expected, actual)
	}
}

// policyCheckWithoutPanic runs the rule and turns a panic into a test failure instead of a crash.
func policyCheckWithoutPanic(t *testing.T, rule Rule, input LintInput) (findings []models.LintFinding) {
	t.Helper()

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Errorf("rule %s panicked: %v", rule.ID(), recovered)
		}
	}()
	return rule.Check(input)
}

// policyAllRules returns the six S23 rules, freshly built, with the given secret finder for L0-05.
func policyAllRules(finder LiteralSecretFinder) []Rule {
	return []Rule{
		NewExternalWriteRule(),
		NewAutonomyGateRule(),
		NewLiteralSecretsRule(finder),
		NewRateLimitClaimRule(),
		NewTraceabilityRule(),
		NewDataEgressRule(),
	}
}

// policyInlineSpec builds a spec with a manual trigger, the given nodes and edges, and nothing else.
func policyInlineSpec(nodes []models.SpecNode, edges [][2]string) *models.WorkflowSpec {
	return &models.WorkflowSpec{
		Version: models.CurrentWorkflowSpecVersion,
		ID:      "policy-test",
		Trigger: models.SpecTrigger{Type: models.SpecTriggerManual},
		Nodes:   nodes,
		Edges:   edges,
	}
}

// policyProtectedWrite returns an external write node that has a stable key, a replay value and a retry block.
func policyProtectedWrite(nodeID string) models.SpecNode {
	return models.SpecNode{
		ID:             nodeID,
		Kind:           models.NodeKindAction,
		Uses:           "mcp:x/create_post",
		Effects:        models.NodeEffectExternalWrite,
		IdempotencyKey: "sha256(next_post.out.row_id)",
		Replay:         models.NodeReplayUnsafe,
		Retry:          &models.RetryPolicy{On: []string{"429"}, Max: 3, Backoff: models.RetryBackoffExponential},
		DataEgress:     []string{"api.x.com"},
	}
}
