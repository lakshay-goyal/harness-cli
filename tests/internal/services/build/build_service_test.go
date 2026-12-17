package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/logger"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// buildServiceTestProjectDirectory is the absolute project folder every build test uses.
const buildServiceTestProjectDirectory = "/home/user/my-x-scheduler"

// buildServiceTestSystemPrompt is the builder profile's system prompt in every build test.
const buildServiceTestSystemPrompt = "You are the builder."

// buildServiceTestRandomBytes are enough random bytes for three builder runs (3 bytes = 6 hex each).
var buildServiceTestRandomBytes = []byte{0x0a, 0x1b, 0x2c, 0x3d, 0x4e, 0x5f, 0x60, 0x71, 0x82}

// buildServiceTestTestFiles are the paths the fake test generation returns.
var buildServiceTestTestFiles = []string{
	"tests/nodes/approve.test.ts", "tests/nodes/guard.test.ts", "tests/nodes/next_post.test.ts",
	"tests/nodes/publish.test.ts", "tests/nodes/record.test.ts", "tests/nodes/support/harness.ts",
}

// buildServiceXPostingSpec is the §7 fixture: six nodes in the order next_post, draft, guard, approve, publish, record.
func buildServiceXPostingSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "x-scheduled-posts",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"PostRow":    {Type: "object", Required: []string{"row_id"}, Properties: map[string]designmodels.JSONSchemaSubset{"row_id": {Type: "string"}}},
			"DraftPost":  {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
			"PostResult": {Type: "object", Required: []string{"post_id"}, Properties: map[string]designmodels.JSONSchemaSubset{"post_id": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "next_post", Kind: designmodels.NodeKindAction, Uses: "mcp:google-sheets/read_rows", Effects: designmodels.NodeEffectRead, Out: designmodels.NodeOutput{Schema: "PostRow"}, Covers: []string{"SC1"}},
			{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "prompts/draft.md@3", Out: designmodels.NodeOutput{Schema: "DraftPost"}, Covers: []string{"SC3"}},
			{ID: "guard", Kind: designmodels.NodeKindCheck, Rules: []string{"no_duplicate_last_30d"}, Covers: []string{"SC2"}, Verify: designmodels.NodeVerify{Mutants: []string{"duplicate_post"}}},
			{ID: "approve", Kind: designmodels.NodeKindHuman},
			{ID: "publish", Kind: designmodels.NodeKindAction, Uses: "mcp:x/create_post", Effects: designmodels.NodeEffectExternalWrite, Out: designmodels.NodeOutput{Schema: "PostResult"}, Covers: []string{"SC1", "SC2"}},
			{ID: "record", Kind: designmodels.NodeKindStore},
		},
		Edges: [][2]string{{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"}, {"publish", "record"}},
	}
}

// buildServiceCallLog keeps every dependency call in order, as "<Method> <argument>".
type buildServiceCallLog struct {
	calls []string
}

// add records one call.
func (callLog *buildServiceCallLog) add(call string) {
	callLog.calls = append(callLog.calls, call)
}

// count returns how many calls start with prefix.
func (callLog *buildServiceCallLog) count(prefix string) int {
	total := 0
	for _, call := range callLog.calls {
		if strings.HasPrefix(call, prefix) {
			total++
		}
	}
	return total
}

// buildServiceFakePhaseService records phase calls and returns canned errors.
type buildServiceFakePhaseService struct {
	types.PhaseService
	callLog         *buildServiceCallLog
	startError      error
	recordGateError error
	completeError   error
	blockError      error
	gates           []sharedmodels.GateRecord
	blockedPhases   []sharedmodels.ProjectPhase
	blockReasons    []string
	addedBuildCosts []float64
}

// StartPhase records the phase and returns the canned error.
func (phase *buildServiceFakePhaseService) StartPhase(projectPhase sharedmodels.ProjectPhase) error {
	phase.callLog.add("StartPhase " + string(projectPhase))
	return phase.startError
}

// RecordGate records the gate and returns the canned error.
func (phase *buildServiceFakePhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	phase.callLog.add("RecordGate " + string(gate.Gate))
	phase.gates = append(phase.gates, gate)
	return phase.recordGateError
}

// CompletePhase records the phase and returns the canned error.
func (phase *buildServiceFakePhaseService) CompletePhase(projectPhase sharedmodels.ProjectPhase) error {
	phase.callLog.add("CompletePhase " + string(projectPhase))
	return phase.completeError
}

// BlockPhase records the phase and reason and returns the canned error.
func (phase *buildServiceFakePhaseService) BlockPhase(projectPhase sharedmodels.ProjectPhase, reason string) error {
	phase.callLog.add("BlockPhase " + string(projectPhase))
	phase.blockedPhases = append(phase.blockedPhases, projectPhase)
	phase.blockReasons = append(phase.blockReasons, reason)
	return phase.blockError
}

// AddBuildCost records the cost; the build service must never call it (D07).
func (phase *buildServiceFakePhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	phase.callLog.add("AddBuildCost")
	phase.addedBuildCosts = append(phase.addedBuildCosts, costUSD)
	return nil
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (phase *buildServiceFakePhaseService) AddUnknownCostTokens(tokens int) error {
	phase.callLog.add("AddUnknownCostTokens")
	return nil
}

// AddCodexUsage is the same for one Codex call.
func (phase *buildServiceFakePhaseService) AddCodexUsage(tokens int) error {
	phase.callLog.add("AddCodexUsage")
	return nil
}

// ContinuePhase changes nothing, like the real one.
func (*buildServiceFakePhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (phase *buildServiceFakePhaseService) CancelPhase(phaseToCancel sharedmodels.ProjectPhase, reason string) error {
	return phase.BlockPhase(phaseToCancel, reason)
}

// buildServiceFakeSpecService returns a fixed spec or error.
type buildServiceFakeSpecService struct {
	types.SpecService
	callLog   *buildServiceCallLog
	spec      *designmodels.WorkflowSpec
	getError  error
	specPaths []string
}

// GetSpec records the path and returns the fixed spec or error.
func (service *buildServiceFakeSpecService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	service.callLog.add("GetSpec")
	service.specPaths = append(service.specPaths, path)
	if service.getError != nil {
		return nil, service.getError
	}
	return service.spec, nil
}

// buildServiceFakeIntentService returns a fixed intent or error.
type buildServiceFakeIntentService struct {
	types.IntentService
	callLog  *buildServiceCallLog
	intent   *intakemodels.IntentContract
	getError error
}

// GetIntent returns the fixed intent or error.
func (service *buildServiceFakeIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	service.callLog.add("GetIntent")
	if service.getError != nil {
		return nil, service.getError
	}
	return service.intent, nil
}

// buildServiceFakeProfileService returns a fixed builder profile and system prompt, or canned errors.
type buildServiceFakeProfileService struct {
	types.ProfileService
	callLog        *buildServiceCallLog
	profile        sharedmodels.AgentProfile
	profileError   error
	promptError    error
	requestedNames []string
}

// GetProfile records the name and returns a copy of the fixed profile or the error.
func (service *buildServiceFakeProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	service.callLog.add("GetProfile " + name)
	service.requestedNames = append(service.requestedNames, name)
	if service.profileError != nil {
		return nil, service.profileError
	}
	profileCopy := service.profile
	return &profileCopy, nil
}

// GetSystemPrompt returns the fixed system prompt or the error.
func (service *buildServiceFakeProfileService) GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error) {
	service.callLog.add("GetSystemPrompt " + profile.Name)
	if service.promptError != nil {
		return "", service.promptError
	}
	return buildServiceTestSystemPrompt, nil
}

// buildServiceFakeCompileService writes S34-like stubs for body nodes when absent and returns a fixed result.
type buildServiceFakeCompileService struct {
	callLog           *buildServiceCallLog
	spec              *designmodels.WorkflowSpec
	memoryStore       *storage.MemoryFileStore
	specHash          string
	warnings          []string      // the warnings the fake compile result carries
	builtNotRun       bool          // the fake compile result says the product was built but not run
	notRunReason      string        // why the fake product was not run
	errorsByCall      map[int]error // 1-based call number → error
	calls             int
	targetNames       []string
	outDirectories    []string
	builtNotRunByCall map[int]bool // 1-based compile call number -> BuiltNotRun on that call
}

// Compile records the arguments, writes missing stubs and returns the result or the canned error for this call.
func (service *buildServiceFakeCompileService) Compile(ctx context.Context, targetName string, outDirectory string) (buildmodels.CompileResult, error) {
	service.calls++
	service.callLog.add("Compile")
	service.targetNames = append(service.targetNames, targetName)
	service.outDirectories = append(service.outDirectories, outDirectory)
	if err := service.errorsByCall[service.calls]; err != nil {
		return buildmodels.CompileResult{}, err
	}
	for _, node := range service.spec.Nodes {
		service.writeStubWhenAbsent(build.NodeBodyPath(node.ID), node, "// body of "+node.ID+"\nexport const body = \"stub\";\n")
		if node.Kind == designmodels.NodeKindLLM {
			service.writeStubWhenAbsent(build.NodePromptPath(node.ID), node, "prompt for "+node.ID+"\n")
		}
	}
	result := buildmodels.CompileResult{
		Target: buildmodels.CompileTargetTypeScript, OutDirectory: buildServiceTestProjectDirectory,
		TemplatedFiles: 48, LLMFiles: 3, LLMOwnedFiles: []string{}, KeptFiles: []string{},
		SpecHash: service.specHash, SpecID: service.spec.ID, NodeCount: len(service.spec.Nodes), Checked: true, Warnings: service.warnings,
		BuiltNotRun: service.builtNotRun, NotRunReason: service.notRunReason,
	}
	if service.builtNotRunByCall[service.calls] {
		result.BuiltNotRun = true
		result.NotRunReason = "its packages are not installed: exports/agent-sdk/node_modules is missing"
	}
	return result, nil
}

// writeStubWhenAbsent writes a stub for a body-kind node, like S34, only when the file is missing.
func (service *buildServiceFakeCompileService) writeStubWhenAbsent(path string, node designmodels.SpecNode, content string) {
	if !build.NodeKindHasBody(node.Kind) {
		return
	}
	if exists, _ := service.memoryStore.FileExists(path); exists {
		return
	}
	_ = service.memoryStore.WriteFile(path, []byte(content))
}

// TargetNames returns the one target.
func (service *buildServiceFakeCompileService) TargetNames() []string {
	return []string{buildmodels.CompileTargetTypeScript}
}

// CheckTargetCanCompile is not used by the build service (the export service calls it).
func (service *buildServiceFakeCompileService) CheckTargetCanCompile(string, *designmodels.WorkflowSpec, *intakemodels.IntentContract) error {
	return nil
}

// buildServiceFakeTestGenerationService returns fixed test paths or an error.
type buildServiceFakeTestGenerationService struct {
	callLog        *buildServiceCallLog
	paths          []string
	generateError  error
	receivedStores []types.FileStore
}

// GenerateNodeTests records the store and returns the fixed paths or the error.
func (service *buildServiceFakeTestGenerationService) GenerateNodeTests(spec *designmodels.WorkflowSpec, out types.FileStore) ([]string, error) {
	service.callLog.add("GenerateNodeTests")
	service.receivedStores = append(service.receivedStores, out)
	if service.generateError != nil {
		return nil, service.generateError
	}
	return service.paths, nil
}

// buildServiceFakeL1Runner answers one node at a time. Each node has a queue of results (the last repeats); a node
// without results passes. layersByNode replaces the whole layer, errorsByNode fails the call.
type buildServiceFakeL1Runner struct {
	callLog       *buildServiceCallLog
	resultsByNode map[string][]verifymodels.NodeResult
	layersByNode  map[string]verifymodels.LayerResult
	errorsByNode  map[string]error
	cancelOnNode  string // cancel the build context when this node is tested
	cancelAndFail bool   // after cancelling, return the context error instead of a pass
	cancel        context.CancelFunc
	requestedIDs  [][]string
}

// RunNodeTests records the ids and returns the scripted layer for the one node asked for.
func (runner *buildServiceFakeL1Runner) RunNodeTests(ctx context.Context, nodeIDs []string) (verifymodels.LayerResult, error) {
	runner.requestedIDs = append(runner.requestedIDs, nodeIDs)
	runner.callLog.add("RunNodeTests " + strings.Join(nodeIDs, ","))
	nodeID := strings.Join(nodeIDs, ",")
	if nodeID == runner.cancelOnNode && runner.cancel != nil {
		runner.cancel()
		if runner.cancelAndFail {
			return verifymodels.LayerResult{}, ctx.Err()
		}
	}
	if err := runner.errorsByNode[nodeID]; err != nil {
		return verifymodels.LayerResult{}, err
	}
	if layer, found := runner.layersByNode[nodeID]; found {
		return layer, nil
	}
	nodeResult := verifymodels.NodeResult{ID: nodeID, Status: sharedmodels.CheckStatusPass}
	queue := runner.resultsByNode[nodeID]
	if len(queue) > 0 {
		nodeResult = queue[0]
	}
	if len(queue) > 1 {
		runner.resultsByNode[nodeID] = queue[1:]
	}
	return verifymodels.LayerResult{Status: nodeResult.Status, Nodes: []verifymodels.NodeResult{nodeResult}}, nil
}

// buildServiceCoreAnswer is one scripted builder run.
type buildServiceCoreAnswer struct {
	structuredOutput json.RawMessage
	stopReason       string
	err              error
	costUSD          float64
	costSource       string
	cancelFirst      bool // cancel the build context before answering
}

// buildServiceFakeCoreAdapter records every request and answers per node from a queue; a node with an empty queue
// gets a valid answer. A run that starts after the context is done returns the context error.
type buildServiceFakeCoreAdapter struct {
	t              *testing.T
	callLog        *buildServiceCallLog
	answersByNode  map[string][]buildServiceCoreAnswer
	defaultCosts   map[string]float64
	costSource     string // the cost source of every default answer; "" is a usage without a source
	kindsByNode    map[string]string
	cancel         context.CancelFunc
	requests       []types.AgentRunRequest
	requestNodeIDs []string
	sinks          []types.EventSink
}

// Run records the request and returns the next scripted answer for the node the request is for.
func (core *buildServiceFakeCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	nodeID := buildServiceNodeIDOfRequest(request)
	core.callLog.add("Run " + nodeID)
	core.requests = append(core.requests, request)
	core.requestNodeIDs = append(core.requestNodeIDs, nodeID)
	core.sinks = append(core.sinks, sink)
	if ctx.Err() != nil {
		return types.AgentRunResult{}, ctx.Err()
	}
	answer := core.nextAnswer(nodeID, request)
	if answer.cancelFirst && core.cancel != nil {
		core.cancel()
	}
	result := types.AgentRunResult{
		SessionID:            "session-" + nodeID,
		StructuredOutputJSON: answer.structuredOutput,
		Usage:                types.Usage{Model: "claude-opus-5-5", CostUSD: answer.costUSD, CostSource: answer.costSource},
		StopReason:           answer.stopReason,
		NumTurns:             3,
	}
	return result, answer.err
}

// nextAnswer pops the node's next scripted answer, or returns a valid one in the language the request asks for.
func (core *buildServiceFakeCoreAdapter) nextAnswer(nodeID string, request types.AgentRunRequest) buildServiceCoreAnswer {
	queue := core.answersByNode[nodeID]
	if len(queue) > 0 {
		core.answersByNode[nodeID] = queue[1:]
		return queue[0]
	}
	answer := buildServiceValidAnswer(core.t, nodeID, core.kindsByNode[nodeID])
	if string(request.OutputSchemaJSON) == string(assets.PythonBodySchemaJSON) {
		answer = buildServiceValidPythonAnswer(core.t, nodeID, core.kindsByNode[nodeID])
	}
	return buildServiceCoreAnswer{
		structuredOutput: answer,
		stopReason:       coreadapters.StopReasonCompleted,
		costUSD:          core.defaultCosts[nodeID],
		costSource:       core.costSource,
	}
}

// buildServiceValidPythonAnswer is a valid python_body answer for a node of the given kind.
func buildServiceValidPythonAnswer(t *testing.T, nodeID string, kind string) json.RawMessage {
	t.Helper()
	body := "def body(inputs, context):\n    return inputs\n"
	if kind == designmodels.NodeKindLLM {
		body = "def build_prompt(prompt_text, inputs):\n    return prompt_text\n"
	}
	promptText := ""
	if kind == designmodels.NodeKindLLM {
		promptText = buildServiceValidPrompt
	}
	encoded, err := json.Marshal(map[string]string{"node_id": nodeID, "body_py": body, "prompt_md": promptText, "notes": ""})
	if err != nil {
		t.Fatalf("could not encode the python answer: %v", err)
	}
	return encoded
}

// Fork is not used by the build.
func (core *buildServiceFakeCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	core.t.Errorf("the build must not fork session %s", sessionID)
	return "", errors.New("fork is not used by the build")
}

// buildServiceNodeIDOfRequest finds the node a builder request is for from its body path in the write allowlist.
func buildServiceNodeIDOfRequest(request types.AgentRunRequest) string {
	for _, path := range request.WriteAllowlist {
		if strings.HasPrefix(path, "src/nodes/") && strings.HasSuffix(path, "/body.ts") {
			return strings.TrimSuffix(strings.TrimPrefix(path, "src/nodes/"), "/body.ts")
		}
		if strings.HasPrefix(path, "exports/") && strings.Contains(path, "/nodes/") && strings.HasSuffix(path, "_body.py") {
			afterNodes := strings.SplitN(path, "/nodes/", 2)[1]
			return strings.TrimSuffix(afterNodes, "_body.py")
		}
		if strings.HasPrefix(path, "exports/") && strings.Contains(path, "/src/nodes/") && strings.HasSuffix(path, "/body.ts") {
			afterNodes := strings.SplitN(path, "/src/nodes/", 2)[1]
			return strings.TrimSuffix(afterNodes, "/body.ts")
		}
	}
	return "?"
}

// buildServiceValidBody is the body text the fake builder writes for a node.
func buildServiceValidBody(nodeID string) string {
	return "export async function run(input) { return input; } // " + nodeID + "\n"
}

// buildServiceValidPrompt is the prompt text the fake builder writes for an llm node.
const buildServiceValidPrompt = "Write one post in the brand voice.\n"

// buildServiceValidAnswer is a valid node_body answer for a node of the given kind.
func buildServiceValidAnswer(t *testing.T, nodeID string, kind string) json.RawMessage {
	t.Helper()

	promptText := ""
	if kind == designmodels.NodeKindLLM {
		promptText = buildServiceValidPrompt
	}
	return nodeBodyAnswer(t, nodeID, buildServiceValidBody(nodeID), promptText, "")
}

// buildServiceAnswer is a completed run with the given structured output and cost.
func buildServiceAnswer(output string, costUSD float64) buildServiceCoreAnswer {
	return buildServiceCoreAnswer{structuredOutput: json.RawMessage(output), stopReason: coreadapters.StopReasonCompleted, costUSD: costUSD}
}

// buildServiceFixture holds every fake one build service test needs.
type buildServiceFixture struct {
	callLog               *buildServiceCallLog
	phaseService          *buildServiceFakePhaseService
	specService           *buildServiceFakeSpecService
	intentService         *buildServiceFakeIntentService
	profileService        *buildServiceFakeProfileService
	compileService        *buildServiceFakeCompileService
	testGenerationService *buildServiceFakeTestGenerationService
	l1Runner              *buildServiceFakeL1Runner
	coreAdapter           *buildServiceFakeCoreAdapter
	exportService         *buildServiceFakeExportService
	nodeRunner            *buildServiceFakeSampleRunner
	pythonRunner          types.NodeRunner
	environmentService    types.ProductEnvironmentService // nil by default: nothing is prepared
	secretEnvFileService  types.SecretEnvFileService      // nil by default: the build writes no secret files
	eventSink             *testutil.RecordingEventSink
	memoryStore           *storage.MemoryFileStore
	recordingStore        *nodeBodyRecordingFileStore
	projectStore          types.FileStore // what the service writes through; the recording store by default
	deployStore           types.FileStore // holds deploy/deployment.json; empty by default
	settings              types.BuildSettings
	clock                 func() time.Time
	logOutput             *bytes.Buffer
	ctx                   context.Context
	cancel                context.CancelFunc
}

// newBuildServiceFixture returns fakes for a passing build of the given spec with the default builder profile.
func newBuildServiceFixture(t *testing.T, spec *designmodels.WorkflowSpec) *buildServiceFixture {
	t.Helper()

	callLog := &buildServiceCallLog{}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	memoryStore := storage.NewMemoryFileStore()
	recordingStore := &nodeBodyRecordingFileStore{MemoryFileStore: memoryStore}
	kindsByNode := map[string]string{}
	for _, node := range spec.Nodes {
		kindsByNode[node.ID] = node.Kind
	}
	builderProfile := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild,
		[]string{"Read", "Glob", "Grep", "Write", "Edit"},
		[]string{"src/nodes/*/body.ts", "prompts/**", "exports/*/src/nodes/*/body.ts", "exports/*/nodes/*_body.py", "exports/*/prompts/*.md"}, []string{".forge/judge/**"})
	builderProfile.MaxTurns = 60
	builderProfile.TokenBudget = 300000
	return &buildServiceFixture{
		callLog:               callLog,
		phaseService:          &buildServiceFakePhaseService{callLog: callLog},
		specService:           &buildServiceFakeSpecService{callLog: callLog, spec: spec},
		intentService:         &buildServiceFakeIntentService{callLog: callLog, intent: testutil.NewXPostingIntent()},
		profileService:        &buildServiceFakeProfileService{callLog: callLog, profile: builderProfile},
		compileService:        &buildServiceFakeCompileService{callLog: callLog, spec: spec, memoryStore: memoryStore, specHash: nodeBodyTestSpecHash, errorsByCall: map[int]error{}},
		testGenerationService: &buildServiceFakeTestGenerationService{callLog: callLog, paths: buildServiceTestTestFiles},
		l1Runner: &buildServiceFakeL1Runner{
			callLog: callLog, resultsByNode: map[string][]verifymodels.NodeResult{}, layersByNode: map[string]verifymodels.LayerResult{},
			errorsByNode: map[string]error{}, cancel: cancel,
		},
		coreAdapter: &buildServiceFakeCoreAdapter{
			t: t, callLog: callLog, answersByNode: map[string][]buildServiceCoreAnswer{},
			defaultCosts: map[string]float64{"draft": 0.42, "guard": 0.31}, kindsByNode: kindsByNode, cancel: cancel,
		},
		exportService:  &buildServiceFakeExportService{callLog: callLog, export: buildmodels.FrameworkExport{Framework: "typescript"}},
		nodeRunner:     &buildServiceFakeSampleRunner{callLog: callLog},
		eventSink:      &testutil.RecordingEventSink{},
		memoryStore:    memoryStore,
		recordingStore: recordingStore,
		projectStore:   recordingStore,
		deployStore:    storage.NewMemoryFileStore(),
		settings:       types.BuildSettings{ProjectDirectory: buildServiceTestProjectDirectory, RandomSource: bytes.NewReader(buildServiceTestRandomBytes)},
		clock:          testutil.FixedClock(),
		logOutput:      &bytes.Buffer{},
		ctx:            ctx,
		cancel:         cancel,
	}
}

// run builds the real service on the fixture's fakes and runs one build.
func (fixture *buildServiceFixture) run() (buildmodels.BuildResult, error) {
	dependencies := types.BuildDependencies{
		PhaseService:              fixture.phaseService,
		SpecService:               fixture.specService,
		IntentService:             fixture.intentService,
		ProfileService:            fixture.profileService,
		CompileService:            fixture.compileService,
		TestGenerationService:     fixture.testGenerationService,
		L1RunnerService:           fixture.l1Runner,
		CoreAdapter:               fixture.coreAdapter,
		EventSink:                 fixture.eventSink,
		EventRunID:                func() string { return "run-build-progress" },
		ProjectFileStore:          fixture.projectStore,
		DeploymentRepository:      deployrepositories.NewDeploymentRepository(fixture.deployStore),
		ExportService:             fixture.exportService,
		SecretEnvFileService:      fixture.secretEnvFileService,
		ProductEnvironmentService: fixture.environmentService,
		NodeRunner:                fixture.nodeRunner,
		PythonRunner:              fixture.pythonRunner,
	}
	service := build.NewBuildService(dependencies, fixture.settings, logger.NewWithWriter(fixture.logOutput, "debug"), fixture.clock)
	return service.Build(fixture.ctx)
}

// markBody writes a builder-marked body for a node, as an earlier build would have.
func (fixture *buildServiceFixture) markBody(t *testing.T, nodeID string, specHash string) {
	t.Helper()

	if specHash == nodeBodyTestSpecHash {
		for _, node := range fixture.specService.spec.Nodes {
			if node.ID == nodeID {
				specHash = build.NodeSpecHash(fixture.specService.spec, node)
			}
		}
	}
	content := build.BuilderMarkerLine(nodeID, specHash) + "\n" + "export const earlier = \"" + nodeID + "\";\n"
	if err := fixture.memoryStore.WriteFile(build.NodeBodyPath(nodeID), []byte(content)); err != nil {
		t.Fatalf("could not write the marked body: %v", err)
	}
}

// failL1 makes a node's L1 tests fail with one assertion.
func (fixture *buildServiceFixture) failL1(nodeID string, assertion string, message string) {
	fixture.l1Runner.resultsByNode[nodeID] = []verifymodels.NodeResult{{
		ID: nodeID, Status: sharedmodels.CheckStatusFail,
		Failures: []sharedmodels.CheckFailure{{Assertion: assertion, Message: message, NodeID: nodeID}},
	}}
}

// buildServiceActions returns every node's action in result order.
func buildServiceActions(result buildmodels.BuildResult) []string {
	actions := []string{}
	for _, record := range result.Nodes {
		actions = append(actions, record.Action)
	}
	return actions
}

// buildServiceNodeRecord returns one node's record, failing the test when it is missing.
func buildServiceNodeRecord(t *testing.T, result buildmodels.BuildResult, nodeID string) buildmodels.NodeBuildRecord {
	t.Helper()

	for _, record := range result.Nodes {
		if record.NodeID == nodeID {
			return record
		}
	}
	t.Fatalf("no record for node %s in %+v", nodeID, result.Nodes)
	return buildmodels.NodeBuildRecord{}
}

// buildServiceRequireNothingWrittenFor fails the test when the build wrote one of the node's paths.
func buildServiceRequireNothingWrittenFor(t *testing.T, fixture *buildServiceFixture, nodeID string) {
	t.Helper()

	for _, path := range fixture.recordingStore.writtenPaths {
		if path == build.NodeBodyPath(nodeID) || path == build.NodePromptPath(nodeID) {
			t.Errorf("expected nothing written for %s, got %v", nodeID, fixture.recordingStore.writtenPaths)
		}
	}
}

// buildServiceRequireExitCode fails the test when err does not carry the exit code.
func buildServiceRequireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// buildServiceAlmostEqual compares two dollar amounts.
func buildServiceAlmostEqual(first float64, second float64) bool {
	return math.Abs(first-second) < 1e-9
}

// buildServiceShortReader returns one byte and then EOF.
type buildServiceShortReader struct {
	done bool
}

// Read gives one byte once, then io.EOF.
func (reader *buildServiceShortReader) Read(buffer []byte) (int, error) {
	if reader.done || len(buffer) == 0 {
		return 0, io.EOF
	}
	reader.done = true
	buffer[0] = 0x0a
	return 1, nil
}

// buildServiceFailingReader always fails.
type buildServiceFailingReader struct{}

// Read always returns ErrDiskFull.
func (buildServiceFailingReader) Read([]byte) (int, error) { return 0, testutil.ErrDiskFull }

// T09 (R05, R06, R07, R09, R13, R18, R21, R22, R23, R24, E27): the x-posting build runs the builder for draft and
// guard only, with §4.4 requests, tests the five other nodes in spec order, compiles twice, approves the gate, sums the
// cost without calling AddBuildCost, and writes only the three LLM-owned paths.
func TestBuildXPostingWritesOnlyBodiesAndPassesTheGate(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected a passing build, got %v", err)
	}
	if !reflect.DeepEqual(fixture.coreAdapter.requestNodeIDs, []string{"draft", "guard"}) {
		t.Errorf("expected builder runs for draft and guard, got %v", fixture.coreAdapter.requestNodeIDs)
	}
	expectedAllowlists := [][]string{{"prompts/draft.md", "src/nodes/draft/body.ts"}, {"src/nodes/guard/body.ts"}}
	expectedRunIDs := []string{"run-20261128T090000-0a1b2c", "run-20261128T090000-3d4e5f"}
	for index, request := range fixture.coreAdapter.requests {
		if request.RunID != expectedRunIDs[index] || request.ProfileName != sharedmodels.ProfileBuilder || request.SystemPrompt != buildServiceTestSystemPrompt {
			t.Errorf("request %d: unexpected run id, profile or system prompt: %+v", index, request)
		}
		if request.Model != "claude-opus-5-5" || request.MaxTurns != 5 || request.TokenBudget != 300000 {
			t.Errorf("request %d: expected the profile's model, 5 max turns (3 rounds + 2) and budget, got %q %d %d", index, request.Model, request.MaxTurns, request.TokenBudget)
		}
		if len(request.AllowedTools) != 0 {
			t.Errorf("request %d: expected a new builder step to have no tools, got %v", index, request.AllowedTools)
		}
		if request.ToolBudget == nil {
			t.Errorf("request %d: expected a tool budget on the builder request", index)
		}
		if !reflect.DeepEqual(request.WriteAllowlist, expectedAllowlists[index]) {
			t.Errorf("request %d: expected write allowlist %v, got %v", index, expectedAllowlists[index], request.WriteAllowlist)
		}
		if !bytes.Equal(request.OutputSchemaJSON, assets.NodeBodySchemaJSON) || request.ResumeSessionID != "" || request.WorkingDirectory != buildServiceTestProjectDirectory {
			t.Errorf("request %d: expected the node_body schema, a fresh session and the project folder, got %+v", index, request)
		}
		if !strings.Contains(request.Prompt, `<forge-data name="node">`) {
			t.Errorf("request %d: expected the §4.5 prompt, got %q", index, request.Prompt)
		}
		if fixture.coreAdapter.sinks[index] != types.EventSink(fixture.eventSink) {
			t.Errorf("request %d: expected the event sink to be passed to the core", index)
		}
	}
	expectedL1 := [][]string{{"next_post"}, {"guard"}, {"approve"}, {"publish"}, {"record"}}
	if !reflect.DeepEqual(fixture.l1Runner.requestedIDs, expectedL1) {
		t.Errorf("expected L1 one node at a time in spec order without draft, got %v", fixture.l1Runner.requestedIDs)
	}
	if fixture.compileService.calls != 2 || !reflect.DeepEqual(fixture.compileService.targetNames, []string{"", ""}) || !reflect.DeepEqual(fixture.compileService.outDirectories, []string{"", ""}) {
		t.Errorf("expected two compiles with default target and folder, got %d: %v %v", fixture.compileService.calls, fixture.compileService.targetNames, fixture.compileService.outDirectories)
	}
	if len(fixture.testGenerationService.receivedStores) != 1 || fixture.testGenerationService.receivedStores[0] != fixture.projectStore {
		t.Errorf("expected one test generation into the project store, got %d", len(fixture.testGenerationService.receivedStores))
	}
	if !reflect.DeepEqual(fixture.specService.specPaths, []string{""}) || !reflect.DeepEqual(fixture.profileService.requestedNames, []string{"builder"}) {
		t.Errorf("expected GetSpec(\"\") and GetProfile(builder), got %v and %v", fixture.specService.specPaths, fixture.profileService.requestedNames)
	}
	expectedGate := sharedmodels.GateRecord{
		Gate: sharedmodels.GateBuildCompiled, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderVerifier,
		DecidedAt: testutil.FixedTime, Note: "6 nodes, 2 built, 0 reused, L1 pass on 5 tested nodes",
	}
	if len(fixture.phaseService.gates) != 1 || !reflect.DeepEqual(fixture.phaseService.gates[0], expectedGate) {
		t.Errorf("expected gate %+v, got %+v", expectedGate, fixture.phaseService.gates)
	}
	calls := fixture.callLog.calls
	if len(calls) < 3 || calls[0] != "StartPhase build" || calls[len(calls)-2] != "RecordGate build_compiled" || calls[len(calls)-1] != "CompletePhase build" {
		t.Errorf("expected StartPhase first and RecordGate then CompletePhase last, got %v", calls)
	}
	if len(fixture.phaseService.addedBuildCosts) != 0 {
		t.Errorf("the build must not call AddBuildCost (D07), got %v", fixture.phaseService.addedBuildCosts)
	}
	expectedWrites := []string{"prompts/draft.md", "src/nodes/draft/body.ts", "src/nodes/guard/body.ts"}
	if !reflect.DeepEqual(fixture.recordingStore.writtenPaths, expectedWrites) {
		t.Errorf("expected only %v written, got %v", expectedWrites, fixture.recordingStore.writtenPaths)
	}
	draftBody := nodeBodyReadFile(t, fixture.memoryStore, "src/nodes/draft/body.ts")
	draftNodeHash := build.NodeSpecHash(fixture.specService.spec, fixture.specService.spec.Nodes[1])
	if draftBody != build.BuilderMarkerLine("draft", draftNodeHash)+"\n"+buildServiceValidBody("draft") {
		t.Errorf("expected the marked draft body, got %q", draftBody)
	}
	if !reflect.DeepEqual(buildServiceActions(result), []string{"templated", "built", "built", "templated", "templated", "templated"}) {
		t.Errorf("unexpected actions %v", buildServiceActions(result))
	}
	draftRecord := buildServiceNodeRecord(t, result, "draft")
	if draftRecord.L1Status != "" || draftRecord.BuilderRuns != 1 || !buildServiceAlmostEqual(draftRecord.CostUSD, 0.42) {
		t.Errorf("expected draft with no L1, one run and $0.42, got %+v", draftRecord)
	}
	if !reflect.DeepEqual(draftRecord.Files, []string{"prompts/draft.md", "src/nodes/draft/body.ts"}) {
		t.Errorf("expected draft's two files, got %v", draftRecord.Files)
	}
	if buildServiceNodeRecord(t, result, "guard").L1Status != sharedmodels.CheckStatusPass || buildServiceNodeRecord(t, result, "record").L1Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected L1 pass on tested nodes, got %+v", result.Nodes)
	}
	if result.Workflow != "x-scheduled-posts" || result.SpecHash != nodeBodyTestSpecHash || result.Status != buildmodels.BuildStatusBuilt || !result.GateApproved {
		t.Errorf("unexpected result header %+v", result)
	}
	if result.BuilderRuns != 2 || !buildServiceAlmostEqual(result.CostUSD, 0.73) || result.TemplatedFiles != 48 || result.LLMFiles != 3 {
		t.Errorf("unexpected totals %+v", result)
	}
	if !reflect.DeepEqual(result.TestFiles, buildServiceTestTestFiles) || result.FailedNodeID != "" {
		t.Errorf("unexpected test files or failed node %+v", result)
	}
	if !strings.Contains(fixture.logOutput.String(), "level=INFO") || !strings.Contains(fixture.logOutput.String(), buildmodels.BuildStatusBuilt) {
		t.Errorf("expected one info line with the status, got %q", fixture.logOutput.String())
	}
}

