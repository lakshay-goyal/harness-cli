package build_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	python "harness_cli/compile-target/python"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// langGraphBlockSpec is the news-email design built from blocks with a branch, agent.task and code.custom.
func langGraphBlockSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Target:  &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer},
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 7 * * *", "tz": "UTC"}},
			{ID: "fetch_news", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": "https://example.com/feed.xml"}},
			{ID: "new_items", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}, In: map[string]string{"items": "fetch_news.out.items"}},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition",
				Settings: map[string]any{"field": "items", "not_equals": []any{}, "true_node": "write_summary", "false_node": "nothing_new"},
				In:       map[string]string{"items": "new_items.out.items"}},
			{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write", Role: "News editor", Goal: "Summarise the news.", Backstory: "You edit a news digest.",
				Settings: map[string]any{"prompt": "Summarise the news items."}, In: map[string]string{"items": "new_items.out.items"}},
			{ID: "research", Kind: designmodels.NodeKindAgent, Block: "agent.task", Settings: map[string]any{"prompt": "Find today's news.", "tools": []any{"web_search"}, "step_cap": float64(5)},
				In: map[string]string{"text": "write_summary.out.text"}},
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "cli", "message": "Send the news email?"}, In: map[string]string{"text": "research.out.text"}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, Block: "code.custom", Settings: map[string]any{"source": "def body(inputs, context):\n    return {\"ok\": True}\n", "language": "python"}},
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Settings: map[string]any{"to": "owner@example.com", "subject": "News", "body": "{{ write_summary.out.text }}"}},
			{ID: "nothing_new", Kind: designmodels.NodeKindAction, Block: "log.write", Settings: map[string]any{"message": "nothing new", "level": "info"}},
		},
		Edges: [][2]string{
			{"start", "fetch_news"}, {"fetch_news", "new_items"}, {"new_items", "has_news"},
			{"has_news", "write_summary"}, {"has_news", "nothing_new"}, {"write_summary", "research"},
			{"research", "ask"}, {"ask", "shape"}, {"shape", "send"},
		},
	}
}

// T1/T5: LangGraph is built directly through the Python family, without a TypeScript intermediate or port run.
func TestLangGraphStrategyBuildsDirectlyWithTheBuilderAndNoTypeScriptIntermediate(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer}
	pythonRunner := &directBuildFakePythonRunner{}
	dependencies := directBuildDependencies(fixture, nil, pythonRunner)
	strategies := build.NewBuildStrategies(dependencies, fixture.settings, testutil.DiscardLogger(), fixture.clock)

	result, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner))

	if err != nil {
		t.Fatalf("expected the LangGraph build to pass, got %v", err)
	}
	if !reflect.DeepEqual(fixture.compileService.targetNames, []string{"langgraph", "langgraph"}) {
		t.Errorf("expected two LangGraph compiles, got %v", fixture.compileService.targetNames)
	}
	if fixture.exportService.calls != 0 {
		t.Errorf("expected no legacy export or port run, got %d", fixture.exportService.calls)
	}
	for _, request := range fixture.coreAdapter.requests {
		if string(request.OutputSchemaJSON) != string(assets.PythonBodySchemaJSON) {
			t.Errorf("expected the python_body schema for LangGraph, got %s", request.OutputSchemaJSON)
		}
		if !strings.Contains(request.Prompt, "in Python") || strings.Contains(request.Prompt, "TypeScript") {
			t.Errorf("expected a Python-only builder prompt, got %q", request.Prompt)
		}
	}
	if result.Export.Framework != "langgraph" || !result.Export.Exported || result.Export.TestStatus != shared.TestStatusTested || result.Export.TestedFolder != "exports/langgraph" {
		t.Errorf("expected a tested LangGraph export, got %+v", result.Export)
	}
	if result.TestStatus != shared.TestStatusTested || result.TestedFolder != "exports/langgraph" || !result.GateApproved {
		t.Errorf("expected tested LangGraph result and gate, got %+v", result)
	}
	if _, readErr := fixture.memoryStore.ReadFile("exports/langgraph/tests/fixtures/guard/mutants/duplicate_post.json"); readErr != nil {
		t.Errorf("expected the shared case copied into exports/langgraph, got %v", readErr)
	}
}

