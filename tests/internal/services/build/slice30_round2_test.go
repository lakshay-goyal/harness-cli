package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Round 2 blocker: production chooser uses the real core adapter sink guard, emits model_call with role
// build_cause, gives each call a unique run id and hands its cost to the build result.
type slice30Round2ChooserClient struct {
	runIDs  []string
	prompts []string
	cause   string
}

func (client *slice30Round2ChooserClient) Call(_ context.Context, method string, params any, result any) error {
	if method != "agent.run" {
		return sharederrors.NewErrCapabilityNotSupported("typescript", method)
	}
	encoded, _ := json.Marshal(params) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this fake client has no *testing.T
	var decoded map[string]any
	_ = json.Unmarshal(encoded, &decoded)
	if runID, ok := decoded["run_id"].(string); ok {
		client.runIDs = append(client.runIDs, runID)
	}
	if prompt, ok := decoded["prompt"].(string); ok {
		client.prompts = append(client.prompts, prompt)
	}
	cause := client.cause
	if cause == "" {
		cause = "code"
	}
	payload := `{"session_id":"sess-1","final_text":"done","structured_output_json":{"cause":"` + cause + `"},"usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.25},"stop_reason":"completed"}`
	return json.Unmarshal([]byte(payload), result)
}

func (client *slice30Round2ChooserClient) Capabilities() []string {
	return []string{"agent.run", "agent.abort", "agent.fork"}
}

func (client *slice30Round2ChooserClient) Hello() types.HelloResult {
	return types.HelloResult{ProtocolVersion: 1, Language: "typescript", Capabilities: client.Capabilities()}
}

func (client *slice30Round2ChooserClient) Close(context.Context) error { return nil }

type slice30Round2ChooserStarter struct {
	client *slice30Round2ChooserClient
}

func (starter *slice30Round2ChooserStarter) Language() string { return "typescript" }

func (starter *slice30Round2ChooserStarter) StartSidecar(_ context.Context, _ types.Handlers) (types.Client, error) {
	return starter.client, nil
}

func TestSlice30Round2ProductionCauseChooserPassesSinkGuardAndRecordsCost(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	client := &slice30Round2ChooserClient{}
	adapter := coreadapters.NewSidecarCoreAdapter(&slice30Round2ChooserStarter{client: client}, testutil.AllowAllToolCallDecider{})
	sink := &testutil.RecordingEventSink{}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	chooser := build.NewSmallModelCauseChooser(adapter, fixture.profileService, t.TempDir(), logger,
		build.SmallModelCauseChooserOptions{
			EventSink: sink, CurrentTime: fixture.clock,
			RandomSource: bytes.NewReader(bytes.Repeat([]byte{1, 2, 3, 4, 5, 6}, 10)),
		})
	usages := []types.Usage{}
	request := build.CauseChoiceRequest{NodeID: "guard", Evidence: "the gate hummed", Causes: build.FailureCauses,
		RecordUsage: func(usage types.Usage) { usages = append(usages, usage) }}
	first, firstErr := chooser.ChooseCause(context.Background(), request)
	second, secondErr := chooser.ChooseCause(context.Background(), request)
	if firstErr != nil || secondErr != nil || first != build.CauseCode || second != build.CauseCode {
		t.Fatalf("ChooseCause = %q/%v, %q/%v; log=%s", first, firstErr, second, secondErr, logBuffer.String())
	}
	if len(client.runIDs) != 2 || client.runIDs[0] == client.runIDs[1] || !strings.HasPrefix(client.runIDs[0], "cause-") {
		t.Errorf("expected two unique cause run ids, got %v", client.runIDs)
	}
	modelCalls := []types.ModelCallData{}
	runIDs := map[string]bool{}
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeModelCall {
			continue
		}
		var data types.ModelCallData
		if json.Unmarshal(event.Data, &data) == nil {
			modelCalls = append(modelCalls, data)
			runIDs[event.RunID] = true
		}
	}
	if len(modelCalls) != 2 || modelCalls[0].Role != types.ModelRoleBuildCause {
		t.Fatalf("expected two build_cause model_call events, got %+v", modelCalls)
	}
	if len(runIDs) != 2 {
		t.Errorf("expected unique event run ids, got %v", runIDs)
	}
	if len(usages) != 2 || usages[0].CostUSD != 0.25 {
		t.Errorf("expected chooser usage cost passed back, got %+v", usages)
	}
	if len(client.prompts) != 2 || !strings.HasPrefix(client.prompts[0], "TASK: ") || !strings.Contains(client.prompts[0], `<forge-data name="evidence">`) {
		t.Errorf("expected task-first chooser prompt with evidence data block, got %q", client.prompts)
	}
}

