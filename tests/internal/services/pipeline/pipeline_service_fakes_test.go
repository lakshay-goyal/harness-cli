package pipeline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	pipeline "harness_cli/internal/services/pipeline"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// pipelineTestProjectDirectory is the FORGE_PROJECT_DIR every pipeline test uses (spec S69 E03).
const pipelineTestProjectDirectory = "/home/a/My Weekly Posts!"

// pipelineTestProjectName is PipelineProjectName(pipelineTestProjectDirectory).
const pipelineTestProjectName = "my-weekly-posts"

// pipelineTestGoal is the goal every `forge new` test passes.
const pipelineTestGoal = "Post a weekly summary of my blog to X"

// pipelineTestSimulationRunID is the run id the fake simulation returns.
const pipelineTestSimulationRunID = "run-20261128T090000-0a1b2c"

// pipelineTestRunIDPattern is the NewLiveRunID format: run-<UTC yyyymmddThhmmss>-<6 hex>.
const pipelineTestRunIDPattern = `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`

// pipelineTestOrderedPhases are the six phases the pipeline walks, in order (spec S69 §4.1).
var pipelineTestOrderedPhases = []sharedmodels.ProjectPhase{
	sharedmodels.PhaseIntake, sharedmodels.PhaseResearch, sharedmodels.PhaseDesign,
	sharedmodels.PhaseBuild, sharedmodels.PhaseVerify, sharedmodels.PhaseSimulate,
}

// pipelineStepOutcome scripts how one phase's last service call ends.
// finalStatus "" means passed; running and pending leave the phase as it is; blocked blocks it.
type pipelineStepOutcome struct {
	err           error
	finalStatus   sharedmodels.PhaseStatus
	blockedReason string
	costUSD       float64
	hasUnknownRun bool // the step ran a model call with an unknown cost and no counted token
	codexTokens   int  // the tokens of one Codex call the step made; 0 = no call
	afterStep     func()
}

// pipelineTestFixture holds the real project and phase services on one memory store, and one fake per step
// service. Every fake writes its calls into the shared calls log and moves the phase on the real phase service.
type pipelineTestFixture struct {
	t                    *testing.T
	store                types.FileStore
	projectFileStore     *storage.MemoryFileStore
	gitRunner            *testutil.FakeGitRunner
	projectRepository    types.ProjectRepository
	realProjectService   types.ProjectService
	realPhaseService     types.PhaseService
	projectService       *pipelineRecordingProjectService
	phaseService         *pipelineRecordingPhaseService
	intentService        *pipelineFakeIntentService
	intakeService        *pipelineFakeIntakeService
	researchFacetService *pipelineFakeResearchFacetService
	researchRepository   *pipelineFakeResearchRepository
	quoteVerifierService *pipelineFakeQuoteVerifierService
	gapService           *pipelineFakeGapService
	designService        *pipelineFakeDesignService
	buildService         *pipelineFakeBuildService
	fixLoopService       *pipelineFakeFixLoopService
	simulationService    *pipelineFakeSimulationService
	acceptanceService    *pipelineFakeAcceptanceService
	prompter             *pipelineScriptedPrompter
	sink                 *testutil.RecordingEventSink
	eventLog             *testutil.RecordingEventSink
	logOutput            *bytes.Buffer
	randomSource         *bytes.Reader
	calls                []string
	failingCalls         map[string]error
	outcomes             map[sharedmodels.ProjectPhase]pipelineStepOutcome
}

