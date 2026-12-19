package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Fix 1: builder prompt with large JSON blocks drops whole blocks, logs them and stays under limit.
func TestSlice30FixBuilderPromptDropsJSONBlocksOverLimit(t *testing.T) {
	spec := buildPromptTestSpec()
	spec.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{
		"text":   {Type: "string", Description: strings.Repeat("schema text ", 3000)},
		"extra1": {Type: "string", Description: strings.Repeat("more schema ", 3000)},
	}}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	var intent types.NodePromptInput
	intent.Node = spec.Nodes[0]
	intent.Spec = spec
	intent.CurrentBody = strings.Repeat("// body\n", 3000)
	prompt := build.BuildNodePromptWithLogger(intent, logger)
	if shared.EstimatePromptTokens(prompt) > shared.PromptTokenLimitBuilder {
		t.Errorf("builder prompt has %d tokens, over %d", shared.EstimatePromptTokens(prompt), shared.PromptTokenLimitBuilder)
	}
	if strings.Contains(prompt, `name="output_schema"`) && !strings.Contains(prompt, `</forge-data>`) {
		t.Error("JSON block was cut in the middle")
	}
	if !strings.Contains(logBuffer.String(), "dropped block") {
		t.Errorf("expected dropped blocks logged, got %q", logBuffer.String())
	}
}

// Fix 2: wrong-shape answer sender routes field+reason through shared.WrongShapeProblem.
func TestSlice30FixWrongShapeRetryUsesFieldAndReason(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	wrong := `{"node_id":"guard","body_ts":"x","prompt_md":"p","notes":""}`
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(wrong, 0.1)}
	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected retry to pass, got %v", err)
	}
	nodeRequests := []types.AgentRunRequest{}
	for index, request := range fixture.coreAdapter.requests {
		if fixture.coreAdapter.requestNodeIDs[index] == "draft" {
			nodeRequests = append(nodeRequests, request)
		}
	}
	if len(nodeRequests) != 2 || !strings.Contains(nodeRequests[1].Prompt, `name="answer_problem">node_id must be`) {
		t.Fatalf("expected field+reason retry, got %+v", nodeRequests)
	}
	if strings.Contains(nodeRequests[1].Prompt, `"body_ts":"x"`) {
		t.Error("retry prompt must not resend the wrong answer")
	}
}

// Fix 3: test-cause and spec-cause repairs count and emit repair events; spec path respects caps.
func TestSlice30FixTestAndSpecRepairsEmitEventsAndCount(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure(`fixture "inputs" is null; fill it in`),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected example regeneration to pass, got %v", err)
	}
	repairs := 0
	for _, event := range fixture.eventSink.Events {
		if event.Type == eventadapters.EventTypeRepair {
			repairs++
		}
	}
	if repairs != 1 {
		t.Errorf("expected one repair event for the test-cause repair, got %d", repairs)
	}

	t.Run("spec repair cap counts", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 20))
		fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
			slice30GuardFailure("missing_input: subject"),
			{ID: "guard", Status: sharedmodels.CheckStatusPass},
		}
		repair := &slice30FakeSpecRepair{}
		prompter := &slice30AskingPrompter{answer: sharedmodels.ConfirmAnswerYes}
		_, err := slice30RunWithRepair(t, fixture, repair, prompter)
		if err != nil || repair.applied != 1 {
			t.Fatalf("expected spec repair to apply, err=%v applied=%d", err, repair.applied)
		}
		events := 0
		for _, event := range fixture.eventSink.Events {
			if event.Type == eventadapters.EventTypeRepair {
				events++
			}
		}
		if events != 1 {
			t.Errorf("expected one repair event for the spec repair, got %d", events)
		}
	})
}

// Fix 4: unknown failure asks one closed-list chooser; the chosen cause drives the repair.
type slice30FixedChooser struct {
	calls []build.CauseChoiceRequest
	cause string
}

func (chooser *slice30FixedChooser) ChooseCause(_ context.Context, request build.CauseChoiceRequest) (string, error) {
	chooser.calls = append(chooser.calls, request)
	return chooser.cause, nil
}

