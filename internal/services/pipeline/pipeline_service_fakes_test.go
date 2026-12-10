package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/services/verify"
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
var pipelineTestOrderedPhases = []models.ProjectPhase{
	models.PhaseIntake, models.PhaseResearch, models.PhaseDesign,
	models.PhaseBuild, models.PhaseVerify, models.PhaseSimulate,
}

// pipelineStepOutcome scripts how one phase's last service call ends.
// finalStatus "" means passed; running and pending leave the phase as it is; blocked blocks it.
type pipelineStepOutcome struct {
	err           error
	finalStatus   models.PhaseStatus
	blockedReason string
	costUSD       float64
	afterStep     func()
}

// pipelineTestFixture holds the real project and phase services on one memory store, and one fake per step
// service. Every fake writes its calls into the shared calls log and moves the phase on the real phase service.
type pipelineTestFixture struct {
	t                    *testing.T
	store                storage.FileStore
	projectRepository    sharedrepositories.ProjectRepository
	realProjectService   shared.ProjectService
	realPhaseService     shared.PhaseService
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
	outcomes             map[models.ProjectPhase]pipelineStepOutcome
}

// newPipelineTestFixture builds a fixture with no project, no intent and every step scripted to pass.
func newPipelineTestFixture(t *testing.T) *pipelineTestFixture {
	t.Helper()
	store := storage.NewMemoryFileStore()
	projectRepository := sharedrepositories.NewProjectRepository(store)
	auditRepository := sharedrepositories.NewAuditRepository(store)
	fixture := &pipelineTestFixture{
		t:                  t,
		store:              store,
		projectRepository:  projectRepository,
		realProjectService: shared.NewProjectService(projectRepository, testutil.DiscardLogger(), testutil.FixedClock()),
		realPhaseService:   shared.NewPhaseService(projectRepository, auditRepository, testutil.DiscardLogger(), testutil.FixedClock()),
		sink:               &testutil.RecordingEventSink{},
		eventLog:           &testutil.RecordingEventSink{},
		logOutput:          &bytes.Buffer{},
		randomSource:       bytes.NewReader(bytes.Repeat([]byte{0x0a, 0x1b, 0x2c}, 64)),
		failingCalls:       map[string]error{},
		outcomes:           map[models.ProjectPhase]pipelineStepOutcome{},
	}
	fixture.projectService = &pipelineRecordingProjectService{fixture: fixture}
	fixture.phaseService = &pipelineRecordingPhaseService{fixture: fixture}
	fixture.intentService = &pipelineFakeIntentService{fixture: fixture}
	fixture.intakeService = &pipelineFakeIntakeService{fixture: fixture}
	fixture.researchFacetService = &pipelineFakeResearchFacetService{fixture: fixture, claims: []models.Claim{pipelineTestClaim("C1", "")}}
	fixture.researchRepository = &pipelineFakeResearchRepository{fixture: fixture}
	fixture.quoteVerifierService = &pipelineFakeQuoteVerifierService{fixture: fixture}
	fixture.gapService = &pipelineFakeGapService{fixture: fixture}
	fixture.designService = &pipelineFakeDesignService{fixture: fixture}
	fixture.buildService = &pipelineFakeBuildService{fixture: fixture}
	fixture.fixLoopService = &pipelineFakeFixLoopService{fixture: fixture}
	fixture.simulationService = &pipelineFakeSimulationService{fixture: fixture}
	fixture.acceptanceService = &pipelineFakeAcceptanceService{fixture: fixture}
	fixture.prompter = &pipelineScriptedPrompter{fixture: fixture, signAnswer: []string{models.ConfirmAnswerYes}}
	return fixture
}

// dependencies returns the PipelineDependencies built from the fixture's fakes.
func (fixture *pipelineTestFixture) dependencies() PipelineDependencies {
	return PipelineDependencies{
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
	}
}