// newPipelineTestFixture builds a fixture with no project, no intent and every step scripted to pass.
func newPipelineTestFixture(t *testing.T) *pipelineTestFixture {
	t.Helper()
	store := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	gitRunner := &testutil.FakeGitRunner{InsideRepository: true}
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(projectFileStore), types.ForgeIndexSettings{}, testutil.DiscardLogger())
	projectRepository := sharedrepositories.NewProjectRepository(store)
	auditRepository := sharedrepositories.NewAuditRepository(store)
	fixture := &pipelineTestFixture{
		t:                 t,
		store:             store,
		projectFileStore:  projectFileStore,
		gitRunner:         gitRunner,
		projectRepository: projectRepository,
		realProjectService: shared.NewProjectService(projectRepository, forgeIndexService, gitRunner, "/test/project",
			testutil.DiscardLogger(), testutil.FixedClock()),
		realPhaseService: shared.NewPhaseService(projectRepository, auditRepository, testutil.DiscardLogger(), testutil.FixedClock()),
		sink:             &testutil.RecordingEventSink{},
		eventLog:         &testutil.RecordingEventSink{},
		logOutput:        &bytes.Buffer{},
		randomSource:     bytes.NewReader(bytes.Repeat([]byte{0x0a, 0x1b, 0x2c}, 64)),
		failingCalls:     map[string]error{},
		outcomes:         map[sharedmodels.ProjectPhase]pipelineStepOutcome{},
	}
	fixture.projectService = &pipelineRecordingProjectService{fixture: fixture}
	fixture.phaseService = &pipelineRecordingPhaseService{fixture: fixture}
	fixture.intentService = &pipelineFakeIntentService{fixture: fixture}
	fixture.intakeService = &pipelineFakeIntakeService{fixture: fixture}
	fixture.researchFacetService = &pipelineFakeResearchFacetService{fixture: fixture, claims: []researchmodels.Claim{pipelineTestClaim("C1", "")}}
	fixture.researchRepository = &pipelineFakeResearchRepository{fixture: fixture}
	fixture.quoteVerifierService = &pipelineFakeQuoteVerifierService{fixture: fixture}
	fixture.gapService = &pipelineFakeGapService{fixture: fixture}
	fixture.designService = &pipelineFakeDesignService{fixture: fixture}
	fixture.buildService = &pipelineFakeBuildService{fixture: fixture}
	fixture.fixLoopService = &pipelineFakeFixLoopService{fixture: fixture}
	fixture.simulationService = &pipelineFakeSimulationService{fixture: fixture}
	fixture.acceptanceService = &pipelineFakeAcceptanceService{fixture: fixture}
	fixture.prompter = &pipelineScriptedPrompter{fixture: fixture, signAnswer: []string{sharedmodels.ConfirmAnswerYes}}
	return fixture
}

// dependencies returns the PipelineDependencies built from the fixture's fakes.
func (fixture *pipelineTestFixture) dependencies() types.PipelineDependencies {
	return types.PipelineDependencies{
		ProjectService:       fixture.projectService,
		PhaseService:         fixture.phaseService,
		IntentService:        fixture.intentService,
		IntakeService:        fixture.intakeService,
		ResearchFacetService: fixture.researchFacetService,
		ResearchRepository:   fixture.researchRepository,
		QuoteVerifierService: fixture.quoteVerifierService,
		GapService:           fixture.gapService,
		DesignService:        fixture.designService,
		BuildService:         fixture.buildService,
		FixLoopService:       fixture.fixLoopService,
		SimulationService:    fixture.simulationService,
		AcceptanceService:    fixture.acceptanceService,
		EventLog:             fixture.eventLog,
		Logger:               slog.New(slog.NewTextHandler(fixture.logOutput, nil)),
		Clock:                testutil.FixedClock(),
		RandomSource:         fixture.randomSource,
		// A fake that agrees; pipeline_framework_test.go swaps in one that does not.
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{SignFramework: "typescript"},
	}
}

// newService builds the pipeline under test on the fixture.
func (fixture *pipelineTestFixture) newService() types.PipelineService {
	return pipeline.NewPipelineService(fixture.dependencies(), types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})
}

// record appends one call to the shared log.
func (fixture *pipelineTestFixture) record(call string) {
	fixture.calls = append(fixture.calls, call)
}

// failingCall returns the scripted error of a call, or nil.
func (fixture *pipelineTestFixture) failingCall(call string) error {
	return fixture.failingCalls[call]
}

// initProject creates the project with the real service, as `forge init` does.
func (fixture *pipelineTestFixture) initProject() {
	fixture.t.Helper()
	request := requests.InitProjectRequest{Name: pipelineTestProjectName, Goal: "post to X"}
	if _, err := fixture.realProjectService.InitProject(context.Background(), request); err != nil {
		fixture.t.Fatalf("could not create the test project: %v", err)
	}
}

