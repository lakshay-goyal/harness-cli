package build_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	compiletarget "harness_cli/compile-target"
	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/n8n"
	"harness_cli/compile-target/python"
	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// These tests are slice 8 of feature 012 (one build check). They are red until CompileTarget has CheckSpec and
// the compile service offers CheckSpecForFramework. They live in their own file so that the old tests stay apart.

// oneCheckSpecFixtureFolder is the folder of the spec fixtures, relative to this test's folder.
const oneCheckSpecFixtureFolder = "../../../../internal/testutil/testdata/specs"

// oneCheckAllFrameworks lists the six targets, in the order of intakemodels.FrameworkOptions.
var oneCheckAllFrameworks = []string{
	intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkN8n,
	intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph, intakemodels.FrameworkAgentSDK,
}

// oneCheckSpecService is the real spec service on an empty memory store.
func oneCheckSpecService() types.SpecService {
	return design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
}

// oneCheckAllTargets builds the six real targets on the embedded files.
func oneCheckAllTargets(t *testing.T) map[string]types.CompileTarget {
	t.Helper()

	hashSpec := oneCheckSpecService().SpecHash
	targets := map[string]types.CompileTarget{}
	var err error
	targets[intakemodels.FrameworkTypeScript], err = typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, hashSpec)
	if err != nil {
		t.Fatalf("could not build the typescript target: %v", err)
	}
	targets[intakemodels.FrameworkN8n], err = n8n.NewTarget(assets.N8nNodeTypesJSON, hashSpec)
	if err != nil {
		t.Fatalf("could not build the n8n target: %v", err)
	}
	targets[intakemodels.FrameworkAgentSDK], err = agentsdk.NewTarget(assets.AgentSDKTemplateFiles, hashSpec)
	if err != nil {
		t.Fatalf("could not build the agent-sdk target: %v", err)
	}
	for _, framework := range []string{intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph} {
		targets[framework], err = python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, hashSpec)
		if err != nil {
			t.Fatalf("could not build the %s target: %v", framework, err)
		}
	}
	return targets
}

// oneCheckLoadSpec parses spec bytes through the real repository; ok is false when the file is not a loadable spec.
func oneCheckLoadSpec(specBytes []byte) (*designmodels.WorkflowSpec, bool) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile("spec.yaml", specBytes); err != nil {
		return nil, false
	}
	spec, err := designrepositories.NewSpecRepository(fileStore).FindSpec("spec.yaml")
	return spec, err == nil
}

// oneCheckExampleSpecs returns every fixture spec and every bench reference spec that loads and passes the design check.
func oneCheckExampleSpecs(t *testing.T) map[string]*designmodels.WorkflowSpec {
	t.Helper()

	specService := oneCheckSpecService()
	specs := map[string]*designmodels.WorkflowSpec{}
	fixtureFiles, err := os.ReadDir(oneCheckSpecFixtureFolder)
	if err != nil {
		t.Fatalf("cannot list the spec fixtures: %v", err)
	}
	for _, file := range fixtureFiles {
		spec, ok := oneCheckLoadSpec(testutil.SpecTestdata(t, file.Name()))
		if ok && len(specService.CheckSpec(spec)) == 0 {
			specs["fixture/"+file.Name()] = spec
		}
	}
	walkError := fs.WalkDir(assets.BenchTaskFiles, assets.BenchTaskDirectory, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || path.Base(filePath) != "reference_spec.yaml" {
			return walkErr
		}
		specBytes, readError := fs.ReadFile(assets.BenchTaskFiles, filePath)
		if readError != nil {
			return readError
		}
		spec, ok := oneCheckLoadSpec(specBytes)
		if ok && len(specService.CheckSpec(spec)) == 0 {
			specs["bench/"+filepath.Base(filepath.Dir(filePath))] = spec
		}
		return nil
	})
	if walkError != nil {
		t.Fatalf("cannot read the bench reference specs: %v", walkError)
	}
	return specs
}

// oneCheckCompiles reports whether the target compiles the spec into a throwaway store.
func oneCheckCompiles(target types.CompileTarget, spec *designmodels.WorkflowSpec) error {
	_, err := target.Compile(spec, testutil.NewXPostingIntent(), storage.NewMemoryFileStore())
	return err
}

