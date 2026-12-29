package build_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/logger"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// directBuildFakePythonRunner records the python test requests and returns a fixed exit code.
type directBuildFakePythonRunner struct {
	requests         []types.NodeRunRequest
	exitCode         int
	stderr           string
	err              error
	failSubcommand   string
	failTestNodeOnce map[string]int   // remaining failures of each node's --test-node run
	testNodeErrors   map[string]error // the error of a node's --test-node run, such as its time limit
}

func (runner *directBuildFakePythonRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	exitCode := runner.exitCode
	if runner.failSubcommand != "" && !containsArgument(request.Arguments, runner.failSubcommand) {
		exitCode = 0
	}
	if err := runner.testNodeErrors[testNodeIDOfArguments(request.Arguments)]; err != nil {
		return types.NodeRunResult{}, err
	}
	if nodeID := testNodeIDOfArguments(request.Arguments); nodeID != "" && runner.failTestNodeOnce[nodeID] > 0 {
		runner.failTestNodeOnce[nodeID]--
		exitCode = 1
	}
	stderr := runner.stderr
	if exitCode == 0 {
		stderr = ""
	}
	return types.NodeRunResult{ExitCode: exitCode, Stderr: []byte(stderr)}, runner.err
}

// testNodeIDOfArguments returns the node id of a --test-node run, or "".
func testNodeIDOfArguments(arguments []string) string {
	for index, argument := range arguments {
		if argument == "--test-node" && index+1 < len(arguments) {
			return arguments[index+1]
		}
	}
	return ""
}

func containsArgument(arguments []string, wanted string) bool {
	for _, argument := range arguments {
		if argument == wanted {
			return true
		}
	}
	return false
}

func (runner *directBuildFakePythonRunner) CheckVersion(ctx context.Context) (string, error) {
	return "Python 3.12.0", nil
}

// directBuildDependencies builds the dependencies of a fixture with chosen strategies and python runner.
func directBuildDependencies(fixture *buildServiceFixture, strategies []types.BuildStrategy, pythonRunner types.NodeRunner) types.BuildDependencies {
	return types.BuildDependencies{
		PhaseService: fixture.phaseService, SpecService: fixture.specService, IntentService: fixture.intentService,
		ProfileService: fixture.profileService, CompileService: fixture.compileService,
		TestGenerationService: fixture.testGenerationService, L1RunnerService: fixture.l1Runner,
		CoreAdapter: fixture.coreAdapter, EventSink: fixture.eventSink, EventRunID: func() string { return "run-build-progress" },
		ProjectFileStore: fixture.projectStore, DeploymentRepository: deployrepositories.NewDeploymentRepository(fixture.deployStore),
		ExportService: fixture.exportService, SecretEnvFileService: fixture.secretEnvFileService,
		ProductEnvironmentService: fixture.environmentService, BuildStrategies: strategies,
		PythonRunner: pythonRunner, NodeRunner: fixture.nodeRunner,
	}
}

func directBuildRun(fixture *buildServiceFixture, dependencies types.BuildDependencies) (buildmodels.BuildResult, error) {
	service := build.NewBuildService(dependencies, fixture.settings, logger.NewWithWriter(fixture.logOutput, "debug"), fixture.clock)
	return service.Build(fixture.ctx)
}

func directBuildPythonAnswer(t *testing.T, nodeID string, body string, prompt string) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(map[string]string{"node_id": nodeID, "body_py": body, "prompt_md": prompt, "notes": "built"})
	if err != nil {
		t.Fatalf("could not encode the answer: %v", err)
	}
	return encoded
}

// T1: all six frameworks have a strategy, the three families are fixed, and a missing strategy is a typed internal
// error, never a fallback to TypeScript.
func TestBuildStrategiesRegisterAllSixFrameworksInThreeFamilies(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, nil), fixture.settings, testutil.DiscardLogger(), fixture.clock)
	gotFrameworks := []string{}
	for _, strategy := range strategies {
		gotFrameworks = append(gotFrameworks, strategy.Framework())
	}
	sort.Strings(gotFrameworks)
	wantFrameworks := append([]string{}, intakemodels.FrameworkOptions()...)
	sort.Strings(wantFrameworks)
	if !reflect.DeepEqual(gotFrameworks, wantFrameworks) {
		t.Errorf("expected strategies for %v, got %v", wantFrameworks, gotFrameworks)
	}
	families := map[string]string{
		"typescript": build.FamilyNode, "agent-sdk": build.FamilyNode,
		"python": build.FamilyPython, "crewai": build.FamilyPython, "langgraph": build.FamilyPython,
		"n8n": build.FamilyN8n,
	}
	for framework, family := range families {
		if got := build.FrameworkFamily(framework); got != family {
			t.Errorf("FrameworkFamily(%q) = %q, want %q", framework, got, family)
		}
	}

	t.Run("missing strategy is typed and never falls back to typescript", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		_, err := directBuildRun(fixture, directBuildDependencies(fixture, []types.BuildStrategy{}, nil))
		var noStrategy *sharederrors.ErrFrameworkHasNoStrategy
		if !errors.As(err, &noStrategy) || noStrategy.Framework != "typescript" {
			t.Fatalf("expected ErrFrameworkHasNoStrategy for typescript, got %v", err)
		}
		if noStrategy.ErrorCode() != "framework_has_no_strategy" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected framework_has_no_strategy internal error, got %s exit %d", noStrategy.ErrorCode(), sharederrors.ExitCodeFor(err))
		}
		if fixture.compileService.calls != 0 || len(fixture.coreAdapter.requests) != 0 {
			t.Errorf("expected no compile and no builder run, got %v", fixture.callLog.calls)
		}
	})
}