// newService builds the pipeline under test on the fixture.
func (fixture *pipelineTestFixture) newService() PipelineService {
	return NewPipelineService(fixture.dependencies(), PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})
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
	if _, err := fixture.realProjectService.InitProject(request); err != nil {
		fixture.t.Fatalf("could not create the test project: %v", err)
	}
}

// saveStatuses creates the project when needed and saves the given phase statuses (a hand edit of state.json).
func (fixture *pipelineTestFixture) saveStatuses(statuses map[models.ProjectPhase]models.PhaseStatus) {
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
		if status == models.PhaseStatusBlocked {
			record.BlockedReason = "hand-blocked for the test"
		}
		state.Phases[phase] = record
	}
	if err := fixture.projectRepository.SaveProjectState(state); err != nil {
		fixture.t.Fatalf("could not save the test project: %v", err)
	}
}

// pipelinePassedUpTo returns statuses where every phase up to and including lastPassed has passed.
func pipelinePassedUpTo(lastPassed models.ProjectPhase) map[models.ProjectPhase]models.PhaseStatus {
	statuses := map[models.ProjectPhase]models.PhaseStatus{}
	for _, phase := range pipelineTestOrderedPhases {
		statuses[phase] = models.PhaseStatusPassed
		if phase == lastPassed {
			return statuses
		}
	}
	return statuses
}

// state loads the saved project state, failing the test on an error.
func (fixture *pipelineTestFixture) state() *models.ProjectState {
	fixture.t.Helper()
	state, err := fixture.realPhaseService.CurrentState()
	if err != nil {
		fixture.t.Fatalf("could not load the project state: %v", err)
	}
	return state
}

