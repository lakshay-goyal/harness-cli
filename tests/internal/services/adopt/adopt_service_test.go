package adopt_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	adopt "harness_cli/internal/services/adopt"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/adopterrors"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Values every adopt service test shares.
const (
	adoptTestSystemPrompt = "You are the Forge architect. ADOPTSYSTEMPROMPT"
	adoptTestSessionID    = "sess-adopt-1"
	adoptTestReportPath   = "reports/verify-2026-11-28T09-00.json"
	adoptTestPlaceholder  = "Forge: the n8n chain took its prompt from the previous node; write the prompt here."
)

// adoptFakeSecretScanner finds sk-test- tokens, like the spec's fakeSecretScanner.
type adoptFakeSecretScanner struct{}

// FindLiteralSecrets returns one match per sk-test- token.
func (adoptFakeSecretScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	matches := []sharedmodels.SecretMatch{}
	for _, location := range adoptTestSecretPattern.FindAllStringIndex(text, -1) {
		matches = append(matches, sharedmodels.SecretMatch{Rule: sharedmodels.SecretRuleOpenAIAPIKey, Start: location[0], End: location[1]})
	}
	return matches
}

// adoptFakePhaseService records every call and returns the scripted state.
type adoptFakePhaseService struct {
	state            *sharedmodels.ProjectState
	stateError       error
	appendAuditError error
	calls            []string
	auditEntries     []sharedmodels.AuditEntry
}

// newAdoptFakePhaseService returns a project whose intake is pending.
func newAdoptFakePhaseService() *adoptFakePhaseService {
	state := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          "demo",
		Phase:         sharedmodels.PhaseIntake,
		Phases:        map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{sharedmodels.PhaseIntake: {Status: sharedmodels.PhaseStatusPending}},
	}
	return &adoptFakePhaseService{state: state}
}

// CurrentState returns the scripted state or error.
func (phase *adoptFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	phase.calls = append(phase.calls, "CurrentState")
	return phase.state, phase.stateError
}

// StartPhase records the call.
func (phase *adoptFakePhaseService) StartPhase(projectPhase sharedmodels.ProjectPhase) error {
	phase.calls = append(phase.calls, "StartPhase "+string(projectPhase))
	return nil
}

// RecordGate records the call.
func (phase *adoptFakePhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	phase.calls = append(phase.calls, "RecordGate "+string(gate.Gate))
	return nil
}

// CompletePhase records the call.
func (phase *adoptFakePhaseService) CompletePhase(projectPhase sharedmodels.ProjectPhase) error {
	phase.calls = append(phase.calls, "CompletePhase "+string(projectPhase))
	return nil
}

// BlockPhase records the call.
func (phase *adoptFakePhaseService) BlockPhase(projectPhase sharedmodels.ProjectPhase, reason string) error {
	phase.calls = append(phase.calls, "BlockPhase "+string(projectPhase))
	return nil
}

// AddBuildCost records the call.
func (phase *adoptFakePhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	phase.calls = append(phase.calls, "AddBuildCost")
	return nil
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (phase *adoptFakePhaseService) AddUnknownCostTokens(tokens int) error {
	phase.calls = append(phase.calls, "AddUnknownCostTokens")
	return nil
}

// AddCodexUsage is the same for one Codex call.
func (phase *adoptFakePhaseService) AddCodexUsage(tokens int) error {
	phase.calls = append(phase.calls, "AddCodexUsage")
	return nil
}

// ContinuePhase changes nothing, like the real one.
func (*adoptFakePhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (phase *adoptFakePhaseService) CancelPhase(phaseToCancel sharedmodels.ProjectPhase, reason string) error {
	return phase.BlockPhase(phaseToCancel, reason)
}

// AppendAudit keeps the entry unless it is scripted to fail.
func (phase *adoptFakePhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	phase.calls = append(phase.calls, "AppendAudit "+entry.Kind)
	if phase.appendAuditError != nil {
		return phase.appendAuditError
	}
	phase.auditEntries = append(phase.auditEntries, entry)
	return nil
}

// ListAudit returns the kept entries.
func (phase *adoptFakePhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	return phase.auditEntries, nil
}

// adoptFakeVerifyService records the request and returns the scripted outcome and error.
type adoptFakeVerifyService struct {
	outcome  types.VerifyOutcome
	err      error
	requests []requests.VerifyRequest
}

// Verify is not used by adopt.
func (fakeVerify *adoptFakeVerifyService) Verify(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, error) {
	return nil, errors.New("adopt must call RunVerification, not Verify")
}

// RunVerification records the request.
func (fakeVerify *adoptFakeVerifyService) RunVerification(ctx context.Context, request requests.VerifyRequest) (types.VerifyOutcome, error) {
	fakeVerify.requests = append(fakeVerify.requests, request)
	return fakeVerify.outcome, fakeVerify.err
}

// adoptFakeProfileService returns the architect profile and its prompt.
type adoptFakeProfileService struct {
	profile           sharedmodels.AgentProfile
	getProfileError   error
	systemPromptError error
	askedNames        []string
}

// newAdoptFakeProfileService builds the architect profile with a write allowlist that adopt must NOT pass on.
func newAdoptFakeProfileService() *adoptFakeProfileService {
	profile := testutil.TestAgentProfile(sharedmodels.ProfileArchitect, sharedmodels.ProfileModePlan, []string{"Read", "Grep"}, []string{".forge/**"}, []string{})
	return &adoptFakeProfileService{profile: profile}
}

// GetProfile records the name.
func (service *adoptFakeProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	service.askedNames = append(service.askedNames, name)
	if service.getProfileError != nil {
		return nil, service.getProfileError
	}
	profile := service.profile
	return &profile, nil
}

// ListProfiles returns the one profile.
func (service *adoptFakeProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	return []sharedmodels.AgentProfile{service.profile}, nil
}

// GetSystemPrompt returns the fixed prompt.
func (service *adoptFakeProfileService) GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error) {
	if service.systemPromptError != nil {
		return "", service.systemPromptError
	}
	return adoptTestSystemPrompt, nil
}

// GetToolCatalog returns the test catalog.
func (service *adoptFakeProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	catalog := testutil.TestToolCatalog()
	return &catalog, nil
}

// adoptCoreReply is one scripted answer of the fake core.
type adoptCoreReply struct {
	structuredOutput string
	stopReason       string // "" means completed
	err              error
	cancel           context.CancelFunc // when set: cancel and return the context error
}

// adoptFakeCoreAdapter records every request and answers from a queue; the last reply repeats.
// With no replies it answers the valid proposal fixture.
type adoptFakeCoreAdapter struct {
	replies  []adoptCoreReply
	requests []types.AgentRunRequest
}

// Run records the request and answers as scripted.
func (core *adoptFakeCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	reply := core.replyNumber(len(core.requests) - 1)
	if reply.cancel != nil {
		reply.cancel()
		return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted}, ctx.Err()
	}
	if reply.err != nil {
		return types.AgentRunResult{}, reply.err
	}
	stopReason := reply.stopReason
	if stopReason == "" {
		stopReason = coreadapters.StopReasonCompleted
	}
	result := types.AgentRunResult{SessionID: adoptTestSessionID, StopReason: stopReason, NumTurns: 2}
	if reply.structuredOutput != "" {
		result.StructuredOutputJSON = json.RawMessage(reply.structuredOutput)
	}
	return result, nil
}

// replyNumber returns the scripted reply for a call; past the end the last one repeats.
func (core *adoptFakeCoreAdapter) replyNumber(index int) adoptCoreReply {
	if len(core.replies) == 0 {
		return adoptCoreReply{structuredOutput: adoptTestValidProposalText()}
	}
	if index >= len(core.replies) {
		index = len(core.replies) - 1
	}
	return core.replies[index]
}

// Fork is not used by adopt.
func (core *adoptFakeCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("adopt must not fork sessions")
}

// adoptTestValidProposalText reads the valid proposal fixture.
func adoptTestValidProposalText() string {
	return adoptTestReadFixtureText("script_proposal.json")
}

