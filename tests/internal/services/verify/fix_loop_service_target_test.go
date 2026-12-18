package verify_test

import (
	"reflect"
	"testing"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// fixTargetCase is one PickFixTarget scenario: the report's layers and the target or reason expected.
type fixTargetCase struct {
	name           string
	spec           *designmodels.WorkflowSpec // nil = the x-posting spec
	layers         map[string]verifymodels.LayerResult
	expectedOK     bool
	expectedTarget types.FixTarget
	expectedReason string
}

// fixTargetRun runs PickFixTarget on a fail report built from the case's layers and checks the answer.
func fixTargetRun(t *testing.T, testCase fixTargetCase) {
	t.Helper()

	spec := testCase.spec
	if spec == nil {
		spec = fixLoopXPostingSpec()
	}
	report := fixLoopReport(verifymodels.VerdictFail, testCase.layers)

	target, ok, reason := verify.PickFixTarget(report, spec, testutil.NewXPostingIntent())

	if ok != testCase.expectedOK {
		t.Fatalf("expected ok %v, got %v (target %+v, reason %q)", testCase.expectedOK, ok, target, reason)
	}
	if reason != testCase.expectedReason {
		t.Errorf("expected reason %q, got %q", testCase.expectedReason, reason)
	}
	if testCase.expectedOK && !reflect.DeepEqual(target, testCase.expectedTarget) {
		t.Errorf("expected target %+v, got %+v", testCase.expectedTarget, target)
	}
}

// fixTargetPassLayers are L0 and L1 passing, for cases that fail higher up.
func fixTargetPassLayers(extraLayers map[string]verifymodels.LayerResult) map[string]verifymodels.LayerResult {
	layers := map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass}}},
	}
	for layerName, layer := range extraLayers {
		layers[layerName] = layer
	}
	return layers
}

