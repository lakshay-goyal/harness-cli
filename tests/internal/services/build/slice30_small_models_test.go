package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice30PromptFor builds a builder prompt for one framework.
func slice30PromptFor(t *testing.T, framework string, node designmodels.SpecNode, spec *designmodels.WorkflowSpec) string {
	t.Helper()
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework}
	return build.BuildNodePrompt(types.NodePromptInput{Node: node, Spec: spec, Intent: intent, CurrentBody: "// body\n"})
}

// T1 (S07-001, 002, 016-026): the builder prompt has the blocks and one language per framework; task first and last.
func TestSlice30BuilderPromptPerFrameworkHasContextBlocksAndOneLanguage(t *testing.T) {
	testCases := []struct {
		framework     string
		languageLine  string
		forbidden     string
		importsNeedle string
		importsBlock  string // the block that names what the body may import
	}{
		{framework: "typescript", languageLine: "Write only TypeScript", forbidden: "Python", importsNeedle: "runLlmNode", importsBlock: "allowed_imports"},
		{framework: "agent-sdk", languageLine: "Write only TypeScript", forbidden: "Python", importsNeedle: "runLlmNode", importsBlock: "allowed_imports"},
		{framework: "python", languageLine: "Write only Python", forbidden: "TypeScript", importsNeedle: "context.node_id", importsBlock: "python_context_api"},
		{framework: "langgraph", languageLine: "Write only Python", forbidden: "TypeScript", importsNeedle: "context.node_id", importsBlock: "python_context_api"},
		{framework: "crewai", languageLine: "Write only Python", forbidden: "TypeScript", importsNeedle: "context.node_id", importsBlock: "python_context_api"},
		{framework: "n8n", languageLine: "n8n", forbidden: "Write only TypeScript", importsNeedle: "code.custom", importsBlock: "allowed_imports"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.framework, func(t *testing.T) {
			spec := buildPromptTestSpec()
			prompt := slice30PromptFor(t, testCase.framework, spec.Nodes[0], spec)

			if !strings.HasPrefix(prompt, "TASK: ") {
				t.Errorf("expected TASK first, got %q", prompt[:min(len(prompt), 120)])
			}
			lines := strings.Split(strings.TrimSpace(prompt), "\n")
			if !strings.HasPrefix(lines[len(lines)-1], "TASK: ") {
				t.Errorf("expected TASK last, got %q", lines[len(lines)-1])
			}
			if !strings.Contains(prompt, testCase.languageLine) {
				t.Errorf("expected language line %q", testCase.languageLine)
			}
			if strings.Contains(prompt, testCase.forbidden) {
				t.Errorf("prompt must not name %q", testCase.forbidden)
			}
			for _, blockName := range []string{"input_example", "output_example", testCase.importsBlock, "tests"} {
				text, present := buildPromptBlock(prompt, blockName)
				if !present || strings.TrimSpace(text) == "" {
					t.Errorf("expected non-empty block %q", blockName)
				}
				if blockName == "input_example" || blockName == "output_example" {
					if !json.Valid([]byte(text)) {
						t.Errorf("block %q must be valid JSON, got %q", blockName, text)
					}
				}
			}
			importsText, _ := buildPromptBlock(prompt, testCase.importsBlock)
			if !strings.Contains(importsText, testCase.importsNeedle) {
				t.Errorf("expected %q in %s, got %q", testCase.importsNeedle, testCase.importsBlock, importsText)
			}
			importsIndex := strings.Index(prompt, `name="`+testCase.importsBlock+`"`)
			exampleIndex := strings.Index(prompt, `name="input_example"`)
			if importsIndex < 0 || exampleIndex < 0 || importsIndex > exampleIndex {
				t.Errorf("expected the stable %s before the changing input_example", testCase.importsBlock)
			}
		})
	}
}

