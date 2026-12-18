package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// slice26RepairFakeService records what repair_spec asks the design service.
type slice26RepairFakeService struct {
	types.DesignService
	requests []types.SpecRepairRequest
	outcomes []designmodels.SpecRepairOutcome
	errors   []error
	calls    int
}

func (service *slice26RepairFakeService) RepairSpec(_ context.Context, request types.SpecRepairRequest, _ types.Prompter) (designmodels.SpecRepairOutcome, error) {
	service.calls++
	service.requests = append(service.requests, request)
	index := service.calls - 1
	var outcome designmodels.SpecRepairOutcome
	if index < len(service.outcomes) {
		outcome = service.outcomes[index]
	}
	var err error
	if index < len(service.errors) {
		err = service.errors[index]
	}
	return outcome, err
}

func (service *slice26RepairFakeService) ConfirmHandEditedSpec(context.Context, types.Prompter) (designmodels.SpecEditOutcome, error) {
	return designmodels.SpecEditOutcome{}, nil
}

// T2: the repair_spec tool schema accepts only a reason and the step-5 operations, and has no path.
func TestSlice26RepairSpecToolSchemaHasNoPathAndStrictOperations(t *testing.T) {
	fake := &slice26RepairFakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: fake, FrameworkChangeService: &testutil.FakeFrameworkChangeService{}, Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	var schemaText string
	found := false
	for _, definition := range toolbox.Definitions() {
		if definition.Function.Name == "repair_spec" {
			found = true
			schemaText = string(definition.Function.Parameters)
		}
	}
	if !found {
		t.Fatal("repair_spec is not registered")
	}
	if strings.Contains(schemaText, `"path"`) || strings.Contains(schemaText, "path:") {
		t.Errorf("repair_spec schema must have no path property: %s", schemaText)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(schemaText), &schema); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	if closed, isBool := schema["additionalProperties"].(bool); !isBool || closed {
		t.Errorf("expected a closed top-level schema")
	}
	properties := schema["properties"].(map[string]any)
	if _, hasReason := properties["reason"]; !hasReason {
		t.Errorf("expected reason in schema")
	}
	changes := properties["changes"].(map[string]any)
	item := changes["items"].(map[string]any)
	if closed, isBool := item["additionalProperties"].(bool); !isBool || closed {
		t.Errorf("expected closed change items")
	}
	ops := item["properties"].(map[string]any)["op"].(map[string]any)["enum"].([]any)
	if len(ops) != 6 {
		t.Errorf("expected six patch operations, got %v", ops)
	}

	badPath := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "repair_spec", Arguments: `{"path":"spec.yaml","reason":"x","changes":[{"op":"set","node":"a","field":"prompt","value":"x"}]}`}, &testutil.FakeQuestionPrompter{})
	if !badPath.IsError {
		t.Errorf("expected a path argument to be refused, got %+v", badPath)
	}
	badChangePath := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "repair_spec", Arguments: `{"reason":"x","changes":[{"op":"set","path":"spec.yaml","node":"a","field":"prompt","value":"x"}]}`}, &testutil.FakeQuestionPrompter{})
	if !badChangePath.IsError {
		t.Errorf("expected a path inside a change to be refused, got %+v", badChangePath)
	}
	good := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "repair_spec", Arguments: `{"reason":"fix retry","changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`}, &testutil.FakeQuestionPrompter{})
	if good.IsError || fake.calls != 1 || fake.requests[0].Reason != "fix retry" || !strings.Contains(string(fake.requests[0].PatchJSON), `"op":"set"`) {
		t.Errorf("expected the repair request passed to the design service, got %+v calls=%d req=%+v", good, fake.calls, fake.requests)
	}
}

