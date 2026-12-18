package pipeline_test

import (
	"context"
	"encoding/json"
	"testing"

	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
)

// M5: each phase is judged by itself. A second phase with an unknown cost is unknown too, not "$0.00".
func TestRunPipelineMarksEveryPhaseWithAnUnknownCost(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.outcomes[sharedmodels.PhaseIntake] = pipelineStepOutcome{hasUnknownRun: true}
	fixture.outcomes[sharedmodels.PhaseResearch] = pipelineStepOutcome{hasUnknownRun: true}
	fixture.outcomes[sharedmodels.PhaseDesign] = pipelineStepOutcome{costUSD: 0.10}

	_, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(""), fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	steps := pipelineStepEvents(t, fixture.sink.Events)
	intakePassed, _ := pipelineFindStep(steps, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusPassed)
	researchPassed, _ := pipelineFindStep(steps, sharedmodels.PhaseResearch, pipelinemodels.PipelineStepStatusPassed)
	designPassed, _ := pipelineFindStep(steps, sharedmodels.PhaseDesign, pipelinemodels.PipelineStepStatusPassed)
	if !intakePassed.PhaseHasUnknownCost || !researchPassed.PhaseHasUnknownCost {
		t.Errorf("expected intake and research unknown, got %v and %v", intakePassed.PhaseHasUnknownCost, researchPassed.PhaseHasUnknownCost)
	}
	if designPassed.PhaseHasUnknownCost {
		t.Errorf("expected design, with a known cost, not unknown, got %+v", designPassed)
	}
}

// D97: each phase reports its own Codex calls, and the last event of the run carries the total.
func TestRunPipelineReportsTheCodexCallsOfEveryPhase(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.outcomes[sharedmodels.PhaseResearch] = pipelineStepOutcome{codexTokens: 700}
	fixture.outcomes[sharedmodels.PhaseVerify] = pipelineStepOutcome{codexTokens: 300}

	_, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(""), fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	steps := pipelineStepEvents(t, fixture.sink.Events)
	designPassed, _ := pipelineFindStep(steps, sharedmodels.PhaseDesign, pipelinemodels.PipelineStepStatusPassed)
	verifyPassed, _ := pipelineFindStep(steps, sharedmodels.PhaseVerify, pipelinemodels.PipelineStepStatusPassed)
	if designPassed.PhaseCodexCalls != 0 || designPassed.TotalCodexCalls != 1 || designPassed.TotalCodexTokens != 700 {
		t.Errorf("expected no Codex call in design and one so far, got %+v", designPassed)
	}
	if verifyPassed.PhaseCodexCalls != 1 || verifyPassed.PhaseCodexTokens != 300 || verifyPassed.TotalCodexCalls != 2 || verifyPassed.TotalCodexTokens != 1000 {
		t.Errorf("expected one Codex call in verify and two in all, got %+v", verifyPassed)
	}
	var finished pipelinemodels.PipelineStepData
	lastEvent := fixture.sink.Events[len(fixture.sink.Events)-1]
	if err := json.Unmarshal(lastEvent.Data, &finished); err != nil || lastEvent.Type != pipelinemodels.PipelineEventTypeFinished {
		t.Fatalf("expected pipeline_finished last, got %s (%v)", lastEvent.Type, err)
	}
	if finished.TotalCodexCalls != 2 || finished.TotalCodexTokens != 1000 {
		t.Errorf("expected the total in pipeline_finished, got %+v", finished)
	}
}
