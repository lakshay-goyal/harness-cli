package lintrules_test

import (
	"testing"

	"harness_cli/internal/models"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
)

// dagTestCase is one spec and the exact L0-01 findings it must give.
type dagTestCase struct {
	name     string
	spec     *models.WorkflowSpec
	expected []models.LintFinding
}

// dagTestSpec builds a spec with a manual trigger and the given nodes and edges.
func dagTestSpec(nodes []models.SpecNode, edges [][2]string) *models.WorkflowSpec {
	return &models.WorkflowSpec{
		Version: models.CurrentWorkflowSpecVersion,
		ID:      "dag-test",
		Trigger: models.SpecTrigger{Type: models.SpecTriggerManual},
		Nodes:   nodes,
		Edges:   edges,
	}
}

// dagNode builds one node with only an id and a kind, which is all L0-01 reads.
func dagNode(identifier string, kind string) models.SpecNode {
	return models.SpecNode{ID: identifier, Kind: kind}
}

// dagError builds one expected L0-01 error finding.
func dagError(nodeIdentifier string, path string, message string) models.LintFinding {
	return models.LintFinding{
		RuleID:   lintrules.DAGRuleID,
		Severity: models.LintSeverityError,
		NodeID:   nodeIdentifier,
		Path:     path,
		Message:  message,
	}
}

// dagRunCases checks every case with a freshly built L0-01 rule.
func dagRunCases(t *testing.T, testCases []dagTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := lintrules.NewDAGRule()

			findings := lintCheckWithoutPanic(t, rule, lintrules.LintInput{Spec: testCase.spec})

			lintAssertFindings(t, testCase.expected, findings)
		})
	}
}

// T02 (R10, R12, R13, E07): a valid linear spec and a loop through a map node give no findings.
func TestDAGRuleAcceptsAValidLinearSpecAndAMapLoop(t *testing.T) {
	rule := lintrules.NewDAGRule()

	linearFindings := rule.Check(lintrules.LintInput{Spec: testutil.LintLinearSpec()})
	mapLoopFindings := rule.Check(lintrules.LintInput{Spec: testutil.LintMapLoopSpec()})

	if rule.ID() != "L0-01" || lintrules.DAGRuleID != "L0-01" {
		t.Errorf("expected rule id L0-01, got %q (constant %q)", rule.ID(), lintrules.DAGRuleID)
	}
	if rule.Title() != "dag-acyclic-and-reachable" {
		t.Errorf("expected title dag-acyclic-and-reachable, got %q", rule.Title())
	}
	if len(linearFindings) != 0 {
		t.Errorf("expected no findings for the linear spec, got %+v", linearFindings)
	}
	if len(mapLoopFindings) != 0 {
		t.Errorf("expected no findings for a loop through a map node, got %+v", mapLoopFindings)
	}
}

// T03 (R10, E01, E09, E10): structural problems give one error each, with its path and exact message.
func TestDAGRuleReportsStructuralGraphProblems(t *testing.T) {
	action := models.NodeKindAction
	dagRunCases(t, []dagTestCase{
		{
			name:     "no nodes",
			spec:     dagTestSpec(nil, nil),
			expected: []models.LintFinding{dagError("", "nodes", "the spec has no nodes")},
		},
		{
			name: "blank id",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("draft", action), dagNode("", action)},
				[][2]string{{"read_rows", "draft"}}),
			expected: []models.LintFinding{dagError("", "nodes[2]", "node at nodes[2] has no id")},
		},
		{
			name: "duplicate id",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("draft", action), dagNode("publish", action), dagNode("draft", action)},
				[][2]string{{"read_rows", "draft"}, {"draft", "publish"}}),
			expected: []models.LintFinding{dagError("draft", "nodes[3]", "node id draft is used twice (first at nodes[1])")},
		},
		{
			name: "edges with an unknown or blank end are reported and then ignored",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("draft", action)},
				[][2]string{{"read_rows", "draft"}, {"", "draft"}, {"draft", "ghost"}}),
			expected: []models.LintFinding{
				dagError("", "edges[1]", "edge 1 has a blank end"),
				dagError("", "edges[2]", "edge 2 points to unknown node ghost"),
			},
		},
		{
			name: "several problems in one spec",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("draft", action), dagNode("", action), dagNode("draft", action)},
				[][2]string{{"read_rows", "draft"}, {"draft", "ghost"}}),
			expected: []models.LintFinding{
				dagError("", "nodes[2]", "node at nodes[2] has no id"),
				dagError("draft", "nodes[3]", "node id draft is used twice (first at nodes[1])"),
				dagError("", "edges[1]", "edge 1 points to unknown node ghost"),
			},
		},
		{
			name: "unknown node name with a control byte is quoted",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("draft", action)},
				[][2]string{{"read_rows", "draft"}, {"draft", "gh\x1bost"}}),
			expected: []models.LintFinding{dagError("", "edges[1]", `edge 1 points to unknown node "gh\x1bost"`)},
		},
	})
}