// saveStatuses creates the project when needed and saves the given phase statuses (a hand edit of state.json).
func (fixture *pipelineTestFixture) saveStatuses(statuses map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus) {
	fixture.t.Helper()
	exists, err := fixture.projectRepository.ProjectStateExists()
	if err != nil {
		fixture.t.Fatalf("could not check the test project: %v", err)
	}
	if !exists {
		fixture.initProject()
	}
	state, err := fixture.projectRepository.FindProjectState()
	if err != nil {
		fixture.t.Fatalf("could not load the test project: %v", err)
	}
	for phase, status := range statuses {
		record := state.Phases[phase]
		record.Status = status
		if status == sharedmodels.PhaseStatusBlocked {
			record.BlockedReason = "hand-blocked for the test"
		}
		state.Phases[phase] = record
	}
	if err := fixture.projectRepository.SaveProjectState(state); err != nil {
		fixture.t.Fatalf("could not save the test project: %v", err)
	}
}

// pipelinePassedUpTo returns statuses where every phase up to and including lastPassed has passed.
func pipelinePassedUpTo(lastPassed sharedmodels.ProjectPhase) map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus {
	statuses := map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{}
	for _, phase := range pipelineTestOrderedPhases {
		statuses[phase] = sharedmodels.PhaseStatusPassed
		if phase == lastPassed {
			return statuses
		}
	}
	return statuses
}

// state loads the saved project state, failing the test on an error.
func (fixture *pipelineTestFixture) state() *sharedmodels.ProjectState {
	fixture.t.Helper()
	state, err := fixture.realPhaseService.CurrentState()
	if err != nil {
		fixture.t.Fatalf("could not load the project state: %v", err)
	}
	return state
}

// phaseStatus returns the saved status of one phase.
func (fixture *pipelineTestFixture) phaseStatus(phase sharedmodels.ProjectPhase) sharedmodels.PhaseStatus {
	fixture.t.Helper()
	return fixture.state().Phases[phase].Status
}

// projectExists reports whether state.json was written.
func (fixture *pipelineTestFixture) projectExists() bool {
	fixture.t.Helper()
	exists, err := fixture.projectRepository.ProjectStateExists()
	if err != nil {
		fixture.t.Fatalf("could not check the project: %v", err)
	}
	return exists
}

// finishStep ends one phase the way its real service would: it adds the cost, then passes, blocks or
// leaves the phase, runs the hook and returns the scripted error.
func (fixture *pipelineTestFixture) finishStep(phase sharedmodels.ProjectPhase) error {
	fixture.t.Helper()
	outcome := fixture.outcomes[phase]
	fixture.addCost(outcome.costUSD)
	if outcome.codexTokens > 0 {
		if err := fixture.realPhaseService.AddCodexUsage(outcome.codexTokens); err != nil {
			fixture.t.Fatal(err)
		}
	}
	if outcome.hasUnknownRun {
		if err := fixture.realPhaseService.AddUnknownCostTokens(0); err != nil {
			fixture.t.Fatalf("could not add the unknown cost: %v", err)
		}
	}
	if outcome.finalStatus != sharedmodels.PhaseStatusPending {
		fixture.startPhase(phase)
	}
	switch outcome.finalStatus {
	case "", sharedmodels.PhaseStatusPassed:
		fixture.passRunningPhase(phase)
	case sharedmodels.PhaseStatusBlocked:
		fixture.blockRunningPhase(phase, outcome.blockedReason)
	case sharedmodels.PhaseStatusPending, sharedmodels.PhaseStatusRunning, sharedmodels.PhaseStatusStale:
		// These statuses leave the phase exactly as startPhase left it.
	}
	if outcome.afterStep != nil {
		outcome.afterStep()
	}
	return outcome.err
}

// addCost adds to build_cost_usd, as the S07 event log does for every model call.
func (fixture *pipelineTestFixture) addCost(costUSD float64) {
	fixture.t.Helper()
	if costUSD == 0 {
		return
	}
	if err := fixture.realPhaseService.AddBuildCost(costUSD, false); err != nil {
		fixture.t.Fatalf("could not add the build cost: %v", err)
	}
}

// startPhase starts (or resumes) a phase on the real phase service.
func (fixture *pipelineTestFixture) startPhase(phase sharedmodels.ProjectPhase) {
	fixture.t.Helper()
	if err := fixture.realPhaseService.StartPhase(phase); err != nil {
		fixture.t.Fatalf("fake could not start phase %s: %v", phase, err)
	}
}

