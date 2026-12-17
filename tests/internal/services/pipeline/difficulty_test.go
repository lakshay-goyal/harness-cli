package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/pipelineerrors"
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

// F4: a non-person prompter cannot change the difficulty number at the signing question.
func TestSignQuestionUseFourFromANonPersonDoesNotChangeDifficulty(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.prompter.signAnswer = []string{"use 4"}

	_, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseIntake), pipelineAnswersFilePrompter{fixture.prompter}, fixture.sink)

	var pausedError *pipelineerrors.ErrPipelinePaused
	if !errors.As(err, &pausedError) {
		t.Fatalf("expected the run to pause unsigned, got %v", err)
	}
	state := fixture.state()
	if state.Difficulty != nil && state.Difficulty.SetBy == sharedmodels.ComplexitySetByUser {
		t.Errorf("non-person answer changed the difficulty to %+v", state.Difficulty)
	}
	if len(fixture.intakeService.signRequests) != 0 {
		t.Errorf("use 4 from a non-person signed the intent: %+v", fixture.intakeService.signRequests)
	}
}
