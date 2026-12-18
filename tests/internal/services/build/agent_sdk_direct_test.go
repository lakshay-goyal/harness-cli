package build_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T1: a block design compiles on the shared Node engine with the Agent SDK overlay, pinned package and Node range.
func TestAgentSDKBlockProjectCopiesTheSharedNodeEngineAndOverlay(t *testing.T) {
	target := newAgentSDKRealTargetForTest(t)
	store := storage.NewMemoryFileStore()
	spec := newAgentSDKJobSearchSpec()
	spec.Nodes = []designmodels.SpecNode{
		{ID: "daily", Kind: designmodels.NodeKindTrigger},
		{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Write news.", "model": "tier:fast"}},
		{ID: "approve", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "cli", "message": "Send?"}},
	}
	spec.Edges = [][2]string{{"daily", "write"}, {"write", "approve"}}
	result, err := target.Compile(spec, agentSDKJobSearchIntent(), store)
	if err != nil {
		t.Fatalf("compile block design: %v", err)
	}
	for _, wanted := range []string{
		"src/main.ts", "src/workflow.ts", "src/runtime/clock.ts", "src/forge/run_workflow.ts",
		"src/forge/run_agent.ts", "src/forge/blocks.ts", "src/forge/agent_sdk_proof.ts",
		"package.json", "package-lock.json",
	} {
		if _, err := store.ReadFile(wanted); err != nil {
			t.Errorf("expected %s in the product, got %v (files %v)", wanted, err, result.Files)
		}
	}
	pkg, _ := store.ReadFile("package.json")
	for _, wanted := range []string{`"@anthropic-ai/claude-agent-sdk": "0.3.332"`, `"node": ">=22.18.0"`, `"target": "agent-sdk"`} {
		if !strings.Contains(string(pkg), wanted) {
			t.Errorf("package.json misses %s:\n%s", wanted, pkg)
		}
	}
	lock, _ := store.ReadFile("package-lock.json")
	if !strings.Contains(string(lock), `"@anthropic-ai/claude-agent-sdk": "0.3.332"`) {
		t.Errorf("package-lock.json does not pin the SDK:\n%s", lock)
	}
	blocks, _ := store.ReadFile("src/forge/blocks.ts")
	if !strings.Contains(string(blocks), "runAgentStep(") {
		t.Error("blocks.ts must call the Agent SDK step runner")
	}
	for _, filePath := range result.Files {
		if strings.HasPrefix(filePath, "src/forge/") && strings.HasSuffix(filePath, ".test.ts") {
			t.Errorf("expected no engine helper test file in the product, got %s", filePath)
		}
	}
	if result.Target != "agent-sdk" {
		t.Errorf("target = %q, want agent-sdk", result.Target)
	}
}