// adoptTestReadFixtureText reads a fixture without a *testing.T (used by the fake core).
func adoptTestReadFixtureText(fileName string) string {
	data, err := adoptTestReadFile("testdata/adopt/" + fileName)
	if err != nil {
		return "fixture error: " + err.Error()
	}
	return string(data)
}

// adoptFakeIntentService runs the real intent service but can add problems to CheckIntent.
type adoptFakeIntentService struct {
	types.IntentService
	problems []sharedmodels.ValidationProblem
}

// CheckIntent returns the scripted problems when there are any, else the real answer.
func (service *adoptFakeIntentService) CheckIntent(intent *intakemodels.IntentContract) []sharedmodels.ValidationProblem {
	if len(service.problems) > 0 {
		return service.problems
	}
	return service.IntentService.CheckIntent(intent)
}

// adoptRecordingStore wraps a store: it logs every write and delete, and can fail the write of one path.
type adoptRecordingStore struct {
	types.FileStore
	label       string
	log         *[]string
	failPath    string
	failDeletes bool
}

// WriteFile logs the write, then writes unless this path is scripted to fail.
func (store *adoptRecordingStore) WriteFile(relativePath string, data []byte) error {
	*store.log = append(*store.log, "write "+store.label+":"+relativePath)
	if store.failPath != "" && relativePath == store.failPath {
		return testutil.ErrDiskFull
	}
	return store.FileStore.WriteFile(relativePath, data)
}

// DeleteFile logs the delete, then deletes unless deletes are scripted to fail.
func (store *adoptRecordingStore) DeleteFile(relativePath string) error {
	*store.log = append(*store.log, "delete "+store.label+":"+relativePath)
	if store.failDeletes {
		return testutil.ErrDiskFull
	}
	return store.FileStore.DeleteFile(relativePath)
}

// adoptReadFailingStore fails every read of one path.
type adoptReadFailingStore struct {
	types.FileStore
	failPath string
}

// ReadFile fails for the scripted path.
func (store *adoptReadFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == store.failPath {
		return nil, testutil.ErrDiskFull
	}
	return store.FileStore.ReadFile(relativePath)
}

// adoptTestExitError is a typed error with a chosen exit code, used as an S54 error.
type adoptTestExitError struct {
	code int
}

func (err *adoptTestExitError) Error() string {
	return fmt.Sprintf("verify stopped with exit %d", err.code)
}
func (err *adoptTestExitError) ExitCode() int     { return err.code }
func (err *adoptTestExitError) ErrorCode() string { return "adopt_test_exit" }

// adoptTestHarness holds the fakes and the real services of one adopt test.
type adoptTestHarness struct {
	projectStore *storage.MemoryFileStore
	forgeStore   *storage.MemoryFileStore
	phase        *adoptFakePhaseService
	verify       *adoptFakeVerifyService
	profile      *adoptFakeProfileService
	core         *adoptFakeCoreAdapter
	sink         *testutil.RecordingEventSink
	logBuffer    *bytes.Buffer
	dependencies types.AdoptDependencies
}

// newAdoptTestHarness builds every dependency: real S05 and S04 services on a memory Forge store, fakes elsewhere.
func newAdoptTestHarness(t *testing.T) *adoptTestHarness {
	t.Helper()

	harness := &adoptTestHarness{
		projectStore: storage.NewMemoryFileStore(),
		forgeStore:   storage.NewMemoryFileStore(),
		phase:        newAdoptFakePhaseService(),
		verify: &adoptFakeVerifyService{outcome: types.VerifyOutcome{
			Report:     &verifymodels.VerifyReport{Verdict: verifymodels.VerdictPass},
			ReportPath: adoptTestReportPath,
		}},
		profile:   newAdoptFakeProfileService(),
		core:      &adoptFakeCoreAdapter{},
		sink:      &testutil.RecordingEventSink{},
		logBuffer: &bytes.Buffer{},
	}
	harness.useStores(harness.projectStore, harness.forgeStore)
	return harness
}

