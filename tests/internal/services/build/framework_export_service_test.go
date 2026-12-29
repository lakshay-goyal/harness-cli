package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// exportTestProjectDirectory is the absolute project folder of the export tests.
const exportTestProjectDirectory = "/work/project"

// exportFakeCompileService records every compile and returns a result with three files, or a fixed error.
type exportFakeCompileService struct {
	targetNames    []string
	outDirectories []string
	errorsByCall   map[int]error
	checkedTargets []string
	checkError     error
	builtNotRun    bool // what every compile says about the framework's packages
}

// Compile records the call and answers it.
func (fake *exportFakeCompileService) Compile(ctx context.Context, targetName string, outDirectory string) (buildmodels.CompileResult, error) {
	fake.targetNames = append(fake.targetNames, targetName)
	fake.outDirectories = append(fake.outDirectories, outDirectory)
	if err := fake.errorsByCall[len(fake.targetNames)]; err != nil {
		return buildmodels.CompileResult{}, err
	}
	return buildmodels.CompileResult{Target: targetName, Files: []string{"a", "b", "c"}, Checked: targetName != "n8n", BuiltNotRun: fake.builtNotRun}, nil
}

// TargetNames is not used by the export.
func (fake *exportFakeCompileService) TargetNames() []string { return nil }

// CheckTargetCanCompile records the dry run and returns its fixed error.
func (fake *exportFakeCompileService) CheckTargetCanCompile(targetName string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	fake.checkedTargets = append(fake.checkedTargets, targetName)
	return fake.checkError
}

// exportFakeCoreAdapter answers each port run with the next answer of its node and records the requests.
type exportFakeCoreAdapter struct {
	answersByNode map[string][]json.RawMessage
	runError      error
	stopReason    string
	requests      []types.AgentRunRequest
}

// Run returns the next answer for the node named in the prompt's first line.
func (fake *exportFakeCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	fake.requests = append(fake.requests, request)
	result := types.AgentRunResult{Usage: types.Usage{CostUSD: 0.25}, StopReason: coreadapters.StopReasonCompleted}
	if fake.stopReason != "" {
		result.StopReason = fake.stopReason
	}
	if fake.runError != nil {
		return result, fake.runError
	}
	for nodeID, answers := range fake.answersByNode {
		if strings.Contains(request.Prompt, `node "`+nodeID+`"`) && len(answers) > 0 {
			result.StructuredOutputJSON = answers[0]
			fake.answersByNode[nodeID] = answers[1:]
			return result, nil
		}
	}
	return result, nil
}

// Fork is not used by the export.
func (fake *exportFakeCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", nil
}

// exportPythonAnswer is a python_body answer for a node without a prompt.
func exportPythonAnswer(t *testing.T, nodeID string, body string) json.RawMessage {
	t.Helper()

	return exportPythonAnswerWithPrompt(t, nodeID, body, "")
}

// exportPythonAnswerWithPrompt is a python_body answer for an llm node with its prompt.
func exportPythonAnswerWithPrompt(t *testing.T, nodeID string, body string, prompt string) json.RawMessage {
	t.Helper()

	encoded, err := json.Marshal(map[string]string{"node_id": nodeID, "body_py": body, "prompt_md": prompt, "notes": "ported"})
	if err != nil {
		t.Fatalf("could not encode the answer: %v", err)
	}
	return encoded
}

// exportServiceFixture holds the fakes of one export test.
type exportServiceFixture struct {
	compileService  *exportFakeCompileService
	coreAdapter     *exportFakeCoreAdapter
	profileService  *buildServiceFakeProfileService
	projectStore    *storage.MemoryFileStore
	failWritesUnder string    // when set, a write under this path fails
	randomSource    io.Reader // nil means a fixed source
}

// exportWriteFailingStore is the project store, except that writes under one path fail.
type exportWriteFailingStore struct {
	*storage.MemoryFileStore
	failWritesUnder string
}

