package agent_test

import (
	"context"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// frameworkIntentService returns a contract for one framework.
type frameworkIntentService struct {
	types.IntentService
	framework string
}

func (service frameworkIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return &intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: service.framework, Hosting: sharedmodels.HostingThisComputer}}, nil
}

// notRunBuildService builds a product that could not run, and says so with the real build's error.
type notRunBuildService struct{ calls int }

func (service *notRunBuildService) Build(context.Context) (buildmodels.BuildResult, error) {
	service.calls++
	return buildmodels.BuildResult{Export: buildmodels.FrameworkExport{Framework: "crewai", Exported: true, BuiltNotRun: true}},
		builderrors.NewErrBuiltNotRun("crewai", "exports/crewai/.venv", "python_environment.crewai", "its packages are not installed")
}

// buildOrderPhaseService answers CurrentState with a project whose design phase is passed.
type buildOrderPhaseService struct {
	types.PhaseService
	state *sharedmodels.ProjectState
}

func (service buildOrderPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return service.state, nil
}

// designPassedState is a project whose design passed, so build may start.
func designPassedState() *sharedmodels.ProjectState {
	return &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Phases:        map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{sharedmodels.PhaseDesign: {Status: sharedmodels.PhaseStatusPassed}},
	}
}

// designNotPassedState is a project whose design is still pending.
func designNotPassedState() *sharedmodels.ProjectState {
	return &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Phases:        map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{sharedmodels.PhaseDesign: {Status: sharedmodels.PhaseStatusPending}},
	}
}

// Behaviour 7: the chat's run_research looks for the Python first. Without one, nothing is wiped, started or paid.
func TestRunResearchToolWithoutAFittingPythonStartsNothing(t *testing.T) {
	log := &researchCallLog{}
	pythonGuard := &testutil.FakeProductEnvironmentService{GuardError: sharederrors.NewErrFrameworkRuntimeMissing("langgraph", "no Python was found", "uv python install 3.12")}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService: &fakeResearchPhaseService{log: log}, ResearchFacetService: &fakeResearchFacetService{log: log},
		IntentService: frameworkIntentService{framework: "langgraph"}, ProductPythonGuard: pythonGuard,
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		ResearchRepository:     researchrepositories.NewResearchRepository(storage.NewMemoryFileStore()), Logger: testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}

	result := runResearchTool(toolbox, `{"from_scratch":true}`, prompter)

	if !result.IsError || !strings.Contains(result.Text, "uv python install 3.12") {
		t.Errorf("result = %+v, want the install command", result)
	}
	if len(log.calls) != 0 {
		t.Errorf("calls = %v, want none", log.calls)
	}
	if len(pythonGuard.GuardPrompters) != 1 || pythonGuard.GuardPrompters[0] != types.Prompter(prompter) {
		t.Errorf("asked with %v, want the chat's prompter once", pythonGuard.GuardPrompters)
	}
}

// A framework that does not run on Python needs no Python.
func TestRunResearchToolLooksForNoPythonForTypeScript(t *testing.T) {
	log := &researchCallLog{}
	pythonGuard := &testutil.FakeProductEnvironmentService{GuardError: sharederrors.NewErrFrameworkRuntimeMissing("typescript", "not asked", "nothing")}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:  &fakeResearchPhaseService{log: log, startError: sharederrors.NewErrInvalidInput("phase", "stop here")},
		IntentService: frameworkIntentService{framework: "typescript"}, ProductPythonGuard: pythonGuard, Logger: testutil.DiscardLogger(),
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

	runResearchTool(toolbox, `{}`, &testutil.FakeQuestionPrompter{})

	if len(pythonGuard.GuardFrameworks) != 0 || len(log.calls) != 1 {
		t.Errorf("asked = %v, calls = %v; want no lookup and the phase started", pythonGuard.GuardFrameworks, log.calls)
	}
}

// Behaviours 3 and 6: run_build asks the person in the chat, and its result tells the model the product never ran.
func TestRunBuildToolAsksInTheChatAndReportsBuiltNotRun(t *testing.T) {
	environmentService := &testutil.FakeProductEnvironmentService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:  buildOrderPhaseService{state: designPassedState()},
		IntentService: frameworkIntentService{framework: "crewai"}, BuildService: &notRunBuildService{},
		ProductEnvironmentService: environmentService, Logger: testutil.DiscardLogger(),
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	prompter := &testutil.FakeQuestionPrompter{}

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_build"}, prompter)

	if result.IsError || !strings.Contains(result.Text, `"built_not_run"`) {
		t.Errorf("result = %+v, want built_not_run in it", result)
	}
	if !strings.Contains(result.Text, "python_environment.crewai") {
		t.Errorf("result = %q, want how to allow the install", result.Text)
	}
	if len(environmentService.Prompters) != 1 || environmentService.Prompters[0] != types.Prompter(prompter) {
		t.Errorf("asked with %v, want the chat's prompter once", environmentService.Prompters)
	}
	if !strings.Contains(assets.AgentSystemPrompt, `say "built, not run", never "done"`) {
		t.Errorf("the system prompt must tell the model what built_not_run means")
	}
}

