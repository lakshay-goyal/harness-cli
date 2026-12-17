package verify_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/services/shared"
	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// agentEvalPort is a local copy of the method set of S54's AgentEvalRunner port (D20).
type agentEvalPort interface {
	RunAgentEval(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode, runID string, caseID string, caseInput json.RawMessage) error
}

// The runner must satisfy the port without S54's types.
var _ agentEvalPort = (*verify.AgentSDKEvalRunner)(nil)

const (
	agentEvalTestRunID   = "agent-eval-9f2c41aa07be-triage-c1"
	agentEvalTestCaseID  = "c1"
	agentEvalTestCaseRaw = `{"ticket":"printer on fire"}`
)

// agentEvalTestTime is the time of the first scripted event.
var agentEvalTestTime = time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC)

// agentEvalScript says what the fake node process does.
type agentEvalScript struct {
	exitCode       int
	stdout         string // replaces the default summary line when set
	events         []types.Event
	rawEventsFile  string // written instead of events when set
	skipEventsFile bool
	workspaceFiles map[string]string // path under workspace/ -> content
	workspaceDirs  []string
	runnerError    error
	cancelContext  context.CancelFunc
	hasStructured  bool
}

// agentEvalFakeNodeRunner is a NodeRunner that records requests and plays an agentEvalScript.
type agentEvalFakeNodeRunner struct {
	script   agentEvalScript
	requests []types.NodeRunRequest
}

// Run records the request, writes the scripted files and answers like the generated project would.
func (runner *agentEvalFakeNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	if runner.script.cancelContext != nil {
		runner.script.cancelContext()
		return types.NodeRunResult{}, ctx.Err()
	}
	if runner.script.runnerError != nil {
		return types.NodeRunResult{}, runner.script.runnerError
	}
	runner.writeScriptedFiles(request)
	stdout := runner.script.stdout
	if stdout == "" {
		stdout = agentEvalSummaryLine(runner.script.hasStructured)
	}
	return types.NodeRunResult{ExitCode: runner.script.exitCode, Stdout: []byte(stdout)}, nil
}

// CheckVersion is not used by the eval runner.
func (runner *agentEvalFakeNodeRunner) CheckVersion(ctx context.Context) (string, error) {
	return "v22.18.0", nil
}

// writeScriptedFiles writes agent_events.jsonl under FORGE_DIR and files under workspace/.
func (runner *agentEvalFakeNodeRunner) writeScriptedFiles(request types.NodeRunRequest) {
	for _, variable := range request.Environment {
		forgeDirectory, found := strings.CutPrefix(variable, "FORGE_DIR=")
		if !found || runner.script.skipEventsFile {
			continue
		}
		eventsDirectory := filepath.Join(forgeDirectory, "runs", agentEvalTestRunID)
		_ = os.MkdirAll(eventsDirectory, 0o755)
		_ = os.WriteFile(filepath.Join(eventsDirectory, "agent_events.jsonl"), []byte(runner.eventsFileText()), 0o644)
	}
	for relativePath, content := range runner.script.workspaceFiles {
		filePath := filepath.Join(request.Directory, "workspace", filepath.FromSlash(relativePath))
		_ = os.MkdirAll(filepath.Dir(filePath), 0o755)
		_ = os.WriteFile(filePath, []byte(content), 0o644)
	}
	for _, relativeDirectory := range runner.script.workspaceDirs {
		_ = os.MkdirAll(filepath.Join(request.Directory, "workspace", relativeDirectory), 0o755)
	}
}

// eventsFileText is the scripted agent_events.jsonl.
func (runner *agentEvalFakeNodeRunner) eventsFileText() string {
	if runner.script.rawEventsFile != "" {
		return runner.script.rawEventsFile
	}
	text := ""
	for _, event := range runner.script.events {
		line, _ := json.Marshal(event) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
		text += string(line) + "\n"
	}
	return text
}

// agentEvalSummaryLine is the AgentRunSummary line the generated project prints.
func agentEvalSummaryLine(hasStructured bool) string {
	structured := ""
	if hasStructured {
		structured = `"structured_output":{"category":"hardware"},`
	}
	return `{"schema_version":1,"run_id":"` + agentEvalTestRunID + `","status":"succeeded","stop_reason":"completed","session_id":"s1","tool_calls":1,"denied_tool_calls":0,` + structured + `"usage":{"input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0},"spec_hash":"x","version":"spec-x"}` + "\n"
}

// agentEvalMakeEvent builds one scripted S07 event.
func agentEvalMakeEvent(eventType string, secondsAfterStart int, data any) types.Event {
	encoded, _ := json.Marshal(data) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	return types.Event{
		At:            agentEvalTestTime.Add(time.Duration(secondsAfterStart) * time.Second),
		RunID:         agentEvalTestRunID,
		Type:          eventType,
		Data:          encoded,
		SchemaVersion: 1,
	}
}

// agentEvalDefaultEvents is a normal run: run_started, usage, tool_call, tool_result, assistant_text, gate_decision, run_finished.
func agentEvalDefaultEvents() []types.Event {
	return []types.Event{
		agentEvalMakeEvent(eventadapters.EventTypeRunStarted, 0, types.RunStartedData{ProfileName: "agent-sdk:triage", Model: "m"}),
		agentEvalMakeEvent(eventadapters.EventTypeToolCall, 1, types.ToolCallData{ToolUseID: "t1", ToolName: "Read", Input: json.RawMessage(`{"file_path":"a.md"}`)}),
		agentEvalMakeEvent(eventadapters.EventTypeGateDecision, 1, types.GateDecisionData{ToolName: "Read", Decision: "allow"}),
		agentEvalMakeEvent(eventadapters.EventTypeToolResult, 2, types.ToolResultData{ToolUseID: "t1", Text: "ok"}),
		agentEvalMakeEvent(eventadapters.EventTypeAssistantText, 3, types.AssistantTextData{Text: "done"}),
		agentEvalMakeEvent(eventadapters.EventTypeUsage, 4, types.UsageData{}),
		agentEvalMakeEvent(eventadapters.EventTypeRunFinished, 5, types.RunFinishedData{ProfileName: "agent-sdk:triage", SessionID: "s1", StopReason: "completed", NumTurns: 2}),
	}
}