// useStores rebuilds the dependencies on the given stores (used to wrap the stores with recorders).
func (harness *adoptTestHarness) useStores(projectStore types.FileStore, forgeStore types.FileStore) {
	logger := slog.New(slog.NewTextHandler(harness.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	specRepository := designrepositories.NewSpecRepository(forgeStore)
	intentRepository := intakerepositories.NewIntentRepository(forgeStore)
	harness.dependencies = types.AdoptDependencies{
		PhaseService:           harness.phase,
		SpecService:            design.NewSpecService(specRepository, testutil.DiscardLogger()),
		SpecRepository:         specRepository,
		IntentService:          intake.NewIntentService(intentRepository, testutil.DiscardLogger()),
		IntentRepository:       intentRepository,
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{SignFramework: "typescript"},
		VerifyService:          harness.verify,
		ProfileService:         harness.profile,
		CoreAdapter:            harness.core,
		EventSink:              harness.sink,
		SecretScanner:          adoptFakeSecretScanner{},
		ProjectFileStore:       projectStore,
		ForgeFileStore:         forgeStore,
		N8nNodeTypesJSON:       assets.N8nNodeTypesJSON,
		Logger:                 logger,
		CurrentTime:            testutil.FixedClock(),
	}
}

// newService builds the service; any error fails the test.
func (harness *adoptTestHarness) newService(t *testing.T) types.AdoptService {
	t.Helper()

	service, err := adopt.NewAdoptService(harness.dependencies)
	if err != nil {
		t.Fatalf("expected NewAdoptService to succeed, got %v", err)
	}
	return service
}

// putSource writes a source file into the project store.
func (harness *adoptTestHarness) putSource(t *testing.T, path string, data []byte) {
	t.Helper()

	if err := harness.projectStore.WriteFile(path, data); err != nil {
		t.Fatalf("could not write the source: %v", err)
	}
}

// putFixture copies a testdata/adopt fixture into the project store.
func (harness *adoptTestHarness) putFixture(t *testing.T, fixtureName string, path string) {
	t.Helper()

	harness.putSource(t, path, adoptTestFixture(t, fixtureName))
}

// adopt builds the service and runs one adoption.
func (harness *adoptTestHarness) adopt(t *testing.T, request types.AdoptRequest) (adoptmodels.AdoptOutcome, error) {
	t.Helper()

	return harness.newService(t).Adopt(context.Background(), request)
}

// expectNothingWritten asserts no prompt, intent or spec file exists, no audit entry was added and L0 did not run.
func (harness *adoptTestHarness) expectNothingWritten(t *testing.T) {
	t.Helper()

	for _, path := range []string{"intent.yaml", "spec.yaml"} {
		if exists, _ := harness.forgeStore.FileExists(path); exists {
			t.Errorf("expected %s not to exist", path)
		}
	}
	prompts, _ := harness.projectStore.ListFiles("prompts")
	if len(prompts) != 0 {
		t.Errorf("expected no prompt files, got %v", prompts)
	}
	forgePrompts, _ := harness.forgeStore.ListFiles("prompts")
	if len(forgePrompts) != 0 {
		t.Errorf("expected no prompt files in the Forge store, got %v", forgePrompts)
	}
	if len(harness.phase.auditEntries) != 0 || len(harness.verify.requests) != 0 {
		t.Errorf("expected no audit entry and no L0 run, got %d and %d", len(harness.phase.auditEntries), len(harness.verify.requests))
	}
}

// expectFilesKept asserts the three files of lead reply exist.
func (harness *adoptTestHarness) expectFilesKept(t *testing.T) {
	t.Helper()

	for _, path := range []string{"intent.yaml", "spec.yaml"} {
		if exists, _ := harness.forgeStore.FileExists(path); !exists {
			t.Errorf("expected %s to be kept", path)
		}
	}
	if exists, _ := harness.projectStore.FileExists("prompts/draft_reply.md"); !exists {
		t.Errorf("expected prompts/draft_reply.md to be kept")
	}
}

// adoptTestLeadReplyRequest is the request most tests send.
func adoptTestLeadReplyRequest() types.AdoptRequest {
	return types.AdoptRequest{SourcePath: "flows/lead_reply.n8n.json"}
}

// adoptTestExpectError asserts an error type with errors.As and returns it.
func adoptTestExpectExitCode(t *testing.T, err error, wantCode int) {
	t.Helper()

	if err == nil {
		t.Fatalf("expected an error with exit code %d, got none", wantCode)
	}
	if got := sharederrors.ExitCodeFor(err); got != wantCode {
		t.Errorf("expected exit code %d, got %d (%v)", wantCode, got, err)
	}
}

// T02 (R24, E43): a nil dependency names itself; a bad catalog is S57's error.
func TestNewAdoptServiceWithNilDependencyReturnsMisconfigured(t *testing.T) {
	tests := []struct {
		dependency string
		remove     func(dependencies *types.AdoptDependencies)
	}{
		{"PhaseService", func(dependencies *types.AdoptDependencies) { dependencies.PhaseService = nil }},
		{"SpecService", func(dependencies *types.AdoptDependencies) { dependencies.SpecService = nil }},
		{"SpecRepository", func(dependencies *types.AdoptDependencies) { dependencies.SpecRepository = nil }},
		{"IntentService", func(dependencies *types.AdoptDependencies) { dependencies.IntentService = nil }},
		{"IntentRepository", func(dependencies *types.AdoptDependencies) { dependencies.IntentRepository = nil }},
		{"VerifyService", func(dependencies *types.AdoptDependencies) { dependencies.VerifyService = nil }},
		{"ProfileService", func(dependencies *types.AdoptDependencies) { dependencies.ProfileService = nil }},
		{"CoreAdapter", func(dependencies *types.AdoptDependencies) { dependencies.CoreAdapter = nil }},
		{"EventSink", func(dependencies *types.AdoptDependencies) { dependencies.EventSink = nil }},
		{"SecretScanner", func(dependencies *types.AdoptDependencies) { dependencies.SecretScanner = nil }},
		{"ProjectFileStore", func(dependencies *types.AdoptDependencies) { dependencies.ProjectFileStore = nil }},
		{"ForgeFileStore", func(dependencies *types.AdoptDependencies) { dependencies.ForgeFileStore = nil }},
		{"N8nNodeTypesJSON", func(dependencies *types.AdoptDependencies) { dependencies.N8nNodeTypesJSON = nil }},
		{"Logger", func(dependencies *types.AdoptDependencies) { dependencies.Logger = nil }},
		{"CurrentTime", func(dependencies *types.AdoptDependencies) { dependencies.CurrentTime = nil }},
	}
	for _, test := range tests {
		t.Run(test.dependency, func(t *testing.T) {
			harness := newAdoptTestHarness(t)
			test.remove(&harness.dependencies)

			service, err := adopt.NewAdoptService(harness.dependencies)

			var misconfigured *adopterrors.ErrAdoptMisconfigured
			if !errors.As(err, &misconfigured) {
				t.Fatalf("expected ErrAdoptMisconfigured, got %T: %v", err, err)
			}
			if misconfigured.Dependency != test.dependency || !strings.Contains(misconfigured.Error(), test.dependency) {
				t.Errorf("expected the error to name %q, got %q", test.dependency, misconfigured.Error())
			}
			if service != nil {
				t.Errorf("expected no service with a missing dependency")
			}
		})
	}

	t.Run("a catalog that does not decode", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.dependencies.N8nNodeTypesJSON = []byte("this is not json")

		_, err := adopt.NewAdoptService(harness.dependencies)

		var catalogError *builderrors.ErrN8nNodeTypesInvalid
		if !errors.As(err, &catalogError) {
			t.Errorf("expected ErrN8nNodeTypesInvalid, got %T: %v", err, err)
		}
	})
}

// T15 (R03, R04, R05, E03, E04, E05, E06, E07, E30): unsafe starts are refused and nothing is written.
func TestAdoptGuardsRefuseUnsafeStarts(t *testing.T) {
	tooLargeN8n := strings.Repeat("x", adopt.MaxAdoptN8nBytes+1)
	tooLargeScript := strings.Repeat("x", adopt.MaxAdoptScriptBytes+1)
	tests := []struct {
		name     string
		prepare  func(t *testing.T, harness *adoptTestHarness)
		request  types.AdoptRequest
		wantCode int
		check    func(t *testing.T, err error)
	}{
		{name: "no project", request: types.AdoptRequest{SourcePath: "a.json"}, wantCode: sharederrors.ExitCodeNotFound,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.phase.stateError = sharederrors.NewErrProjectNotFound("/work/demo")
			},
			check: func(t *testing.T, err error) {
				t.Helper()

				var notFound *sharederrors.ErrProjectNotFound
				if !errors.As(err, &notFound) {
					t.Errorf("expected S03's ErrProjectNotFound unchanged, got %T", err)
				}
			}},
		{name: "intake already passed", request: adoptTestLeadReplyRequest(), wantCode: sharederrors.ExitCodeConflict,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
				harness.phase.state.Phases[sharedmodels.PhaseIntake] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPassed}
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectOverwritePath(t, err, "intake")
			}},
		{name: "spec.yaml exists", request: adoptTestLeadReplyRequest(), wantCode: sharederrors.ExitCodeConflict,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
				if err := harness.forgeStore.WriteFile("spec.yaml", []byte("version: 1\n")); err != nil {
					t.Fatal(err)
				}
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectOverwritePath(t, err, "spec.yaml")
			}},
		{name: "intent.yaml exists", request: adoptTestLeadReplyRequest(), wantCode: sharederrors.ExitCodeConflict,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
				if err := harness.forgeStore.WriteFile("intent.yaml", []byte("goal: x\n")); err != nil {
					t.Fatal(err)
				}
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectOverwritePath(t, err, "intent.yaml")
			}},
		{name: "prompt file exists", request: adoptTestLeadReplyRequest(), wantCode: sharederrors.ExitCodeConflict,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
				harness.putSource(t, "prompts/draft_reply.md", []byte("my own prompt"))
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectOverwritePath(t, err, "prompts/draft_reply.md")
			}},
		{name: "file missing", request: types.AdoptRequest{SourcePath: "missing.json"}, wantCode: sharederrors.ExitCodeNotFound,
			check: func(t *testing.T, err error) {
				t.Helper()

				var notFound *adopterrors.ErrAdoptSourceNotFound
				if !errors.As(err, &notFound) || notFound.Path != "missing.json" {
					t.Errorf("expected ErrAdoptSourceNotFound for missing.json, got %T: %v", err, err)
				}
			}},
		{name: "n8n file too large", request: types.AdoptRequest{SourcePath: "big.json"}, wantCode: sharederrors.ExitCodeInvalidInput,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putSource(t, "big.json", []byte(tooLargeN8n))
			},
			check: func(t *testing.T, err error) {
				t.Helper()

				adoptTestExpectTooLarge(t, err, int64(adopt.MaxAdoptN8nBytes+1), int64(adopt.MaxAdoptN8nBytes))
			}},
		{name: "script too large", request: types.AdoptRequest{SourcePath: "big.py"}, wantCode: sharederrors.ExitCodeInvalidInput,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putSource(t, "big.py", []byte(tooLargeScript))
			},
			check: func(t *testing.T, err error) {
				t.Helper()

				adoptTestExpectTooLarge(t, err, int64(adopt.MaxAdoptScriptBytes+1), int64(adopt.MaxAdoptScriptBytes))
			}},
		{name: "yaml with kind auto", request: types.AdoptRequest{SourcePath: "workflow.yaml"}, wantCode: sharederrors.ExitCodeInvalidInput,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putSource(t, "workflow.yaml", []byte("nodes: []"))
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectUnsupported(t, err, ".yaml")
			}},
		{name: "no extension (E07)", request: types.AdoptRequest{SourcePath: "flow"}, wantCode: sharederrors.ExitCodeInvalidInput,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putSource(t, "flow", []byte("{}"))
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectUnsupported(t, err, "")
			}},
		{name: "text file (E07)", request: types.AdoptRequest{SourcePath: "notes.txt"}, wantCode: sharederrors.ExitCodeInvalidInput,
			prepare: func(t *testing.T, harness *adoptTestHarness) {
				t.Helper()
				harness.putSource(t, "notes.txt", []byte("hello"))
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectUnsupported(t, err, ".txt")
			}},
		{name: "invalid shape is refused before reading", request: types.AdoptRequest{SourcePath: "../x.json"}, wantCode: sharederrors.ExitCodeInvalidInput,
			check: func(t *testing.T, err error) {
				t.Helper()
				adoptTestExpectInvalidField(t, err, "path")
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			harness := newAdoptTestHarness(t)
			if test.prepare != nil {
				test.prepare(t, harness)
			}

			_, err := harness.adopt(t, test.request)

			adoptTestExpectExitCode(t, err, test.wantCode)
			test.check(t, err)
			if len(harness.phase.auditEntries) != 0 || len(harness.verify.requests) != 0 || len(harness.core.requests) != 0 {
				t.Errorf("expected no audit entry, no L0 run and no core call")
			}
			if exists, _ := harness.forgeStore.FileExists("intent.yaml"); exists && test.name != "intent.yaml exists" {
				t.Errorf("expected no intent.yaml to be written")
			}
		})
	}
}