// M07: repair_spec arguments and changes with trailing garbage are refused.
func TestSlice26RepairSpecRefusesTrailingGarbage(t *testing.T) {
	testCases := []struct {
		name      string
		arguments string
	}{
		{"trailing text after arguments", `{"reason":"fix","changes":[{"op":"set","node":"a","field":"prompt","value":"x"}]} trailing`},
		{"second object after arguments", `{"reason":"fix","changes":[{"op":"set","node":"a","field":"prompt","value":"x"}]}{"reason":"again"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &slice26RepairFakeService{}
			toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: fake, FrameworkChangeService: &testutil.FakeFrameworkChangeService{}, Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

			result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "repair_spec", Arguments: testCase.arguments}, &testutil.FakeQuestionPrompter{})

			if !result.IsError || fake.calls != 0 {
				t.Errorf("expected trailing garbage to be refused before the service call, got %+v calls=%d", result, fake.calls)
			}
		})
	}
}

// T2: repair_spec is a stage tool, so the framework check asks the person first.
func TestSlice26RepairSpecRunsTheFrameworkCheckFirst(t *testing.T) {
	changeService := &testutil.FakeFrameworkChangeService{CheckError: errors.New("framework mismatch")}
	fake := &slice26RepairFakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: fake, FrameworkChangeService: changeService, Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	prompter := &refusingPrompter{}
	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "repair_spec", Arguments: `{"reason":"fix","changes":[{"op":"set","node":"a","field":"prompt","value":"x"}]}`}, prompter)
	if !result.IsError || len(changeService.Prompters) != 1 || fake.calls != 0 {
		t.Errorf("expected the framework check before repair_spec, got result %+v prompters %d calls %d", result, len(changeService.Prompters), fake.calls)
	}
}

// T2: repair_spec may fail twice in a turn; the third call is refused by the agent loop.
func TestSlice26RepairSpecAtMostTwoTriesPerTurn(t *testing.T) {
	fake := &slice26RepairFakeService{errors: []error{errors.New("bad patch"), errors.New("bad patch"), errors.New("bad patch")}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: fake, FrameworkChangeService: &testutil.FakeFrameworkChangeService{}, Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Response: testutil.AssistantToolCall("c1", "repair_spec", `{"reason":"fix","changes":[{"op":"set","node":"a","field":"prompt","value":"x"}]}`)},
		{Response: testutil.AssistantToolCall("c2", "repair_spec", `{"reason":"fix","changes":[{"op":"set","node":"a","field":"prompt","value":"x"}]}`)},
		{Response: testutil.AssistantToolCall("c3", "repair_spec", `{"reason":"fix","changes":[{"op":"set","node":"a","field":"prompt","value":"x"}]}`)},
		{Response: testutil.AssistantText("stopped after two failures")},
	}}
	service := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger()})
	err := service.RunTurn(context.Background(), service.NewSession("m"), "fix it", &testutil.FakeQuestionPrompter{}, &recordingObserver{})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if fake.calls != 2 {
		t.Errorf("expected exactly two repair_spec tries in one turn, got %d", fake.calls)
	}
	lastTool := chatClient.Requests[len(chatClient.Requests)-1].Messages
	foundRefusal := false
	for _, message := range lastTool {
		if message.Role == "tool" && strings.Contains(message.Content, "failed twice in a row") {
			foundRefusal = true
		}
	}
	if !foundRefusal {
		t.Errorf("expected the third repair_spec call to be refused after two failures")
	}
}

// T3: one instruction everywhere: no forge update, no edit spec.yaml instruction; tool texts name repair_spec.
func TestSlice26OneInstructionEverywhere(t *testing.T) {
	fake := &slice26RepairFakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: fake, FrameworkChangeService: &testutil.FakeFrameworkChangeService{}, Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	descriptions := map[string]string{"FORGE.md template": assets.ForgeIndexHeaderTemplate, "system prompt": assets.AgentSystemPrompt}
	for _, definition := range toolbox.Definitions() {
		descriptions[definition.Function.Name] = definition.Function.Description
	}
	for name, text := range descriptions {
		if strings.Contains(text, "forge update") {
			t.Errorf("%s still mentions forge update", name)
		}
		for _, line := range strings.Split(text, "\n") {
			lower := strings.ToLower(line)
			if strings.Contains(lower, "edit") && strings.Contains(lower, "spec.yaml") && !strings.Contains(lower, "never") && !strings.Contains(lower, "not") {
				t.Errorf("%s tells the user to edit spec.yaml: %q", name, line)
			}
		}
	}
	for _, phrase := range []string{"Ask for changes in the chat", "Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`"} {
		if !strings.Contains(assets.ForgeIndexHeaderTemplate, phrase) {
			t.Errorf("FORGE.md template misses %q", phrase)
		}
	}
	for _, phrase := range []string{"repair_spec", "Never tell the user to edit `spec.yaml`", "Never start a new design for a small error"} {
		if !strings.Contains(assets.AgentSystemPrompt, phrase) {
			t.Errorf("system prompt misses %q", phrase)
		}
	}
	for _, toolName := range []string{"run_design", "lint_spec", "run_build"} {
		if !strings.Contains(descriptions[toolName], "repair_spec") {
			t.Errorf("%s description does not name repair_spec", toolName)
		}
	}
}

// slice26EditDesignService returns a scripted hand-edit outcome for run_build.
type slice26EditDesignService struct {
	types.DesignService
	outcome designmodels.SpecEditOutcome
	err     error
}

func (service *slice26EditDesignService) ConfirmHandEditedSpec(context.Context, types.Prompter) (designmodels.SpecEditOutcome, error) {
	return service.outcome, service.err
}

type slice26BuildFakePhaseService struct {
	types.PhaseService
	state *sharedmodels.ProjectState
}

func (service *slice26BuildFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return service.state, nil
}

type slice26RecordingBuildService struct{ calls int }

func (service *slice26RecordingBuildService) Build(context.Context) (buildmodels.BuildResult, error) {
	service.calls++
	return buildmodels.BuildResult{Status: buildmodels.BuildStatusBuilt}, nil
}

// T3: run_build stops and shows the hand-edit difference when no person confirmed the edited spec.
func TestSlice26RunBuildShowsHandEditDiffAndStopsWithoutConfirmation(t *testing.T) {
	buildService := &slice26RecordingBuildService{}
	designService := &slice26EditDesignService{outcome: designmodels.SpecEditOutcome{
		Changed: true, NeedsConfirmation: true, Diff: "The build needs one small change in the design:\n  - draft.prompt: old\n  + draft.prompt: new",
	}}
	phaseService := &slice26BuildFakePhaseService{state: &sharedmodels.ProjectState{Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
		sharedmodels.PhaseDesign: {Status: sharedmodels.PhaseStatusPassed},
	}}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		DesignService: designService, BuildService: buildService, PhaseService: phaseService,
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{}, Logger: testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_build"}, &testutil.FakeQuestionPrompter{})
	if result.IsError || buildService.calls != 0 || !strings.Contains(result.Text, "- draft.prompt: old") || !strings.Contains(result.Text, "changed by hand") {
		t.Errorf("expected the build to stop with the diff, got %+v calls=%d", result, buildService.calls)
	}
}