// passRunningPhase approves the phase's gate and completes it.
func (fixture *pipelineTestFixture) passRunningPhase(phase sharedmodels.ProjectPhase) {
	fixture.t.Helper()
	gate := sharedmodels.GateRecord{Gate: pipelineGateOf(phase), Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
	if err := fixture.realPhaseService.RecordGate(gate); err != nil {
		fixture.t.Fatalf("fake could not record the gate of %s: %v", phase, err)
	}
	if err := fixture.realPhaseService.CompletePhase(phase); err != nil {
		fixture.t.Fatalf("fake could not complete phase %s: %v", phase, err)
	}
}

// blockRunningPhase blocks a running phase with a reason.
func (fixture *pipelineTestFixture) blockRunningPhase(phase sharedmodels.ProjectPhase, reason string) {
	fixture.t.Helper()
	if reason == "" {
		reason = "blocked by the test"
	}
	if err := fixture.realPhaseService.BlockPhase(phase, reason); err != nil {
		fixture.t.Fatalf("fake could not block phase %s: %v", phase, err)
	}
}

// pipelineGateOf returns the gate of a phase from the S03 table.
func pipelineGateOf(phase sharedmodels.ProjectPhase) sharedmodels.GateName {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == phase {
			return phaseGate.Gate
		}
	}
	return ""
}

// pipelineTestClaim returns a claim with the given status ("" = blank).
func pipelineTestClaim(identifier string, status string) researchmodels.Claim {
	claim := testutil.NewTestClaim(identifier, "platform", "must")
	claim.Status = status
	return claim
}

// pipelineSignedIntent returns the job-search intent with a signature.
func pipelineSignedIntent() *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Signature = &intakemodels.IntentSignature{SignedBy: requests.DefaultSignerName, SignedAt: testutil.FixedTime, ContentHash: "sha256:test"}
	return intent
}

// pipelineRecordingProjectService records InitProject and can fail it; everything else is the real service.
type pipelineRecordingProjectService struct {
	fixture      *pipelineTestFixture
	initError    error
	initRequests []requests.InitProjectRequest
	initContexts []context.Context
}

// InitProject records the request, then fails or creates the project with the real service.
func (service *pipelineRecordingProjectService) InitProject(ctx context.Context, request requests.InitProjectRequest) (sharedmodels.ProjectInitOutcome, error) {
	service.fixture.record("InitProject")
	service.initRequests = append(service.initRequests, request)
	service.initContexts = append(service.initContexts, ctx)
	if service.initError != nil {
		return sharedmodels.ProjectInitOutcome{}, service.initError
	}
	return service.fixture.realProjectService.InitProject(ctx, request)
}

// GetProjectStatus returns the real saved project.
func (service *pipelineRecordingProjectService) GetProjectStatus() (*sharedmodels.ProjectState, error) {
	return service.fixture.realProjectService.GetProjectStatus()
}

// pipelineRecordingPhaseService wraps the real phase service. It records every call the pipeline makes
// except CurrentState, and can fail or edit CurrentState.
type pipelineRecordingPhaseService struct {
	fixture          *pipelineTestFixture
	stateError       error
	stateErrorOnRead int // 0 = every read returns stateError; N > 0 = only read number N fails
	returnNil        bool
	editState        func(state *sharedmodels.ProjectState)
	currentReads     int
}

// CurrentState returns the real state, or the scripted error, nil state or edited state.
func (service *pipelineRecordingPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	service.currentReads++
	failsThisRead := service.stateErrorOnRead == 0 || service.stateErrorOnRead == service.currentReads
	if service.stateError != nil && failsThisRead {
		return nil, service.stateError
	}
	if service.returnNil {
		return nil, nil
	}
	state, err := service.fixture.realPhaseService.CurrentState()
	if err != nil || service.editState == nil {
		return state, err
	}
	service.editState(state)
	return state, nil
}

// StartPhase records the call and starts the phase on the real service.
func (service *pipelineRecordingPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	service.fixture.record("StartPhase(" + string(phase) + ")")
	if err := service.fixture.failingCall("StartPhase(" + string(phase) + ")"); err != nil {
		return err
	}
	return service.fixture.realPhaseService.StartPhase(phase)
}

// RecordGate records the call; the pipeline must never decide a gate itself (D01).
func (service *pipelineRecordingPhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	service.fixture.record("RecordGate(" + string(gate.Gate) + ")")
	return service.fixture.realPhaseService.RecordGate(gate)
}