// T10 (R01, E01; finder E01): a relative or empty project folder, or no random source, is ErrBuildMisconfigured
// (exit 2) before StartPhase.
func TestBuildRejectsMisconfiguredSettings(t *testing.T) {
	testCases := []struct {
		name     string
		settings types.BuildSettings
	}{
		{name: "relative project folder", settings: types.BuildSettings{ProjectDirectory: "my-x-scheduler", RandomSource: bytes.NewReader(buildServiceTestRandomBytes)}},
		{name: "empty project folder", settings: types.BuildSettings{ProjectDirectory: "", RandomSource: bytes.NewReader(buildServiceTestRandomBytes)}},
		{name: "no random source", settings: types.BuildSettings{ProjectDirectory: buildServiceTestProjectDirectory}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.settings = testCase.settings

			_, err := fixture.run()

			var misconfiguredError *builderrors.ErrBuildMisconfigured
			if !errors.As(err, &misconfiguredError) || misconfiguredError.Setting == "" {
				t.Fatalf("expected ErrBuildMisconfigured naming the setting, got %v", err)
			}
			buildServiceRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
			if len(fixture.callLog.calls) != 0 {
				t.Errorf("expected no dependency call, got %v", fixture.callLog.calls)
			}
		})
	}
}

// Branch review B02: a canary or live deployment is never rebuilt in place (exit 4, no dependency call); an unreadable
// deployment.json fails closed; an undeployed workflow builds as usual.
func TestBuildRefusesToRebuildADeployedWorkflow(t *testing.T) {
	testCases := []struct {
		name         string
		status       string
		failingStore bool
		expectedCode string
	}{
		{name: "canary", status: deploymodels.DeploymentStatusCanary, expectedCode: "deployed_workflow_immutable"},
		{name: "live", status: deploymodels.DeploymentStatusLive, expectedCode: "deployed_workflow_immutable"},
		{name: "unreadable deployment", failingStore: true, expectedCode: "deployment_load_failed"},
		{name: "undeployed", status: deploymodels.DeploymentStatusUndeployed, expectedCode: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			if testCase.failingStore {
				fixture.deployStore = testutil.FailingFileStore{}
			} else {
				deployment := &deploymodels.Deployment{SchemaVersion: 1, EntryID: "forge-0123456789ab", Status: testCase.status}
				if err := deployrepositories.NewDeploymentRepository(fixture.deployStore).SaveDeployment(deployment); err != nil {
					t.Fatal(err)
				}
			}

			_, err := fixture.run()

			if testCase.expectedCode == "" {
				if err != nil {
					t.Fatalf("expected the undeployed workflow to build, got %v", err)
				}
				return
			}
			var errorCoder types.ErrorCoder
			if !errors.As(err, &errorCoder) || errorCoder.ErrorCode() != testCase.expectedCode {
				t.Fatalf("expected %s, got %v", testCase.expectedCode, err)
			}
			if len(fixture.callLog.calls) != 0 {
				t.Errorf("expected no dependency call, got %v", fixture.callLog.calls)
			}
		})
	}
}

