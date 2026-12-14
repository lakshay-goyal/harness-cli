package design_test

import (
	"reflect"
	"testing"

	design "harness_cli/internal/services/design"

	"harness_cli/internal/models/designmodels"
)

// impactAnalysisChangedIDs returns the ids of the changed nodes of an impact, in their order.
func impactAnalysisChangedIDs(impact designmodels.ImpactAnalysis) []string {
	nodeIDs := []string{}
	for _, changedNode := range impact.ChangedNodes {
		nodeIDs = append(nodeIDs, changedNode.NodeID)
	}
	return nodeIDs
}

// impactAnalysisAssertList compares two string lists; an expected nil means an empty, non-nil list.
func impactAnalysisAssertList(t *testing.T, label string, got []string, want []string) {
	t.Helper()

	if want == nil {
		want = []string{}
	}
	if got == nil {
		t.Errorf("%s: expected a non-nil list", label)
	}
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: expected %v, got %v", label, want, got)
	}
}

// impactAnalysisAssertEdges compares two edge lists; an expected nil means an empty, non-nil list.
func impactAnalysisAssertEdges(t *testing.T, label string, got [][2]string, want [][2]string) {
	t.Helper()

	if want == nil {
		want = [][2]string{}
	}
	if got == nil {
		t.Errorf("%s: expected a non-nil list", label)
	}
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: expected %v, got %v", label, want, got)
	}
}

// impactAnalysisRun diffs two specs and runs Impact on the new one.
func impactAnalysisRun(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec, changedClaims []string) designmodels.ImpactAnalysis {
	service := design.NewSpecDiffService()
	diff := service.Diff(oldSpec, newSpec)
	diff.ChangedClaims = changedClaims
	return service.Impact(diff, newSpec)
}

// impactAnalysisChainSpec is a → b → c with no input bindings; b is an llm node.
func impactAnalysisChainSpec(middleNodeID string) *designmodels.WorkflowSpec {
	return specDiffSmallSpec(
		[]designmodels.SpecNode{
			{ID: "a", Kind: designmodels.NodeKindAction},
			{ID: middleNodeID, Kind: designmodels.NodeKindLLM, Prompt: "p.md@1"},
			{ID: "c", Kind: designmodels.NodeKindAction},
		},
		[][2]string{{"a", middleNodeID}, {middleNodeID, "c"}},
	)
}

// T10
func TestImpactOfThePRDChangeMarksChangedAndDownstreamNodes(t *testing.T) {
	service := design.NewSpecDiffService()
	oldSpec := loadTestdataSpec(t, specDiffValidFixture)
	newSpec := loadTestdataSpec(t, specDiffLinkedInFixture)
	diff := service.Diff(oldSpec, newSpec)

	impact := service.Impact(diff, newSpec)

	expectedChanged := []designmodels.ChangedNode{
		{NodeID: "draft", Reasons: []string{"prompt"}},
		{NodeID: "publish_linkedin", Reasons: []string{"added"}},
	}
	if !reflect.DeepEqual(impact.ChangedNodes, expectedChanged) {
		t.Errorf("expected changed nodes %+v, got %+v", expectedChanged, impact.ChangedNodes)
	}
	impactAnalysisAssertList(t, "downstream", impact.DownstreamNodes, []string{"guard", "approve", "publish", "record"})
	impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, []string{"draft", "guard", "approve", "publish", "publish_linkedin", "record"})
	allEdges := [][2]string{
		{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"},
		{"approve", "publish_linkedin"}, {"publish", "record"}, {"publish_linkedin", "record"},
	}
	impactAnalysisAssertEdges(t, "impacted edges", impact.ImpactedEdges, allEdges)
	impactAnalysisAssertEdges(t, "spec edges", impact.SpecEdges, allEdges)
	if impact.RemovedNodes == nil || len(impact.RemovedNodes) != 0 {
		t.Errorf("expected an empty, non-nil removed list, got %#v", impact.RemovedNodes)
	}
	expectedSpecNodes := []designmodels.NodeSummary{
		{ID: "next_post", Kind: "action", Effects: "read"},
		{ID: "draft", Kind: "llm", Effects: "none"},
		{ID: "guard", Kind: "check", Effects: "none"},
		{ID: "approve", Kind: "human", Effects: "none"},
		{ID: "publish", Kind: "action", Effects: "external_write"},
		{ID: "publish_linkedin", Kind: "action", Effects: "external_write"},
		{ID: "record", Kind: "action", Effects: "write"},
	}
	if !reflect.DeepEqual(impact.SpecNodes, expectedSpecNodes) {
		t.Errorf("expected spec nodes %+v, got %+v", expectedSpecNodes, impact.SpecNodes)
	}
	for _, impactedNodeID := range impact.ImpactedNodes {
		if impactedNodeID == "next_post" {
			t.Error("next_post must not be impacted")
		}
	}
}