// phaseStatus returns the saved status of one phase.
func (fixture *pipelineTestFixture) phaseStatus(phase models.ProjectPhase) models.PhaseStatus {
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
func (fixture *pipelineTestFixture) finishStep(phase models.ProjectPhase) error {
	fixture.t.Helper()
	outcome := fixture.outcomes[phase]
	fixture.addCost(outcome.costUSD)
	if outcome.finalStatus != models.PhaseStatusPending {
		fixture.startPhase(phase)
	}
	switch outcome.finalStatus {
	case "", models.PhaseStatusPassed:
		fixture.passRunningPhase(phase)
	case models.PhaseStatusBlocked:
		fixture.blockRunningPhase(phase, outcome.blockedReason)
	case models.PhaseStatusPending, models.PhaseStatusRunning, models.PhaseStatusStale:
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
	if err := fixture.realPhaseService.AddBuildCost(costUSD); err != nil {
		fixture.t.Fatalf("could not add the build cost: %v", err)
	}
}

// startPhase starts (or resumes) a phase on the real phase service.
func (fixture *pipelineTestFixture) startPhase(phase models.ProjectPhase) {
	fixture.t.Helper()
	if err := fixture.realPhaseService.StartPhase(phase); err != nil {
		fixture.t.Fatalf("fake could not start phase %s: %v", phase, err)
	}
}

// passRunningPhase approves the phase's gate and completes it.
func (fixture *pipelineTestFixture) passRunningPhase(phase models.ProjectPhase) {
	fixture.t.Helper()
	gate := models.GateRecord{Gate: pipelineGateOf(phase), Decision: models.GateDecisionApproved, DecidedBy: models.GateDeciderUser}
	if err := fixture.realPhaseService.RecordGate(gate); err != nil {
		fixture.t.Fatalf("fake could not record the gate of %s: %v", phase, err)
	}
	if err := fixture.realPhaseService.CompletePhase(phase); err != nil {
		fixture.t.Fatalf("fake could not complete phase %s: %v", phase, err)
	}
}

// blockRunningPhase blocks a running phase with a reason.
func (fixture *pipelineTestFixture) blockRunningPhase(phase models.ProjectPhase, reason string) {
	fixture.t.Helper()
	if reason == "" {
		reason = "blocked by the test"
	}
	if err := fixture.realPhaseService.BlockPhase(phase, reason); err != nil {
		fixture.t.Fatalf("fake could not block phase %s: %v", phase, err)
	}
}

// pipelineGateOf returns the gate of a phase from the S03 table.
func pipelineGateOf(phase models.ProjectPhase) models.GateName {
	for _, phaseGate := range models.PipelinePhases() {
		if phaseGate.Phase == phase {
			return phaseGate.Gate
		}
	}
	return ""
}

// pipelineTestClaim returns a claim with the given status ("" = blank).
func pipelineTestClaim(identifier string, status string) models.Claim {
	claim := testutil.NewTestClaim(identifier, "platform", "must")
	claim.Status = status
	return claim
}

// pipelineSignedIntent returns the job-search intent with a signature.
func pipelineSignedIntent() *models.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Signature = &models.IntentSignature{SignedBy: requests.DefaultSignerName, SignedAt: testutil.FixedTime, ContentHash: "sha256:test"}
	return intent
}

// pipelineRecordingProjectService records InitProject and can fail it; everything else is the real service.
type pipelineRecordingProjectService struct {
	fixture      *pipelineTestFixture
	initError    error
	initRequests []requests.InitProjectRequest
}

// InitProject records the request, then fails or creates the project with the real service.
func (service *pipelineRecordingProjectService) InitProject(request requests.InitProjectRequest) (*models.ProjectState, error) {
	service.fixture.record("InitProject")
	service.initRequests = append(service.initRequests, request)
	if service.initError != nil {
		return nil, service.initError
	}
	return service.fixture.realProjectService.InitProject(request)
}

// GetProjectStatus returns the real saved project.
func (service *pipelineRecordingProjectService) GetProjectStatus() (*models.ProjectState, error) {
	return service.fixture.realProjectService.GetProjectStatus()
}

// pipelineRecordingPhaseService wraps the real phase service. It records every call the pipeline makes
// except CurrentState, and can fail or edit CurrentState.
type pipelineRecordingPhaseService struct {
	fixture          *pipelineTestFixture
	stateError       error
	stateErrorOnRead int // 0 = every read returns stateError; N > 0 = only read number N fails
	returnNil        bool
	editState        func(state *models.ProjectState)
	currentReads     int
}

// CurrentState returns the real state, or the scripted error, nil state or edited state.
func (service *pipelineRecordingPhaseService) CurrentState() (*models.ProjectState, error) {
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
func (service *pipelineRecordingPhaseService) StartPhase(phase models.ProjectPhase) error {
	service.fixture.record("StartPhase(" + string(phase) + ")")
	if err := service.fixture.failingCall("StartPhase(" + string(phase) + ")"); err != nil {
		return err
	}
	return service.fixture.realPhaseService.StartPhase(phase)
}

// RecordGate records the call; the pipeline must never decide a gate itself (D01).
func (service *pipelineRecordingPhaseService) RecordGate(gate models.GateRecord) error {
	service.fixture.record("RecordGate(" + string(gate.Gate) + ")")
	return service.fixture.realPhaseService.RecordGate(gate)
}

// CompletePhase records the call; the pipeline must never complete a phase itself (D01).
func (service *pipelineRecordingPhaseService) CompletePhase(phase models.ProjectPhase) error {
	service.fixture.record("CompletePhase(" + string(phase) + ")")
	return service.fixture.realPhaseService.CompletePhase(phase)
}

// BlockPhase records the call; the pipeline must never block a phase itself (D01).
func (service *pipelineRecordingPhaseService) BlockPhase(phase models.ProjectPhase, reason string) error {
	service.fixture.record("BlockPhase(" + string(phase) + ")")
	return service.fixture.realPhaseService.BlockPhase(phase, reason)
}

// AddBuildCost records the call; the pipeline keeps no cost bookkeeping of its own (D07).
func (service *pipelineRecordingPhaseService) AddBuildCost(costUSD float64) error {
	service.fixture.record("AddBuildCost")
	return service.fixture.realPhaseService.AddBuildCost(costUSD)
}

// AppendAudit passes through to the real service.
func (service *pipelineRecordingPhaseService) AppendAudit(entry models.AuditEntry) error {
	return service.fixture.realPhaseService.AppendAudit(entry)
}

// ListAudit passes through to the real service.
func (service *pipelineRecordingPhaseService) ListAudit() ([]models.AuditEntry, error) {
	return service.fixture.realPhaseService.ListAudit()
}

// pipelineFakeIntentService holds the saved intent in memory (nil = no intent.yaml).
type pipelineFakeIntentService struct {
	intake.IntentService
	fixture *pipelineTestFixture
	intent  *models.IntentContract
}

// GetIntent records the call and returns the intent or S04's ErrIntentNotFound.
func (service *pipelineFakeIntentService) GetIntent() (*models.IntentContract, error) {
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
	draft          *models.IntentContract
}

// RunIntake records the request, starts intake and saves an unsigned draft.
func (service *pipelineFakeIntakeService) RunIntake(ctx context.Context, request requests.IntakeRequest, prompter shared.Prompter) (*models.IntentContract, error) {
	service.fixture.record("RunIntake")
	service.intakeRequests = append(service.intakeRequests, request)
	if err := service.fixture.failingCall("RunIntake"); err != nil {
		return nil, err
	}
	service.fixture.startPhase(models.PhaseIntake)
	draft := service.draft
	if draft == nil {
		draft = testutil.NewJobSearchIntent()
	}
	service.fixture.intentService.intent = draft
	return draft, nil
}

// SignIntent records the request, then ends the intake phase as scripted.
func (service *pipelineFakeIntakeService) SignIntent(ctx context.Context, request requests.SignIntentRequest) (*models.IntentContract, error) {
	service.fixture.record("SignIntent")
	service.signRequests = append(service.signRequests, request)
	if err := service.fixture.finishStep(models.PhaseIntake); err != nil {
		return nil, err
	}
	signed := pipelineSignedIntent()
	service.fixture.intentService.intent = signed
	return signed, nil
}

// pipelineFakeResearchFacetService saves the scripted claims as this run's facet output.
type pipelineFakeResearchFacetService struct {
	fixture        *pipelineTestFixture
	claims         []models.Claim
	intentsGiven   []*models.IntentContract
	resetCallCount int
}

// RunFacets records the call and stores the scripted claims in the fake repository.
func (service *pipelineFakeResearchFacetService) RunFacets(ctx context.Context, intent *models.IntentContract) ([]models.Claim, error) {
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
	researchrepositories.ResearchRepository
	fixture *pipelineTestFixture
	claims  []models.Claim
}

// FindClaims records the call and returns the stored claims or the scripted error.
func (repository *pipelineFakeResearchRepository) FindClaims() ([]models.Claim, error) {
	repository.fixture.record("FindClaims")
	if err := repository.fixture.failingCall("FindClaims"); err != nil {
		return nil, err
	}
	return repository.claims, nil
}

// pipelineFakeQuoteVerifierService records which claims were sent to it.
type pipelineFakeQuoteVerifierService struct {
	research.QuoteVerifierService
	fixture    *pipelineTestFixture
	claimsSent [][]models.Claim
}

// VerifyClaims records the claims and marks them verified.
func (service *pipelineFakeQuoteVerifierService) VerifyClaims(ctx context.Context, claims []models.Claim) ([]models.Claim, error) {
	service.fixture.record("VerifyClaims")
	service.claimsSent = append(service.claimsSent, claims)
	if err := service.fixture.failingCall("VerifyClaims"); err != nil {
		return nil, err
	}
	checked := make([]models.Claim, len(claims))
	for index, claim := range claims {
		claim.Status = models.ClaimStatusVerified
		checked[index] = claim
	}
	return checked, nil
}

// pipelineFakeGapService analyses (records refresh) and decides (ends the research phase as scripted).
type pipelineFakeGapService struct {
	research.GapService
	fixture                  *pipelineTestFixture
	passResearchBeforeDecide bool
	decidePrompters          []shared.Prompter
}

// LoadOrAnalyzeGaps records the refresh flag; it can pass research early (spec S69 E33).
func (service *pipelineFakeGapService) LoadOrAnalyzeGaps(ctx context.Context, refresh bool) (research.GapAnalysis, error) {
	service.fixture.record(fmt.Sprintf("LoadOrAnalyzeGaps(%t)", refresh))
	if err := service.fixture.failingCall("LoadOrAnalyzeGaps"); err != nil {
		return research.GapAnalysis{}, err
	}
	if service.passResearchBeforeDecide {
		service.fixture.passRunningPhase(models.PhaseResearch)
	}
	return research.GapAnalysis{}, nil
}

// DecideGaps records the call and ends the research phase as scripted.
func (service *pipelineFakeGapService) DecideGaps(prompter shared.Prompter) error {
	service.fixture.record("DecideGaps")
	service.decidePrompters = append(service.decidePrompters, prompter)
	if service.fixture.phaseStatus(models.PhaseResearch) == models.PhaseStatusPassed {
		return researcherrors.NewErrGapsAlreadyDecided()
	}
	return service.fixture.finishStep(models.PhaseResearch)
}

// pipelineFakeDesignService proposes and picks in one call, as S38 RunDesign does with a prompter.
type pipelineFakeDesignService struct {
	design.DesignService
	fixture   *pipelineTestFixture
	prompters []shared.Prompter
}

// RunDesign records the variant count and ends the design phase as scripted.
func (service *pipelineFakeDesignService) RunDesign(ctx context.Context, count int, prompter shared.Prompter) (models.DesignOutcome, error) {
	service.fixture.record(fmt.Sprintf("RunDesign(%d)", count))
	service.prompters = append(service.prompters, prompter)
	return models.DesignOutcome{}, service.fixture.finishStep(models.PhaseDesign)
}

// pipelineFakeBuildService ends the build phase as scripted.
type pipelineFakeBuildService struct {
	fixture *pipelineTestFixture
}

// Build records the call and ends the build phase as scripted.
func (service *pipelineFakeBuildService) Build(ctx context.Context) (models.BuildResult, error) {
	service.fixture.record("Build")
	return models.BuildResult{}, service.fixture.finishStep(models.PhaseBuild)
}

// pipelineFakeFixLoopService ends the verify phase as scripted.
type pipelineFakeFixLoopService struct {
	verify.FixLoopService
	fixture  *pipelineTestFixture
	requests []requests.VerifyRequest
}

// VerifyUntilGreen records the request and ends the verify phase as scripted.
func (service *pipelineFakeFixLoopService) VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*models.VerifyReport, *models.BlockedReport, error) {
	service.fixture.record("VerifyUntilGreen")
	service.requests = append(service.requests, request)
	return nil, nil, service.fixture.finishStep(models.PhaseVerify)
}

// pipelineFakeSimulationService starts the simulate phase and returns a fixed run.
type pipelineFakeSimulationService struct {
	simulate.SimulationService
	fixture  *pipelineTestFixture
	requests []requests.SimulateRequest
}

// SimulatePhase records the request, then fails or starts simulate and returns the run.
func (service *pipelineFakeSimulationService) SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*models.SimulationRun, error) {
	service.fixture.record("SimulatePhase")
	service.requests = append(service.requests, request)
	if err := service.fixture.failingCall("SimulatePhase"); err != nil {
		return nil, err
	}
	service.fixture.startPhase(models.PhaseSimulate)
	return &models.SimulationRun{RunID: pipelineTestSimulationRunID, Window: request.Window, Seed: request.Seed, Faults: request.Faults}, nil
}