// T1 (S07-026): normal builder steps get no tools, repair gets Read only.
func TestSlice30BuilderRepairRequestGetsReadOnly(t *testing.T) {
	spec := buildServiceXPostingSpec()
	fixture := newBuildServiceFixture(t, spec)
	fixture.markBody(t, "guard", nodeBodyTestSpecHash)
	nodeHash := build.NodeSpecHash(spec, spec.Nodes[4])
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		{ID: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "mutant", Message: "TypeError: guard returned the wrong value", NodeID: "guard"}}},
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	if exists, _ := fixture.memoryStore.FileExists(build.NodeBodyPath("guard")); !exists || nodeHash == "" {
		t.Fatalf("arrange marked guard body")
	}

	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected the repaired build to pass, got %v", err)
	}

	guardRequests := []types.AgentRunRequest{}
	for _, request := range fixture.coreAdapter.requests {
		if strings.Contains(strings.Join(request.WriteAllowlist, ","), "src/nodes/guard/body.ts") {
			guardRequests = append(guardRequests, request)
		}
	}
	if len(guardRequests) < 1 {
		t.Fatalf("expected a repair request for guard")
	}
	if !reflect.DeepEqual(guardRequests[len(guardRequests)-1].AllowedTools, []string{"Read"}) {
		t.Errorf("expected Read only for repair, got %v", guardRequests[len(guardRequests)-1].AllowedTools)
	}
	for _, request := range fixture.coreAdapter.requests {
		if strings.Contains(strings.Join(request.WriteAllowlist, ","), "src/nodes/draft/body.ts") && len(request.AllowedTools) != 0 {
			t.Errorf("expected no tools for a normal builder step, got %v", request.AllowedTools)
		}
	}
}

// slice30Chooser is a fake small-model cause chooser.
type slice30Chooser struct {
	cause    string
	requests []build.CauseChoiceRequest
}

func (chooser *slice30Chooser) ChooseCause(ctx context.Context, request build.CauseChoiceRequest) (string, error) {
	chooser.requests = append(chooser.requests, request)
	return chooser.cause, nil
}

// failedCheck is the cause input of one failed check of a step.
func failedCheck(assertion string, message string) build.FailureInput {
	return build.FailureInput{NodeID: "draft", Failures: []sharedmodels.CheckFailure{{Assertion: assertion, Message: message, NodeID: "draft"}}}
}

// PQ-1: the evidence a user sees is the first line with a letter, never a bracket of a value difference, and the
// cause chooser reads the whole message.
func TestDiagnoseFailureShowsReadableEvidenceAndSendsTheWholeMessage(t *testing.T) {
	chooser := &slice30Chooser{cause: build.CauseCode}
	message := "---\nthe gate hummed in a new key\n  }\n  the last line"

	diagnosis := build.DiagnoseFailure(context.Background(), failedCheck("hum", message), chooser)

	if diagnosis.Evidence != "the gate hummed in a new key" {
		t.Errorf("expected the first readable line, got %q", diagnosis.Evidence)
	}
	if len(chooser.requests) != 1 || !strings.Contains(chooser.requests[0].Evidence, message) {
		t.Errorf("expected the whole message for the chooser, got %+v", chooser.requests)
	}
}