// T11
func TestImpactMarksNodesForRemovedNodesEdgesSchemasAndClaims(t *testing.T) {
	rewiredSpec := impactAnalysisChainSpec("b")
	rewiredSpec.Edges = [][2]string{{"a", "b"}, {"a", "c"}}
	schemaChangedOld := loadTestdataSpec(t, specDiffValidFixture)
	schemaChangedNew := loadTestdataSpec(t, specDiffValidFixture)
	specDiffAddSchemaProperty(schemaChangedNew, "PostRow", "author")
	testCases := []struct {
		name            string
		oldSpec         *designmodels.WorkflowSpec
		newSpec         *designmodels.WorkflowSpec
		changedClaims   []string
		expectedChanged []string
		expectedReasons map[string][]string
	}{
		{
			name:            "successor of a removed node (E04)",
			oldSpec:         impactAnalysisChainSpec("b"),
			newSpec:         impactAnalysisChainSpec("b2"),
			expectedChanged: []string{"b2", "c"},
			expectedReasons: map[string][]string{"b2": {"added"}, "c": {"input from removed node b"}},
		},
		{
			name:            "to node of a rewired edge (D05)",
			oldSpec:         impactAnalysisChainSpec("b"),
			newSpec:         rewiredSpec,
			expectedChanged: []string{"c"},
		},
		{
			name:            "node whose output schema changed (E14)",
			oldSpec:         schemaChangedOld,
			newSpec:         schemaChangedNew,
			expectedChanged: []string{"next_post"},
		},
		{
			name:            "node bound to a changed claim (E15)",
			oldSpec:         loadTestdataSpec(t, specDiffValidFixture),
			newSpec:         loadTestdataSpec(t, specDiffValidFixture),
			changedClaims:   []string{"C7"},
			expectedChanged: []string{"publish"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			impact := impactAnalysisRun(testCase.oldSpec, testCase.newSpec, testCase.changedClaims)

			impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), testCase.expectedChanged)
			for _, changedNode := range impact.ChangedNodes {
				if len(changedNode.Reasons) == 0 {
					t.Errorf("changed node %q has no reason", changedNode.NodeID)
				}
				expectedReasons, hasExpectation := testCase.expectedReasons[changedNode.NodeID]
				if hasExpectation && !reflect.DeepEqual(changedNode.Reasons, expectedReasons) {
					t.Errorf("node %q: expected reasons %v, got %v", changedNode.NodeID, expectedReasons, changedNode.Reasons)
				}
			}
		})
	}

	t.Run("a removed edge listed twice by the caller gives one reason", func(t *testing.T) {
		service := design.NewSpecDiffService()
		newSpec := impactAnalysisChainSpec("b2")
		diff := service.Diff(impactAnalysisChainSpec("b"), newSpec)
		diff.RemovedEdges = append(diff.RemovedEdges, [2]string{"b", "c"})

		impact := service.Impact(diff, newSpec)

		expectedChanged := []designmodels.ChangedNode{
			{NodeID: "b2", Reasons: []string{"added"}},
			{NodeID: "c", Reasons: []string{"input from removed node b"}},
		}
		if !reflect.DeepEqual(impact.ChangedNodes, expectedChanged) {
			t.Errorf("expected changed nodes %+v, got %+v", expectedChanged, impact.ChangedNodes)
		}
	})
}

// impactAnalysisBindingSpec is a (llm) with b bound to a.out.text without an edge, b → c by edge,
// d bound to c.out, and z unrelated.
func impactAnalysisBindingSpec(promptOfA string) *designmodels.WorkflowSpec {
	return specDiffSmallSpec(
		[]designmodels.SpecNode{
			{ID: "a", Kind: designmodels.NodeKindLLM, Prompt: promptOfA},
			{ID: "b", Kind: designmodels.NodeKindLLM, In: map[string]string{"text": "a.out.text"}},
			{ID: "c", Kind: designmodels.NodeKindAction},
			{ID: "d", Kind: designmodels.NodeKindTransform, In: map[string]string{"value": "c.out"}},
			{ID: "z", Kind: designmodels.NodeKindAction},
		},
		[][2]string{{"b", "c"}},
	)
}

// T12
func TestImpactFollowsEdgesAndInputBindings(t *testing.T) {
	oldSpec := impactAnalysisBindingSpec("a.md@1")
	newSpec := impactAnalysisBindingSpec("a.md@2")

	impact := impactAnalysisRun(oldSpec, newSpec, nil)

	impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), []string{"a"})
	impactAnalysisAssertList(t, "downstream", impact.DownstreamNodes, []string{"b", "c", "d"})
	impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, []string{"a", "b", "c", "d"})
}