// CompletePhase records the call; the pipeline must never complete a phase itself (D01).
func (service *pipelineRecordingPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	service.fixture.record("CompletePhase(" + string(phase) + ")")
	return service.fixture.realPhaseService.CompletePhase(phase)
}

// BlockPhase records the call; the pipeline must never block a phase itself (D01).
func (service *pipelineRecordingPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	service.fixture.record("BlockPhase(" + string(phase) + ")")
	return service.fixture.realPhaseService.BlockPhase(phase, reason)
}

// AddBuildCost records the call; the pipeline keeps no cost bookkeeping of its own (D07).
func (service *pipelineRecordingPhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	service.fixture.record("AddBuildCost")
	return service.fixture.realPhaseService.AddBuildCost(costUSD, isEstimate)
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (service *pipelineRecordingPhaseService) AddUnknownCostTokens(tokens int) error {
	service.fixture.record("AddUnknownCostTokens")
	return service.fixture.realPhaseService.AddUnknownCostTokens(tokens)
}

// AddCodexUsage is the same for one Codex call.
func (service *pipelineRecordingPhaseService) AddCodexUsage(tokens int) error {
	service.fixture.record("AddCodexUsage")
	return service.fixture.realPhaseService.AddCodexUsage(tokens)
}

// ContinuePhase changes nothing, like the real one.
func (*pipelineRecordingPhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (service *pipelineRecordingPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.BlockPhase(phase, reason)
}

// AppendAudit passes through to the real service.
func (service *pipelineRecordingPhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	return service.fixture.realPhaseService.AppendAudit(entry)
}

// ListAudit passes through to the real service.
func (service *pipelineRecordingPhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	return service.fixture.realPhaseService.ListAudit()
}

// pipelineFakeIntentService holds the saved intent in memory (nil = no intent.yaml).
type pipelineFakeIntentService struct {
	types.IntentService
	fixture *pipelineTestFixture
	intent  *intakemodels.IntentContract
}

// GetIntent records the call and returns the intent or S04's ErrIntentNotFound.
func (service *pipelineFakeIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	service.fixture.record("GetIntent")
	if err := service.fixture.failingCall("GetIntent"); err != nil {
		return nil, err
	}
	if service.intent == nil {
		return nil, intakeerrors.NewErrIntentNotFound(".forge/intent.yaml")
	}
	return service.intent, nil
}

// pipelineFakeIntakeService interviews (saves a draft and starts intake) and signs (passes intake).
type pipelineFakeIntakeService struct {
	fixture        *pipelineTestFixture
	intakeRequests []requests.IntakeRequest
	signRequests   []requests.SignIntentRequest
	draft          *intakemodels.IntentContract
}

// RunIntake records the request, starts intake and saves an unsigned draft.
func (service *pipelineFakeIntakeService) RunIntake(ctx context.Context, request requests.IntakeRequest, prompter types.Prompter) (*intakemodels.IntentContract, error) {
	service.fixture.record("RunIntake")
	service.intakeRequests = append(service.intakeRequests, request)
	if err := service.fixture.failingCall("RunIntake"); err != nil {
		return nil, err
	}
	service.fixture.startPhase(sharedmodels.PhaseIntake)
	draft := service.draft
	if draft == nil {
		draft = testutil.NewJobSearchIntent()
	}
	service.fixture.intentService.intent = draft
	return draft, nil
}

// SignIntent records the request, then ends the intake phase as scripted.
func (service *pipelineFakeIntakeService) SignIntent(ctx context.Context, request requests.SignIntentRequest) (*intakemodels.IntentContract, error) {
	service.fixture.record("SignIntent")
	service.signRequests = append(service.signRequests, request)
	if err := service.fixture.finishStep(sharedmodels.PhaseIntake); err != nil {
		return nil, err
	}
	signed := pipelineSignedIntent()
	service.fixture.intentService.intent = signed
	return signed, nil
}

// pipelineFakeResearchFacetService saves the scripted claims as this run's facet output.
type pipelineFakeResearchFacetService struct {
	fixture        *pipelineTestFixture
	claims         []researchmodels.Claim
	intentsGiven   []*intakemodels.IntentContract
	resetCallCount int
}

// RunFacets records the call and stores the scripted claims in the fake repository.
func (service *pipelineFakeResearchFacetService) RunFacets(ctx context.Context, intent *intakemodels.IntentContract) ([]researchmodels.Claim, error) {
	service.fixture.record("RunFacets")
	service.intentsGiven = append(service.intentsGiven, intent)
	if err := service.fixture.failingCall("RunFacets"); err != nil {
		return nil, err
	}
	service.fixture.researchRepository.claims = service.claims
	return service.claims, nil
}

// ResetFacets records the call and forgets every claim.
func (service *pipelineFakeResearchFacetService) ResetFacets() error {
	service.fixture.record("ResetFacets")
	service.resetCallCount++
	if err := service.fixture.failingCall("ResetFacets"); err != nil {
		return err
	}
	service.fixture.researchRepository.claims = nil
	return nil
}

// pipelineFakeResearchRepository keeps claims in memory; only FindClaims is used by the pipeline.
type pipelineFakeResearchRepository struct {
	types.ResearchRepository
	fixture *pipelineTestFixture
	claims  []researchmodels.Claim
}

// FindClaims records the call and returns the stored claims or the scripted error.
func (repository *pipelineFakeResearchRepository) FindClaims() ([]researchmodels.Claim, error) {
	repository.fixture.record("FindClaims")
	if err := repository.fixture.failingCall("FindClaims"); err != nil {
		return nil, err
	}
	return repository.claims, nil
}

// pipelineFakeQuoteVerifierService records which claims were sent to it.
type pipelineFakeQuoteVerifierService struct {
	types.QuoteVerifierService
	fixture    *pipelineTestFixture
	claimsSent [][]researchmodels.Claim
}

// VerifyClaims records the claims and marks them verified.
func (service *pipelineFakeQuoteVerifierService) VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error) {
	service.fixture.record("VerifyClaims")
	service.claimsSent = append(service.claimsSent, claims)
	if err := service.fixture.failingCall("VerifyClaims"); err != nil {
		return nil, err
	}
	checked := make([]researchmodels.Claim, len(claims))
	for index, claim := range claims {
		claim.Status = researchmodels.ClaimStatusVerified
		checked[index] = claim
	}
	return checked, nil
}

// pipelineFakeGapService analyses (records refresh) and decides (ends the research phase as scripted).
type pipelineFakeGapService struct {
	types.GapService
	fixture                  *pipelineTestFixture
	passResearchBeforeDecide bool
	decidePrompters          []types.Prompter
}

// LoadOrAnalyzeGaps records the refresh flag; it can pass research early (spec S69 E33).
func (service *pipelineFakeGapService) LoadOrAnalyzeGaps(ctx context.Context, refresh bool) (types.GapAnalysis, error) {
	service.fixture.record(fmt.Sprintf("LoadOrAnalyzeGaps(%t)", refresh))
	if err := service.fixture.failingCall("LoadOrAnalyzeGaps"); err != nil {
		return types.GapAnalysis{}, err
	}
	if service.passResearchBeforeDecide {
		service.fixture.passRunningPhase(sharedmodels.PhaseResearch)
	}
	return types.GapAnalysis{}, nil
}

// DecideGaps records the call and ends the research phase as scripted.
func (service *pipelineFakeGapService) DecideGaps(prompter types.Prompter) error {
	service.fixture.record("DecideGaps")
	service.decidePrompters = append(service.decidePrompters, prompter)
	if service.fixture.phaseStatus(sharedmodels.PhaseResearch) == sharedmodels.PhaseStatusPassed {
		return researcherrors.NewErrGapsAlreadyDecided()
	}
	return service.fixture.finishStep(sharedmodels.PhaseResearch)
}

// pipelineFakeDesignService proposes and picks in one call, as S38 RunDesign does with a prompter.
type pipelineFakeDesignService struct {
	types.DesignService
	fixture   *pipelineTestFixture
	prompters []types.Prompter
}

// RunDesign records the variant count and ends the design phase as scripted.
func (service *pipelineFakeDesignService) RunDesign(ctx context.Context, count int, prompter types.Prompter) (designmodels.DesignOutcome, error) {
	service.fixture.record(fmt.Sprintf("RunDesign(%d)", count))
	service.prompters = append(service.prompters, prompter)
	return designmodels.DesignOutcome{}, service.fixture.finishStep(sharedmodels.PhaseDesign)
}

// pipelineFakeBuildService ends the build phase as scripted.
type pipelineFakeBuildService struct {
	fixture     *pipelineTestFixture
	notRunError error // what a build that was not run returns
}

// Build records the call and ends the build phase as scripted.
func (service *pipelineFakeBuildService) Build(ctx context.Context) (buildmodels.BuildResult, error) {
	service.fixture.record("Build")
	if service.notRunError != nil {
		return buildmodels.BuildResult{Export: buildmodels.FrameworkExport{BuiltNotRun: true}}, service.notRunError
	}
	return buildmodels.BuildResult{}, service.fixture.finishStep(sharedmodels.PhaseBuild)
}

// pipelineFakeFixLoopService ends the verify phase as scripted.
type pipelineFakeFixLoopService struct {
	types.FixLoopService
	fixture  *pipelineTestFixture
	requests []requests.VerifyRequest
}

// VerifyUntilGreen records the request and ends the verify phase as scripted.
func (service *pipelineFakeFixLoopService) VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, *verifymodels.BlockedReport, error) {
	service.fixture.record("VerifyUntilGreen")
	service.requests = append(service.requests, request)
	return nil, nil, service.fixture.finishStep(sharedmodels.PhaseVerify)
}