// T07 (R06, R07; spec E16, E17, E18, E19): the lowest failing layer decides, and in it the first node with a body.
func TestPickFixTargetChoosesTheLowestFailingLayerAndNode(t *testing.T) {
	draftFailure := sharedmodels.CheckFailure{Assertion: "out.text.length <= 280", Message: "got 312 characters", NodeID: "draft"}
	guardFailure := sharedmodels.CheckFailure{Assertion: "no duplicate", Message: "row 7 posted twice", NodeID: "guard"}
	edgeFailureWithoutNode := sharedmodels.CheckFailure{Assertion: "draft.out matches guard.in", Message: "missing field text"}
	sc3 := testutil.NewXPostingIntent().SuccessCriteria[2]
	testCases := []fixTargetCase{
		{
			name: "L0 lint failure is not fixable",
			layers: map[string]verifymodels.LayerResult{
				verifymodels.LayerL0: {Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "lint E012", Message: "edge to unknown node"}}},
			},
			expectedReason: "L0 lint failed; ask Forge in the chat to fix the design, the builder cannot",
		},
		{
			name: "L1 first failing node in report order",
			layers: map[string]verifymodels.LayerResult{
				verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
				verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: []verifymodels.NodeResult{
					{ID: "next_post", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusPass},
					{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{draftFailure}},
					{ID: "guard", Kind: designmodels.NodeKindCheck, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{guardFailure}},
				}},
			},
			expectedOK:     true,
			expectedTarget: types.FixTarget{Layer: "L1", NodeID: "draft", NodeKind: designmodels.NodeKindLLM, Failures: []sharedmodels.CheckFailure{draftFailure}},
		},
		{
			name: "L1 node kind without a body",
			layers: map[string]verifymodels.LayerResult{
				verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
				verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: []verifymodels.NodeResult{
					{ID: "next_post", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "reads rows", Message: "no rows"}}},
					{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{draftFailure}},
				}},
			},
			expectedReason: "node next_post (kind action) has no builder-written body",
		},
		{
			name: "lowest layer wins over a higher failing layer",
			layers: map[string]verifymodels.LayerResult{
				verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
				verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: []verifymodels.NodeResult{{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{draftFailure}}}},
				verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{{From: "guard", To: "approve", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{guardFailure}}}},
			},
			expectedOK:     true,
			expectedTarget: types.FixTarget{Layer: "L1", NodeID: "draft", NodeKind: designmodels.NodeKindLLM, Failures: []sharedmodels.CheckFailure{draftFailure}},
		},
		{
			name: "L1 status pass with a failing node is still a failing layer",
			layers: map[string]verifymodels.LayerResult{
				verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
				verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{draftFailure}}}},
			},
			expectedOK:     true,
			expectedTarget: types.FixTarget{Layer: "L1", NodeID: "draft", NodeKind: designmodels.NodeKindLLM, Failures: []sharedmodels.CheckFailure{draftFailure}},
		},
		{
			name: "L2 node id of the first failure that has one",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
					{From: "next_post", To: "draft", Status: sharedmodels.CheckStatusPass},
					{From: "draft", To: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{edgeFailureWithoutNode, guardFailure}},
				}},
			}),
			expectedOK:     true,
			expectedTarget: types.FixTarget{Layer: "L2", NodeID: "guard", NodeKind: designmodels.NodeKindCheck, Failures: []sharedmodels.CheckFailure{edgeFailureWithoutNode, guardFailure}},
		},
		{
			name: "L2 without a node id targets the edge's From",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
					{From: "draft", To: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{edgeFailureWithoutNode}},
				}},
			}),
			expectedOK:     true,
			expectedTarget: types.FixTarget{Layer: "L2", NodeID: "draft", NodeKind: designmodels.NodeKindLLM, Failures: []sharedmodels.CheckFailure{edgeFailureWithoutNode}},
		},
		{
			name: "L3 failures with a node id",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL3: {Status: sharedmodels.CheckStatusFail, Simulation: &verifymodels.SimulationResult{Window: "7d", Failures: []sharedmodels.CheckFailure{
					{Assertion: "ledger.posts == 15", Message: "got 14"},
					guardFailure,
				}}},
			}),
			expectedOK:     true,
			expectedTarget: types.FixTarget{Layer: "L3", NodeID: "guard", NodeKind: designmodels.NodeKindCheck, Failures: []sharedmodels.CheckFailure{guardFailure}},
		},
		{
			name: "L3 failures without a node id",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL3: {Status: sharedmodels.CheckStatusFail, Simulation: &verifymodels.SimulationResult{Window: "7d", Failures: []sharedmodels.CheckFailure{
					{Assertion: "ledger.posts == 15", Message: "got 14"},
				}}},
			}),
			expectedReason: "L3 failed without naming a node",
		},
		{
			name: "L4 criterion covered by a body node",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{
					{ID: "SC1", Status: sharedmodels.CheckStatusPass},
					{ID: "SC3", Status: sharedmodels.CheckStatusFail, Note: "judge: 5/12 drafts off-voice"},
				}},
			}),
			expectedOK: true,
			expectedTarget: types.FixTarget{
				Layer: "L4", NodeID: "draft", NodeKind: designmodels.NodeKindLLM,
				Failures:  []sharedmodels.CheckFailure{{Assertion: "criterion SC3", Message: "drafts match the brand voice", NodeID: "draft"}},
				Criterion: &sc3,
			},
		},
		{
			name: "L4 criterion covered only by nodes without a body",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusFail, Note: "2 rows not posted"}}},
			}),
			expectedReason: "criterion SC1 failed and no node with a body covers it",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixTargetRun(t, testCase)
		})
	}
}