// T2: the TypeScript strategy keeps today's build path and does not call another strategy.
func TestTypeScriptStrategyKeepsTheOldPathAndNeverCallsAnotherStrategy(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	spy := &directBuildSpyStrategy{framework: "python", called: new(bool)}
	dependencies := directBuildDependencies(fixture, nil, nil)
	strategies := build.NewBuildStrategies(dependencies, fixture.settings, testutil.DiscardLogger(), fixture.clock)
	strategies = append(strategies, spy)
	dependencies.BuildStrategies = strategies
	result, err := directBuildRun(fixture, dependencies)
	if err != nil {
		t.Fatalf("expected the typescript build to pass, got %v", err)
	}
	if *spy.called {
		t.Error("the typescript strategy must not call another strategy")
	}
	if fixture.compileService.calls != 2 || !reflect.DeepEqual(fixture.compileService.targetNames, []string{"", ""}) {
		t.Errorf("expected today's two default compiles, got %d %v", fixture.compileService.calls, fixture.compileService.targetNames)
	}
	if result.TestStatus != shared.TestStatusTested || result.TestedFolder != "src" {
		t.Errorf("expected tested src, got %q %q", result.TestStatus, result.TestedFolder)
	}
}

type directBuildSpyStrategy struct {
	framework string
	called    *bool
}

func (strategy *directBuildSpyStrategy) Framework() string { return strategy.framework }
func (strategy *directBuildSpyStrategy) Build(ctx context.Context, run *types.BuildRun) (buildmodels.BuildResult, error) {
	*strategy.called = true
	return buildmodels.BuildResult{}, errors.New("unexpected call")
}

// T3: the plain Python strategy builds Python directly with the builder, never compiles TypeScript and never ports.
func TestPythonStrategyBuildsDirectlyWithTheBuilderAndTestsEachPart(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post in the brand voice.\n")), 0.2)}
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3)}
	pythonRunner := &directBuildFakePythonRunner{}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, pythonRunner), fixture.settings, testutil.DiscardLogger(), fixture.clock)

	result, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner))

	if err != nil {
		t.Fatalf("expected the python build to pass, got %v", err)
	}
	if !reflect.DeepEqual(fixture.compileService.targetNames, []string{"python", "python"}) {
		t.Errorf("expected two direct python compiles and no typescript compile, got %v", fixture.compileService.targetNames)
	}
	if fixture.exportService.calls != 0 {
		t.Errorf("expected no legacy export or port run, got %d", fixture.exportService.calls)
	}
	for _, request := range fixture.coreAdapter.requests {
		if string(request.OutputSchemaJSON) != string(assets.PythonBodySchemaJSON) {
			t.Errorf("expected the python_body schema, got %s", request.OutputSchemaJSON)
		}
		if !strings.Contains(request.Prompt, "in Python") || strings.Contains(request.Prompt, "TypeScript") {
			t.Errorf("expected a Python-only builder prompt, got %q", request.Prompt)
		}
		if strings.Contains(request.Prompt, "<forge-data name=\"verified_typescript_body\">") {
			t.Errorf("the direct Python prompt must not carry a TypeScript body: %q", request.Prompt)
		}
	}
	for _, path := range []string{"exports/python/nodes/draft_body.py", "exports/python/nodes/guard_body.py", "exports/python/prompts/draft.md"} {
		if _, err := fixture.memoryStore.ReadFile(path); err != nil {
			t.Errorf("expected %s written, got %v", path, err)
		}
	}
	if len(result.TestFiles) != 0 {
		t.Errorf("direct Python build must not generate TypeScript test files, got %v", result.TestFiles)
	}
	if exists, err := fixture.memoryStore.FileExists("tests/nodes/draft.test.ts"); err != nil || exists {
		t.Errorf("direct Python build wrote a TypeScript test file in the project root (exists=%v err=%v)", exists, err)
	}
	guardBody, _ := fixture.memoryStore.ReadFile("exports/python/nodes/guard_body.py")
	if strings.Contains(string(guardBody), "forge:port") || !strings.Contains(string(guardBody), "def body(") {
		t.Errorf("expected a directly built Python body, got %q", guardBody)
	}
	testNodeRequests := []types.NodeRunRequest{}
	proofRequests := []types.NodeRunRequest{}
	for _, request := range pythonRunner.requests {
		if containsArgument(request.Arguments, "--test-node") {
			testNodeRequests = append(testNodeRequests, request)
		}
		if containsArgument(request.Arguments, "--proof") {
			proofRequests = append(proofRequests, request)
		}
	}
	if len(testNodeRequests) != 2 || len(proofRequests) != 1+len(buildServiceXPostingSpec().Nodes) {
		t.Fatalf("expected two python test runs and one preflight plus one sample run after every node, got %d and %d (%+v)", len(testNodeRequests), len(proofRequests), pythonRunner.requests)
	}
	for index, nodeID := range []string{"draft", "guard"} {
		request := testNodeRequests[index]
		if request.Directory != buildServiceTestProjectDirectory+"/exports/python" ||
			!reflect.DeepEqual(request.Arguments, []string{"main.py", "--test-node", nodeID}) {
			t.Errorf("request %d: expected main.py --test-node %s in exports/python, got %+v", index, nodeID, request)
		}
	}
	if result.Export.Framework != "python" || !result.Export.Exported || result.Export.TestStatus != shared.TestStatusTested || result.Export.TestedFolder != "exports/python" {
		t.Errorf("expected a tested python export, got %+v", result.Export)
	}
	if result.TestStatus != shared.TestStatusTested || result.TestedFolder != "exports/python" || !result.GateApproved {
		t.Errorf("expected tested python result and gate, got %+v", result)
	}
}