// T1: the compile service's Agent SDK load check says built, not run while the SDK package is missing.
func TestAgentSDKCompileLoadCheckIsBuiltNotRunWhilePackageMissing(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	target := newAgentSDKRealTargetForTest(t)
	spec := newAgentSDKJobSearchSpec()
	spec.Nodes = []designmodels.SpecNode{
		{ID: "daily", Kind: designmodels.NodeKindTrigger},
		{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Write news."}},
	}
	spec.Edges = [][2]string{{"daily", "write"}}
	fixture := newCompileServiceFixture()
	fixture.specService.spec = spec
	intent := agentSDKJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	fixture.intentService.intent = intent
	fixture.nodeRunner.runResult = types.NodeRunResult{ExitCode: 0, Stdout: []byte(`{"ok":true,"nodes":2,"spec_hash":"` + typeScriptTargetTestHash + `"}` + "\n")}
	service, err := compiletarget.NewCompileService(fixture.specService, fixture.intentService, []types.CompileTarget{target},
		fixture.projectStore, func(string) types.FileStore { return outputStore }, fixture.nodeRunner, types.PythonCheckSettings{},
		compileTestCheckTimeout, testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Compile(context.Background(), "agent-sdk", "")
	if err != nil {
		t.Fatalf("compile service: %v", err)
	}
	if result.Checked || !result.BuiltNotRun || !strings.Contains(result.NotRunReason, "claude-agent-sdk") || !strings.HasPrefix(result.NotRunReason, "not checked: ") {
		t.Errorf("expected not checked built-not-run while package missing, got %+v", result)
	}
	if err := outputStore.WriteFile("node_modules/@anthropic-ai/claude-agent-sdk/package.json", []byte(`{"version":"0.3.332"}`)); err != nil {
		t.Fatal(err)
	}
	result, err = service.Compile(context.Background(), "agent-sdk", "")
	if err != nil {
		t.Fatalf("compile service installed: %v", err)
	}
	if result.BuiltNotRun || !result.Checked {
		t.Errorf("expected checked and ready with package installed, got %+v", result)
	}
}

// T1: npm ci runs in exports/agent-sdk only after a recorded yes; a no asks nobody and leaves the product built not run.
func TestAgentSDKNpmCiRunsAfterYesAndNotWithout(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	if err := projectStore.WriteFile("exports/agent-sdk/package.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := projectStore.WriteFile("exports/agent-sdk/package-lock.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	forgeStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(forgeStore), testutil.DiscardLogger(), testutil.FixedClock())
	runner := testutil.NewFakeProcessRunner()
	manifest := "exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk/package.json"
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if strings.Join(request.Command, " ") == "npm ci" {
			_ = projectStore.WriteFile(manifest, []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332"}`))
			return &testutil.FakeAnswer{}
		}
		if len(request.Command) >= 2 && request.Command[0] == "node" && request.Command[1] == "-e" {
			return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("ok\n")}}
		}
		return nil
	}
	service := build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		ProcessRunner: runner, ProjectStore: projectStore, Config: configService,
		CurrentTime: testutil.FixedClock(), Environment: []string{"PATH=/usr/bin"},
	})
	notAllowed, err := service.PrepareProductEnvironment(context.Background(), "agent-sdk", nil)
	if err != nil {
		t.Fatalf("without yes: %v", err)
	}
	if notAllowed.Status == types.ProductEnvironmentReady || len(runner.Requests) != 0 {
		t.Fatalf("without yes expected not ready and no npm run, got %+v and %v", notAllowed, runner.CommandLines())
	}
	// Record the yes and run again.
	questionID := "python_environment.agent-sdk"
	if err := configService.RecordDecision(sharedmodels.ConfigDecision{ID: questionID, Values: []string{sharedmodels.ConfirmAnswerYes}}); err != nil {
		t.Fatal(err)
	}
	ready, err := service.PrepareProductEnvironment(context.Background(), "agent-sdk", nil)
	if err != nil {
		t.Fatalf("with yes: %v", err)
	}
	if ready.Status != types.ProductEnvironmentReady {
		t.Fatalf("with yes expected ready, got %+v (%v)", ready, runner.CommandLines())
	}
	installRequests := []types.ProcessRequest{}
	for _, request := range runner.Requests {
		if strings.Join(request.Command, " ") == "npm ci" {
			installRequests = append(installRequests, request)
		}
	}
	if len(installRequests) != 1 || filepath.Base(installRequests[0].WorkingDirectory) != "agent-sdk" {
		t.Errorf("expected one npm ci in exports/agent-sdk, got %+v", runner.Requests)
	}
}

// T1: the direct Agent SDK strategy builds directly into exports/agent-sdk and marks the result tested.
func TestAgentSDKStrategyBuildsDirectlyIntoTheExport(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	environmentService := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady}}
	fixture.environmentService = environmentService
	result, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil))
	if err != nil {
		t.Fatalf("agent-sdk direct build: %v", err)
	}
	if len(fixture.compileService.targetNames) != 2 || fixture.compileService.targetNames[0] != "agent-sdk" || fixture.compileService.targetNames[1] != "agent-sdk" {
		t.Errorf("expected two direct agent-sdk compiles, got %v", fixture.compileService.targetNames)
	}
	if fixture.exportService.calls != 0 {
		t.Errorf("expected no legacy export calls, got %d", fixture.exportService.calls)
	}
	if result.TestStatus != shared.TestStatusTested || result.TestedFolder != "exports/agent-sdk" ||
		result.Export.TestStatus != shared.TestStatusTested || result.Export.TestStatus == shared.TestStatusConverted {
		t.Errorf("expected tested exports/agent-sdk, got %+v / %+v", result, result.Export)
	}
	if len(environmentService.Frameworks) == 0 || environmentService.Frameworks[0] != "agent-sdk" {
		t.Errorf("expected environment preparation for agent-sdk, got %v", environmentService.Frameworks)
	}
}