// T2 (S07-033-042, 080): every row of the cause table has evidence and the right cause.
func TestSlice30DiagnoseFailureCoversEveryCauseRow(t *testing.T) {
	schema := designmodels.JSONSchemaSubset{
		Type: "object", Required: []string{"when"},
		Properties: map[string]designmodels.JSONSchemaSubset{"when": {Type: "string", Format: "date"}},
	}
	requiresField := true
	requiresNoField := false
	testCases := []struct {
		name      string
		input     build.FailureInput
		chooser   *slice30Chooser
		wantCause string
		wantFix   string
	}{
		{name: "missing example", input: build.FailureInput{NodeID: "draft", ExampleMissing: true, Text: "Error: example missing for draft\nsecond line"}, wantCause: build.CauseTest, wantFix: "regenerate"},
		{name: "inputs null", input: build.FailureInput{NodeID: "draft", Text: `fixture "inputs" is null; fill it in`}, wantCause: build.CauseTest, wantFix: "regenerate"},
		{name: "example invalid for schema", input: build.FailureInput{NodeID: "draft", ExampleRaw: json.RawMessage(`{"when":"xk2q"}`), ExampleSchema: &schema, Text: "fixture validates"}, wantCause: build.CauseTest, wantFix: "regenerate"},
		{name: "missing input source schema optional", input: build.FailureInput{NodeID: "draft", MissingInput: "subject", SourceSchemaRequiresField: &requiresNoField, Text: "missing_input: subject"}, wantCause: build.CauseSpec, wantFix: "repair_spec"},
		{name: "missing input source requires field", input: build.FailureInput{NodeID: "draft", MissingInput: "subject", SourceSchemaRequiresField: &requiresField, Text: "missing_input: subject"}, wantCause: build.CauseCode, wantFix: "repair"},
		{name: "same failure with stub", input: build.FailureInput{NodeID: "draft", StubFailed: true, Text: "TypeError: Cannot read properties of undefined"}, wantCause: build.CauseTemplate, wantFix: "Forge bug"},
		{name: "test input breaks schema", input: build.FailureInput{NodeID: "draft", TestInputInvalid: true, Text: "test input breaks input schema: when is not a valid date"}, wantCause: build.CauseTest, wantFix: "test input"},
		{name: "type error in new code", input: build.FailureInput{NodeID: "draft", Failures: []sharedmodels.CheckFailure{{Assertion: "L1", Message: "TypeError: draft is not a function\n    at body.ts:4"}}}, wantCause: build.CauseCode, wantFix: "repair"},
		{name: "missing package", input: build.FailureInput{NodeID: "draft", Failures: []sharedmodels.CheckFailure{{Assertion: "python shared cases", Message: "ModuleNotFoundError: No module named 'crewai'"}}}, wantCause: build.CauseEnvironment, wantFix: "install"},
		{name: "wrong node version", input: build.FailureInput{NodeID: "draft", Text: "Node 20 is not supported; needs Node 22.18"}, wantCause: build.CauseEnvironment, wantFix: "install"},
		{name: "process could not start", input: build.FailureInput{NodeID: "draft", Text: "process could not start: spawn node ENOENT"}, wantCause: build.CauseEnvironment, wantFix: "retry once"},
		{name: "timeout", input: build.FailureInput{NodeID: "draft", Text: "test timed out after 30s"}, wantCause: build.CauseEnvironment, wantFix: "retry once"},
		{name: "network", input: build.FailureInput{NodeID: "draft", Text: "request failed: ECONNREFUSED network error"}, wantCause: build.CauseEnvironment, wantFix: "retry once"},
		{name: "wrong value in a TypeScript case", input: failedCheck("case: two_rows", "the output of tests/fixtures/shape/cases/two_rows.json must equal its \"expected\"\n+ actual - expected\n\n  {\n+   note: 'the app is not installed'\n  }"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "known-bad input not caught", input: failedCheck("mutants: every known-bad input is caught > mutant: empty is caught", "known-bad input tests/fixtures/guard/mutants/empty.json was not caught: the check passed it"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "known-good input rejected", input: failedCheck("known good: one passes", "the check rejected known-good input tests/fixtures/guard/cases/one.json: check_failed"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "step threw its own error", input: failedCheck("case: two_rows", "the network name is blank"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "random inputs broke the output schema", input: failedCheck("property: deterministic, pure, schema-valid", "property run 3 of 50 (seed 7) failed: the output does not match the output schema: count is missing"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "a case that timed out", input: failedCheck("case: two_rows", "test timed out after 30000ms"), wantCause: build.CauseEnvironment, wantFix: "retry once"},
		{name: "check without known-bad inputs", input: failedCheck("mutants: every known-bad input is caught", "check node guard declares no known-bad inputs (verify.mutants); a guard that catches nothing fails verification"), wantCause: build.CauseUnknown},
		{name: "wrong value in a Python case", input: failedCheck("python shared cases", `node shape case two_rows: expected {"count":2}, got {"count":3}`), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "Python step threw its own error", input: failedCheck("python shared cases", "node shape case two_rows: RuntimeError: no rows"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "Python known-bad input not caught", input: failedCheck("python shared cases", "node guard mutant empty: known-bad input was not caught"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "Python body cannot be loaded", input: failedCheck("python shared cases", "nodes/shape_body.py cannot be loaded: '(' was never closed (shape_body.py, line 3)"), wantCause: build.CauseCode, wantFix: "repair"},
		{name: "Python body needs a missing package", input: failedCheck("python shared cases", "nodes/shape_body.py cannot be loaded: No module named 'pandas'"), wantCause: build.CauseEnvironment, wantFix: "install"},
		{name: "Python case without inputs", input: failedCheck("python shared cases", "node shape case two_rows: inputs must be a JSON object"), wantCause: build.CauseTest, wantFix: "regenerate"},
		{name: "unknown without chooser", input: build.FailureInput{NodeID: "draft", Text: "the gate hummed in a new key"}, wantCause: build.CauseUnknown},
		{name: "unknown with chooser", input: build.FailureInput{NodeID: "draft", Text: "the gate hummed in a new key"}, chooser: &slice30Chooser{cause: build.CauseCode}, wantCause: build.CauseCode},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var chooser build.CauseChooser
			if testCase.chooser != nil {
				chooser = testCase.chooser
			}
			diagnosis := build.DiagnoseFailure(context.Background(), testCase.input, chooser)

			if diagnosis.Cause != testCase.wantCause {
				t.Fatalf("cause = %q, want %q (evidence %q)", diagnosis.Cause, testCase.wantCause, diagnosis.Evidence)
			}
			if diagnosis.NodeID != "draft" || strings.TrimSpace(diagnosis.Evidence) == "" || strings.TrimSpace(diagnosis.Fix) == "" {
				t.Errorf("expected node, evidence and fix, got %+v", diagnosis)
			}
			if testCase.wantFix != "" && !strings.Contains(strings.ToLower(diagnosis.Fix), strings.ToLower(testCase.wantFix)) {
				t.Errorf("fix = %q, want %q in it", diagnosis.Fix, testCase.wantFix)
			}
			if testCase.chooser != nil && (len(testCase.chooser.requests) != 1 || len(testCase.chooser.requests[0].Causes) != len(build.FailureCauses)) {
				t.Errorf("expected one chooser call with the closed cause list, got %+v", testCase.chooser.requests)
			}
		})
	}
}

// T2 (S07-040, 103): only process start, timeout and network retry once; package and version stop at once.
func TestSlice30EnvironmentRetryOnlyForProcessStartTimeoutNetwork(t *testing.T) {
	retryCase := build.DiagnoseFailure(context.Background(), build.FailureInput{NodeID: "draft", Text: "timeout"}, nil)
	stopCase := build.DiagnoseFailure(context.Background(), build.FailureInput{NodeID: "draft", Text: "ModuleNotFoundError: No module named 'crewai'"}, nil)
	if !build.DiagnosisAllowsEnvironmentRetry(retryCase) {
		t.Error("expected timeout to retry once")
	}
	if build.DiagnosisAllowsEnvironmentRetry(stopCase) {
		t.Error("a missing package must never retry the build")
	}
}

// T2 (S07-042): diagnosis JSON has cause, node_id, evidence and fix.
func TestSlice30FailureDiagnosisJSONFields(t *testing.T) {
	encoded, err := json.Marshal(build.FailureDiagnosis{Cause: build.CauseCode, NodeID: "draft", Evidence: "TypeError", Fix: "repair the body"})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"cause", "node_id", "evidence", "fix"} {
		if !strings.Contains(string(encoded), `"`+field+`"`) {
			t.Errorf("missing JSON field %q in %s", field, encoded)
		}
	}
}

// T2 (S07-044): repair caps are two per step and six per build.
func TestSlice30RepairCaps(t *testing.T) {
	if build.MaxRepairsPerStep != 2 || build.MaxRepairsPerBuild != 6 {
		t.Fatalf("caps = %d/%d, want 2/6", build.MaxRepairsPerStep, build.MaxRepairsPerBuild)
	}
	testCases := []struct {
		nodeRepairs  int
		totalRepairs int
		allowed      bool
	}{
		{0, 0, true}, {1, 1, true}, {2, 2, false}, {0, 6, false}, {1, 5, true},
	}
	for _, testCase := range testCases {
		if got := build.RepairAllowed(testCase.nodeRepairs, testCase.totalRepairs); got != testCase.allowed {
			t.Errorf("RepairAllowed(%d, %d) = %v, want %v", testCase.nodeRepairs, testCase.totalRepairs, got, testCase.allowed)
		}
	}
}

// slice30GuardFailure makes a one-failure node result.
func slice30GuardFailure(message string) verifymodels.NodeResult {
	return verifymodels.NodeResult{
		ID: "guard", Status: sharedmodels.CheckStatusFail,
		Failures: []sharedmodels.CheckFailure{{Assertion: "mutant duplicate_post is rejected", Message: message, NodeID: "guard"}},
	}
}

// T2 (S07-034, 081): a missing example is regenerated with zero extra builder calls.
func TestSlice30MissingExampleRegeneratesWithZeroBuilderCalls(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure(`fixture "inputs" is null; fill it in`),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected the regenerated example to pass, got %v", err)
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected one builder call for guard (zero repair calls), got %d", guardRuns)
	}
	if len(fixture.testGenerationService.receivedStores) < 2 {
		t.Errorf("expected the tests to be generated again, got %d generations", len(fixture.testGenerationService.receivedStores))
	}
	if !result.GateApproved {
		t.Errorf("expected the build to pass")
	}
}

// T2 (S07-045, 082): the same failure twice stops the loop early.
func TestSlice30SameFailureTwiceStopsEarly(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	failure := slice30GuardFailure("TypeError: guard returned the wrong value")
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{failure, failure}

	_, err := fixture.run()

	if err == nil {
		t.Fatal("expected the unchanged failure to stop the build")
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 2 {
		t.Errorf("expected initial + one repair builder run for guard, got %d", guardRuns)
	}
}

// T2 (S07-039, 087, 102): a missing CrewAI package is an environment failure with zero repair builder calls.
func TestSlice30MissingCrewAIPackageCallsNoRepairBuilder(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("ModuleNotFoundError: No module named 'crewai'"),
	}

	_, err := fixture.run()

	if err == nil {
		t.Fatal("expected the environment failure to stop the build")
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected zero repair builder calls for an environment failure, got %d guard runs", guardRuns)
	}
	if fixture.callLog.count("RunNodeTests guard") != 1 {
		t.Errorf("expected no test rerun after an environment stop, got %v", fixture.callLog.calls)
	}
}

// T2 (S07-039, 087): a direct Python build with a missing CrewAI package is an environment failure and calls no
// repair builder.
func TestSlice30MissingCrewAIPackageInDirectPythonBuildCallsNoRepairBuilder(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post in the brand voice.\n")), 0.2)}
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3)}
	runner := &directBuildFakePythonRunner{stderr: "ModuleNotFoundError: No module named 'crewai'", failTestNodeOnce: map[string]int{"guard": 1}}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, runner), fixture.settings, testutil.DiscardLogger(), fixture.clock)
	_, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, runner))
	if err == nil {
		t.Fatal("expected the missing CrewAI package to stop the build")
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected only the initial guard builder call and zero repairs, got %d", guardRuns)
	}
}