// agentEvalTriageSpec is a five-node spec; node triage is the agent under test (E45: it has retry and on_fail).
func agentEvalTriageSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "ticket-flow", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Triage": {Type: "object", Required: []string{"category"}, Properties: map[string]designmodels.JSONSchemaSubset{"category": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch", Kind: designmodels.NodeKindAction, Uses: "mcp:desk/get", Effects: designmodels.NodeEffectRead},
			agentEvalTriageNode(),
			{ID: "shape", Kind: designmodels.NodeKindTransform},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", Timeout: "1h"}},
		},
		Edges: [][2]string{{"start", "fetch"}, {"fetch", "triage"}, {"triage", "shape"}, {"shape", "approve"}},
	}
}

// agentEvalTriageNode is the agent node: effects read, schema Triage, with retry, on_fail and a binding to another node.
func agentEvalTriageNode() designmodels.SpecNode {
	return designmodels.SpecNode{
		ID: "triage", Kind: designmodels.NodeKindAgent, Prompt: "Triage the ticket.", Effects: designmodels.NodeEffectRead,
		Tools: []string{"Read", "mcp:desk/get"}, StepCap: 5, Out: designmodels.NodeOutput{Schema: "Triage"},
		In:     map[string]string{"ticket": "fetch.out"},
		Retry:  &designmodels.RetryPolicy{On: []string{"429"}, Max: 2},
		OnFail: "stop",
	}
}

// agentEvalEnvironment is one runner with its fakes and folders.
type agentEvalEnvironment struct {
	runner       *verify.AgentSDKEvalRunner
	dependencies types.AgentSDKEvalRunnerDependencies
	nodeRunner   *agentEvalFakeNodeRunner
	eventStore   types.FileStore
	eventRepo    types.EventRepository
	projectStore types.FileStore
	sandboxRoot  string
}

// agentEvalDefaultDependencies returns a complete dependency set on temp folders and fakes.
func agentEvalDefaultDependencies(t *testing.T, script agentEvalScript) (types.AgentSDKEvalRunnerDependencies, *agentEvalFakeNodeRunner, types.FileStore) {
	t.Helper()

	root := t.TempDir()
	nodeRunner := &agentEvalFakeNodeRunner{script: script}
	eventStore := storage.NewMemoryFileStore()
	return types.AgentSDKEvalRunnerDependencies{
		TemplateFiles:       agentSDKSmallTemplates(),
		HashSpec:            typeScriptTargetFixedHash,
		NodeRunner:          nodeRunner,
		EventRepository:     sharedrepositories.NewEventRepository(eventStore),
		ProjectFileStore:    storage.NewMemoryFileStore(),
		SandboxDirectory:    filepath.Join(root, "sandbox", "agent-eval"),
		FixturesDirectory:   filepath.Join(root, "fixtures"),
		SDKModulesDirectory: filepath.Join(root, "node_modules"),
		LoginService:        testutil.LoggedInLoginService(),
		RunCostService:      shared.NewRunCostService(testutil.NewCostServiceWithPrices(t, agentEvalPrices())),
	}, nodeRunner, eventStore
}

// newAgentEvalEnvironment builds the runner on the default dependencies.
func newAgentEvalEnvironment(t *testing.T, script agentEvalScript) *agentEvalEnvironment {
	t.Helper()

	dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, script)
	return newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)
}

// newAgentEvalEnvironmentFrom builds the runner on given dependencies.
func newAgentEvalEnvironmentFrom(t *testing.T, dependencies types.AgentSDKEvalRunnerDependencies, nodeRunner *agentEvalFakeNodeRunner, eventStore types.FileStore) *agentEvalEnvironment {
	t.Helper()

	runner, err := verify.NewAgentSDKEvalRunner(dependencies)
	if err != nil {
		t.Fatalf("could not build the eval runner: %v", err)
	}
	return &agentEvalEnvironment{
		runner: runner, dependencies: dependencies, nodeRunner: nodeRunner, eventStore: eventStore,
		eventRepo: sharedrepositories.NewEventRepository(eventStore), projectStore: dependencies.ProjectFileStore, sandboxRoot: dependencies.SandboxDirectory,
	}
}

// run runs the triage agent on case c1 with the default input.
func (environment *agentEvalEnvironment) run(ctx context.Context, node designmodels.SpecNode) error {
	return environment.runner.RunAgentEval(ctx, agentEvalTriageSpec(), node, agentEvalTestRunID, agentEvalTestCaseID, json.RawMessage(agentEvalTestCaseRaw))
}

// sandbox is the folder of the default run.
func (environment *agentEvalEnvironment) sandbox() string {
	return filepath.Join(environment.sandboxRoot, agentEvalTestRunID)
}

// appendedEvents lists the events the runner appended.
func (environment *agentEvalEnvironment) appendedEvents(t *testing.T) []types.Event {
	t.Helper()

	events, err := environment.eventRepo.ListEvents()
	if err != nil {
		t.Fatalf("could not list events: %v", err)
	}
	return events
}

// agentEvalEventTypes returns the type of every event.
func agentEvalEventTypes(events []types.Event) []string {
	eventTypes := []string{}
	for _, event := range events {
		eventTypes = append(eventTypes, event.Type)
	}
	return eventTypes
}

