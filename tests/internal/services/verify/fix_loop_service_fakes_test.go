package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/services/build"
	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Fixed values of every fix loop test.
const (
	fixLoopProjectDirectory = "/home/user/my-x-scheduler"
	fixLoopSystemPrompt     = "You are the builder."
	fixLoopStartBody        = "// body of draft\nexport const body = \"stub\";\n"
	fixLoopStartPrompt      = "prompt for draft\n"
	fixLoopFixedPrompt      = "Write one post of at most 280 characters in the brand voice.\n"
	fixLoopFirstReportPath  = "reports/verify-2026-11-28T09-00.json"
	fixLoopBlockedPath      = "reports/blocked-2026-11-28T09-00.json"
	fixLoopDraftAssertion   = "out.text.length <= 280"
	fixLoopDraftMessage     = "got 312 characters"
	fixLoopInputTokens      = 4000
	fixLoopOutputTokens     = 1321
	fixLoopTokensPerTry     = fixLoopInputTokens + fixLoopOutputTokens
	fixLoopProfileBudget    = 300000
)

// fixLoopSpecHash is the spec hash of every report and of the fake spec service (64 lowercase hex).
var fixLoopSpecHash = "9f2c41aa07be5d0c1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d"

// fixLoopRandomBytes are enough random bytes for ten builder runs (3 bytes = 6 hex each).
var fixLoopRandomBytes = []byte{
	0x0a, 0x1b, 0x2c, 0x3d, 0x4e, 0x5f, 0x60, 0x71, 0x82, 0x93, 0xa4, 0xb5, 0xc6, 0xd7, 0xe8,
	0xf9, 0x01, 0x12, 0x23, 0x34, 0x45, 0x56, 0x67, 0x78, 0x89, 0x9a, 0xab, 0xbc, 0xcd, 0xde,
}

// errFixLoopUnscripted is what a fake returns when the test did not script the call.
var errFixLoopUnscripted = errors.New("fix loop test: unscripted call")

// fixLoopXPostingSpec is the S05 x-posting spec: next_post, draft, guard, approve, publish, record.
func fixLoopXPostingSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "x-scheduled-posts",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"PostRow":   {Type: "object", Required: []string{"row_id"}, Properties: map[string]designmodels.JSONSchemaSubset{"row_id": {Type: "string"}}},
			"DraftPost": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "next_post", Kind: designmodels.NodeKindAction, Uses: "mcp:google-sheets/read_rows", Effects: designmodels.NodeEffectRead, Out: designmodels.NodeOutput{Schema: "PostRow"}, Covers: []string{"SC1"}},
			{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "prompts/draft.md@3", Out: designmodels.NodeOutput{Schema: "DraftPost"}, Covers: []string{"SC3"}},
			{ID: "guard", Kind: designmodels.NodeKindCheck, Rules: []string{"no_duplicate_last_30d"}, Covers: []string{"SC2"}},
			{ID: "approve", Kind: designmodels.NodeKindHuman},
			{ID: "publish", Kind: designmodels.NodeKindAction, Uses: "mcp:x/create_post", Effects: designmodels.NodeEffectExternalWrite, Covers: []string{"SC1", "SC2"}},
			{ID: "record", Kind: designmodels.NodeKindStore},
		},
		Edges: [][2]string{{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"}, {"publish", "record"}},
	}
}

// fixLoopSpecNode returns one node of a spec, failing the test when it is missing.
func fixLoopSpecNode(t *testing.T, spec *designmodels.WorkflowSpec, nodeID string) designmodels.SpecNode {
	t.Helper()
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return node
		}
	}
	t.Fatalf("no node %s in the spec", nodeID)
	return designmodels.SpecNode{}
}

// fixLoopMark is the first line a real build writes in the body of one step.
func fixLoopMark(t *testing.T, spec *designmodels.WorkflowSpec, nodeID string) string {
	t.Helper()
	return build.BuilderMarkerLine(nodeID, build.NodeSpecHash(spec, fixLoopSpecNode(t, spec, nodeID)))
}

// fixLoopDraftMark is the mark of the draft step of the x-posting spec.
func fixLoopDraftMark(t *testing.T) string {
	t.Helper()
	return fixLoopMark(t, fixLoopXPostingSpec(), "draft")
}

