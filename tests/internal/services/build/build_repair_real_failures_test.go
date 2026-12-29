package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// realFailureCaseFile is the one case of the count step: whatever the trigger says, the count is 2.
const realFailureCaseFile = `{"schema_version":1,"node_id":"count","name":"two_rows","inputs":{"fired":{"fired_at":"2027-01-04T09:00:00.000Z"}},"expected":{"count":2}}` + "\n"

// realFailureRightBody and its broken versions are the bodies the fake builder writes for the count step.
const (
	realFailureRightBody = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  return { count: 2 };
}
`
	realFailureWrongValueBody = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  return { count: 3 };
}
`
	realFailureSyntaxErrorBody = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext: Promise<unknown> {
  return { count: 2 };
}
`
)

// realFailureSpec is a workflow of a trigger and one step the builder writes.
func realFailureSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "count-rows", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Count": {Type: "object", Required: []string{"count"}, Properties: map[string]designmodels.JSONSchemaSubset{"count": {Type: "integer"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "count", Kind: designmodels.NodeKindTransform, In: map[string]string{"fired": "start.out"}, Out: designmodels.NodeOutput{Schema: "Count"},
				Verify: designmodels.NodeVerify{Fixtures: []string{"two_rows"}}},
		},
		Edges: [][2]string{{"start", "count"}},
	}
}

// realBuildInput is what one real build needs: the workflow, the case files and the fake builder's answers for one step.
type realBuildInput struct {
	framework string
	program   string // the node or Python program of the framework
	spec      *designmodels.WorkflowSpec
	caseFiles map[string]string // project path → case file
	nodeID    string
	answers   []json.RawMessage
}

// realFailureBuild runs one build where only the model is a fake: the compile target, the generated tests, node or
// Python and the whole-workflow run are real.
func realFailureBuild(t *testing.T, input realBuildInput) (*buildServiceFixture, *slice30Chooser, buildmodels.BuildResult, error) {
	t.Helper()

	fixture, chooser, dependencies := realBuildSetup(t, input)
	result, err := directBuildRun(fixture, dependencies)
	return fixture, chooser, result, err
}

// realBuildSetup prepares the project folder and the services of a real build, so a test can run several builds of it.
func realBuildSetup(t *testing.T, input realBuildInput) (*buildServiceFixture, *slice30Chooser, types.BuildDependencies) {
	t.Helper()

	// 1. A project folder with the case files the step must pass.
	projectFolder := t.TempDir()
	for path, content := range input.caseFiles {
		writeFileForTest(t, projectFolder, path, content)
	}
	projectStore := storage.NewLocalFileStore(projectFolder)
	fixture := newBuildServiceFixture(t, input.spec)
	fixture.specService.SpecService = oneCheckSpecService() // the real spec rules and hash
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: input.framework, Hosting: sharedmodels.HostingThisComputer}
	fixture.projectStore = projectStore
	fixture.settings.ProjectDirectory = projectFolder
	fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 10))
	for _, answer := range input.answers {
		fixture.coreAdapter.answersByNode[input.nodeID] = append(fixture.coreAdapter.answersByNode[input.nodeID], buildServiceAnswer(string(answer), 0.1))
	}
	// 2. The real compile, test generation and test run services on that folder.
	processRunner := processadapters.NewProcessRunner()
	programRunner := processadapters.NewNodeRunner(input.program, processRunner, time.Now)
	environment := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: input.program}}
	compileService, err := compiletarget.NewCompileService(fixture.specService, fixture.intentService,
		[]types.CompileTarget{oneCheckAllTargets(t)[input.framework]}, projectStore,
		func(directory string) types.FileStore { return storage.NewLocalFileStore(directory) },
		programRunner, types.PythonCheckSettings{ProcessRunner: processRunner, Command: input.program, EnvironmentChecker: environment}, time.Minute, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the compile service: %v", err)
	}
	chooser := &slice30Chooser{cause: build.CauseUnknown}
	dependencies := directBuildDependencies(fixture, nil, programRunner)
	dependencies.CompileService = compileService
	dependencies.TestGenerationService = newTestGenerationServiceForTest(t)
	dependencies.L1RunnerService = build.NewL1RunnerService(fixture.specService,
		build.NewNodeTestFileRunner(programRunner, projectStore, build.DefaultNodeTestFileRunnerSettings()), types.L1RunnerSettings{}, testutil.DiscardLogger())
	dependencies.NodeRunner = programRunner
	if input.framework == "python" {
		dependencies.ProductEnvironmentService = environment
	}
	dependencies.CauseChooser = chooser
	return fixture, chooser, dependencies
}

// PQ-1: with real node, a wrong value and a syntax error each get one repair without a cause call, and the builder
// reads node's real error text.
func TestRealNodeFailureGetsOneRepairWithoutACauseCall(t *testing.T) {
	testCases := []struct {
		name          string
		brokenBody    string
		expectedTexts []string
	}{
		{name: "wrong value", brokenBody: realFailureWrongValueBody, expectedTexts: []string{`must equal its "expected"`, "count: 3"}},
		{name: "syntax error", brokenBody: realFailureSyntaxErrorBody, expectedTexts: []string{"SyntaxError", "src/nodes/count/body.ts:4"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, chooser, result, err := realFailureBuild(t, realBuildInput{
				framework: "typescript", program: typeScriptNodeCommandOrSkip(t), spec: realFailureSpec(), nodeID: "count",
				caseFiles: map[string]string{"tests/fixtures/count/cases/two_rows.json": realFailureCaseFile},
				answers: []json.RawMessage{
					nodeBodyAnswer(t, "count", testCase.brokenBody, "", ""), nodeBodyAnswer(t, "count", realFailureRightBody, "", ""),
				},
			})

			if err != nil {
				t.Fatalf("expected one repair and a passed build, got %v", err)
			}
			if len(fixture.coreAdapter.requests) != 2 {
				t.Fatalf("expected the first answer and one repair, got %d builder calls", len(fixture.coreAdapter.requests))
			}
			if len(chooser.requests) != 0 {
				t.Errorf("expected no cause call, got %+v", chooser.requests)
			}
			repairPrompt := fixture.coreAdapter.requests[1].Prompt
			for _, expectedText := range testCase.expectedTexts {
				if !strings.Contains(repairPrompt, expectedText) {
					t.Errorf("expected %q in the repair prompt, got %q", expectedText, repairPrompt)
				}
			}
			if !result.GateApproved {
				t.Errorf("expected the build gate to pass, got %+v", result)
			}
		})
	}
}

// plainPythonOrSkip returns the full path of a Python 3.11 or newer, or skips the test. A plain Python product needs
// no package, so pytest may be missing.
func plainPythonOrSkip(t *testing.T) string {
	t.Helper()

	pythonCommand := os.Getenv("FORGE_PYTHON_COMMAND")
	if strings.TrimSpace(pythonCommand) == "" {
		pythonCommand = "python3"
	}
	pythonPath, err := exec.LookPath(pythonCommand)
	if err != nil {
		t.Skip("python3 not available")
	}
	if err := exec.CommandContext(t.Context(), pythonPath, "-c", "import sys; sys.exit(sys.version_info < (3, 11))").Run(); err != nil {
		t.Skip("python3 is older than 3.11")
	}
	return pythonPath
}

// realWorkflowStopSpec is a workflow whose model step has no step tests: only the whole-workflow run finds its errors.
func realWorkflowStopSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "write-line", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Line": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "write", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "Write one line.", In: map[string]string{"fired": "start.out"},
				Out: designmodels.NodeOutput{Schema: "Line"}},
		},
		Edges: [][2]string{{"start", "write"}},
	}
}

// PQ-2: with real node and real Python, a step that stops the whole workflow is repaired once, and the builder reads
// the error of the program and the input the step really got.
func TestRealWorkflowStopGetsOneRepairWithTheErrorText(t *testing.T) {
	typeScriptRight := "export function buildPrompt(promptText: string, inputs: Record<string, unknown>): string {\n  return promptText;\n}\n"
	typeScriptThrows := "export function buildPrompt(promptText: string, inputs: Record<string, any>): string {\n  return promptText + inputs.fired.headlines.join();\n}\n"
	typeScriptBroken := "export function buildPrompt(promptText: string, inputs: Record<string, unknown>: string {\n  return promptText;\n}\n"
	pythonRight := "def build_prompt(prompt_text, inputs):\n    return prompt_text\n"
	pythonThrows := "def build_prompt(prompt_text, inputs):\n    return prompt_text + inputs[\"fired\"][\"headlines\"]\n"
	pythonBroken := "def build_prompt(prompt_text, inputs:\n    return prompt_text\n"
	testCases := []struct {
		name          string
		framework     string
		bodies        []string
		expectedError string
	}{
		{name: "TypeScript step throws", framework: "typescript", bodies: []string{typeScriptThrows, typeScriptRight}, expectedError: "reading 'join'"},
		{name: "TypeScript step does not load", framework: "typescript", bodies: []string{typeScriptBroken, typeScriptRight}, expectedError: "SyntaxError"},
		{name: "Python step throws", framework: "python", bodies: []string{pythonThrows, pythonRight}, expectedError: "KeyError: 'headlines'"},
		{name: "Python step does not load", framework: "python", bodies: []string{pythonBroken, pythonRight}, expectedError: "write_body.py cannot be loaded"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := realBuildInput{framework: testCase.framework, spec: realWorkflowStopSpec(), nodeID: "write"}
			if testCase.framework == "python" {
				input.program = plainPythonOrSkip(t)
			} else {
				input.program = typeScriptNodeCommandOrSkip(t)
			}
			for _, body := range testCase.bodies {
				answer := nodeBodyAnswer(t, "write", body, "Write one line.", "")
				if testCase.framework == "python" {
					answer = directBuildPythonAnswer(t, "write", body, "Write one line.")
				}
				input.answers = append(input.answers, answer)
			}

			fixture, _, result, err := realFailureBuild(t, input)

			if err != nil {
				t.Fatalf("expected one repair and a passed build, got %v", err)
			}
			if len(fixture.coreAdapter.requests) != 2 {
				t.Fatalf("expected the first answer and one repair, got %d builder calls", len(fixture.coreAdapter.requests))
			}
			failuresText, _ := buildPromptBlock(fixture.coreAdapter.requests[1].Prompt, "earlier_failures")
			if !strings.Contains(failuresText, testCase.expectedError) {
				t.Errorf("expected the real error in the repair prompt, got %q", failuresText)
			}
			if stepRan := strings.HasSuffix(testCase.name, "throws"); stepRan && !strings.Contains(failuresText, `{"fired":{"fired_at":"2027-01-04T09:00:00.000Z"`) {
				t.Errorf("expected the step's real input in the repair prompt, got %q", failuresText)
			}
			if !result.GateApproved {
				t.Errorf("expected the build gate to pass, got %+v", result)
			}
		})
	}
}

// cancellingL1Runner cancels the build while the tests of the count step run, as Ctrl-C does.
type cancellingL1Runner struct {
	cancel context.CancelFunc
}

// RunNodeTests passes the trigger step, and cancels the build at the count step.
func (runner *cancellingL1Runner) RunNodeTests(ctx context.Context, nodeIDs []string) (verifymodels.LayerResult, error) {
	if nodeIDs[0] != "count" {
		passed := verifymodels.NodeResult{ID: nodeIDs[0], Status: sharedmodels.CheckStatusPass}
		return verifymodels.LayerResult{Status: passed.Status, Nodes: []verifymodels.NodeResult{passed}}, nil
	}
	runner.cancel()
	return verifymodels.LayerResult{}, ctx.Err()
}

// PQ-1, PQ-2: with real node and real Python, a build that stops while a body that does not load is on disk never
// blocks the next build: the builder gets the step again.
func TestRealBuildAfterABrokenBodyAsksTheBuilderAgain(t *testing.T) {
	pythonRight := "def body(inputs, context):\n    return {\"count\": 2}\n"
	pythonBroken := "def body(inputs, context:\n    return {\"count\": 2}\n"
	testCases := []struct {
		name          string
		framework     string
		body          string
		answers       int  // how often the builder gives the broken body
		cancel        bool // cancel the first build while the step's tests run
		expectedError string
	}{
		{name: "TypeScript missing package", framework: "typescript", body: "import axios from \"axios\";\n" + realFailureRightBody, answers: 1, expectedError: "axios"},
		{name: "Python missing package", framework: "python", body: "import package_nobody_has\n" + pythonRight, answers: 1, expectedError: "package_nobody_has"},
		{name: "TypeScript cancelled", framework: "typescript", body: realFailureSyntaxErrorBody, answers: 1, cancel: true, expectedError: "cancelled"},
		{name: "TypeScript repair did not help", framework: "typescript", body: realFailureSyntaxErrorBody, answers: 2, expectedError: "SyntaxError"},
		{name: "Python repair did not help", framework: "python", body: pythonBroken, answers: 2, expectedError: "cannot be loaded"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := realBuildInput{framework: testCase.framework, spec: realFailureSpec(), nodeID: "count",
				caseFiles: map[string]string{"tests/fixtures/count/cases/two_rows.json": realFailureCaseFile}}
			answerOf := func(body string) json.RawMessage { return nodeBodyAnswer(t, "count", body, "", "") }
			rightBody := realFailureRightBody
			if testCase.framework == "python" {
				input.program = plainPythonOrSkip(t)
				answerOf = func(body string) json.RawMessage { return directBuildPythonAnswer(t, "count", body, "") }
				rightBody = pythonRight
			} else {
				input.program = typeScriptNodeCommandOrSkip(t)
			}
			for count := 0; count < testCase.answers; count++ {
				input.answers = append(input.answers, answerOf(testCase.body))
			}
			input.answers = append(input.answers, answerOf(rightBody))
			fixture, _, dependencies := realBuildSetup(t, input)

			// 1. The first build stops with the broken body.
			firstDependencies := dependencies
			if testCase.cancel {
				firstDependencies.L1RunnerService = &cancellingL1Runner{cancel: fixture.cancel}
			}
			_, err := directBuildRun(fixture, firstDependencies)
			if err == nil || !strings.Contains(err.Error(), testCase.expectedError) {
				t.Fatalf("expected the first build to stop with %q, got %v", testCase.expectedError, err)
			}
			if len(fixture.coreAdapter.requests) != testCase.answers {
				t.Fatalf("expected %d builder calls in the first build, got %d", testCase.answers, len(fixture.coreAdapter.requests))
			}

			// 2. The next build asks for the step again and passes.
			fixture.ctx = t.Context()
			result, err := directBuildRun(fixture, dependencies)
			if err != nil || !result.GateApproved {
				t.Fatalf("expected the next build to pass, got %+v %v", result, err)
			}
			if len(fixture.coreAdapter.requests) != testCase.answers+1 {
				t.Errorf("expected one more builder call, got %d", len(fixture.coreAdapter.requests))
			}
		})
	}
}

// PQ-1: the cause table reads the fixed texts of Forge's own test kits, so both kits must keep them.
func TestTestKitsKeepTheTextsTheCauseTableReads(t *testing.T) {
	supportFolder := assets.NodeTestTemplateDirectory + "/support/tests/nodes/support/"
	testCases := []struct {
		files fs.FS
		path  string
		texts []string
	}{
		{files: assets.NodeTestTemplateFiles, path: supportFolder + "transform_tests.ts", texts: []string{"test(`case: ", `test("property: `, `must equal its "expected"`}},
		{files: assets.NodeTestTemplateFiles, path: supportFolder + "check_tests.ts", texts: []string{"test(`known good: ", "test(`mutant: ", "the check rejected known-good input ", "was not caught: the check passed it"}},
		{files: assets.NodeTestTemplateFiles, path: supportFolder + "node_test_kit.ts", texts: []string{"asserts failed on the output of "}},
		{files: assets.PythonProjectFiles, path: "python/project/common/forge_runtime/node_cases.py", texts: []string{
			"node {node_id} case {name}: ", ": expected {compact_json(expected)}, got ", ": known-good input was rejected",
			"node {node_id} mutant {name}: known-bad input was not caught", "inputs must be a JSON object"}},
	}
	for _, testCase := range testCases {
		content, err := fs.ReadFile(testCase.files, testCase.path)
		if err != nil {
			t.Fatalf("expected the test kit %s, got %v", testCase.path, err)
		}
		for _, text := range testCase.texts {
			if !strings.Contains(string(content), text) {
				t.Errorf("%s no longer prints %q; change failure_cause.go with it", testCase.path, text)
			}
		}
	}
}

// PQ-1 (without node): recorded reports of a wrong value and of a known-bad input that was not caught are both code
// failures with readable evidence.
func TestRecordedKitFailuresAreCodeFailures(t *testing.T) {
	testCases := map[string]string{
		"wrong_value.xml":       `the output of tests/fixtures/shape/cases/two_rows.json must equal its "expected"`,
		"mutant_not_caught.xml": "known-bad input tests/fixtures/review/mutants/changed_value.json was not caught: the check passed it",
	}
	for reportFile, expectedEvidence := range testCases {
		t.Run(reportFile, func(t *testing.T) {
			testFileRunner, _ := l1RunnerWithFile(t, recordedNodeText(t, reportFile), 1, types.NodeTestFileRunnerSettings{})
			nodeResult, err := testFileRunner.RunTestFile(t.Context(), l1TestFilePath)
			if err != nil {
				t.Fatalf("expected a result, got %v", err)
			}

			diagnosis := build.DiagnoseFailure(t.Context(), build.FailureInput{NodeID: "shape", Failures: nodeResult.Failures}, nil)

			if diagnosis.Cause != build.CauseCode || diagnosis.Evidence != expectedEvidence {
				t.Errorf("expected a code failure with evidence %q, got %+v", expectedEvidence, diagnosis)
			}
		})
	}
}