// WriteFile fails for a path under failWritesUnder and writes everything else.
func (store *exportWriteFailingStore) WriteFile(path string, content []byte) error {
	if strings.HasPrefix(path, store.failWritesUnder) {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(path, content)
}

// newExportServiceFixture returns fakes where the verified TypeScript of draft and guard and draft's prompt exist,
// and the builder ports both bodies on the first try.
func newExportServiceFixture(t *testing.T) *exportServiceFixture {
	t.Helper()

	projectStore := storage.NewMemoryFileStore()
	files := map[string]string{
		"src/nodes/draft/body.ts": "export function buildPrompt() {}\n",
		"src/nodes/guard/body.ts": "export async function body() {}\n",
		"prompts/draft.md":        "The verified prompt.\n",
	}
	for path, content := range files {
		if err := projectStore.WriteFile(path, []byte(content)); err != nil {
			t.Fatalf("could not write %s: %v", path, err)
		}
	}
	builderProfile := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild,
		[]string{"Read", "Glob", "Grep", "Write"}, []string{"src/nodes/*/body.ts"}, nil)
	return &exportServiceFixture{
		compileService: &exportFakeCompileService{errorsByCall: map[int]error{}},
		coreAdapter: &exportFakeCoreAdapter{answersByNode: map[string][]json.RawMessage{
			"draft": {exportPythonAnswerWithPrompt(t, "draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Say it.\n")},
			"guard": {exportPythonAnswer(t, "guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n")},
		}},
		profileService: &buildServiceFakeProfileService{callLog: &buildServiceCallLog{}, profile: builderProfile},
		projectStore:   projectStore,
	}
}

// export runs one export for the framework on the X posting spec.
func (fixture *exportServiceFixture) export(framework string) (buildmodels.FrameworkExport, error) {
	var projectFileStore types.FileStore = fixture.projectStore
	if fixture.failWritesUnder != "" {
		projectFileStore = &exportWriteFailingStore{MemoryFileStore: fixture.projectStore, failWritesUnder: fixture.failWritesUnder}
	}
	randomSource := fixture.randomSource
	if randomSource == nil {
		randomSource = bytes.NewReader(bytes.Repeat([]byte{1}, 64))
	}
	service := build.NewFrameworkExportService(types.FrameworkExportDependencies{
		CompileService: fixture.compileService, ProfileService: fixture.profileService,
		CoreAdapter: fixture.coreAdapter, EventSink: &testutil.RecordingEventSink{}, ProjectFileStore: projectFileStore,
	}, types.BuildSettings{ProjectDirectory: exportTestProjectDirectory, RandomSource: randomSource},
		testutil.DiscardLogger(), testutil.FixedClock())
	intent := &intakemodels.IntentContract{}
	if framework != "" {
		intent.Assumptions = []intakemodels.Assumption{{Slot: intakemodels.FrameworkSlot, Value: framework}}
	}
	return service.ExportFramework(context.Background(), newXPostingCompileSpec(), intent)
}

func TestExportFrameworkDoesNothingForTypeScript(t *testing.T) {
	for _, framework := range []string{"", "typescript", " TypeScript "} {
		t.Run("framework "+framework, func(t *testing.T) {
			fixture := newExportServiceFixture(t)

			export, err := fixture.export(framework)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if export.Exported || export.Framework != "typescript" || len(fixture.compileService.targetNames) != 0 || len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected no export, compile or builder run, got %+v", export)
			}
		})
	}
}

func TestExportFrameworkCompilesN8nAndAgentSDKWithoutPorting(t *testing.T) {
	for _, framework := range []string{"n8n", "agent-sdk"} {
		t.Run(framework, func(t *testing.T) {
			fixture := newExportServiceFixture(t)

			export, err := fixture.export(framework)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			wantDirectory := exportTestProjectDirectory + "/exports/" + framework
			if !reflect.DeepEqual(fixture.compileService.outDirectories, []string{wantDirectory}) || !reflect.DeepEqual(fixture.compileService.targetNames, []string{framework}) {
				t.Errorf("expected one compile into %s, got %v %v", wantDirectory, fixture.compileService.targetNames, fixture.compileService.outDirectories)
			}
			if !export.Exported || export.Directory != "exports/"+framework || export.Files != 3 || len(export.PortedNodes) != 0 || len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected an export without ports, got %+v", export)
			}
		})
	}
}