// fixLoopReport is a saved-looking verify report with the given verdict and layers.
func fixLoopReport(verdict string, layers map[string]verifymodels.LayerResult) *verifymodels.VerifyReport {
	return &verifymodels.VerifyReport{
		SchemaVersion:   verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:        "x-scheduled-posts",
		SpecHash:        fixLoopSpecHash,
		Verdict:         verdict,
		MandatoryLayers: []string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4},
		Layers:          layers,
		CreatedAt:       testutil.FixedTime,
	}
}

// fixLoopVerifyAnswer is one scripted verify run.
type fixLoopVerifyAnswer struct {
	outcome     types.VerifyOutcome
	err         error
	cancelFirst bool // cancel the loop context, then still answer (a run that finished as the user pressed Ctrl-C)
}

// fixLoopNodeFailAnswer is a fail verdict with one node failing L1 with one assertion.
func fixLoopNodeFailAnswer(reportPath string, nodeID string, nodeKind string, assertion string, message string) fixLoopVerifyAnswer {
	report := fixLoopReport(verifymodels.VerdictFail, map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: []verifymodels.NodeResult{{
			ID: nodeID, Kind: nodeKind, Status: sharedmodels.CheckStatusFail,
			Failures: []sharedmodels.CheckFailure{{Assertion: assertion, Message: message, NodeID: nodeID}},
		}}},
	})
	return fixLoopVerifyAnswer{
		outcome: types.VerifyOutcome{Report: report, ReportPath: reportPath},
		err:     verifyerrors.NewErrVerificationFailed(reportPath, []string{verifymodels.LayerL1}),
	}
}

// fixLoopDraftFailAnswer is draft failing L1 with the §4.2 assertion and the given message.
func fixLoopDraftFailAnswer(reportPath string, message string) fixLoopVerifyAnswer {
	return fixLoopNodeFailAnswer(reportPath, "draft", designmodels.NodeKindLLM, fixLoopDraftAssertion, message)
}

// fixLoopEdgeFailAnswer is L0 and L1 passing and one L2 edge failing with a failure that names a node.
func fixLoopEdgeFailAnswer(reportPath string, from string, to string, nodeID string) fixLoopVerifyAnswer {
	report := fixLoopReport(verifymodels.VerdictFail, map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass},
		verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{{
			From: from, To: to, Status: sharedmodels.CheckStatusFail,
			Failures: []sharedmodels.CheckFailure{{Assertion: from + ".out matches " + to + ".in", Message: "missing field text", NodeID: nodeID}},
		}}},
	})
	return fixLoopVerifyAnswer{
		outcome: types.VerifyOutcome{Report: report, ReportPath: reportPath},
		err:     verifyerrors.NewErrVerificationFailed(reportPath, []string{verifymodels.LayerL2}),
	}
}

// fixLoopPassAnswer is a passing verify run.
func fixLoopPassAnswer(reportPath string, gateRecorded bool) fixLoopVerifyAnswer {
	report := fixLoopReport(verifymodels.VerdictPass, map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass},
	})
	return fixLoopVerifyAnswer{outcome: types.VerifyOutcome{Report: report, ReportPath: reportPath, GateRecorded: gateRecorded}}
}

// fixLoopInfraAnswer is a verify run whose L1 hit an infrastructure error (verdict error, exit 9).
func fixLoopInfraAnswer(reportPath string) fixLoopVerifyAnswer {
	report := fixLoopReport(verifymodels.VerdictError, map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusErrorInfra},
	})
	return fixLoopVerifyAnswer{
		outcome: types.VerifyOutcome{Report: report, ReportPath: reportPath},
		err:     verifyerrors.NewErrVerificationInfrastructure(reportPath, []string{verifymodels.LayerL1}),
	}
}

// fixLoopFakeVerifyService answers RunVerification from a queue and keeps every request.
type fixLoopFakeVerifyService struct {
	t        *testing.T
	answers  []fixLoopVerifyAnswer
	cancel   context.CancelFunc
	requests []requests.VerifyRequest
}