// oneCheckPaths returns the path of each problem, in order.
func oneCheckPaths(problems []designmodels.SpecValidationProblem) []string {
	paths := []string{}
	for _, problem := range problems {
		paths = append(paths, problem.Path)
	}
	return paths
}

// T1: for each of the six targets, CheckSpec accepts a spec exactly when Compile accepts it.
func TestCheckSpecAcceptsExactlyTheSpecsEveryTargetCompiles(t *testing.T) {
	targets := oneCheckAllTargets(t)
	specs := oneCheckExampleSpecs(t)
	if len(specs) < 20 {
		t.Fatalf("expected at least 20 example specs, found %d", len(specs))
	}
	for _, framework := range oneCheckAllFrameworks {
		for specName, spec := range specs {
			t.Run(framework+"/"+specName, func(t *testing.T) {
				target := targets[framework]

				problems := target.CheckSpec(spec, testutil.NewXPostingIntent())
				compileError := oneCheckCompiles(target, spec)

				if len(problems) == 0 && compileError != nil {
					t.Errorf("CheckSpec accepted the spec but Compile refused it: %v", compileError)
				}
				if len(problems) > 0 && compileError == nil {
					t.Errorf("Compile accepted the spec but CheckSpec reported %+v", problems)
				}
				var unsupported *builderrors.ErrCompileSpecUnsupported
				if len(problems) > 0 && errors.As(compileError, &unsupported) && !strings.Contains(compileError.Error(), problems[0].Message) {
					t.Errorf("Compile must refuse with the text of CheckSpec %q, got %q", problems[0].Message, compileError.Error())
				}
			})
		}
	}
}

// T2: a spec with three wrong parts gives three problems, in a fixed order, for TypeScript.
func TestCheckSpecReportsEveryProblemOfTheTypeScriptTargetInAFixedOrder(t *testing.T) {
	spec := newXPostingCompileSpec()
	spec.Nodes[0].Uses = "not a connector"
	spec.Nodes[2].OnFail = "tell the owner"
	spec.Nodes[4].Uses = "also not a connector"
	target := oneCheckAllTargets(t)[intakemodels.FrameworkTypeScript]

	problems := target.CheckSpec(spec, testutil.NewXPostingIntent())

	if !reflect.DeepEqual(oneCheckPaths(problems), []string{"nodes[0].uses", "nodes[2].on_fail", "nodes[4].uses"}) {
		t.Fatalf("expected three problems in node order, got %+v", problems)
	}
	if !reflect.DeepEqual(problems, target.CheckSpec(spec, testutil.NewXPostingIntent())) {
		t.Errorf("a second call must give the same problems in the same order")
	}
}

// T2: the same for the Agent SDK target.
func TestCheckSpecReportsEveryProblemOfTheAgentSDKTargetInAFixedOrder(t *testing.T) {
	spec := newAgentSDKJobSearchSpec()
	spec.Nodes[1].Uses = "mcp:job-feed/list_postings"
	spec.Nodes[1].Retry = &designmodels.RetryPolicy{On: []string{"timeout"}, Max: 2}
	spec.Nodes[1].OnFail = "stop"
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]

	problems := target.CheckSpec(spec, agentSDKJobSearchIntent())

	if !reflect.DeepEqual(oneCheckPaths(problems), []string{"nodes[1].uses", "nodes[1].retry", "nodes[1].on_fail"}) {
		t.Fatalf("expected three problems in field order, got %+v", problems)
	}
	if !reflect.DeepEqual(problems, target.CheckSpec(spec, agentSDKJobSearchIntent())) {
		t.Errorf("a second call must give the same problems in the same order")
	}
}

// T2: the same for the n8n target (a poll trigger, a map node and a branch node).
func TestCheckSpecReportsEveryProblemOfTheN8nTargetInAFixedOrder(t *testing.T) {
	spec := newXPostingCompileSpec()
	spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: "5m"}
	spec.Nodes[2].Kind = designmodels.NodeKindMap
	spec.Nodes[3].Kind = designmodels.NodeKindBranch
	target := oneCheckAllTargets(t)[intakemodels.FrameworkN8n]

	problems := target.CheckSpec(spec, testutil.NewXPostingIntent())

	if !reflect.DeepEqual(oneCheckPaths(problems), []string{"trigger.type", "nodes[2].kind", "nodes[3].kind"}) {
		t.Fatalf("expected three problems, trigger first and then nodes in order, got %+v", problems)
	}
	if !reflect.DeepEqual(problems, target.CheckSpec(spec, testutil.NewXPostingIntent())) {
		t.Errorf("a second call must give the same problems in the same order")
	}
}