// T43 (R06, R07; edge cases E13, E14, E15, E16): an unknown node gives the no-body reason with an empty kind, L3
// keeps only the first named node's failures, L4 picks the first covering node in spec order that has a body, and
// an L4 criterion missing from the intent is still targeted with an empty message (no judge note).
func TestPickFixTargetHandlesUnknownNodesMixedNodeIDsAndMixedCovers(t *testing.T) {
	guardFirst := sharedmodels.CheckFailure{Assertion: "no duplicate", Message: "row 7 posted twice", NodeID: "guard"}
	draftSecond := sharedmodels.CheckFailure{Assertion: "out.text.length <= 280", Message: "got 312 characters", NodeID: "draft"}
	guardThird := sharedmodels.CheckFailure{Assertion: "no duplicate", Message: "row 9 posted twice", NodeID: "guard"}
	mixedCoverSpec := &designmodels.WorkflowSpec{
		Version: 1, ID: "mixed-covers",
		Nodes: []designmodels.SpecNode{
			{ID: "fetch", Kind: designmodels.NodeKindAction, Covers: []string{"SC1"}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, Covers: []string{"SC1"}},
			{ID: "tidy", Kind: designmodels.NodeKindTransform, Covers: []string{"SC1"}},
		},
		Edges: [][2]string{{"fetch", "shape"}, {"shape", "tidy"}},
	}
	sc1 := testutil.NewXPostingIntent().SuccessCriteria[0]
	testCases := []fixTargetCase{
		{
			name: "L2 edge From not in the spec",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
					{From: "ghost", To: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "edge", Message: "broken"}}},
				}},
			}),
			expectedReason: "node ghost (kind ) has no builder-written body",
		},
		{
			name: "L3 keeps only the first named node's failures",
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{
				verifymodels.LayerL3: {Status: sharedmodels.CheckStatusFail, Simulation: &verifymodels.SimulationResult{Window: "7d", Failures: []sharedmodels.CheckFailure{guardFirst, draftSecond, guardThird}}},
			}),
			expectedOK:     true,
			expectedTarget: types.FixTarget{Layer: "L3", NodeID: "guard", NodeKind: designmodels.NodeKindCheck, Failures: []sharedmodels.CheckFailure{guardFirst, guardThird}},
		},
		{
			name: "L4 first covering node in spec order with a body",
			spec: mixedCoverSpec,
			layers: map[string]verifymodels.LayerResult{
				verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
				verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusFail, Note: "judge note"}}},
			},
			expectedOK: true,
			expectedTarget: types.FixTarget{
				Layer: "L4", NodeID: "shape", NodeKind: designmodels.NodeKindTransform,
				Failures:  []sharedmodels.CheckFailure{{Assertion: "criterion SC1", Message: "every queued row that is due is posted", NodeID: "shape"}},
				Criterion: &sc1,
			},
		},
		{
			name: "L4 criterion missing from the intent",
			spec: &designmodels.WorkflowSpec{Version: 1, ID: "unknown-criterion", Nodes: []designmodels.SpecNode{{ID: "shape", Kind: designmodels.NodeKindTransform, Covers: []string{"SC9"}}}},
			layers: map[string]verifymodels.LayerResult{
				verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
				verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{{ID: "SC9", Status: sharedmodels.CheckStatusFail, Note: "SECRET judge note"}}},
			},
			expectedOK: true,
			expectedTarget: types.FixTarget{
				Layer: "L4", NodeID: "shape", NodeKind: designmodels.NodeKindTransform,
				Failures: []sharedmodels.CheckFailure{{Assertion: "criterion SC9", Message: "", NodeID: "shape"}},
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixTargetRun(t, testCase)
		})
	}
}

// F06 (R06): PickFixTarget without a report names no target and is not fixable.
func TestPickFixTargetWithoutAReportIsNotFixable(t *testing.T) {
	target, ok, reason := verify.PickFixTarget(nil, fixLoopXPostingSpec(), testutil.NewXPostingIntent())

	if ok || reason != "the report has no failing layer" || !reflect.DeepEqual(target, types.FixTarget{}) {
		t.Errorf("expected (empty target, false, no failing layer), got (%+v, %v, %q)", target, ok, reason)
	}
}