// T11 (R02, R03, E02; finder E04, E07): StartPhase and load errors pass through unchanged; nothing is compiled and
// the zero result is returned.
func TestBuildPassesPhaseAndLoadErrorsThrough(t *testing.T) {
	testCases := []struct {
		name          string
		expectedError error
		arrange       func(fixture *buildServiceFixture, expectedError error)
	}{
		{
			name: "design phase not passed", expectedError: sharederrors.NewErrPhaseOutOfOrder("build", "design", "running"),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.phaseService.startError = expectedError
			},
		},
		{
			name: "spec missing", expectedError: designerrors.NewErrSpecNotFound(".forge/spec.yaml"),
			arrange: func(fixture *buildServiceFixture, expectedError error) { fixture.specService.getError = expectedError },
		},
		{
			name: "intent missing", expectedError: intakeerrors.NewErrIntentNotFound(".forge/intent.yaml"),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.intentService.getError = expectedError
			},
		},
		{
			name: "builder profile missing", expectedError: sharederrors.NewErrProfileNotFound("builder"),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.profileService.profileError = expectedError
			},
		},
		{
			name: "system prompt unreadable", expectedError: sharederrors.NewErrLoadingSystemPrompt("builder", "builder.md", testutil.ErrDiskFull),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.profileService.promptError = expectedError
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			testCase.arrange(fixture, testCase.expectedError)

			result, err := fixture.run()

			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected the error unchanged (%v), got %v", testCase.expectedError, err)
			}
			if fixture.compileService.calls != 0 || len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected nothing compiled and no builder run, got %v", fixture.callLog.calls)
			}
			if result.Status != "" || len(result.Nodes) != 0 {
				t.Errorf("expected the zero result, got %+v", result)
			}
		})
	}
}