// T3 error path: a failing Python shared case stops the build before the gate.
func TestPythonStrategyStopsWhenAPartFailsItsSharedCases(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post.\n")), 0.2)}
	pythonRunner := &directBuildFakePythonRunner{exitCode: 1, stderr: "node draft case bad: expected ok", failSubcommand: "--test-node"}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, pythonRunner), fixture.settings, testutil.DiscardLogger(), fixture.clock)

	result, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner))

	var nodeFailed *builderrors.ErrBuildNodeFailed
	if !errors.As(err, &nodeFailed) || nodeFailed.NodeID != "draft" {
		t.Fatalf("expected ErrBuildNodeFailed for draft, got %v", err)
	}
	if result.GateApproved || result.Status != buildmodels.BuildStatusFailed {
		t.Errorf("expected failed build without a gate, got %+v", result)
	}
}

// T4: after slice 22 all six frameworks are built directly and tested; none is labelled converted, not tested.
func TestEveryFrameworkIsBuiltDirectlyAndTested(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			if got := intake.FrameworkTestStatus(framework); got != shared.TestStatusTested {
				t.Errorf("FrameworkTestStatus(%q) = %q, want %q", framework, got, shared.TestStatusTested)
			}
		})
	}
}

// T5: productProgram gives one program for every framework, with the test and regular run arguments of S01 step 6.
func TestProductProgramForEveryFramework(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
		if err != nil {
			t.Fatalf("%s: unexpected error %v", framework, err)
		}
		if program.Framework != framework || program.Entry == "" || program.TestedFolder == "" || program.Status == "" || program.Scheduler == "" {
			t.Errorf("%s: incomplete product program %+v", framework, program)
		}
		testArgs := program.TestArguments("case-1.json")
		if len(testArgs) < 3 || testArgs[len(testArgs)-2] != "--proof" || testArgs[len(testArgs)-1] != "case-1.json" {
			t.Errorf("%s: test arguments %v must end in --proof <case>", framework, testArgs)
		}
		runArgs := program.RunArguments("run-1")
		if len(runArgs) < 4 || runArgs[len(runArgs)-3] != "--run-once" {
			t.Errorf("%s: regular run arguments %v must run once", framework, runArgs)
		}
	}
	if _, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: "cobol"}); err == nil {
		t.Error("expected an unknown framework to be refused")
	}
	plain, _ := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: "python"})
	if plain.Directory != "exports/python" || plain.Entry != "main.py" || plain.Runtime != shared.RuntimePython || plain.Scheduler != shared.SchedulerLocal {
		t.Errorf("unexpected python product program %+v", plain)
	}
	node, _ := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: "typescript"})
	if node.Directory != "" || node.Entry != "src/main.ts" || node.Runtime != shared.RuntimeNode || node.Scheduler != shared.SchedulerLocal {
		t.Errorf("unexpected typescript product program %+v", node)
	}
	old, _ := shared.ProductProgramFor(nil)
	if old.Framework != "typescript" {
		t.Errorf("an old contract without a target must mean typescript, got %+v", old)
	}
}

// T6: ADR 0011 replaces D1671/D1673 and ADR 0010 covers npm ci and the Agent SDK.
func TestDirectBuildADRAndDocsArePresent(t *testing.T) {
	adrBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "decisions", "0011-build-directly-for-each-framework.md"))
	if err != nil {
		t.Fatalf("ADR 0011 is missing: %v", err)
	}
	adr := string(adrBytes)
	for _, wanted := range []string{"D1671", "D1673", "three runtimes", "shared cases", "translation"} {
		if !strings.Contains(adr, wanted) {
			t.Errorf("ADR 0011 must name %q", wanted)
		}
	}
	readmeBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "decisions", "README.md"))
	if err != nil || !strings.Contains(string(readmeBytes), "0011-build-directly-for-each-framework.md") {
		t.Errorf("docs/decisions/README.md must list ADR 0011: %v", err)
	}
	installBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "decisions", "0010-install-packages-in-the-project.md"))
	if err != nil || !strings.Contains(string(installBytes), "npm ci") || !strings.Contains(string(installBytes), "Agent SDK") {
		t.Errorf("ADR 0010 must cover npm ci and the Agent SDK: %v", err)
	}
	glossaryBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "glossary.md"))
	if err != nil || !strings.Contains(string(glossaryBytes), "Build strategy") || !strings.Contains(string(glossaryBytes), "Product program") {
		t.Errorf("docs/glossary.md must define Build strategy and Product program: %v", err)
	}
}

