package pipeline_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/sharedmodels"
)

// T8: saying "use 4" at the signing question changes the number in Go and signs without a new question.
func TestSignQuestionUseFourSetsTheDifficultyAndSigns(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.prompter.signAnswer = []string{"use 4"}

	err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("RunNew: %v", err)
	}
	state := fixture.state()
	if state.Difficulty == nil || state.Difficulty.Number != 4 || state.Difficulty.SetBy != sharedmodels.ComplexitySetByUser {
		t.Errorf("expected user difficulty 4 in state, got %+v", state.Difficulty)
	}
	if len(fixture.prompter.questions) != 1 || len(fixture.intakeService.signRequests) != 1 {
		t.Errorf("expected one sign question and one SignIntent, got %d questions %d signs", len(fixture.prompter.questions), len(fixture.intakeService.signRequests))
	}
}
