package pipeline_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	pipeline "harness_cli/internal/services/pipeline"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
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

// runWithPython runs the pipeline with the given guard and environment service.
func (fixture *pipelineTestFixture) runWithPython(mode pipelinemodels.PipelineMode, pythonGuard types.ProductPythonGuard, environmentService types.ProductEnvironmentService) error {
	return fixture.runWithPythonAndFramework(mode, pythonGuard, environmentService, &testutil.FakeFrameworkChangeService{SignFramework: "crewai"})
}

// runWithPythonAndFramework is runWithPython with its own framework check.
func (fixture *pipelineTestFixture) runWithPythonAndFramework(mode pipelinemodels.PipelineMode, pythonGuard types.ProductPythonGuard,
	environmentService types.ProductEnvironmentService, changeService types.FrameworkChangeService) error {
	dependencies := fixture.dependencies()
	dependencies.FrameworkChangeService = changeService
	dependencies.ProductPythonGuard = pythonGuard
	dependencies.ProductEnvironmentService = environmentService
	service := pipeline.NewPipelineService(dependencies, types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})
	_, err := service.RunPipeline(context.Background(), pipelinemodels.PipelineRequest{Mode: mode}, fixture.prompter, fixture.sink)
	return err
}

// Behaviour 7: without a fitting Python, forge research throws no saved facet away and marks no later phase stale.
func TestPipelineResearchWithoutAFittingPythonChangesNothing(t *testing.T) {
	fixture := newPythonPipelineFixture(t, sharedmodels.PhaseBuild)
	pythonGuard := &testutil.FakeProductEnvironmentService{GuardError: sharederrors.NewErrFrameworkRuntimeMissing("crewai", "no Python was found", "uv python install 3.12")}

	err := fixture.runWithPython(pipelinemodels.PipelineModeResearch, pythonGuard, nil)

	if !errors.Is(err, pythonGuard.GuardError) || !strings.Contains(err.Error(), "uv python install 3.12") {
		t.Errorf("err = %v, want the guard's error with the install command", err)
	}
	for _, call := range fixture.calls {
		if strings.HasPrefix(call, "StartPhase") || call == "ResetFacets" || call == "RunFacets" {
			t.Errorf("%s must not be reached without a Python", call)
		}
	}
	if len(pythonGuard.GuardFrameworks) != 1 || pythonGuard.GuardFrameworks[0] != "crewai" || pythonGuard.GuardPrompters[0] != types.Prompter(fixture.prompter) {
		t.Errorf("asked for %v with %v, want crewai once with the run's prompter", pythonGuard.GuardFrameworks, pythonGuard.GuardPrompters)
	}
}

// Behaviour 3: the pipeline asks its own person before the build. D71: a product that was built but not run ends the
// pipeline at the build; verify and simulate do not start and nothing says finished.
func TestPipelineAsksBeforeTheBuildAndStopsWhenBuiltNotRun(t *testing.T) {
	fixture := newPythonPipelineFixture(t, sharedmodels.PhaseDesign)
	fixture.buildService.notRunError = builderrors.NewErrBuiltNotRun("crewai", "exports/crewai/.venv", "python_environment.crewai", "its packages are not installed")
	environmentService := &testutil.FakeProductEnvironmentService{OnPrepare: func() { fixture.record("PrepareProductEnvironment") }}

	err := fixture.runWithPython(pipelinemodels.PipelineModeResume, nil, environmentService)

	if !errors.Is(err, fixture.buildService.notRunError) || !strings.Contains(err.Error(), "built, not run") {
		t.Fatalf("err = %v, want built, not run", err)
	}
	prepareIndex, buildIndex := pipelineCallIndex(fixture.calls, "PrepareProductEnvironment"), pipelineCallIndex(fixture.calls, "Build")
	if prepareIndex < 0 || prepareIndex > buildIndex {
		t.Errorf("calls = %v, want the environment before the build", fixture.calls)
	}
	if len(environmentService.Prompters) != 1 || environmentService.Prompters[0] != types.Prompter(fixture.prompter) {
		t.Errorf("asked with %v, want the run's prompter once", environmentService.Prompters)
	}
	if buildIndex != len(fixture.calls)-1 || len(pipelineFinishedEvents(t, fixture.sink.Events)) != 0 {
		t.Errorf("calls = %v, want nothing after the build and no finished event", fixture.calls)
	}
}

// The framework check comes before the Python check, also when config.json changes while the pipeline is already
// running: no Python is looked up and no package is installed for the wrong framework.
func TestPipelineStepsCheckTheFrameworkBeforeThePython(t *testing.T) {
	for _, testCase := range []struct {
		lastPassed sharedmodels.ProjectPhase
		mode       pipelinemodels.PipelineMode
	}{{sharedmodels.PhaseIntake, pipelinemodels.PipelineModeResearch}, {sharedmodels.PhaseDesign, pipelinemodels.PipelineModeResume}} {
		fixture := newPythonPipelineFixture(t, testCase.lastPassed)
		mismatch := sharederrors.NewErrFrameworkMismatch("langgraph", "crewai")
		pythonGuard, environmentService := &testutil.FakeProductEnvironmentService{}, &testutil.FakeProductEnvironmentService{}
		changeService := &testutil.FakeFrameworkChangeService{PassingChecks: 1, CheckError: mismatch}

		err := fixture.runWithPythonAndFramework(testCase.mode, pythonGuard, environmentService, changeService)

		if !errors.Is(err, mismatch) || len(pythonGuard.GuardFrameworks) != 0 || len(environmentService.Frameworks) != 0 {
			t.Errorf("after %s: err = %v, guard %v, environment %v; want only the mismatch", testCase.lastPassed, err, pythonGuard.GuardFrameworks, environmentService.Frameworks)
		}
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