// T6/T7: the demo design and every spec CheckSpec accepts compile for TypeScript, Python and CrewAI, and every
// framework has the parts this branch owns: a strategy, a product program and its pinned version entry.
func TestDemoAndAcceptedSpecsCompileForTypeScriptPythonAndCrewAI(t *testing.T) {
	targets := oneCheckAllTargets(t)
	specs := oneCheckExampleSpecs(t)
	for name, spec := range specs {
		for _, framework := range []string{intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI} {
			frameworkSpec := oldSpecWithTarget(spec, framework)
			if len(targets[framework].CheckSpec(frameworkSpec, testutil.NewXPostingIntent())) > 0 {
				continue // CheckSpec refuses it for this framework, so Compile must refuse it too (tested elsewhere)
			}
			if _, err := targets[framework].Compile(frameworkSpec, testutil.NewXPostingIntent(), storage.NewMemoryFileStore()); err != nil {
				t.Errorf("%s must compile for %s: %v", name, framework, err)
			}
		}
	}
	if _, err := targets[intakemodels.FrameworkTypeScript].Compile(oldSpecWithTarget(newXPostingCompileSpec(), intakemodels.FrameworkTypeScript), testutil.NewXPostingIntent(), storage.NewMemoryFileStore()); err != nil {
		t.Errorf("demo x-posting design must compile for TypeScript: %v", err)
	}
	if _, err := targets[intakemodels.FrameworkPython].Compile(oldSpecWithTarget(newXPostingCompileSpec(), intakemodels.FrameworkPython), testutil.NewXPostingIntent(), storage.NewMemoryFileStore()); err != nil {
		t.Errorf("demo x-posting design must compile for Python: %v", err)
	}
	if _, err := targets[intakemodels.FrameworkCrewAI].Compile(oldSpecWithTarget(newXPostingCompileSpec(), intakemodels.FrameworkCrewAI), testutil.NewXPostingIntent(), storage.NewMemoryFileStore()); err != nil {
		t.Errorf("demo x-posting design must compile for CrewAI: %v", err)
	}
	versions := readFrameworkVersions(t)
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, nil), fixture.settings, testutil.DiscardLogger(), fixture.clock)
	strategyByFramework := map[string]types.BuildStrategy{}
	for _, strategy := range strategies {
		strategyByFramework[strategy.Framework()] = strategy
	}
	// The full addition checklist (S01-114). Parts owned by later slices are recorded with their slice so a new
	// framework cannot be added without visiting every line here.
	type checklistPart struct {
		name  string
		done  bool
		owner string
	}
	checklists := map[string][]checklistPart{
		"typescript": {{"name in FrameworkOptions", true, ""}, {"build strategy", true, ""}, {"product program", true, ""}, {"pinned version", true, ""}, {"detector", false, "slice 5"}, {"block writers", false, "slice 16"}, {"framework page", false, "slice 16"}, {"one bench request", false, "slice 9"}},
		"python":     {{"name in FrameworkOptions", true, ""}, {"build strategy", true, ""}, {"product program", true, ""}, {"pinned version", true, ""}, {"detector", false, "slice 5"}, {"block writers", false, "slice 16"}, {"framework page", false, "slice 16"}, {"one bench request", false, "slice 9"}},
		"n8n":        {{"name in FrameworkOptions", true, ""}, {"build strategy", true, ""}, {"product program", true, ""}, {"pinned version", true, ""}, {"detector", true, ""}, {"block writers", true, ""}, {"framework page", true, ""}, {"one bench request", false, "slice 9"}},
		"crewai":     {{"name in FrameworkOptions", true, ""}, {"build strategy", true, ""}, {"product program", true, ""}, {"pinned version", true, ""}, {"detector", true, ""}, {"block writers", true, ""}, {"framework page", true, ""}, {"one bench request", false, "slice 9"}},
		"langgraph":  {{"name in FrameworkOptions", true, ""}, {"build strategy", true, ""}, {"product program", true, ""}, {"pinned version", true, ""}, {"detector", true, ""}, {"block writers", true, ""}, {"framework page", true, ""}, {"one bench request", false, "slice 9"}},
		"agent-sdk":  {{"name in FrameworkOptions", true, ""}, {"build strategy", true, ""}, {"product program", true, ""}, {"pinned version", true, ""}, {"detector", false, "slice 5"}, {"block writers", false, "slice 22"}, {"framework page", false, "slice 16"}, {"one bench request", false, "slice 9"}},
	}
	for _, framework := range intakemodels.FrameworkOptions() {
		parts, known := checklists[framework]
		if !known {
			t.Errorf("%s: add its row to the framework addition checklist", framework)
			continue
		}
		if len(parts) != 8 {
			t.Errorf("%s: checklist has %d parts, want 8", framework, len(parts))
		}
		for _, part := range parts {
			if !part.done {
				if part.owner == "" {
					t.Errorf("%s: part %q is neither done nor owned by a later slice", framework, part.name)
				}
				t.Logf("TODO %s: %s belongs to %s", framework, part.name, part.owner)
			}
		}
		program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
		if err != nil {
			t.Errorf("%s has no product program: %v", framework, err)
		}
		if program.Framework != framework {
			t.Errorf("%s product program names %q", framework, program.Framework)
		}
		if _, found := strategyByFramework[framework]; !found || build.FrameworkFamily(framework) == "" {
			t.Errorf("%s has no build strategy or runtime family", framework)
		}
		if framework == intakemodels.FrameworkTypeScript {
			continue
		}
		entry, found := versions.Frameworks[framework]
		if !found || (framework != intakemodels.FrameworkPython && (entry.Package == "" || entry.Version == "")) {
			t.Errorf("%s must have a pinned framework version entry, got %+v (found %v)", framework, entry, found)
		}
	}
	if build.FrameworkFamily("cobol") != "" {
		t.Error("an unknown framework has no runtime family")
	}
}