// Verify returns the report and error of the next scripted run.
func (service *fixLoopFakeVerifyService) Verify(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, error) {
	outcome, err := service.RunVerification(ctx, request)
	return outcome.Report, err
}

// RunVerification records the request and returns the next scripted answer.
func (service *fixLoopFakeVerifyService) RunVerification(ctx context.Context, request requests.VerifyRequest) (types.VerifyOutcome, error) {
	service.requests = append(service.requests, request)
	if len(service.answers) == 0 {
		service.t.Errorf("unexpected verify run %d with %+v", len(service.requests), request)
		return types.VerifyOutcome{}, errFixLoopUnscripted
	}
	answer := service.answers[0]
	service.answers = service.answers[1:]
	if answer.cancelFirst {
		service.cancel()
	}
	return answer.outcome, answer.err
}

// fixLoopFakePhaseService records audit entries and BlockPhase calls. Other methods are not used by the loop.
type fixLoopFakePhaseService struct {
	types.PhaseService
	auditEntries  []sharedmodels.AuditEntry
	appendError   error
	blockCalls    int
	difficulty    int
	setDifficulty []sharedmodels.ComplexityScore
}

// CurrentState returns a minimal running state for the difficulty number.
func (service *fixLoopFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	state := &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Phase: sharedmodels.PhaseVerify}
	if service.difficulty != 0 {
		state.Difficulty = &sharedmodels.ComplexityScore{Number: service.difficulty, SetBy: sharedmodels.ComplexitySetByForge}
	}
	return state, nil
}

// SetDifficulty remembers the raised difficulty number.
func (service *fixLoopFakePhaseService) SetDifficulty(score sharedmodels.ComplexityScore) error {
	service.setDifficulty = append(service.setDifficulty, score)
	service.difficulty = score.Number
	return nil
}

// SetUserDifficulty returns and remembers the user's number like the real phase service.
func (service *fixLoopFakePhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	return score, service.SetDifficulty(score)
}

// AppendAudit records the entry and returns the canned error.
func (service *fixLoopFakePhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	service.auditEntries = append(service.auditEntries, entry)
	return service.appendError
}

// BlockPhase records the call; the fix loop must never call it (R20).
func (service *fixLoopFakePhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	service.blockCalls++
	return nil
}

// fixLoopFakeSpecService returns a fixed spec and hash, or a canned error.
type fixLoopFakeSpecService struct {
	types.SpecService
	spec      *designmodels.WorkflowSpec
	specHash  string
	getError  error
	hashError error
	getCalls  int
}

// GetSpec counts the call and returns the spec or the error.
func (service *fixLoopFakeSpecService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	service.getCalls++
	if service.getError != nil {
		return nil, service.getError
	}
	return service.spec, nil
}

// SpecHash returns the fixed hash or the canned error.
func (service *fixLoopFakeSpecService) SpecHash(spec *designmodels.WorkflowSpec) (string, error) {
	if service.hashError != nil {
		return "", service.hashError
	}
	return service.specHash, nil
}

// fixLoopFakeIntentService returns a fixed intent or a canned error.
type fixLoopFakeIntentService struct {
	types.IntentService
	intent   *intakemodels.IntentContract
	getError error
	getCalls int
}

// GetIntent counts the call and returns the intent or the error.
func (service *fixLoopFakeIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	service.getCalls++
	if service.getError != nil {
		return nil, service.getError
	}
	return service.intent, nil
}

// fixLoopFakeProfileService returns the builder profile and its system prompt, or canned errors.
type fixLoopFakeProfileService struct {
	types.ProfileService
	profile        sharedmodels.AgentProfile
	profileError   error
	promptError    error
	profileCalls   int
	requestedNames []string
}

// GetProfile counts the call and returns a copy of the profile or the error.
func (service *fixLoopFakeProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	service.profileCalls++
	service.requestedNames = append(service.requestedNames, name)
	if service.profileError != nil {
		return nil, service.profileError
	}
	profileCopy := service.profile
	return &profileCopy, nil
}

// GetSystemPrompt returns the fixed system prompt or the error.
func (service *fixLoopFakeProfileService) GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error) {
	if service.promptError != nil {
		return "", service.promptError
	}
	return fixLoopSystemPrompt, nil
}