// T2 (S07-044): at most two repairs for one step.
func TestSlice30RepairsAtMostTwicePerStep(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 10))
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("TypeError: first wrong value"),
		slice30GuardFailure("TypeError: second wrong value"),
		slice30GuardFailure("TypeError: third wrong value"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}

	_, err := fixture.run()

	if err == nil {
		t.Fatal("expected the third failure to stop at the repair cap")
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 3 {
		t.Errorf("expected initial + two repairs for guard, got %d", guardRuns)
	}
}

// T2 (S07-078): each repair is a repair event and its builder cost is in the result.
func TestSlice30RepairEmitsEventAndKeepsCost(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("TypeError: guard returned the wrong value"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected the repair to pass, got %v", err)
	}
	repairs := 0
	for _, event := range fixture.eventSink.Events {
		if event.Type == eventadapters.EventTypeRepair {
			repairs++
		}
	}
	if repairs == 0 {
		t.Error("expected a repair event")
	}
	if result.CostUSD < 0.62 {
		t.Errorf("expected both builder runs' cost in the result, got %.2f", result.CostUSD)
	}
}

// slice30FakeSpecRepair is a fake repair_spec service that applies only after a person's yes.
type slice30FakeSpecRepair struct {
	calls    int
	applied  int
	prompter types.Prompter
}

