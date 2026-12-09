package lintrules

import (
	"testing"

	"harness_cli/internal/models"
	"harness_cli/internal/testutil"
)

// autonomyGateTestCase is one lint input and the exact L0-04 findings it must give.
type autonomyGateTestCase struct {
	name     string
	input    LintInput
	expected []models.LintFinding
}

// autonomyGateError builds one expected L0-04 error.
func autonomyGateError(nodeID string, path string, message string) models.LintFinding {
	return policyFinding(AutonomyGateRuleID, models.LintSeverityError, nodeID, path, message)
}

// autonomyGateUngated is the L1/L2 error for an external write that can skip every human node.
func autonomyGateUngated(nodeID string, path string, autonomy string) models.LintFinding {
	message := DisplayName(nodeID) + " makes an external write that can run without passing a human node (autonomy " + autonomy + " needs one)"
	return autonomyGateError(nodeID, path, message)
}

// autonomyGateRunCases checks every case with a freshly built L0-04 rule.
func autonomyGateRunCases(t *testing.T, testCases []autonomyGateTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := NewAutonomyGateRule()

			findings := policyCheckWithoutPanic(t, rule, testCase.input)

			policyAssertFindings(t, testCase.expected, findings)
		})
	}
}

// autonomyGateInput is the lint input of a test-data spec with the x-posting intent at this autonomy level.
func autonomyGateInput(t *testing.T, fileName string, autonomy models.AutonomyLevel) LintInput {
	t.Helper()

	input := policyTestInput(t, fileName)
	input.Intent.Autonomy = autonomy
	return input
}

// autonomyGateInlineInput is the lint input of an inline spec with the x-posting intent at this autonomy level.
func autonomyGateInlineInput(nodes []models.SpecNode, edges [][2]string, autonomy models.AutonomyLevel) LintInput {
	intent := testutil.NewXPostingIntent()
	intent.Autonomy = autonomy
	return LintInput{Spec: policyInlineSpec(nodes, edges), Intent: intent, Now: testutil.FixedTime}
}

// autonomyGateNode builds a node with an id, a kind and an effect, which is all L0-04 reads.
func autonomyGateNode(nodeID string, kind string, effects string) models.SpecNode {
	return models.SpecNode{ID: nodeID, Kind: kind, Effects: effects}
}

// T04 (R04, E05, E06; finder EC10, EC11): without a known autonomy level the rule reports one error and nothing else.
func TestAutonomyGateRuleFailsClosedWithoutAKnownAutonomyLevel(t *testing.T) {
	inputWithoutIntent := policyTestInput(t, "lint_l0_04_missing_human_gate.yaml")
	inputWithoutIntent.Intent = nil

	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name:  "intent missing",
			input: inputWithoutIntent,
			expected: []models.LintFinding{
				autonomyGateError("", "intent", "cannot check human gates: intent.yaml is missing, so the autonomy level is unknown"),
			},
		},
		{
			name:  "autonomy L4",
			input: autonomyGateInput(t, "lint_l0_04_missing_human_gate.yaml", "L4"),
			expected: []models.LintFinding{
				autonomyGateError("", "intent.autonomy", "cannot check human gates: autonomy L4 is not L0, L1, L2 or L3"),
			},
		},
		{
			name:  "empty autonomy is shown quoted",
			input: autonomyGateInput(t, "lint_l0_04_missing_human_gate.yaml", ""),
			expected: []models.LintFinding{
				autonomyGateError("", "intent.autonomy", `cannot check human gates: autonomy "" is not L0, L1, L2 or L3`),
			},
		},
		{
			name:  "lower-case l1 is not a level",
			input: autonomyGateInput(t, "lint_l0_04_missing_human_gate.yaml", "l1"),
			expected: []models.LintFinding{
				autonomyGateError("", "intent.autonomy", "cannot check human gates: autonomy l1 is not L0, L1, L2 or L3"),
			},
		},
	})
}