// T04 (R11, E03): the top-level trigger is required; trigger nodes are optional, at most one, and never fed.
func TestDAGRuleChecksTheTriggerBlockAndTriggerNodes(t *testing.T) {
	action := models.NodeKindAction
	trigger := models.NodeKindTrigger
	specWithoutTrigger := testutil.LintLinearSpec()
	specWithoutTrigger.Trigger = models.SpecTrigger{}
	specWithTwoTriggerNodes := dagTestSpec(
		[]models.SpecNode{dagNode("t1", trigger), dagNode("t2", trigger), dagNode("work", action)},
		[][2]string{{"t1", "work"}, {"t2", "work"}})
	specWithTwoTriggerNodes.Trigger = models.SpecTrigger{}

	dagRunCases(t, []dagTestCase{
		{
			name:     "no top-level trigger",
			spec:     specWithoutTrigger,
			expected: []models.LintFinding{dagError("", "trigger", "the spec has no trigger")},
		},
		{
			name: "two trigger nodes and no top-level trigger",
			spec: specWithTwoTriggerNodes,
			expected: []models.LintFinding{
				dagError("", "trigger", "the spec has no trigger"),
				dagError("t2", "nodes[1]", "only one trigger node is allowed; t2 is another (first is t1)"),
			},
		},
		{
			name: "trigger node with an incoming edge",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("start", trigger), dagNode("work", action)},
				[][2]string{{"read_rows", "start"}, {"start", "work"}}),
			expected: []models.LintFinding{dagError("start", "nodes[1]", "trigger node start has an incoming edge")},
		},
		{
			name: "one trigger node is optional and allowed",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("start", trigger), dagNode("work", action)},
				[][2]string{{"start", "work"}}),
			expected: nil,
		},
	})
}

// T05 (R12, E04, E09 of the edge-case list): dead and unreachable nodes are errors; several entry nodes are fine.
func TestDAGRuleReportsDeadAndUnreachableNodes(t *testing.T) {
	action := models.NodeKindAction
	specWithIsolatedNode := testutil.LintLinearSpec()
	specWithIsolatedNode.Nodes = append(specWithIsolatedNode.Nodes, dagNode("archive", action))

	dagRunCases(t, []dagTestCase{
		{
			name:     "isolated node",
			spec:     specWithIsolatedNode,
			expected: []models.LintFinding{dagError("archive", "nodes[3]", "archive has no edges, so it is not connected to the workflow")},
		},
		{
			name: "island cycle is unreachable",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("draft", action), dagNode("loop_a", action), dagNode("loop_b", action)},
				[][2]string{{"read_rows", "draft"}, {"loop_a", "loop_b"}, {"loop_b", "loop_a"}}),
			expected: []models.LintFinding{
				dagError("loop_a", "nodes[2]", "loop_a is not reachable from the trigger: no entry node leads to it"),
				dagError("loop_b", "nodes[3]", "loop_b is not reachable from the trigger: no entry node leads to it"),
				dagError("loop_a", "edges", "nodes loop_a, loop_b form a cycle that does not pass through a map node"),
			},
		},
		{
			name: "no entry node skips the reachability check",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("a", action), dagNode("b", action)},
				[][2]string{{"a", "b"}, {"b", "a"}}),
			expected: []models.LintFinding{
				dagError("", "edges", "no node can start the workflow: every node has an incoming edge"),
				dagError("a", "edges", "nodes a, b form a cycle that does not pass through a map node"),
			},
		},
		{
			name: "two entry nodes feed one node",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_a", action), dagNode("read_b", action), dagNode("merge", action)},
				[][2]string{{"read_a", "merge"}, {"read_b", "merge"}}),
			expected: nil,
		},
		{
			name: "two entry nodes behind a trigger node",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("start", models.NodeKindTrigger), dagNode("read_a", action), dagNode("read_b", action), dagNode("merge", action)},
				[][2]string{{"start", "read_a"}, {"start", "read_b"}, {"read_a", "merge"}, {"read_b", "merge"}}),
			expected: nil,
		},
		{
			name:     "single-node spec passes",
			spec:     dagTestSpec([]models.SpecNode{dagNode("only", action)}, nil),
			expected: nil,
		},
	})
}

// T06 (R13, E05, E06, E08): only nodes on a cycle that skips every map node are blamed, in byte order.
func TestDAGRuleReportsCyclesThatSkipMapNodes(t *testing.T) {
	action := models.NodeKindAction
	mapKind := models.NodeKindMap

	dagRunCases(t, []dagTestCase{
		{
			name: "self-loop on a non-map node",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("a", action)},
				[][2]string{{"read_rows", "a"}, {"a", "a"}}),
			expected: []models.LintFinding{dagError("a", "edges", "nodes a form a cycle that does not pass through a map node")},
		},
		{
			name: "downstream node is not blamed",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("b", action), dagNode("a", action), dagNode("c", action)},
				[][2]string{{"read_rows", "a"}, {"a", "b"}, {"b", "a"}, {"b", "c"}}),
			expected: []models.LintFinding{dagError("a", "edges", "nodes a, b form a cycle that does not pass through a map node")},
		},
		{
			name: "inner cycle that skips the map node",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("each_row", mapKind), dagNode("draft", action), dagNode("check", action)},
				[][2]string{{"read_rows", "each_row"}, {"each_row", "draft"}, {"draft", "check"}, {"check", "draft"}, {"check", "each_row"}}),
			expected: []models.LintFinding{dagError("check", "edges", "nodes check, draft form a cycle that does not pass through a map node")},
		},
		{
			name: "self-loop on a map node is allowed",
			spec: dagTestSpec(
				[]models.SpecNode{dagNode("read_rows", action), dagNode("each_row", mapKind)},
				[][2]string{{"read_rows", "each_row"}, {"each_row", "each_row"}}),
			expected: nil,
		},
	})
}