// T12 (R05, R06, R21, E05; finder E13, E14): compile and test generation errors pass through unchanged and no gate
// is recorded; the first compile error stops before tests and builder runs.
func TestBuildStopsOnCompileOrTestGenerationErrors(t *testing.T) {
	testCases := []struct {
		name                  string
		expectedError         error
		arrange               func(fixture *buildServiceFixture, expectedError error)
		expectedGenerateCalls int
		expectedBuilderRuns   int
	}{
		{
			name: "first compile check fails", expectedError: builderrors.NewErrCompileCheckFailed(1, "SyntaxError"),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.compileService.errorsByCall[1] = expectedError
			},
		},
		{
			name: "node not installed", expectedError: builderrors.NewErrNodeNotInstalled("node", testutil.ErrDiskFull),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.compileService.errorsByCall[1] = expectedError
			},
		},
		{
			name: "test generation fails", expectedError: sharederrors.NewErrInvalidInput("spec", "bad"),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.testGenerationService.generateError = expectedError
			},
			expectedGenerateCalls: 1,
		},
		{
			name: "final compile check fails", expectedError: builderrors.NewErrCompileCheckFailed(1, "draft body does not load"),
			arrange: func(fixture *buildServiceFixture, expectedError error) {
				fixture.compileService.errorsByCall[2] = expectedError
			},
			expectedGenerateCalls: 1, expectedBuilderRuns: 2,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			testCase.arrange(fixture, testCase.expectedError)

			result, err := fixture.run()

			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected the error unchanged (%v), got %v", testCase.expectedError, err)
			}
			if len(fixture.testGenerationService.receivedStores) != testCase.expectedGenerateCalls || len(fixture.coreAdapter.requests) != testCase.expectedBuilderRuns {
				t.Errorf("expected %d generations and %d builder runs, got %v", testCase.expectedGenerateCalls, testCase.expectedBuilderRuns, fixture.callLog.calls)
			}
			if fixture.callLog.count("RecordGate") != 0 || fixture.callLog.count("CompletePhase") != 0 || result.GateApproved {
				t.Errorf("expected no gate and no completion, got %v", fixture.callLog.calls)
			}
		})
	}
}

// 012 slice 8 review 2, R02: the warnings of the compile result go into the build result.
func TestBuildResultCarriesTheWarningsOfTheCompile(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.compileService.warnings = []string{"nodes[1].on_fail: on_fail will be ignored"}

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected a passing build, got %v", err)
	}
	if !reflect.DeepEqual(result.Warnings, []string{"nodes[1].on_fail: on_fail will be ignored"}) {
		t.Errorf("expected the warning in the build result, got %v", result.Warnings)
	}
}

// T13 (R09, E04; finder E11): the builder gets only the profile's Read, Glob and Grep tools, in profile order,
// and an empty list when the profile has none of them.
func TestBuildGivesTheBuilderNoWriteTools(t *testing.T) {
	testCases := []struct {
		name          string
		profileTools  []string
		expectedTools []string
	}{
		{name: "new step has no tools with read and write", profileTools: []string{"Read", "Write", "Edit", "Glob", "Grep", "WebFetch"}, expectedTools: []string{}},
		{name: "new step has no tools with grep and read", profileTools: []string{"Grep", "Read"}, expectedTools: []string{}},
		{name: "new step has no tools with no read tool", profileTools: []string{"Write", "Edit"}, expectedTools: []string{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.profileService.profile.AllowedTools = testCase.profileTools

			_, err := fixture.run()

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, request := range fixture.coreAdapter.requests {
				if len(request.AllowedTools) != len(testCase.expectedTools) || (len(request.AllowedTools) > 0 && !reflect.DeepEqual(request.AllowedTools, testCase.expectedTools)) {
					t.Errorf("expected tools %v, got %v", testCase.expectedTools, request.AllowedTools)
				}
			}
		})
	}
}

