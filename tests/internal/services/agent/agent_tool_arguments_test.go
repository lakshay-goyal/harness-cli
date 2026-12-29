package agent_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/services/design"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// countingFixLoopService counts how often verify ran.
type countingFixLoopService struct {
	types.FixLoopService
	calls int
}

func (service *countingFixLoopService) RunFixLoop(context.Context, types.FixLoopRequest) (types.FixLoopOutcome, error) {
	service.calls++
	return types.FixLoopOutcome{}, nil
}

// TD-3: an argument the tool does not have stops the call before the framework question and before any paid work.
func TestToolboxRefusesAnUnknownArgumentAndNamesTheKnownOnes(t *testing.T) {
	testCases := []struct {
		name      string
		toolName  string
		arguments string
		wantParts []string
	}{
		{name: "a tool without arguments", toolName: "run_verify", arguments: `{"layers":["L1"]}`,
			wantParts: []string{"run_verify has no argument named layers", "it takes no arguments", "Nothing was run"}},
		{name: "a misspelled name", toolName: "read_project_file", arguments: `{"path":"a.txt","start_line":450,"end_line":460}`,
			wantParts: []string{"has no argument named end_line, start_line", "it takes: limit, offset, path", "Nothing was run"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixLoop := &countingFixLoopService{}
			changeService := &testutil.FakeFrameworkChangeService{}
			toolbox := agent.NewToolbox(types.ToolboxDependencies{FixLoopService: fixLoop, FrameworkChangeService: changeService,
				Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

			result := toolbox.Run(context.Background(), types.ToolCall{Name: testCase.toolName, Arguments: testCase.arguments}, &testutil.FakeQuestionPrompter{})

			if !result.IsError || result.ExitCode != sharederrors.ExitCodeInvalidInput || result.ErrorCode != "agent_unknown_tool_argument" {
				t.Errorf("result = %+v, want the unknown argument refused", result)
			}
			assertHoldsAll(t, result.Text, testCase.wantParts...)
			if fixLoop.calls != 0 || len(changeService.Prompters) != 0 {
				t.Errorf("verify ran %d times and the framework was asked %d times, want nothing done", fixLoop.calls, len(changeService.Prompters))
			}
		})
	}
}

// An extra argument without a value changes nothing, and a refusal would only cost a turn. Go reads names without
// regard to upper and lower case, so such a name works too.
func TestToolboxLetsHarmlessExtraArgumentsThrough(t *testing.T) {
	for _, arguments := range []string{``, `{}`, `{"layers":null}`, `{"layers":false}`, `{"layers":""}`, `{"layers":[ ]}`, `{"layers":{}}`} {
		t.Run(arguments, func(t *testing.T) {
			fixLoop := &countingFixLoopService{}

			result := runVerifyWithArguments(t, fixLoop, arguments)

			if result.IsError || fixLoop.calls != 1 {
				t.Errorf("result = %+v calls = %d, want verify to run once", result, fixLoop.calls)
			}
		})
	}
	toolbox, _ := newFileToolbox(t)
	if result := toolbox.Run(context.Background(), types.ToolCall{Name: "read_project_file", Arguments: `{"Path":"FORGE.md"}`}, nil); strings.Contains(result.Text, "no argument") {
		t.Errorf("result = %+v, want the name Path read as path", result)
	}
}

// runVerifyWithArguments runs run_verify with the given raw arguments.
func runVerifyWithArguments(t *testing.T, fixLoop types.FixLoopService, arguments string) types.ToolResult {
	t.Helper()
	toolbox := agent.NewToolbox(types.ToolboxDependencies{FixLoopService: fixLoop, FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return toolbox.Run(context.Background(), types.ToolCall{Name: "run_verify", Arguments: arguments}, &testutil.FakeQuestionPrompter{})
}

// repairSpecDefinition returns what the model sees of repair_spec.
func repairSpecDefinition(t *testing.T) (string, json.RawMessage) {
	t.Helper()
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{})
	for _, definition := range toolbox.Definitions() {
		if definition.Function.Name == "repair_spec" {
			return definition.Function.Description, definition.Function.Parameters
		}
	}
	t.Fatal("there is no repair_spec tool")
	return "", nil
}

// TD-5: the description explains every operation, and its example is accepted by the real parser.
func TestRepairSpecDescriptionShowsHowToWriteAChange(t *testing.T) {
	description, _ := repairSpecDefinition(t)
	for _, operation := range []string{designmodels.PatchOpSet, designmodels.PatchOpRemove, designmodels.PatchOpAddNode,
		designmodels.PatchOpRemoveNode, designmodels.PatchOpAddEdge, designmodels.PatchOpRemoveEdge} {
		if !strings.Contains(description, "\n- "+operation+": ") {
			t.Errorf("the description has no line for %s:\n%s", operation, description)
		}
	}
	_, example, hasExample := strings.Cut(description, "Example: ")
	if !hasExample {
		t.Fatalf("the description has no example:\n%s", description)
	}
	designService := &slice26RepairFakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: designService, FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "repair_spec", Arguments: example}, &testutil.FakeQuestionPrompter{})

	if result.IsError || len(designService.requests) != 1 {
		t.Fatalf("result = %+v, want the example accepted", result)
	}
	patch, err := design.ParseSpecPatch(designService.requests[0].PatchJSON)
	if err != nil || len(patch.Changes) == 0 {
		t.Fatalf("patch = %+v err = %v, want the example parsed", patch, err)
	}
	spec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "save", Kind: "code", Settings: map[string]any{"path": "/old.md"}}}}
	if _, err := design.ApplySpecPatch(spec, patch); err != nil {
		t.Errorf("the example cannot be applied: %v", err)
	}
}