// T3: a bad on_fail text or a route to a later, not next, step fails CheckSpec for every target that refuses it,
// with a fix text; a target that compiles the spec reports nothing.
func TestCheckSpecRefusesABadOnFailForEveryTargetThatRefusesIt(t *testing.T) {
	cases := []struct {
		name   string
		onFail string
	}{
		{"free text", "tell the owner"},
		{"route to a later step", "route(publish)"},
	}
	targets := oneCheckAllTargets(t)
	for _, testCase := range cases {
		for _, framework := range oneCheckAllFrameworks {
			t.Run(testCase.name+"/"+framework, func(t *testing.T) {
				spec := newXPostingCompileSpec()
				spec.Nodes[2].OnFail = testCase.onFail

				problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent())
				compileError := oneCheckCompiles(targets[framework], spec)

				mustRefuse := framework != intakemodels.FrameworkN8n
				if mustRefuse && (len(problems) == 0 || compileError == nil) {
					t.Fatalf("%s must refuse on_fail %q: problems %+v, compile error %v", framework, testCase.onFail, problems, compileError)
				}
				if !mustRefuse && (len(problems) > 0) != (compileError != nil) {
					t.Fatalf("CheckSpec and Compile disagree: problems %+v, compile error %v", problems, compileError)
				}
				for _, problem := range problems {
					if problem.Path == "nodes[2].on_fail" && !strings.Contains(problem.Message, "stop") {
						t.Errorf("the message must suggest a value such as stop: %q", problem.Message)
					}
				}
			})
		}
	}
}

// T4: the Agent SDK target refuses two agents and an approval step before a build.
func TestCheckSpecRefusesTwoAgentsAndAnApprovalForTheAgentSDKTarget(t *testing.T) {
	twoAgents := newAgentSDKJobSearchSpec()
	secondAgent := twoAgents.Nodes[1]
	secondAgent.ID = "find_more_jobs"
	twoAgents.Nodes = append(twoAgents.Nodes, secondAgent)
	withApproval := newAgentSDKJobSearchSpec()
	withApproval.Nodes = append(withApproval.Nodes, designmodels.SpecNode{
		ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", Timeout: "4h"},
	})
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]

	for name, spec := range map[string]*designmodels.WorkflowSpec{"two agents": twoAgents, "an approval": withApproval} {
		problems := target.CheckSpec(spec, agentSDKJobSearchIntent())

		if len(problems) == 0 {
			t.Errorf("%s: expected CheckSpec to refuse the spec", name)
		}
		if oneCheckCompiles(target, spec) == nil {
			t.Errorf("%s: expected Compile to refuse the spec too", name)
		}
	}
}

// oneCheckCountingRunners count every start of a program, so a test can prove that a check starts nothing.
type oneCheckCountingRunner struct{ starts int }

func (runner *oneCheckCountingRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.starts++
	return types.NodeRunResult{}, errors.New("no program may start")
}

func (runner *oneCheckCountingRunner) CheckVersion(ctx context.Context) (string, error) {
	runner.starts++
	return "", errors.New("no program may start")
}

// oneCheckCountingProcessRunner is the same for the process runner of the python check.
type oneCheckCountingProcessRunner struct{ starts int }

func (runner *oneCheckCountingProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	runner.starts++
	return types.ProcessResult{}, errors.New("no program may start")
}

func (runner *oneCheckCountingProcessRunner) LookPath(program string) (string, error) {
	runner.starts++
	return "", errors.New("no program may start")
}