// agentEvalExpectRunFailed fails the test unless err is ErrAgentEvalRunFailed (exit 9) for the default run id.
func agentEvalExpectRunFailed(t *testing.T, err error) *verifyerrors.ErrAgentEvalRunFailed {
	t.Helper()

	var failedError *verifyerrors.ErrAgentEvalRunFailed
	if !errors.As(err, &failedError) {
		t.Fatalf("expected ErrAgentEvalRunFailed, got %v", err)
	}
	if failedError.RunID != agentEvalTestRunID || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("expected run id %q and exit 9, got %q and %d", agentEvalTestRunID, failedError.RunID, sharederrors.ExitCodeFor(err))
	}
	return failedError
}

// T39 (R31): each missing dependency is ErrAgentEvalMisconfigured naming the first one, in field order.
func TestNewAgentSDKEvalRunnerRejectsMissingDependencies(t *testing.T) {
	testCases := []struct {
		name       string
		change     func(dependencies *types.AgentSDKEvalRunnerDependencies)
		dependency string
	}{
		{name: "no templates", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.TemplateFiles = nil }, dependency: "TemplateFiles"},
		{name: "no hash function", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.HashSpec = nil }, dependency: "HashSpec"},
		{name: "no node runner", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.NodeRunner = nil }, dependency: "NodeRunner"},
		{name: "no event repository", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.EventRepository = nil }, dependency: "EventRepository"},
		{name: "no project store", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.ProjectFileStore = nil }, dependency: "ProjectFileStore"},
		{name: "blank sandbox", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.SandboxDirectory = "" }, dependency: "SandboxDirectory"},
		{name: "relative sandbox", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.SandboxDirectory = "sandbox" }, dependency: "SandboxDirectory"},
		{name: "blank fixtures", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.FixturesDirectory = "  " }, dependency: "FixturesDirectory"},
		{name: "relative modules", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.SDKModulesDirectory = "node_modules" }, dependency: "SDKModulesDirectory"},
		{name: "no login service", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.LoginService = nil }, dependency: "LoginService"},
		{name: "no run cost service", change: func(d *types.AgentSDKEvalRunnerDependencies) { d.RunCostService = nil }, dependency: "RunCostService"},
		{name: "two missing: the earlier field is named", change: func(d *types.AgentSDKEvalRunnerDependencies) {
			d.SandboxDirectory = ""
			d.NodeRunner = nil
		}, dependency: "NodeRunner"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dependencies, _, _ := agentEvalDefaultDependencies(t, agentEvalScript{})
			testCase.change(&dependencies)

			runner, err := verify.NewAgentSDKEvalRunner(dependencies)

			var misconfigured *verifyerrors.ErrAgentEvalMisconfigured
			if !errors.As(err, &misconfigured) || misconfigured.Dependency != testCase.dependency {
				t.Fatalf("expected ErrAgentEvalMisconfigured naming %s, got %v", testCase.dependency, err)
			}
			if runner != nil || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected no runner and exit 1, got %v and %d", runner, sharederrors.ExitCodeFor(err))
			}
		})
	}
	t.Run("a complete set builds a runner", func(t *testing.T) {
		dependencies, _, _ := agentEvalDefaultDependencies(t, agentEvalScript{})

		runner, err := verify.NewAgentSDKEvalRunner(dependencies)

		if err != nil || runner == nil {
			t.Errorf("expected a runner, got %v and %v", runner, err)
		}
	})
}

// T64 (R31, E42): a template that does not parse is ErrRenderingTemplate from the constructor.
func TestNewAgentSDKEvalRunnerRejectsATemplateThatDoesNotParse(t *testing.T) {
	dependencies, _, _ := agentEvalDefaultDependencies(t, agentEvalScript{})
	dependencies.TemplateFiles = agentSDKSmallTemplatesWith("agentsdk/project/src/broken.ts.tmpl", "<% if %>")

	_, err := verify.NewAgentSDKEvalRunner(dependencies)

	var renderingError *builderrors.ErrRenderingTemplate
	if !errors.As(err, &renderingError) || renderingError.TemplatePath != "agentsdk/project/src/broken.ts.tmpl" {
		t.Errorf("expected ErrRenderingTemplate naming the broken template, got %v", err)
	}
}

// T40 (R32, E42–E44): a bad request is ErrAgentEvalInvalid naming the field; nothing runs and nothing is appended.
func TestRunAgentEvalRejectsBadRequests(t *testing.T) {
	validNode := agentEvalTriageNode()
	llmNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}
	testCases := []struct {
		name      string
		node      designmodels.SpecNode
		runID     string
		caseID    string
		caseInput string
		field     string
	}{
		{name: "an llm node", node: llmNode, runID: agentEvalTestRunID, caseID: "c1", caseInput: "{}", field: "node"},
		{name: "a run id of another form", node: validNode, runID: "run-20261128T070000-abc123", caseID: "c1", caseInput: "{}", field: "run_id"},
		{name: "a run id with a path", node: validNode, runID: "agent-eval-x/../y", caseID: "c1", caseInput: "{}", field: "run_id"},
		{name: "a run id of 201 bytes", node: validNode, runID: "agent-eval-" + strings.Repeat("a", 190), caseID: "c1", caseInput: "{}", field: "run_id"},
		{name: "a run id with a space", node: validNode, runID: "agent-eval-a b", caseID: "c1", caseInput: "{}", field: "run_id"},
		{name: "a blank case id", node: validNode, runID: agentEvalTestRunID, caseID: "   ", caseInput: "{}", field: "case_id"},
		{name: "an array input", node: validNode, runID: agentEvalTestRunID, caseID: "c1", caseInput: "[1]", field: "case_input"},
		{name: "a null input", node: validNode, runID: agentEvalTestRunID, caseID: "c1", caseInput: "null", field: "case_input"},
		{name: "an input that is not JSON", node: validNode, runID: agentEvalTestRunID, caseID: "c1", caseInput: "not json", field: "case_input"},
		{name: "an empty input", node: validNode, runID: agentEvalTestRunID, caseID: "c1", caseInput: "", field: "case_input"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents()})

			err := environment.runner.RunAgentEval(context.Background(), agentEvalTriageSpec(), testCase.node, testCase.runID, testCase.caseID, json.RawMessage(testCase.caseInput))

			var invalidError *verifyerrors.ErrAgentEvalInvalid
			if !errors.As(err, &invalidError) || invalidError.Field != testCase.field {
				t.Fatalf("expected ErrAgentEvalInvalid on %s, got %v", testCase.field, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
			if len(environment.nodeRunner.requests) != 0 || len(environment.appendedEvents(t)) != 0 {
				t.Errorf("expected nothing run and nothing appended")
			}
		})
	}
}