func (repair *slice30FakeSpecRepair) RepairSpec(ctx context.Context, request types.SpecRepairRequest, prompter types.Prompter) (designmodels.SpecRepairOutcome, error) {
	repair.calls++
	repair.prompter = prompter
	if prompter == nil {
		return designmodels.SpecRepairOutcome{NeedsConfirmation: true, Suggestion: "change the design?"}, nil
	}
	answer, err := prompter.Ask(sharedmodels.Question{ID: "design.repair_spec", Kind: sharedmodels.QuestionKindConfirm, Text: "Save this design change?"})
	if err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	if len(answer.Values) == 0 || answer.Values[0] != sharedmodels.ConfirmAnswerYes {
		return designmodels.SpecRepairOutcome{Suggestion: "change the design?"}, nil
	}
	repair.applied++
	return designmodels.SpecRepairOutcome{Applied: true}, nil
}

// slice30AskingPrompter is a person prompter for the spec repair test.
type slice30AskingPrompter struct {
	answer string
	asked  int
}

func (prompter *slice30AskingPrompter) AsksPerson() bool { return true }

func (prompter *slice30AskingPrompter) Ask(sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.asked++
	if prompter.answer == "" {
		return sharedmodels.Answer{}, nil
	}
	return sharedmodels.Answer{Values: []string{prompter.answer}}, nil
}