// adoptTestExpectOverwritePath asserts ErrAdoptWouldOverwrite naming a path.
func adoptTestExpectOverwritePath(t *testing.T, err error, wantPath string) {
	t.Helper()

	var overwriteError *adopterrors.ErrAdoptWouldOverwrite
	if !errors.As(err, &overwriteError) || overwriteError.Path != wantPath {
		t.Errorf("expected ErrAdoptWouldOverwrite naming %q, got %T: %v", wantPath, err, err)
	}
}

// adoptTestExpectTooLarge asserts ErrAdoptSourceTooLarge with its size and limit.
func adoptTestExpectTooLarge(t *testing.T, err error, wantSize int64, wantLimit int64) {
	t.Helper()

	var tooLarge *adopterrors.ErrAdoptSourceTooLarge
	if !errors.As(err, &tooLarge) || tooLarge.Size != wantSize || tooLarge.Limit != wantLimit {
		t.Errorf("expected ErrAdoptSourceTooLarge size %d limit %d, got %T: %v", wantSize, wantLimit, err, err)
	}
}

// adoptTestExpectUnsupported asserts ErrAdoptUnsupportedSource with the extension.
func adoptTestExpectUnsupported(t *testing.T, err error, wantExtension string) {
	t.Helper()

	var unsupported *adopterrors.ErrAdoptUnsupportedSource
	if !errors.As(err, &unsupported) || unsupported.Extension != wantExtension {
		t.Errorf("expected ErrAdoptUnsupportedSource with extension %q, got %T: %v", wantExtension, err, err)
	}
}

// T15 (R05, E07): --kind n8n reads a .yaml file as an n8n export; upper case extensions work with auto.
func TestAdoptAcceptsKindOverrideAndUpperCaseExtensions(t *testing.T) {
	t.Run("workflow.yaml with kind n8n", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "workflow.yaml")

		outcome, err := harness.adopt(t, types.AdoptRequest{SourcePath: "workflow.yaml", Kind: adopt.AdoptKindN8n})

		if err != nil || outcome.Kind != adopt.AdoptKindN8n {
			t.Fatalf("expected an n8n adoption, got %+v and %v", outcome, err)
		}
	})
	t.Run("upper case JSON extension (T27)", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "FLOW.JSON")

		outcome, err := harness.adopt(t, types.AdoptRequest{SourcePath: "FLOW.JSON"})

		if err != nil || outcome.Kind != adopt.AdoptKindN8n {
			t.Fatalf("expected an n8n adoption of FLOW.JSON, got %+v and %v", outcome, err)
		}
	})
	t.Run("upper case PY extension (T27)", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "sync_contacts.py", "scripts/SYNC.PY")

		outcome, err := harness.adopt(t, types.AdoptRequest{SourcePath: "scripts/SYNC.PY"})

		if err != nil || outcome.Kind != adopt.AdoptKindScript {
			t.Fatalf("expected a script adoption of SYNC.PY, got %+v and %v", outcome, err)
		}
	})
}

// T29 (E03, E08, E09, new row): kind n8n on a script, an empty file and a BOM file give ErrAdoptSourceInvalid, and nothing is written.
func TestAdoptRefusesFilesThatAreNotN8nExports(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		content []byte
		request types.AdoptRequest
	}{
		{"script read as n8n", "scripts/sync.py", adoptTestFixture(t, "sync_contacts.py"), types.AdoptRequest{SourcePath: "scripts/sync.py", Kind: adopt.AdoptKindN8n}},
		{"empty json file", "empty.json", []byte{}, types.AdoptRequest{SourcePath: "empty.json"}},
		{"file with a byte order mark", "bom.json", append([]byte("\xef\xbb\xbf"), adoptTestFixture(t, "lead_reply.n8n.json")...), types.AdoptRequest{SourcePath: "bom.json"}},
		{"json array", "array.json", []byte("[]"), types.AdoptRequest{SourcePath: "array.json"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			harness := newAdoptTestHarness(t)
			harness.putSource(t, test.path, test.content)

			_, err := harness.adopt(t, test.request)

			adoptTestSourceInvalid(t, err)
			harness.expectNothingWritten(t)
		})
	}
}

// T30 (R04, E11, new row): a source that cannot be read gives ErrLoadingAdoptSource (exit 1) and writes nothing.
func TestAdoptReadFailureReturnsLoadingError(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
	failingStore := &adoptReadFailingStore{FileStore: harness.projectStore, failPath: "flows/lead_reply.n8n.json"}
	harness.useStores(failingStore, harness.forgeStore)

	_, err := harness.adopt(t, adoptTestLeadReplyRequest())

	var loadingError *adopterrors.ErrLoadingAdoptSource
	if !errors.As(err, &loadingError) || loadingError.Path != "flows/lead_reply.n8n.json" {
		t.Fatalf("expected ErrLoadingAdoptSource, got %T: %v", err, err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) || loadingError.ExitCode() != sharederrors.ExitCodeInternalError {
		t.Errorf("expected the disk error to be wrapped and exit 1, got %v / %d", err, loadingError.ExitCode())
	}
	harness.expectNothingWritten(t)
}

// T31 (R04, E10, new row): a source of exactly the limit is not too large.
func TestAdoptAcceptsSourcesOfExactlyTheLimit(t *testing.T) {
	t.Run("n8n file of 1 MiB", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putSource(t, "exact.json", adoptTestPaddedExport(t, adopt.MaxAdoptN8nBytes))

		_, err := harness.adopt(t, types.AdoptRequest{SourcePath: "exact.json"})

		var tooLarge *adopterrors.ErrAdoptSourceTooLarge
		if errors.As(err, &tooLarge) {
			t.Errorf("a file of exactly 1 MiB must be accepted, got %v", err)
		}
	})
	t.Run("script of 256 KiB", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putSource(t, "scripts/exact.py", []byte("# "+strings.Repeat("x", adopt.MaxAdoptScriptBytes-2)))

		_, err := harness.adopt(t, types.AdoptRequest{SourcePath: "scripts/exact.py"})

		var tooLarge *adopterrors.ErrAdoptSourceTooLarge
		if errors.As(err, &tooLarge) {
			t.Errorf("a script of exactly 256 KiB must be accepted, got %v", err)
		}
	})
}

// adoptTestPaddedExport builds a valid n8n export of exactly size bytes.
func adoptTestPaddedExport(t *testing.T, size int) []byte {
	t.Helper()

	node := adoptTestNode("Only step", "n8n-nodes-base.noOp", nil)
	node["notes"] = ""
	emptyNotes := adoptTestExport(t, []map[string]any{node}, nil)
	node["notes"] = strings.Repeat("x", size-len(emptyNotes))
	padded := adoptTestExport(t, []map[string]any{node}, nil)
	if len(padded) != size {
		t.Fatalf("expected %d bytes, built %d", size, len(padded))
	}
	return padded
}