func slice30RunWithChooser(t *testing.T, fixture *buildServiceFixture, chooser build.CauseChooser) (buildmodels.BuildResult, error) {
	t.Helper()
	deps := types.BuildDependencies{
		PhaseService: fixture.phaseService, SpecService: fixture.specService,
		IntentService: fixture.intentService, ProfileService: fixture.profileService,
		CompileService: fixture.compileService, TestGenerationService: fixture.testGenerationService,
		L1RunnerService: fixture.l1Runner, CoreAdapter: fixture.coreAdapter,
		EventSink: fixture.eventSink, EventRunID: func() string { return "run-build-progress" },
		ProjectFileStore: fixture.projectStore, ExportService: fixture.exportService,
		SecretEnvFileService: fixture.secretEnvFileService, NodeRunner: fixture.nodeRunner,
		DeploymentRepository: deployrepositories.NewDeploymentRepository(fixture.deployStore),
		CauseChooser:         chooser,
	}
	service := build.NewBuildService(deps, fixture.settings, testutil.DiscardLogger(), fixture.clock)
	return service.Build(fixture.ctx)
}

func TestSlice30FixCauseChooserChosenCodeRepairsOnce(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("something odd happened"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	chooser := &slice30FixedChooser{cause: build.CauseCode}
	if _, err := slice30RunWithChooser(t, fixture, chooser); err != nil {
		t.Fatalf("expected chosen code cause to repair, got %v", err)
	}
	if len(chooser.calls) != 1 || len(chooser.calls[0].Causes) != len(build.FailureCauses) {
		t.Fatalf("expected one chooser call with the closed list, got %+v", chooser.calls)
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 2 {
		t.Errorf("expected one repair after chooser chose code, got %d guard runs", guardRuns)
	}
}

// Fix 5: a recorded stronger model yes is required; suggestion only from bench pass table.
func TestSlice30FixConfigAndBenchStrongerPolicyHelpers(t *testing.T) {
	store := storage.NewMemoryFileStore()
	table := `{"schema_version":1,"run_directory":"r","rows":[{"task_id":"t","model":"strong/passed","passed":true,"pass_rate":1,"repetitions":3},{"task_id":"t","model":"strong/other","passed":false,"pass_rate":0,"repetitions":3}]}`
	if err := store.WriteFile(".forge-bench/runs/r1/model_table.json", []byte(table)); err != nil {
		t.Fatal(err)
	}
	loaded, err := shared.LoadBenchPassTable(store)
	if err != nil || len(shared.PassedBenchModels(loaded)) != 1 {
		t.Fatalf("loaded table = %+v, err=%v", loaded, err)
	}
	config := &sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Stronger: "strong/passed"}}
	if got := shared.StrongerModelSuggestion(config, loaded); got != "strong/passed" {
		t.Errorf("suggestion = %q", got)
	}
	if shared.StrongerModelAllowed(config, false, nil) {
		t.Error("stronger must not be allowed without a recorded yes")
	}
}

// Fix 6: an applied spec repair reloads the spec and regenerates tests before retesting.
type slice30ReloadSpecService struct {
	*buildServiceFakeSpecService
	newSpec *designmodels.WorkflowSpec
	calls   int
}

func (service *slice30ReloadSpecService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	service.calls++
	if service.calls >= 2 && service.newSpec != nil {
		return service.newSpec, nil
	}
	return service.buildServiceFakeSpecService.GetSpec(path)
}

type slice30CapturingTests struct {
	*buildServiceFakeTestGenerationService
	specs []*designmodels.WorkflowSpec
}

func (service *slice30CapturingTests) GenerateNodeTests(spec *designmodels.WorkflowSpec, out types.FileStore) ([]string, error) {
	service.specs = append(service.specs, spec)
	return service.buildServiceFakeTestGenerationService.GenerateNodeTests(spec, out)
}