// pipelineFakeAcceptanceService ends the simulate phase as scripted.
type pipelineFakeAcceptanceService struct {
	fixture *pipelineTestFixture
}

// CollectAcceptance records the run id and ends the simulate phase as scripted.
func (service *pipelineFakeAcceptanceService) CollectAcceptance(ctx context.Context, simulationRunID string, prompter shared.Prompter) (models.AcceptanceResult, error) {
	service.fixture.record("CollectAcceptance(" + simulationRunID + ")")
	return models.AcceptanceResult{}, service.fixture.finishStep(models.PhaseSimulate)
}

// pipelineScriptedPrompter answers the sign question with signAnswer (or signError) and records every question.
type pipelineScriptedPrompter struct {
	fixture         *pipelineTestFixture
	signAnswer      []string
	signUsedDefault bool
	signError       error
	questions       []models.Question
}

// Ask records the question and returns the scripted sign answer.
func (prompter *pipelineScriptedPrompter) Ask(question models.Question) (models.Answer, error) {
	prompter.fixture.record("Ask(" + question.ID + ")")
	prompter.questions = append(prompter.questions, question)
	if prompter.signError != nil {
		return models.Answer{}, prompter.signError
	}
	return models.Answer{QuestionID: question.ID, Values: prompter.signAnswer, UsedDefault: prompter.signUsedDefault}, nil
}