func TestExportFrameworkPortsEveryVerifiedBodyForPythonFamilies(t *testing.T) {
	fixture := newExportServiceFixture(t)

	export, err := fixture.export("crewai")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.compileService.targetNames) != 2 {
		t.Errorf("expected a compile before and after the ports, got %v", fixture.compileService.targetNames)
	}
	if !reflect.DeepEqual(export.PortedNodes, []string{"draft", "guard"}) || export.BuilderRuns != 2 || export.CostUSD != 0.5 || !export.Checked {
		t.Errorf("expected draft and guard ported in two checked runs, got %+v", export)
	}
	for _, request := range fixture.coreAdapter.requests {
		if !bytes.Equal(request.OutputSchemaJSON, assets.PythonBodySchemaJSON) || request.WorkingDirectory != exportTestProjectDirectory {
			t.Errorf("expected the python_body schema in the project folder, got %+v", request)
		}
		if len(request.AllowedTools) != 0 || len(request.WriteAllowlist) != 1 || !strings.HasPrefix(request.WriteAllowlist[0], "exports/crewai/nodes/") {
			t.Errorf("expected no tools and the one export body path, got %v %v", request.AllowedTools, request.WriteAllowlist)
		}
		if request.MaxTurns != 5 || request.ToolBudget == nil {
			t.Errorf("expected 5 max turns and a tool budget on the export request, got %d %v", request.MaxTurns, request.ToolBudget)
		}
		if !strings.Contains(request.Prompt, `<forge-data name="verified_typescript_body">`) {
			t.Errorf("expected the verified TypeScript in the prompt, got %q", request.Prompt)
		}
		if !strings.Contains(request.Prompt, `<forge-data name="python_context_api">`) || !strings.Contains(request.Prompt, "context.node_id") {
			t.Errorf("expected the Python context API in the prompt, got %q", request.Prompt)
		}
	}
	guardBody, err := fixture.projectStore.ReadFile("exports/crewai/nodes/guard_body.py")
	if err != nil || !strings.Contains(string(guardBody), "def body(") {
		t.Errorf("expected the ported guard body, got %q %v", guardBody, err)
	}
	prompt, err := fixture.projectStore.ReadFile("exports/crewai/prompts/draft.md")
	if err != nil || string(prompt) != "The verified prompt.\n" {
		t.Errorf("expected the verified prompt copied, got %q %v", prompt, err)
	}
}

func TestExportFrameworkRetriesAnInvalidPortOnceWithTheProblem(t *testing.T) {
	fixture := newExportServiceFixture(t)
	fixture.coreAdapter.answersByNode["guard"] = []json.RawMessage{
		exportPythonAnswer(t, "guard", "print('no function')\n"),
		exportPythonAnswer(t, "guard", "def body(inputs, context):\n    return {}\n"),
	}

	export, err := fixture.export("python")

	if err != nil {
		t.Fatalf("expected the retry to pass, got %v", err)
	}
	if export.BuilderRuns != 3 {
		t.Errorf("expected 3 runs (draft, guard twice), got %d", export.BuilderRuns)
	}
	lastPrompt := fixture.coreAdapter.requests[2].Prompt
	if !strings.Contains(lastPrompt, `<forge-data name="answer_problem">body_py must define def body(`) {
		t.Errorf("expected the retry to quote the problem, got %q", lastPrompt)
	}
}

