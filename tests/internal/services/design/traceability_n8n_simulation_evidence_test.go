package design_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// The trial run: an n8n product has no L1 layer, so every criterion stayed "unknown: no evidence from L1:<node>" and
// L4 failed after the L3 proof had passed. For n8n the L3 proof, which runs every node in the container, is the node
// test; without that mark the L1 rule is unchanged.
func TestN8nCriteriaTakeTheirNodeTestEvidenceFromTheSimulationProof(t *testing.T) {
	passedSimulation := verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass}
	testCases := []struct {
		name     string
		evidence types.TraceabilityEvidence
		want     sharedmodels.CheckStatus
	}{
		{name: "n8n: the proof is the node test", evidence: types.TraceabilityEvidence{Simulation: &passedSimulation, SimulationTestsNodes: true}, want: sharedmodels.CheckStatusPass},
		{name: "other frameworks still need L1", evidence: types.TraceabilityEvidence{Simulation: &passedSimulation}, want: sharedmodels.CheckStatusUnknown},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), newTraceabilityTestSpec())
			traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
			service := newTraceabilityTestService(t, fileStore)

			outcome, err := service.ScoreMatrix(context.Background(), testCase.evidence)

			if err != nil {
				t.Fatalf("ScoreMatrix: %v", err)
			}
			checked := 0
			for _, criterion := range outcome.Matrix.Criteria {
				for _, cover := range criterion.Covers {
					if cover.Kind != designmodels.CoverKindTest || !strings.HasPrefix(cover.ID, design.NodeTestCoverPrefix) {
						continue
					}
					checked++
					if cover.Status != testCase.want {
						t.Errorf("%s cover %s = %s, want %s", criterion.ID, cover.ID, cover.Status, testCase.want)
					}
				}
			}
			if checked == 0 {
				t.Fatalf("the fixture has no node test cover to check")
			}
		})
	}
}

// An n8n run has no simulation transcript, so the holistic judge cannot judge it; its proof sheet stands in. With a
// judge verdict, or for another framework, the judge decides as before.
func TestN8nCriteriaUseTheProofWhenTheJudgeCannotJudge(t *testing.T) {
	passedSimulation := verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass}
	fileStore := storage.NewMemoryFileStore()
	traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), newTraceabilityTestSpec())
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
	service := newTraceabilityTestService(t, fileStore)

	n8nOutcome, err := service.ScoreMatrix(context.Background(), types.TraceabilityEvidence{Simulation: &passedSimulation, SimulationTestsNodes: true})
	otherOutcome, otherErr := service.ScoreMatrix(context.Background(), types.TraceabilityEvidence{Simulation: &passedSimulation})

	if err != nil || otherErr != nil {
		t.Fatalf("ScoreMatrix: %v %v", err, otherErr)
	}
	for _, criterion := range n8nOutcome.Matrix.Criteria {
		covered := criterion.ID != "SC3" // the fixture has no node for SC3, which stays unknown for every framework
		if covered && criterion.Status != sharedmodels.CheckStatusPass {
			t.Errorf("n8n %s = %s, want pass from the proof", criterion.ID, criterion.Status)
		}
		if !covered && criterion.Status == sharedmodels.CheckStatusPass {
			t.Errorf("n8n %s passed with no node covering it", criterion.ID)
		}
	}
	for _, criterion := range otherOutcome.Matrix.Criteria {
		if criterion.Status == sharedmodels.CheckStatusPass {
			t.Errorf("%s passed without a judge or node tests for a framework with L1", criterion.ID)
		}
	}
}