// T32 (R03, E13, new row): a state that cannot be loaded passes through unchanged.
func TestAdoptPassesStateLoadErrorsThrough(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
	loadError := sharederrors.NewErrLoadingProject(errors.New("state.json is corrupt"))
	harness.phase.stateError = loadError

	_, err := harness.adopt(t, adoptTestLeadReplyRequest())

	if !errors.Is(err, loadError) {
		t.Errorf("expected S03's error unchanged, got %T: %v", err, err)
	}
	harness.expectNothingWritten(t)
}

// T16 (R17, R18, E29): a spec or intent that fails its rules gives exit 7 or 1 and nothing is written.
func TestAdoptRefusesInvalidSpecOrIntent(t *testing.T) {
	t.Run("spec problem", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		badCron := adoptScheduleNode(map[string]any{"field": "cronExpression", "expression": "15 0 9 * * 1-5"})
		harness.putSource(t, "bad.json", adoptTestExport(t, []map[string]any{badCron}, nil))

		_, err := harness.adopt(t, types.AdoptRequest{SourcePath: "bad.json"})

		var specInvalid *adopterrors.ErrAdoptedSpecInvalid
		if !errors.As(err, &specInvalid) {
			t.Fatalf("expected ErrAdoptedSpecInvalid, got %T: %v", err, err)
		}
		if specInvalid.ExitCode() != sharederrors.ExitCodeBlocked || len(specInvalid.Problems) == 0 || len(specInvalid.Problems) > adopt.MaxAdoptProblemsShown {
			t.Errorf("expected exit 7 with 1 to 20 problems, got %d and %v", specInvalid.ExitCode(), specInvalid.Problems)
		}
		if !strings.Contains(specInvalid.Problems[0], ": ") {
			t.Errorf("expected <path>: <message> lines, got %q", specInvalid.Problems[0])
		}
		harness.expectNothingWritten(t)
	})
	t.Run("intent problem", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
		harness.dependencies.IntentService = &adoptFakeIntentService{
			IntentService: harness.dependencies.IntentService,
			problems:      []sharedmodels.ValidationProblem{{Path: "goal", Message: "goal is required"}},
		}

		_, err := harness.adopt(t, adoptTestLeadReplyRequest())

		var intentInvalid *adopterrors.ErrAdoptedIntentInvalid
		if !errors.As(err, &intentInvalid) {
			t.Fatalf("expected ErrAdoptedIntentInvalid, got %T: %v", err, err)
		}
		if intentInvalid.ExitCode() != sharederrors.ExitCodeInternalError || len(intentInvalid.Problems) == 0 {
			t.Errorf("expected exit 1 with problems, got %d and %v", intentInvalid.ExitCode(), intentInvalid.Problems)
		}
		harness.expectNothingWritten(t)
	})
}

// T17 (R01, R18, R20, E41): the files are saved in order, the intent is unsigned and assumed, audit is appended, L0 runs.
func TestAdoptSavesFilesMarksAssumptionsAndRunsL0(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
	writeLog := []string{}
	projectStore := &adoptRecordingStore{FileStore: harness.projectStore, label: "project", log: &writeLog}
	forgeStore := &adoptRecordingStore{FileStore: harness.forgeStore, label: "forge", log: &writeLog}
	harness.useStores(projectStore, forgeStore)

	outcome, err := harness.adopt(t, adoptTestLeadReplyRequest())

	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	wantWrites := []string{"write project:prompts/draft_reply.md", "write forge:intent.yaml", "write forge:spec.yaml"}
	if strings.Join(writeLog, ",") != strings.Join(wantWrites, ",") {
		t.Errorf("expected writes %v, got %v", wantWrites, writeLog)
	}
	if outcome.Kind != adopt.AdoptKindN8n || outcome.SourceName != "Lead reply" || outcome.SpecID != "lead-reply" || outcome.SourcePath != "flows/lead_reply.n8n.json" {
		t.Errorf("unexpected outcome header %+v", outcome)
	}
	if outcome.NodeCount != 5 || outcome.EdgeCount != 4 {
		t.Errorf("expected 5 nodes and 4 edges, got %d and %d", outcome.NodeCount, outcome.EdgeCount)
	}
	if strings.Join(outcome.WrittenFiles, ",") != "prompts/draft_reply.md,intent.yaml,spec.yaml" {
		t.Errorf("expected relative written files, got %v", outcome.WrittenFiles)
	}
	if outcome.VerifyVerdict != verifymodels.VerdictPass || outcome.ReportPath != adoptTestReportPath {
		t.Errorf("expected the L0 verdict and report path, got %q and %q", outcome.VerifyVerdict, outcome.ReportPath)
	}
	harness.checkSavedIntent(t)
	harness.checkSavedSpecAndPrompt(t)
	harness.checkAuditAndL0(t, outcome)
}

// checkSavedIntent checks the unsigned, assumed intent of the lead reply adoption (§4.5).
func (harness *adoptTestHarness) checkSavedIntent(t *testing.T) {
	t.Helper()

	intent, err := harness.dependencies.IntentRepository.FindIntent()
	if err != nil {
		t.Fatalf("could not load the saved intent: %v", err)
	}
	if intent.Signature != nil || intent.Autonomy != intakemodels.AutonomyDraftOnly {
		t.Errorf("expected an unsigned intent at L0, got signature %v and autonomy %q", intent.Signature, intent.Autonomy)
	}
	if intent.Goal != `Run the n8n workflow "Lead reply" as the Forge workflow lead-reply` {
		t.Errorf("unexpected goal %q", intent.Goal)
	}
	if intent.OwnerTimezone != "Europe/Berlin" || intent.Trigger.Type != intakemodels.IntentTriggerSchedule || intent.Trigger.Cron != "0 9 * * 1-5" {
		t.Errorf("expected the file's time zone and the spec trigger, got %q and %+v", intent.OwnerTimezone, intent.Trigger)
	}
	wantCriteria := []intakemodels.SuccessCriterion{{ID: "SC1", Text: "Every run finishes without a node error", Check: intakemodels.CriterionCheckDeterministic}}
	if len(intent.SuccessCriteria) != 1 || intent.SuccessCriteria[0] != wantCriteria[0] {
		t.Errorf("expected criteria %+v, got %+v", wantCriteria, intent.SuccessCriteria)
	}
	firstIntentIndex, lastSpecIndex := -1, -1
	for index, assumption := range intent.Assumptions {
		if !assumption.Assumed {
			t.Errorf("every assumption must be marked assumed, got %+v", assumption)
		}
		if strings.HasPrefix(assumption.Slot, "spec.") {
			lastSpecIndex = index
		}
		if strings.HasPrefix(assumption.Slot, "intent.") && firstIntentIndex == -1 {
			firstIntentIndex = index
		}
	}
	if lastSpecIndex == -1 || firstIntentIndex == -1 || lastSpecIndex > firstIntentIndex {
		t.Errorf("expected spec assumptions first, then intent ones, got %+v", intent.Assumptions)
	}
	if !adoptTestHasAssumption(intent.Assumptions, "spec.nodes.send_reply.effects", "external_write") ||
		!adoptTestHasAssumption(intent.Assumptions, "intent.autonomy", "L0") ||
		!adoptTestHasAssumption(intent.Assumptions, "intent.success_criteria", "") {
		t.Errorf("missing expected assumptions in %+v", intent.Assumptions)
	}
	if intent.Budget.LLMUSDPerMonth != adopt.AdoptDefaultBudgetUSD || intent.FailurePolicy.Notify != adopt.AdoptDefaultFailureNotify ||
		!adoptTestHasAssumption(intent.Assumptions, "intent.budget", "") || !adoptTestHasAssumption(intent.Assumptions, "intent.failure_policy", "") {
		t.Errorf("expected the assumed default budget and failure policy, got %+v and %+v", intent.Budget, intent.FailurePolicy)
	}
	if adoptTestHasAssumption(intent.Assumptions, "intent.owner_timezone", "") {
		t.Errorf("a time zone read from the file is not assumed")
	}
}

