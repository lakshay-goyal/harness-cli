package services

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/models"
	"harness_cli/internal/testutil"
)

// verdictTestCase is one AggregateVerdict input and the verdict it must give.
type verdictTestCase struct {
	name            string
	layers          map[string]models.LayerResult
	mandatoryLayers []string
	expectedVerdict string
}

// runVerdictTestCases checks every case of a verdict table.
func runVerdictTestCases(t *testing.T, testCases []verdictTestCase) {
	t.Helper()
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			verdict := AggregateVerdict(testCase.layers, testCase.mandatoryLayers)

			if verdict != testCase.expectedVerdict {
				t.Errorf("expected verdict %q, got %q", testCase.expectedVerdict, verdict)
			}
		})
	}
}

// verdictStatuses is a short way to write a map of layer statuses.
type verdictStatuses map[string]models.CheckStatus

// T04 (R05, E01): the six known statuses stay; any other text becomes unknown.
func TestNormalizeCheckStatusTurnsUnknownTextIntoUnknown(t *testing.T) {
	knownStatuses := []models.CheckStatus{
		models.CheckStatusPass, models.CheckStatusFail, models.CheckStatusWarn,
		models.CheckStatusErrorInfra, models.CheckStatusUnknown, models.CheckStatusSkipped,
	}
	unknownTexts := []models.CheckStatus{"", "PASS", "ok", " pass", "pass ", "error", "Fail", "passed"}

	for _, knownStatus := range knownStatuses {
		if normalized := NormalizeCheckStatus(knownStatus); normalized != knownStatus {
			t.Errorf("expected %q to stay %q, got %q", knownStatus, knownStatus, normalized)
		}
	}
	for _, unknownText := range unknownTexts {
		if normalized := NormalizeCheckStatus(unknownText); normalized != models.CheckStatusUnknown {
			t.Errorf("expected %q to become unknown, got %q", unknownText, normalized)
		}
	}
}

// T05 (R06): fail > error_infra > unknown > warn > pass; skipped is ignored; nothing left is unknown.
func TestCombineCheckStatusesPicksTheStrongestStatus(t *testing.T) {
	testCases := []struct {
		name     string
		statuses []models.CheckStatus
		expected models.CheckStatus
	}{
		{"nil list", nil, models.CheckStatusUnknown},
		{"empty list", []models.CheckStatus{}, models.CheckStatusUnknown},
		{"only skipped", []models.CheckStatus{models.CheckStatusSkipped, models.CheckStatusSkipped}, models.CheckStatusUnknown},
		{"only pass", []models.CheckStatus{models.CheckStatusPass, models.CheckStatusPass}, models.CheckStatusPass},
		{"pass and skipped", []models.CheckStatus{models.CheckStatusSkipped, models.CheckStatusPass}, models.CheckStatusPass},
		{"warn beats pass", []models.CheckStatus{models.CheckStatusPass, models.CheckStatusWarn}, models.CheckStatusWarn},
		{"unknown beats warn", []models.CheckStatus{models.CheckStatusWarn, models.CheckStatusUnknown}, models.CheckStatusUnknown},
		{"error_infra beats unknown", []models.CheckStatus{models.CheckStatusUnknown, models.CheckStatusErrorInfra}, models.CheckStatusErrorInfra},
		{"fail beats error_infra", []models.CheckStatus{models.CheckStatusErrorInfra, models.CheckStatusFail}, models.CheckStatusFail},
		{"fail beats pass", []models.CheckStatus{models.CheckStatusFail, models.CheckStatusPass}, models.CheckStatusFail},
		{"fail beats everything", []models.CheckStatus{models.CheckStatusPass, models.CheckStatusWarn, models.CheckStatusUnknown, models.CheckStatusErrorInfra, models.CheckStatusFail, models.CheckStatusSkipped}, models.CheckStatusFail},
		{"unrecognised text counts as unknown", []models.CheckStatus{models.CheckStatusPass, "PASS"}, models.CheckStatusUnknown},
		{"blank text counts as unknown", []models.CheckStatus{models.CheckStatusWarn, ""}, models.CheckStatusUnknown},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			combined := CombineCheckStatuses(testCase.statuses)

			if combined != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, combined)
			}
		})
	}
}

