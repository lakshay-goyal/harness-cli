package shared_test

import (
	"encoding/json"
	"testing"

	shared "harness_cli/internal/services/shared"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// verdictTestCase is one AggregateVerdict input and the verdict it must give.
type verdictTestCase struct {
	name            string
	layers          map[string]verifymodels.LayerResult
	mandatoryLayers []string
	expectedVerdict string
}

// runVerdictTestCases checks every case of a verdict table.
func runVerdictTestCases(t *testing.T, testCases []verdictTestCase) {
	t.Helper()
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			verdict := shared.AggregateVerdict(testCase.layers, testCase.mandatoryLayers)

			if verdict != testCase.expectedVerdict {
				t.Errorf("expected verdict %q, got %q", testCase.expectedVerdict, verdict)
			}
		})
	}
}

// verdictStatuses is a short way to write a map of layer statuses.
type verdictStatuses map[string]sharedmodels.CheckStatus

// T04 (R05, E01): the six known statuses stay; any other text becomes unknown.
func TestNormalizeCheckStatusTurnsUnknownTextIntoUnknown(t *testing.T) {
	knownStatuses := []sharedmodels.CheckStatus{
		sharedmodels.CheckStatusPass, sharedmodels.CheckStatusFail, sharedmodels.CheckStatusWarn,
		sharedmodels.CheckStatusErrorInfra, sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusSkipped,
	}
	unknownTexts := []sharedmodels.CheckStatus{"", "PASS", "ok", " pass", "pass ", "error", "Fail", "passed"}

	for _, knownStatus := range knownStatuses {
		if normalized := shared.NormalizeCheckStatus(knownStatus); normalized != knownStatus {
			t.Errorf("expected %q to stay %q, got %q", knownStatus, knownStatus, normalized)
		}
	}
	for _, unknownText := range unknownTexts {
		if normalized := shared.NormalizeCheckStatus(unknownText); normalized != sharedmodels.CheckStatusUnknown {
			t.Errorf("expected %q to become unknown, got %q", unknownText, normalized)
		}
	}
}

// T05 (R06): fail > error_infra > unknown > warn > pass; skipped is ignored; nothing left is unknown.
func TestCombineCheckStatusesPicksTheStrongestStatus(t *testing.T) {
	testCases := []struct {
		name     string
		statuses []sharedmodels.CheckStatus
		expected sharedmodels.CheckStatus
	}{
		{"nil list", nil, sharedmodels.CheckStatusUnknown},
		{"empty list", []sharedmodels.CheckStatus{}, sharedmodels.CheckStatusUnknown},
		{"only skipped", []sharedmodels.CheckStatus{sharedmodels.CheckStatusSkipped, sharedmodels.CheckStatusSkipped}, sharedmodels.CheckStatusUnknown},
		{"only pass", []sharedmodels.CheckStatus{sharedmodels.CheckStatusPass, sharedmodels.CheckStatusPass}, sharedmodels.CheckStatusPass},
		{"pass and skipped", []sharedmodels.CheckStatus{sharedmodels.CheckStatusSkipped, sharedmodels.CheckStatusPass}, sharedmodels.CheckStatusPass},
		{"warn beats pass", []sharedmodels.CheckStatus{sharedmodels.CheckStatusPass, sharedmodels.CheckStatusWarn}, sharedmodels.CheckStatusWarn},
		{"unknown beats warn", []sharedmodels.CheckStatus{sharedmodels.CheckStatusWarn, sharedmodels.CheckStatusUnknown}, sharedmodels.CheckStatusUnknown},
		{"error_infra beats unknown", []sharedmodels.CheckStatus{sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusErrorInfra}, sharedmodels.CheckStatusErrorInfra},
		{"fail beats error_infra", []sharedmodels.CheckStatus{sharedmodels.CheckStatusErrorInfra, sharedmodels.CheckStatusFail}, sharedmodels.CheckStatusFail},
		{"fail beats pass", []sharedmodels.CheckStatus{sharedmodels.CheckStatusFail, sharedmodels.CheckStatusPass}, sharedmodels.CheckStatusFail},
		{"fail beats everything", []sharedmodels.CheckStatus{sharedmodels.CheckStatusPass, sharedmodels.CheckStatusWarn, sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusErrorInfra, sharedmodels.CheckStatusFail, sharedmodels.CheckStatusSkipped}, sharedmodels.CheckStatusFail},
		{"unrecognised text counts as unknown", []sharedmodels.CheckStatus{sharedmodels.CheckStatusPass, "PASS"}, sharedmodels.CheckStatusUnknown},
		{"blank text counts as unknown", []sharedmodels.CheckStatus{sharedmodels.CheckStatusWarn, ""}, sharedmodels.CheckStatusUnknown},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			combined := shared.CombineCheckStatuses(testCase.statuses)

			if combined != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, combined)
			}
		})
	}
}