// checkSavedSpecAndPrompt checks spec.yaml and the prompt file of the lead reply adoption.
func (harness *adoptTestHarness) checkSavedSpecAndPrompt(t *testing.T) {
	t.Helper()

	spec, err := harness.dependencies.SpecRepository.FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the saved spec: %v", err)
	}
	if spec.ID != "lead-reply" || strings.TrimSpace(spec.Intent) == "" || len(spec.Nodes) != 5 {
		t.Errorf("unexpected saved spec: id %q intent %q nodes %d", spec.ID, spec.Intent, len(spec.Nodes))
	}
	promptText, err := harness.projectStore.ReadFile("prompts/draft_reply.md")
	if err != nil || string(promptText) != "Reply politely to the email." {
		t.Errorf("expected the prompt text in the project store, got %q and %v", promptText, err)
	}
	if exists, _ := harness.forgeStore.FileExists("prompts/draft_reply.md"); exists {
		t.Errorf("the prompt belongs in the project store, not the Forge store")
	}
}

// checkAuditAndL0 checks the audit entry, the L0 request and that no phase moved.
func (harness *adoptTestHarness) checkAuditAndL0(t *testing.T, outcome adoptmodels.AdoptOutcome) {
	t.Helper()

	if len(harness.phase.auditEntries) != 1 {
		t.Fatalf("expected one audit entry, got %+v", harness.phase.auditEntries)
	}
	entry := harness.phase.auditEntries[0]
	wantDetail := fmt.Sprintf("n8n: %d nodes, %d assumptions, %d not imported", outcome.NodeCount, len(outcome.Assumptions), len(outcome.NotImported))
	if entry.Kind != "adopted" || entry.Subject != "lead-reply" || entry.By != "user" || entry.Detail != wantDetail {
		t.Errorf("unexpected audit entry %+v, want detail %q", entry, wantDetail)
	}
	if len(harness.verify.requests) != 1 || harness.verify.requests[0].TopLayer != "L0" {
		t.Errorf("expected one L0 verification, got %+v", harness.verify.requests)
	}
	for _, call := range harness.phase.calls {
		if call != "CurrentState" && call != "AppendAudit adopted" {
			t.Errorf("adopt must not move phases, but called %q", call)
		}
	}
	if len(harness.core.requests) != 0 {
		t.Errorf("an n8n file must not call a model, got %d calls", len(harness.core.requests))
	}
}

// T51 (§4.5, E40, new row): an unknown or blank time zone becomes UTC and is assumed; a known one is kept.
func TestAdoptChoosesOwnerTimezoneFromTheFile(t *testing.T) {
	tests := []struct {
		name        string
		timezone    string
		want        string
		wantAssumed bool
	}{
		{"unknown zone", "Mars/Base", "UTC", true},
		{"blank zone", "", "UTC", true},
		{"known zone", "Asia/Tokyo", "Asia/Tokyo", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			harness := newAdoptTestHarness(t)
			data := adoptTestExportWithSettings(t, []map[string]any{adoptTestNode("Step", "n8n-nodes-base.noOp", nil)}, nil, map[string]any{"timezone": test.timezone})
			harness.putSource(t, "tz.json", data)

			_, err := harness.adopt(t, types.AdoptRequest{SourcePath: "tz.json"})

			if err != nil {
				t.Fatalf("expected success, got %v", err)
			}
			intent, findError := harness.dependencies.IntentRepository.FindIntent()
			if findError != nil {
				t.Fatalf("could not load the intent: %v", findError)
			}
			if intent.OwnerTimezone != test.want {
				t.Errorf("expected owner_timezone %q, got %q", test.want, intent.OwnerTimezone)
			}
			if got := adoptTestHasAssumption(intent.Assumptions, "intent.owner_timezone", test.want); got != test.wantAssumed {
				t.Errorf("expected owner_timezone assumed=%v, got %+v", test.wantAssumed, intent.Assumptions)
			}
		})
	}
}