// T1/T5/T6: the LangGraph compile writes pinned requirements, design edges, label/hash, blocks and a real graph.
func TestLangGraphCompileWritesPinnedRequirementsEdgesLabelHashAndBlocks(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	target, err := python.NewTarget("langgraph", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the LangGraph target: %v", err)
	}
	intent := testutil.NewJobSearchIntent()
	if problems := target.CheckSpec(langGraphBlockSpec(), intent); len(problems) > 0 {
		t.Fatalf("expected CheckSpec to accept the LangGraph demo blocks, got %+v", problems)
	}

	result, err := target.Compile(langGraphBlockSpec(), intent, outputStore)

	if err != nil {
		t.Fatalf("expected the LangGraph demo to compile, got %v", err)
	}
	requirements := typeScriptTargetReadFile(t, outputStore, "requirements.txt")
	for _, line := range []string{"langgraph==1.3.4", "mcp==1.30.0"} {
		if !strings.Contains(requirements, line) {
			t.Errorf("requirements.txt = %q, want %q", requirements, line)
		}
	}
	if exists, _ := outputStore.FileExists("src/main.ts"); exists {
		t.Error("the LangGraph export must have no TypeScript intermediate")
	}
	orchestrator := typeScriptTargetReadFile(t, outputStore, "orchestrator.py")
	for _, wanted := range []string{`FRAMEWORK = "langgraph"`, "workflow.edges", "add_conditional_edges", "build_graph", "checkpoint"} {
		if !strings.Contains(orchestrator, wanted) {
			t.Errorf("orchestrator must contain %q", wanted)
		}
	}
	workflowText := typeScriptTargetReadFile(t, outputStore, python.WorkflowFile)
	var workflow struct {
		Framework string           `json:"framework"`
		SpecHash  string           `json:"spec_hash"`
		Edges     [][]string       `json:"edges"`
		Nodes     []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(workflowText), &workflow); err != nil {
		t.Fatalf("forge_workflow.json is not JSON: %v", err)
	}
	if workflow.Framework != "langgraph" || workflow.SpecHash != typeScriptTargetTestHash {
		t.Errorf("framework/hash = %q/%q, want langgraph/%s", workflow.Framework, workflow.SpecHash, typeScriptTargetTestHash)
	}
	wantEdges := [][]string{}
	for _, edge := range langGraphBlockSpec().Edges {
		wantEdges = append(wantEdges, []string{edge[0], edge[1]})
	}
	if !reflect.DeepEqual(workflow.Edges, wantEdges) {
		t.Errorf("edges = %v, want the design edges %v", workflow.Edges, wantEdges)
	}
	byID := map[string]map[string]any{}
	for _, node := range workflow.Nodes {
		byID[node["id"].(string)] = node
	}
	if byID["research"]["block"] != "agent.task" || byID["ask"]["block"] != "approval.ask" || byID["write_summary"]["block"] != "text.write" {
		t.Errorf("AI and approval blocks must compile for LangGraph: %v %v %v", byID["research"], byID["ask"], byID["write_summary"])
	}
	if byID["has_news"]["block"] != "flow.condition" {
		t.Errorf("flow.condition must compile for LangGraph: %v", byID["has_news"])
	}
	shapeBody := typeScriptTargetReadFile(t, outputStore, "nodes/shape_body.py")
	if !strings.Contains(shapeBody, `return {"ok": True}`) {
		t.Errorf("code.custom must write Python into the body, got %q", shapeBody)
	}
	for _, file := range result.Files {
		if strings.HasPrefix(file, "src/") {
			t.Errorf("the LangGraph export must have no src/ file, got %q", file)
		}
	}
	detection := productDetectionForTest(t, result, outputStore)
	if detection != "langgraph" {
		t.Errorf("the compiled LangGraph product was detected as %q", detection)
	}
}

// productDetectionForTest detects the framework of a product compiled into a memory store.
func productDetectionForTest(t *testing.T, _ buildmodels.CompileResult, store types.FileStore) string {
	t.Helper()
	return compiletarget.DetectFramework(store, ".", typeScriptTargetTestHash).Framework
}