// Round 2 blocker: the chooser's usage cost is added to the node record and therefore the build result.
type slice30Round2CostChooser struct{}

func (slice30Round2CostChooser) ChooseCause(_ context.Context, request build.CauseChoiceRequest) (string, error) {
	if request.RecordUsage != nil {
		request.RecordUsage(types.Usage{CostUSD: 0.75, CostSource: types.CostSourceOpenRouterCost})
	}
	return build.CauseCode, nil
}

func TestSlice30Round2ChooserCostIsInBuildResult(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("something odd happened"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	result, err := slice30RunWithChooser(t, fixture, slice30Round2CostChooser{})
	if err != nil {
		t.Fatalf("expected chosen code cause to repair, got %v", err)
	}
	guard := buildServiceNodeRecord(t, result, "guard")
	if guard.CostUSD < 0.75 {
		t.Errorf("guard record cost = %.2f, want chooser cost 0.75 included", guard.CostUSD)
	}
	if result.CostUSD < 0.75 {
		t.Errorf("build result cost = %.2f, want chooser cost 0.75 included", result.CostUSD)
	}
}

func TestSlice30Round2ProductionCauseChooserRejectsCauseOutsideList(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	client := &slice30Round2ChooserClient{cause: "made_up"}
	adapter := coreadapters.NewSidecarCoreAdapter(&slice30Round2ChooserStarter{client: client}, testutil.AllowAllToolCallDecider{})
	chooser := build.NewSmallModelCauseChooser(adapter, fixture.profileService, t.TempDir(), testutil.DiscardLogger(),
		build.SmallModelCauseChooserOptions{EventSink: &testutil.RecordingEventSink{}, CurrentTime: fixture.clock,
			RandomSource: bytes.NewReader(bytes.Repeat([]byte{7, 8, 9}, 10))})
	_, err := chooser.ChooseCause(context.Background(), build.CauseChoiceRequest{NodeID: "guard", Evidence: "odd", Causes: build.FailureCauses})
	var invalid *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalid) {
		t.Fatalf("expected typed invalid input error, got %T %v", err, err)
	}
}

// Round 2 major: a real Python traceback ModuleNotFoundError is environment with zero repair builder calls.
func TestSlice30Round2PythonTracebackModuleNotFoundIsEnvironmentZeroBuilder(t *testing.T) {
	stderr := "Traceback (most recent call last):\n" +
		"  File \"exports/python/nodes/guard_body.py\", line 3, in <module>\n" +
		"    import crewai\n" +
		"ModuleNotFoundError: No module named 'crewai'\n"
	diag := build.DiagnoseFailure(context.Background(), build.FailureInput{NodeID: "guard", Text: stderr}, nil)
	if diag.Cause != build.CauseEnvironment {
		t.Fatalf("traceback cause = %q, want environment (diagnosis %+v)", diag.Cause, diag)
	}
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post.\n")), 0.2)}
	fixture.coreAdapter.answersByNode["guard"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
		"guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3)}
	runner := &directBuildFakePythonRunner{stderr: stderr, failTestNodeOnce: map[string]int{"guard": 1}}
	strategies := build.NewBuildStrategies(directBuildDependencies(fixture, nil, runner), fixture.settings, testutil.DiscardLogger(), fixture.clock)
	_, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, runner))
	if err == nil {
		t.Fatal("expected environment failure to stop the build")
	}
	if runner.failTestNodeOnce["guard"] != 0 {
		t.Errorf("expected one guard test run, remaining=%d", runner.failTestNodeOnce["guard"])
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected zero repair builder calls for environment failure, got %d guard runs", guardRuns)
	}
}

