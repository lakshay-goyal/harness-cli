package lintrules_test

import (
	"testing"

	lintrules "harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// externalWriteTestCase is one inline node and the exact L0-03 findings it must give.
type externalWriteTestCase struct {
	name     string
	node     designmodels.SpecNode
	expected []designmodels.LintFinding
}

// externalWriteError builds one expected L0-03 error.
func externalWriteError(nodeID string, path string, message string) designmodels.LintFinding {
	return policyFinding(lintrules.ExternalWriteRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// externalWriteWarning builds one expected L0-03 warning.
func externalWriteWarning(nodeID string, path string, message string) designmodels.LintFinding {
	return policyFinding(lintrules.ExternalWriteRuleID, designmodels.LintSeverityWarning, nodeID, path, message)
}

// externalWriteKeyWarning is the warning for a key of publish (nodes[0]) that uses token.
func externalWriteKeyWarning(token string) designmodels.LintFinding {
	return externalWriteWarning("publish", "nodes[0].idempotency_key",
		"idempotency_key of publish uses "+token+", which changes between attempts; derive the key from the node's input")
}

// externalWriteRunCases checks each node alone in a spec with a freshly built L0-03 rule.
func externalWriteRunCases(t *testing.T, testCases []externalWriteTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := lintrules.NewExternalWriteRule()
			input := types.LintInput{Spec: policyInlineSpec([]designmodels.SpecNode{testCase.node}, nil), Now: testutil.FixedTime}

			findings := policyCheckWithoutPanic(t, rule, input)

			policyAssertFindings(t, testCase.expected, findings)
		})
	}
}

// externalWriteNodeWithKey returns publish, a protected external write, with this idempotency key.
func externalWriteNodeWithKey(idempotencyKey string) designmodels.SpecNode {
	node := policyProtectedWrite("publish")
	node.IdempotencyKey = idempotencyKey
	return node
}

// externalWriteNodeWithReplay returns publish, a protected external write, with this replay value.
func externalWriteNodeWithReplay(replay string) designmodels.SpecNode {
	node := policyProtectedWrite("publish")
	node.Replay = replay
	return node
}

// externalWriteNodeWithoutRetry returns publish, a protected external write, without its retry block.
func externalWriteNodeWithoutRetry() designmodels.SpecNode {
	node := policyProtectedWrite("publish")
	node.Retry = nil
	return node
}

// T01 (R20): the x-posting fixtures load and hold what the M0 test relies on.
func TestXPostingPolicyFixturesMatchTheSpec(t *testing.T) {
	input := policyTestInput(t, "x_posting_valid.yaml")

	intent := testutil.NewXPostingIntent()
	claims := testutil.NewXPostingClaims()

	if input.Spec == nil || len(input.Spec.Nodes) != 6 || input.Spec.Nodes[4].ID != "publish" {
		t.Fatalf("expected the x-posting spec with publish at nodes[4], got %+v", input.Spec)
	}
	if input.Now != testutil.FixedTime || input.TestIndex == nil || len(input.TestIndex) != 0 {
		t.Errorf("expected FixedTime and an empty test index, got %v and %v", input.Now, input.TestIndex)
	}
	if intent.Autonomy != intakemodels.AutonomyApproveEach {
		t.Errorf("expected autonomy L1, got %q", intent.Autonomy)
	}
	if len(intent.SuccessCriteria) != 3 || intent.SuccessCriteria[0].ID != "SC1" || intent.SuccessCriteria[1].ID != "SC2" || intent.SuccessCriteria[2].ID != "SC3" {
		t.Errorf("expected success criteria SC1, SC2, SC3, got %+v", intent.SuccessCriteria)
	}
	if len(intent.IrreversibleActions) != 1 || intent.IrreversibleActions[0].Financial {
		t.Errorf("expected one non-financial irreversible action, got %+v", intent.IrreversibleActions)
	}
	if len(claims) != 1 {
		t.Fatalf("expected one claim, got %+v", claims)
	}
	claim := claims[0]
	if claim.ID != "C7" || claim.Status != researchmodels.ClaimStatusVerified || claim.Facet != researchmodels.ClaimFacetPlatform || claim.Stale {
		t.Errorf("expected verified platform claim C7, got %+v", claim)
	}
	if len(claim.Sources) != 1 || claim.Sources[0].Published != "2026-06" || len(claim.AppliesTo) != 1 || claim.AppliesTo[0] != "publish" {
		t.Errorf("expected one source published 2026-06 and applies_to [publish], got %+v", claim)
	}
	if testutil.NewXPostingIntent() == intent {
		t.Error("expected a new intent struct on every call")
	}
}