// impactAnalysisCycleSpec is a → b → c → b and c → a, where c is a map node.
func impactAnalysisCycleSpec(promptOfA string) *designmodels.WorkflowSpec {
	return specDiffSmallSpec(
		[]designmodels.SpecNode{
			{ID: "a", Kind: designmodels.NodeKindLLM, Prompt: promptOfA},
			{ID: "b", Kind: designmodels.NodeKindAction},
			{ID: "c", Kind: designmodels.NodeKindMap},
		},
		[][2]string{{"a", "b"}, {"b", "c"}, {"c", "b"}, {"c", "a"}},
	)
}

// T13
func TestImpactStopsOnCycles(t *testing.T) {
	oldSpec := impactAnalysisCycleSpec("a.md@1")
	newSpec := impactAnalysisCycleSpec("a.md@2")

	impact := impactAnalysisRun(oldSpec, newSpec, nil)

	impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), []string{"a"})
	impactAnalysisAssertList(t, "downstream", impact.DownstreamNodes, []string{"b", "c"})
	impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, []string{"a", "b", "c"})
}

// impactAnalysisUnsortedSpec has nodes z, m, a, k (not alphabetical) and a duplicate edge z → m.
func impactAnalysisUnsortedSpec(promptVersion string) *designmodels.WorkflowSpec {
	return specDiffSmallSpec(
		[]designmodels.SpecNode{
			{ID: "z", Kind: designmodels.NodeKindLLM, Prompt: "z.md@" + promptVersion},
			{ID: "m", Kind: designmodels.NodeKindAction},
			{ID: "a", Kind: designmodels.NodeKindLLM, Prompt: "a.md@" + promptVersion},
			{ID: "k", Kind: designmodels.NodeKindAction},
		},
		[][2]string{{"m", "a"}, {"z", "m"}, {"a", "k"}, {"z", "m"}},
	)
}

// T14
func TestImpactListsAreInSpecOrder(t *testing.T) {
	oldSpec := impactAnalysisUnsortedSpec("1")
	newSpec := impactAnalysisUnsortedSpec("2")

	impact := impactAnalysisRun(oldSpec, newSpec, nil)

	impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), []string{"z", "a"})
	impactAnalysisAssertList(t, "downstream", impact.DownstreamNodes, []string{"m", "k"})
	impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, []string{"z", "m", "a", "k"})
	expectedEdges := [][2]string{{"m", "a"}, {"z", "m"}, {"a", "k"}}
	impactAnalysisAssertEdges(t, "impacted edges", impact.ImpactedEdges, expectedEdges)
	impactAnalysisAssertEdges(t, "spec edges", impact.SpecEdges, expectedEdges)
	expectedSpecNodes := []designmodels.NodeSummary{
		{ID: "z", Kind: "llm", Effects: "none"},
		{ID: "m", Kind: "action", Effects: "none"},
		{ID: "a", Kind: "llm", Effects: "none"},
		{ID: "k", Kind: "action", Effects: "none"},
	}
	if !reflect.DeepEqual(impact.SpecNodes, expectedSpecNodes) {
		t.Errorf("expected spec nodes %+v, got %+v", expectedSpecNodes, impact.SpecNodes)
	}
}