// T05 (R05, E07; finder EC18): at L0 every external write is an error, and a spec without one passes.
func TestAutonomyGateRuleRefusesExternalWritesAtDraftOnly(t *testing.T) {
	rule := NewAutonomyGateRule()

	if rule.ID() != "L0-04" || AutonomyGateRuleID != "L0-04" {
		t.Errorf("expected rule id L0-04, got %q (constant %q)", rule.ID(), AutonomyGateRuleID)
	}
	if rule.Title() != "autonomy-human-gate" {
		t.Errorf("expected title autonomy-human-gate, got %q", rule.Title())
	}
	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name:  "x-posting spec at L0",
			input: autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyDraftOnly),
			expected: []models.LintFinding{
				autonomyGateError("publish", "nodes[4]", "autonomy L0 is draft-only, but publish makes an external write"),
			},
		},
		{
			name: "two external writes at L0",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
				autonomyGateNode("record", models.NodeKindAction, models.NodeEffectWrite),
				autonomyGateNode("notify", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"publish", "record"}, {"record", "notify"}}, models.AutonomyDraftOnly),
			expected: []models.LintFinding{
				autonomyGateError("publish", "nodes[0]", "autonomy L0 is draft-only, but publish makes an external write"),
				autonomyGateError("notify", "nodes[2]", "autonomy L0 is draft-only, but notify makes an external write"),
			},
		},
		{
			name:     "spec without an external write at L0",
			input:    LintInput{Spec: testutil.LintLinearSpec(), Intent: &models.IntentContract{Autonomy: models.AutonomyDraftOnly}},
			expected: nil,
		},
	})
}

// T06 (R06, E08, E09, E10, E13; finder EC06, EC13): at L1 and L2 every path to an external write needs a human node.
func TestAutonomyGateRuleNeedsAHumanNodeOnEveryPathToAnExternalWrite(t *testing.T) {
	inputWithBypassL1 := autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyApproveEach)
	inputWithBypassL1.Spec.Edges = append(inputWithBypassL1.Spec.Edges, [2]string{"guard", "publish"})
	inputWithBypassL2 := autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyApproveFirstRuns)
	inputWithBypassL2.Spec.Edges = append(inputWithBypassL2.Spec.Edges, [2]string{"guard", "publish"})
	inputWithUnknownEdges := autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyApproveEach)
	inputWithUnknownEdges.Spec.Edges = append(inputWithUnknownEdges.Spec.Edges, [2]string{"publish", "ghost"}, [2]string{"ghost", "publish"})

	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name:     "seeded spec without the approve node",
			input:    autonomyGateInput(t, "lint_l0_04_missing_human_gate.yaml", models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[3]", "L1")},
		},
		{
			name:     "valid spec at L1",
			input:    autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyApproveEach),
			expected: nil,
		},
		{
			name:     "valid spec at L2",
			input:    autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyApproveFirstRuns),
			expected: nil,
		},
		{
			name:     "second edge skips the gate at L1",
			input:    inputWithBypassL1,
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[4]", "L1")},
		},
		{
			name:     "second edge skips the gate at L2",
			input:    inputWithBypassL2,
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[4]", "L2")},
		},
		{
			name: "cycle without a start node fails closed but never reports the human node",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("read_rows", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
				autonomyGateNode("approve", models.NodeKindHuman, models.NodeEffectExternalWrite),
			}, [][2]string{{"read_rows", "publish"}, {"publish", "approve"}, {"approve", "read_rows"}}, models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[1]", "L1")},
		},
		{
			name:     "edges to an unknown node are ignored",
			input:    inputWithUnknownEdges,
			expected: nil,
		},
	})
}

// T07 (R07, E11, E12; finder EC17): L3 needs no gate but refuses every financial irreversible action.
func TestAutonomyGateRuleRefusesL3WithAFinancialIrreversibleAction(t *testing.T) {
	inputWithOneFinancialAction := autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyAutomatic)
	inputWithOneFinancialAction.Intent.IrreversibleActions = []models.IrreversibleAction{
		{Action: "publish a post on X", Financial: false},
		{Action: "pay the invoice", Financial: true},
	}
	inputWithSeveralFinancialActions := autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyAutomatic)
	inputWithSeveralFinancialActions.Intent.IrreversibleActions = []models.IrreversibleAction{
		{Action: "send_money", Financial: true},
		{Action: "publish a post on X", Financial: false},
		{Action: "", Financial: true},
	}

	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name:  "one financial and one non-financial action",
			input: inputWithOneFinancialAction,
			expected: []models.LintFinding{
				autonomyGateError("", "intent.irreversible_actions[1]", `autonomy L3 is not allowed with the irreversible financial action "pay the invoice"`),
			},
		},
		{
			name:  "several financial actions, one with a blank name",
			input: inputWithSeveralFinancialActions,
			expected: []models.LintFinding{
				autonomyGateError("", "intent.irreversible_actions[0]", "autonomy L3 is not allowed with the irreversible financial action send_money"),
				autonomyGateError("", "intent.irreversible_actions[2]", `autonomy L3 is not allowed with the irreversible financial action ""`),
			},
		},
		{
			name:     "external write without a gate at L3",
			input:    autonomyGateInput(t, "lint_l0_04_missing_human_gate.yaml", models.AutonomyAutomatic),
			expected: nil,
		},
	})
}