// T06 (R07, E08, E09): a layer's own status is combined with every node, edge and criterion.
func TestEffectiveLayerStatusIncludesNodesEdgesAndCriteria(t *testing.T) {
	passingNode := models.NodeResult{ID: "draft", Kind: "llm", Status: models.CheckStatusPass}
	testCases := []struct {
		name     string
		layer    models.LayerResult
		expected models.CheckStatus
	}{
		{"no status is unknown", models.LayerResult{}, models.CheckStatusUnknown},
		{"no status with passing nodes is unknown", models.LayerResult{Nodes: []models.NodeResult{passingNode}}, models.CheckStatusUnknown},
		{"pass with passing children is pass", models.LayerResult{Status: models.CheckStatusPass, Nodes: []models.NodeResult{passingNode}}, models.CheckStatusPass},
		{"pass with a failed node is fail", models.LayerResult{
			Status: models.CheckStatusPass,
			Nodes:  []models.NodeResult{passingNode, {ID: "publish", Kind: "action", Status: models.CheckStatusFail}},
		}, models.CheckStatusFail},
		{"pass with a failed edge is fail", models.LayerResult{
			Status: models.CheckStatusPass,
			Edges:  []models.EdgeResult{{From: "draft", To: "publish", Status: models.CheckStatusFail}},
		}, models.CheckStatusFail},
		{"pass with a failed criterion is fail", models.LayerResult{
			Status:   models.CheckStatusPass,
			Criteria: []models.CriterionResult{{ID: "SC1", Status: models.CheckStatusFail}},
		}, models.CheckStatusFail},
		{"pass with a warn criterion is warn", models.LayerResult{
			Status:   models.CheckStatusPass,
			Criteria: []models.CriterionResult{{ID: "SC1", Status: models.CheckStatusPass}, {ID: "SC3", Status: models.CheckStatusWarn}},
		}, models.CheckStatusWarn},
		{"pass with an infra error node is error_infra", models.LayerResult{
			Status: models.CheckStatusPass,
			Nodes:  []models.NodeResult{{ID: "draft", Status: models.CheckStatusErrorInfra}},
		}, models.CheckStatusErrorInfra},
		{"pass with a skipped edge is pass", models.LayerResult{
			Status: models.CheckStatusPass,
			Edges:  []models.EdgeResult{{From: "draft", To: "publish", Status: models.CheckStatusSkipped}},
		}, models.CheckStatusPass},
		{"pass with an unrecognised node status is unknown", models.LayerResult{
			Status: models.CheckStatusPass,
			Nodes:  []models.NodeResult{{ID: "draft", Status: "ok"}},
		}, models.CheckStatusUnknown},
		{"skipped stays skipped", models.LayerResult{Status: models.CheckStatusSkipped}, models.CheckStatusSkipped},
		{"skipped stays skipped even with a failed node", models.LayerResult{
			Status: models.CheckStatusSkipped,
			Nodes:  []models.NodeResult{{ID: "draft", Status: models.CheckStatusFail}},
		}, models.CheckStatusSkipped},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			effectiveStatus := EffectiveLayerStatus(testCase.layer)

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
		criterion models.TracedCriterion
		expected  models.CheckStatus
	}{
		{"no covers is unknown", models.TracedCriterion{ID: "SC1", Status: models.CheckStatusPass}, models.CheckStatusUnknown},
		{"only node covers is unknown", models.TracedCriterion{ID: "SC2", Status: models.CheckStatusPass, Covers: []models.CoverRef{
			{Kind: models.CoverKindNode, ID: "publish", Status: models.CheckStatusPass},
		}}, models.CheckStatusUnknown},
		{"only an unknown cover kind is unknown", models.TracedCriterion{ID: "SC2", Covers: []models.CoverRef{
			{Kind: "manual", ID: "look", Status: models.CheckStatusPass},
		}}, models.CheckStatusUnknown},
		{"test pass and judge pass is pass", models.TracedCriterion{ID: "SC1", Covers: []models.CoverRef{
			{Kind: models.CoverKindTest, ID: "t1", Status: models.CheckStatusPass},
			{Kind: models.CoverKindJudge, ID: "j1", Status: models.CheckStatusPass},
		}}, models.CheckStatusPass},
		{"test pass and judge warn is warn", models.TracedCriterion{ID: "SC3", Covers: []models.CoverRef{
			{Kind: models.CoverKindTest, ID: "t1", Status: models.CheckStatusPass},
			{Kind: models.CoverKindJudge, ID: "j1", Status: models.CheckStatusWarn},
		}}, models.CheckStatusWarn},
		{"judge error_infra is error_infra", models.TracedCriterion{ID: "SC3", Covers: []models.CoverRef{
			{Kind: models.CoverKindJudge, ID: "j1", Status: models.CheckStatusErrorInfra},
		}}, models.CheckStatusErrorInfra},
		{"a failed node cover does not count", models.TracedCriterion{ID: "SC1", Covers: []models.CoverRef{
			{Kind: models.CoverKindTest, ID: "t1", Status: models.CheckStatusPass},
			{Kind: models.CoverKindNode, ID: "publish", Status: models.CheckStatusFail},
		}}, models.CheckStatusPass},
		{"a failed test fails", models.TracedCriterion{ID: "SC1", Covers: []models.CoverRef{
			{Kind: models.CoverKindTest, ID: "t1", Status: models.CheckStatusFail},
			{Kind: models.CoverKindJudge, ID: "j1", Status: models.CheckStatusPass},
		}}, models.CheckStatusFail},
		{"only skipped test is unknown", models.TracedCriterion{ID: "SC1", Covers: []models.CoverRef{
			{Kind: models.CoverKindTest, ID: "t1", Status: models.CheckStatusSkipped},
		}}, models.CheckStatusUnknown},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			status := AggregateCriterionStatus(testCase.criterion)

			if status != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, status)
			}
		})
	}

	t.Run("the shared matrix fixture agrees with its stored statuses", func(t *testing.T) {
		matrix := testutil.NewTestTraceabilityMatrix()

		for _, criterion := range matrix.Criteria {
			if status := AggregateCriterionStatus(criterion); status != criterion.Status {
				t.Errorf("criterion %s: expected %q, got %q", criterion.ID, criterion.Status, status)
			}
		}
	})
}