// pipelineFakeSimulationService starts the simulate phase and returns a fixed run.
type pipelineFakeSimulationService struct {
	types.SimulationService
	fixture  *pipelineTestFixture
	requests []requests.SimulateRequest
}

// SimulatePhase records the request, then fails or starts simulate and returns the run.
func (service *pipelineFakeSimulationService) SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	service.fixture.record("SimulatePhase")
	service.requests = append(service.requests, request)
	if err := service.fixture.failingCall("SimulatePhase"); err != nil {
		return nil, err
	}
	service.fixture.startPhase(sharedmodels.PhaseSimulate)
	return &verifymodels.SimulationRun{RunID: pipelineTestSimulationRunID, Window: request.Window, Seed: request.Seed, Faults: request.Faults}, nil
}

// pipelineFakeAcceptanceService ends the simulate phase as scripted.
type pipelineFakeAcceptanceService struct {
	fixture *pipelineTestFixture
}

// CollectAcceptance records the run id and ends the simulate phase as scripted.
func (service *pipelineFakeAcceptanceService) CollectAcceptance(ctx context.Context, simulationRunID string, prompter types.Prompter) (verifymodels.AcceptanceResult, error) {
	service.fixture.record("CollectAcceptance(" + simulationRunID + ")")
	return verifymodels.AcceptanceResult{}, service.fixture.finishStep(sharedmodels.PhaseSimulate)
}