// T24 (R06; finder EC07): a duplicated id is reported once, at the first index of that id.
func TestAutonomyGateRuleReportsADuplicatedIDOnceAtItsFirstIndex(t *testing.T) {
	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name: "later copy is the external write",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("read_rows", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"read_rows", "publish"}}, models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[1]", "L1")},
		},
		{
			name: "both copies are external writes",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("read_rows", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"read_rows", "publish"}}, models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[1]", "L1")},
		},
		{
			name: "first copy is a human node, later copy is the external write",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("publish", models.NodeKindHuman, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, nil, models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[0]", "L1")},
		},
		{
			name: "first copy is a human node behind a human gate, later copy is the external write",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("approve", models.NodeKindHuman, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindHuman, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"approve", "publish"}}, models.AutonomyApproveFirstRuns),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[1]", "L2")},
		},
	})
}

// T25 (R05, R06; finder EC08): an external write with a blank id has no edges, so nothing gates it; it is
// reported at its own index.
func TestAutonomyGateRuleReportsAnExternalWriteWithABlankID(t *testing.T) {
	nodes := []models.SpecNode{
		autonomyGateNode("read_rows", models.NodeKindAction, models.NodeEffectRead),
		autonomyGateNode("", models.NodeKindAction, models.NodeEffectExternalWrite),
	}

	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name:     "blank id at L1",
			input:    autonomyGateInlineInput(nodes, nil, models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("", "nodes[1]", "L1")},
		},
		{
			name:  "blank id at L0",
			input: autonomyGateInlineInput(nodes, nil, models.AutonomyDraftOnly),
			expected: []models.LintFinding{
				autonomyGateError("", "nodes[1]", `autonomy L0 is draft-only, but "" makes an external write`),
			},
		},
	})
}

// T27 (R06; finder EC12): a human start node gates everything after it.
func TestAutonomyGateRuleStopsAtAHumanStartNode(t *testing.T) {
	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name: "human node is the only start",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("approve", models.NodeKindHuman, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"approve", "publish"}}, models.AutonomyApproveEach),
			expected: nil,
		},
		{
			name: "every path passes a human node",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("read_rows", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("approve_a", models.NodeKindHuman, models.NodeEffectNone),
				autonomyGateNode("approve_b", models.NodeKindHuman, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"read_rows", "approve_a"}, {"read_rows", "approve_b"}, {"approve_a", "publish"}, {"approve_b", "publish"}}, models.AutonomyApproveFirstRuns),
			expected: nil,
		},
	})
}

// T28 (R06; finder EC14, EC15, EC16): cycles end, an external write is reported once, and duplicate edges change nothing.
func TestAutonomyGateRuleWalksCyclesAndReportsEachWriteOnce(t *testing.T) {
	inputWithDuplicateEdges := autonomyGateInput(t, "x_posting_valid.yaml", models.AutonomyApproveEach)
	inputWithDuplicateEdges.Spec.Edges = append(inputWithDuplicateEdges.Spec.Edges, [2]string{"guard", "approve"}, [2]string{"approve", "publish"})

	autonomyGateRunCases(t, []autonomyGateTestCase{
		{
			name: "cycle reachable from the start holds the external write",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("read_rows", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("loop_a", models.NodeKindMap, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"read_rows", "loop_a"}, {"loop_a", "publish"}, {"publish", "loop_a"}}, models.AutonomyApproveFirstRuns),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[2]", "L2")},
		},
		{
			name: "two start nodes, one gated and one not",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("first_start", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("second_start", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("approve", models.NodeKindHuman, models.NodeEffectNone),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"first_start", "approve"}, {"approve", "publish"}, {"second_start", "publish"}}, models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[3]", "L1")},
		},
		{
			name: "two ungated paths to the same write",
			input: autonomyGateInlineInput([]models.SpecNode{
				autonomyGateNode("first_start", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("second_start", models.NodeKindAction, models.NodeEffectRead),
				autonomyGateNode("publish", models.NodeKindAction, models.NodeEffectExternalWrite),
			}, [][2]string{{"first_start", "publish"}, {"second_start", "publish"}}, models.AutonomyApproveEach),
			expected: []models.LintFinding{autonomyGateUngated("publish", "nodes[2]", "L1")},
		},
		{
			name:     "duplicate edges",
			input:    inputWithDuplicateEdges,
			expected: nil,
		},
	})
}
