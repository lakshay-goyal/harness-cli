package build_test

import (
	"context"
	"errors"
	"fmt"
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
	"harness_cli/compile-target/definitions"
	"harness_cli/compile-target/n8n"
	"harness_cli/compile-target/python"
	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/lintrules"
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

// T2: the same for the Agent SDK target: many problems come back in one fixed order.
func TestCheckSpecReportsTheAgentSDKTargetProblemsInAFixedOrder(t *testing.T) {
	spec := newAgentSDKJobSearchSpec()
	spec.Edges = [][2]string{{"daily", "ghost"}}
	spec.Nodes[1].Uses = "not a connector"
	spec.Nodes[1].Retry = &designmodels.RetryPolicy{On: []string{"not-an-event"}, Max: 2}
	spec.Nodes[1].Timeout = "soon"
	spec.Nodes[1].OnFail = "tell the owner"
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]

	problems := target.CheckSpec(spec, agentSDKJobSearchIntent())

	expectedPaths := []string{"edges[0][1]", "nodes[1].uses", "nodes[1].retry.on[0]", "nodes[1].timeout", "nodes[1].on_fail"}
	if !reflect.DeepEqual(oneCheckPaths(problems), expectedPaths) {
		t.Fatalf("expected problems %q in a fixed order, got %+v", expectedPaths, problems)
	}
	if !strings.Contains(problems[0].Message, "ghost") {
		t.Errorf("expected the unknown edge problem to name ghost, got %+v", problems[0])
	}
	if !reflect.DeepEqual(problems, target.CheckSpec(spec, agentSDKJobSearchIntent())) {
		t.Errorf("a second call must give the same problems in the same order")
	}
	if oneCheckCompiles(target, spec) == nil {
		t.Error("expected Compile to refuse the same problems")
	}
}

// T2 (slice 22): no send or write tool reaches an agent.task allowlist, under any common name or mcp spelling.
func TestCheckSpecAndCompileRefuseSendAndWriteToolsInAgentTask(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]
	forbidden := []string{
		"mcp__gmail__send_email", "mcp__filesystem__write_file", "mcp:gmail/send_email",
		"SendEmail", "send_email", "slack_post_message", "gmail_send", "CreateIssue", "UpdateRow",
		"DeleteFile", "WriteFile", "Bash", "Shell", "ExecuteCommand", "PostTweet", "PublishPage",
	}
	for _, toolName := range forbidden {
		t.Run("refuses "+toolName, func(t *testing.T) {
			spec := agentTaskToolSpec([]any{toolName})
			problems := target.CheckSpec(spec, agentSDKJobSearchIntent())
			if len(problems) != 1 || problems[0].Path != "nodes[1].settings.tools[0]" ||
				!strings.Contains(problems[0].Message, "never gets a write or send tool") {
				t.Errorf("expected one tool refusal at nodes[1].settings.tools[0], got %+v", problems)
			}
			if oneCheckCompiles(target, spec) == nil {
				t.Errorf("expected Compile to refuse the forbidden tool %q", toolName)
			}
		})
	}
	accepted := agentTaskToolSpec([]any{"web_search", "mcp:job-feed/list_postings", "mcp__job-feed__list_postings"})
	if problems := target.CheckSpec(accepted, agentSDKJobSearchIntent()); len(problems) != 0 {
		t.Errorf("expected read tools to be accepted, got %+v", problems)
	}
	if err := oneCheckCompiles(target, accepted); err != nil {
		t.Errorf("expected read tools to compile, got %v", err)
	}
}