// T5/T6: code.custom refuses TypeScript in LangGraph, and agent.task/approval.ask/text.write are supported there.
func TestLangGraphCodeCustomRefusesTypeScriptAndSupportsBlocks(t *testing.T) {
	target, err := python.NewTarget("langgraph", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the LangGraph target: %v", err)
	}
	spec := langGraphBlockSpec()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "shape" {
			spec.Nodes[index].Settings["language"] = "typescript"
		}
	}
	problems := target.CheckSpec(spec, testutil.NewJobSearchIntent())
	if len(problems) == 0 || !strings.Contains(problems[0].Message, "python") {
		t.Errorf("expected code.custom language refused for LangGraph, got %+v", problems)
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range []string{"agent.task", "approval.ask", "text.write", "code.custom", "flow.condition"} {
		if !catalogue.FrameworkSupports("langgraph", block) {
			t.Errorf("expected %s supported for LangGraph", block)
		}
	}
}

// T5: the compile service check for LangGraph does not add TypeScript target problems.
func TestCheckSpecForFrameworkLangGraphDoesNotCallTypeScriptTarget(t *testing.T) {
	tsTarget := &directBuildCountingTarget{name: "typescript", problems: []designmodels.SpecValidationProblem{{Path: "nodes[0].uses", Message: "typescript says no"}}}
	langTarget := &directBuildCountingTarget{name: "langgraph"}
	fixture := newCompileServiceFixture()
	fixture.targets = []types.CompileTarget{langTarget, tsTarget}
	checker, isChecker := fixture.build(t).(types.SpecBuildChecker)
	if !isChecker {
		t.Fatal("expected the compile service to be the build check")
	}
	problems, err := checker.CheckSpecForFramework("langgraph", newXPostingCompileSpec(), testutil.NewXPostingIntent())
	if err != nil || len(problems) != 0 {
		t.Errorf("expected langgraph to pass without TypeScript problems, got %+v and %v", problems, err)
	}
	if langTarget.calls != 1 || tsTarget.calls != 0 {
		t.Errorf("expected one langgraph check and no TypeScript check, got %d and %d", langTarget.calls, tsTarget.calls)
	}
}

// T5 (S01-057): the detector requires the LangGraph graph to be built from the design's edges.
func TestLangGraphDetectorRequiresAGraphBuiltFromDesignEdges(t *testing.T) {
	product := compileFrameworkProduct(t, "langgraph")
	if detection := product.detect(); detection.Framework != "langgraph" {
		t.Fatalf("the compiled LangGraph product was detected as %q (%q)", detection.Framework, detection.Reasons)
	}
	orchestratorPath := product.filePath("orchestrator.py")
	content, err := product.store.ReadFile(orchestratorPath)
	if err != nil {
		t.Fatal(err)
	}
	straightLine := strings.ReplaceAll(string(content), "workflow.edges", "[]")
	if err := product.store.WriteFile(orchestratorPath, []byte(straightLine)); err != nil {
		t.Fatal(err)
	}

	detection := product.detect()

	if detection.Framework != "" {
		t.Errorf("a straight-line orchestrator was still detected as %q", detection.Framework)
	}
	requireReasonNaming(t, detection, "orchestrator.py", "graph", "edges")
}

// T5: every CheckSpec accepted spec and the demo design compile for LangGraph.
func TestDemoAndAcceptedSpecsCompileForLangGraph(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for name, spec := range oneCheckExampleSpecs(t) {
		frameworkSpec := oldSpecWithTarget(spec, "langgraph")
		if len(targets["langgraph"].CheckSpec(frameworkSpec, testutil.NewXPostingIntent())) > 0 {
			continue
		}
		if _, err := targets["langgraph"].Compile(frameworkSpec, testutil.NewXPostingIntent(), storage.NewMemoryFileStore()); err != nil {
			t.Errorf("%s must compile for langgraph: %v", name, err)
		}
	}
	if _, err := targets["langgraph"].Compile(oldSpecWithTarget(newXPostingCompileSpec(), "langgraph"), testutil.NewXPostingIntent(), storage.NewMemoryFileStore()); err != nil {
		t.Errorf("demo x-posting design must compile for LangGraph: %v", err)
	}
	if _, err := targets["langgraph"].Compile(langGraphBlockSpec(), testutil.NewJobSearchIntent(), storage.NewMemoryFileStore()); err != nil {
		t.Errorf("demo news-email design must compile for LangGraph: %v", err)
	}
}