// T06 (R07, E08, E09): a layer's own status is combined with every node, edge and criterion.
func TestEffectiveLayerStatusIncludesNodesEdgesAndCriteria(t *testing.T) {
	passingNode := verifymodels.NodeResult{ID: "draft", Kind: "llm", Status: sharedmodels.CheckStatusPass}
	testCases := []struct {
		name     string
		layer    verifymodels.LayerResult
		expected sharedmodels.CheckStatus
	}{
		{"no status is unknown", verifymodels.LayerResult{}, sharedmodels.CheckStatusUnknown},
		{"no status with passing nodes is unknown", verifymodels.LayerResult{Nodes: []verifymodels.NodeResult{passingNode}}, sharedmodels.CheckStatusUnknown},
		{"pass with passing children is pass", verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{passingNode}}, sharedmodels.CheckStatusPass},
		{"pass with a failed node is fail", verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Nodes:  []verifymodels.NodeResult{passingNode, {ID: "publish", Kind: "action", Status: sharedmodels.CheckStatusFail}},
		}, sharedmodels.CheckStatusFail},
		{"pass with a failed edge is fail", verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Edges:  []verifymodels.EdgeResult{{From: "draft", To: "publish", Status: sharedmodels.CheckStatusFail}},
		}, sharedmodels.CheckStatusFail},
		{"pass with a failed criterion is fail", verifymodels.LayerResult{
			Status:   sharedmodels.CheckStatusPass,
			Criteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusFail}},
		}, sharedmodels.CheckStatusFail},
		{"pass with a warn criterion is warn", verifymodels.LayerResult{
			Status:   sharedmodels.CheckStatusPass,
			Criteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC3", Status: sharedmodels.CheckStatusWarn}},
		}, sharedmodels.CheckStatusWarn},
		{"pass with an infra error node is error_infra", verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Nodes:  []verifymodels.NodeResult{{ID: "draft", Status: sharedmodels.CheckStatusErrorInfra}},
		}, sharedmodels.CheckStatusErrorInfra},
		{"pass with a skipped edge is pass", verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Edges:  []verifymodels.EdgeResult{{From: "draft", To: "publish", Status: sharedmodels.CheckStatusSkipped}},
		}, sharedmodels.CheckStatusPass},
		{"pass with an unrecognised node status is unknown", verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Nodes:  []verifymodels.NodeResult{{ID: "draft", Status: "ok"}},
		}, sharedmodels.CheckStatusUnknown},
		{"skipped stays skipped", verifymodels.LayerResult{Status: sharedmodels.CheckStatusSkipped}, sharedmodels.CheckStatusSkipped},
		{"skipped stays skipped even with a failed node", verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusSkipped,
			Nodes:  []verifymodels.NodeResult{{ID: "draft", Status: sharedmodels.CheckStatusFail}},
		}, sharedmodels.CheckStatusSkipped},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			effectiveStatus := shared.EffectiveLayerStatus(testCase.layer)

			if effectiveStatus != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, effectiveStatus)
			}
		})
	}
}