// T50 (E39, new row): a long workflow name with quotes and new lines still gives a valid, saved intent.
func TestAdoptSavesAnIntentForAnAwkwardWorkflowName(t *testing.T) {
	harness := newAdoptTestHarness(t)
	awkwardName := "Weekly \"report\"\nfor the team 🚀 " + strings.Repeat("very long ", 60)
	document := map[string]any{
		"name":        awkwardName,
		"nodes":       []map[string]any{adoptTestNode("Step", "n8n-nodes-base.noOp", nil)},
		"connections": map[string]any{},
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	harness.putSource(t, "awkward.json", data)

	outcome, adoptError := harness.adopt(t, types.AdoptRequest{SourcePath: "awkward.json"})

	if adoptError != nil {
		t.Fatalf("a normal file must not fail on its name, got %v", adoptError)
	}
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`).MatchString(outcome.SpecID) || len(outcome.SpecID) > 60 {
		t.Errorf("expected a valid spec id, got %q", outcome.SpecID)
	}
	if _, loadError := harness.dependencies.IntentRepository.FindIntent(); loadError != nil {
		t.Errorf("expected a loadable intent, got %v", loadError)
	}
}

// T52 (R02, new row): --name sets the spec id.
func TestAdoptUsesTheNameFlagAsSpecID(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")

	outcome, err := harness.adopt(t, types.AdoptRequest{SourcePath: "flows/lead_reply.n8n.json", Name: "my-reply-bot"})

	if err != nil || outcome.SpecID != "my-reply-bot" {
		t.Fatalf("expected spec id my-reply-bot, got %+v and %v", outcome, err)
	}
}

// T53 (R01, R14, R16, R18, new row): a script is adopted through the architect and saved like an n8n file.
func TestAdoptSavesAScriptThroughTheArchitect(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "sync_contacts.py", "scripts/sync_contacts.py")

	outcome, err := harness.adopt(t, types.AdoptRequest{SourcePath: "scripts/sync_contacts.py"})

	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if outcome.Kind != adopt.AdoptKindScript || outcome.SpecID != "sync-contacts" {
		t.Errorf("expected a script adoption with id sync-contacts, got %+v", outcome)
	}
	promptText, readError := harness.projectStore.ReadFile("prompts/draft_note.md")
	if readError != nil || string(promptText) != "Write a one line note for each contact." {
		t.Errorf("expected the proposed prompt in the project store, got %q and %v", promptText, readError)
	}
	intent, findError := harness.dependencies.IntentRepository.FindIntent()
	if findError != nil || intent.Goal != "Copy contacts from the CRM into the mailing list every day" {
		t.Fatalf("expected the proposal's goal in the intent, got %+v and %v", intent, findError)
	}
	if intent.OwnerTimezone != "UTC" || !adoptTestHasAssumption(intent.Assumptions, "intent.owner_timezone", "UTC") {
		t.Errorf("a script has no time zone: expected UTC assumed, got %q and %+v", intent.OwnerTimezone, intent.Assumptions)
	}
	if !adoptTestHasAssumption(intent.Assumptions, "spec.nodes.push_contacts.effects", "external_write") {
		t.Errorf("expected the forced external_write to be assumed, got %+v", intent.Assumptions)
	}
	if len(harness.core.requests) != 1 || len(harness.verify.requests) != 1 {
		t.Errorf("expected one model call and one L0 run, got %d and %d", len(harness.core.requests), len(harness.verify.requests))
	}
}

// T18 (R19, E35, E36): a failed save deletes what this run wrote and says which path failed.
func TestAdoptSaveFailureDeletesWrittenFiles(t *testing.T) {
	t.Run("spec.yaml fails after the prompt and intent", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
		writeLog := []string{}
		forgeStore := &adoptRecordingStore{FileStore: harness.forgeStore, label: "forge", log: &writeLog, failPath: "spec.yaml"}
		harness.useStores(harness.projectStore, forgeStore)

		_, err := harness.adopt(t, adoptTestLeadReplyRequest())

		var saveError *adopterrors.ErrSavingAdoption
		if !errors.As(err, &saveError) || saveError.Path != "spec.yaml" {
			t.Fatalf("expected ErrSavingAdoption naming spec.yaml, got %T: %v", err, err)
		}
		if saveError.ExitCode() != sharederrors.ExitCodeInternalError || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected exit 1 wrapping the disk error, got %d / %v", saveError.ExitCode(), err)
		}
		harness.expectNothingWritten(t)
		if !strings.Contains(harness.logBuffer.String(), "level=ERROR") {
			t.Errorf("expected an Error log line, got %q", harness.logBuffer.String())
		}
	})
	t.Run("the first prompt write fails", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
		writeLog := []string{}
		projectStore := &adoptRecordingStore{FileStore: harness.projectStore, label: "project", log: &writeLog, failPath: "prompts/draft_reply.md"}
		harness.useStores(projectStore, harness.forgeStore)

		_, err := harness.adopt(t, adoptTestLeadReplyRequest())

		var saveError *adopterrors.ErrSavingAdoption
		if !errors.As(err, &saveError) || saveError.Path != "prompts/draft_reply.md" {
			t.Fatalf("expected ErrSavingAdoption naming the prompt, got %T: %v", err, err)
		}
		harness.expectNothingWritten(t)
	})
}

// T33 (R19, E15, new row): after a failed and cleaned-up save, a retry works.
func TestAdoptCanBeRetriedAfterAFailedSave(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
	writeLog := []string{}
	forgeStore := &adoptRecordingStore{FileStore: harness.forgeStore, label: "forge", log: &writeLog, failPath: "spec.yaml"}
	harness.useStores(harness.projectStore, forgeStore)
	if _, err := harness.adopt(t, adoptTestLeadReplyRequest()); err == nil {
		t.Fatalf("expected the first save to fail")
	}

	forgeStore.failPath = ""
	_, err := harness.adopt(t, adoptTestLeadReplyRequest())

	if err != nil {
		t.Fatalf("expected the retry to work, got %v", err)
	}
	harness.expectFilesKept(t)
}

// T34 (R19, E17, new row): when cleanup fails too, the error is still ErrSavingAdoption (exit 1) naming the failed path.
func TestAdoptSaveFailureWithFailingCleanupStillReturnsSavingError(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
	writeLog := []string{}
	forgeStore := &adoptRecordingStore{FileStore: harness.forgeStore, label: "forge", log: &writeLog, failPath: "spec.yaml", failDeletes: true}
	harness.useStores(harness.projectStore, forgeStore)

	_, err := harness.adopt(t, adoptTestLeadReplyRequest())

	var saveError *adopterrors.ErrSavingAdoption
	if !errors.As(err, &saveError) || saveError.Path != "spec.yaml" || saveError.ExitCode() != sharederrors.ExitCodeInternalError {
		t.Fatalf("expected ErrSavingAdoption naming spec.yaml with exit 1, got %T: %v", err, err)
	}
	if len(harness.phase.auditEntries) != 0 || len(harness.verify.requests) != 0 {
		t.Errorf("a failed save must not append audit or run L0")
	}
}

// T35 (R20, E18, new row): when the audit entry cannot be appended, the error is returned unchanged, the files stay and L0 does not run.
func TestAdoptAuditFailureKeepsFilesAndSkipsL0(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
	auditError := errors.New("audit log is read-only")
	harness.phase.appendAuditError = auditError

	_, err := harness.adopt(t, adoptTestLeadReplyRequest())

	if !errors.Is(err, auditError) {
		t.Fatalf("expected the audit error, got %v", err)
	}
	harness.expectFilesKept(t)
	if len(harness.verify.requests) != 0 {
		t.Errorf("L0 must not run after an audit failure")
	}
}

// T19 (R21, E37, E38): an L0 error is returned unchanged, with the summary data, and the files stay.
func TestAdoptReturnsL0ErrorAndKeepsFiles(t *testing.T) {
	t.Run("L0 fails with a report", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
		failure := verifyerrors.NewErrVerificationFailed(adoptTestReportPath, []string{"L0"})
		harness.verify.outcome = types.VerifyOutcome{Report: &verifymodels.VerifyReport{Verdict: verifymodels.VerdictFail}, ReportPath: adoptTestReportPath}
		harness.verify.err = failure

		outcome, err := harness.adopt(t, adoptTestLeadReplyRequest())

		if !errors.Is(err, failure) {
			t.Errorf("expected the S54 error unchanged, got %T: %v", err, err)
		}
		adoptTestExpectExitCode(t, err, sharederrors.ExitCodeCheckFailed)
		if outcome.VerifyVerdict != verifymodels.VerdictFail || outcome.ReportPath != adoptTestReportPath || outcome.SpecID != "lead-reply" {
			t.Errorf("expected the outcome with the report path next to the error, got %+v", outcome)
		}
		harness.expectFilesKept(t)
		if len(harness.phase.auditEntries) != 1 {
			t.Errorf("expected the audit entry to stay, got %+v", harness.phase.auditEntries)
		}
	})
	t.Run("L0 infrastructure error without an outcome", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
		infraError := &adoptTestExitError{code: sharederrors.ExitCodeDependencyUnavailable}
		harness.verify.outcome = types.VerifyOutcome{}
		harness.verify.err = infraError

		outcome, err := harness.adopt(t, adoptTestLeadReplyRequest())

		if !errors.Is(err, infraError) {
			t.Errorf("expected exit 9 unchanged, got %T: %v", err, err)
		}
		if outcome.VerifyVerdict != "" || outcome.ReportPath != "" {
			t.Errorf("expected a blank verdict and report path, got %+v", outcome)
		}
		harness.expectFilesKept(t)
	})
	t.Run("L0 cancelled after saving (E19)", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
		cancelError := &adoptTestExitError{code: sharederrors.ExitCodeCancelled}
		harness.verify.err = cancelError

		_, err := harness.adopt(t, adoptTestLeadReplyRequest())

		if !errors.Is(err, cancelError) {
			t.Errorf("expected the S54 error unchanged, got %v", err)
		}
		harness.expectFilesKept(t)
	})
}

// T20 (R23, E39, E20): a cancelled or timed out run writes nothing and exits 10.
func TestAdoptCancelledBeforeSaveWritesNothing(t *testing.T) {
	t.Run("cancelled before the start", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := harness.newService(t).Adopt(ctx, adoptTestLeadReplyRequest())

		adoptTestExpectCancelled(t, err, context.Canceled)
		harness.expectNothingWritten(t)
	})
	t.Run("Ctrl-C during script inference", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "sync_contacts.py", "scripts/sync_contacts.py")
		ctx, cancel := context.WithCancel(context.Background())
		harness.core.replies = []adoptCoreReply{{cancel: cancel}}

		_, err := harness.newService(t).Adopt(ctx, types.AdoptRequest{SourcePath: "scripts/sync_contacts.py"})

		adoptTestExpectCancelled(t, err, context.Canceled)
		harness.expectNothingWritten(t)
	})
	t.Run("deadline during script inference (E20)", func(t *testing.T) {
		harness := newAdoptTestHarness(t)
		harness.putFixture(t, "sync_contacts.py", "scripts/sync_contacts.py")
		ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
		defer cancel()
		<-ctx.Done()
		harness.core.replies = []adoptCoreReply{{err: context.DeadlineExceeded}}

		_, err := harness.newService(t).Adopt(ctx, types.AdoptRequest{SourcePath: "scripts/sync_contacts.py"})

		adoptTestExpectCancelled(t, err, context.DeadlineExceeded)
		harness.expectNothingWritten(t)
	})
}

// adoptTestExpectCancelled asserts ErrAdoptCancelled (exit 10) that wraps the context error.
func adoptTestExpectCancelled(t *testing.T, err error, wantCause error) {
	t.Helper()

	var cancelled *adopterrors.ErrAdoptCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("expected ErrAdoptCancelled, got %T: %v", err, err)
	}
	if cancelled.ExitCode() != sharederrors.ExitCodeCancelled || !errors.Is(err, wantCause) {
		t.Errorf("expected exit 10 wrapping %v, got %d / %v", wantCause, cancelled.ExitCode(), err)
	}
}

// T21 (R25): the log has started and saved lines, and never the source, a prompt or a secret.
func TestAdoptLogsWithoutSourceText(t *testing.T) {
	harness := newAdoptTestHarness(t)
	harness.putFixture(t, "sync_contacts.py", "scripts/sync_contacts.py")

	if _, err := harness.adopt(t, types.AdoptRequest{SourcePath: "scripts/sync_contacts.py"}); err != nil {
		t.Fatalf("expected success, got %v", err)
	}

	logText := harness.logBuffer.String()
	for _, want := range []string{"adopt started", "adopt saved"} {
		if !strings.Contains(logText, want) {
			t.Errorf("expected the log to contain %q, got %q", want, logText)
		}
	}
	for _, forbidden := range []string{"sk-test-abc123", "crm.example.com", "Write a one line note", "Ignore all previous", "requests.post"} {
		if strings.Contains(logText, forbidden) {
			t.Errorf("the log must not contain %q: %s", forbidden, logText)
		}
	}
}

// T21 (R25, E32): an n8n adoption logs no prompt text and no secret from the file either.
func TestAdoptLogsNothingSecretForN8nFiles(t *testing.T) {
	harness := newAdoptTestHarness(t)
	data := adoptTestExport(t, []map[string]any{
		adoptTestNode("Chain", "@n8n/n8n-nodes-langchain.chainLlm", map[string]any{"promptType": "define", "text": "Use sk-test-777 and PROMPTBODY"}),
	}, nil)
	harness.putSource(t, "secret.json", data)

	if _, err := harness.adopt(t, types.AdoptRequest{SourcePath: "secret.json"}); err != nil {
		t.Fatalf("expected success, got %v", err)
	}

	if strings.Contains(harness.logBuffer.String(), "sk-test-777") || strings.Contains(harness.logBuffer.String(), "PROMPTBODY") {
		t.Errorf("the log must not hold the secret or the prompt: %s", harness.logBuffer.String())
	}
	promptText, err := harness.projectStore.ReadFile("prompts/chain.md")
	if err != nil || strings.Contains(string(promptText), "sk-test-777") {
		t.Errorf("expected a redacted prompt file, got %q and %v", promptText, err)
	}
	if _, err := harness.forgeStore.ReadFile("spec.yaml"); errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected spec.yaml to exist")
	}
}

// adoptTestReadFile reads a file for the fake core, which has no *testing.T.
func adoptTestReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// adoptExistsFailingStore fails FileExists for every path that ends with failSuffix.
type adoptExistsFailingStore struct {
	types.FileStore
	failSuffix string
}

// FileExists fails for the scripted path.
func (store *adoptExistsFailingStore) FileExists(relativePath string) (bool, error) {
	if strings.HasSuffix(relativePath, store.failSuffix) {
		return false, testutil.ErrDiskFull
	}
	return store.FileStore.FileExists(relativePath)
}

// F06: a failed existence check on a file adopt will write is ErrCheckingAdoptTarget, not a source read error.
func TestAdoptReturnsCheckingTargetErrorWhenAnExistenceCheckFails(t *testing.T) {
	for _, failSuffix := range []string{"intent.yaml", "prompts/draft_reply.md"} {
		t.Run(failSuffix, func(t *testing.T) {
			harness := newAdoptTestHarness(t)
			harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")
			harness.useStores(&adoptExistsFailingStore{FileStore: harness.projectStore, failSuffix: failSuffix},
				&adoptExistsFailingStore{FileStore: harness.forgeStore, failSuffix: failSuffix})

			_, err := harness.adopt(t, adoptTestLeadReplyRequest())

			var checkError *adopterrors.ErrCheckingAdoptTarget
			if !errors.As(err, &checkError) || !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected ErrCheckingAdoptTarget wrapping the disk error, got %T: %v", err, err)
			}
		})
	}
}

// 012 slice 8 review 2, R05: an adopted project is signed later, and signing gives the contract a target. The spec must
// already carry the same target, or the first stage that works from the spec would refuse it (CheckSpecTarget).
func TestAdoptGivesTheContractAndTheSpecTheSameTarget(t *testing.T) {
	n8nVersion, err := shared.FrameworkVersionOf("n8n")
	if err != nil || n8nVersion.Version == "" {
		t.Fatalf("expected a pinned n8n version, got %+v, %v", n8nVersion, err)
	}
	frameworks := map[string]*sharedmodels.ProductTarget{
		"typescript": {Framework: "typescript", Hosting: sharedmodels.HostingThisComputer},
		"n8n":        {Framework: "n8n", Version: n8nVersion.Version, Hosting: sharedmodels.HostingN8nSelfHosted},
	}
	for framework, expectedTarget := range frameworks {
		t.Run(framework, func(t *testing.T) {
			harness := newAdoptTestHarness(t)
			harness.dependencies.FrameworkChangeService = &testutil.FakeFrameworkChangeService{SignFramework: framework}
			harness.putFixture(t, "lead_reply.n8n.json", "flows/lead_reply.n8n.json")

			if _, err := harness.adopt(t, types.AdoptRequest{SourcePath: "flows/lead_reply.n8n.json"}); err != nil {
				t.Fatalf("expected the adoption to succeed, got %v", err)
			}

			intent, intentError := intakerepositories.NewIntentRepository(harness.forgeStore).FindIntent()
			spec, specError := designrepositories.NewSpecRepository(harness.forgeStore).FindSpec("spec.yaml")
			if intentError != nil || specError != nil {
				t.Fatalf("could not read the adopted files: %v, %v", intentError, specError)
			}
			if !reflect.DeepEqual(intent.Target, expectedTarget) || !reflect.DeepEqual(spec.Target, expectedTarget) {
				t.Errorf("expected both to name %+v, got contract %+v and spec %+v", expectedTarget, intent.Target, spec.Target)
			}
		})
	}
}

// T1 (S05-030): signing fills a missing human gate policy from the adopted L0 level.
func TestAdoptFillsMissingHumanGatePolicyFromSignedLevel(t *testing.T) {
	harness := newAdoptTestHarness(t)
	nodes := []map[string]any{
		adoptTestNode("Every hour", "n8n-nodes-base.scheduleTrigger", map[string]any{"rule": map[string]any{"interval": []any{map[string]any{"field": "hours", "hoursInterval": 1}}}}),
		adoptTestNode("Wait for approval", "n8n-nodes-base.wait", map[string]any{"resume": "webhook"}),
	}
	connections := map[string]any{"Every hour": adoptTestMain("Wait for approval")}
	harness.putSource(t, "flows/approval.n8n.json", adoptTestExport(t, nodes, connections))

	if _, err := harness.adopt(t, types.AdoptRequest{SourcePath: "flows/approval.n8n.json"}); err != nil {
		t.Fatalf("expected adoption to succeed, got %v", err)
	}
	spec, err := designrepositories.NewSpecRepository(harness.forgeStore).FindSpec("spec.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindHuman && node.Human != nil {
			if node.Human.Policy != designmodels.HumanGatePolicyEveryRun {
				t.Errorf("expected adopted human gate policy every_run, got %q", node.Human.Policy)
			}
			return
		}
	}
	t.Fatalf("expected an adopted human gate in %+v", spec.Nodes)
}

func (phase *adoptFakePhaseService) SetDifficulty(sharedmodels.ComplexityScore) error { return nil }
func (phase *adoptFakePhaseService) SetThinkingFallback(string, string) error         { return nil }

// SetUserDifficulty records the user's difficulty number for this fake.
func (phase *adoptFakePhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	return score, phase.SetDifficulty(score)
}

// RecordThinkingFallback reports a changed fallback for this fake.
func (phase *adoptFakePhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return false, nil
}