// T08 (R09, E03): no mandatory layer means nothing was required, so nothing can pass.
func TestAggregateVerdictWithoutMandatoryLayersIsBlocked(t *testing.T) {
	allPass := testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusPass})

	runVerdictTestCases(t, []verdictTestCase{
		{"nil list", allPass, nil, models.VerdictBlocked},
		{"empty list", allPass, []string{}, models.VerdictBlocked},
		{"one blank name", allPass, []string{" "}, models.VerdictBlocked},
		{"only blank names", allPass, []string{"", "  ", "\t"}, models.VerdictBlocked},
		{"no layers and no mandatory names", map[string]models.LayerResult{}, nil, models.VerdictBlocked},
	})
}

// T09 (R10, E04, E08): a fail anywhere, mandatory or optional, fails the verdict, before any other row.
func TestAggregateVerdictFailsWhenAnyLayerFails(t *testing.T) {
	optionalLayerWithFailedNode := testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusPass})
	optionalLayerWithFailedNode[models.LayerL1] = models.LayerResult{
		Status: models.CheckStatusPass,
		Nodes:  []models.NodeResult{{ID: "publish", Kind: "action", Status: models.CheckStatusFail}},
	}

	runVerdictTestCases(t, []verdictTestCase{
		{"mandatory fail", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusFail, models.LayerL1: models.CheckStatusPass}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictFail},
		{"optional fail", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL5: models.CheckStatusFail}),
			[]string{models.LayerL0}, models.VerdictFail},
		{"fail with a mandatory error_infra", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusFail, models.LayerL1: models.CheckStatusErrorInfra}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictFail},
		{"optional fail with a mandatory error_infra", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusErrorInfra, models.LayerL5: models.CheckStatusFail}),
			[]string{models.LayerL0}, models.VerdictFail},
		{"optional fail with a missing mandatory layer", testutil.NewTestLayers(verdictStatuses{models.LayerL5: models.CheckStatusFail}),
			[]string{models.LayerL0}, models.VerdictFail},
		{"optional fail with a mandatory unknown", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusUnknown, models.LayerL5: models.CheckStatusFail}),
			[]string{models.LayerL0}, models.VerdictFail},
		{"optional layer marked pass with a failed node", optionalLayerWithFailedNode,
			[]string{models.LayerL0}, models.VerdictFail},
	})
}