// T4: the Node generated test runner and the Python main.py --test-node read the same shared case JSON files and
// get the same result.
func TestSharedNodeCasesGiveTheSameResultInNodeAndPython(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	pythonCommand := pythonCommandOrSkip(t)
	targets := oneCheckAllTargets(t)
	spec := oldSpecWithTarget(newXPostingCompileSpec(), intakemodels.FrameworkPython)
	spec.Nodes[2].Verify = designmodels.NodeVerify{
		Fixtures: []string{"tests/fixtures/guard/cases/good.json"},
		Mutants:  []string{"duplicate_post"},
	}

	tsFolder := t.TempDir()
	if _, err := targets[intakemodels.FrameworkTypeScript].Compile(oldSpecWithTarget(spec, intakemodels.FrameworkTypeScript), testutil.NewXPostingIntent(), storage.NewLocalFileStore(tsFolder)); err != nil {
		t.Fatalf("could not compile the TypeScript product: %v", err)
	}
	if _, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, storage.NewLocalFileStore(tsFolder)); err != nil {
		t.Fatalf("could not generate the TypeScript node tests: %v", err)
	}
	writeSharedFixture(t, tsFolder, "guard", "cases", "good.json", `{"schema_version":1,"node_id":"guard","name":"good","inputs":{"draft":"ok"},"expected":{"passed":true,"failures":[]}}`)
	writeSharedFixture(t, tsFolder, "guard", "mutants", "duplicate_post.json", `{"schema_version":1,"node_id":"guard","name":"duplicate_post","inputs":{"draft":"duplicate"}}`)
	writeFileForTest(t, tsFolder, "src/nodes/guard/body.ts", "export async function body(inputs: Record<string, unknown>, _context: unknown): Promise<unknown> {\n  return { passed: inputs[\"draft\"] === \"ok\", failures: [] };\n}\n")

	pyFolder := t.TempDir()
	if _, err := targets[intakemodels.FrameworkPython].Compile(spec, testutil.NewXPostingIntent(), storage.NewLocalFileStore(pyFolder)); err != nil {
		t.Fatalf("could not compile the Python product: %v", err)
	}
	writeSharedFixture(t, pyFolder, "guard", "cases", "good.json", `{"schema_version":1,"node_id":"guard","name":"good","inputs":{"draft":"ok"},"expected":{"passed":true,"failures":[]}}`)
	writeSharedFixture(t, pyFolder, "guard", "mutants", "duplicate_post.json", `{"schema_version":1,"node_id":"guard","name":"duplicate_post","inputs":{"draft":"duplicate"}}`)
	writeFileForTest(t, pyFolder, "nodes/guard_body.py", "def body(inputs, context):\n    return {\"passed\": inputs.get(\"draft\") == \"ok\", \"failures\": []}\n")

	nodeRun := exec.CommandContext(context.Background(), nodeCommand, "--test", "tests/nodes/guard.test.ts")
	nodeRun.Dir = tsFolder
	if output, err := nodeRun.CombinedOutput(); err != nil {
		t.Fatalf("Node shared case test failed: %v\n%s", err, output)
	}
	pythonRun := exec.CommandContext(context.Background(), pythonCommand, "main.py", "--test-node", "guard")
	pythonRun.Dir = pyFolder
	pythonRun.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	output, err := pythonRun.CombinedOutput()
	if err != nil {
		t.Fatalf("Python shared case test failed: %v\n%s", err, output)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if !strings.Contains(lines[len(lines)-1], `"test":"ok"`) || !strings.Contains(lines[len(lines)-1], `"cases":1`) || !strings.Contains(lines[len(lines)-1], `"mutants":1`) {
		t.Errorf("unexpected Python shared case result: %q", output)
	}
	// The same file with a wrong expected value fails in Python too.
	writeSharedFixture(t, pyFolder, "guard", "cases", "good.json", `{"schema_version":1,"node_id":"guard","name":"good","inputs":{"draft":"ok"},"expected":{"passed":false,"failures":[]}}`)
	pythonRun = exec.CommandContext(context.Background(), pythonCommand, "main.py", "--test-node", "guard")
	pythonRun.Dir = pyFolder
	pythonRun.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := pythonRun.CombinedOutput(); err == nil {
		t.Fatalf("expected the mismatched Python case to fail, got %s", output)
	}
	// And a Python product --proof reads a shared proof case.
	proofFolder := t.TempDir()
	proofSpec := &designmodels.WorkflowSpec{
		Version: 1, ID: "proof-min", Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "shape", Kind: designmodels.NodeKindTransform},
		},
		Edges: [][2]string{{"start", "shape"}},
	}
	if _, err := targets[intakemodels.FrameworkPython].Compile(proofSpec, testutil.NewXPostingIntent(), storage.NewLocalFileStore(proofFolder)); err != nil {
		t.Fatalf("could not compile the proof product: %v", err)
	}
	writeFileForTest(t, proofFolder, "nodes/shape_body.py", "def body(inputs, context):\n    return {\"ok\": True}\n")
	writeFileForTest(t, proofFolder, "proof_case.json", `{"schema_version":1,"id":"one","expect":{"status":"succeeded"}}`)
	proofRun := exec.CommandContext(context.Background(), pythonCommand, "main.py", "--proof", filepath.Join(proofFolder, "proof_case.json"))
	proofRun.Dir = proofFolder
	proofRun.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := proofRun.CombinedOutput(); err != nil {
		t.Fatalf("expected python --proof to pass: %v\n%s", err, output)
	}
	if _, statError := os.Stat(filepath.Join(proofFolder, ".forge-proof")); !os.IsNotExist(statError) {
		t.Errorf("expected --proof to leave no .forge-proof folder, got %v", statError)
	}
}

func writeSharedFixture(t *testing.T, root string, nodeID string, folder string, name string, content string) {
	t.Helper()
	path := "tests/fixtures/" + nodeID + "/" + folder + "/" + name
	writeFileForTest(t, root, path, content+"\n")
}