// Round 2 review major: real WorkflowError missing_input text parses the bound field and picks the right cause.
func TestSlice30Round2RealMissingInputTextUsesBoundField(t *testing.T) {
	runCase := func(t *testing.T, required bool) (int, *buildmodels.BuildResult, error) {
		t.Helper()
		spec := buildServiceXPostingSpec()
		spec.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{
			Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"text": {Type: "string"}, "subject": {Type: "string"},
			},
		}
		if required {
			spec.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{
				Type: "object", Required: []string{"text", "subject"}, Properties: map[string]designmodels.JSONSchemaSubset{
					"text": {Type: "string"}, "subject": {Type: "string"},
				},
			}
		}
		spec.Nodes[2].In = map[string]string{"subject": "draft.out.subject"}
		fixture := newBuildServiceFixture(t, spec)
		fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 20))
		fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
			slice30GuardFailure("WorkflowError: missing_input: node guard needs field subject of draft, which has none"),
			{ID: "guard", Status: sharedmodels.CheckStatusPass},
		}
		repair := &slice30FakeSpecRepair{}
		prompter := &slice30AskingPrompter{answer: sharedmodels.ConfirmAnswerYes}
		result, err := slice30RunWithRepair(t, fixture, repair, prompter)
		return repair.calls, &result, err
	}
	specCalls, _, err := runCase(t, false)
	if err != nil || specCalls != 1 {
		t.Errorf("optional source field: expected spec repair, calls=%d err=%v", specCalls, err)
	}
	codeCalls, _, err := runCase(t, true)
	if err != nil || codeCalls != 0 {
		t.Errorf("required source field: expected code repair, spec calls=%d err=%v", codeCalls, err)
	}
}

// Round 2 review major: the real stub failure text is the Forge-bug row.
func TestSlice30Round2RealStubFailureTextIsForgeBug(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("WorkflowError: not_built: node guard has no body yet; run forge build"),
	}
	_, err := fixture.run()
	var forgeBug *builderrors.ErrBuildForgeBug
	if !errors.As(err, &forgeBug) {
		t.Fatalf("expected ErrBuildForgeBug for real stub text, got %v", err)
	}
	if forgeBug.ErrorCode() != "build_forge_bug" && !strings.Contains(strings.ToLower(err.Error()), "forge bug") {
		t.Errorf("expected Forge bug diagnosis, got %v", err)
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected no repair builder call for stub failure, got %d guard runs", guardRuns)
	}
}