// T14 (R12, E07, E08, E09, E10, E22): an invalid answer gets one retry whose prompt quotes the problem; a valid
// second answer is written; two invalid answers are ErrBuilderOutputInvalid (exit 9), logged, with nothing written.
func TestBuildRetriesOnceOnAnInvalidAnswer(t *testing.T) {
	validBody := buildServiceValidBody("draft")
	testCases := []struct {
		name            string
		nodeID          string
		firstOutput     string
		expectedProblem string
	}{
		{name: "other node id", nodeID: "draft", firstOutput: `{"node_id":"guard","body_ts":"x","prompt_md":"p","notes":""}`, expectedProblem: `node_id must be "draft", got "guard"`},
		{name: "extra field", nodeID: "draft", firstOutput: `{"node_id":"draft","body_ts":"x","prompt_md":"p","notes":"","path":"src/workflow.ts"}`, expectedProblem: "the answer is not the node_body JSON object: "},
		{name: "prompt for a check node", nodeID: "guard", firstOutput: `{"node_id":"guard","body_ts":"x","prompt_md":"p","notes":""}`, expectedProblem: "prompt_md must be empty for a check node"},
		{name: "empty output", nodeID: "draft", firstOutput: ``, expectedProblem: "the answer is not the node_body JSON object: "},
		{name: "null output", nodeID: "draft", firstOutput: `null`, expectedProblem: "the answer is not the node_body JSON object: "},
		{name: "nul byte in the body", nodeID: "draft", firstOutput: `{"node_id":"draft","body_ts":"x\u0000y","prompt_md":"p","notes":""}`, expectedProblem: "body_ts is not valid text"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.coreAdapter.answersByNode[testCase.nodeID] = []buildServiceCoreAnswer{buildServiceAnswer(testCase.firstOutput, 0.1)}

			_, err := fixture.run()

			if err != nil {
				t.Fatalf("expected the retry to succeed, got %v", err)
			}
			nodeRequests := []types.AgentRunRequest{}
			for index, request := range fixture.coreAdapter.requests {
				if fixture.coreAdapter.requestNodeIDs[index] == testCase.nodeID {
					nodeRequests = append(nodeRequests, request)
				}
			}
			if len(nodeRequests) != 2 {
				t.Fatalf("expected two runs for %s, got %d", testCase.nodeID, len(nodeRequests))
			}
			problemText, present := buildPromptBlock(nodeRequests[1].Prompt, "answer_problem")
			if !present || !strings.HasPrefix(problemText, testCase.expectedProblem) {
				t.Errorf("expected the retry prompt to quote %q, got %q (present %v)", testCase.expectedProblem, problemText, present)
			}
			if _, firstHasProblem := buildPromptBlock(nodeRequests[0].Prompt, "answer_problem"); firstHasProblem {
				t.Error("the first prompt must not have an answer_problem block")
			}
			body := nodeBodyReadFile(t, fixture.memoryStore, build.NodeBodyPath(testCase.nodeID))
			if !strings.HasSuffix(body, buildServiceValidBody(testCase.nodeID)) {
				t.Errorf("expected the second answer written, got %q", body)
			}
		})
	}

	t.Run("two invalid answers", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		wrongIDOutput := `{"node_id":"guard","body_ts":"` + strings.TrimSuffix(validBody, "\n") + `","prompt_md":"p","notes":""}`
		fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(wrongIDOutput, 0.1), buildServiceAnswer(wrongIDOutput, 0.1)}

		_, err := fixture.run()

		var invalidError *builderrors.ErrBuilderOutputInvalid
		if !errors.As(err, &invalidError) {
			t.Fatalf("expected ErrBuilderOutputInvalid, got %v", err)
		}
		if invalidError.NodeID != "draft" || invalidError.Reason != `node_id must be "draft", got "guard"` {
			t.Errorf("expected the node and the rule, got %+v", invalidError)
		}
		buildServiceRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
		if len(fixture.coreAdapter.requests) != 2 {
			t.Errorf("expected exactly two runs, got %d", len(fixture.coreAdapter.requests))
		}
		buildServiceRequireNothingWrittenFor(t, fixture, "draft")
		if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
			t.Errorf("expected an error log line, got %q", fixture.logOutput.String())
		}
	})
}

// T15 (R16, R17, E11, E13; finder E29, E30): stop reasons and adapter errors map to their typed errors; nothing is
// written for the node and the earlier node is kept in the result.
func TestBuildMapsBuilderStopsAndErrors(t *testing.T) {
	upstreamError := sharederrors.NewErrCoreUpstream("overloaded")
	plainError := errors.New("pipe closed")
	testCases := []struct {
		name             string
		answer           buildServiceCoreAnswer
		expectedExitCode int
		check            func(t *testing.T, err error)
	}{
		{
			name: "max turns", answer: buildServiceCoreAnswer{stopReason: coreadapters.StopReasonMaxTurns}, expectedExitCode: sharederrors.ExitCodeBlocked,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuilderTurnLimit
				if !errors.As(err, &typedError) || typedError.NodeID != "draft" {
					t.Errorf("expected ErrBuilderTurnLimit for draft, got %v", err)
				}
			},
		},
		{
			name: "budget", answer: buildServiceCoreAnswer{stopReason: coreadapters.StopReasonBudget}, expectedExitCode: sharederrors.ExitCodeCancelled,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuilderBudgetExhausted
				if !errors.As(err, &typedError) || typedError.NodeID != "draft" {
					t.Errorf("expected ErrBuilderBudgetExhausted for draft, got %v", err)
				}
			},
		},
		{
			name: "aborted", answer: buildServiceCoreAnswer{stopReason: coreadapters.StopReasonAborted}, expectedExitCode: sharederrors.ExitCodeCancelled,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuildCancelled
				if !errors.As(err, &typedError) {
					t.Errorf("expected ErrBuildCancelled, got %v", err)
				}
			},
		},
		{
			name: "error stop", answer: buildServiceCoreAnswer{stopReason: coreadapters.StopReasonError}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuilderFailed
				if !errors.As(err, &typedError) || typedError.NodeID != "draft" {
					t.Errorf("expected ErrBuilderFailed for draft, got %v", err)
				}
			},
		},
		{
			name: "unknown stop reason", answer: buildServiceCoreAnswer{stopReason: "paused", structuredOutput: buildServiceValidAnswer(t, "draft", designmodels.NodeKindLLM)}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuilderFailed
				if !errors.As(err, &typedError) || typedError.NodeID != "draft" {
					t.Errorf("expected ErrBuilderFailed for an unknown stop reason, got %v", err)
				}
			},
		},
		{
			name: "empty stop reason", answer: buildServiceCoreAnswer{stopReason: "", structuredOutput: buildServiceValidAnswer(t, "draft", designmodels.NodeKindLLM)}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuilderFailed
				if !errors.As(err, &typedError) {
					t.Errorf("expected ErrBuilderFailed for an empty stop reason, got %v", err)
				}
			},
		},
		{
			name: "typed core error", answer: buildServiceCoreAnswer{err: upstreamError}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			check: func(t *testing.T, err error) {
				t.Helper()

				if !errors.Is(err, upstreamError) {
					t.Errorf("expected ErrCoreUpstream unchanged, got %v", err)
				}
			},
		},
		{
			name: "plain core error", answer: buildServiceCoreAnswer{err: plainError}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuilderFailed
				if !errors.As(err, &typedError) || typedError.NodeID != "draft" || !errors.Is(err, plainError) {
					t.Errorf("expected ErrBuilderFailed wrapping the cause, got %v", err)
				}
			},
		},
		{
			name: "context done with an error", answer: buildServiceCoreAnswer{err: context.Canceled, cancelFirst: true}, expectedExitCode: sharederrors.ExitCodeCancelled,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuildCancelled
				if !errors.As(err, &typedError) {
					t.Errorf("expected ErrBuildCancelled, got %v", err)
				}
			},
		},
		{
			name: "context done with a completed stop", answer: buildServiceCoreAnswer{err: errors.New("stream ended"), stopReason: coreadapters.StopReasonCompleted, cancelFirst: true}, expectedExitCode: sharederrors.ExitCodeCancelled,
			check: func(t *testing.T, err error) {
				t.Helper()

				var typedError *builderrors.ErrBuildCancelled
				if !errors.As(err, &typedError) {
					t.Errorf("expected the error checked before the stop reason (ErrBuildCancelled), got %v", err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{testCase.answer}

			result, err := fixture.run()

			testCase.check(t, err)
			buildServiceRequireExitCode(t, err, testCase.expectedExitCode)
			buildServiceRequireNothingWrittenFor(t, fixture, "draft")
			if len(result.Nodes) == 0 || result.Nodes[0].NodeID != "next_post" || result.Nodes[0].L1Status != sharedmodels.CheckStatusPass {
				t.Errorf("expected next_post kept in the result, got %+v", result.Nodes)
			}
			if fixture.callLog.count("RecordGate") != 0 || len(fixture.coreAdapter.requests) != 1 {
				t.Errorf("expected one builder run and no gate, got %v", fixture.callLog.calls)
			}
		})
	}
}

// T16 (R19, E14): the first failing node stops the build: phase blocked with the first assertion, exit 6, later
// nodes not_started and not tested, result returned. (Uses guard: draft is llm and has no L1, R07.)
func TestBuildStopsAtTheFirstFailingNodeAndBlocksThePhase(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.failL1("guard", "mutant duplicate_post is rejected", "guard returned ok")

	result, err := fixture.run()

	var nodeFailedError *builderrors.ErrBuildNodeFailed
	if !errors.As(err, &nodeFailedError) {
		t.Fatalf("expected ErrBuildNodeFailed, got %v", err)
	}
	if nodeFailedError.NodeID != "guard" || nodeFailedError.Assertion != "mutant duplicate_post is rejected" || nodeFailedError.Message != "guard returned ok" {
		t.Errorf("unexpected error fields %+v", nodeFailedError)
	}
	buildServiceRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
	if !reflect.DeepEqual(fixture.phaseService.blockReasons, []string{"node guard failed L1: mutant duplicate_post is rejected"}) || !reflect.DeepEqual(fixture.phaseService.blockedPhases, []sharedmodels.ProjectPhase{sharedmodels.PhaseBuild}) {
		t.Errorf("unexpected block %v %v", fixture.phaseService.blockedPhases, fixture.phaseService.blockReasons)
	}
	if !reflect.DeepEqual(buildServiceActions(result), []string{"templated", "built", "built", "not_started", "not_started", "not_started"}) {
		t.Errorf("unexpected actions %v", buildServiceActions(result))
	}
	if !reflect.DeepEqual(fixture.l1Runner.requestedIDs, [][]string{{"next_post"}, {"guard"}}) {
		t.Errorf("expected no L1 after guard, got %v", fixture.l1Runner.requestedIDs)
	}
	guardRecord := buildServiceNodeRecord(t, result, "guard")
	if guardRecord.L1Status != sharedmodels.CheckStatusFail || len(guardRecord.Failures) != 1 {
		t.Errorf("expected guard's failure in the result, got %+v", guardRecord)
	}
	if result.FailedNodeID != "guard" || result.GateApproved || fixture.compileService.calls != 1 {
		t.Errorf("expected failed node guard, no gate and no final compile, got %+v (compiles %d)", result, fixture.compileService.calls)
	}
}