func writeFileForTest(t *testing.T, root string, relativePath string, content string) {
	t.Helper()
	fullPath := filepath.Join(root, filepath.FromSlash(relativePath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// T3: CheckSpecForFramework for plain Python no longer adds TypeScript problems, because Python is built directly.
func TestCheckSpecForFrameworkPythonDoesNotCallTheTypeScriptTarget(t *testing.T) {
	tsTarget := &directBuildCountingTarget{name: "typescript", problems: []designmodels.SpecValidationProblem{{Path: "nodes[0].uses", Message: "typescript says no"}}}
	fixture := newCompileServiceFixture()
	fixture.targets = []types.CompileTarget{&directBuildCountingTarget{name: "python"}, tsTarget}
	checker, isChecker := fixture.build(t).(types.SpecBuildChecker)
	if !isChecker {
		t.Fatal("expected the compile service to be the build check")
	}
	problems, err := checker.CheckSpecForFramework("python", newXPostingCompileSpec(), testutil.NewXPostingIntent())
	if err != nil || len(problems) != 0 {
		t.Errorf("expected python to pass without TypeScript problems, got %+v and %v", problems, err)
	}
	if tsTarget.calls != 0 {
		t.Errorf("expected no TypeScript check for direct Python, got %d calls", tsTarget.calls)
	}
}

type directBuildCountingTarget struct {
	name     string
	problems []designmodels.SpecValidationProblem
	calls    int
}

func (target *directBuildCountingTarget) Name() string { return target.name }
func (target *directBuildCountingTarget) CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	target.calls++
	return target.problems
}
func (target *directBuildCountingTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	return buildmodels.CompileResult{}, nil
}

// S01-082: the TypeScript strategy runs the whole workflow with sample data before the builder and again after it,
// then checks the framework with the final compile/export. A preflight failure stops before any builder run.
func TestTypeScriptStrategyFollowsTheWholeWorkflowBuildOrder(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil)); err != nil {
		t.Fatalf("expected the build to pass, got %v", err)
	}
	order := []string{}
	for _, call := range fixture.callLog.calls {
		if call == "Compile" || strings.HasPrefix(call, "SampleRun ") || strings.HasPrefix(call, "Run ") || strings.HasPrefix(call, "RunNodeTests ") || call == "GenerateNodeTests" {
			order = append(order, call)
		}
	}
	indexOf := func(prefix string) int {
		for index, call := range order {
			if strings.HasPrefix(call, prefix) {
				return index
			}
		}
		return -1
	}
	compileFirst := indexOf("Compile")
	preflight := indexOf("SampleRun sample-preflight")
	firstBuilder := indexOf("Run ")
	if compileFirst < 0 || preflight <= compileFirst || firstBuilder <= preflight {
		t.Errorf("expected compile, preflight sample run, then builder, got %v", order)
	}
	generateTests := indexOf("GenerateNodeTests")
	if generateTests < 0 || firstBuilder < 0 || generateTests >= firstBuilder {
		t.Errorf("expected test generation before the first builder run, got %v", order)
	}
	secondCompile := -1
	for index := compileFirst + 1; index < len(order); index++ {
		if order[index] == "Compile" {
			secondCompile = index
			break
		}
	}
	// After every finished node the whole workflow runs again with that step in place, in spec order. A node's L1
	// tests run before the sample run that puts the real step in place.
	previous := preflight
	for _, nodeID := range []string{"next_post", "draft", "guard", "approve", "publish", "record"} {
		afterNode := indexOf("SampleRun sample-after-" + nodeID)
		if afterNode <= previous || (nodeID == "draft" && afterNode <= firstBuilder) {
			t.Errorf("expected the sample run after %s after the previous step, got %v", nodeID, order)
		}
		if nodeID != "draft" {
			testIndex := -1
			for index, call := range order {
				if call == "RunNodeTests "+nodeID {
					testIndex = index
					break
				}
			}
			if testIndex < 0 || testIndex >= afterNode {
				t.Errorf("expected RunNodeTests %s before SampleRun sample-after-%s, got %v", nodeID, nodeID, order)
			}
		}
		previous = afterNode
	}
	if secondCompile <= previous {
		t.Errorf("expected the final compile after the last after-step sample run, got %v", order)
	}
}

func TestTypeScriptStrategyStopsBeforeTheBuilderWhenPreflightFails(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.nodeRunner.exitCode = 1
	fixture.nodeRunner.stderr = "node fetch failed"

	result, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil))

	var preflightError *builderrors.ErrBuildPreflightFailed
	if !errors.As(err, &preflightError) || preflightError.Stage != "preflight" || !strings.Contains(preflightError.Error(), "fetch") {
		t.Fatalf("expected ErrBuildPreflightFailed naming the step, got %v", err)
	}
	if len(fixture.coreAdapter.requests) != 0 || fixture.compileService.calls != 1 || result.GateApproved {
		t.Errorf("expected no builder run and no gate after preflight failure, got %d runs, %d compiles", len(fixture.coreAdapter.requests), fixture.compileService.calls)
	}
}

// T5: Node src/main.ts accepts the advertised --proof <case> contract and runs the workflow with sample stubs.
func TestNodeProductProofModeRunsTheSharedCase(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	targets := oneCheckAllTargets(t)
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "node-proof", Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "shape", Kind: designmodels.NodeKindTransform},
		},
		Edges: [][2]string{{"start", "shape"}},
	}
	project := t.TempDir()
	if _, err := targets[intakemodels.FrameworkTypeScript].Compile(spec, testutil.NewXPostingIntent(), storage.NewLocalFileStore(project)); err != nil {
		t.Fatalf("could not compile the TypeScript product: %v", err)
	}
	writeFileForTest(t, project, "src/nodes/shape/body.ts", "export async function body(inputs: Record<string, unknown>, _context: unknown): Promise<unknown> {\n  return { ok: true };\n}\n")
	casePath := filepath.Join(project, "proof-case.json")
	writeFileForTest(t, project, "proof-case.json", `{"schema_version":1,"id":"node-case","expect":{"status":"succeeded","nodes_run":2}}`)
	run := exec.CommandContext(context.Background(), nodeCommand, "src/main.ts", "--proof", casePath)
	run.Dir = project
	output, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("expected node --proof to pass: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), `"case_id":"node-case"`) || !strings.Contains(string(output), `"status":"succeeded"`) {
		t.Errorf("unexpected node --proof output: %s", output)
	}
	// Before the builder the same object accepts sample_stubs mode.
	writeFileForTest(t, project, "proof-case.json", `{"schema_version":1,"id":"stub-case","sample_stubs":true,"expect":{"status":"succeeded"}}`)
	run = exec.CommandContext(context.Background(), nodeCommand, "src/main.ts", "--proof", casePath)
	run.Dir = project
	if output, err := run.CombinedOutput(); err != nil {
		t.Fatalf("expected node --proof in sample_stubs mode to pass: %v\n%s", err, output)
	}
	if _, statError := os.Stat(filepath.Join(project, ".forge-proof")); !os.IsNotExist(statError) {
		t.Errorf("expected --proof to leave no .forge-proof folder, got %v", statError)
	}
}