// Round 2 review major: an actual invalid fixture file is read and diagnosed as a test cause with no builder repair.
func TestSlice30Round2InvalidActualFixtureIsTestCauseNoBuilderRepair(t *testing.T) {
	spec := buildServiceXPostingSpec()
	spec.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{
		Type: "object", Required: []string{"when"},
		Properties: map[string]designmodels.JSONSchemaSubset{"when": {Type: "string", Format: "date"}},
	}
	spec.Nodes[2].In = map[string]string{"post": "draft.out"}
	fixture := newBuildServiceFixture(t, spec)
	if err := fixture.memoryStore.WriteFile("tests/fixtures/guard/cases/good.json", []byte(`{"schema_version":1,"node_id":"guard","name":"good","inputs":{"post":{"when":"xk2q"}},"expected":null}`)); err != nil {
		t.Fatal(err)
	}
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("fixture tests/fixtures/guard/cases/good.json failed"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	result, err := fixture.run()
	if err != nil {
		t.Fatalf("expected invalid fixture regeneration to pass, got %v", err)
	}
	if result.Failure == nil || result.Failure.Cause != build.CauseTest {
		t.Errorf("failure = %+v, want test cause", result.Failure)
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected zero repair builder calls for invalid fixture, got %d guard runs", guardRuns)
	}
}

// Round 2 review major: direct Python builder prompt logs prompt-limit drops (not nil logger).
func TestSlice30Round2PythonBuilderPromptDropIsLogged(t *testing.T) {
	spec := buildPromptTestSpec()
	node := spec.Nodes[0]
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "python"}
	prompt := build.BuildPythonNodePromptWithLogger("python", types.NodePromptInput{
		Node: node, Spec: spec, Intent: intent, CurrentBody: strings.Repeat("x", 30000),
	}, logger)
	if shared.EstimatePromptTokens(prompt) > shared.PromptTokenLimitBuilder {
		t.Errorf("python prompt has %d tokens, over %d", shared.EstimatePromptTokens(prompt), shared.PromptTokenLimitBuilder)
	}
	if !strings.Contains(logBuffer.String(), "dropped block") {
		t.Errorf("expected dropped block logged, got %q", logBuffer.String())
	}
	// The service path with the fixture logger must also log the drop.
	serviceSpec := buildPromptTestSpec()
	serviceSpec.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{
		"text": {Type: "string", Description: strings.Repeat("schema text ", 4000)},
	}}
	fixture := newBuildServiceFixture(t, serviceSpec)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	runner := &directBuildFakePythonRunner{}
	_, _ = directBuildRun(fixture, directBuildDependencies(fixture, nil, runner))
	if !strings.Contains(fixture.logOutput.String(), "dropped block") {
		t.Errorf("expected the direct Python build logger to record prompt drop, got %q", fixture.logOutput.String())
	}
}

// slice30Round2PythonRunner fails the guard test its first failCount times with a different message each time,
// so the repeated-failure guard does not stop a legitimate repair loop in the test.
type slice30Round2PythonRunner struct {
	failCount int
	testCalls int
}

func (runner *slice30Round2PythonRunner) Run(_ context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	if testNodeIDOfArguments(request.Arguments) == "guard" {
		runner.testCalls++
		if runner.testCalls <= runner.failCount {
			return types.NodeRunResult{ExitCode: 1, Stderr: []byte("TypeError: guard failed case " + string(rune('0'+runner.testCalls)))}, nil
		}
	}
	return types.NodeRunResult{ExitCode: 0}, nil
}

func (runner *slice30Round2PythonRunner) CheckVersion(context.Context) (string, error) {
	return "Python 3.12.0", nil
}

// Round 2 review major: direct Python repair loop applies caps and stronger escalation after two failed repairs.
func TestSlice30Round2PythonStrongerEscalationAndCap(t *testing.T) {
	runCase := func(t *testing.T, answer string, failCount int) (*buildServiceFixture, error) {
		t.Helper()
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 30))
		configStore := storage.NewMemoryFileStore()
		configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(configStore), testutil.DiscardLogger(), testutil.FixedClock())
		if err := configService.SaveConfig(&sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Default: "base/model", Build: "base/model", Stronger: "strong/passed"}}); err != nil {
			t.Fatal(err)
		}
		if err := fixture.projectStore.WriteFile(".forge-bench/runs/r1/model_table.json", []byte(`{"schema_version":1,"run_directory":"r","rows":[{"task_id":"t","model":"strong/passed","passed":true,"pass_rate":1,"repetitions":3}]}`)); err != nil {
			t.Fatal(err)
		}
		fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
		fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(string(directBuildPythonAnswer(t,
			"draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Write the post.\n")), 0.2)}
		for index := 0; index < 4; index++ {
			fixture.coreAdapter.answersByNode["guard"] = append(fixture.coreAdapter.answersByNode["guard"], buildServiceAnswer(string(directBuildPythonAnswer(t,
				"guard", "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n", "")), 0.3))
		}
		runner := &slice30Round2PythonRunner{failCount: failCount}
		prompter := &slice30FixPrompter{answer: answer}
		deps := directBuildDependencies(fixture, nil, runner)
		deps.ConfigService = configService
		deps.RepairPrompter = prompter
		_, err := directBuildRun(fixture, deps)
		return fixture, err
	}
	fixture, err := runCase(t, sharedmodels.ConfirmAnswerYes, 3)
	if err != nil {
		t.Fatalf("expected Python stronger escalation to pass, got %v", err)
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
	noYes, noYesErr := runCase(t, sharedmodels.ConfirmAnswerNo, 4)
	if noYesErr == nil {
		t.Error("expected Python build without stronger yes to stop at repair cap")
	}
	for _, request := range noYes.coreAdapter.requests {
		if request.Model == "strong/passed" {
			t.Errorf("stronger model must not be called without yes: %+v", request.Model)
		}
	}
}