// fixLoopCoreAnswer is one scripted builder run.
type fixLoopCoreAnswer struct {
	output       json.RawMessage
	stopReason   string
	err          error
	inputTokens  int
	outputTokens int
	cancelFirst  bool // cancel the loop context and answer with its error
}

// fixLoopFakeCoreAdapter answers builder runs from a queue and keeps every request and sink.
type fixLoopFakeCoreAdapter struct {
	t        *testing.T
	answers  []fixLoopCoreAnswer
	cancel   context.CancelFunc
	requests []types.AgentRunRequest
	sinks    []types.EventSink
}

// Run records the request and returns the next scripted answer. A run after a cancel returns the context error.
func (core *fixLoopFakeCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	core.sinks = append(core.sinks, sink)
	if ctx.Err() != nil {
		return types.AgentRunResult{}, ctx.Err()
	}
	if len(core.answers) == 0 {
		core.t.Errorf("unexpected builder run %d", len(core.requests))
		return types.AgentRunResult{}, errFixLoopUnscripted
	}
	answer := core.answers[0]
	core.answers = core.answers[1:]
	if answer.cancelFirst {
		core.cancel()
		return types.AgentRunResult{}, ctx.Err()
	}
	result := types.AgentRunResult{
		SessionID:            "session-fix",
		StructuredOutputJSON: answer.output,
		Usage:                types.Usage{Model: "claude-opus-5-5", InputTokens: answer.inputTokens, OutputTokens: answer.outputTokens},
		StopReason:           answer.stopReason,
		NumTurns:             3,
	}
	return result, answer.err
}

// Fork is not used by the fix loop.
func (core *fixLoopFakeCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	core.t.Errorf("the fix loop must not fork session %s", sessionID)
	return "", errFixLoopUnscripted
}

// fixLoopAnswer is a completed builder run with the given node_body answer and the standard token use.
func fixLoopAnswer(t *testing.T, nodeID string, body string, prompt string) fixLoopCoreAnswer {
	t.Helper()
	return fixLoopCoreAnswer{
		output:     nodeBodyAnswer(t, nodeID, body, prompt, ""),
		stopReason: coreadapters.StopReasonCompleted, inputTokens: fixLoopInputTokens, outputTokens: fixLoopOutputTokens,
	}
}

// fixLoopDraftAnswer is a valid draft answer whose body is numbered so each try is new.
func fixLoopDraftAnswer(t *testing.T, version string) fixLoopCoreAnswer {
	t.Helper()
	return fixLoopAnswer(t, "draft", fixLoopDraftBody(version), fixLoopFixedPrompt)
}

// fixLoopDraftBody is the body text of a numbered draft fix.
func fixLoopDraftBody(version string) string {
	return "export async function run(input) {\n  return { text: input.text.slice(0, 280) }; // fix " + version + "\n}\n"
}

// fixLoopFailingRandomSource is a random source that always fails with testutil.ErrDiskFull.
type fixLoopFailingRandomSource struct{}

// Read always fails.
func (fixLoopFailingRandomSource) Read([]byte) (int, error) { return 0, testutil.ErrDiskFull }

// fixLoopProjectStore is a memory store that records writes and can fail reads or writes, or cancel on write.
type fixLoopProjectStore struct {
	*storage.MemoryFileStore
	writeError    error
	readError     error
	readErrorPath string // "" = readError fails every read; else only this path
	cancelOnWrite context.CancelFunc
	writtenPaths  []string
}