// F02: two runs where the first failed and the second succeeded report failed, not the last run's status.
func TestNodeProductProofReportsFailedWhenAnEarlierRunFailed(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	targets := oneCheckAllTargets(t)
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "node-proof-runs", Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "shape", Kind: designmodels.NodeKindTransform},
		},
		Edges: [][2]string{{"start", "shape"}},
	}
	project := t.TempDir()
	if _, err := targets[intakemodels.FrameworkTypeScript].Compile(spec, testutil.NewXPostingIntent(), storage.NewLocalFileStore(project)); err != nil {
		t.Fatalf("could not compile the TypeScript product: %v", err)
	}
	writeFileForTest(t, project, "src/nodes/shape/body.ts", `export async function body(_inputs: Record<string, unknown>, context: { runId: string }): Promise<unknown> {
  if (context.runId.endsWith("000001")) {
    throw new Error("first run fails");
  }
  return { ok: true };
}
`)
	casePath := filepath.Join(project, "proof-runs.json")
	writeFileForTest(t, project, "proof-runs.json", `{"schema_version":1,"id":"two-runs","runs":[{"run_id":"run-20270104T090000-000001","now":"2027-01-04T09:00:00Z"},{"run_id":"run-20270104T090001-000002","now":"2027-01-04T09:00:01Z"}]}`)
	run := exec.CommandContext(context.Background(), nodeCommand, "src/main.ts", "--proof", casePath)
	run.Dir = project
	output, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("expected node --proof to exit 0 without expect, got %v\n%s", err, output)
	}
	if !strings.Contains(string(output), `"status":"failed"`) {
		t.Errorf("expected top-level status failed when run 1 failed and run 2 succeeded, got %s", output)
	}
	if !strings.Contains(string(output), `"status":"succeeded"`) {
		t.Errorf("expected the second run to be recorded as succeeded, got %s", output)
	}
}

// S01-082: the Python strategy runs the whole workflow sample data before the builder and again after it.
func TestPythonStrategyFollowsTheWholeWorkflowBuildOrder(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post.\n")), 0.2)}
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3)}
	pythonRunner := &directBuildFakePythonRunner{}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, pythonRunner), fixture.settings, testutil.DiscardLogger(), fixture.clock)
	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner)); err != nil {
		t.Fatalf("expected the python build to pass, got %v", err)
	}
	expectedRequests := 1 + len(buildServiceXPostingSpec().Nodes) + 2
	if len(pythonRunner.requests) != expectedRequests {
		t.Fatalf("expected preflight, one sample run after each node and two node tests (%d runs), got %d", expectedRequests, len(pythonRunner.requests))
	}
	if !strings.Contains(pythonRunner.requests[0].Arguments[len(pythonRunner.requests[0].Arguments)-1], "preflight") {
		t.Errorf("first python run must be the preflight sample run, got %v", pythonRunner.requests[0].Arguments)
	}
	testNodeRuns := 0
	for _, request := range pythonRunner.requests {
		if containsArgument(request.Arguments, "--test-node") {
			testNodeRuns++
		}
	}
	if testNodeRuns != 2 {
		t.Errorf("expected two --test-node runs, got %d in %+v", testNodeRuns, pythonRunner.requests)
	}
	last := pythonRunner.requests[len(pythonRunner.requests)-1].Arguments
	if !strings.Contains(last[len(last)-1], "after-record") {
		t.Errorf("last python run must be the after-record whole-workflow run, got %v", pythonRunner.requests[len(pythonRunner.requests)-1].Arguments)
	}
}

// F1: the Python build runs the prepared product Python, with the scrubbed environment, no secret and a timeout.
func TestPythonBuildRunsWithThePreparedPythonAndScrubbedEnvironment(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post.\n")), 0.2)}
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3)}
	t.Setenv("OPENROUTER_API_KEY", "secret-key-must-not-leak")
	fixture.settings.PythonCheckEnvironment = []string{
		"PATH=/usr/bin", "HOME=/tmp/home", "PYTHONDONTWRITEBYTECODE=1",
		"PYTHONPATH=/tmp/foreign", "VIRTUAL_ENV=/tmp/foreign-venv",
	}
	environmentService := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{
		Status: types.ProductEnvironmentReady, PythonPath: "/opt/uv/cpython-3.12/bin/python",
	}}
	fixture.environmentService = environmentService
	pythonRunner := &directBuildFakePythonRunner{}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, pythonRunner), fixture.settings, testutil.DiscardLogger(), fixture.clock)

	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner)); err != nil {
		t.Fatalf("expected the python build to pass, got %v", err)
	}
	if len(environmentService.CheckRequests) == 0 || environmentService.CheckRequests[0].Framework != "python" {
		t.Errorf("expected CheckProductEnvironment for python, got %+v", environmentService.CheckRequests)
	}
	if len(pythonRunner.requests) == 0 {
		t.Fatal("expected python product runs")
	}
	for _, request := range pythonRunner.requests {
		if request.Program != "/opt/uv/cpython-3.12/bin/python" {
			t.Errorf("expected the prepared product python, got %q", request.Program)
		}
		if request.Timeout <= 0 {
			t.Errorf("expected a nonzero timeout, got %v", request.Timeout)
		}
		if !strings.Contains(strings.Join(request.Environment, "\n"), "PYTHONDONTWRITEBYTECODE=1") {
			t.Errorf("expected PYTHONDONTWRITEBYTECODE=1 in %v", request.Environment)
		}
		joined := strings.Join(request.Environment, "\n")
		for _, forbidden := range []string{"OPENROUTER_API_KEY", "secret-key-must-not-leak", "PYTHONPATH", "VIRTUAL_ENV"} {
			if strings.Contains(joined, forbidden) {
				t.Errorf("expected no %s in the scrubbed environment, got %v", forbidden, request.Environment)
			}
		}
		if !strings.Contains(joined, "PATH=/usr/bin") {
			t.Errorf("expected PATH in %v", request.Environment)
		}
	}
}