// Slice 22 re-review F1: a fresh compile marks BuiltNotRun because node_modules is absent, then the recorded-yes
// install makes the environment ready; after-<node> whole-workflow samples must still run.
func TestAgentSDKFreshCompileAfterReadyInstallRunsAfterNodeSamples(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	fixture.environmentService = &testutil.FakeProductEnvironmentService{
		Checked:  types.ProductEnvironment{Status: types.ProductEnvironmentReady},
		Prepared: types.ProductEnvironment{Status: types.ProductEnvironmentReady},
	}
	fixture.compileService.builtNotRunByCall = map[int]bool{1: true}
	stages := map[string]bool{}
	fixture.nodeRunner.onRun = func(request types.NodeRunRequest) {
		if len(request.Arguments) == 0 {
			return
		}
		path := request.Arguments[len(request.Arguments)-1]
		for _, part := range strings.Split(path, "case-") {
			if strings.HasSuffix(part, ".json") {
				stages[strings.TrimSuffix(part, ".json")] = true
			}
		}
	}

	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil)); err != nil {
		t.Fatalf("agent-sdk direct build after ready install: %v", err)
	}
	for _, stage := range []string{"preflight", "after-next_post", "after-draft", "after-guard", "after-approve", "after-publish", "after-record"} {
		if !stages[stage] {
			t.Errorf("expected sample run %s after ready install, got %v", stage, stages)
		}
	}
}

// T1: the real Agent SDK package runs in proof; without the package the proof mode prints not done, never passed.
func TestAgentSDKProofModeWithoutThePackageIsNotDone(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	project := t.TempDir()
	target := newAgentSDKRealTargetForTest(t)
	spec := newAgentSDKJobSearchSpec()
	spec.Nodes = []designmodels.SpecNode{
		{ID: "daily", Kind: designmodels.NodeKindTrigger},
		{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Write news."}},
	}
	spec.Edges = [][2]string{{"daily", "write"}}
	store := storage.NewLocalFileStore(project)
	if _, err := target.Compile(spec, agentSDKJobSearchIntent(), store); err != nil {
		t.Fatal(err)
	}
	casePath := filepath.Join(project, "case.json")
	caseDoc := `{"schema_version":1,"id":"missing","run_id":"run-20270104T090000-000001","now":"2027-01-04T09:00:00Z","answers":{"models":{"*":[{"returns":{"text":"Summary"}}]}}}`
	if err := os.WriteFile(casePath, []byte(caseDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), nodeCommand, "src/main.ts", "--proof", casePath)
	cmd.Dir = project
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("proof mode: %v\n%s", err, out)
	}
	line := string(out)
	for _, wanted := range []string{`"status":"not_done"`, `"framework":"agent-sdk"`, `"framework_steps":0`, "Agent SDK is not installed"} {
		if !strings.Contains(line, wanted) {
			t.Errorf("proof output misses %s: %s", wanted, line)
		}
	}
}