// Slice 22 re-review F4/F5: engine agent.task settings and engine node tools apply the shared tool-name grammar,
// known-builtin, duplicate and forbidden rules, including concatenated lowercase send/write stems.
func TestAgentSDKTargetRefusesBadToolNamesOnEngineSettingsAndNodeTools(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]
	engineNodeToolsSpec := func(tools []string) *designmodels.WorkflowSpec {
		spec := newAgentSDKJobSearchSpec()
		spec.Nodes[0].OnFail = "route(find_jobs)" // forces the Node engine path
		spec.Nodes[1].Tools = tools
		return spec
	}
	cases := []struct {
		name   string
		spec   *designmodels.WorkflowSpec
		path   string
		reason string
	}{
		{name: "unknown setting builtin", spec: agentTaskToolSpec([]any{"totally_unknown"}), path: "nodes[1].settings.tools[0]", reason: agentSDKNotAllowedReasonOf("totally_unknown")},
		{name: "bad mcp grammar setting", spec: agentTaskToolSpec([]any{"mcp:Jobs/list"}), path: "nodes[1].settings.tools[0]", reason: agentSDKMCPGrammarReason},
		{name: "duplicate setting tool", spec: agentTaskToolSpec([]any{"web_search", "web_search"}), path: "nodes[1].settings.tools[1]", reason: `tool "web_search" is listed twice`},
		{name: "compound forbidden setting tool", spec: agentTaskToolSpec([]any{"mcp:gmail/sendmail"}), path: "nodes[1].settings.tools[0]", reason: agentSDKForbiddenReasonOf("mcp:gmail/sendmail")},
		{name: "unknown node tool", spec: engineNodeToolsSpec([]string{"totally_unknown"}), path: "nodes[1].tools[0]", reason: agentSDKNotAllowedReasonOf("totally_unknown")},
		{name: "bad mcp grammar node tool", spec: engineNodeToolsSpec([]string{"mcp:Jobs/list"}), path: "nodes[1].tools[0]", reason: agentSDKMCPGrammarReason},
		{name: "duplicate node tool", spec: engineNodeToolsSpec([]string{"Read", "Read"}), path: "nodes[1].tools[1]", reason: `tool "Read" is listed twice`},
		{name: "compound forbidden node tool", spec: engineNodeToolsSpec([]string{"mcp:filesystem/writefile"}), path: "nodes[1].tools[0]", reason: agentSDKForbiddenReasonOf("mcp:filesystem/writefile")},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			problems := target.CheckSpec(testCase.spec, agentSDKJobSearchIntent())
			if len(problems) != 1 || problems[0].Path != testCase.path || !strings.Contains(problems[0].Message, testCase.reason) {
				t.Errorf("expected one problem at %s containing %q, got %+v", testCase.path, testCase.reason, problems)
			}
			if oneCheckCompiles(target, testCase.spec) == nil {
				t.Errorf("expected Compile to refuse the bad tool")
			}
		})
	}
}

// agentTaskToolSpec builds a one-agent-task workflow with the listed tool settings.
func agentTaskToolSpec(tools []any) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "agent-task", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "task", Kind: designmodels.NodeKindAgent, Block: "agent.task",
				Settings: map[string]any{"prompt": "Do it.", "tools": tools}},
		},
		Edges: [][2]string{{"start", "task"}},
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

	// 012 slice 19: n8n wires route(x) through the node error output, so the map node's on_fail route is not a
	// problem any more; the three real problems stay in fixed order.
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
				spec := oldSpecWithTarget(newXPostingCompileSpec(), framework) // a spec with a target gets the new rules as errors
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