// T07 (R08, E10): only test and judge covers count as evidence that a criterion is met.
func TestAggregateCriterionStatusNeedsTestOrJudgeEvidence(t *testing.T) {
	testCases := []struct {
		name      string
		criterion designmodels.TracedCriterion
		expected  sharedmodels.CheckStatus
	}{
		{"no covers is unknown", designmodels.TracedCriterion{ID: "SC1", Status: sharedmodels.CheckStatusPass}, sharedmodels.CheckStatusUnknown},
		{"only node covers is unknown", designmodels.TracedCriterion{ID: "SC2", Status: sharedmodels.CheckStatusPass, Covers: []designmodels.CoverRef{
			{Kind: designmodels.CoverKindNode, ID: "publish", Status: sharedmodels.CheckStatusPass},
		}}, sharedmodels.CheckStatusUnknown},
		{"only an unknown cover kind is unknown", designmodels.TracedCriterion{ID: "SC2", Covers: []designmodels.CoverRef{
			{Kind: "manual", ID: "look", Status: sharedmodels.CheckStatusPass},
		}}, sharedmodels.CheckStatusUnknown},
		{"test pass and judge pass is pass", designmodels.TracedCriterion{ID: "SC1", Covers: []designmodels.CoverRef{
			{Kind: designmodels.CoverKindTest, ID: "t1", Status: sharedmodels.CheckStatusPass},
			{Kind: designmodels.CoverKindJudge, ID: "j1", Status: sharedmodels.CheckStatusPass},
		}}, sharedmodels.CheckStatusPass},
		{"test pass and judge warn is warn", designmodels.TracedCriterion{ID: "SC3", Covers: []designmodels.CoverRef{
			{Kind: designmodels.CoverKindTest, ID: "t1", Status: sharedmodels.CheckStatusPass},
			{Kind: designmodels.CoverKindJudge, ID: "j1", Status: sharedmodels.CheckStatusWarn},
		}}, sharedmodels.CheckStatusWarn},
		{"judge error_infra is error_infra", designmodels.TracedCriterion{ID: "SC3", Covers: []designmodels.CoverRef{
			{Kind: designmodels.CoverKindJudge, ID: "j1", Status: sharedmodels.CheckStatusErrorInfra},
		}}, sharedmodels.CheckStatusErrorInfra},
		{"a failed node cover does not count", designmodels.TracedCriterion{ID: "SC1", Covers: []designmodels.CoverRef{
			{Kind: designmodels.CoverKindTest, ID: "t1", Status: sharedmodels.CheckStatusPass},
			{Kind: designmodels.CoverKindNode, ID: "publish", Status: sharedmodels.CheckStatusFail},
		}}, sharedmodels.CheckStatusPass},
		{"a failed test fails", designmodels.TracedCriterion{ID: "SC1", Covers: []designmodels.CoverRef{
			{Kind: designmodels.CoverKindTest, ID: "t1", Status: sharedmodels.CheckStatusFail},
			{Kind: designmodels.CoverKindJudge, ID: "j1", Status: sharedmodels.CheckStatusPass},
		}}, sharedmodels.CheckStatusFail},
		{"only skipped test is unknown", designmodels.TracedCriterion{ID: "SC1", Covers: []designmodels.CoverRef{
			{Kind: designmodels.CoverKindTest, ID: "t1", Status: sharedmodels.CheckStatusSkipped},
		}}, sharedmodels.CheckStatusUnknown},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			status := shared.AggregateCriterionStatus(testCase.criterion)

			if status != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, status)
			}
		})
	}

	t.Run("the shared matrix fixture agrees with its stored statuses", func(t *testing.T) {
		matrix := testutil.NewTestTraceabilityMatrix()

		for _, criterion := range matrix.Criteria {
			if status := shared.AggregateCriterionStatus(criterion); status != criterion.Status {
				t.Errorf("criterion %s: expected %q, got %q", criterion.ID, criterion.Status, status)
			}
		}
	})
}

// T08 (R09, E03): no mandatory layer means nothing was required, so nothing can pass.
func TestAggregateVerdictWithoutMandatoryLayersIsBlocked(t *testing.T) {
	allPass := testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusPass})

	runVerdictTestCases(t, []verdictTestCase{
		{"nil list", allPass, nil, verifymodels.VerdictBlocked},
		{"empty list", allPass, []string{}, verifymodels.VerdictBlocked},
		{"one blank name", allPass, []string{" "}, verifymodels.VerdictBlocked},
		{"only blank names", allPass, []string{"", "  ", "\t"}, verifymodels.VerdictBlocked},
		{"no layers and no mandatory names", map[string]verifymodels.LayerResult{}, nil, verifymodels.VerdictBlocked},
	})
}