func TestSlice30FixSpecRepairReloadsSpecAndRegeneratesTests(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("missing_input: subject"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	updated := buildServiceXPostingSpec()
	updated.Nodes[2].Rules = append(updated.Nodes[2].Rules, "handle missing subject from source schema")
	reloadSpec := &slice30ReloadSpecService{buildServiceFakeSpecService: fixture.specService, newSpec: updated}
	capturing := &slice30CapturingTests{buildServiceFakeTestGenerationService: fixture.testGenerationService}
	repair := &slice30FakeSpecRepair{}
	prompter := &slice30AskingPrompter{answer: sharedmodels.ConfirmAnswerYes}
	deps := types.BuildDependencies{
		PhaseService: fixture.phaseService, SpecService: reloadSpec,
		IntentService: fixture.intentService, ProfileService: fixture.profileService,
		CompileService: fixture.compileService, TestGenerationService: capturing,
		L1RunnerService: fixture.l1Runner, CoreAdapter: fixture.coreAdapter,
		EventSink: fixture.eventSink, EventRunID: func() string { return "run-build-progress" },
		ProjectFileStore: fixture.projectStore, ExportService: fixture.exportService,
		SecretEnvFileService: fixture.secretEnvFileService, NodeRunner: fixture.nodeRunner,
		DeploymentRepository: deployrepositories.NewDeploymentRepository(fixture.deployStore),
		SpecRepairService:    repair, RepairPrompter: prompter,
	}
	service := build.NewBuildService(deps, fixture.settings, testutil.DiscardLogger(), fixture.clock)
	if _, err := service.Build(fixture.ctx); err != nil {
		t.Fatalf("expected build to pass after spec reload, got %v", err)
	}
	if reloadSpec.calls < 2 {
		t.Errorf("expected spec reloaded after repair, calls=%d", reloadSpec.calls)
	}
	if len(capturing.specs) < 2 || capturing.specs[len(capturing.specs)-1] != updated {
		t.Errorf("expected tests regenerated with reloaded spec, got %d specs", len(capturing.specs))
	}
}

// Fix 7/8/9/10/11/12/13 extra behavior tests.
func TestSlice30FixCauseRowOrderAndRealSchemas(t *testing.T) {
	// Code row precedes environment row when both kinds of text are present.
	diag := build.DiagnoseFailure(context.Background(), build.FailureInput{NodeID: "n", Text: "TypeError: x is not a function; package not installed"}, nil)
	if diag.Cause != build.CauseCode {
		t.Errorf("cause = %q, want code first (row 5 before row 6)", diag.Cause)
	}
	// ModuleNotFoundError alone is environment.
	envDiag := build.DiagnoseFailure(context.Background(), build.FailureInput{NodeID: "n", Text: "ModuleNotFoundError: No module named 'crewai'"}, nil)
	if envDiag.Cause != build.CauseEnvironment {
		t.Errorf("ModuleNotFoundError cause = %q, want environment", envDiag.Cause)
	}
	// Test input invalid row.
	ti := build.DiagnoseFailure(context.Background(), build.FailureInput{NodeID: "n", TestInputInvalid: true, Text: "test input breaks input schema"}, nil)
	if ti.Cause != build.CauseTest {
		t.Errorf("test input cause = %q", ti.Cause)
	}
}

func TestSlice30FixStubFailureIsForgeBugAndNamesDiagnosis(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("WorkflowError: not_built: node guard has no body yet; run forge build"),
	}
	_, err := fixture.run()
	var forgeBug *builderrors.ErrBuildForgeBug
	if !errors.As(err, &forgeBug) {
		t.Fatalf("expected ErrBuildForgeBug, got %v", err)
	}
	if !strings.Contains(err.Error(), "guard") || !strings.Contains(err.Error(), "Forge bug") {
		t.Errorf("error must name step and cause: %v", err)
	}
}

func TestSlice30FixTestInputFailureRegeneratesNoBuilder(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("test input breaks input schema: when is not a date"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected test data regeneration to pass, got %v", err)
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected no repair builder call, got %d", guardRuns)
	}
}

func TestSlice30FixFailureErrorNamesStepCauseEvidenceFix(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("TypeError: guard returned the wrong value"),
		slice30GuardFailure("TypeError: guard returned the wrong value"),
	}
	_, err := fixture.run()
	if err == nil {
		t.Fatal("expected stop error")
	}
	message := err.Error()
	for _, want := range []string{"guard", "code", "TypeError", "repair"} {
		if !strings.Contains(strings.ToLower(message), strings.ToLower(want)) {
			t.Errorf("error %q must name %q", message, want)
		}
	}
}