// T17 (R18, R20, E15, E16; finder E39, E40): unknown and skipped block the phase (exit 7); error_infra and a result
// without exactly that node are exit 9 without a block; a BlockPhase error is returned with the result.
func TestBuildMapsUnknownAndInfraL1Results(t *testing.T) {
	const inconclusiveNote = "no test report for guard"
	guardWithNote := func(status sharedmodels.CheckStatus) verifymodels.LayerResult {
		return verifymodels.LayerResult{Status: status, Notes: []string{inconclusiveNote}, Nodes: []verifymodels.NodeResult{{
			ID: "guard", Status: status, Failures: []sharedmodels.CheckFailure{{Assertion: "report", Message: inconclusiveNote, NodeID: "guard"}},
		}}}
	}
	testCases := []struct {
		name             string
		layer            verifymodels.LayerResult
		expectedExitCode int
		expectedBlocked  bool
		inconclusive     bool
	}{
		{name: "unknown", layer: guardWithNote(sharedmodels.CheckStatusUnknown), expectedExitCode: sharederrors.ExitCodeBlocked, expectedBlocked: true, inconclusive: true},
		{name: "skipped", layer: guardWithNote(sharedmodels.CheckStatusSkipped), expectedExitCode: sharederrors.ExitCodeBlocked, expectedBlocked: true, inconclusive: true},
		{name: "error infra", layer: verifymodels.LayerResult{Status: sharedmodels.CheckStatusErrorInfra, Nodes: []verifymodels.NodeResult{{ID: "guard", Status: sharedmodels.CheckStatusErrorInfra}}}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "no entry for the node", layer: verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "another node only", layer: verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{{ID: "approve", Status: sharedmodels.CheckStatusPass}}}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{
			name: "two nodes", expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			layer: verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{{ID: "guard", Status: sharedmodels.CheckStatusPass}, {ID: "approve", Status: sharedmodels.CheckStatusPass}}},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.l1Runner.layersByNode["guard"] = testCase.layer

			result, err := fixture.run()

			buildServiceRequireExitCode(t, err, testCase.expectedExitCode)
			if testCase.inconclusive {
				var inconclusiveError *builderrors.ErrBuildInconclusive
				if !errors.As(err, &inconclusiveError) || inconclusiveError.NodeID != "guard" {
					t.Errorf("expected ErrBuildInconclusive for guard, got %v", err)
				}
			}
			if !testCase.inconclusive {
				var infraError *builderrors.ErrBuildInfrastructure
				if !errors.As(err, &infraError) || infraError.NodeID != "guard" {
					t.Errorf("expected ErrBuildInfrastructure for guard, got %v", err)
				}
				if buildServiceNodeRecord(t, result, "guard").L1Status != sharedmodels.CheckStatusErrorInfra {
					t.Errorf("expected guard error_infra, got %+v", buildServiceNodeRecord(t, result, "guard"))
				}
			}
			if (len(fixture.phaseService.blockReasons) == 1) != testCase.expectedBlocked {
				t.Errorf("expected blocked %v, got reasons %v", testCase.expectedBlocked, fixture.phaseService.blockReasons)
			}
			if testCase.expectedBlocked && !reflect.DeepEqual(fixture.phaseService.blockReasons, []string{inconclusiveNote}) {
				t.Errorf("expected the phase blocked with the first note exactly, got %q", fixture.phaseService.blockReasons)
			}
			if len(result.Nodes) != 6 || fixture.callLog.count("RecordGate") != 0 {
				t.Errorf("expected the result with all six nodes and no gate, got %+v", result.Nodes)
			}
		})
	}

	t.Run("block phase fails", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.l1Runner.layersByNode["guard"] = guardWithNote(sharedmodels.CheckStatusUnknown)
		blockError := sharederrors.NewErrInvalidInput("reason", "too long")
		fixture.phaseService.blockError = blockError

		result, err := fixture.run()

		if !errors.Is(err, blockError) {
			t.Fatalf("expected the BlockPhase error, got %v", err)
		}
		if len(result.Nodes) != 6 {
			t.Errorf("expected the result returned with the error, got %+v", result)
		}
	})
}

// R18 (review F01): an error from RunNodeTests passes through unchanged, both after a fresh builder run and when a
// marked body is tested on resume; the result names the node, the phase is not blocked and no extra builder run starts.
func TestBuildPassesL1RunnerErrorsThrough(t *testing.T) {
	testCases := []struct {
		name                   string
		markBodies             bool
		expectedBuilderNodeIDs []string
	}{
		{name: "fresh build", expectedBuilderNodeIDs: []string{"draft", "guard"}},
		{name: "marked body on resume", markBodies: true, expectedBuilderNodeIDs: nil},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			if testCase.markBodies {
				fixture.markBody(t, "draft", nodeBodyTestSpecHash)
				fixture.markBody(t, "guard", nodeBodyTestSpecHash)
			}
			runnerError := sharederrors.NewErrInvalidInput("node_ids", `unknown node "guard"`)
			fixture.l1Runner.errorsByNode["guard"] = runnerError

			result, err := fixture.run()

			if !errors.Is(err, runnerError) {
				t.Fatalf("expected the runner error unchanged, got %v", err)
			}
			buildServiceRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
			if result.FailedNodeID != "guard" || len(result.Nodes) != 6 {
				t.Errorf("expected the result returned with guard failed, got %+v", result)
			}
			if !reflect.DeepEqual(fixture.coreAdapter.requestNodeIDs, testCase.expectedBuilderNodeIDs) {
				t.Errorf("expected builder runs %v, got %v", testCase.expectedBuilderNodeIDs, fixture.coreAdapter.requestNodeIDs)
			}
			if fixture.callLog.count("BlockPhase") != 0 || fixture.callLog.count("RecordGate") != 0 {
				t.Errorf("expected no block and no gate, got %v", fixture.callLog.calls)
			}
		})
	}
}

// T18(R08, E17, E18, E19, E29; finder E06, E38): a re-run reuses marked bodies that still pass, rebuilds a marked
// body that fails with the failures quoted, builds again when the spec hash changed, and stops on a resume error_infra.
func TestBuildResumesNodesWhoseMarkedBodyStillPasses(t *testing.T) {
	t.Run("every marked body still passes", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.markBody(t, "draft", nodeBodyTestSpecHash)
		fixture.markBody(t, "guard", nodeBodyTestSpecHash)

		result, err := fixture.run()

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fixture.coreAdapter.requests) != 0 || result.BuilderRuns != 0 {
			t.Errorf("expected no builder run, got %v", fixture.coreAdapter.requestNodeIDs)
		}
		if !reflect.DeepEqual(buildServiceActions(result), []string{"templated", "reused", "reused", "templated", "templated", "templated"}) {
			t.Errorf("unexpected actions %v", buildServiceActions(result))
		}
		if !reflect.DeepEqual(fixture.l1Runner.requestedIDs, [][]string{{"next_post"}, {"guard"}, {"approve"}, {"publish"}, {"record"}}) {
			t.Errorf("expected draft reused without L1 and guard tested once, got %v", fixture.l1Runner.requestedIDs)
		}
		if len(fixture.phaseService.gates) != 1 || fixture.phaseService.gates[0].Note != "6 nodes, 0 built, 2 reused, L1 pass on 5 tested nodes" {
			t.Errorf("expected the gate recorded again, got %+v", fixture.phaseService.gates)
		}
		if len(fixture.recordingStore.writtenPaths) != 0 {
			t.Errorf("expected nothing written, got %v", fixture.recordingStore.writtenPaths)
		}
	})

	t.Run("marked body fails and is rebuilt", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.markBody(t, "draft", nodeBodyTestSpecHash)
		fixture.markBody(t, "guard", nodeBodyTestSpecHash)
		fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
			{ID: "guard", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "mutant duplicate_post is rejected", Message: "guard returned ok"}}},
			{ID: "guard", Status: sharedmodels.CheckStatusPass},
		}

		result, err := fixture.run()

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(fixture.coreAdapter.requestNodeIDs, []string{"guard"}) {
			t.Fatalf("expected one builder run for guard, got %v", fixture.coreAdapter.requestNodeIDs)
		}
		failuresText, present := buildPromptBlock(fixture.coreAdapter.requests[0].Prompt, "earlier_failures")
		if !present || !strings.Contains(failuresText, "mutant duplicate_post is rejected: guard returned ok") {
			t.Errorf("expected the earlier failure quoted, got %q", failuresText)
		}
		if buildServiceNodeRecord(t, result, "guard").Action != buildmodels.NodeBuildRebuilt || buildServiceNodeRecord(t, result, "guard").L1Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected guard rebuilt and passing, got %+v", buildServiceNodeRecord(t, result, "guard"))
		}
		if !reflect.DeepEqual(fixture.l1Runner.requestedIDs, [][]string{{"next_post"}, {"guard"}, {"guard"}, {"approve"}, {"publish"}, {"record"}}) {
			t.Errorf("expected guard tested before and after the rebuild, got %v", fixture.l1Runner.requestedIDs)
		}
		if len(fixture.phaseService.blockReasons) != 0 || !result.GateApproved {
			t.Errorf("expected no block and the gate approved, got %v %+v", fixture.phaseService.blockReasons, result)
		}
	})

	t.Run("spec changed", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.markBody(t, "draft", nodeBodyTestOtherSpecHash)
		fixture.markBody(t, "guard", nodeBodyTestOtherSpecHash)

		result, err := fixture.run()

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(buildServiceActions(result), []string{"templated", "built", "built", "templated", "templated", "templated"}) {
			t.Errorf("expected every body node built again, got %v", buildServiceActions(result))
		}
		if len(fixture.coreAdapter.requests) == 0 {
			t.Fatal("expected a builder run for draft")
		}
		bodyText, _ := buildPromptBlock(fixture.coreAdapter.requests[0].Prompt, "current_body")
		if !strings.Contains(bodyText, `export const earlier = "draft";`) {
			t.Errorf("expected the old body as current_body, got %q", bodyText)
		}
	})

	t.Run("resume test is error_infra", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.markBody(t, "draft", nodeBodyTestSpecHash)
		fixture.markBody(t, "guard", nodeBodyTestSpecHash)
		fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{{ID: "guard", Status: sharedmodels.CheckStatusErrorInfra}}

		_, err := fixture.run()

		var infraError *builderrors.ErrBuildInfrastructure
		if !errors.As(err, &infraError) || infraError.NodeID != "guard" {
			t.Fatalf("expected ErrBuildInfrastructure for guard, got %v", err)
		}
		if len(fixture.coreAdapter.requests) != 0 || len(fixture.phaseService.blockReasons) != 0 {
			t.Errorf("expected no builder run and no block, got %v %v", fixture.coreAdapter.requestNodeIDs, fixture.phaseService.blockReasons)
		}
	})
}

// T19 (R17, R18, E12; finder E31): Ctrl-C during the builder run or during L1 is ErrBuildCancelled (exit 10), and
// the result holds the nodes so far.
func TestBuildCancelledDuringTestsReturnsCancelled(t *testing.T) {
	testCases := []struct {
		name             string
		arrange          func(fixture *buildServiceFixture)
		expectedLastNode string
	}{
		{
			name: "during the builder run",
			arrange: func(fixture *buildServiceFixture) {
				fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{{err: context.Canceled, cancelFirst: true}}
			},
			expectedLastNode: "next_post",
		},
		{
			name: "during L1",
			arrange: func(fixture *buildServiceFixture) {
				fixture.l1Runner.cancelOnNode = "guard"
				fixture.l1Runner.cancelAndFail = true
			},
			expectedLastNode: "draft",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			testCase.arrange(fixture)

			result, err := fixture.run()

			var cancelledError *builderrors.ErrBuildCancelled
			if !errors.As(err, &cancelledError) {
				t.Fatalf("expected ErrBuildCancelled, got %v", err)
			}
			buildServiceRequireExitCode(t, err, sharederrors.ExitCodeCancelled)
			if buildServiceNodeRecord(t, result, testCase.expectedLastNode).Action == buildmodels.NodeBuildNotStarted {
				t.Errorf("expected %s kept in the result, got %+v", testCase.expectedLastNode, result.Nodes)
			}
			if result.Status != buildmodels.BuildStatusCancelled || fixture.callLog.count("RecordGate") != 0 {
				t.Errorf("expected status cancelled and no gate, got %+v", result)
			}
		})
	}
}