// pipelineAlwaysFailingSink fails every Emit and counts the calls.
type pipelineAlwaysFailingSink struct {
	calls int
}

// Emit always fails with ErrDiskFull.
func (sink *pipelineAlwaysFailingSink) Emit(event adapters.Event) error {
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
	data      models.PipelineStepData
}

// pipelineDecodeEvents decodes every pipeline_step and pipeline_finished event; other types are kept with empty data.
func pipelineDecodeEvents(t *testing.T, events []adapters.Event) []pipelineStepRecord {
	t.Helper()
	records := []pipelineStepRecord{}
	for _, event := range events {
		record := pipelineStepRecord{eventType: event.Type}
		if event.Type == models.PipelineEventTypeStep || event.Type == models.PipelineEventTypeFinished {
			if err := json.Unmarshal(event.Data, &record.data); err != nil {
				t.Fatalf("could not decode %s data %s: %v", event.Type, event.Data, err)
			}
		}
		records = append(records, record)
	}
	return records
}

// pipelineStepEvents returns only the decoded pipeline_step events.
func pipelineStepEvents(t *testing.T, events []adapters.Event) []models.PipelineStepData {
	t.Helper()
	steps := []models.PipelineStepData{}
	for _, record := range pipelineDecodeEvents(t, events) {
		if record.eventType == models.PipelineEventTypeStep {
			steps = append(steps, record.data)
		}
	}
	return steps
}

// pipelineFinishedEvents returns only the decoded pipeline_finished events.
func pipelineFinishedEvents(t *testing.T, events []adapters.Event) []models.PipelineStepData {
	t.Helper()
	finished := []models.PipelineStepData{}
	for _, record := range pipelineDecodeEvents(t, events) {
		if record.eventType == models.PipelineEventTypeFinished {
			finished = append(finished, record.data)
		}
	}
	return finished
}

// pipelineFindStep returns the first pipeline_step event of a phase with a status.
func pipelineFindStep(steps []models.PipelineStepData, phase models.ProjectPhase, status models.PipelineStepStatus) (models.PipelineStepData, bool) {
	for _, step := range steps {
		if step.Phase == string(phase) && step.Status == string(status) {
			return step, true
		}
	}
	return models.PipelineStepData{}, false
}

// pipelineHasStartedStep reports whether any pipeline_step started event names the phase.
func pipelineHasStartedStep(steps []models.PipelineStepData, phase models.ProjectPhase) bool {
	_, found := pipelineFindStep(steps, phase, models.PipelineStepStatusStarted)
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