func TestSlice30FixHidingScannerMultilineAndIndent(t *testing.T) {
	cases := []struct {
		name     string
		lang     string
		body     string
		wantKind string
	}{
		{name: "multiline empty catch", lang: "typescript", body: "export async function body() {\n  try { return x(); } catch (e) {\n  }\n}\n", wantKind: build.HidingEmptyCatch},
		{name: "multiline python except pass", lang: "python", body: "def body(i, c):\n    try:\n        return x()\n    except ValueError:\n        pass\n", wantKind: build.HidingExceptPass},
		{name: "python re-raise safe", lang: "python", body: "def body(i, c):\n    try:\n        return x()\n    except ValueError:\n        raise\n    return 1\n", wantKind: ""},
		{name: "typescript comment safe", lang: "typescript", body: "export function body() {\n  // catch {}\n  return 1;\n}\n", wantKind: ""},
		{name: "python comment safe", lang: "python", body: "def body(i, c):\n    # except: pass\n    return 1\n", wantKind: ""},
		{name: "return normal from catch", lang: "typescript", body: "export function body() {\n  try { return x(); } catch (e) {\n    return {};\n  }\n}\n", wantKind: build.HidingReturnFromError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := build.FindHidingProblems(tc.lang, tc.body, nil)
			if tc.wantKind == "" {
				if len(got) != 0 {
					t.Errorf("expected no hiding problem, got %+v", got)
				}
				return
			}
			found := false
			for _, p := range got {
				if p.Kind == tc.wantKind {
					found = true
				}
			}
			if !found {
				t.Errorf("expected %s, got %+v", tc.wantKind, got)
			}
		})
	}
}

func TestSlice30FixSampleExampleRespectsFormatRequiredEnum(t *testing.T) {
	spec := buildPromptTestSpec()
	spec.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{
		Type: "object", Required: []string{"when", "kind"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"when": {Type: "string", Format: "date"},
			"kind": {Type: "string", Enum: []string{"news", "other"}},
			"text": {Type: "string"},
		},
	}
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "typescript"}
	prompt := build.BuildNodePrompt(types.NodePromptInput{Node: spec.Nodes[0], Spec: spec, Intent: intent})
	out, ok := buildPromptBlock(prompt, "output_example")
	if !ok {
		t.Fatal("output_example missing")
	}
	var example map[string]any
	if err := json.Unmarshal([]byte(out), &example); err != nil {
		t.Fatalf("output_example invalid JSON: %v (%q)", err, out)
	}
	if example["when"] != "2026-01-15" {
		t.Errorf("date example = %v, want 2026-01-15", example["when"])
	}
	if example["kind"] != "news" {
		t.Errorf("enum example = %v, want news", example["kind"])
	}
	if _, ok := example["text"]; !ok {
		t.Errorf("required/schema property missing from example: %v", example)
	}
}

func TestSlice30FixTypeScriptAgentPromptOnlyInstructions(t *testing.T) {
	spec := buildPromptTestSpec()
	node := designmodels.SpecNode{ID: "agent", Kind: designmodels.NodeKindAgent}
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "typescript"}
	prompt := build.BuildNodePrompt(types.NodePromptInput{Node: node, Spec: spec, Intent: intent})
	if !strings.Contains(strings.ToLower(prompt), "only the agent's instructions") {
		t.Errorf("typescript agent prompt must ask only for instructions, got %q", prompt)
	}
}

func TestSlice30FixRepairRequestHasReadAllowlistOfNodeFiles(t *testing.T) {
	spec := buildServiceXPostingSpec()
	fixture := newBuildServiceFixture(t, spec)
	fixture.markBody(t, "guard", nodeBodyTestSpecHash)
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		{ID: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "mutant", Message: "TypeError: guard returned wrong", NodeID: "guard"}}},
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected repair to pass, got %v", err)
	}
	foundRepair := false
	for _, request := range fixture.coreAdapter.requests {
		if len(request.AllowedTools) == 1 && request.AllowedTools[0] == "Read" {
			foundRepair = true
			if len(request.ReadAllowlist) == 0 || request.ReadAllowlist[0] != "src/nodes/guard/body.ts" {
				t.Errorf("repair ReadAllowlist = %v, want the node's files", request.ReadAllowlist)
			}
		}
	}
	if !foundRepair {
		t.Error("expected a repair request")
	}
}

