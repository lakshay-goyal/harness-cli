package bench_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"testing"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/researcherrors"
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
	"harness_cli/internal/types"
)

// Test helpers copied from the pipeline package tests, because a test can only use helpers of its own package.

// pipelineTestProjectDirectory is the FORGE_PROJECT_DIR every pipeline test uses (spec S69 E03).
const pipelineTestProjectDirectory = "/home/a/My Weekly Posts!"

// pipelineTestGoal is the goal every `forge new` test passes.
const pipelineTestGoal = "Post a weekly summary of my blog to X"

// pipelineTestSimulationRunID is the run id the fake simulation returns.
const pipelineTestSimulationRunID = "run-20261128T090000-0a1b2c"

// pipelineStepOutcome scripts how one phase's last service call ends.
// finalStatus "" means passed; running and pending leave the phase as it is; blocked blocks it.
type pipelineStepOutcome struct {
	err           error
	finalStatus   sharedmodels.PhaseStatus
	blockedReason string
	costUSD       float64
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
		// A fake that agrees: the check service is never nil.
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{SignFramework: "typescript"},
	}
}

// record appends one call to the shared log.
func (fixture *pipelineTestFixture) record(call string) {
	fixture.calls = append(fixture.calls, call)
}

// failingCall returns the scripted error of a call, or nil.
func (fixture *pipelineTestFixture) failingCall(call string) error {
	return fixture.failingCalls[call]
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

// finishStep ends one phase the way its real service would: it adds the cost, then passes, blocks or
// leaves the phase, runs the hook and returns the scripted error.
func (fixture *pipelineTestFixture) finishStep(phase sharedmodels.ProjectPhase) error {
	fixture.t.Helper()
	outcome := fixture.outcomes[phase]
	fixture.addCost(outcome.costUSD)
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
	fixture *pipelineTestFixture
}

// Build records the call and ends the build phase as scripted.
func (service *pipelineFakeBuildService) Build(ctx context.Context) (buildmodels.BuildResult, error) {
	service.fixture.record("Build")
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

// Ask records the question and returns the scripted sign answer.
func (prompter *pipelineScriptedPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.fixture.record("Ask(" + question.ID + ")")
	prompter.questions = append(prompter.questions, question)
	if prompter.signError != nil {
		return sharedmodels.Answer{}, prompter.signError
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: prompter.signAnswer, UsedDefault: prompter.signUsedDefault}, nil
}

// pipelineNewRequest is a `forge new` request with the test goal.
func pipelineNewRequest(stopAfter sharedmodels.ProjectPhase) pipelinemodels.PipelineRequest {
	return pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: pipelineTestGoal, StopAfter: stopAfter}
}

func (service *pipelineRecordingPhaseService) SetDifficulty(sharedmodels.ComplexityScore) error {
	return nil
}
func (service *pipelineRecordingPhaseService) SetThinkingFallback(string, string) error { return nil }

// DifficultySummary is not needed by these pipeline tests.
func (service *pipelineFakeIntakeService) DifficultySummary() (string, error) { return "", nil }

// SetUserDifficulty records the user's difficulty number for this fake.
func (service *pipelineRecordingPhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	return score, service.SetDifficulty(score)
}

// RecordThinkingFallback reports a changed fallback for this fake.
func (service *pipelineRecordingPhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return false, nil
}