// T6: the glossary, framework page and slice notes document the real LangGraph graph and approval state.
func TestLangGraphDocsAndGlossaryAreUpdated(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	glossary, err := os.ReadFile(filepath.Join(root, "docs", "glossary.md"))
	if err != nil {
		t.Fatalf("could not read docs/glossary.md: %v", err)
	}
	for _, term := range []string{"LangGraph graph", "LangGraph approval checkpoint"} {
		if !strings.Contains(string(glossary), term) {
			t.Errorf("docs/glossary.md must define %q", term)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "features", "012-harness-quality", "reviews", "slice-21-notes.md")); err != nil {
		t.Errorf("slice-21-notes.md is missing: %v", err)
	}
	page, err := os.ReadFile(filepath.Join(root, "internal", "assets", "frameworks", "langgraph.md"))
	if err != nil {
		t.Fatalf("could not read the LangGraph page: %v", err)
	}
	for _, wanted := range []string{"stategraph", "edges", "approval", "checkpoint"} {
		if !strings.Contains(strings.ToLower(string(page)), wanted) {
			t.Errorf("the LangGraph framework page must mention %q", wanted)
		}
	}
}

// T5: the LangGraph load check needs framework_available true and the pinned version.
func TestLangGraphLoadCheckNeedsFrameworkAvailableTrueAndPinnedVersion(t *testing.T) {
	pinnedVersion := readFrameworkVersions(t).Frameworks["langgraph"].Version
	for _, testCase := range []struct {
		name      string
		available string
		version   string
		wantReady bool
	}{
		{name: "available at pinned version", available: "true", version: pinnedVersion, wantReady: true},
		{name: "not installed", available: "false", version: "", wantReady: false},
		{name: "other version", available: "true", version: "1.3.3", wantReady: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(
				`{"check":"ok","framework":"langgraph","nodes":5,"spec_hash":"` + typeScriptTargetTestHash +
					`","framework_available":` + testCase.available + `,"framework_version":"` + testCase.version + `"}` + "\n")}}
			fixture := newPythonCompileFixture("langgraph", runner)
			fixture.pythonCheck.EnvironmentChecker = &testutil.FakeProductEnvironmentService{
				Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: compileTestEnvironmentPython},
			}
			compileService := fixture.build(t)
			result, err := compileService.Compile(context.Background(), "langgraph", "/project/exports/langgraph")
			if err != nil {
				t.Fatalf("expected compile to finish, got %v", err)
			}
			if result.BuiltNotRun == testCase.wantReady {
				t.Errorf("built_not_run = %v, want ready=%v", result.BuiltNotRun, testCase.wantReady)
			}
		})
	}
}

// M3: an agent.task never gets a send or write tool: CheckSpec refuses a write tool and accepts a read one.
func TestLangGraphAgentTaskRefusesWriteToolsInCheckSpec(t *testing.T) {
	target, err := python.NewTarget("langgraph", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the LangGraph target: %v", err)
	}
	for _, tool := range []string{"gmail.send", "gmail.delete_file", "send_email", "http.write"} {
		spec := langGraphBlockSpec()
		for index := range spec.Nodes {
			if spec.Nodes[index].ID == "research" {
				spec.Nodes[index].Settings["tools"] = []any{tool}
			}
		}
		problems := target.CheckSpec(spec, testutil.NewJobSearchIntent())
		if len(problems) == 0 || !strings.Contains(problems[0].Message, "read") || !strings.Contains(problems[0].Path, "settings.tools[0]") {
			t.Errorf("tool %q should be refused as not read-only, got %+v", tool, problems)
		}
	}
	for _, tool := range []string{"gmail.list_messages", "web_search", "http_read"} {
		spec := langGraphBlockSpec()
		for index := range spec.Nodes {
			if spec.Nodes[index].ID == "research" {
				spec.Nodes[index].Settings["tools"] = []any{tool}
			}
		}
		if problems := target.CheckSpec(spec, testutil.NewJobSearchIntent()); len(problems) != 0 {
			t.Errorf("read tool %q should be accepted, got %+v", tool, problems)
		}
	}
}