// slice30RunWithRepair runs the fixture with an optional spec repair service and prompter.
func slice30RunWithRepair(t *testing.T, fixture *buildServiceFixture, repair types.SpecRepairService, prompter types.Prompter) (buildmodels.BuildResult, error) {
	t.Helper()
	dependencies := types.BuildDependencies{
		PhaseService: fixture.phaseService, SpecService: fixture.specService,
		IntentService: fixture.intentService, ProfileService: fixture.profileService,
		CompileService: fixture.compileService, TestGenerationService: fixture.testGenerationService,
		L1RunnerService: fixture.l1Runner, CoreAdapter: fixture.coreAdapter,
		EventSink: fixture.eventSink, EventRunID: func() string { return "run-build-progress" },
		ProjectFileStore: fixture.projectStore, ExportService: fixture.exportService,
		SecretEnvFileService: fixture.secretEnvFileService, NodeRunner: fixture.nodeRunner,
		DeploymentRepository: deployrepositories.NewDeploymentRepository(fixture.deployStore),
		SpecRepairService:    repair, RepairPrompter: prompter,
	}
	service := build.NewBuildService(dependencies, fixture.settings, testutil.DiscardLogger(), fixture.clock)
	return service.Build(fixture.ctx)
}

// T2 (S07-035, 047): a spec cause calls repair_spec and needs the person's yes.
func TestSlice30SpecCauseRepairNeedsUserYes(t *testing.T) {
	runCase := func(t *testing.T, prompter types.Prompter) (*slice30FakeSpecRepair, error) {
		t.Helper()
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
			slice30GuardFailure("missing_input: subject"),
			{ID: "guard", Status: sharedmodels.CheckStatusPass},
		}
		repair := &slice30FakeSpecRepair{}
		_, err := slice30RunWithRepair(t, fixture, repair, prompter)
		return repair, err
	}
	t.Run("no person stops", func(t *testing.T) {
		repair, err := runCase(t, nil)
		if err == nil || repair.calls == 0 || repair.applied != 0 {
			t.Errorf("expected repair_spec to stop without a person's yes, calls=%d applied=%d err=%v", repair.calls, repair.applied, err)
		}
	})
	t.Run("person says yes", func(t *testing.T) {
		prompter := &slice30AskingPrompter{answer: sharedmodels.ConfirmAnswerYes}
		repair, err := runCase(t, prompter)
		if err != nil || repair.calls != 1 || repair.applied != 1 || prompter.asked != 1 {
			t.Errorf("expected an applied repair after yes, calls=%d applied=%d asked=%d err=%v", repair.calls, repair.applied, prompter.asked, err)
		}
	})
}