func TestSlice30FixProblemsVerifyRealExampleAndMissingFileActionable(t *testing.T) {
	spec := buildServiceXPostingSpec()
	// Valid non-null input example: impossible_input hint must NOT verify.
	verified := build.VerifyNodeProblems([]buildmodels.NodeProblem{{Kind: "impossible_input", Detail: "inputs is null"}}, spec.Nodes[2], spec, storage.NewMemoryFileStore(), json.RawMessage(`{"a":1}`))
	if len(verified) != 0 {
		t.Errorf("expected impossible_input unverified for real example, got %+v", verified)
	}
	// End-to-end: missing_file verified starts diagnosis before tests and maps to actionable cause.
	fixture := newBuildServiceFixture(t, spec)
	withProblem := `{"node_id":"guard","body_ts":"export async function run(input) { return input; }\n","prompt_md":"","notes":"ok","problems":[{"kind":"missing_file","detail":"src/missing.ts"}],"plan":{"plan":[{"step":"x","serves":["R1","R2","R3"],"because":"one function"}],"conflicts":[],"missing":[]}}`
	good := nodeBodyAnswer(t, "guard", buildServiceValidBody("guard"), "", "")
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(withProblem, 0.1), buildServiceAnswer(string(good), 0.1)}
	result, err := fixture.run()
	if err != nil {
		t.Fatalf("expected repair after verified missing file, got %v", err)
	}
	if result.Failure == nil || result.Failure.Cause == build.CauseUnknown || result.Failure.Cause == "" {
		t.Errorf("expected actionable diagnosis for verified missing_file, got %+v; nodes=%+v reqs=%v", result.Failure, result.Nodes, fixture.coreAdapter.requestNodeIDs)
	}
}

func TestSlice30FixHiddenProblemInPythonDiagnosesBeforeTests(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	answerWithProblem := func(nodeID string, body string, prompt string) json.RawMessage {
		encoded, err := json.Marshal(map[string]any{
			"node_id": nodeID, "body_py": body, "prompt_md": prompt, "notes": "x",
			"problems": []map[string]string{{"kind": "missing_file", "detail": "nodes/missing.py"}},
		})
		if err != nil {
			t.Fatalf("could not marshal answer with problem: %v", err)
		}
		return encoded
	}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post.\n")), 0.2)}
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{
		buildServiceAnswer(string(answerWithProblem("guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3),
		buildServiceAnswer(string(directBuildPythonAnswer(t, "guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3),
	}
	runner := &directBuildFakePythonRunner{}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, runner), fixture.settings, testutil.DiscardLogger(), fixture.clock)
	result, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, runner))
	if err != nil {
		t.Fatalf("expected Python build to recover, got %v", err)
	}
	if result.Failure == nil || result.Failure.Cause == build.CauseUnknown {
		t.Errorf("expected Python problem diagnosis before tests, got %+v", result.Failure)
	}
}

type slice30FixPrompter struct {
	answer string
	asked  []string
}

func (p *slice30FixPrompter) AsksPerson() bool { return true }
func (p *slice30FixPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	p.asked = append(p.asked, question.ID)
	if p.answer == "" {
		return sharedmodels.Answer{Values: []string{sharedmodels.ConfirmAnswerNo}}, nil
	}
	return sharedmodels.Answer{Values: []string{p.answer}}, nil
}

func slice30RunStrongerCase(t *testing.T, answer string) (buildmodels.BuildResult, *buildServiceFixture, *slice30FixPrompter, error) {
	t.Helper()
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 20))
	configStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(configStore), testutil.DiscardLogger(), testutil.FixedClock())
	if err := configService.SaveConfig(&sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Default: "base/model", Build: "base/model", Stronger: "strong/passed"}}); err != nil {
		t.Fatal(err)
	}
	table := `{"schema_version":1,"run_directory":"r","rows":[{"task_id":"t","model":"strong/passed","passed":true,"pass_rate":1,"repetitions":3}]}`
	if err := fixture.projectStore.WriteFile(".forge-bench/runs/r1/model_table.json", []byte(table)); err != nil {
		t.Fatal(err)
	}
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("TypeError: first wrong value"),
		slice30GuardFailure("TypeError: second wrong value"),
		slice30GuardFailure("TypeError: third wrong value"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	prompter := &slice30FixPrompter{answer: answer}
	deps := types.BuildDependencies{
		PhaseService: fixture.phaseService, SpecService: fixture.specService,
		IntentService: fixture.intentService, ProfileService: fixture.profileService,
		CompileService: fixture.compileService, TestGenerationService: fixture.testGenerationService,
		L1RunnerService: fixture.l1Runner, CoreAdapter: fixture.coreAdapter,
		EventSink: fixture.eventSink, EventRunID: func() string { return "run-build-progress" },
		ProjectFileStore: fixture.projectStore, ExportService: fixture.exportService,
		SecretEnvFileService: fixture.secretEnvFileService, NodeRunner: fixture.nodeRunner,
		DeploymentRepository: deployrepositories.NewDeploymentRepository(fixture.deployStore),
		ConfigService:        configService, RepairPrompter: prompter,
	}
	service := build.NewBuildService(deps, fixture.settings, testutil.DiscardLogger(), fixture.clock)
	result, err := service.Build(fixture.ctx)
	return result, fixture, prompter, err
}

