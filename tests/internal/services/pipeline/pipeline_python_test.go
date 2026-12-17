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

// newPythonPipelineFixture is a project whose signed contract names crewai and whose phases passed up to lastPassed.
func newPythonPipelineFixture(t *testing.T, lastPassed sharedmodels.ProjectPhase) *pipelineTestFixture {
	t.Helper()
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(lastPassed))
	fixture.intentService.intent = pipelineSignedIntent()
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	return fixture
}

// runWithPython runs the pipeline with the given finder and environment service.
func (fixture *pipelineTestFixture) runWithPython(mode pipelinemodels.PipelineMode, finder types.PythonFinder, environmentService types.ProductEnvironmentService) error {
	dependencies := fixture.dependencies()
	dependencies.PythonFinder = finder
	dependencies.ProductEnvironmentService = environmentService
	service := pipeline.NewPipelineService(dependencies, types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})
	_, err := service.RunPipeline(context.Background(), pipelinemodels.PipelineRequest{Mode: mode}, fixture.prompter, fixture.sink)
	return err
}

// Behaviour 7: without a fitting Python, forge research throws no saved facet away and marks no later phase stale.
func TestPipelineResearchWithoutAFittingPythonChangesNothing(t *testing.T) {
	fixture := newPythonPipelineFixture(t, sharedmodels.PhaseBuild)
	finder := &testutil.FakePythonFinder{Error: sharederrors.NewErrFrameworkRuntimeMissing("crewai", "no Python was found", "uv python install 3.12")}

	err := fixture.runWithPython(pipelinemodels.PipelineModeResearch, finder, nil)

	if !errors.Is(err, finder.Error) || !strings.Contains(err.Error(), "uv python install 3.12") {
		t.Errorf("err = %v, want the finder's error with the install command", err)
	}
	for _, call := range fixture.calls {
		if strings.HasPrefix(call, "StartPhase") || call == "ResetFacets" || call == "RunFacets" {
			t.Errorf("%s must not be reached without a Python", call)
		}
	}
	if len(finder.Asked) != 1 || finder.Asked[0] != "crewai" {
		t.Errorf("asked for %v, want crewai once", finder.Asked)
	}
}

// Behaviour 3: the pipeline asks its own person before the build. Behaviour 6: the last line never calls an unrun
// product finished without saying so.
func TestPipelineAsksBeforeTheBuildAndSaysBuiltNotRun(t *testing.T) {
	fixture := newPythonPipelineFixture(t, sharedmodels.PhaseDesign)
	fixture.buildService.builtNotRun = true
	environmentService := &testutil.FakeProductEnvironmentService{OnPrepare: func() { fixture.record("PrepareProductEnvironment") }}

	err := fixture.runWithPython(pipelinemodels.PipelineModeResume, nil, environmentService)

	if err != nil {
		t.Fatalf("expected the pipeline to go on, got %v", err)
	}
	prepareIndex, buildIndex := pipelineCallIndex(fixture.calls, "PrepareProductEnvironment"), pipelineCallIndex(fixture.calls, "Build")
	if prepareIndex < 0 || prepareIndex > buildIndex {
		t.Errorf("calls = %v, want the environment before the build", fixture.calls)
	}
	if len(environmentService.Prompters) != 1 || environmentService.Prompters[0] != types.Prompter(fixture.prompter) {
		t.Errorf("asked with %v, want the run's prompter once", environmentService.Prompters)
	}
	finishedEvents := pipelineFinishedEvents(t, fixture.sink.Events)
	if len(finishedEvents) != 1 || !strings.Contains(finishedEvents[0].Hint, "built, not run") {
		t.Errorf("finished events = %+v, want the hint to say built, not run", finishedEvents)
	}
}

// An environment that cannot be made stops the pipeline before the paid build.
func TestPipelineStopsBeforeTheBuildWhenTheEnvironmentFails(t *testing.T) {
	fixture := newPythonPipelineFixture(t, sharedmodels.PhaseDesign)
	installError := errors.New("stand-in for ErrPythonEnvironmentFailed")

	err := fixture.runWithPython(pipelinemodels.PipelineModeResume, nil, &testutil.FakeProductEnvironmentService{Error: installError})

	if !errors.Is(err, installError) || pipelineCallsContain(fixture.calls, "Build") {
		t.Errorf("err = %v, calls = %v; want the install error and no build", err, fixture.calls)
	}
}