// T3 (S07-054-060): the node_body schema takes optional problems, and hiding errors are found with a line number.
func TestSlice30NodeBodyProblemsAndHidingErrors(t *testing.T) {
	schemaText := string(assets.NodeBodySchemaJSON)
	for _, fragment := range []string{`"problems"`, "missing_file", "unclear_rule", "impossible_input", "other", `"detail"`} {
		if !strings.Contains(schemaText, fragment) {
			t.Errorf("node_body schema missing %q", fragment)
		}
	}
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindTransform}
	raw := json.RawMessage(`{"node_id":"draft","body_ts":"export function run(input) { return input; }\n","prompt_md":"","notes":"ok",` +
		`"problems":[{"kind":"missing_file","detail":"prompts/missing.md"},{"kind":"impossible_input","detail":"inputs is null"}],` +
		`"plan":{"plan":[{"step":"implement","serves":["R1"],"because":"one function"}],"conflicts":[],"missing":[]}}`)
	output, err := build.ParseNodeBodyOutput(raw, node)
	if err != nil {
		t.Fatalf("expected problems accepted, got %v", err)
	}
	if len(output.Problems) != 2 || output.Problems[0].Kind != "missing_file" {
		t.Fatalf("problems = %+v", output.Problems)
	}

	hidingCases := []struct {
		language string
		body     string
		kind     string
		line     int
	}{
		{language: "typescript", body: "export async function body(inputs) {\n  try { return work(inputs); } catch {}\n}\n", kind: "empty_catch", line: 2},
		{language: "python", body: "def body(inputs, context):\n    try:\n        return work(inputs)\n    except: pass\n", kind: "except_pass", line: 4},
		{language: "python", body: "def body(inputs, context):\n    try:\n        return work(inputs)\n    except:\n        return {}\n", kind: "bare_except", line: 4},
		{language: "typescript", body: "export async function body() {\n  try { return x(); } catch (error) { return {}; }\n}\n", kind: "return_normal_from_error", line: 2},
	}
	for _, testCase := range hidingCases {
		problems := build.FindHidingProblems(testCase.language, testCase.body, nil)
		if len(problems) == 0 {
			t.Errorf("%s: expected a hiding problem for %q", testCase.language, testCase.body)
			continue
		}
		found := false
		for _, problem := range problems {
			if problem.Kind == testCase.kind && problem.Line == testCase.line {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: expected kind %q line %d, got %+v", testCase.language, testCase.kind, testCase.line, problems)
		}
	}
	if problems := build.FindHidingProblems("typescript", hidingCases[3].body, []string{"If an input fails, return a fallback object with the error."}); len(problems) != 0 {
		t.Errorf("expected a matching spec rule to allow the fallback, got %+v", problems)
	}
}