// T63 (R32, E41): the run id boundaries and the shapes of case input that checkAgentEvalRequest accepts.
func TestCheckAgentEvalRequestBoundaries(t *testing.T) {
	node := agentEvalTriageNode()
	exactly200 := "agent-eval-" + strings.Repeat("a", 189)
	accepted := []struct{ runID, caseInput string }{
		{agentEvalTestRunID, `{}`},
		{exactly200, `{"a":[1,2]}`},
		{"agent-eval-A_z-09", ` {"nested":{"x":null}} `},
	}
	for _, testCase := range accepted {
		if err := verify.CheckAgentEvalRequest(node, testCase.runID, "c1", json.RawMessage(testCase.caseInput)); err != nil {
			t.Errorf("expected run id of %d bytes with input %s to be accepted, got %v", len(testCase.runID), testCase.caseInput, err)
		}
	}
	refused := []struct{ runID, caseInput, field string }{
		{"agent-eval-" + strings.Repeat("a", 190), `{}`, "run_id"},
		{"agent-eval-é", `{}`, "run_id"},
		{"AGENT-EVAL-x", `{}`, "run_id"},
		{agentEvalTestRunID, `"text"`, "case_input"},
		{agentEvalTestRunID, `{"a":`, "case_input"},
	}
	for _, testCase := range refused {
		err := verify.CheckAgentEvalRequest(node, testCase.runID, "c1", json.RawMessage(testCase.caseInput))

		var invalidError *verifyerrors.ErrAgentEvalInvalid
		if !errors.As(err, &invalidError) || invalidError.Field != testCase.field {
			t.Errorf("expected ErrAgentEvalInvalid on %s for %q / %s, got %v", testCase.field, testCase.runID, testCase.caseInput, err)
		}
	}
}

// agentEvalReadSandboxDefinition reads the definition JSON from the sandbox's src/agent.ts (small template).
func agentEvalReadSandboxDefinition(t *testing.T, sandbox string) map[string]any {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(sandbox, "src", "agent.ts"))
	if err != nil {
		t.Fatalf("expected the sandbox to hold src/agent.ts, got %v", err)
	}
	definitionText := strings.TrimSuffix(strings.TrimPrefix(string(content), "export const definition = "), ";\n")
	definition := map[string]any{}
	if err := json.Unmarshal([]byte(definitionText), &definition); err != nil {
		t.Fatalf("expected the definition to be JSON, got %v in %q", err, content)
	}
	return definition
}