// m2: the Go and Python read-only tool word splitters agree on digit-containing names and stay safe.
func TestReadOnlyToolWordSplittingParityTable(t *testing.T) {
	testCases := []struct {
		name            string
		operationResult string
		toolResult      string
	}{
		{name: "list2items", operationResult: "ok", toolResult: "ok"},
		{name: "list2Items", operationResult: "ok", toolResult: "ok"},
		{name: "list_2_items", operationResult: "ok", toolResult: "ok"},
		{name: "gmail.list2items", operationResult: "ok", toolResult: "ok"},
		{name: "2list", operationResult: "ok", toolResult: "ok"},
		{name: "HTTP2Server", operationResult: "not_read", toolResult: "ok"},
		{name: "v2", operationResult: "not_read", toolResult: "ok"},
		{name: "send2list", operationResult: "changes", toolResult: "write"},
		{name: "SEND2list", operationResult: "changes", toolResult: "write"},
		{name: "list2send", operationResult: "changes", toolResult: "write"},
		{name: "list2SEND", operationResult: "changes", toolResult: "write"},
		{name: "read2write", operationResult: "changes", toolResult: "write"},
		{name: "delete2item", operationResult: "changes", toolResult: "write"},
		{name: "gmail.send2list", operationResult: "changes", toolResult: "refused"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			operationProblem := definitions.ReadOnlyOperationProblem(testCase.name)
			switch testCase.operationResult {
			case "ok":
				if operationProblem != "" {
					t.Errorf("operation %q should be allowed, got %q", testCase.name, operationProblem)
				}
			case "changes":
				if !strings.Contains(operationProblem, "changes data") {
					t.Errorf("operation %q should be refused as changing data, got %q", testCase.name, operationProblem)
				}
			default:
				if !strings.Contains(operationProblem, "is not a read operation") {
					t.Errorf("operation %q should be refused as not a read, got %q", testCase.name, operationProblem)
				}
			}

			toolProblem := definitions.AgentTaskToolProblem(testCase.name)
			switch testCase.toolResult {
			case "ok":
				if toolProblem != "" {
					t.Errorf("tool %q should be allowed, got %q", testCase.name, toolProblem)
				}
			case "write":
				if !strings.Contains(toolProblem, "not read-only") {
					t.Errorf("tool %q should be refused as not read-only, got %q", testCase.name, toolProblem)
				}
			default:
				if !strings.Contains(toolProblem, "is refused") || !strings.Contains(toolProblem, "changes data") {
					t.Errorf("tool %q should be refused as changing data, got %q", testCase.name, toolProblem)
				}
			}
		})
	}
}

// M2: a LangGraph orchestrator that only mentions workflow.edges and add_conditional_edges in a docstring, string
// or inline comment is not detected as a LangGraph product.
func TestLangGraphDetectorIgnoresEdgeTokensInDocstringsAndComments(t *testing.T) {
	for name, source := range map[string]string{
		"docstring only": "'''workflow.edges add_conditional_edges'''\nFRAMEWORK = \"langgraph\"\n",
		"string literal": "FRAMEWORK = \"langgraph\"\nNOTE = \"workflow.edges add_conditional_edges\"\n",
		"inline comment": "FRAMEWORK = \"langgraph\"\nx = 1  # workflow.edges add_conditional_edges\n",
	} {
		t.Run(name, func(t *testing.T) {
			product := compileFrameworkProduct(t, "langgraph")
			if err := product.store.WriteFile(product.filePath("orchestrator.py"), []byte(source)); err != nil {
				t.Fatal(err)
			}

			detection := product.detect()

			if detection.Framework != "" {
				t.Errorf("a product with the edge tokens only in a %s was still detected as %q", name, detection.Framework)
			}
			requireReasonNaming(t, detection, "orchestrator.py", "graph", "edges")
		})
	}
}