// T30
func TestImpactIgnoresRemovedNodesBlankSchemasAndMalformedClaims(t *testing.T) {
	t.Run("removed nodes are never changed or impacted (EC22)", func(t *testing.T) {
		oldSpec := impactAnalysisChainSpec("b")
		newSpec := specDiffSmallSpec([]designmodels.SpecNode{{ID: "a", Kind: designmodels.NodeKindAction}}, nil)

		impact := impactAnalysisRun(oldSpec, newSpec, nil)

		impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), nil)
		impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, nil)
		expectedRemoved := []designmodels.NodeSummary{{ID: "b", Kind: "llm", Effects: "none"}, {ID: "c", Kind: "action", Effects: "none"}}
		if !reflect.DeepEqual(impact.RemovedNodes, expectedRemoved) {
			t.Errorf("expected removed nodes %+v, got %+v", expectedRemoved, impact.RemovedNodes)
		}
	})

	t.Run("a blank schema name matches no node (EC26)", func(t *testing.T) {
		service := design.NewSpecDiffService()
		spec := loadTestdataSpec(t, specDiffValidFixture)
		diff := service.Diff(spec, spec)
		diff.ChangedSchemas = []string{"", "Extra"}

		impact := service.Impact(diff, spec)

		impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), nil)
	})

	testCases := []struct {
		name      string
		rateLimit string
	}{
		{"plain claim id", "C7"},
		{"another scheme", "https://claims/C7"},
		{"extra path after the id", "research://claims/C7/extra"},
	}
	for _, testCase := range testCases {
		t.Run("rate_limit not in research://claims/<id> form: "+testCase.name+" (EC27)", func(t *testing.T) {
			service := design.NewSpecDiffService()
			spec := loadTestdataSpec(t, specDiffValidFixture)
			specDiffNode(t, spec, "publish").RateLimit = testCase.rateLimit
			diff := service.Diff(spec, spec)
			diff.ChangedClaims = []string{"C7"}

			impact := service.Impact(diff, spec)

			impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), nil)
		})
	}

	t.Run("a claim reference with an extra slash cites no claim, even one named like the rest (EC27)", func(t *testing.T) {
		service := design.NewSpecDiffService()
		spec := loadTestdataSpec(t, specDiffValidFixture)
		specDiffNode(t, spec, "publish").RateLimit = "research://claims/C7/extra"
		diff := service.Diff(spec, spec)
		diff.ChangedClaims = []string{"C7/extra"}

		impact := service.Impact(diff, spec)

		impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), nil)
	})
}

// impactAnalysisLoopSpec has a self-loop on a, an edge to one unknown node and from another, a
// self-binding on b, and bindings that name no node.
func impactAnalysisLoopSpec(promptOfA string, promptOfB string) *designmodels.WorkflowSpec {
	return specDiffSmallSpec(
		[]designmodels.SpecNode{
			{ID: "a", Kind: designmodels.NodeKindLLM, Prompt: promptOfA},
			{ID: "b", Kind: designmodels.NodeKindLLM, Prompt: promptOfB, In: map[string]string{
				"payload": "trigger.payload", "note": "literal text", "self": "b.out.text",
			}},
			{ID: "c", Kind: designmodels.NodeKindAction, In: map[string]string{"value": "phantom.out"}},
		},
		[][2]string{{"a", "a"}, {"a", "ghost"}, {"phantom", "c"}},
	)
}

// T31
func TestImpactIgnoresDanglingEdgesSelfLoopsAndNonNodeBindings(t *testing.T) {
	t.Run("change on a node with a self-loop and a dangling edge (EC23, EC24)", func(t *testing.T) {
		oldSpec := impactAnalysisLoopSpec("a.md@1", "b.md@1")
		newSpec := impactAnalysisLoopSpec("a.md@2", "b.md@1")

		impact := impactAnalysisRun(oldSpec, newSpec, nil)

		impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), []string{"a"})
		impactAnalysisAssertList(t, "downstream", impact.DownstreamNodes, nil)
		impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, []string{"a"})
		impactAnalysisAssertEdges(t, "impacted edges", impact.ImpactedEdges, [][2]string{{"a", "a"}, {"a", "ghost"}})
	})

	t.Run("change on a node bound to itself (EC25)", func(t *testing.T) {
		oldSpec := impactAnalysisLoopSpec("a.md@1", "b.md@1")
		newSpec := impactAnalysisLoopSpec("a.md@1", "b.md@2")

		impact := impactAnalysisRun(oldSpec, newSpec, nil)

		impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), []string{"b"})
		impactAnalysisAssertList(t, "downstream", impact.DownstreamNodes, nil)
		impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, []string{"b"})
	})
}

// T34
func TestImpactTreatsANilSpecAsEmpty(t *testing.T) {
	service := design.NewSpecDiffService()
	diff := service.Diff(loadTestdataSpec(t, specDiffValidFixture), nil)

	impact := service.Impact(diff, nil)

	impactAnalysisAssertList(t, "changed", impactAnalysisChangedIDs(impact), nil)
	if impact.ChangedNodes == nil {
		t.Error("expected a non-nil changed node list")
	}
	impactAnalysisAssertList(t, "downstream", impact.DownstreamNodes, nil)
	impactAnalysisAssertList(t, "impacted", impact.ImpactedNodes, nil)
	impactAnalysisAssertEdges(t, "impacted edges", impact.ImpactedEdges, nil)
	impactAnalysisAssertEdges(t, "spec edges", impact.SpecEdges, nil)
	if impact.SpecNodes == nil || len(impact.SpecNodes) != 0 {
		t.Errorf("expected an empty, non-nil spec node list, got %#v", impact.SpecNodes)
	}
	if !reflect.DeepEqual(impact.RemovedNodes, specDiffFixtureSummaries()) {
		t.Errorf("expected every fixture node removed, got %+v", impact.RemovedNodes)
	}
}