// T41 (R33, R34, E43, E45): the sandbox holds the project, the prompt, the case, an empty workspace and the module link.
func TestRunAgentEvalPreparesTheSandbox(t *testing.T) {
	t.Run("the definition, prompt text, case file, workspace and node_modules", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})

		err := environment.run(context.Background(), agentEvalTriageNode())

		if err != nil {
			t.Fatalf("expected the run to work although the node has retry and on_fail, got %v", err)
		}
		definition := agentEvalReadSandboxDefinition(t, environment.sandbox())
		trigger := definition["trigger"].(map[string]any)
		inputs := definition["inputs"].(map[string]any)
		if trigger["type"] != "manual" || len(inputs) != 0 || definition["id"] != "triage" || definition["max_turns"] != float64(6) {
			t.Errorf("expected a manual trigger, no inputs, id triage and max_turns 6, got %v", definition)
		}
		if prompt, _ := os.ReadFile(filepath.Join(environment.sandbox(), "prompts", "triage.md")); strings.TrimSuffix(string(prompt), "\n") != "Triage the ticket." {
			t.Errorf("expected the prompt text, got %q", prompt)
		}
		caseFile, _ := os.ReadFile(filepath.Join(environment.sandbox(), "eval_case.json"))
		var decodedCase struct {
			Inputs map[string]any `json:"inputs"`
		}
		if json.Unmarshal(caseFile, &decodedCase) != nil || decodedCase.Inputs["ticket"] != "printer on fire" {
			t.Errorf("expected eval_case.json to hold the inputs, got %s", caseFile)
		}
		workspaceEntries, workspaceError := os.ReadDir(filepath.Join(environment.sandbox(), "workspace"))
		if workspaceError != nil || len(workspaceEntries) != 0 {
			t.Errorf("expected an empty workspace/, got %v and %v", workspaceEntries, workspaceError)
		}
		linkTarget, linkError := os.Readlink(filepath.Join(environment.sandbox(), "node_modules"))
		if linkError != nil || linkTarget != environment.dependencies.SDKModulesDirectory {
			t.Errorf("expected node_modules to link to %s, got %q and %v", environment.dependencies.SDKModulesDirectory, linkTarget, linkError)
		}
	})
	t.Run("a prompt ending in .md is read from the project file", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})
		if err := environment.projectStore.WriteFile("prompts/triage.md", []byte("Prompt from the project file\n")); err != nil {
			t.Fatalf("could not write the project prompt: %v", err)
		}
		node := agentEvalTriageNode()
		node.Prompt = "prompts/triage.md"

		err := environment.run(context.Background(), node)

		prompt, _ := os.ReadFile(filepath.Join(environment.sandbox(), "prompts", "triage.md"))
		if err != nil || string(prompt) != "Prompt from the project file\n" {
			t.Errorf("expected the project file text, got %q and %v", prompt, err)
		}
	})
	t.Run("a prompt file missing from the project is ErrAgentEvalRunFailed", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents()})
		node := agentEvalTriageNode()
		node.Prompt = "prompts/missing.md"

		err := environment.run(context.Background(), node)

		_ = agentEvalExpectRunFailed(t, err)
		if !errors.Is(err, fs.ErrNotExist) || len(environment.nodeRunner.requests) != 0 {
			t.Errorf("expected a not-exist cause and nothing run, got %v", err)
		}
	})
	t.Run("two template files for one output path are ErrAgentEvalRunFailed", func(t *testing.T) {
		dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, agentEvalScript{events: agentEvalDefaultEvents()})
		dependencies.TemplateFiles = agentSDKSmallTemplatesWith("agentsdk/project/src/agent.ts", "// clash\n")
		environment := newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)

		err := environment.run(context.Background(), agentEvalTriageNode())

		_ = agentEvalExpectRunFailed(t, err)
		if len(nodeRunner.requests) != 0 {
			t.Errorf("expected nothing run")
		}
	})
	t.Run("a tool the rules refuse is ErrCompileSpecUnsupported and nothing runs", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents()})
		node := agentEvalTriageNode()
		node.Tools = []string{"Bash"}

		err := environment.run(context.Background(), node)

		typeScriptTargetExpectUnsupported(t, err, "triage", "tools", "")
		if len(environment.nodeRunner.requests) != 0 || len(environment.appendedEvents(t)) != 0 {
			t.Errorf("expected nothing run and nothing appended")
		}
	})
	t.Run("a hash failure comes back unchanged", func(t *testing.T) {
		dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, agentEvalScript{})
		dependencies.HashSpec = typeScriptTargetFailingHash
		environment := newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)

		err := environment.run(context.Background(), agentEvalTriageNode())

		if !errors.Is(err, errTypeScriptTargetHashError) {
			t.Errorf("expected the hash error unchanged, got %v", err)
		}
	})
	t.Run("an unwritable sandbox is ErrAgentEvalRunFailed and nothing is appended", func(t *testing.T) {
		dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, agentEvalScript{events: agentEvalDefaultEvents()})
		blockingFile := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blockingFile, []byte("x"), 0o644); err != nil {
			t.Fatalf("could not write the blocking file: %v", err)
		}
		dependencies.SandboxDirectory = filepath.Join(blockingFile, "agent-eval")
		environment := newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)

		err := environment.run(context.Background(), agentEvalTriageNode())

		_ = agentEvalExpectRunFailed(t, err)
		if len(nodeRunner.requests) != 0 || len(environment.appendedEvents(t)) != 0 {
			t.Errorf("expected nothing run and nothing appended")
		}
	})
}

// T65 (R34, E43): a rerun with the same run id removes the old sandbox; a sandbox path with spaces works.
func TestRunAgentEvalRecreatesTheSandboxForARunID(t *testing.T) {
	dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})
	dependencies.SandboxDirectory = filepath.Join(filepath.Dir(dependencies.SandboxDirectory), "my sandbox", "agent-eval")
	environment := newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)
	staleFile := filepath.Join(environment.sandbox(), "workspace", "stale.md")
	if err := os.MkdirAll(filepath.Dir(staleFile), 0o755); err != nil {
		t.Fatalf("could not prepare the stale sandbox: %v", err)
	}
	if err := os.WriteFile(staleFile, []byte("old run"), 0o644); err != nil {
		t.Fatalf("could not write the stale file: %v", err)
	}

	err := environment.run(context.Background(), agentEvalTriageNode())

	if err != nil {
		t.Fatalf("expected the run to work, got %v", err)
	}
	if _, statError := os.Stat(staleFile); !errors.Is(statError, os.ErrNotExist) {
		t.Errorf("expected the stale workspace file to be gone, got %v", statError)
	}
	if _, statError := os.Stat(filepath.Join(environment.sandbox(), "eval_case.json")); statError != nil {
		t.Errorf("expected a fresh sandbox, got %v", statError)
	}
}