// T3 (S07-055, 056): model problems are hints; Forge checks the file is really missing and inputs really impossible.
func TestSlice30VerifyNodeProblemsChecksHints(t *testing.T) {
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("prompts/exists.md", []byte("x")); err != nil {
		t.Fatal(err)
	}
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}
	problems := []buildmodels.NodeProblem{
		{Kind: "missing_file", Detail: "prompts/missing.md"},
		{Kind: "missing_file", Detail: "prompts/exists.md"},
		{Kind: "impossible_input", Detail: "the input schema needs a date but none can exist"},
		{Kind: "unclear_rule", Detail: "please explain"},
	}
	verified := build.VerifyNodeProblems(problems, node, nil, store, json.RawMessage(`null`))
	if len(verified) != 2 {
		t.Fatalf("expected one missing file and one impossible input verified, got %+v", verified)
	}
	if verified[0].Kind != "missing_file" || verified[0].Detail != "prompts/missing.md" {
		t.Errorf("unexpected verified missing file %+v", verified[0])
	}
	if verified[1].Kind != "impossible_input" {
		t.Errorf("unexpected verified impossible input %+v", verified[1])
	}
	validInput := build.VerifyNodeProblems(problems[2:3], node, nil, store, json.RawMessage(`{"items":["a"]}`))
	if len(validInput) != 0 {
		t.Errorf("expected impossible_input ignored with a usable input example, got %+v", validInput)
	}
}

// T3 (S07-055, 060): a hiding error is sent back once with the line number, then reported if it stays.
func TestSlice30HidingErrorSentBackOnceWithLine(t *testing.T) {
	t.Run("sent back once then fixed", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		bad := nodeBodyAnswer(t, "guard", "export async function body(inputs) {\n  try { return inputs; } catch {}\n}\n", "", "")
		good := nodeBodyAnswer(t, "guard", buildServiceValidBody("guard"), "", "")
		fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(bad), 0.1), buildServiceAnswer(string(good), 0.1)}

		result, err := fixture.run()

		if err != nil {
			t.Fatalf("expected the second answer to pass, got %v", err)
		}
		guardRequests := []types.AgentRunRequest{}
		for _, request := range fixture.coreAdapter.requests {
			if strings.Contains(strings.Join(request.WriteAllowlist, ","), "src/nodes/guard/body.ts") {
				guardRequests = append(guardRequests, request)
			}
		}
		if len(guardRequests) != 2 {
			t.Fatalf("expected one retry for guard, got %d requests", len(guardRequests))
		}
		if !strings.Contains(guardRequests[1].Prompt, `<forge-data name="answer_problem">line 2:`) {
			t.Errorf("expected the retry prompt to name the line, got %q", guardRequests[1].Prompt)
		}
		if len(result.Warnings) != 0 {
			t.Errorf("expected no warning once fixed, got %v", result.Warnings)
		}
	})
	t.Run("reported if it stays", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		bad := nodeBodyAnswer(t, "guard", "export async function body(inputs) {\n  try { return inputs; } catch {}\n}\n", "", "")
		fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(bad), 0.1), buildServiceAnswer(string(bad), 0.1)}

		result, err := fixture.run()

		if err != nil {
			t.Fatalf("expected the build to continue after reporting, got %v", err)
		}
		found := false
		for _, warning := range result.Warnings {
			if strings.Contains(warning, "hiding") && strings.Contains(warning, "line 2") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected a hiding-error warning in the result, got %v", result.Warnings)
		}
	})
}

// T2 (S07-043): repairUntilL1Passed diagnoses and repairs a code failure once.
func TestSlice30RepairUntilL1PassedRepairsCodeFailure(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("TypeError: guard is not a function"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected the code repair to pass, got %v", err)
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 2 {
		t.Errorf("expected initial + one repair builder run for guard, got %d", guardRuns)
	}
	guardRecord := buildServiceNodeRecord(t, result, "guard")
	if guardRecord.L1Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected guard pass after repair, got %+v", guardRecord)
	}
}

// T2 (S07-043, 102): an unknown cause stops with a typed node failure and no code change.
func TestSlice30UnknownCauseStopsWithoutChangingCode(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("guard returned ok"),
	}

	_, err := fixture.run()

	var nodeFailed *builderrors.ErrBuildNodeFailed
	if !errors.As(err, &nodeFailed) {
		t.Fatalf("expected ErrBuildNodeFailed, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed {
		t.Errorf("expected exit 6, got %d", sharederrors.ExitCodeFor(err))
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected no repair builder run for an unknown cause, got %d", guardRuns)
	}
}