// F4: a marked Python body whose shared cases fail is rebuilt with the failures quoted, then tested again.
func TestPythonStrategyRebuildsAMarkedBodyThatFailsSharedCases(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3)}
	spec := buildServiceXPostingSpec()
	draftHash := build.NodeSpecHash(spec, spec.Nodes[1])
	guardHash := build.NodeSpecHash(spec, spec.Nodes[2])
	if err := fixture.memoryStore.WriteFile("exports/python/nodes/draft_body.py", []byte("# forge:builder node=draft spec="+draftHash+
		"\ndef build_prompt(prompt_text, inputs):\n    return prompt_text\n")); err != nil {
		t.Fatalf("could not mark draft: %v", err)
	}
	if err := fixture.memoryStore.WriteFile("exports/python/nodes/guard_body.py", []byte("# forge:builder node=guard spec="+guardHash+
		"\ndef body(inputs, context):\n    return {\"passed\": False, \"failures\": [\"old\"]}\n")); err != nil {
		t.Fatalf("could not mark guard: %v", err)
	}
	pythonRunner := &directBuildFakePythonRunner{
		failTestNodeOnce: map[string]int{"guard": 1},
		stderr:           "mutant duplicate_post is rejected: guard returned ok",
	}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, pythonRunner), fixture.settings, testutil.DiscardLogger(), fixture.clock)

	result, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner))
	if err != nil {
		t.Fatalf("expected the python build to pass after the rebuild, got %v", err)
	}
	if !reflect.DeepEqual(fixture.coreAdapter.requestNodeIDs, []string{"guard"}) {
		t.Fatalf("expected only guard rebuilt, got %v", fixture.coreAdapter.requestNodeIDs)
	}
	failuresText, present := buildPromptBlock(fixture.coreAdapter.requests[0].Prompt, "earlier_failures")
	if !present || !strings.Contains(failuresText, "mutant duplicate_post is rejected: guard returned ok") {
		t.Errorf("expected the earlier failure quoted, got %q", failuresText)
	}
	if buildServiceNodeRecord(t, result, "guard").Action != buildmodels.NodeBuildRebuilt || buildServiceNodeRecord(t, result, "guard").L1Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected guard rebuilt and passing, got %+v", buildServiceNodeRecord(t, result, "guard"))
	}
	if buildServiceNodeRecord(t, result, "draft").Action != buildmodels.NodeBuildReused {
		t.Errorf("expected draft reused, got %+v", buildServiceNodeRecord(t, result, "draft"))
	}
	guardTests := 0
	for _, request := range pythonRunner.requests {
		if testNodeIDOfArguments(request.Arguments) == "guard" {
			guardTests++
		}
	}
	if guardTests != 2 {
		t.Errorf("expected guard tested before and after the rebuild, got %d", guardTests)
	}
	if !result.GateApproved {
		t.Errorf("expected the gate approved, got %+v", result)
	}
}

// F5 (R04): the Python strategy checks the profile allowlist before compiling or calling the builder.
func TestPythonStrategyRefusesANarrowedAllowlistBeforeSpending(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	fixture.profileService.profile.WriteAllowlist = []string{"src/nodes/*/body.ts", "prompts/**"}
	pythonRunner := &directBuildFakePythonRunner{}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, pythonRunner), fixture.settings, testutil.DiscardLogger(), fixture.clock)

	_, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner))

	var notAllowed *builderrors.ErrBuildWriteNotAllowed
	if !errors.As(err, &notAllowed) || notAllowed.Path != "exports/python/prompts/draft.md" {
		t.Fatalf("expected ErrBuildWriteNotAllowed for the python prompt, got %v", err)
	}
	buildServiceRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	if fixture.compileService.calls != 0 || len(fixture.coreAdapter.requests) != 0 || len(pythonRunner.requests) != 0 || len(fixture.recordingStore.writtenPaths) != 0 {
		t.Errorf("expected no compile, builder, product run or write, got %v, %d requests, %d writes",
			fixture.callLog.calls, len(fixture.coreAdapter.requests), len(fixture.recordingStore.writtenPaths))
	}
}

// directBuildSilentCore never answers: it only waits until its context ends, as a model that went silent does.
type directBuildSilentCore struct {
	types.CoreAdapter
	runs int
}

// Run waits for the end of the context. The long wait keeps a broken limit from hanging the test suite.
func (core *directBuildSilentCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.runs++
	select {
	case <-ctx.Done():
		return types.AgentRunResult{}, ctx.Err()
	case <-time.After(5 * time.Second):
		return types.AgentRunResult{}, errors.New("the call was never stopped")
	}
}

// PR-4: a Python builder call that stays silent ends with the time-limit error, as in the TypeScript build.
func TestPythonBuilderStopsASilentCall(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	fixture.ctx = shared.WithThinkingTimeLimitOverride(fixture.ctx, 20*time.Millisecond)
	silentCore := &directBuildSilentCore{}
	dependencies := directBuildDependencies(fixture, nil, &directBuildFakePythonRunner{})
	dependencies.CoreAdapter = silentCore

	_, err := directBuildRun(fixture, dependencies)

	var limitReached *sharederrors.ErrThinkingLimitReached
	if !errors.As(err, &limitReached) {
		t.Fatalf("expected the time-limit error, got %v", err)
	}
	if silentCore.runs != 2 {
		t.Errorf("expected the call and its one smaller retry, got %d calls", silentCore.runs)
	}
}