// T42 (R35, E46, E47, E48, E52): node runs once with the eval flags; failures return ErrAgentEvalRunFailed; ctx errors come back unchanged.
func TestRunAgentEvalRunsNodeOnceWithTheEvalFlags(t *testing.T) {
	t.Run("arguments, environment, directory and timeouts", func(t *testing.T) {
		timeoutCases := []struct {
			timeout  string
			expected time.Duration
		}{{"10m", 11 * time.Minute}, {"", 15 * time.Minute}}
		for _, timeoutCase := range timeoutCases {
			environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})
			node := agentEvalTriageNode()
			node.Timeout = timeoutCase.timeout

			err := environment.run(context.Background(), node)

			if err != nil || len(environment.nodeRunner.requests) != 1 {
				t.Fatalf("expected one node run and no error, got %d runs and %v", len(environment.nodeRunner.requests), err)
			}
			request := environment.nodeRunner.requests[0]
			expectedArguments := []string{"src/main.ts", "--eval-case", "eval_case.json", "--run-id", agentEvalTestRunID, "--fixtures", environment.dependencies.FixturesDirectory}
			if !reflect.DeepEqual(request.Arguments, expectedArguments) || request.Directory != environment.sandbox() {
				t.Errorf("expected %v in %s, got %v in %s", expectedArguments, environment.sandbox(), request.Arguments, request.Directory)
			}
			if !agentEvalContains(request.Environment, "FORGE_DIR="+filepath.Join(environment.sandbox(), ".forge")) {
				t.Errorf("expected FORGE_DIR in the environment, got %v", request.Environment)
			}
			if request.Timeout != timeoutCase.expected {
				t.Errorf("expected timeout %v for %q, got %v", timeoutCase.expected, timeoutCase.timeout, request.Timeout)
			}
		}
	})
	failures := []struct {
		name   string
		script agentEvalScript
	}{
		{name: "exit code 2 (no fixture file)", script: agentEvalScript{exitCode: 2, events: agentEvalDefaultEvents()}},
		{name: "exit code 3", script: agentEvalScript{exitCode: 3, events: agentEvalDefaultEvents()}},
		{name: "no run_finished event", script: agentEvalScript{events: agentEvalDefaultEvents()[:3]}},
		{name: "a line that is not JSON", script: agentEvalScript{rawEventsFile: "not json\n"}},
		{name: "an event line with schema_version 3", script: agentEvalScript{rawEventsFile: `{"schema_version":3,"at":"2026-11-28T07:00:00Z","type":"run_finished","data":{}}` + "\n"}},
		{name: "an event line whose data is not an object", script: agentEvalScript{rawEventsFile: `{"schema_version":1,"at":"2026-11-28T07:00:00Z","type":"run_finished","data":"text"}` + "\n"}},
		{name: "a missing events file", script: agentEvalScript{skipEventsFile: true}},
		{name: "the last stdout line is not a summary", script: agentEvalScript{events: agentEvalDefaultEvents(), stdout: "hello\n"}},
		{name: "the node runner fails", script: agentEvalScript{runnerError: errors.New("node cannot start")}},
	}
	for _, failure := range failures {
		t.Run(failure.name, func(t *testing.T) {
			environment := newAgentEvalEnvironment(t, failure.script)

			err := environment.run(context.Background(), agentEvalTriageNode())

			_ = agentEvalExpectRunFailed(t, err)
			if len(environment.appendedEvents(t)) != 0 {
				t.Errorf("expected no event appended")
			}
		})
	}
	t.Run("a failed run (exit 1) is a recorded run", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{exitCode: 1, events: agentEvalDefaultEvents()})

		err := environment.run(context.Background(), agentEvalTriageNode())

		if err != nil || len(environment.appendedEvents(t)) == 0 {
			t.Errorf("expected events appended and no error, got %v", err)
		}
	})
	t.Run("noise before the summary line is fine", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), stdout: "warming up\n" + agentEvalSummaryLine(true)})

		if err := environment.run(context.Background(), agentEvalTriageNode()); err != nil {
			t.Errorf("expected the run to work, got %v", err)
		}
	})
	t.Run("a cancelled context comes back unchanged", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		environment := newAgentEvalEnvironment(t, agentEvalScript{cancelContext: cancel})

		err := environment.run(ctx, agentEvalTriageNode())

		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled unchanged, got %v", err)
		}
		if len(environment.appendedEvents(t)) != 0 {
			t.Errorf("expected no event appended")
		}
	})
}

// agentEvalContains reports whether a list holds a value.
func agentEvalContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// agentEvalFailingEventRepository fails the append number failOnAppend (1-based) with ErrDiskFull.
type agentEvalFailingEventRepository struct {
	types.EventRepository
	failOnAppend int
	appendCount  int
}

// AppendEvent counts the call and fails the chosen one.
func (repository *agentEvalFailingEventRepository) AppendEvent(event types.Event) error {
	repository.appendCount++
	if repository.appendCount == repository.failOnAppend {
		return testutil.ErrDiskFull
	}
	return repository.EventRepository.AppendEvent(event)
}

// agentEvalOutcomePayloads decodes every outcome_check event.
func agentEvalOutcomePayloads(t *testing.T, events []types.Event) []types.OutcomeCheckPayload {
	t.Helper()

	payloads := []types.OutcomeCheckPayload{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeOutcomeCheck {
			continue
		}
		var payload types.OutcomeCheckPayload
		if err := json.Unmarshal(event.Data, &payload); err != nil {
			t.Fatalf("bad outcome_check payload: %v", err)
		}
		payloads = append(payloads, payload)
	}
	return payloads
}