// T4 (slice 22): the single-agent-only refusals are gone; two agents and an approval compile on the Node engine.
func TestAgentSDKTargetAcceptsTwoAgentsAndAnApprovalOnTheNodeEngine(t *testing.T) {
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
		if problems := target.CheckSpec(spec, agentSDKJobSearchIntent()); len(problems) != 0 {
			t.Errorf("%s: expected CheckSpec to accept the spec, got %+v", name, problems)
		}
		if err := oneCheckCompiles(target, spec); err != nil {
			t.Errorf("%s: expected Compile to accept the spec, got %v", name, err)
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
	service, err := compiletarget.NewCompileService(oneCheckSpecService(), nil, targetList, testutil.FailingFileStore{}, openStore, nodeRunner,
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
	service, err := compiletarget.NewCompileService(oneCheckSpecService(), nil, []types.CompileTarget{}, storage.NewMemoryFileStore(),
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

	service, err := compiletarget.NewCompileService(oneCheckSpecService(), nil, []types.CompileTarget{target}, storage.NewMemoryFileStore(),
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

// 012 slice 8 review 2, R04: a warning is not a reported refusal. A build that refuses a part the check only warned about
// is a Forge bug.
func TestBuildRefusalOfAPartTheCheckOnlyWarnedAboutIsAForgeBug(t *testing.T) {
	warnings := []designmodels.SpecValidationProblem{{Path: "nodes[2].on_fail", Message: "on_fail must be stop", Warning: true}}
	refusal := builderrors.NewErrCompileSpecUnsupported("guard", "on_fail", "on_fail must be stop")
	service := oneCheckServiceWith(t, &oneCheckFakeTarget{name: "n8n", problems: warnings, compileError: refusal})

	checkError := service.CheckTargetCanCompile("n8n", newXPostingCompileSpec(), testutil.NewXPostingIntent())

	if checkError == nil || !strings.Contains(checkError.Error(), "Forge bug") {
		t.Errorf("expected the Forge bug text, got %v", checkError)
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
		// n8n wires route(x) through the error output, but the target must be a direct successor: draft's
		// successor is guard, while guard's successor is approve, so only the llm node is refused.
		{onFail: "route(approve)", expectedPaths: []string{"nodes[1].on_fail"}},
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

// F1 (slice 19 review): n8n is built directly, so CheckSpecForFramework("n8n") keeps the shared spec checks and the
// n8n target's checks but never adds the TypeScript target's block or language rules.
func TestCheckSpecForFrameworkForN8nDoesNotAddTheTypeScriptProblems(t *testing.T) {
	n8nProblem := designmodels.SpecValidationProblem{Path: "nodes[2].on_fail", Message: "n8n says no"}
	fixture := newCompileServiceFixture()
	n8nTarget := &directBuildCountingTarget{name: "n8n", problems: []designmodels.SpecValidationProblem{n8nProblem}}
	tsTarget := &directBuildCountingTarget{name: "typescript", problems: []designmodels.SpecValidationProblem{
		{Path: "nodes[2].on_fail", Message: "typescript says no"}, {Path: "schemas.digest", Message: "bad name"},
	}}
	fixture.targets = []types.CompileTarget{n8nTarget, tsTarget}
	checker, isChecker := fixture.build(t).(types.SpecBuildChecker)
	if !isChecker {
		t.Fatal("expected the compile service to be the build check")
	}

	problems, err := checker.CheckSpecForFramework("n8n", newXPostingCompileSpec(), testutil.NewXPostingIntent())

	expectedProblems := []designmodels.SpecValidationProblem{n8nProblem}
	if err != nil || !reflect.DeepEqual(problems, expectedProblems) {
		t.Errorf("expected %+v, got %+v and %v", expectedProblems, problems, err)
	}
	if tsTarget.calls != 0 {
		t.Errorf("n8n must not call the TypeScript target check, got %d calls", tsTarget.calls)
	}
	if n8nTarget.calls != 1 {
		t.Errorf("expected one n8n target check, got %d", n8nTarget.calls)
	}
}

// F1 (slice 19 review): an n8n design with a JavaScript code.custom block passes the build check (and lint L0-17)
// and compiles, while its CheckSpec agrees with Compile.
func TestN8nCodeCustomJavaScriptPassesBuildCheckLintAndCompile(t *testing.T) {
	spec := n8nSlice19Spec()
	spec.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{
		ID: "custom", Kind: designmodels.NodeKindTransform, Block: "code.custom",
		Settings: map[string]any{"source": "function body(inputs) { return inputs; }", "language": "javascript"},
	})
	spec.Edges = append(spec.Edges, [2]string{"nothing", "custom"})
	intent := n8nSlice19Intent("n8n")
	targets := oneCheckAllTargets(t)
	n8nTarget := targets[intakemodels.FrameworkN8n]
	if problems := n8nTarget.CheckSpec(spec, intent); len(problems) != 0 {
		t.Fatalf("n8n target refused JavaScript code.custom: %+v", problems)
	}
	if _, err := n8nTarget.Compile(spec, intent, storage.NewMemoryFileStore()); err != nil {
		t.Fatalf("n8n target refused to compile JavaScript code.custom: %v", err)
	}
	checker := oneCheckMultiTargetService(t, targets[intakemodels.FrameworkTypeScript], n8nTarget)
	problems, err := checker.CheckSpecForFramework("n8n", spec, intent)
	if err != nil || len(problems) != 0 {
		t.Fatalf("CheckSpecForFramework(n8n) refused JavaScript code.custom: %+v (err %v)", problems, err)
	}
	findings := lintrules.NewCanBeBuiltRule(checker).Check(types.LintInput{Spec: spec, Intent: intent})
	if len(findings) != 0 {
		t.Fatalf("L0-17 refused a design the n8n build accepts: %+v", findings)
	}
}

// oneCheckMultiTargetService builds the real compile service with the given targets.
func oneCheckMultiTargetService(t *testing.T, targets ...types.CompileTarget) types.SpecBuildChecker {
	t.Helper()
	service, err := compiletarget.NewCompileService(oneCheckSpecService(), nil, targets, storage.NewMemoryFileStore(),
		func(string) types.FileStore { return storage.NewMemoryFileStore() }, nil, types.PythonCheckSettings{}, time.Second, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the compile service: %v", err)
	}
	checker, ok := service.(types.SpecBuildChecker)
	if !ok {
		t.Fatal("expected the compile service to be the build check")
	}
	return checker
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

// 012 slice 8, round 2: an on_fail text with no known form is refused on every kind of node by every target, because
// the generated project would ignore it without a word. Blank, stop and a route stay accepted where they were.
func TestEveryTargetRefusesAnOnFailTextWithoutAKnownForm(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for _, framework := range oneCheckAllFrameworks {
		if framework == intakemodels.FrameworkAgentSDK {
			continue // it compiles another shape of design; see the next test
		}
		for nodeIndex := range newXPostingCompileSpec().Nodes {
			for _, onFail := range []string{"tell the owner", "route()", "Stop"} {
				t.Run(fmt.Sprintf("%s/node %d/%s", framework, nodeIndex, onFail), func(t *testing.T) {
					spec := oldSpecWithTarget(newXPostingCompileSpec(), framework) // a spec with a target gets the new rules as errors
					spec.Nodes[nodeIndex].OnFail = onFail

					paths := oneCheckPaths(targets[framework].CheckSpec(spec, testutil.NewXPostingIntent()))

					if !reflect.DeepEqual(paths, []string{definitions.NodePath(nodeIndex) + ".on_fail"}) {
						t.Errorf("expected one problem at the on_fail of node %d, got %q", nodeIndex, paths)
					}
					if oneCheckCompiles(targets[framework], spec) == nil {
						t.Error("expected Compile to refuse the spec too")
					}
				})
			}
			spec := newXPostingCompileSpec()
			spec.Nodes[nodeIndex].OnFail = "stop"
			if problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent()); len(problems) != 0 {
				t.Errorf("%s: stop must stay accepted on node %d, got %+v", framework, nodeIndex, problems)
			}
		}
	}
}

// 012 slice 8, round 2: the agent-sdk target refuses free text on the trigger node too; stop stays accepted.
func TestAgentSDKRefusesAnOnFailTextOnTheTrigger(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]
	for onFail, expectedPaths := range map[string][]string{"tell the owner": {"nodes[0].on_fail"}, "stop": {}, "": {}} {
		spec := oldSpecWithTarget(newAgentSDKJobSearchSpec(), intakemodels.FrameworkAgentSDK) // a spec with a target gets the new rules as errors
		spec.Nodes[0].OnFail = onFail

		paths := oneCheckPaths(target.CheckSpec(spec, agentSDKJobSearchIntent()))

		if !reflect.DeepEqual(paths, expectedPaths) {
			t.Errorf("on_fail %q: expected problems at %q, got %q", onFail, expectedPaths, paths)
		}
		if compileError := oneCheckCompiles(target, spec); (compileError != nil) != (len(expectedPaths) > 0) {
			t.Errorf("on_fail %q: Compile must agree with the check, got %v", onFail, compileError)
		}
	}
}

// 012 slice 8, round 2: node ids become file names. The longest accepted id keeps every generated name below the 255
// bytes a file system allows, also the edge tests, whose name holds two ids; one letter more is refused.
func TestNodeIDLengthKeepsGeneratedFileNamesSafe(t *testing.T) {
	const longestFileName = 255
	targets := oneCheckAllTargets(t)
	longestID := strings.Repeat("a", definitions.MaxNodeIDLength)
	if edgeTestName := path.Base(build.EdgeTestFilePath(longestID, longestID)); len(edgeTestName) > longestFileName {
		t.Errorf("the edge test of two longest ids has a name of %d bytes", len(edgeTestName))
	}
	for _, framework := range oneCheckAllFrameworks {
		if framework == intakemodels.FrameworkAgentSDK {
			continue // no file of this target is named after a node
		}
		outputStore := storage.NewMemoryFileStore()

		result, err := targets[framework].Compile(oneCheckSpecWithLastID(longestID), testutil.NewXPostingIntent(), outputStore)

		if err != nil {
			t.Errorf("%s: the longest id must be accepted, got %v", framework, err)
		}
		for _, filePath := range result.Files {
			if len(path.Base(filePath)) > longestFileName {
				t.Errorf("%s: the file name %q is too long", framework, filePath)
			}
		}
	}
	problems := oneCheckSpecService().CheckSpec(oldSpecWithTarget(oneCheckSpecWithLastID(longestID+"a"), intakemodels.FrameworkTypeScript)) // a spec with a target gets the length limit as an error
	if len(problems) != 1 || problems[0].Path != definitions.NodePath(len(newXPostingCompileSpec().Nodes)-1)+".id" || !strings.Contains(problems[0].Message, "at most 100 characters") {
		t.Errorf("expected one problem about the length, got %+v", problems)
	}
	typeScriptProblems := targets[intakemodels.FrameworkTypeScript].CheckSpec(oldSpecWithTarget(oneCheckSpecWithLastID(longestID+"a"), intakemodels.FrameworkTypeScript), testutil.NewXPostingIntent())
	if !reflect.DeepEqual(oneCheckPaths(typeScriptProblems), []string{definitions.NodePath(len(newXPostingCompileSpec().Nodes)-1) + ".id"}) {
		t.Errorf("expected the target to refuse it as well, got %+v", typeScriptProblems)
	}
}

// oneCheckSpecWithLastID is the x-posting spec with another id for its last node, in the edges too.
func oneCheckSpecWithLastID(nodeID string) *designmodels.WorkflowSpec {
	spec := newXPostingCompileSpec()
	lastNode := &spec.Nodes[len(spec.Nodes)-1]
	for edgeIndex := range spec.Edges {
		if spec.Edges[edgeIndex][1] == lastNode.ID {
			spec.Edges[edgeIndex][1] = nodeID
		}
	}
	lastNode.ID = nodeID
	return spec
}

// 012 slice 8, round 2: the generated TypeScript uses the type Record itself, so a schema may not have that name; the
// text suggests another one and calls the place a schema name, not a node.
func TestCheckSpecRefusesASchemaNameTheGeneratedCodeUses(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkTypeScript]
	testCases := []struct {
		schemaName      string
		expectedMessage string
	}{
		{"Record", "cannot compile schema name Record: the generated TypeScript uses this name itself; use RecordData; suggested value: RecordData; say \"fix it\" in the chat"},
		{"digest", "cannot compile schema name digest: schema name must start with a capital letter and use only letters, digits and _; suggested value: Digest; say \"fix it\" in the chat"},
	}
	for _, testCase := range testCases {
		spec := oldSpecWithTarget(newXPostingCompileSpec(), intakemodels.FrameworkTypeScript) // a spec with a target gets the new rules as errors
		spec.Schemas[testCase.schemaName] = designmodels.JSONSchemaSubset{Type: "object"}

		problems := target.CheckSpec(spec, testutil.NewXPostingIntent())

		expectedProblems := []designmodels.SpecValidationProblem{{Path: "schemas." + testCase.schemaName, Message: testCase.expectedMessage}}
		if !reflect.DeepEqual(problems, expectedProblems) {
			t.Errorf("expected %+v, got %+v", expectedProblems, problems)
		}
		if compileError := oneCheckCompiles(target, spec); compileError == nil || compileError.Error() != testCase.expectedMessage {
			t.Errorf("expected Compile to refuse with the same text, got %v", compileError)
		}
	}
}

// 012 slice 8, round 2: the check lists the broken spec rules first, in file order, then what the targets refuse. A
// part that both refuse is listed once.
func TestCheckSpecForFrameworkListsSpecRulesBeforeTargetProblems(t *testing.T) {
	targets := oneCheckAllTargets(t)
	fixture := newCompileServiceFixture()
	fixture.specService.realChecker = oneCheckSpecService()
	fixture.targets = []types.CompileTarget{targets[intakemodels.FrameworkTypeScript], targets[intakemodels.FrameworkN8n]}
	spec := newXPostingCompileSpec()
	spec.Version = 2
	spec.Nodes[0].Uses = "not a connector"
	spec.Nodes[1].Out.Schema = "Nothing" // the spec rules and the TypeScript target both refuse it
	spec.Nodes[2].Rules = nil
	for _, framework := range []string{intakemodels.FrameworkTypeScript, intakemodels.FrameworkN8n} {
		problems, err := fixture.build(t).(types.SpecBuildChecker).CheckSpecForFramework(framework, spec, testutil.NewXPostingIntent())

		expectedPaths := []string{"version", "nodes[1].out.schema", "nodes[2].rules", "nodes[0].uses"}
		if err != nil || !reflect.DeepEqual(oneCheckPaths(problems), expectedPaths) {
			t.Errorf("%s: expected problems at %q, got %+v and %v", framework, expectedPaths, problems, err)
		}
	}
}
