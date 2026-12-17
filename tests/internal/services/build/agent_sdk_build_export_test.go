package build_test

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// agentSDKTestSpecService answers the spec calls of the real compile service.
type agentSDKTestSpecService struct {
	types.SpecService
	spec *designmodels.WorkflowSpec
}

func (service *agentSDKTestSpecService) GetSpec(string) (*designmodels.WorkflowSpec, error) {
	return service.spec, nil
}

func (service *agentSDKTestSpecService) CheckSpec(*designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	return nil
}

// agentSDKRealBuildNodeRunner plays node for compile checks, sample runs and L1 test files.
type agentSDKRealBuildNodeRunner struct {
	requests  []types.NodeRunRequest
	checkHash string
	nodeCount int
}

func (runner *agentSDKRealBuildNodeRunner) Run(_ context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	if slices.Contains(request.Arguments, "--check") {
		line := fmt.Sprintf(`{"ok":true,"nodes":%d,"spec_hash":"%s"}`, runner.nodeCount, runner.checkHash)
		return types.NodeRunResult{ExitCode: 0, Stdout: []byte(line + "\n")}, nil
	}
	if slices.Contains(request.Arguments, "--test") {
		return types.NodeRunResult{ExitCode: 0, Stdout: []byte(l1PassingReport)}, nil
	}
	return types.NodeRunResult{ExitCode: 0}, nil
}

func (runner *agentSDKRealBuildNodeRunner) CheckVersion(context.Context) (string, error) {
	return "v22.18.0", nil
}

// Slice 22 B2: a fresh Agent SDK build generates tests and fixtures under exports/agent-sdk and runs L1 there,
// never overwriting the project root's tests.
func TestAgentSDKDirectBuildGeneratesAndRunsTestsInTheExport(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "export-build", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "log", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectWrite,
				Settings: map[string]any{"message": "hello", "level": "info"}, IdempotencyKey: "sha256(run_id)"},
			{ID: "guard", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"},
				In: map[string]string{"value": "log.out.logged"}, OnFail: "stop"},
		},
		Edges: [][2]string{{"start", "log"}, {"log", "guard"}},
	}
	projectRoot := t.TempDir()
	projectStore := storage.NewLocalFileStore(projectRoot)
	const rootSentinel = "// root sentinel\n"
	if err := projectStore.WriteFile("tests/nodes/guard.test.ts", []byte(rootSentinel)); err != nil {
		t.Fatal(err)
	}
	if err := projectStore.WriteFile(agentSDKManifestPath, []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332"}`)); err != nil {
		t.Fatal(err)
	}
	fixture := newBuildServiceFixture(t, spec)
	fixture.projectStore = projectStore
	fixture.settings.ProjectDirectory = projectRoot
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	fixture.environmentService = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady}}
	checkBody := "export async function body(inputs: Record<string, unknown>, context: { nodeId: string }): Promise<unknown> {\n  return { passed: true, failures: [] };\n}\n"
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{
		buildServiceAnswer(string(nodeBodyAnswer(t, "guard", checkBody, "", "built")), 0),
	}
	nodeRunner := &agentSDKRealBuildNodeRunner{checkHash: typeScriptTargetTestHash, nodeCount: len(spec.Nodes)}
	specService := &agentSDKTestSpecService{spec: spec}
	target := newAgentSDKRealTargetForTest(t)
	compileService, err := compiletarget.NewCompileService(specService, fixture.intentService, []types.CompileTarget{target},
		projectStore, func(directory string) types.FileStore { return storage.NewLocalFileStore(directory) },
		nodeRunner, types.PythonCheckSettings{}, compileTestCheckTimeout, testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	testGenerationService, err := build.NewTestGenerationService(assets.NodeTestTemplateFiles, testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	testFileRunner := build.NewNodeTestFileRunner(nodeRunner, projectStore, build.DefaultNodeTestFileRunnerSettings())
	l1Service := build.NewL1RunnerService(specService, testFileRunner, types.L1RunnerSettings{WorkerLimit: 1}, testutil.DiscardLogger())
	dependencies := directBuildDependencies(fixture, nil, nil)
	dependencies.SpecService = specService
	dependencies.CompileService = compileService
	dependencies.TestGenerationService = testGenerationService
	dependencies.L1RunnerService = l1Service

	result, err := directBuildRun(fixture, dependencies)

	if err != nil {
		t.Fatalf("agent-sdk direct build with real compile and tests: %v", err)
	}
	if result.TestStatus != "tested" || len(result.TestFiles) == 0 {
		t.Errorf("expected tested result with generated test files, got %+v", result)
	}
	rootContent, err := projectStore.ReadFile("tests/nodes/guard.test.ts")
	if err != nil || string(rootContent) != rootSentinel {
		t.Errorf("root test file was overwritten or missing: content %q err %v", rootContent, err)
	}
	for _, nodeID := range []string{"start", "log"} {
		if exists, _ := projectStore.FileExists("tests/nodes/" + nodeID + ".test.ts"); exists {
			t.Errorf("root test file tests/nodes/%s.test.ts must not be generated", nodeID)
		}
	}
	for _, wanted := range []string{
		"exports/agent-sdk/tests/nodes/guard.test.ts",
		"exports/agent-sdk/tests/nodes/log.test.ts",
		"exports/agent-sdk/tests/nodes/start.test.ts",
		"exports/agent-sdk/src/workflow.ts",
	} {
		if exists, err := projectStore.FileExists(wanted); err != nil || !exists {
			t.Errorf("expected %s in the export, got exists=%v err=%v", wanted, exists, err)
		}
	}
	exportDirectory := filepath.Join(projectRoot, "exports", "agent-sdk")
	l1Paths := []string{}
	for _, request := range nodeRunner.requests {
		if !slices.Contains(request.Arguments, "--test") {
			continue
		}
		if request.Directory != exportDirectory {
			t.Errorf("L1 run directory = %q, want %q", request.Directory, exportDirectory)
		}
		l1Paths = append(l1Paths, request.Arguments[len(request.Arguments)-1])
	}
	for _, wanted := range []string{"tests/nodes/start.test.ts", "tests/nodes/guard.test.ts"} {
		if !slices.Contains(l1Paths, wanted) {
			t.Errorf("expected L1 test %s to run in the export, got %v", wanted, l1Paths)
		}
	}
	if !strings.HasPrefix(result.TestedFolder, "exports/agent-sdk") {
		t.Errorf("tested folder = %q", result.TestedFolder)
	}
}