// Branch review B04: Ctrl-C during the compile's node check (the compile returns the raw context error) is
// ErrBuildCancelled (exit 10); the same context error without Ctrl-C comes back unchanged.
func TestBuildCancelledDuringCompileReturnsCancelled(t *testing.T) {
	t.Run("cancelled", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.compileService.errorsByCall = map[int]error{1: context.Canceled}
		fixture.cancel()

		_, err := fixture.run()

		var cancelledError *builderrors.ErrBuildCancelled
		if !errors.As(err, &cancelledError) {
			t.Fatalf("expected ErrBuildCancelled, got %v", err)
		}
		buildServiceRequireExitCode(t, err, sharederrors.ExitCodeCancelled)
	})

	t.Run("not cancelled", func(t *testing.T) {
		fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
		fixture.compileService.errorsByCall = map[int]error{1: context.DeadlineExceeded}

		_, err := fixture.run()

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected the context error unchanged, got %v", err)
		}
	})
}

// T20 (R22, E23; finder E42): RecordGate and CompletePhase errors pass through unchanged and the gate is not
// reported approved.
func TestBuildPassesGateErrorsThrough(t *testing.T) {
	testCases := []struct {
		name                  string
		arrange               func(fixture *buildServiceFixture, expectedError error)
		expectedCompleteCalls int
	}{
		{name: "record gate fails", arrange: func(fixture *buildServiceFixture, expectedError error) {
			fixture.phaseService.recordGateError = expectedError
		}},
		{name: "complete phase fails", arrange: func(fixture *buildServiceFixture, expectedError error) {
			fixture.phaseService.completeError = expectedError
		}, expectedCompleteCalls: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			expectedError := sharederrors.NewErrPhaseOutOfOrder("build", "design", "running")
			testCase.arrange(fixture, expectedError)

			result, err := fixture.run()

			if !errors.Is(err, expectedError) {
				t.Fatalf("expected the error unchanged, got %v", err)
			}
			if result.GateApproved || len(result.Nodes) != 6 {
				t.Errorf("expected the result with GateApproved false, got %+v", result)
			}
			if fixture.callLog.count("CompletePhase") != testCase.expectedCompleteCalls {
				t.Errorf("expected %d CompletePhase calls, got %v", testCase.expectedCompleteCalls, fixture.callLog.calls)
			}
		})
	}
}

// T21 (R09, E24; finder E32): a failing or short random source is ErrPreparingBuild (exit 1) before the first
// builder run, with the cause kept for the failing reader.
func TestBuildReturnsPreparingErrorWhenRandomSourceFails(t *testing.T) {
	testCases := []struct {
		name         string
		randomSource io.Reader
		keepsCause   bool
	}{
		{name: "reader fails", randomSource: buildServiceFailingReader{}, keepsCause: true},
		{name: "reader is short", randomSource: &buildServiceShortReader{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.settings.RandomSource = testCase.randomSource

			_, err := fixture.run()

			var preparingError *builderrors.ErrPreparingBuild
			if !errors.As(err, &preparingError) {
				t.Fatalf("expected ErrPreparingBuild, got %v", err)
			}
			buildServiceRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
			if testCase.keepsCause && !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the cause kept, got %v", err)
			}
			if len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected no builder run, got %d", len(fixture.coreAdapter.requests))
			}
			buildServiceRequireNothingWrittenFor(t, fixture, "draft")
		})
	}
}

// T30 (R19, E28, D15): a check node whose mutant fixture is still S39's stub fails L1 naming the file (exit 6, phase
// blocked); the build writes no fixture; after the user fills it, a re-run reuses the body.
func TestBuildStopsAtACheckNodeWithAnUnfilledFixtureStub(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	stubFile := "tests/fixtures/guard/mutants/duplicate_post.json"
	fixture.failL1("guard", "fixture "+stubFile+" is a stub", `"inputs" is null; fill it in`)

	_, firstError := fixture.run()

	var nodeFailedError *builderrors.ErrBuildNodeFailed
	if !errors.As(firstError, &nodeFailedError) || !strings.Contains(nodeFailedError.Assertion, stubFile) {
		t.Fatalf("expected ErrBuildNodeFailed naming %s, got %v", stubFile, firstError)
	}
	buildServiceRequireExitCode(t, firstError, sharederrors.ExitCodeCheckFailed)
	if len(fixture.phaseService.blockReasons) != 1 || !strings.Contains(fixture.phaseService.blockReasons[0], stubFile) {
		t.Errorf("expected the phase blocked naming the stub, got %v", fixture.phaseService.blockReasons)
	}
	for _, path := range fixture.recordingStore.writtenPaths {
		if strings.HasPrefix(path, "tests/") {
			t.Errorf("the build must not write fixtures, wrote %s", path)
		}
	}
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{{ID: "guard", Status: sharedmodels.CheckStatusPass}}
	fixture.settings.RandomSource = bytes.NewReader(buildServiceTestRandomBytes)
	runsBefore := len(fixture.coreAdapter.requests)

	result, secondError := fixture.run()

	if secondError != nil {
		t.Fatalf("expected the re-run to pass, got %v", secondError)
	}
	if buildServiceNodeRecord(t, result, "guard").Action != buildmodels.NodeBuildReused || len(fixture.coreAdapter.requests) != runsBefore {
		t.Errorf("expected guard reused without a builder run, got %+v", buildServiceNodeRecord(t, result, "guard"))
	}
}

// T31 (E25; finder E02, E03): the absolute project folder reaches the builder exactly as given (spaces, unicode, a
// path that is not cleaned).
func TestBuildPassesTheProjectDirectoryUnchanged(t *testing.T) {
	for _, projectDirectory := range []string{"/Users/me/My Projects/x posts", "/home/ünï/プロジェクト", "/a/../b"} {
		t.Run(projectDirectory, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.settings.ProjectDirectory = projectDirectory

			_, err := fixture.run()

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, request := range fixture.coreAdapter.requests {
				if request.WorkingDirectory != projectDirectory {
					t.Errorf("expected working directory %q, got %q", projectDirectory, request.WorkingDirectory)
				}
			}
		})
	}
}

// T32 (R04, E03, Q07; finder E08, E09): a narrowed or empty allowlist is ErrBuildWriteNotAllowed (exit 2) before
// compile and before any builder run; a spec without body nodes builds with any allowlist.
func TestBuildRefusesANarrowedAllowlistBeforeAnyRun(t *testing.T) {
	testCases := []struct {
		name         string
		allowlist    []string
		expectedPath string
	}{
		{name: "prompts not allowed", allowlist: []string{"src/nodes/*/body.ts"}, expectedPath: "prompts/draft.md"},
		{name: "empty list", allowlist: []string{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.profileService.profile.WriteAllowlist = testCase.allowlist

			_, err := fixture.run()

			var notAllowedError *builderrors.ErrBuildWriteNotAllowed
			if !errors.As(err, &notAllowedError) {
				t.Fatalf("expected ErrBuildWriteNotAllowed, got %v", err)
			}
			if testCase.expectedPath != "" && notAllowedError.Path != testCase.expectedPath {
				t.Errorf("expected path %q, got %q", testCase.expectedPath, notAllowedError.Path)
			}
			buildServiceRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
			if fixture.compileService.calls != 0 || len(fixture.coreAdapter.requests) != 0 || len(fixture.recordingStore.writtenPaths) != 0 {
				t.Errorf("expected no compile, no builder run and no write, got %v", fixture.callLog.calls)
			}
		})
	}

	t.Run("no body nodes", func(t *testing.T) {
		spec := buildServiceXPostingSpec()
		spec.Nodes = []designmodels.SpecNode{spec.Nodes[0], spec.Nodes[3], spec.Nodes[5]}
		fixture := newBuildServiceFixture(t, spec)
		fixture.profileService.profile.WriteAllowlist = []string{}

		result, err := fixture.run()

		if err != nil || !result.GateApproved {
			t.Errorf("expected a passing build, got %v and %+v", err, result)
		}
	})
}

// T33 (E06): a spec without body nodes runs no builder, tests every node, compiles twice and approves the gate at $0.
func TestBuildWithoutBodyNodesOnlyTestsAndPassesTheGate(t *testing.T) {
	spec := buildServiceXPostingSpec()
	spec.Nodes = []designmodels.SpecNode{spec.Nodes[0], spec.Nodes[3], spec.Nodes[5]}
	fixture := newBuildServiceFixture(t, spec)

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fixture.coreAdapter.requests) != 0 || result.BuilderRuns != 0 || result.CostUSD != 0 {
		t.Errorf("expected no builder run and no cost, got %+v", result)
	}
	if !reflect.DeepEqual(fixture.l1Runner.requestedIDs, [][]string{{"next_post"}, {"approve"}, {"record"}}) || fixture.compileService.calls != 2 {
		t.Errorf("expected L1 per node and two compiles, got %v", fixture.callLog.calls)
	}
	if len(fixture.phaseService.gates) != 1 || fixture.phaseService.gates[0].Note != "3 nodes, 0 built, 0 reused, L1 pass on 3 tested nodes" || !result.GateApproved {
		t.Errorf("expected the gate approved, got %+v", fixture.phaseService.gates)
	}
}

// T34 (R07; finder E16, E17): a node of an unknown kind is templated, gets no builder run and no L1 call, keeps an
// empty L1 status and does not stop the build.
func TestBuildTreatsAnUnknownKindAsTemplatedWithoutL1(t *testing.T) {
	spec := buildServiceXPostingSpec()
	spec.Nodes = []designmodels.SpecNode{spec.Nodes[0], {ID: "reply", Kind: "webhook_reply"}}
	fixture := newBuildServiceFixture(t, spec)

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	replyRecord := buildServiceNodeRecord(t, result, "reply")
	if replyRecord.Action != buildmodels.NodeBuildTemplated || replyRecord.L1Status != "" || replyRecord.BuilderRuns != 0 {
		t.Errorf("expected reply templated without L1, got %+v", replyRecord)
	}
	if !reflect.DeepEqual(fixture.l1Runner.requestedIDs, [][]string{{"next_post"}}) || len(fixture.coreAdapter.requests) != 0 {
		t.Errorf("expected L1 only for next_post and no builder run, got %v", fixture.callLog.calls)
	}
	if len(fixture.phaseService.gates) != 1 || fixture.phaseService.gates[0].Note != "2 nodes, 0 built, 0 reused, L1 pass on 1 tested nodes" {
		t.Errorf("unexpected gate %+v", fixture.phaseService.gates)
	}
}