// T02 (R01, R02, E01, E02, E04; finder EC01, EC05, EC06): each missing reliability field is one error.
func TestExternalWriteRuleReportsEachMissingReliabilityField(t *testing.T) {
	rule := lintrules.NewExternalWriteRule()

	seededFindings := rule.Check(policyTestInput(t, "lint_l0_03_external_write_unprotected.yaml"))
	validFindings := rule.Check(policyTestInput(t, "x_posting_valid.yaml"))

	if rule.ID() != "L0-03" || lintrules.ExternalWriteRuleID != "L0-03" {
		t.Errorf("expected rule id L0-03, got %q (constant %q)", rule.ID(), lintrules.ExternalWriteRuleID)
	}
	if rule.Title() != "external-write-reliability" {
		t.Errorf("expected title external-write-reliability, got %q", rule.Title())
	}
	policyAssertFindings(t, []designmodels.LintFinding{
		externalWriteError("publish", "nodes[4].idempotency_key", "external write publish has no idempotency_key, so a retry could repeat the effect"),
		externalWriteError("publish", "nodes[4].replay", "external write publish does not declare replay (safe or unsafe)"),
		externalWriteError("publish", "nodes[4].retry", "external write publish has no retry policy"),
	}, seededFindings)
	policyAssertFindings(t, nil, validFindings)

	externalWriteRunCases(t, []externalWriteTestCase{
		{
			name:     "protected external write",
			node:     policyProtectedWrite("publish"),
			expected: nil,
		},
		{
			name: "key of only spaces counts as missing and gives no warning",
			node: externalWriteNodeWithKey("   "),
			expected: []designmodels.LintFinding{
				externalWriteError("publish", "nodes[0].idempotency_key", "external write publish has no idempotency_key, so a retry could repeat the effect"),
			},
		},
		{
			name: "empty key",
			node: externalWriteNodeWithKey(""),
			expected: []designmodels.LintFinding{
				externalWriteError("publish", "nodes[0].idempotency_key", "external write publish has no idempotency_key, so a retry could repeat the effect"),
			},
		},
		{
			name: "unknown replay value",
			node: externalWriteNodeWithReplay("maybe"),
			expected: []designmodels.LintFinding{
				externalWriteError("publish", "nodes[0].replay", "external write publish has replay maybe; use safe or unsafe"),
			},
		},
		{
			name: "missing retry block",
			node: externalWriteNodeWithoutRetry(),
			expected: []designmodels.LintFinding{
				externalWriteError("publish", "nodes[0].retry", "external write publish has no retry policy"),
			},
		},
		{
			name: "plain write without any reliability field is not checked",
			node: designmodels.SpecNode{ID: "record", Kind: designmodels.NodeKindAction, Uses: "mcp:google-sheets/update_row", Effects: designmodels.NodeEffectWrite},
		},
		{
			name: "node without effects is not checked",
			node: designmodels.SpecNode{ID: "record", Kind: designmodels.NodeKindAction, Uses: "mcp:google-sheets/update_row"},
		},
		{
			name: "human node with an external write is checked too",
			node: designmodels.SpecNode{ID: "approve", Kind: designmodels.NodeKindHuman, Effects: designmodels.NodeEffectExternalWrite},
			expected: []designmodels.LintFinding{
				externalWriteError("approve", "nodes[0].idempotency_key", "external write approve has no idempotency_key, so a retry could repeat the effect"),
				externalWriteError("approve", "nodes[0].replay", "external write approve does not declare replay (safe or unsafe)"),
				externalWriteError("approve", "nodes[0].retry", "external write approve has no retry policy"),
			},
		},
	})
}