// Round 2 minor: stronger model is not asked when the build total repair cap is already reached.
func TestSlice30Round2NoStrongerAskWhenBuildRepairCapReached(t *testing.T) {
	spec := buildServiceXPostingSpec()
	guard := spec.Nodes[2]
	guard2 := guard
	guard2.ID = "guard2"
	guard3 := guard
	guard3.ID = "guard3"
	spec.Nodes = append(spec.Nodes, guard2, guard3)
	fixture := newBuildServiceFixture(t, spec)
	fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 60))
	configStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(configStore), testutil.DiscardLogger(), testutil.FixedClock())
	if err := configService.SaveConfig(&sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Default: "base/model", Build: "base/model", Stronger: "strong/passed"}}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.projectStore.WriteFile(".forge-bench/runs/r1/model_table.json", []byte(`{"schema_version":1,"run_directory":"r","rows":[{"task_id":"t","model":"strong/passed","passed":true,"pass_rate":1,"repetitions":3}]}`)); err != nil {
		t.Fatal(err)
	}
	failMessage := "TypeError: wrong value"
	for _, nodeID := range []string{"guard", "guard2"} {
		fixture.l1Runner.resultsByNode[nodeID] = []verifymodels.NodeResult{
			slice30GuardFailure(failMessage), slice30GuardFailure(failMessage),
			{ID: nodeID, Status: sharedmodels.CheckStatusPass},
		}
	}
	fixture.l1Runner.resultsByNode["guard3"] = []verifymodels.NodeResult{
		slice30GuardFailure(failMessage), slice30GuardFailure(failMessage), slice30GuardFailure(failMessage),
	}
	prompter := &slice30FixPrompter{answer: sharedmodels.ConfirmAnswerYes}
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
	_, err := service.Build(fixture.ctx)
	if err == nil {
		t.Fatal("expected build to stop at repair cap")
	}
	for _, question := range prompter.asked {
		if question == shared.StrongerModelDecisionID || question == "build.stronger_model" {
			t.Errorf("stronger question asked after build repair cap reached: %v", prompter.asked)
		}
	}
	var inconclusive *builderrors.ErrBuildInconclusive
	if errors.As(err, &inconclusive) {
		t.Errorf("build must stop before trying a repair over the cap, got %v", err)
	}
	for _, request := range fixture.coreAdapter.requests {
		if request.Model == "strong/passed" {
			t.Errorf("stronger model called over build repair cap: %+v", request.Model)
		}
	}
}

// Round 2 minor: catch inside a TypeScript string literal is not a hiding error.
func TestSlice30Round2HidingScannerIgnoresCatchInString(t *testing.T) {
	body := "export function body() {\n  const text = \"catch {}\";\n  const other = `catch { return 1; }`;\n  return text + other;\n}\n"
	if problems := build.FindHidingProblems("typescript", body, nil); len(problems) != 0 {
		t.Errorf("expected no hiding problem inside string literals, got %+v", problems)
	}
}