// T10 (R11): a mandatory infra error means "retry": verdict error, never fail and never a pass verdict.
func TestAggregateVerdictWithMandatoryInfraErrorIsError(t *testing.T) {
	layerWithInfraNode := testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass})
	layerWithInfraNode[models.LayerL1] = models.LayerResult{
		Status: models.CheckStatusPass,
		Nodes:  []models.NodeResult{{ID: "draft", Kind: "llm", Status: models.CheckStatusErrorInfra}},
	}

	runVerdictTestCases(t, []verdictTestCase{
		{"mandatory error_infra with others passing", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusErrorInfra}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictError},
		{"mandatory error_infra beats a mandatory unknown", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusUnknown, models.LayerL1: models.CheckStatusErrorInfra}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictError},
		{"mandatory error_infra beats a missing mandatory layer", testutil.NewTestLayers(verdictStatuses{models.LayerL1: models.CheckStatusErrorInfra}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictError},
		{"mandatory error_infra with a mandatory warn", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusWarn, models.LayerL1: models.CheckStatusErrorInfra}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictError},
		{"mandatory layer marked pass with an infra error node", layerWithInfraNode,
			[]string{models.LayerL0, models.LayerL1}, models.VerdictError},
	})
}

// T11 (R12, E02, E03, E05): a mandatory layer that is unknown, missing or skipped blocks the verdict.
func TestAggregateVerdictWithMandatoryUnknownIsBlocked(t *testing.T) {
	canonicalLayers := testutil.NewTestVerifyReport().Layers

	runVerdictTestCases(t, []verdictTestCase{
		{"mandatory unknown", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusUnknown}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictBlocked},
		{"mandatory L2 missing from the PRD example layers", canonicalLayers,
			[]string{models.LayerL0, models.LayerL1, models.LayerL2, models.LayerL3, models.LayerL4}, models.VerdictBlocked},
		{"mandatory skipped", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusSkipped}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictBlocked},
		{"every layer skipped", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusSkipped, models.LayerL1: models.CheckStatusSkipped}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictBlocked},
		{"mandatory unrecognised text", testutil.NewTestLayers(verdictStatuses{models.LayerL0: "PASS"}),
			[]string{models.LayerL0}, models.VerdictBlocked},
		{"mandatory blank status", testutil.NewTestLayers(verdictStatuses{models.LayerL0: ""}),
			[]string{models.LayerL0}, models.VerdictBlocked},
		{"mandatory unknown layer name L9", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass}),
			[]string{models.LayerL0, "L9"}, models.VerdictBlocked},
		{"mandatory unknown with an optional error_infra", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusUnknown, models.LayerL5: models.CheckStatusErrorInfra}),
			[]string{models.LayerL0}, models.VerdictBlocked},
	})
}