// T43 (R36, R37, E49–E53): events are appended in the producer contract order with the outcome checks last.
func TestRunAgentEvalAppendsEventsInTheProducerContractOrder(t *testing.T) {
	t.Run("order, run id, schema version and both passing checks", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})

		err := environment.run(context.Background(), agentEvalTriageNode())

		events := environment.appendedEvents(t)
		expectedTypes := []string{"tool_call", "tool_result", "assistant_text", "run_finished", "outcome_check", "outcome_check"}
		if err != nil || !reflect.DeepEqual(agentEvalEventTypes(events), expectedTypes) {
			t.Fatalf("expected %v, got %v and %v", expectedTypes, agentEvalEventTypes(events), err)
		}
		for _, event := range events {
			if event.RunID != agentEvalTestRunID || event.SchemaVersion != 2 {
				t.Errorf("expected run id and schema version 2 on %s, got %q %d", event.Type, event.RunID, event.SchemaVersion)
			}
		}
		payloads := agentEvalOutcomePayloads(t, events)
		expectedPayloads := []types.OutcomeCheckPayload{{Assertion: "output_schema", Passed: true}, {Assertion: "effects", Passed: true}}
		if !reflect.DeepEqual(payloads, expectedPayloads) {
			t.Errorf("expected %+v, got %+v", expectedPayloads, payloads)
		}
		finishedAt := events[3].At
		if !events[4].At.Equal(finishedAt) || !events[5].At.Equal(finishedAt) {
			t.Errorf("expected the outcome checks to carry the run_finished time %v", finishedAt)
		}
		trajectory, trajectoryError := verify.TrajectoryFromEvents(agentEvalTestRunID, agentEvalTestCaseID, events)
		if trajectoryError != nil || trajectory.StopReason != "completed" || len(trajectory.Steps) != 3 {
			t.Errorf("expected S41 to read the events back, got %+v and %v", trajectory, trajectoryError)
		}
	})
	t.Run("an agent that writes under effects read fails the effects check", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true, workspaceFiles: map[string]string{"notes.md": "x"}})

		err := environment.run(context.Background(), agentEvalTriageNode())

		payloads := agentEvalOutcomePayloads(t, environment.appendedEvents(t))
		if err != nil || len(payloads) != 2 || payloads[1].Passed || payloads[1].Message != "1 files written although effects is read" {
			t.Errorf("expected a failed effects check, got %+v and %v", payloads, err)
		}
	})
	t.Run("only files count: nested directories and empty folders", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true,
			workspaceFiles: map[string]string{"a/b/c.md": "x"}, workspaceDirs: []string{"empty", "a/also_empty"}})

		err := environment.run(context.Background(), agentEvalTriageNode())

		payloads := agentEvalOutcomePayloads(t, environment.appendedEvents(t))
		if err != nil || len(payloads) != 2 || payloads[1].Message != "1 files written although effects is read" {
			t.Errorf("expected 1 file counted, got %+v and %v", payloads, err)
		}
	})
	t.Run("a schema without structured output fails the output_schema check", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: false})

		err := environment.run(context.Background(), agentEvalTriageNode())

		payloads := agentEvalOutcomePayloads(t, environment.appendedEvents(t))
		if err != nil || len(payloads) < 1 || payloads[0].Assertion != "output_schema" || payloads[0].Passed || payloads[0].Message != "no structured output for Triage" {
			t.Errorf("expected a failed output_schema check, got %+v and %v", payloads, err)
		}
	})
	t.Run("write effects and no schema give no outcome check", func(t *testing.T) {
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), workspaceFiles: map[string]string{"out.md": "x"}})
		node := agentEvalTriageNode()
		node.Effects = designmodels.NodeEffectWrite
		node.Out = designmodels.NodeOutput{}

		err := environment.run(context.Background(), node)

		if err != nil || len(agentEvalOutcomePayloads(t, environment.appendedEvents(t))) != 0 {
			t.Errorf("expected no outcome_check event, got %v", err)
		}
	})
	t.Run("run_started, usage, gate_decision and other errors are dropped; upstream errors come after run_finished", func(t *testing.T) {
		events := append([]types.Event{}, agentEvalDefaultEvents()[:6]...)
		events = append(events,
			agentEvalMakeEvent(eventadapters.EventTypeError, 5, types.ErrorData{Message: "no structured output", Code: "structured_output_missing"}),
			agentEvalMakeEvent(eventadapters.EventTypeError, 5, types.ErrorData{Message: "sdk down", Code: "upstream_sdk_error"}),
			agentEvalDefaultEvents()[6])
		environment := newAgentEvalEnvironment(t, agentEvalScript{events: events, hasStructured: true})

		err := environment.run(context.Background(), agentEvalTriageNode())

		expectedTypes := []string{"tool_call", "tool_result", "assistant_text", "run_finished", "error", "outcome_check", "outcome_check"}
		if gotTypes := agentEvalEventTypes(environment.appendedEvents(t)); err != nil || !reflect.DeepEqual(gotTypes, expectedTypes) {
			t.Errorf("expected %v, got %v and %v", expectedTypes, gotTypes, err)
		}
	})
	t.Run("a failing append stops the run and keeps the earlier events", func(t *testing.T) {
		dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})
		failingRepository := &agentEvalFailingEventRepository{EventRepository: sharedrepositories.NewEventRepository(eventStore), failOnAppend: 3}
		dependencies.EventRepository = failingRepository
		environment := newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)

		err := environment.run(context.Background(), agentEvalTriageNode())

		failedError := agentEvalExpectRunFailed(t, err)
		if !errors.Is(failedError, testutil.ErrDiskFull) {
			t.Errorf("expected the cause to stay reachable, got %v", failedError)
		}
		if gotTypes := agentEvalEventTypes(environment.appendedEvents(t)); !reflect.DeepEqual(gotTypes, []string{"tool_call", "tool_result"}) {
			t.Errorf("expected the first two events to stay, got %v", gotTypes)
		}
	})
}

// T68 (R37, E46): with two run_finished events the last one is used, once, and the checks carry its time.
func TestOrderAgentEvalEventsUsesTheLastRunFinished(t *testing.T) {
	firstFinished := agentEvalMakeEvent(eventadapters.EventTypeRunFinished, 5, types.RunFinishedData{StopReason: "error"})
	lastFinished := agentEvalMakeEvent(eventadapters.EventTypeRunFinished, 9, types.RunFinishedData{StopReason: "completed"})
	toolCall := agentEvalMakeEvent(eventadapters.EventTypeToolCall, 6, types.ToolCallData{ToolUseID: "t1", ToolName: "Read"})
	output := types.AgentEvalRunOutput{Events: []types.Event{firstFinished, toolCall, lastFinished}}
	checks := []types.OutcomeCheckPayload{{Assertion: verify.OutcomeAssertionEffects, Passed: true}}

	ordered, err := verify.OrderAgentEvalEvents(agentEvalTestRunID, output, checks)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if gotTypes := agentEvalEventTypes(ordered); !reflect.DeepEqual(gotTypes, []string{"tool_call", "run_finished", "outcome_check"}) {
		t.Fatalf("expected one run_finished between the tool call and the check, got %v", gotTypes)
	}
	if !strings.Contains(string(ordered[1].Data), "completed") || !ordered[2].At.Equal(lastFinished.At) {
		t.Errorf("expected the last run_finished and its time on the check, got %s at %v", ordered[1].Data, ordered[2].At)
	}
}