func TestEveryRepairSpecPropertyHasADescription(t *testing.T) {
	_, parameters := repairSpecDefinition(t)
	type property struct {
		Description string `json:"description"`
	}
	var schema struct {
		Properties struct {
			Reason  property `json:"reason"`
			Changes struct {
				Description string `json:"description"`
				Items       struct {
					Properties map[string]property `json:"properties"`
				} `json:"items"`
			} `json:"changes"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(parameters, &schema); err != nil {
		t.Fatalf("the schema is not JSON: %v", err)
	}
	if schema.Properties.Reason.Description == "" || schema.Properties.Changes.Description == "" {
		t.Error("reason and changes need a description")
	}
	if len(schema.Properties.Changes.Items.Properties) != 6 {
		t.Errorf("a change has %d properties, want 6", len(schema.Properties.Changes.Items.Properties))
	}
	for name, changeProperty := range schema.Properties.Changes.Items.Properties {
		if changeProperty.Description == "" {
			t.Errorf("%s has no description", name)
		}
	}
}

// A wrong field name is answered with the names that work, and node still takes a text or an object.
func TestRepairSpecNamesTheValidFieldsAndTakesANodeObject(t *testing.T) {
	designService := &slice26RepairFakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: designService, FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

	wrongName := toolbox.Run(context.Background(), types.ToolCall{Name: "repair_spec",
		Arguments: `{"reason":"fix","changes":[{"op":"set","node_id":"save","field":"model","value":"x"}]}`}, &testutil.FakeQuestionPrompter{})
	nodeObject := toolbox.Run(context.Background(), types.ToolCall{Name: "repair_spec",
		Arguments: `{"reason":"fix","changes":[{"op":"add_node","node":{"id":"save","kind":"code"}}]}`}, &testutil.FakeQuestionPrompter{})

	if !wrongName.IsError {
		t.Errorf("result = %+v, want the wrong field refused", wrongName)
	}
	assertHoldsAll(t, wrongName.Text, "node_id", design.PatchChangeFields)
	if nodeObject.IsError || designService.calls != 1 {
		t.Errorf("result = %+v calls = %d, want only the node object accepted", nodeObject, designService.calls)
	}
}

// The model has never seen Forge's own specs, so no tool may speak of their steps and numbers.
func TestNoToolDescriptionUsesForgeInternalNames(t *testing.T) {
	internalName := regexp.MustCompile(`(?i)\bstep-\d|\bS\d\d\b|L0-\d`)
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{})
	for _, definition := range toolbox.Definitions() {
		for _, text := range []string{definition.Function.Description, string(definition.Function.Parameters)} {
			if found := internalName.FindString(text); found != "" {
				t.Errorf("%s speaks of %q", definition.Function.Name, found)
			}
		}
	}
}

// show_spec returns the whole spec, and a simulation does not stub everything: the texts must say so.
func TestToolDescriptionsSayWhatIsTrue(t *testing.T) {
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{})
	for _, definition := range toolbox.Definitions() {
		description := definition.Function.Description
		if definition.Function.Name == "show_spec" && strings.Contains(description, "summary") {
			t.Errorf("show_spec returns the whole spec, not a summary: %s", description)
		}
		if definition.Function.Name == "run_simulation" && (strings.Contains(description, "Every outside send") || !strings.Contains(description, "connectors and blocks")) {
			t.Errorf("run_simulation must say which sends are stubbed: %s", description)
		}
	}
	if strings.Contains(assets.AgentSystemPrompt, "every outside send") || !strings.Contains(assets.AgentSystemPrompt, "connectors and blocks are stubbed") {
		t.Error("the system prompt must say which sends a simulation stubs")
	}
}

// A call refused for its arguments never ran, so the corrected call runs for every tool, also after the same mistake
// twice. The same wrong call is still refused, and so is every call after four errors in a row.
func TestACorrectedCallRunsAfterItsArgumentsWereRefusedTwice(t *testing.T) {
	testCases := []struct {
		name          string
		arguments     []string // of one run_verify call per model answer
		wantVerifyRan int
		wantLastText  string
	}{
		{name: "an unknown argument twice, then none", arguments: []string{`{"layers":["L1"]}`, `{"layers":["L1"]}`, `{}`}, wantVerifyRan: 1},
		{name: "the same unknown argument again", arguments: []string{`{"layers":["L1"]}`, `{"layers":["L1"]}`, `{"layers": ["L1"]}`},
			wantLastText: "not run: run_verify failed twice in a row"},
		{name: "four refusals in a row", arguments: []string{`{"a":1}`, `{"b":1}`, `{"c":1}`, `{"d":1}`, `{}`},
			wantLastText: "not run: run_verify failed 4 times in a row"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixLoop := &countingFixLoopService{}
			toolbox := agent.NewToolbox(types.ToolboxDependencies{FixLoopService: fixLoop, FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
				Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
			script := []testutil.ScriptedChatCall{}
			for index, arguments := range testCase.arguments {
				script = append(script, toolCallAnswer("call_"+strconv.Itoa(index+1), "run_verify", arguments))
			}
			script = append(script, testutil.ScriptedChatCall{Response: testutil.AssistantText("done")})
			service := agent.NewAgentService(types.AgentDependencies{ChatClient: &testutil.FakeChatClient{Script: script}, Tools: toolbox, Logger: testutil.DiscardLogger()})
			session := service.NewSession("m")

			err := service.RunTurn(context.Background(), session, "verify it", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			results := toolResultTexts(session)
			if err != nil || len(results) != len(testCase.arguments) || fixLoop.calls != testCase.wantVerifyRan {
				t.Fatalf("error = %v, verify ran %d times, want %d; tool results = %q", err, fixLoop.calls, testCase.wantVerifyRan, results)
			}
			if lastResult := results[len(results)-1]; !strings.HasPrefix(lastResult, testCase.wantLastText) {
				t.Errorf("last tool result = %q, want it to start with %q", lastResult, testCase.wantLastText)
			}
		})
	}
}