// T09 (R10, E04, E08): a fail anywhere, mandatory or optional, fails the verdict, before any other row.
func TestAggregateVerdictFailsWhenAnyLayerFails(t *testing.T) {
	optionalLayerWithFailedNode := testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusPass})
	optionalLayerWithFailedNode[verifymodels.LayerL1] = verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusPass,
		Nodes:  []verifymodels.NodeResult{{ID: "publish", Kind: "action", Status: sharedmodels.CheckStatusFail}},
	}

	runVerdictTestCases(t, []verdictTestCase{
		{"mandatory fail", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusFail, verifymodels.LayerL1: sharedmodels.CheckStatusPass}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictFail},
		{"optional fail", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL5: sharedmodels.CheckStatusFail}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictFail},
		{"fail with a mandatory error_infra", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusFail, verifymodels.LayerL1: sharedmodels.CheckStatusErrorInfra}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictFail},
		{"optional fail with a mandatory error_infra", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusErrorInfra, verifymodels.LayerL5: sharedmodels.CheckStatusFail}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictFail},
		{"optional fail with a missing mandatory layer", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL5: sharedmodels.CheckStatusFail}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictFail},
		{"optional fail with a mandatory unknown", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusUnknown, verifymodels.LayerL5: sharedmodels.CheckStatusFail}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictFail},
		{"optional layer marked pass with a failed node", optionalLayerWithFailedNode,
			[]string{verifymodels.LayerL0}, verifymodels.VerdictFail},
	})
}

// T10 (R11): a mandatory infra error means "retry": verdict error, never fail and never a pass verdict.
func TestAggregateVerdictWithMandatoryInfraErrorIsError(t *testing.T) {
	layerWithInfraNode := testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass})
	layerWithInfraNode[verifymodels.LayerL1] = verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusPass,
		Nodes:  []verifymodels.NodeResult{{ID: "draft", Kind: "llm", Status: sharedmodels.CheckStatusErrorInfra}},
	}

	runVerdictTestCases(t, []verdictTestCase{
		{"mandatory error_infra with others passing", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusErrorInfra}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictError},
		{"mandatory error_infra beats a mandatory unknown", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusUnknown, verifymodels.LayerL1: sharedmodels.CheckStatusErrorInfra}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictError},
		{"mandatory error_infra beats a missing mandatory layer", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL1: sharedmodels.CheckStatusErrorInfra}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictError},
		{"mandatory error_infra with a mandatory warn", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusWarn, verifymodels.LayerL1: sharedmodels.CheckStatusErrorInfra}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictError},
		{"mandatory layer marked pass with an infra error node", layerWithInfraNode,
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictError},
	})
}

// T11 (R12, E02, E03, E05): a mandatory layer that is unknown, missing or skipped blocks the verdict.
func TestAggregateVerdictWithMandatoryUnknownIsBlocked(t *testing.T) {
	canonicalLayers := testutil.NewTestVerifyReport().Layers

	runVerdictTestCases(t, []verdictTestCase{
		{"mandatory unknown", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusUnknown}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictBlocked},
		{"mandatory L2 missing from the PRD example layers", canonicalLayers,
			[]string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4}, verifymodels.VerdictBlocked},
		{"mandatory skipped", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusSkipped}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictBlocked},
		{"every layer skipped", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusSkipped, verifymodels.LayerL1: sharedmodels.CheckStatusSkipped}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictBlocked},
		{"mandatory unrecognised text", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: "PASS"}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictBlocked},
		{"mandatory blank status", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: ""}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictBlocked},
		{"mandatory unknown layer name L9", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass}),
			[]string{verifymodels.LayerL0, "L9"}, verifymodels.VerdictBlocked},
		{"mandatory unknown with an optional error_infra", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusUnknown, verifymodels.LayerL5: sharedmodels.CheckStatusErrorInfra}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictBlocked},
	})
}