// T12 (R13, E03, E06, E07, E40, E45): rows 5 and 6 of the decision table, and the canonical report.
func TestAggregateVerdictPassesOnlyWhenEveryMandatoryLayerPasses(t *testing.T) {
	runVerdictTestCases(t, []verdictTestCase{
		{"every mandatory pass", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusPass}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictPass},
		{"mandatory warn", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusWarn}),
			[]string{models.LayerL0, models.LayerL1}, models.VerdictPassWithWarnings},
		{"optional warn", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL5: models.CheckStatusWarn}),
			[]string{models.LayerL0}, models.VerdictPassWithWarnings},
		{"optional unknown", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL5: models.CheckStatusUnknown}),
			[]string{models.LayerL0}, models.VerdictPassWithWarnings},
		{"optional error_infra", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL5: models.CheckStatusErrorInfra}),
			[]string{models.LayerL0}, models.VerdictPassWithWarnings},
		{"optional skipped", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL5: models.CheckStatusSkipped}),
			[]string{models.LayerL0}, models.VerdictPass},
		{"optional pass", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL5: models.CheckStatusPass}),
			[]string{models.LayerL0}, models.VerdictPass},
		{"repeated mandatory name counts once", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass}),
			[]string{models.LayerL0, models.LayerL0}, models.VerdictPass},
		{"mandatory names are trimmed", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, models.LayerL1: models.CheckStatusPass}),
			[]string{" L0", "L1 ", " "}, models.VerdictPass},
		{"optional unknown key L9 that passes", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, "L9": models.CheckStatusPass}),
			[]string{models.LayerL0}, models.VerdictPass},
		{"optional unknown key L9 with unrecognised text", testutil.NewTestLayers(verdictStatuses{models.LayerL0: models.CheckStatusPass, "L9": "bogus"}),
			[]string{models.LayerL0}, models.VerdictPassWithWarnings},
	})

	t.Run("the canonical report gives its stored verdict", func(t *testing.T) {
		report := testutil.NewTestVerifyReport()

		verdict := AggregateVerdict(report.Layers, report.MandatoryLayers)

		if verdict != models.VerdictPassWithWarnings || verdict != report.Verdict {
			t.Errorf("expected %q (the stored verdict %q), got %q", models.VerdictPassWithWarnings, report.Verdict, verdict)
		}
	})
}

// T13 (R14, E23): the same input always gives the same verdict, and the input is never changed.
func TestAggregateVerdictIsPureAndOrderIndependent(t *testing.T) {
	layers := testutil.NewTestVerifyReport().Layers
	layers[models.LayerL2] = models.LayerResult{
		Status: models.CheckStatusPass,
		Edges:  []models.EdgeResult{{From: "draft", To: "publish", Status: models.CheckStatusWarn}},
	}
	layers[models.LayerL5] = models.LayerResult{Status: models.CheckStatusSkipped}
	mandatoryLayers := []string{" L0", models.LayerL1, "L2 ", models.LayerL3, models.LayerL4}
	reversedMandatoryLayers := []string{models.LayerL4, models.LayerL3, "L2 ", models.LayerL1, " L0"}
	layersBefore := verdictEncodeForTest(t, layers)
	mandatoryBefore := verdictEncodeForTest(t, mandatoryLayers)

	firstVerdict := AggregateVerdict(layers, mandatoryLayers)
	verdicts := []string{}
	for run := 0; run < 20; run++ {
		verdicts = append(verdicts, AggregateVerdict(layers, mandatoryLayers))
		verdicts = append(verdicts, AggregateVerdict(layers, reversedMandatoryLayers))
	}
	for _, layer := range layers {
		EffectiveLayerStatus(layer)
	}

	if firstVerdict != models.VerdictPassWithWarnings {
		t.Errorf("expected %q, got %q", models.VerdictPassWithWarnings, firstVerdict)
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