// Without a Python the paid build is not started from the chat.
func TestRunBuildToolWithoutAFittingPythonBuildsNothing(t *testing.T) {
	buildService := &notRunBuildService{}
	missingError := sharederrors.NewErrFrameworkRuntimeMissing("crewai", "no Python was found", "uv python install 3.12")
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:  buildOrderPhaseService{state: designPassedState()},
		IntentService: frameworkIntentService{framework: "crewai"}, BuildService: buildService,
		ProductEnvironmentService: &testutil.FakeProductEnvironmentService{Error: missingError}, Logger: testutil.DiscardLogger(),
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_build"}, &testutil.FakeQuestionPrompter{})

	if !result.IsError || !strings.Contains(result.Text, "uv python install 3.12") || buildService.calls != 0 {
		t.Errorf("result = %+v after %d builds, want the install command and no build", result, buildService.calls)
	}
}

// F11 (D115): run_build before the design passed stops with the phase-out-of-order error before anybody is asked
// or packages are installed.
func TestRunBuildToolRefusesBeforeAskingWhenBuildCannotStart(t *testing.T) {
	environmentService := &testutil.FakeProductEnvironmentService{}
	buildService := &notRunBuildService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:  buildOrderPhaseService{state: designNotPassedState()},
		IntentService: frameworkIntentService{framework: "crewai"}, BuildService: buildService,
		ProductEnvironmentService: environmentService, Logger: testutil.DiscardLogger(),
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_build"}, &testutil.FakeQuestionPrompter{})

	if !result.IsError || !strings.Contains(result.Text, "phase") || !strings.Contains(result.Text, "design") {
		t.Errorf("result = %+v, want the phase-out-of-order error naming design", result)
	}
	if len(environmentService.Prompters) != 0 || buildService.calls != 0 {
		t.Errorf("asked %d times and built %d times; want neither", len(environmentService.Prompters), buildService.calls)
	}
}

// The framework check comes first in the chat: a config.json that names another framework stops before the Python is
// looked up, before anybody is asked to install packages, and before research or a build starts.
func TestStageToolsCheckTheFrameworkBeforeThePython(t *testing.T) {
	for _, toolName := range []string{"run_research", "run_build"} {
		log := &researchCallLog{}
		pythonGuard := &testutil.FakeProductEnvironmentService{}
		environmentService := &testutil.FakeProductEnvironmentService{}
		buildService := &notRunBuildService{}
		toolbox := agent.NewToolbox(types.ToolboxDependencies{
			PhaseService: &fakeResearchPhaseService{log: log}, ResearchFacetService: &fakeResearchFacetService{log: log},
			IntentService: frameworkIntentService{framework: "crewai"}, ProductPythonGuard: pythonGuard, BuildService: buildService,
			ProductEnvironmentService: environmentService, Logger: testutil.DiscardLogger(),
			FrameworkChangeService: &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("langgraph", "crewai")},
		}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

		result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: toolName}, &testutil.FakeQuestionPrompter{})

		if !result.IsError || len(pythonGuard.GuardFrameworks) != 0 || len(environmentService.Frameworks) != 0 || len(log.calls) != 0 || buildService.calls != 0 {
			t.Errorf("%s: result = %+v, guard %v, environment %v, research %v, builds %d; want only the mismatch",
				toolName, result, pythonGuard.GuardFrameworks, environmentService.Frameworks, log.calls, buildService.calls)
		}
	}
}

// n8nBuiltBuildService returns a direct n8n build whose import check has not run.
type n8nBuiltBuildService struct{}

func (n8nBuiltBuildService) Build(context.Context) (buildmodels.BuildResult, error) {
	return buildmodels.BuildResult{
		Workflow: "news-email", Status: buildmodels.BuildStatusBuilt, GateApproved: true,
		Export: buildmodels.FrameworkExport{Framework: "n8n", Exported: true, Directory: "exports/n8n", Files: 4},
	}, nil
}

// R7 (slice 19 review): run_build output for an unchecked n8n product never says tested.
func TestRunBuildToolN8nOutputNeverSaysTested(t *testing.T) {
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:  buildOrderPhaseService{state: designPassedState()},
		IntentService: frameworkIntentService{framework: "n8n"}, BuildService: n8nBuiltBuildService{},
		ProductEnvironmentService: &testutil.FakeProductEnvironmentService{}, Logger: testutil.DiscardLogger(),
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_build"}, &testutil.FakeQuestionPrompter{})
	if result.IsError {
		t.Fatalf("run_build failed: %+v", result)
	}
	if !strings.Contains(result.Text, `"framework": "n8n"`) || strings.Contains(result.Text, `"test_status"`) || strings.Contains(result.Text, `"tested"`) {
		t.Errorf("run_build n8n output must omit tested status, got %s", result.Text)
	}
}