// T03 (R03, E03): a key that uses a value that changes per attempt gives one warning and no error.
func TestExternalWriteRuleWarnsWhenTheKeyChangesBetweenAttempts(t *testing.T) {
	externalWriteRunCases(t, []externalWriteTestCase{
		{name: "now call", node: externalWriteNodeWithKey("sha256(row_id + now())"), expected: []designmodels.LintFinding{externalWriteKeyWarning("now(")}},
		{name: "upper-case uuid", node: externalWriteNodeWithKey("UUID()"), expected: []designmodels.LintFinding{externalWriteKeyWarning("uuid")}},
		{name: "mixed-case now", node: externalWriteNodeWithKey("sha256(Now())"), expected: []designmodels.LintFinding{externalWriteKeyWarning("now(")}},
		{name: "random", node: externalWriteNodeWithKey("row_id + random_suffix"), expected: []designmodels.LintFinding{externalWriteKeyWarning("random")}},
		{name: "attempt", node: externalWriteNodeWithKey("row_id + attempt_number"), expected: []designmodels.LintFinding{externalWriteKeyWarning("attempt")}},
		{name: "stable key", node: externalWriteNodeWithKey("sha256(next_post.out.row_id)"), expected: nil},
	})
}

// T22 (R02; finder EC02): replay is compared exactly, so only lower-case safe and unsafe pass.
func TestExternalWriteRuleAcceptsOnlyLowerCaseReplayValues(t *testing.T) {
	externalWriteRunCases(t, []externalWriteTestCase{
		{name: "safe", node: externalWriteNodeWithReplay("safe"), expected: nil},
		{name: "unsafe", node: externalWriteNodeWithReplay("unsafe"), expected: nil},
		{
			name:     "blank replay",
			node:     externalWriteNodeWithReplay("  "),
			expected: []designmodels.LintFinding{externalWriteError("publish", "nodes[0].replay", "external write publish does not declare replay (safe or unsafe)")},
		},
		{
			name:     "capitalised Safe",
			node:     externalWriteNodeWithReplay("Safe"),
			expected: []designmodels.LintFinding{externalWriteError("publish", "nodes[0].replay", "external write publish has replay Safe; use safe or unsafe")},
		},
		{
			name:     "upper-case SAFE",
			node:     externalWriteNodeWithReplay("SAFE"),
			expected: []designmodels.LintFinding{externalWriteError("publish", "nodes[0].replay", "external write publish has replay SAFE; use safe or unsafe")},
		},
		{
			name:     "safe with a leading space is quoted",
			node:     externalWriteNodeWithReplay(" safe"),
			expected: []designmodels.LintFinding{externalWriteError("publish", "nodes[0].replay", `external write publish has replay " safe"; use safe or unsafe`)},
		},
	})
}

// T23 (R03; finder EC03, EC04, EC05): only the first token in list order is named, and tokens match inside words.
func TestExternalWriteRuleNamesOnlyTheFirstVolatileTokenAndMatchesInsideWords(t *testing.T) {
	externalWriteRunCases(t, []externalWriteTestCase{
		{name: "uuid before now in the text, now first in the list", node: externalWriteNodeWithKey("uuid() + now()"), expected: []designmodels.LintFinding{externalWriteKeyWarning("now(")}},
		{name: "attempt and random", node: externalWriteNodeWithKey("attempt_random"), expected: []designmodels.LintFinding{externalWriteKeyWarning("random")}},
		{name: "attempt inside a longer word", node: externalWriteNodeWithKey("sha256(attempted_rows)"), expected: []designmodels.LintFinding{externalWriteKeyWarning("attempt")}},
		{name: "now( inside a longer word", node: externalWriteNodeWithKey("renow(row_id)"), expected: []designmodels.LintFinding{externalWriteKeyWarning("now(")}},
		{name: "now without a bracket is fine", node: externalWriteNodeWithKey("snowflake_id"), expected: nil},
	})
}