// T8: the compile service checks a spec for each framework on a store that cannot write and with runners that
// cannot start anything; it works, writes nothing and starts nothing.
func TestCheckSpecForFrameworkWritesNothingAndStartsNothing(t *testing.T) {
	targets := oneCheckAllTargets(t)
	targetList := []types.CompileTarget{}
	for _, framework := range oneCheckAllFrameworks {
		targetList = append(targetList, targets[framework])
	}
	nodeRunner := &oneCheckCountingRunner{}
	processRunner := &oneCheckCountingProcessRunner{}
	storesOpened := 0
	openStore := func(string) types.FileStore {
		storesOpened++
		return testutil.FailingFileStore{}
	}
	service, err := compiletarget.NewCompileService(nil, nil, targetList, testutil.FailingFileStore{}, openStore, nodeRunner,
		types.PythonCheckSettings{ProcessRunner: processRunner, Command: "python3"}, time.Second, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the compile service: %v", err)
	}
	checker, isChecker := service.(types.SpecBuildChecker)
	if !isChecker {
		t.Fatalf("the compile service must satisfy types.SpecBuildChecker")
	}

	for _, framework := range oneCheckAllFrameworks {
		problems, checkError := checker.CheckSpecForFramework(framework, newXPostingCompileSpec(), testutil.NewXPostingIntent())

		if checkError != nil {
			t.Errorf("%s: expected the check to work, got %v", framework, checkError)
		}
		if framework == intakemodels.FrameworkTypeScript && len(problems) != 0 {
			t.Errorf("typescript must accept the x-posting spec, got %+v", problems)
		}
	}
	if nodeRunner.starts != 0 || processRunner.starts != 0 || storesOpened != 0 {
		t.Errorf("the check started %d node and %d other programs and opened %d stores; it must do none", nodeRunner.starts, processRunner.starts, storesOpened)
	}
}

// T6 (build side): a framework without a registered target gives an error, never an empty "passed" answer.
func TestCheckSpecForFrameworkWithoutATargetReturnsAnError(t *testing.T) {
	service, err := compiletarget.NewCompileService(nil, nil, []types.CompileTarget{}, storage.NewMemoryFileStore(),
		func(string) types.FileStore { return storage.NewMemoryFileStore() }, nil, types.PythonCheckSettings{}, time.Second, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the compile service: %v", err)
	}

	problems, checkError := service.(types.SpecBuildChecker).CheckSpecForFramework("cobol", newXPostingCompileSpec(), testutil.NewXPostingIntent())

	if checkError == nil || len(problems) != 0 {
		t.Errorf("expected an error and no problems, got %v and %+v", checkError, problems)
	}
}

// oneCheckFakeTarget is a target whose check passes (or not) and whose build refuses with a chosen error.
type oneCheckFakeTarget struct {
	name         string
	problems     []designmodels.SpecValidationProblem
	compileError error
}

func (target *oneCheckFakeTarget) Name() string { return target.name }

func (target *oneCheckFakeTarget) CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	return target.problems
}

func (target *oneCheckFakeTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	return buildmodels.CompileResult{}, target.compileError
}

// oneCheckServiceWith builds a compile service with one fake target.
func oneCheckServiceWith(t *testing.T, target types.CompileTarget) types.CompileService {
	t.Helper()

	service, err := compiletarget.NewCompileService(nil, nil, []types.CompileTarget{target}, storage.NewMemoryFileStore(),
		func(string) types.FileStore { return storage.NewMemoryFileStore() }, nil, types.PythonCheckSettings{}, time.Second, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the compile service: %v", err)
	}
	return service
}

// T7: a build refusal after a passed check says it is a Forge bug, names the check and never asks to edit the design.
func TestBuildRefusalAfterAPassedCheckSaysItIsAForgeBug(t *testing.T) {
	refusal := builderrors.NewErrCompileSpecUnsupported("guard", "on_fail", "on_fail must be stop or route(<direct successor>)")
	service := oneCheckServiceWith(t, &oneCheckFakeTarget{name: "n8n", compileError: refusal})

	checkError := service.CheckTargetCanCompile("n8n", newXPostingCompileSpec(), testutil.NewXPostingIntent())

	if checkError == nil {
		t.Fatalf("expected the refusal")
	}
	message := checkError.Error()
	for _, wanted := range []string{"Forge bug", "do not edit the design", "guard", "on_fail"} {
		if !strings.Contains(message, wanted) {
			t.Errorf("expected %q in the error, got %q", wanted, message)
		}
	}
	if strings.Contains(message, "spec.yaml") {
		t.Errorf("the error must not send the user to spec.yaml: %q", message)
	}
}

// T7: when the check already reported the problem, the refusal keeps its plain text and is not called a Forge bug.
func TestBuildRefusalOfADesignThatFailedTheCheckIsNotAForgeBug(t *testing.T) {
	problems := []designmodels.SpecValidationProblem{{Path: "nodes[2].on_fail", Message: "on_fail must be stop"}}
	refusal := builderrors.NewErrCompileSpecUnsupported("guard", "on_fail", "on_fail must be stop")
	service := oneCheckServiceWith(t, &oneCheckFakeTarget{name: "n8n", problems: problems, compileError: refusal})

	checkError := service.CheckTargetCanCompile("n8n", newXPostingCompileSpec(), testutil.NewXPostingIntent())

	if checkError == nil || strings.Contains(checkError.Error(), "Forge bug") {
		t.Errorf("expected the plain refusal, got %v", checkError)
	}
}