// pipelineScriptedPrompter answers the sign question with signAnswer (or signError) and records every question.
type pipelineScriptedPrompter struct {
	fixture         *pipelineTestFixture
	signAnswer      []string
	signUsedDefault bool
	signError       error
	questions       []sharedmodels.Question
}

// AsksPerson says the scripted answers stand for a person at the terminal.
func (prompter *pipelineScriptedPrompter) AsksPerson() bool { return true }

// pipelineAnswersFilePrompter hides who answers, like an answers file: its yes is no person's yes.
type pipelineAnswersFilePrompter struct {
	types.Prompter
}

// Ask records the question and returns the scripted sign answer.
func (prompter *pipelineScriptedPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.fixture.record("Ask(" + question.ID + ")")
	prompter.questions = append(prompter.questions, question)
	if prompter.signError != nil {
		return sharedmodels.Answer{}, prompter.signError
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: prompter.signAnswer, UsedDefault: prompter.signUsedDefault}, nil
}

// pipelineAlwaysFailingSink fails every Emit and counts the calls.
type pipelineAlwaysFailingSink struct {
	calls int
}

// Emit always fails with ErrDiskFull.
func (sink *pipelineAlwaysFailingSink) Emit(event types.Event) error {
	sink.calls++
	return testutil.ErrDiskFull
}

// pipelineFailingRandomSource fails every read.
type pipelineFailingRandomSource struct{}

// Read always fails.
func (pipelineFailingRandomSource) Read([]byte) (int, error) {
	return 0, errors.New("random source unavailable")
}

// pipelineStepRecord is one decoded pipeline event.
type pipelineStepRecord struct {
	eventType string
	data      pipelinemodels.PipelineStepData
}

