package pipeline_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	pipeline "harness_cli/internal/services/pipeline"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// newServiceWithFrameworkCheck builds the pipeline with a framework check.
func (fixture *pipelineTestFixture) newServiceWithFrameworkCheck(changeService types.FrameworkChangeService) types.PipelineService {
	dependencies := fixture.dependencies()
	dependencies.FrameworkChangeService = changeService
	return pipeline.NewPipelineService(dependencies, types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})
}

// T6: forge resume asks the run's own person before any phase works for the wrong framework.
func TestResumeStopsBeforeAnyPhaseWhenTheFrameworkDoesNotMatch(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{sharedmodels.PhaseIntake: sharedmodels.PhaseStatusPassed})
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume}

	_, err := fixture.newServiceWithFrameworkCheck(changeService).RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	var mismatchError *sharederrors.ErrFrameworkMismatch
	if !errors.As(err, &mismatchError) {
		t.Fatalf("err = %v, want ErrFrameworkMismatch", err)
	}
	if len(fixture.calls) != 0 {
		t.Errorf("calls = %v, want nothing started", fixture.calls)
	}
	if len(changeService.Prompters) != 1 || changeService.Prompters[0] != types.Prompter(fixture.prompter) {
		t.Errorf("checked with %v, want once with the run's prompter", changeService.Prompters)
	}
}

// The sign question of the pipeline shows the framework the signature fixes.
func TestPipelineSignQuestionShowsTheFramework(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.prompter.signAnswer = []string{sharedmodels.ConfirmAnswerNo}
	changeService := &testutil.FakeFrameworkChangeService{SignFramework: "python"}
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: "post to X"}

	_, _ = fixture.newServiceWithFrameworkCheck(changeService).RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	if len(fixture.prompter.questions) != 1 || !strings.HasPrefix(fixture.prompter.questions[0].Why, "Framework: python (from your login)") {
		t.Errorf("questions = %+v, want the framework line in the sign question", fixture.prompter.questions)
	}
	if len(changeService.Prompters) != 0 {
		t.Errorf("forge new checked the framework %d times, want never: it has no signed contract", len(changeService.Prompters))
	}
}