// T12 (R13, E03, E06, E07, E40, E45): rows 5 and 6 of the decision table, and the canonical report.
func TestAggregateVerdictPassesOnlyWhenEveryMandatoryLayerPasses(t *testing.T) {
	runVerdictTestCases(t, []verdictTestCase{
		{"every mandatory pass", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusPass}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictPass},
		{"mandatory warn", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusWarn}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL1}, verifymodels.VerdictPassWithWarnings},
		{"optional warn", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL5: sharedmodels.CheckStatusWarn}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictPassWithWarnings},
		{"optional unknown", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL5: sharedmodels.CheckStatusUnknown}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictPassWithWarnings},
		{"optional error_infra", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL5: sharedmodels.CheckStatusErrorInfra}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictPassWithWarnings},
		{"optional skipped", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL5: sharedmodels.CheckStatusSkipped}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictPass},
		{"optional pass", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL5: sharedmodels.CheckStatusPass}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictPass},
		{"repeated mandatory name counts once", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass}),
			[]string{verifymodels.LayerL0, verifymodels.LayerL0}, verifymodels.VerdictPass},
		{"mandatory names are trimmed", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL1: sharedmodels.CheckStatusPass}),
			[]string{" L0", "L1 ", " "}, verifymodels.VerdictPass},
		{"optional unknown key L9 that passes", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, "L9": sharedmodels.CheckStatusPass}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictPass},
		{"optional unknown key L9 with unrecognised text", testutil.NewTestLayers(verdictStatuses{verifymodels.LayerL0: sharedmodels.CheckStatusPass, "L9": "bogus"}),
			[]string{verifymodels.LayerL0}, verifymodels.VerdictPassWithWarnings},
	})

	t.Run("the canonical report gives its stored verdict", func(t *testing.T) {
		report := testutil.NewTestVerifyReport()

		verdict := shared.AggregateVerdict(report.Layers, report.MandatoryLayers)

		if verdict != verifymodels.VerdictPassWithWarnings || verdict != report.Verdict {
			t.Errorf("expected %q (the stored verdict %q), got %q", verifymodels.VerdictPassWithWarnings, report.Verdict, verdict)
		}
	})
}

// T13 (R14, E23): the same input always gives the same verdict, and the input is never changed.
func TestAggregateVerdictIsPureAndOrderIndependent(t *testing.T) {
	layers := testutil.NewTestVerifyReport().Layers
	layers[verifymodels.LayerL2] = verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusPass,
		Edges:  []verifymodels.EdgeResult{{From: "draft", To: "publish", Status: sharedmodels.CheckStatusWarn}},
	}
	layers[verifymodels.LayerL5] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusSkipped}
	mandatoryLayers := []string{" L0", verifymodels.LayerL1, "L2 ", verifymodels.LayerL3, verifymodels.LayerL4}
	reversedMandatoryLayers := []string{verifymodels.LayerL4, verifymodels.LayerL3, "L2 ", verifymodels.LayerL1, " L0"}
	layersBefore := verdictEncodeForTest(t, layers)
	mandatoryBefore := verdictEncodeForTest(t, mandatoryLayers)

	firstVerdict := shared.AggregateVerdict(layers, mandatoryLayers)
	verdicts := []string{}
	for run := 0; run < 20; run++ {
		verdicts = append(verdicts,
			shared.AggregateVerdict(layers, mandatoryLayers),
			shared.AggregateVerdict(layers, reversedMandatoryLayers))
	}
	for _, layer := range layers {
		shared.EffectiveLayerStatus(layer)
	}

	if firstVerdict != verifymodels.VerdictPassWithWarnings {
		t.Errorf("expected %q, got %q", verifymodels.VerdictPassWithWarnings, firstVerdict)
	}
	for index, verdict := range verdicts {
		if verdict != firstVerdict {
			t.Errorf("run %d: expected %q, got %q", index, firstVerdict, verdict)
		}
	}
	if layersAfter := verdictEncodeForTest(t, layers); layersAfter != layersBefore {
		t.Errorf("the layers map was changed:\nbefore %s\nafter  %s", layersBefore, layersAfter)
	}
	if mandatoryAfter := verdictEncodeForTest(t, mandatoryLayers); mandatoryAfter != mandatoryBefore {
		t.Errorf("the mandatory list was changed: before %s, after %s", mandatoryBefore, mandatoryAfter)
	}
}

// verdictEncodeForTest turns a value into JSON text, a deep copy that is easy to compare.
func verdictEncodeForTest(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("could not encode %v: %v", value, err)
	}
	return string(data)
}