// 012 slice 8: an on_fail text with no known form is refused by n8n on every kind of node, because n8n would drop the
// instruction without a word; the forms with a meaning stay accepted.
func TestN8nCheckSpecRefusesAnOnFailTextItWouldDrop(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkN8n]
	testCases := []struct {
		onFail        string
		expectedPaths []string
	}{
		{onFail: "", expectedPaths: []string{}},
		{onFail: "stop", expectedPaths: []string{}},
		{onFail: "route(approve)", expectedPaths: []string{}},
		{onFail: "tell the owner", expectedPaths: []string{"nodes[1].on_fail", "nodes[2].on_fail"}},
		{onFail: "route()", expectedPaths: []string{"nodes[1].on_fail", "nodes[2].on_fail"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.onFail, func(t *testing.T) {
			spec := newXPostingCompileSpec()
			spec.Nodes[1].OnFail = testCase.onFail // the llm node
			spec.Nodes[2].OnFail = testCase.onFail // the check node

			paths := oneCheckPaths(target.CheckSpec(spec, testutil.NewXPostingIntent()))

			if !reflect.DeepEqual(paths, testCase.expectedPaths) {
				t.Errorf("expected problems at %q, got %q", testCase.expectedPaths, paths)
			}
		})
	}
}

// 012 slice 8: forge build compiles TypeScript first for every framework, so the TypeScript problems are reported too,
// and a part both targets refuse is reported once.
func TestCheckSpecForFrameworkAddsTheTypeScriptProblemsOnce(t *testing.T) {
	shared := designmodels.SpecValidationProblem{Path: "nodes[2].on_fail", Message: "n8n says no"}
	fixture := newCompileServiceFixture()
	fixture.targets = []types.CompileTarget{
		&oneCheckFakeTarget{name: "n8n", problems: []designmodels.SpecValidationProblem{shared}},
		&oneCheckFakeTarget{name: "typescript", problems: []designmodels.SpecValidationProblem{
			{Path: "nodes[2].on_fail", Message: "typescript says no"}, {Path: "schemas.digest", Message: "bad name"},
		}},
	}
	checker, isChecker := fixture.build(t).(types.SpecBuildChecker)
	if !isChecker {
		t.Fatal("expected the compile service to be the build check")
	}

	problems, err := checker.CheckSpecForFramework("n8n", newXPostingCompileSpec(), testutil.NewXPostingIntent())

	expectedProblems := []designmodels.SpecValidationProblem{shared, {Path: "schemas.digest", Message: "bad name"}}
	if err != nil || !reflect.DeepEqual(problems, expectedProblems) {
		t.Errorf("expected %+v, got %+v and %v", expectedProblems, problems, err)
	}
}

// 012 slice 8: the real build says "Forge bug" only for a refusal the check missed, never for a disk error or a
// missing Node.
func TestCompileCallsOnlyAMissedRefusalAForgeBug(t *testing.T) {
	missedRefusal := builderrors.NewErrCompileSpecUnsupported("guard", "on_fail", "on_fail must be stop")
	testCases := []struct {
		name         string
		compileError error
		nodeError    error
		isForgeBug   bool
	}{
		{name: "missed refusal", compileError: missedRefusal, isForgeBug: true},
		{name: "disk error", compileError: errors.New("no space left on device")},
		{name: "missing node", nodeError: errors.New("node: command not found")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			fixture.targets = []types.CompileTarget{&oneCheckFakeTarget{name: "typescript", compileError: testCase.compileError}}
			fixture.nodeRunner.versionError = testCase.nodeError

			_, err := fixture.build(t).Compile(context.Background(), "typescript", "")

			if err == nil || strings.Contains(err.Error(), "Forge bug") != testCase.isForgeBug {
				t.Errorf("expected a Forge bug text: %v, got %v", testCase.isForgeBug, err)
			}
			if testCase.isForgeBug && !errors.Is(err, missedRefusal) {
				t.Errorf("expected the error to keep the refusal, got %v", err)
			}
		})
	}
}