// WriteFile records the path, cancels when asked, then fails or writes into memory.
func (store *fixLoopProjectStore) WriteFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	if store.cancelOnWrite != nil {
		store.cancelOnWrite()
	}
	if store.writeError != nil {
		return store.writeError
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// ReadFile fails when asked (every path, or only readErrorPath), else reads from memory.
func (store *fixLoopProjectStore) ReadFile(relativePath string) ([]byte, error) {
	if store.readError != nil && (store.readErrorPath == "" || store.readErrorPath == relativePath) {
		return nil, store.readError
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// fixLoopFixture holds every fake one fix loop test needs.
type fixLoopFixture struct {
	t              *testing.T
	ctx            context.Context
	cancel         context.CancelFunc
	verifyService  *fixLoopFakeVerifyService
	phaseService   *fixLoopFakePhaseService
	specService    *fixLoopFakeSpecService
	intentService  *fixLoopFakeIntentService
	profileService *fixLoopFakeProfileService
	coreAdapter    *fixLoopFakeCoreAdapter
	eventSink      *testutil.RecordingEventSink
	projectStore   *fixLoopProjectStore
	forgeStore     types.FileStore
	deployStore    types.FileStore // deploy/deployment.json, apart from forgeStore so a failing forge store stays about the report
	clock          func() time.Time
	logOutput      *bytes.Buffer
	settings       types.FixLoopSettings
	configService  types.ProjectConfigService
}

// newFixLoopFixture returns fakes for the x-posting project with draft's stub body and prompt on disk, a budget of
// 3 tries and 200000 tokens, and a builder profile whose own budget is larger.
func newFixLoopFixture(t *testing.T) *fixLoopFixture {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	projectStore := &fixLoopProjectStore{MemoryFileStore: storage.NewMemoryFileStore()}
	fixLoopWriteProjectFile(t, projectStore.MemoryFileStore, "src/nodes/draft/body.ts", fixLoopStartBody)
	fixLoopWriteProjectFile(t, projectStore.MemoryFileStore, "prompts/draft.md", fixLoopStartPrompt)
	fixLoopWriteProjectFile(t, projectStore.MemoryFileStore, "src/nodes/guard/body.ts", "// body of guard\nexport const body = \"stub\";\n")
	builderProfile := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild,
		[]string{"Read", "Glob", "Grep", "Write", "Edit"}, []string{"src/nodes/*/body.ts", "prompts/**"}, []string{".forge/judge/**"})
	builderProfile.MaxTurns = 60
	builderProfile.TokenBudget = fixLoopProfileBudget
	return &fixLoopFixture{
		t:              t,
		ctx:            ctx,
		cancel:         cancel,
		verifyService:  &fixLoopFakeVerifyService{t: t, cancel: cancel},
		phaseService:   &fixLoopFakePhaseService{},
		specService:    &fixLoopFakeSpecService{spec: fixLoopXPostingSpec(), specHash: fixLoopSpecHash},
		intentService:  &fixLoopFakeIntentService{intent: testutil.NewXPostingIntent()},
		profileService: &fixLoopFakeProfileService{profile: builderProfile},
		coreAdapter:    &fixLoopFakeCoreAdapter{t: t, cancel: cancel},
		eventSink:      &testutil.RecordingEventSink{},
		projectStore:   projectStore,
		forgeStore:     storage.NewMemoryFileStore(),
		deployStore:    storage.NewMemoryFileStore(),
		clock:          testutil.FixedClock(),
		logOutput:      &bytes.Buffer{},
		settings: types.FixLoopSettings{
			Budget:           types.FixBudget{MaxTries: 3, TokenBudget: 200000},
			ProjectDirectory: fixLoopProjectDirectory,
		},
	}
}

// fixLoopWriteProjectFile writes one starting file, failing the test on error.
func fixLoopWriteProjectFile(t *testing.T, store *storage.MemoryFileStore, relativePath string, content string) {
	t.Helper()
	if err := store.WriteFile(relativePath, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// dependencies returns every dependency, built on the fixture's fakes and a real blocked report repository.
func (fixture *fixLoopFixture) dependencies() types.FixLoopDependencies {
	return types.FixLoopDependencies{
		VerifyService:           fixture.verifyService,
		PhaseService:            fixture.phaseService,
		SpecService:             fixture.specService,
		IntentService:           fixture.intentService,
		ProfileService:          fixture.profileService,
		CoreAdapter:             fixture.coreAdapter,
		EventSink:               fixture.eventSink,
		ProjectFileStore:        fixture.projectStore,
		BlockedReportRepository: verifyrepositories.NewBlockedReportRepository(fixture.forgeStore),
		DeploymentRepository:    deployrepositories.NewDeploymentRepository(fixture.deployStore),
		Clock:                   fixture.clock,
		RandomSource:            bytes.NewReader(fixLoopRandomBytes),
		Logger:                  slog.New(slog.NewJSONHandler(fixture.logOutput, &slog.HandlerOptions{Level: slog.LevelDebug})),
		ConfigService:           fixture.configService,
	}
}

// newService builds the real fix loop service on the fakes, failing the test on error.
func (fixture *fixLoopFixture) newService() types.FixLoopService {
	fixture.t.Helper()
	service, err := verify.NewFixLoopService(fixture.dependencies(), fixture.settings)
	if err != nil {
		fixture.t.Fatalf("expected the service to build, got %v", err)
	}
	return service
}

// run runs one fix loop for the request with the given tries value.
func (fixture *fixLoopFixture) run(verifyRequest requests.VerifyRequest, maxTries int) (types.FixLoopOutcome, error) {
	fixture.t.Helper()
	return fixture.newService().RunFixLoop(fixture.ctx, types.FixLoopRequest{Verify: verifyRequest, MaxTries: maxTries})
}

// queueVerify adds scripted verify runs in order.
func (fixture *fixLoopFixture) queueVerify(answers ...fixLoopVerifyAnswer) {
	fixture.verifyService.answers = append(fixture.verifyService.answers, answers...)
}

// queueBuilder adds scripted builder runs in order.
func (fixture *fixLoopFixture) queueBuilder(answers ...fixLoopCoreAnswer) {
	fixture.coreAdapter.answers = append(fixture.coreAdapter.answers, answers...)
}

// projectFile reads one project file, failing the test when it cannot.
func (fixture *fixLoopFixture) projectFile(relativePath string) string {
	fixture.t.Helper()
	content, err := fixture.projectStore.MemoryFileStore.ReadFile(relativePath)
	if err != nil {
		fixture.t.Fatalf("could not read %s: %v", relativePath, err)
	}
	return string(content)
}

// savedBlockedReport reads and decodes a saved blocked report, failing the test when it cannot.
func (fixture *fixLoopFixture) savedBlockedReport(relativePath string) verifymodels.BlockedReport {
	fixture.t.Helper()
	content, err := fixture.forgeStore.ReadFile(relativePath)
	if err != nil {
		fixture.t.Fatalf("expected a blocked report at %s, got %v", relativePath, err)
	}
	var report verifymodels.BlockedReport
	if err := json.Unmarshal(content, &report); err != nil {
		fixture.t.Fatalf("could not decode %s: %v", relativePath, err)
	}
	return report
}

// expectNoBlockedReport fails the test when any file exists under reports/ in the Forge store.
func (fixture *fixLoopFixture) expectNoBlockedReport() {
	fixture.t.Helper()
	listedFiles, err := fixture.forgeStore.ListFiles("reports")
	if err != nil {
		return // no reports folder at all
	}
	for _, listedFile := range listedFiles {
		if strings.Contains(listedFile, "blocked-") {
			fixture.t.Errorf("expected no blocked report, found %s", listedFile)
		}
	}
}

// fixLoopExpectBudgetExhausted fails the test unless err is ErrFixBudgetExhausted (exit 7) with the stop reason.
func fixLoopExpectBudgetExhausted(t *testing.T, err error, expectedStopReason string) *verifyerrors.ErrFixBudgetExhausted {
	t.Helper()
	var budgetExhausted *verifyerrors.ErrFixBudgetExhausted
	if !errors.As(err, &budgetExhausted) {
		t.Fatalf("expected ErrFixBudgetExhausted, got %v", err)
	}
	if budgetExhausted.StopReason != expectedStopReason {
		t.Errorf("expected stop reason %q, got %q", expectedStopReason, budgetExhausted.StopReason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
		t.Errorf("expected exit 7, got %d", sharederrors.ExitCodeFor(err))
	}
	return budgetExhausted
}

// fixLoopAttemptOutcomes lists the outcome of every attempt in order.
func fixLoopAttemptOutcomes(attempts []verifymodels.FixAttempt) []string {
	outcomes := []string{}
	for _, attempt := range attempts {
		outcomes = append(outcomes, attempt.Outcome)
	}
	return outcomes
}