// agentEvalRecordingProjectStore records every path read from the project store.
type agentEvalRecordingProjectStore struct {
	types.FileStore
	readPaths []string
}

// ReadFile records the path and reads the file.
func (store *agentEvalRecordingProjectStore) ReadFile(relativePath string) ([]byte, error) {
	store.readPaths = append(store.readPaths, relativePath)
	return store.FileStore.ReadFile(relativePath)
}

// FileExists records the path and checks the file.
func (store *agentEvalRecordingProjectStore) FileExists(relativePath string) (bool, error) {
	store.readPaths = append(store.readPaths, relativePath)
	return store.FileStore.FileExists(relativePath)
}

// ListFiles records the folder and lists it.
func (store *agentEvalRecordingProjectStore) ListFiles(relativeDirectory string) ([]string, error) {
	store.readPaths = append(store.readPaths, relativeDirectory)
	return store.FileStore.ListFiles(relativeDirectory)
}

// T44 (R38): the runner never reads under judge/ or evals/, and its dependencies hold no judge field.
func TestRunAgentEvalNeverReadsJudgeFiles(t *testing.T) {
	dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})
	recordingStore := &agentEvalRecordingProjectStore{FileStore: storage.NewMemoryFileStore()}
	for _, secretPath := range []string{"judge/rubric.md", "evals/triage.yaml", "prompts/triage.md"} {
		if err := recordingStore.FileStore.WriteFile(secretPath, []byte("text")); err != nil {
			t.Fatalf("could not write %s: %v", secretPath, err)
		}
	}
	dependencies.ProjectFileStore = recordingStore
	environment := newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)
	node := agentEvalTriageNode()
	node.Prompt = "prompts/triage.md"

	err := environment.run(context.Background(), node)

	if err != nil {
		t.Fatalf("expected the run to work, got %v", err)
	}
	for _, readPath := range recordingStore.readPaths {
		if strings.HasPrefix(readPath, "judge") || strings.HasPrefix(readPath, "evals") {
			t.Errorf("expected no read under judge/ or evals/, got %s", readPath)
		}
	}
	dependenciesType := reflect.TypeOf(types.AgentSDKEvalRunnerDependencies{})
	for fieldIndex := 0; fieldIndex < dependenciesType.NumField(); fieldIndex++ {
		fieldName := strings.ToLower(dependenciesType.Field(fieldIndex).Name)
		for _, forbidden := range []string{"judge", "expect", "rubric"} {
			if strings.Contains(fieldName, forbidden) {
				t.Errorf("expected no judge field, got %s", dependenciesType.Field(fieldIndex).Name)
			}
		}
	}
}

// agentEvalPrices knows one model: $1 per million input tokens and $2 per million output tokens.
func agentEvalPrices() testutil.FakeModelPrices {
	return testutil.FakeModelPrices{"cheap/model": {Model: "cheap/model", InputPerMillionUSD: 1, OutputPerMillionUSD: 2, Source: types.CostSourceOpenRouterListPrice}}
}

// D40: Forge prices the tokens an Agent SDK product saved, and never copies the SDK's own dollars into the event log.
func TestRunAgentEvalPricesTheRunFinishedEvent(t *testing.T) {
	testCases := []struct {
		name           string
		usage          types.Usage
		expectedUSD    float64
		expectedSource string
	}{
		{name: "a model with a price", expectedUSD: 0.04, expectedSource: types.CostSourceOpenRouterListPrice,
			usage: types.Usage{Model: "cheap/model", InputTokens: 20000, OutputTokens: 10000, CostSource: types.CostSourceUnknown,
				SessionModels: []types.SessionModelUsage{{Model: "cheap/model", InputTokens: 20000, OutputTokens: 10000}}}},
		{name: "a product of an older Forge with the SDK's dollars and no model", expectedSource: types.CostSourceUnknown,
			usage: types.Usage{InputTokens: 20000, OutputTokens: 10000, CostUSD: 0.75}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			events := agentEvalDefaultEvents()
			events[len(events)-1] = agentEvalMakeEvent(eventadapters.EventTypeRunFinished, 5,
				types.RunFinishedData{ProfileName: "agent-sdk:triage", SessionID: "s1", StopReason: "completed", NumTurns: 2, Usage: testCase.usage})
			environment := newAgentEvalEnvironment(t, agentEvalScript{events: events})

			if err := environment.run(context.Background(), agentEvalTriageNode()); err != nil {
				t.Fatalf("expected the eval run to be recorded, got %v", err)
			}

			runFinished := types.RunFinishedData{}
			for _, event := range environment.appendedEvents(t) {
				if event.Type != eventadapters.EventTypeRunFinished {
					continue
				}
				if err := json.Unmarshal(event.Data, &runFinished); err != nil {
					t.Fatalf("expected a run_finished payload, got %v", err)
				}
			}
			difference := runFinished.Usage.CostUSD - testCase.expectedUSD
			if difference > 1e-9 || difference < -1e-9 || runFinished.Usage.CostSource != testCase.expectedSource {
				t.Errorf("expected %v from %s, got %+v", testCase.expectedUSD, testCase.expectedSource, runFinished.Usage)
			}
			if isKnown := runFinished.RunCostUSD != nil; isKnown != (testCase.expectedSource != types.CostSourceUnknown) {
				t.Errorf("expected run_cost_usd only for a known cost, got %v", runFinished.RunCostUSD)
			}
			if runFinished.SessionID != "s1" || runFinished.NumTurns != 2 {
				t.Errorf("expected the other fields unchanged, got %+v", runFinished)
			}
		})
	}
}
