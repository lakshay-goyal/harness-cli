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

// F1: a yes from an answers file is no person's yes. The sign request carries no confirmed framework, so signing
// asks a person itself, or stops with exit 6 when nobody is there.
func TestPipelineYesFromAnAnswersFileConfirmsNoFramework(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: "post to X"}

	_, err := fixture.newService().RunPipeline(context.Background(), request, pipelineAnswersFilePrompter{fixture.prompter}, fixture.sink)

	if err != nil {
		t.Fatalf("err = %v, want the run to finish", err)
	}
	if len(fixture.intakeService.signRequests) != 1 || fixture.intakeService.signRequests[0].ConfirmedFramework != "" {
		t.Errorf("sign requests = %+v, want one without a confirmed framework", fixture.intakeService.signRequests)
	}
}

// F1: the framework named in the question is the one the sign request confirms, not a fixed word.
func TestPipelineSignRequestNamesTheFrameworkThePersonWasShown(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{SignFramework: "python"}
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: "post to X"}

	_, _ = fixture.newServiceWithFrameworkCheck(changeService).RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	if len(fixture.intakeService.signRequests) != 1 || fixture.intakeService.signRequests[0].ConfirmedFramework != "python" {
		t.Errorf("sign requests = %+v, want the confirmed framework python", fixture.intakeService.signRequests)
	}
}

// N2: with no framework in config.json the sign question makes no claim about the login.
func TestPipelineSignQuestionMakesNoLoginClaimWithoutAConfigFramework(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.prompter.signAnswer = []string{sharedmodels.ConfirmAnswerNo}
	changeService := &testutil.FakeFrameworkChangeService{SignFramework: "python", SignNotFromLogin: true}
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: "post to X"}

	_, _ = fixture.newServiceWithFrameworkCheck(changeService).RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	if len(fixture.prompter.questions) != 1 || strings.Contains(fixture.prompter.questions[0].Why, "from your login") || !strings.HasPrefix(fixture.prompter.questions[0].Why, "Framework: python") {
		t.Errorf("questions = %+v, want a framework line without the login claim", fixture.prompter.questions)
	}
}
