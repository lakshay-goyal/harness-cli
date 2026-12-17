package pipeline_test

import (
	"context"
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