// M2: the simple single-agent project answers --proof with the real SDK step and reports its guard facts.
func TestAgentSDKSimpleProofModeRunsTheAgentAndReportsGuardFacts(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	project := t.TempDir()
	target := newAgentSDKRealTargetForTest(t)
	spec := newAgentSDKMinimalSpec()
	store := storage.NewLocalFileStore(project)
	if _, err := target.Compile(spec, agentSDKJobSearchIntent(), store); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(project, "node_modules", "@anthropic-ai", "claude-agent-sdk")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332","type":"module","main":"index.mjs"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `export async function* query({ options }) {
  const probe = Array.isArray(options.allowedTools) && options.allowedTools.length === 1 &&
    options.allowedTools[0] === "Read" && Array.isArray(options.tools) && options.tools.includes("Read");
  yield { type: "system", subtype: "init", session_id: "simple-session" };
  if (probe) {
    const hook = options.hooks?.PreToolUse?.[0]?.hooks?.[0];
    if (typeof hook === "function") {
      await hook({ tool_name: "Read", tool_input: { file_path: "package.json" }, tool_use_id: "probe-1" });
      await hook({ tool_name: "Read", tool_input: { file_path: "package.json" }, tool_use_id: "probe-2" });
    }
    if (options.abortController?.signal.aborted) throw new Error("aborted by guard");
    yield { type: "result", subtype: "error_max_turns", is_error: true, errors: ["max turns"], session_id: "simple-session" };
    return;
  }
  yield { type: "result", subtype: "success", is_error: false, session_id: "simple-session", result: "SDK summary",
    usage: { input_tokens: 10, output_tokens: 5, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "proof-model": { inputTokens: 10, outputTokens: 5, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.mjs"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	casePath := filepath.Join(project, "case.json")
	caseDoc := `{"schema_version":1,"id":"simple-run","nodes_total":1,"run_id":"run-20270104T090000-000001","now":"2027-01-04T09:00:00Z","expect":{"status":"succeeded"},"answers":{"models":{"*":[{"returns":{"text":"Summary of Proof News: AI agents ship"}}]}}}`
	if err := os.WriteFile(casePath, []byte(caseDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	output, stderr, exitCode := typeScriptNodeRun(t, nodeCommand, project, "src/main.ts", "--proof", casePath)
	if exitCode != 0 {
		t.Fatalf("simple proof exited %d:\nstdout:\n%s\nstderr:\n%s", exitCode, output, stderr)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var line map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &line); err != nil {
		t.Fatalf("simple proof output is not JSON: %v\n%s", err, output)
	}
	if line["status"] != "succeeded" || line["framework"] != "agent-sdk" || line["framework_steps"] != float64(1) {
		t.Errorf("expected a succeeded agent-sdk simple proof with framework_steps 1, got %v", line)
	}
	proofChecked, proofCheckedOK := line["agent_proof_checked"].(bool)
	toolsOnly, toolsOnlyOK := line["agent_tools_only_allowed"].(bool)
	stoppedAtLimit, stoppedAtLimitOK := line["agent_stopped_at_limit"].(bool)
	if !proofCheckedOK || !proofChecked || !toolsOnlyOK || !toolsOnly ||
		!stoppedAtLimitOK || !stoppedAtLimit || line["agent_tool_calls"] != float64(1) {
		t.Errorf("expected the simple proof guard facts, got %v", line)
	}
	runs, _ := line["runs"].([]any)
	if len(runs) != 1 {
		t.Fatalf("expected one proof run, got %v", line["runs"])
	}
	run, _ := runs[0].(map[string]any)
	outputs, _ := run["outputs"].(map[string]any)
	nodeOutput, _ := outputs["read_notes"].(map[string]any)
	if nodeOutput["text"] != "Summary of Proof News: AI agents ship" {
		t.Errorf("expected the recorded answer in the simple proof output, got %v", run["outputs"])
	}
}

// B1: the Agent SDK preflight proof case carries a recorded model answer for an agent.task block.
func TestAgentSDKPreflightCaseCarriesAModelAnswerForAnAgentTaskBlock(t *testing.T) {
	spec := newAgentSDKJobSearchSpec()
	spec.Nodes = []designmodels.SpecNode{
		{ID: "daily", Kind: designmodels.NodeKindTrigger},
		{ID: "task", Kind: designmodels.NodeKindAgent, Block: "agent.task",
			Settings: map[string]any{"prompt": "Find news.", "tools": []any{"web_search"}}},
	}
	spec.Edges = [][2]string{{"daily", "task"}}
	fixture := newBuildServiceFixture(t, spec)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	fixture.environmentService = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady}}
	foundAnswer := false
	sawNodesTotal := false
	fixture.nodeRunner.onRun = func(request types.NodeRunRequest) {
		if len(request.Arguments) == 0 {
			return
		}
		content, err := os.ReadFile(request.Arguments[len(request.Arguments)-1])
		if err != nil {
			return
		}
		var document struct {
			NodesTotal int            `json:"nodes_total"`
			Answers    map[string]any `json:"answers"`
		}
		if json.Unmarshal(content, &document) != nil {
			return
		}
		if document.NodesTotal == len(spec.Nodes) {
			sawNodesTotal = true
		}
		models, _ := document.Answers["models"].(map[string]any)
		answers, _ := models["*"].([]any)
		if len(answers) > 0 {
			foundAnswer = true
		}
	}
	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil)); err != nil {
		t.Fatalf("agent-sdk direct build: %v", err)
	}
	if !foundAnswer || !sawNodesTotal {
		t.Errorf("expected a preflight sample case with nodes_total %d and a model answer for agent.task; got answer=%v nodes=%v", len(spec.Nodes), foundAnswer, sawNodesTotal)
	}
}

// Slice 22 F1: a failing simple product proof run never reports its guard as checked.
func TestAgentSDKSimpleProofFailingProductReportsCheckedFalse(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	project := t.TempDir()
	target := newAgentSDKRealTargetForTest(t)
	spec := newAgentSDKMinimalSpec()
	store := storage.NewLocalFileStore(project)
	if _, err := target.Compile(spec, agentSDKJobSearchIntent(), store); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(project, "node_modules", "@anthropic-ai", "claude-agent-sdk")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332","type":"module","main":"index.mjs"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	failingScript := `export async function* query() {
  yield { type: "system", subtype: "init", session_id: "fail-session" };
  yield { type: "result", subtype: "error_during_execution", is_error: true, errors: ["boom"], session_id: "fail-session" };
}`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.mjs"), []byte(failingScript), 0o644); err != nil {
		t.Fatal(err)
	}
	casePath := filepath.Join(project, "case.json")
	caseDoc := `{"schema_version":1,"id":"simple-fail","nodes_total":1,"run_id":"run-20270104T090000-000001","now":"2027-01-04T09:00:00Z","expect":{"status":"failed"},"answers":{"models":{"*":[{"returns":{"text":"unused"}}]}}}`
	if err := os.WriteFile(casePath, []byte(caseDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	output, stderr, exitCode := typeScriptNodeRun(t, nodeCommand, project, "src/main.ts", "--proof", casePath)
	if exitCode != 0 {
		t.Fatalf("failing proof exited %d:\nstdout:\n%s\nstderr:\n%s", exitCode, output, stderr)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var line map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &line); err != nil {
		t.Fatalf("proof output is not JSON: %v\n%s", err, output)
	}
	proofChecked, proofCheckedOK := line["agent_proof_checked"].(bool)
	if line["status"] != "failed" || !proofCheckedOK || proofChecked || line["agent_tool_calls"] != float64(0) {
		t.Errorf("a failing simple product must report checked false and no tool calls, got %v", line)
	}
}

// Slice 22 F1: a zero-tool run and a failed guard probe never report agent_proof_checked true.
func TestAgentSDKSimpleProofFailedProbeReportsCheckedFalse(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	project := t.TempDir()
	target := newAgentSDKRealTargetForTest(t)
	spec := newAgentSDKMinimalSpec()
	store := storage.NewLocalFileStore(project)
	if _, err := target.Compile(spec, agentSDKJobSearchIntent(), store); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(project, "node_modules", "@anthropic-ai", "claude-agent-sdk")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332","type":"module","main":"index.mjs"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `export async function* query() {
  yield { type: "system", subtype: "init", session_id: "probe-fail" };
  yield { type: "result", subtype: "error_during_execution", is_error: true, errors: ["probe failed"], session_id: "probe-fail" };
}`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.mjs"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	casePath := filepath.Join(project, "case.json")
	caseDoc := `{"schema_version":1,"id":"simple-zero","nodes_total":1,"run_id":"run-20270104T090000-000001","now":"2027-01-04T09:00:00Z","answers":{"models":{"*":[{"returns":{"text":"hello"}}]}}}`
	if err := os.WriteFile(casePath, []byte(caseDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	output, stderr, exitCode := typeScriptNodeRun(t, nodeCommand, project, "src/main.ts", "--proof", casePath)
	if exitCode != 0 {
		t.Fatalf("proof exited %d:\nstdout:\n%s\nstderr:\n%s", exitCode, output, stderr)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var line map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &line); err != nil {
		t.Fatalf("proof output is not JSON: %v\n%s", err, output)
	}
	proofChecked, proofCheckedOK := line["agent_proof_checked"].(bool)
	if !proofCheckedOK || proofChecked {
		t.Errorf("a failed probe must leave agent_proof_checked false, got %v", line)
	}
}