// pipelineDecodeEvents decodes every pipeline_step and pipeline_finished event; other types are kept with empty data.
func pipelineDecodeEvents(t *testing.T, events []types.Event) []pipelineStepRecord {
	t.Helper()
	records := []pipelineStepRecord{}
	for _, event := range events {
		record := pipelineStepRecord{eventType: event.Type}
		if event.Type == pipelinemodels.PipelineEventTypeStep || event.Type == pipelinemodels.PipelineEventTypeFinished {
			if err := json.Unmarshal(event.Data, &record.data); err != nil {
				t.Fatalf("could not decode %s data %s: %v", event.Type, event.Data, err)
			}
		}
		records = append(records, record)
	}
	return records
}

// pipelineStepEvents returns only the decoded pipeline_step events.
func pipelineStepEvents(t *testing.T, events []types.Event) []pipelinemodels.PipelineStepData {
	t.Helper()
	steps := []pipelinemodels.PipelineStepData{}
	for _, record := range pipelineDecodeEvents(t, events) {
		if record.eventType == pipelinemodels.PipelineEventTypeStep {
			steps = append(steps, record.data)
		}
	}
	return steps
}

// pipelineFinishedEvents returns only the decoded pipeline_finished events.
func pipelineFinishedEvents(t *testing.T, events []types.Event) []pipelinemodels.PipelineStepData {
	t.Helper()
	finished := []pipelinemodels.PipelineStepData{}
	for _, record := range pipelineDecodeEvents(t, events) {
		if record.eventType == pipelinemodels.PipelineEventTypeFinished {
			finished = append(finished, record.data)
		}
	}
	return finished
}

// pipelineFindStep returns the first pipeline_step event of a phase with a status.
func pipelineFindStep(steps []pipelinemodels.PipelineStepData, phase sharedmodels.ProjectPhase, status pipelinemodels.PipelineStepStatus) (pipelinemodels.PipelineStepData, bool) {
	for _, step := range steps {
		if step.Phase == string(phase) && step.Status == string(status) {
			return step, true
		}
	}
	return pipelinemodels.PipelineStepData{}, false
}

// pipelineHasStartedStep reports whether any pipeline_step started event names the phase.
func pipelineHasStartedStep(steps []pipelinemodels.PipelineStepData, phase sharedmodels.ProjectPhase) bool {
	_, found := pipelineFindStep(steps, phase, pipelinemodels.PipelineStepStatusStarted)
	return found
}

// pipelineCallIndex returns the index of the first call, or -1.
func pipelineCallIndex(calls []string, call string) int {
	for index, recorded := range calls {
		if recorded == call {
			return index
		}
	}
	return -1
}

// pipelineCallsContain reports whether the call log holds the call.
func pipelineCallsContain(calls []string, call string) bool {
	return pipelineCallIndex(calls, call) >= 0
}

// pipelineCallsWithPrefix returns every call that starts with the prefix.
func pipelineCallsWithPrefix(calls []string, prefix string) []string {
	matching := []string{}
	for _, call := range calls {
		if strings.HasPrefix(call, prefix) {
			matching = append(matching, call)
		}
	}
	return matching
}

// pipelineAssertExitCode checks the exit code and error code of an error.
func pipelineAssertExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error with exit code %d, got nil", expectedExitCode)
	}
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, exitCode, err)
	}
}

// pipelineAlmostEqual compares two dollar amounts to a tenth of a cent.
func pipelineAlmostEqual(left float64, right float64) bool {
	difference := left - right
	if difference < 0 {
		difference = -difference
	}
	return difference < 0.0001
}

func (service *pipelineRecordingPhaseService) SetDifficulty(score sharedmodels.ComplexityScore) error {
	return service.fixture.realPhaseService.SetDifficulty(score)
}
func (service *pipelineRecordingPhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	return service.fixture.realPhaseService.SetUserDifficulty(number)
}
func (service *pipelineRecordingPhaseService) SetThinkingFallback(model string, level string) error {
	return service.fixture.realPhaseService.SetThinkingFallback(model, level)
}
func (service *pipelineRecordingPhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return service.fixture.realPhaseService.RecordThinkingFallback(model, level)
}

// DifficultySummary is not needed by these pipeline tests.
func (service *pipelineFakeIntakeService) DifficultySummary() (string, error) { return "", nil }