// F03 (R16): a re-run is still_failing whenever the target node still fails in the target's layer, even when an
// earlier node or edge of that layer now fails first, and moved_on otherwise.
func TestFixOutcomeAfterRerunChecksTheTargetNodeInItsLayer(t *testing.T) {
	draftFailure := sharedmodels.CheckFailure{Assertion: "out.text.length <= 280", Message: "got 312 characters", NodeID: "draft"}
	guardFailure := sharedmodels.CheckFailure{Assertion: "no duplicate", Message: "row 7 posted twice", NodeID: "guard"}
	unnamedFailure := sharedmodels.CheckFailure{Assertion: "draft.out matches guard.in", Message: "missing field text"}
	draftInL1 := types.FixTarget{Layer: verifymodels.LayerL1, NodeID: "draft", NodeKind: designmodels.NodeKindLLM}
	draftInL2 := types.FixTarget{Layer: verifymodels.LayerL2, NodeID: "draft", NodeKind: designmodels.NodeKindLLM}
	draftInL3 := types.FixTarget{Layer: verifymodels.LayerL3, NodeID: "draft", NodeKind: designmodels.NodeKindLLM}
	draftInL4 := types.FixTarget{Layer: verifymodels.LayerL4, NodeID: "draft", NodeKind: designmodels.NodeKindLLM}
	testCases := []struct {
		name     string
		target   types.FixTarget
		layers   map[string]verifymodels.LayerResult
		expected string
	}{
		{
			name: "L1 draft still fails after an earlier node", target: draftInL1, expected: verifymodels.FixOutcomeStillFailing,
			layers: map[string]verifymodels.LayerResult{verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: []verifymodels.NodeResult{
				{ID: "guard", Kind: designmodels.NodeKindCheck, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{guardFailure}},
				{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{draftFailure}},
			}}},
		},
		{
			name: "L1 only another node fails", target: draftInL1, expected: verifymodels.FixOutcomeMovedOn,
			layers: map[string]verifymodels.LayerResult{verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: []verifymodels.NodeResult{
				{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass},
				{ID: "guard", Kind: designmodels.NodeKindCheck, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{guardFailure}},
			}}},
		},
		{
			name: "L1 passes and L2 fails", target: draftInL1, expected: verifymodels.FixOutcomeMovedOn,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
				{From: "draft", To: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{unnamedFailure}},
			}}}),
		},
		{
			name: "L2 draft's edge still fails after an earlier edge", target: draftInL2, expected: verifymodels.FixOutcomeStillFailing,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
				{From: "next_post", To: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{guardFailure}},
				{From: "draft", To: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{unnamedFailure}},
			}}}),
		},
		{
			name: "L2 an edge failure names draft", target: draftInL2, expected: verifymodels.FixOutcomeStillFailing,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
				{From: "next_post", To: "draft", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{draftFailure}},
			}}}),
		},
		{
			name: "L2 only another node's edge fails", target: draftInL2, expected: verifymodels.FixOutcomeMovedOn,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
				{From: "draft", To: "guard", Status: sharedmodels.CheckStatusPass},
				{From: "guard", To: "approve", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{guardFailure}},
			}}}),
		},
		{
			name: "L3 a later simulation failure names draft", target: draftInL3, expected: verifymodels.FixOutcomeStillFailing,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL3: {Status: sharedmodels.CheckStatusFail, Simulation: &verifymodels.SimulationResult{
				Window: "7d", Failures: []sharedmodels.CheckFailure{guardFailure, draftFailure},
			}}}),
		},
		{
			name: "L3 failures name only another node", target: draftInL3, expected: verifymodels.FixOutcomeMovedOn,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL3: {Status: sharedmodels.CheckStatusFail, Simulation: &verifymodels.SimulationResult{
				Window: "7d", Failures: []sharedmodels.CheckFailure{guardFailure},
			}}}),
		},
		{
			name: "L4 a criterion draft covers still fails", target: draftInL4, expected: verifymodels.FixOutcomeStillFailing,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{
				{ID: "SC1", Status: sharedmodels.CheckStatusFail},
				{ID: "SC3", Status: sharedmodels.CheckStatusFail},
			}}}),
		},
		{
			name: "L4 only a criterion draft does not cover fails", target: draftInL4, expected: verifymodels.FixOutcomeMovedOn,
			layers: fixTargetPassLayers(map[string]verifymodels.LayerResult{verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{
				{ID: "SC1", Status: sharedmodels.CheckStatusFail},
				{ID: "SC3", Status: sharedmodels.CheckStatusPass},
			}}}),
		},
		{
			name: "the target's layer is missing", target: draftInL3, expected: verifymodels.FixOutcomeMovedOn,
			layers: fixTargetPassLayers(nil),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report := fixLoopReport(verifymodels.VerdictFail, testCase.layers)

			outcome := verify.FixOutcomeAfterRerun(report, testCase.target, fixLoopXPostingSpec())

			if outcome != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, outcome)
			}
		})
	}

	t.Run("no report", func(t *testing.T) {
		outcome := verify.FixOutcomeAfterRerun(nil, draftInL1, fixLoopXPostingSpec())

		if outcome != verifymodels.FixOutcomeMovedOn {
			t.Errorf("expected moved_on without a report, got %q", outcome)
		}
	})
}