// T35 (R12, R16, R17; finder E27): when the first answer is invalid, the retry run's stop reason and error map the
// same way as a first run, and nothing is written.
func TestBuildMapsTheRetryRunStopsLikeTheFirstRun(t *testing.T) {
	upstreamError := sharederrors.NewErrCoreUpstream("overloaded")
	invalidAnswer := buildServiceAnswer(`null`, 0.1)
	testCases := []struct {
		name             string
		retryAnswer      buildServiceCoreAnswer
		expectedExitCode int
	}{
		{name: "retry hits the turn limit", retryAnswer: buildServiceCoreAnswer{stopReason: coreadapters.StopReasonMaxTurns}, expectedExitCode: sharederrors.ExitCodeBlocked},
		{name: "retry budget runs out", retryAnswer: buildServiceCoreAnswer{stopReason: coreadapters.StopReasonBudget}, expectedExitCode: sharederrors.ExitCodeCancelled},
		{name: "retry gets a typed core error", retryAnswer: buildServiceCoreAnswer{err: upstreamError}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{invalidAnswer, testCase.retryAnswer}

			_, err := fixture.run()

			buildServiceRequireExitCode(t, err, testCase.expectedExitCode)
			var invalidError *builderrors.ErrBuilderOutputInvalid
			if errors.As(err, &invalidError) {
				t.Errorf("expected the retry's stop mapped, not ErrBuilderOutputInvalid: %v", err)
			}
			if len(fixture.coreAdapter.requests) != 2 {
				t.Errorf("expected two runs, got %d", len(fixture.coreAdapter.requests))
			}
			buildServiceRequireNothingWrittenFor(t, fixture, "draft")
		})
	}
}

// T36 (R23; finder E28): both runs of a retried node count in its runs and cost, and the total sums every run.
func TestBuildCountsBothRunsOfARetryInRunsAndCost(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	validDraft := string(buildServiceValidAnswer(t, "draft", designmodels.NodeKindLLM))
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(`null`, 0.10), buildServiceAnswer(validDraft, 0.32)}

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	draftRecord := buildServiceNodeRecord(t, result, "draft")
	if draftRecord.BuilderRuns != 2 || !buildServiceAlmostEqual(draftRecord.CostUSD, 0.42) {
		t.Errorf("expected draft with 2 runs and $0.42, got %+v", draftRecord)
	}
	if result.BuilderRuns != 3 || !buildServiceAlmostEqual(result.CostUSD, 0.73) {
		t.Errorf("expected 3 runs and $0.73 in total, got %d and %v", result.BuilderRuns, result.CostUSD)
	}
	if len(fixture.phaseService.addedBuildCosts) != 0 {
		t.Errorf("the build must not call AddBuildCost, got %v", fixture.phaseService.addedBuildCosts)
	}
}

// T37 (R17; finder E31): a cancel between nodes, with no call in flight, stops before the next node's work is
// written and returns ErrBuildCancelled with the nodes so far.
func TestBuildCancelledBetweenNodesStopsBeforeTheNextNode(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.cancelOnNode = "next_post"

	result, err := fixture.run()

	var cancelledError *builderrors.ErrBuildCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrBuildCancelled, got %v", err)
	}
	buildServiceRequireExitCode(t, err, sharederrors.ExitCodeCancelled)
	buildServiceRequireNothingWrittenFor(t, fixture, "draft")
	if len(result.Nodes) == 0 || result.Nodes[0].NodeID != "next_post" || fixture.callLog.count("RecordGate") != 0 {
		t.Errorf("expected next_post in the result and no gate, got %+v", result.Nodes)
	}
}

// T38 (§4.4, 06-contracts §8; finder E33): the run id uses the clock in UTC, whatever zone the clock is in.
func TestBuildRunIDUsesUTCTime(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	londonWinterPlusOne := time.FixedZone("UTC+1", 3600)
	fixture.clock = func() time.Time { return time.Date(2026, 11, 28, 10, 0, 0, 0, londonWinterPlusOne) }

	_, err := fixture.run()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fixture.coreAdapter.requests) == 0 {
		t.Fatal("expected a builder run")
	}
	if fixture.coreAdapter.requests[0].RunID != "run-20261128T090000-0a1b2c" {
		t.Errorf("expected run-20261128T090000-0a1b2c, got %s", fixture.coreAdapter.requests[0].RunID)
	}
}

// T39 (R15, E20): a failing body write is ErrSavingNodeBody (exit 1), logged at error level, with the result
// returned; the body has no marker, so a re-run builds the node again.
func TestBuildReturnsSavingErrorWhenABodyWriteFails(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.projectStore = &nodeBodyPathFailingFileStore{MemoryFileStore: fixture.memoryStore, failingPath: "src/nodes/draft/body.ts"}

	result, err := fixture.run()

	var savingError *builderrors.ErrSavingNodeBody
	if !errors.As(err, &savingError) || savingError.Path != "src/nodes/draft/body.ts" {
		t.Fatalf("expected ErrSavingNodeBody for the draft body, got %v", err)
	}
	buildServiceRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
		t.Errorf("expected an error log line, got %q", fixture.logOutput.String())
	}
	if len(result.Nodes) == 0 || fixture.callLog.count("RecordGate") != 0 {
		t.Errorf("expected the result returned and no gate, got %+v", result)
	}
	fixture.projectStore = fixture.recordingStore
	fixture.settings.RandomSource = bytes.NewReader(buildServiceTestRandomBytes)

	rerunResult, rerunError := fixture.run()

	if rerunError != nil || buildServiceNodeRecord(t, rerunResult, "draft").Action != buildmodels.NodeBuildBuilt {
		t.Errorf("expected the re-run to build draft again, got %v and %+v", rerunError, rerunResult.Nodes)
	}
}

// buildServiceReadFailingStore is a memory store whose reads fail for one path with an error other than not-found.
type buildServiceReadFailingStore struct {
	*storage.MemoryFileStore
	failingPath string
}

// ReadFile fails for failingPath and reads every other path from memory.
func (store *buildServiceReadFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == store.failingPath {
		return nil, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// R15 (review F02): a failed read of an existing body.ts or prompt file, other than not-found, is ErrLoadingNodeBody
// (exit 1) with the path and the cause, logged at error level; the builder never runs for that node.
func TestBuildReturnsLoadingErrorWhenABodyOrPromptReadFails(t *testing.T) {
	testCases := []struct {
		name        string
		failingPath string
	}{
		{name: "body read fails", failingPath: "src/nodes/draft/body.ts"},
		{name: "prompt read fails", failingPath: "prompts/draft.md"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.projectStore = &buildServiceReadFailingStore{MemoryFileStore: fixture.memoryStore, failingPath: testCase.failingPath}

			result, err := fixture.run()

			var loadingError *builderrors.ErrLoadingNodeBody
			if !errors.As(err, &loadingError) || loadingError.Path != testCase.failingPath {
				t.Fatalf("expected ErrLoadingNodeBody for %s, got %v", testCase.failingPath, err)
			}
			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the read error kept as the cause, got %v", err)
			}
			buildServiceRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
			if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
				t.Errorf("expected an error log line, got %q", fixture.logOutput.String())
			}
			if len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected no builder run, got %v", fixture.coreAdapter.requestNodeIDs)
			}
			if result.FailedNodeID != "draft" || len(result.Nodes) != 6 || fixture.callLog.count("RecordGate") != 0 {
				t.Errorf("expected the result returned with draft failed and no gate, got %+v", result)
			}
		})
	}
}

// T40 (R24, §4.1; finder E41, E43): every outcome after the compile step returns a result whose status follows the
// returned error's exit code: none → built, 6 → failed, 7 → blocked, 10 → cancelled, any other → error.
func TestBuildResultStatusFollowsTheOutcome(t *testing.T) {
	invalidAnswer := buildServiceAnswer(`null`, 0)
	testCases := []struct {
		name           string
		arrange        func(fixture *buildServiceFixture)
		expectedStatus string
	}{
		{name: "success", arrange: func(fixture *buildServiceFixture) {}, expectedStatus: buildmodels.BuildStatusBuilt},
		{name: "L1 fail", arrange: func(fixture *buildServiceFixture) { fixture.failL1("guard", "a", "b") }, expectedStatus: buildmodels.BuildStatusFailed},
		{
			name: "L1 unknown", expectedStatus: buildmodels.BuildStatusBlocked,
			arrange: func(fixture *buildServiceFixture) {
				fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{{ID: "guard", Status: sharedmodels.CheckStatusUnknown}}
			},
		},
		{
			name: "L1 error infra", expectedStatus: buildmodels.BuildStatusError,
			arrange: func(fixture *buildServiceFixture) {
				fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{{ID: "guard", Status: sharedmodels.CheckStatusErrorInfra}}
			},
		},
		{
			name: "turn limit", expectedStatus: buildmodels.BuildStatusBlocked,
			arrange: func(fixture *buildServiceFixture) {
				fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{{stopReason: coreadapters.StopReasonMaxTurns}}
			},
		},
		{
			name: "budget", expectedStatus: buildmodels.BuildStatusCancelled,
			arrange: func(fixture *buildServiceFixture) {
				fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{{stopReason: coreadapters.StopReasonBudget}}
			},
		},
		{
			name: "aborted", expectedStatus: buildmodels.BuildStatusCancelled,
			arrange: func(fixture *buildServiceFixture) {
				fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{{stopReason: coreadapters.StopReasonAborted}}
			},
		},
		{
			name: "error stop", expectedStatus: buildmodels.BuildStatusError,
			arrange: func(fixture *buildServiceFixture) {
				fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{{stopReason: coreadapters.StopReasonError}}
			},
		},
		{
			name: "invalid twice", expectedStatus: buildmodels.BuildStatusError,
			arrange: func(fixture *buildServiceFixture) {
				fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{invalidAnswer, invalidAnswer}
			},
		},
		{
			name: "final compile check fails", expectedStatus: buildmodels.BuildStatusFailed,
			arrange: func(fixture *buildServiceFixture) {
				fixture.compileService.errorsByCall[2] = builderrors.NewErrCompileCheckFailed(1, "does not load")
			},
		},
		{
			name: "final compile without node", expectedStatus: buildmodels.BuildStatusError,
			arrange: func(fixture *buildServiceFixture) {
				fixture.compileService.errorsByCall[2] = builderrors.NewErrNodeNotInstalled("node", testutil.ErrDiskFull)
			},
		},
		{name: "gate fails", arrange: func(fixture *buildServiceFixture) { fixture.phaseService.recordGateError = testutil.ErrDiskFull }, expectedStatus: buildmodels.BuildStatusError},
		{
			name: "body write fails", expectedStatus: buildmodels.BuildStatusError,
			arrange: func(fixture *buildServiceFixture) {
				fixture.projectStore = &nodeBodyPathFailingFileStore{MemoryFileStore: fixture.memoryStore, failingPath: "src/nodes/guard/body.ts"}
			},
		},
		{
			name: "cancelled during L1", expectedStatus: buildmodels.BuildStatusCancelled,
			arrange: func(fixture *buildServiceFixture) {
				fixture.l1Runner.cancelOnNode = "guard"
				fixture.l1Runner.cancelAndFail = true
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			testCase.arrange(fixture)

			result, _ := fixture.run()

			if result.Status != testCase.expectedStatus {
				t.Errorf("expected status %q, got %q", testCase.expectedStatus, result.Status)
			}
			if result.Workflow != "x-scheduled-posts" || len(result.Nodes) != 6 {
				t.Errorf("expected a full result for every outcome after compile, got %+v", result)
			}
		})
	}
}

// CurrentState returns the default state for this test phase service.
func (phase *buildServiceFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Phase: sharedmodels.PhaseVerify}, nil
}