func TestExportFrameworkFails(t *testing.T) {
	testCases := []struct {
		name      string
		framework string
		arrange   func(t *testing.T, fixture *exportServiceFixture)
		check     func(err error) bool
	}{
		{
			name: "unknown framework", framework: "cobol",
			arrange: func(t *testing.T, fixture *exportServiceFixture) { t.Helper() },
			check:   func(err error) bool { var target *sharederrors.ErrUnknownFramework; return errors.As(err, &target) },
		},
		{
			name: "invalid twice", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.coreAdapter.answersByNode["draft"] = []json.RawMessage{exportPythonAnswer(t, "other", "x"), exportPythonAnswer(t, "draft", "")}
			},
			check: func(err error) bool { var target *builderrors.ErrBuilderOutputInvalid; return errors.As(err, &target) },
		},
		{
			name: "unknown twice never becomes an empty body", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				unknownAnswer := json.RawMessage(`{"unknown":"the body uses a node package"}`)
				fixture.coreAdapter.answersByNode["draft"] = []json.RawMessage{unknownAnswer, unknownAnswer}
			},
			check: func(err error) bool {
				var target *builderrors.ErrBuilderOutputInvalid
				return errors.As(err, &target) && strings.Contains(err.Error(), "the body uses a node package")
			},
		},
		{
			name: "builder fails", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.coreAdapter.runError = errors.New("core down")
			},
			check: func(err error) bool { var target *builderrors.ErrBuilderFailed; return errors.As(err, &target) },
		},
		{
			name: "verified body missing", framework: "langgraph",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				if err := fixture.projectStore.DeleteFile("src/nodes/guard/body.ts"); err != nil {
					t.Fatalf("could not delete: %v", err)
				}
			},
			check: func(err error) bool { var target *builderrors.ErrLoadingNodeBody; return errors.As(err, &target) },
		},
		{
			name: "first compile fails with an error that is not the load check", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.compileService.errorsByCall[1] = testutil.ErrDiskFull
			},
			check: func(err error) bool { return errors.Is(err, testutil.ErrDiskFull) },
		},
		{
			name: "n8n compile fails its load check", framework: "n8n",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.compileService.errorsByCall[1] = builderrors.NewErrPythonCheckFailed("n8n", 1, "boom")
			},
			check: func(err error) bool { var target *builderrors.ErrPythonCheckFailed; return errors.As(err, &target) },
		},
		{
			name: "builder profile cannot be loaded", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.profileService.profileError = testutil.ErrDiskFull
			},
			check: func(err error) bool { return errors.Is(err, testutil.ErrDiskFull) },
		},
		{
			name: "builder system prompt cannot be loaded", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.profileService.promptError = testutil.ErrDiskFull
			},
			check: func(err error) bool { return errors.Is(err, testutil.ErrDiskFull) },
		},
		{
			name: "verified prompt missing", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				if err := fixture.projectStore.DeleteFile("prompts/draft.md"); err != nil {
					t.Fatalf("could not delete: %v", err)
				}
			},
			check: func(err error) bool { var target *builderrors.ErrLoadingNodeBody; return errors.As(err, &target) },
		},
		{
			name: "prompt copy cannot be written", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.failWritesUnder = "exports/python/prompts/"
			},
			check: func(err error) bool { var target *builderrors.ErrSavingNodeBody; return errors.As(err, &target) },
		},
		{
			name: "ported body cannot be written", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.failWritesUnder = "exports/python/nodes/"
			},
			check: func(err error) bool { var target *builderrors.ErrSavingNodeBody; return errors.As(err, &target) },
		},
		{
			name: "random source fails", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.randomSource = bytes.NewReader(nil)
			},
			check: func(err error) bool { var target *builderrors.ErrPreparingBuild; return errors.As(err, &target) },
		},
		{
			name: "port run hits the turn limit", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.coreAdapter.stopReason = coreadapters.StopReasonMaxTurns
			},
			check: func(err error) bool { var target *builderrors.ErrBuilderTurnLimit; return errors.As(err, &target) },
		},
		{
			name: "port run runs out of budget", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.coreAdapter.stopReason = coreadapters.StopReasonBudget
			},
			check: func(err error) bool {
				var target *builderrors.ErrBuilderBudgetExhausted
				return errors.As(err, &target)
			},
		},
		{
			name: "second compile fails", framework: "python",
			arrange: func(t *testing.T, fixture *exportServiceFixture) {
				t.Helper()

				fixture.compileService.errorsByCall[2] = builderrors.NewErrPythonCheckFailed("python", 1, "boom")
			},
			check: func(err error) bool { var target *builderrors.ErrPythonCheckFailed; return errors.As(err, &target) },
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newExportServiceFixture(t)
			testCase.arrange(t, fixture)

			_, err := fixture.export(testCase.framework)

			if !testCase.check(err) {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

// Review F01: a body an earlier export ported may no longer load. The first compile's load check fails on it, but
// every body is ported again before the real check, so the export goes on and replaces it.
func TestExportFrameworkPortsAgainWhenAnEarlierPortDoesNotLoad(t *testing.T) {
	fixture := newExportServiceFixture(t)
	fixture.compileService.errorsByCall[1] = builderrors.NewErrPythonCheckFailed("python", 1, "nodes/guard_body.py cannot be loaded")

	export, err := fixture.export("python")

	if err != nil {
		t.Fatalf("expected the export to port again and pass, got %v", err)
	}
	if len(fixture.compileService.targetNames) != 2 || !export.Checked || len(export.PortedNodes) != 2 {
		t.Errorf("expected two compiles and both bodies ported again, got %v %+v", fixture.compileService.targetNames, export)
	}
	guardBody, err := fixture.projectStore.ReadFile("exports/python/nodes/guard_body.py")
	if err != nil || !strings.Contains(string(guardBody), "def body(") {
		t.Errorf("expected the new port written, got %q %v", guardBody, err)
	}
}

func TestParsePythonBodyOutputChecksTheAnswer(t *testing.T) {
	llmNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}
	transformNode := designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform}
	testCases := []struct {
		name        string
		node        designmodels.SpecNode
		raw         string
		wantProblem string
	}{
		{name: "valid llm port", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return p","prompt_md":"Say it.","notes":""}`},
		{name: "not json", node: llmNode, raw: `nope`, wantProblem: "the answer is not the python_body JSON object"},
		{name: "extra field", node: llmNode, raw: `{"node_id":"draft","body_py":"x","prompt_md":"p","notes":"","more":1}`, wantProblem: "unknown field"},
		{name: "missing notes", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(","prompt_md":"p"}`, wantProblem: "all required"},
		{name: "wrong node", node: llmNode, raw: `{"node_id":"guard","body_py":"def build_prompt(","prompt_md":"p","notes":""}`, wantProblem: `node_id must be "draft"`},
		{name: "empty body", node: llmNode, raw: `{"node_id":"draft","body_py":"  ","prompt_md":"p","notes":""}`, wantProblem: "body_py is empty"},
		{name: "body instead of build_prompt", node: llmNode, raw: `{"node_id":"draft","body_py":"def body(i, c): pass","prompt_md":"p","notes":""}`, wantProblem: "must define def build_prompt("},
		{name: "nul byte", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(\u0000","prompt_md":"p","notes":""}`, wantProblem: "body_py is not valid text"},
		{name: "nul in prompt", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return p","prompt_md":"p\u0000q","notes":""}`, wantProblem: "prompt_md is not valid text"},
		{name: "nul in notes", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return p","prompt_md":"p","notes":"n\u0000"}`, wantProblem: "notes is not valid text"},
		{name: "llm without prompt", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return p","notes":""}`, wantProblem: "prompt_md is empty; llm nodes need a prompt"},
		{name: "llm with whitespace prompt", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return p","prompt_md":" \n ","notes":""}`, wantProblem: "prompt_md is empty; llm nodes need a prompt"},
		{name: "prompt for a transform", node: transformNode, raw: `{"node_id":"shape","body_py":"def body(i, c): pass","prompt_md":"p","notes":""}`, wantProblem: "prompt_md must be empty for a transform node"},
		{name: "notes over the limit", node: transformNode, raw: `{"node_id":"shape","body_py":"def body(i, c): pass","notes":"` + strings.Repeat("n", 2001) + `"}`, wantProblem: "notes is 2001 bytes; the limit is 2000"},
		{name: "trailing data", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(","prompt_md":"p","notes":""} {}`, wantProblem: "more data"},
		{name: "await kept from typescript", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return await x","prompt_md":"p","notes":""}`, wantProblem: "synchronous"},
		{name: "async def", node: llmNode, raw: `{"node_id":"draft","body_py":"async def build_prompt(p, i):\n  return p","prompt_md":"p","notes":""}`, wantProblem: "synchronous"},
		{name: "camelCase context name", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return context.nodeId","prompt_md":"p","notes":""}`, wantProblem: "context.nodeId"},
		{name: "snake_case context name is fine", node: llmNode, raw: `{"node_id":"draft","body_py":"def build_prompt(p, i):\n  return context.node_id + awaited","prompt_md":"p","notes":""}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, problem := build.ParsePythonBodyOutput(json.RawMessage(testCase.raw), testCase.node)

			if testCase.wantProblem == "" && problem != nil {
				t.Errorf("expected no problem, got %v", problem)
			}
			if testCase.wantProblem != "" && (problem == nil || !strings.Contains(problem.Error(), testCase.wantProblem)) {
				t.Errorf("expected a problem with %q, got %v", testCase.wantProblem, problem)
			}
		})
	}
}

// Review F02: the early check refuses an unknown framework and a spec the target cannot compile, and skips typescript.
func TestCheckFrameworkCanExport(t *testing.T) {
	refusal := builderrors.NewErrRenderingTemplate("agent-sdk", errors.New("more than one agent"))
	testCases := []struct {
		name           string
		framework      string
		compileRefusal error
		wantChecked    []string
		check          func(err error) bool
	}{
		{name: "typescript needs no dry run", framework: "", check: func(err error) bool { return err == nil }},
		{name: "crewai compiles", framework: "crewai", wantChecked: []string{"crewai"}, check: func(err error) bool { return err == nil }},
		{name: "agent-sdk refuses the spec", framework: "agent-sdk", compileRefusal: refusal, wantChecked: []string{"agent-sdk"}, check: func(err error) bool { return errors.Is(err, refusal) }},
		{name: "unknown framework", framework: "cobol", check: func(err error) bool {
			var target *sharederrors.ErrUnknownFramework
			return errors.As(err, &target)
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newExportServiceFixture(t)
			fixture.compileService.checkError = testCase.compileRefusal
			service := build.NewFrameworkExportService(types.FrameworkExportDependencies{CompileService: fixture.compileService},
				types.BuildSettings{ProjectDirectory: exportTestProjectDirectory}, testutil.DiscardLogger(), testutil.FixedClock())
			intent := &intakemodels.IntentContract{Assumptions: []intakemodels.Assumption{{Slot: intakemodels.FrameworkSlot, Value: testCase.framework}}}

			err := service.CheckFrameworkCanExport(newXPostingCompileSpec(), intent)

			if !testCase.check(err) {
				t.Errorf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(fixture.compileService.checkedTargets, testCase.wantChecked) {
				t.Errorf("expected dry runs %v, got %v", testCase.wantChecked, fixture.compileService.checkedTargets)
			}
		})
	}
}