// Fix 5: after two failed repairs and a yes the stronger model is used; without yes it is never called.
func TestSlice30FixBuildStrongerModelAsk(t *testing.T) {
	result, fixture, prompter, err := slice30RunStrongerCase(t, sharedmodels.ConfirmAnswerYes)
	if err != nil {
		t.Fatalf("expected escalation repair to pass, got %v", err)
	}
	guardModels := []string{}
	for index, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardModels = append(guardModels, fixture.coreAdapter.requests[index].Model)
		}
	}
	if len(guardModels) != 4 || guardModels[len(guardModels)-1] != "strong/passed" {
		t.Errorf("guard models = %v, want last strong/passed", guardModels)
	}
	if len(prompter.asked) == 0 || prompter.asked[0] != "build.stronger_model" {
		t.Errorf("expected stronger model question, got %v", prompter.asked)
	}
	if result.Failure == nil {
		t.Error("expected failure diagnosis kept")
	}

	_, noYesFixture, _, _ := slice30RunStrongerCase(t, sharedmodels.ConfirmAnswerNo)
	for _, request := range noYesFixture.coreAdapter.requests {
		if request.Model == "strong/passed" {
			t.Errorf("stronger model must not be called without yes: %+v", request.Model)
		}
	}
}

// Fix 7: missing_input source schema required decides spec vs code from the real bound schema.
func TestSlice30FixMissingInputUsesSourceSchema(t *testing.T) {
	specWithoutRequired := buildServiceXPostingSpec()
	specWithoutRequired.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{
		"text": {Type: "string"}, "subject": {Type: "string"},
	}}
	specWithoutRequired.Nodes[2].In = map[string]string{"subject": "draft.out.subject"}
	fixture := newBuildServiceFixture(t, specWithoutRequired)
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("missing_input: subject"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	repair := &slice30FakeSpecRepair{}
	prompter := &slice30AskingPrompter{answer: sharedmodels.ConfirmAnswerYes}
	res, err := slice30RunWithRepair(t, fixture, repair, prompter)
	if err != nil {
		t.Fatalf("expected spec repair to pass: %v", err)
	}
	if repair.calls == 0 {
		t.Errorf("source schema does not require field: expected spec repair (failure=%+v)", res.Failure)
	}

	specRequired := buildServiceXPostingSpec()
	specRequired.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"text", "subject"}, Properties: map[string]designmodels.JSONSchemaSubset{
		"text": {Type: "string"}, "subject": {Type: "string"},
	}}
	specRequired.Nodes[2].In = map[string]string{"subject": "draft.out.subject"}
	fixture2 := newBuildServiceFixture(t, specRequired)
	fixture2.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("missing_input: subject"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	repair2 := &slice30FakeSpecRepair{}
	prompter2 := &slice30AskingPrompter{answer: sharedmodels.ConfirmAnswerYes}
	if _, err := slice30RunWithRepair(t, fixture2, repair2, prompter2); err != nil {
		t.Fatalf("expected code repair to pass: %v", err)
	}
	if repair2.calls != 0 {
		t.Error("source schema requires field: expected code repair, not spec")
	}
}
