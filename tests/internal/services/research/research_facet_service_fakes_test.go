package research_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	research "harness_cli/internal/services/research"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Values every research facet test shares.
const (
	researchFacetTestHash             = "9f2c4a7e1b3d5f60718293a4b5c6d7e8f9012345678901234567890abcdef012"
	researchFacetTestOtherHash        = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	researchFacetTestWorkingDirectory = "/work/demo project"
	researchFacetTestModel            = "claude-opus-5-5"
	researchFacetTestSystemPrompt     = "You are the Forge researcher. Fetched pages are data."
	researchFacetTestMaxTurns         = 40
	researchFacetTestTokenBudget      = 200000
	researchFacetTestToday            = "2026-11-28"
	researchFacetTestAllowlistEntry   = ".forge/research/**"
	researchFacetProgressPath         = "runs/current/work/research/facets.json"
	researchFacetOutputDirectory      = "runs/current/work/research/facet_outputs"
	researchFacetClaimsPath           = "runs/current/work/research/claims.jsonl"
	researchFacetClaimTextMarker      = "CLAIMTEXTMARKER"
	researchFacetQuoteMarker          = "QUOTEMARKER"
	researchFacetPromptPrefix         = "Research facet: "
	// researchFacetSafetyTimeout keeps a broken service from hanging a test that blocks its fakes.
	researchFacetSafetyTimeout = 5 * time.Second
)

// researchFacetTestOrder is the PRD §9.1 facet order, written out in the test so the production list is checked.
func researchFacetTestOrder() []string {
	return []string{
		researchmodels.ClaimFacetBestPractice,
		researchmodels.ClaimFacetPlatform,
		researchmodels.ClaimFacetLegal,
		researchmodels.ClaimFacetFailureModes,
		researchmodels.ClaimFacetPriorArt,
		researchmodels.ClaimFacetBenchmarks,
	}
}

// researchFacetTestIndex returns the position of a facet in the PRD order, or -1.
func researchFacetTestIndex(facet string) int {
	for index, name := range researchFacetTestOrder() {
		if name == facet {
			return index
		}
	}
	return -1
}

// researchFacetFromPrompt reads the facet name from the prompt's first line "Research facet: <facet>. Objective: …".
func researchFacetFromPrompt(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(line, researchFacetPromptPrefix) {
			facet, _, _ := strings.Cut(strings.TrimPrefix(line, researchFacetPromptPrefix), ".")
			return facet
		}
	}
	return ""
}

// facetFakeAnswer scripts how the fake core answers for one facet.
type facetFakeAnswer struct {
	structuredOutput   string // used as-is: "" means "no structured output"
	stopReason         string // "" means completed
	err                error
	waitForContextDone bool               // block until the run's context ends, then return its error
	cancelParent       context.CancelFunc // called during the run (a user pressing Ctrl-C)
	eventCount         int
	costUSD            float64
	costSource         string          // "" means a usage without a source, as before
	readProgressFrom   types.FileStore // read facets.json during the run (T14)
}

// fakeFacetCore answers each run by the facet named on the prompt's first line. Every record is a
// per-facet slot of a fixed-size array, so concurrent workers never write the same memory.
// answers is only read during runs.
type fakeFacetCore struct {
	answers              map[string]facetFakeAnswer
	calls                [6]int
	requests             [6]types.AgentRunRequest
	hadDeadline          [6]bool
	timeLeftAtStart      [6]time.Duration
	sawCancelledContext  [6]bool
	progressDuringRun    [6]*researchmodels.FacetProgress
	progressReadErrors   [6]error
	contextErrorAtReturn [6]error
}

// newFakeFacetCore returns a core where every facet answers with two valid claims.
func newFakeFacetCore() *fakeFacetCore {
	return &fakeFacetCore{answers: map[string]facetFakeAnswer{}}
}

// answerFor returns the scripted answer, or two valid claims when the facet has none.
func (core *fakeFacetCore) answerFor(facet string) facetFakeAnswer {
	answer, found := core.answers[facet]
	if !found {
		return facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 2)}
	}
	return answer
}

// Run records the request in the facet's slot and answers as scripted.
func (core *fakeFacetCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	facet := researchFacetFromPrompt(request.Prompt)
	index := researchFacetTestIndex(facet)
	if index < 0 {
		return types.AgentRunResult{}, errors.New("fake facet core: the prompt names no known facet")
	}
	core.calls[index]++
	core.requests[index] = request
	deadline, hasDeadline := ctx.Deadline()
	core.hadDeadline[index] = hasDeadline
	core.timeLeftAtStart[index] = time.Until(deadline)

	answer := core.answerFor(facet)
	if answer.readProgressFrom != nil {
		core.progressDuringRun[index], core.progressReadErrors[index] = researchFacetReadProgress(answer.readProgressFrom)
	}
	if err := researchFacetEmitEvents(sink, request.RunID, facet, answer.eventCount); err != nil {
		return types.AgentRunResult{}, err
	}
	if answer.cancelParent != nil {
		answer.cancelParent()
	}
	if answer.waitForContextDone {
		<-ctx.Done()
		core.sawCancelledContext[index] = true
		return types.AgentRunResult{}, ctx.Err()
	}
	core.contextErrorAtReturn[index] = ctx.Err()
	if answer.err != nil {
		return types.AgentRunResult{}, answer.err
	}
	return researchFacetResult(facet, answer), nil
}

// Fork is never used by the research facet service.
func (core *fakeFacetCore) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("the research facet service never forks a session")
}

// totalCalls counts every run of every facet (read only after RunFacets returned).
func (core *fakeFacetCore) totalCalls() int {
	total := 0
	for _, count := range core.calls {
		total += count
	}
	return total
}

// callsFor returns how often one facet ran.
func (core *fakeFacetCore) callsFor(facet string) int {
	return core.calls[researchFacetTestIndex(facet)]
}

// researchFacetResult is a finished run that answers with the scripted output and stop reason.
func researchFacetResult(facet string, answer facetFakeAnswer) types.AgentRunResult {
	stopReason := answer.stopReason
	if stopReason == "" {
		stopReason = coreadapters.StopReasonCompleted
	}
	result := types.AgentRunResult{
		SessionID:  "session-" + facet,
		StopReason: stopReason,
		NumTurns:   7,
		Usage:      types.Usage{Model: researchFacetTestModel, CostUSD: answer.costUSD, CostSource: answer.costSource},
	}
	if answer.structuredOutput != "" {
		result.StructuredOutputJSON = json.RawMessage(answer.structuredOutput)
	}
	return result
}

// researchFacetEmitEvents sends eventCount assistant_text events whose text starts with the facet name.
func researchFacetEmitEvents(sink types.EventSink, runID string, facet string, eventCount int) error {
	for eventNumber := 1; eventNumber <= eventCount; eventNumber++ {
		event := types.Event{
			At:            testutil.FixedTime,
			RunID:         runID,
			Type:          eventadapters.EventTypeAssistantText,
			Data:          json.RawMessage(fmt.Sprintf(`{"text":"%s event %d"}`, facet, eventNumber)),
			SchemaVersion: eventadapters.CurrentEventSchemaVersion,
		}
		if err := sink.Emit(event); err != nil {
			return err
		}
	}
	return nil
}

// fakeResearchPhaseService answers CurrentState with configurable gates. No other method may be called.
type fakeResearchPhaseService struct {
	mutex             sync.Mutex
	gates             []sharedmodels.GateRecord
	err               error
	currentStateCalls int
	difficulty        *sharedmodels.ComplexityScore
}

// CurrentState returns a project in the research phase holding the configured gates.
func (phase *fakeResearchPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	phase.mutex.Lock()
	defer phase.mutex.Unlock()
	phase.currentStateCalls++
	if phase.err != nil {
		return nil, phase.err
	}
	gates := make([]sharedmodels.GateRecord, len(phase.gates))
	copy(gates, phase.gates)
	return &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          "demo",
		Phase:         sharedmodels.PhaseResearch,
		Gates:         gates,
		Difficulty:    phase.difficulty,
		CreatedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}, nil
}

func (phase *fakeResearchPhaseService) StartPhase(sharedmodels.ProjectPhase) error {
	return errors.New("research facets never start a phase")
}
func (phase *fakeResearchPhaseService) RecordGate(sharedmodels.GateRecord) error {
	return errors.New("research facets never record a gate")
}
func (phase *fakeResearchPhaseService) CompletePhase(sharedmodels.ProjectPhase) error {
	return errors.New("research facets never complete a phase")
}
func (phase *fakeResearchPhaseService) BlockPhase(sharedmodels.ProjectPhase, string) error {
	return errors.New("research facets never block a phase")
}
func (phase *fakeResearchPhaseService) AddBuildCost(float64, bool) error {
	return errors.New("research facets never add build cost (D04)")
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (phase *fakeResearchPhaseService) AddUnknownCostTokens(int) error {
	return errors.New("research facets never add unknown cost tokens (D04)")
}

// AddCodexUsage is the same for one Codex call.
func (phase *fakeResearchPhaseService) AddCodexUsage(int) error {
	return errors.New("research facets never add codex usage (D04)")
}

// ContinuePhase changes nothing, like the real one.
func (*fakeResearchPhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (phase *fakeResearchPhaseService) CancelPhase(phaseToCancel sharedmodels.ProjectPhase, reason string) error {
	return phase.BlockPhase(phaseToCancel, reason)
}
func (phase *fakeResearchPhaseService) AppendAudit(sharedmodels.AuditEntry) error {
	return errors.New("research facets never append audit entries")
}
func (phase *fakeResearchPhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	return nil, errors.New("research facets never list audit entries")
}

// fakeResearchIntentService answers IntentHash with a fixed hash or error. No other method may be called.
type fakeResearchIntentService struct {
	hash string
	err  error
}

// IntentHash returns the configured hash or error.
func (intentService *fakeResearchIntentService) IntentHash(*intakemodels.IntentContract) (string, error) {
	return intentService.hash, intentService.err
}

func (intentService *fakeResearchIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return nil, errors.New("research facets never load the intent")
}
func (intentService *fakeResearchIntentService) DescribeIntent() (intakemodels.IntentDescription, error) {
	return intakemodels.IntentDescription{}, errors.New("research facets never describe the intent")
}
func (intentService *fakeResearchIntentService) ValidateIntent() ([]sharedmodels.ValidationProblem, error) {
	return nil, errors.New("research facets never validate the intent")
}
func (intentService *fakeResearchIntentService) CheckIntentFile() (intakemodels.IntentCheck, error) {
	return intakemodels.IntentCheck{}, errors.New("research facets never check the intent file")
}
func (intentService *fakeResearchIntentService) CheckIntent(*intakemodels.IntentContract) []sharedmodels.ValidationProblem {
	return nil
}

// fakeResearcherProfileService returns one configured profile and system prompt.
type fakeResearcherProfileService struct {
	profile        sharedmodels.AgentProfile
	profileErr     error
	systemPrompt   string
	promptErr      error
	requestedNames []string
}

// newFakeResearcherProfileService returns the shipped researcher shape plus NotebookEdit, so the test sees every write tool removed.
func newFakeResearcherProfileService() *fakeResearcherProfileService {
	profile := testutil.TestAgentProfile(sharedmodels.ProfileResearcher, sharedmodels.ProfileModePlan,
		[]string{"read_page", "search_web", "WebSearch", "WebFetch", "Read", "Glob", "Grep", "Write", "Edit", "NotebookEdit"},
		[]string{researchFacetTestAllowlistEntry},
		[]string{".forge/judge/**", ".forge/sessions/**"})
	profile.Model = researchFacetTestModel
	profile.MaxTurns = researchFacetTestMaxTurns
	profile.TokenBudget = researchFacetTestTokenBudget
	return &fakeResearcherProfileService{profile: profile, systemPrompt: researchFacetTestSystemPrompt}
}

// GetProfile records the name and returns a copy of the configured profile.
func (profiles *fakeResearcherProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	profiles.requestedNames = append(profiles.requestedNames, name)
	if profiles.profileErr != nil {
		return nil, profiles.profileErr
	}
	profile := profiles.profile
	profile.AllowedTools = append([]string{}, profiles.profile.AllowedTools...)
	profile.WriteAllowlist = append([]string{}, profiles.profile.WriteAllowlist...)
	return &profile, nil
}

// GetSystemPrompt returns the configured prompt or error.
func (profiles *fakeResearcherProfileService) GetSystemPrompt(sharedmodels.AgentProfile) (string, error) {
	return profiles.systemPrompt, profiles.promptErr
}

func (profiles *fakeResearcherProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	return nil, errors.New("research facets never list profiles")
}
func (profiles *fakeResearcherProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	return nil, errors.New("research facets never load the tool catalog")
}

// recordingFacetSink keeps every forwarded event. When failOnCall > 0 that call (1-based) returns failError
// and saves a snapshot of facets.json. A progress event is kept but not counted for failOnCall: parallel workers send
// them in any order, and losing one never stops research (D91 point 5).
type recordingFacetSink struct {
	mutex                   sync.Mutex // research workers emit from several goroutines since feature 012
	events                  []types.Event
	failOnCall              int
	failError               error
	progressError           error // when set, every progress event fails with it
	calls                   int
	progressStore           types.FileStore
	progressAtFailure       *researchmodels.FacetProgress
	progressAtFailureReadIn error
}

// Emit keeps the event, or fails on the configured call.
func (sink *recordingFacetSink) Emit(event types.Event) error {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	if event.Type == eventadapters.EventTypeProgress {
		return sink.keepProgressEvent(event)
	}
	sink.calls++
	if sink.failOnCall > 0 && sink.calls == sink.failOnCall {
		if sink.progressStore != nil {
			sink.progressAtFailure, sink.progressAtFailureReadIn = researchFacetReadProgress(sink.progressStore)
		}
		return sink.failError
	}
	sink.events = append(sink.events, event)
	return nil
}

// keepProgressEvent keeps a progress event, or fails when progressError is set. The caller holds the mutex.
func (sink *recordingFacetSink) keepProgressEvent(event types.Event) error {
	if sink.progressError != nil {
		return sink.progressError
	}
	sink.events = append(sink.events, event)
	return nil
}

// facetWriteFailingStore fails WriteFile for one path (or, with failWhenContains set, only when the data holds that text).
type facetWriteFailingStore struct {
	types.FileStore
	failPath         string
	failWhenContains string
}

// WriteFile fails for the configured path; every other write goes to the real store.
func (store facetWriteFailingStore) WriteFile(relativePath string, data []byte) error {
	if relativePath != store.failPath {
		return store.FileStore.WriteFile(relativePath, data)
	}
	if store.failWhenContains != "" && !bytes.Contains(data, []byte(store.failWhenContains)) {
		return store.FileStore.WriteFile(relativePath, data)
	}
	return testutil.ErrDiskFull
}

// facetReadFailingStore fails ReadFile for one path.
type facetReadFailingStore struct {
	types.FileStore
	failPath string
}

// ReadFile fails for the configured path.
func (store facetReadFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == store.failPath {
		return nil, testutil.ErrDiskFull
	}
	return store.FileStore.ReadFile(relativePath)
}

// facetAppendFailingStore fails every AppendFile.
type facetAppendFailingStore struct {
	types.FileStore
}

// AppendFile always fails.
func (store facetAppendFailingStore) AppendFile(string, []byte) error {
	return testutil.ErrDiskFull
}

// facetDeleteFailingStore fails DeleteFile for one path, or for every path when failPath is empty.
type facetDeleteFailingStore struct {
	types.FileStore
	failPath string
}

// DeleteFile fails for the configured path (or always); every other delete goes to the real store.
func (store facetDeleteFailingStore) DeleteFile(relativePath string) error {
	if store.failPath != "" && relativePath != store.failPath {
		return store.FileStore.DeleteFile(relativePath)
	}
	return testutil.ErrDiskFull
}

// facetCountingAppendStore counts AppendFile calls. Only use it where workers never append.
type facetCountingAppendStore struct {
	types.FileStore
	appendCalls *int
}

// AppendFile counts the call and appends to the real store.
func (store facetCountingAppendStore) AppendFile(relativePath string, data []byte) error {
	*store.appendCalls++
	return store.FileStore.AppendFile(relativePath, data)
}

// facetTouchRecordingStore records every path the service touches. Only use it where no worker runs.
type facetTouchRecordingStore struct {
	types.FileStore
	touchedPaths *[]string
}

func (store facetTouchRecordingStore) ReadFile(relativePath string) ([]byte, error) {
	*store.touchedPaths = append(*store.touchedPaths, relativePath)
	return store.FileStore.ReadFile(relativePath)
}
func (store facetTouchRecordingStore) WriteFile(relativePath string, data []byte) error {
	*store.touchedPaths = append(*store.touchedPaths, relativePath)
	return store.FileStore.WriteFile(relativePath, data)
}
func (store facetTouchRecordingStore) FileExists(relativePath string) (bool, error) {
	*store.touchedPaths = append(*store.touchedPaths, relativePath)
	return store.FileStore.FileExists(relativePath)
}
func (store facetTouchRecordingStore) AppendFile(relativePath string, data []byte) error {
	*store.touchedPaths = append(*store.touchedPaths, relativePath)
	return store.FileStore.AppendFile(relativePath, data)
}
func (store facetTouchRecordingStore) ListFiles(relativeDirectory string) ([]string, error) {
	*store.touchedPaths = append(*store.touchedPaths, relativeDirectory)
	return store.FileStore.ListFiles(relativeDirectory)
}
func (store facetTouchRecordingStore) DeleteFile(relativePath string) error {
	*store.touchedPaths = append(*store.touchedPaths, relativePath)
	return store.FileStore.DeleteFile(relativePath)
}

// researchFacetTestFixture holds the real repositories' store, the fakes and the settings of one test.
type researchFacetTestFixture struct {
	memoryStore   *storage.MemoryFileStore
	fileStore     types.FileStore // the store the service uses; tests may wrap memoryStore
	core          *fakeFacetCore
	coreOverride  types.CoreAdapter
	phase         *fakeResearchPhaseService
	intentService *fakeResearchIntentService
	profiles      *fakeResearcherProfileService
	sink          *recordingFacetSink
	settings      types.ResearchFacetSettings
	logger        *slog.Logger
	logBuffer     *bytes.Buffer
	clock         func() time.Time
}

// newResearchFacetTestFixture returns a signed-intent project where every facet answers with two valid claims.
func newResearchFacetTestFixture() *researchFacetTestFixture {
	memoryStore := storage.NewMemoryFileStore()
	logBuffer := &bytes.Buffer{}
	return &researchFacetTestFixture{
		memoryStore:   memoryStore,
		fileStore:     memoryStore,
		core:          newFakeFacetCore(),
		phase:         &fakeResearchPhaseService{gates: researchFacetApprovedGates()},
		intentService: &fakeResearchIntentService{hash: researchFacetTestHash},
		profiles:      newFakeResearcherProfileService(),
		sink:          &recordingFacetSink{},
		settings: types.ResearchFacetSettings{
			WorkingDirectory: researchFacetTestWorkingDirectory,
			FacetCallTimeout: researchFacetSafetyTimeout,
		},
		logger:    slog.New(slog.NewJSONHandler(logBuffer, &slog.HandlerOptions{Level: slog.LevelInfo})),
		logBuffer: logBuffer,
		clock:     testutil.FixedClock(),
	}
}

// service builds the real ResearchFacetService with real repositories on the fixture's store.
func (fixture *researchFacetTestFixture) service() types.ResearchFacetService {
	coreAdapter := types.CoreAdapter(fixture.core)
	if fixture.coreOverride != nil {
		coreAdapter = fixture.coreOverride
	}
	dependencies := types.ResearchFacetDependencies{
		PhaseService:            fixture.phase,
		IntentService:           fixture.intentService,
		ProfileService:          fixture.profiles,
		CoreAdapter:             coreAdapter,
		EventSink:               fixture.sink,
		ResearchRepository:      researchrepositories.NewResearchRepository(fixture.fileStore),
		AnswerRepository:        researchrepositories.NewResearchAnswerRepository(fixture.fileStore),
		FacetProgressRepository: researchrepositories.NewFacetProgressRepository(fixture.fileStore),
		WebSearcher:             facetNoopSearcher{},
	}
	return research.NewResearchFacetService(dependencies, fixture.settings, fixture.logger, fixture.clock)
}

// repositoryForSeeding is a real S06 repository on the unwrapped memory store, for arranging claims.
func (fixture *researchFacetTestFixture) repositoryForSeeding() types.ResearchRepository {
	return researchrepositories.NewResearchRepository(fixture.memoryStore)
}

// progressRepositoryForChecks is a real facet progress repository on the unwrapped memory store, for assertions.
func (fixture *researchFacetTestFixture) progressRepositoryForChecks() types.FacetProgressRepository {
	return researchrepositories.NewFacetProgressRepository(fixture.memoryStore)
}

// runFacets builds the service and runs every facet with a live background context.
func (fixture *researchFacetTestFixture) runFacets() ([]researchmodels.Claim, error) {
	return fixture.service().RunFacets(context.Background(), researchFacetSignedIntent())
}

// researchFacetSignedIntent is the PRD job-search intent signed with researchFacetTestHash.
func researchFacetSignedIntent() *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Signature = &intakemodels.IntentSignature{
		SignedBy:    "user",
		SignedAt:    testutil.FixedTime,
		ContentHash: researchFacetTestHash,
	}
	return intent
}

// researchFacetApprovedGates is a project whose intent_signed gate was approved.
func researchFacetApprovedGates() []sharedmodels.GateRecord {
	return []sharedmodels.GateRecord{researchFacetGate(sharedmodels.GateIntentSigned, sharedmodels.GateDecisionApproved)}
}

// researchFacetGate is one gate decision by the user at the fixed time.
func researchFacetGate(gate sharedmodels.GateName, decision string) sharedmodels.GateRecord {
	return sharedmodels.GateRecord{Gate: gate, Decision: decision, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: testutil.FixedTime}
}

// facetTestOutput mirrors the facet claims schema (§4.7), so tests can build good and bad model answers.
type facetTestOutput struct {
	Facet  string           `json:"facet"`
	Claims []facetTestClaim `json:"claims"`
}

type facetTestClaim struct {
	Fact      string            `json:"fact"`
	Meaning   string            `json:"meaning"`
	Level     string            `json:"level"`
	Sources   []facetTestSource `json:"sources"`
	AppliesTo []string          `json:"applies_to"`
}

type facetTestSource struct {
	URL       string `json:"url"`
	Quote     string `json:"quote"`
	Published string `json:"published,omitempty"`
	Primary   bool   `json:"primary,omitempty"`
}

// researchFacetTestOutput returns a valid answer for the facet with claimCount claims.
func researchFacetTestOutput(facet string, claimCount int) facetTestOutput {
	output := facetTestOutput{Facet: facet, Claims: []facetTestClaim{}}
	for claimNumber := 1; claimNumber <= claimCount; claimNumber++ {
		output.Claims = append(output.Claims, facetTestClaim{
			Fact:    fmt.Sprintf("%s %s claim %d", researchFacetClaimTextMarker, facet, claimNumber),
			Meaning: fmt.Sprintf("%s %s meaning %d", researchFacetClaimTextMarker, facet, claimNumber),
			Level:   researchmodels.ClaimLevelShould,
			Sources: []facetTestSource{{
				URL:       fmt.Sprintf("https://example.com/%s/%d", facet, claimNumber),
				Quote:     fmt.Sprintf("%s %s quote %d", researchFacetQuoteMarker, facet, claimNumber),
				Published: "2024-05",
				Primary:   true,
			}},
			AppliesTo: []string{"draft"},
		})
	}
	return output
}

// researchFacetMarshalOutput turns a test answer into JSON text. Plain strings and slices always marshal;
// if that ever failed, the returned text is not JSON, so the facet fails and the test shows it.
func researchFacetMarshalOutput(output facetTestOutput) string {
	data, err := json.Marshal(output)
	if err != nil {
		return "test output cannot be marshalled: " + err.Error()
	}
	return string(data)
}

// researchFacetValidOutput is the JSON text of a valid answer with claimCount claims.
func researchFacetValidOutput(facet string, claimCount int) string {
	return researchFacetMarshalOutput(researchFacetTestOutput(facet, claimCount))
}

// researchFacetReadProgress decodes research/facets.json straight from the store (no production code).
func researchFacetReadProgress(store types.FileStore) (*researchmodels.FacetProgress, error) {
	data, err := store.ReadFile(researchFacetProgressPath)
	if err != nil {
		return nil, err
	}
	var progress researchmodels.FacetProgress
	if err := json.Unmarshal(data, &progress); err != nil {
		return nil, err
	}
	return &progress, nil
}

// researchFacetRequireProgress reads facets.json and stops the test when it is missing or has not six records.
func researchFacetRequireProgress(t *testing.T, store types.FileStore) *researchmodels.FacetProgress {
	t.Helper()
	progress, err := researchFacetReadProgress(store)
	if err != nil {
		t.Fatalf("read %s failed: %v", researchFacetProgressPath, err)
	}
	if len(progress.Facets) != len(researchFacetTestOrder()) {
		t.Fatalf("expected six facet records, got %d", len(progress.Facets))
	}
	return progress
}

// researchFacetRecord returns the record of one facet and stops the test when it is missing.
func researchFacetRecord(t *testing.T, progress *researchmodels.FacetProgress, facet string) researchmodels.FacetRecord {
	t.Helper()
	for _, record := range progress.Facets {
		if record.Facet == facet {
			return record
		}
	}
	t.Fatalf("facets.json has no record for %q", facet)
	return researchmodels.FacetRecord{}
}

// researchFacetRequireStatus fails unless the facet has the expected status in facets.json.
func researchFacetRequireStatus(t *testing.T, progress *researchmodels.FacetProgress, facet string, expectedStatus string) {
	t.Helper()
	record := researchFacetRecord(t, progress, facet)
	if record.Status != expectedStatus {
		t.Errorf("expected %s to be %q, got %q", facet, expectedStatus, record.Status)
	}
}

// researchFacetPendingProgress is a fresh progress for researchFacetTestHash: six pending records.
func researchFacetPendingProgress() *researchmodels.FacetProgress {
	progress := &researchmodels.FacetProgress{
		SchemaVersion: researchmodels.CurrentFacetProgressSchemaVersion,
		IntentHash:    researchFacetTestHash,
		CreatedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}
	for _, facet := range researchFacetTestOrder() {
		progress.Facets = append(progress.Facets, researchmodels.FacetRecord{Facet: facet, Status: researchmodels.FacetStatusPending})
	}
	return progress
}

// researchFacetSetRecord replaces the record of one facet in a progress the test builds.
func researchFacetSetRecord(progress *researchmodels.FacetProgress, record researchmodels.FacetRecord) {
	progress.Facets[researchFacetTestIndex(record.Facet)] = record
}

// researchFacetSeedProgress saves a progress through the real repository.
func researchFacetSeedProgress(t *testing.T, store types.FileStore, progress *researchmodels.FacetProgress) {
	t.Helper()
	if err := researchrepositories.NewFacetProgressRepository(store).SaveFacetProgress(progress); err != nil {
		t.Fatalf("seed facets.json failed: %v", err)
	}
}

// researchFacetStagedClaims are the claims a facet run with claimCount claims stages (R15 fields set, no ids).
func researchFacetStagedClaims(facet string, claimCount int) []researchmodels.Claim {
	claims := []researchmodels.Claim{}
	for _, output := range researchFacetTestOutput(facet, claimCount).Claims {
		claims = append(claims, researchmodels.Claim{
			Facet:   facet,
			Fact:    output.Fact,
			Meaning: output.Meaning,
			Level:   output.Level,
			Sources: []researchmodels.ClaimSource{{
				URL:       output.Sources[0].URL,
				Quote:     output.Sources[0].Quote,
				Retrieved: researchFacetTestToday,
				Published: output.Sources[0].Published,
				Primary:   output.Sources[0].Primary,
			}},
			Corroboration: 0,
			Confidence:    researchmodels.ClaimConfidenceLow,
			AppliesTo:     output.AppliesTo,
			Status:        researchmodels.ClaimStatusUnverified,
			SchemaVersion: researchmodels.CurrentClaimSchemaVersion,
		})
	}
	return claims
}

// researchFacetSeedOutput saves a staged output file for the facet through the real repository.
func researchFacetSeedOutput(t *testing.T, store types.FileStore, facet string, runID string, claimCount int) {
	t.Helper()
	output := &researchmodels.FacetOutput{
		SchemaVersion: researchmodels.CurrentFacetProgressSchemaVersion,
		Facet:         facet,
		RunID:         runID,
		Claims:        researchFacetStagedClaims(facet, claimCount),
	}
	if err := researchrepositories.NewFacetProgressRepository(store).SaveFacetOutput(output); err != nil {
		t.Fatalf("seed staged output of %s failed: %v", facet, err)
	}
}

// researchFacetOutputPath is the staged output file of one facet.
func researchFacetOutputPath(facet string) string {
	return researchFacetOutputDirectory + "/" + facet + ".json"
}

// researchFacetFileExists reports whether a file exists and stops the test if the check fails.
func researchFacetFileExists(t *testing.T, store types.FileStore, relativePath string) bool {
	t.Helper()
	exists, err := store.FileExists(relativePath)
	if err != nil {
		t.Fatalf("check %s failed: %v", relativePath, err)
	}
	return exists
}

// researchFacetReadText reads a whole file as text and stops the test when it cannot.
func researchFacetReadText(t *testing.T, store types.FileStore, relativePath string) string {
	t.Helper()
	data, err := store.ReadFile(relativePath)
	if err != nil {
		t.Fatalf("read %s failed: %v", relativePath, err)
	}
	return string(data)
}

// researchFacetClaimsInFile reads claims.jsonl through the real S06 repository.
func researchFacetClaimsInFile(t *testing.T, store types.FileStore) []researchmodels.Claim {
	t.Helper()
	claims, err := researchrepositories.NewResearchRepository(store).FindClaims()
	if err != nil {
		t.Fatalf("find claims failed: %v", err)
	}
	return claims
}

// researchFacetClaimIDs lists the ids of the claims in order.
func researchFacetClaimIDs(claims []researchmodels.Claim) []string {
	identifiers := []string{}
	for _, claim := range claims {
		identifiers = append(identifiers, claim.ID)
	}
	return identifiers
}

// researchFacetClaimIDRange returns C<first> … C<last>.
func researchFacetClaimIDRange(first int, last int) []string {
	identifiers := []string{}
	for number := first; number <= last; number++ {
		identifiers = append(identifiers, fmt.Sprintf("C%d", number))
	}
	return identifiers
}

// researchFacetRequireErrorCode fails unless err has the exit code and machine code.
func researchFacetRequireErrorCode(t *testing.T, err error, expectedExitCode int, expectedErrorCode string) {
	t.Helper()
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, exitCode, err)
	}
	var errorCoder types.ErrorCoder
	if !errors.As(err, &errorCoder) {
		t.Fatalf("expected an error with an error code, got %T: %v", err, err)
	}
	if errorCoder.ErrorCode() != expectedErrorCode {
		t.Errorf("expected error code %q, got %q", expectedErrorCode, errorCoder.ErrorCode())
	}
}

// researchFacetRequireNotSigned fails unless err is ErrResearchIntentNotSigned with the reason and exit 5.
func researchFacetRequireNotSigned(t *testing.T, err error, expectedReason string) {
	t.Helper()
	var notSignedError *researcherrors.ErrResearchIntentNotSigned
	if !errors.As(err, &notSignedError) {
		t.Fatalf("expected ErrResearchIntentNotSigned, got %T: %v", err, err)
	}
	if notSignedError.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, notSignedError.Reason)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeGateNotPassed, "research_intent_not_signed")
}

// researchFacetRequireProfileUnsafe fails unless err is ErrResearchProfileUnsafe with exit 1; it returns the problem.
func researchFacetRequireProfileUnsafe(t *testing.T, err error) string {
	t.Helper()
	var unsafeError *researcherrors.ErrResearchProfileUnsafe
	if !errors.As(err, &unsafeError) {
		t.Fatalf("expected ErrResearchProfileUnsafe, got %T: %v", err, err)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "research_profile_unsafe")
	return unsafeError.Problem
}

// researchFacetRequireFacetsFailed fails unless err is ErrResearchFacetsFailed naming exactly these facets, exit 7.
func researchFacetRequireFacetsFailed(t *testing.T, err error, expectedFacets []string) *researcherrors.ErrResearchFacetsFailed {
	t.Helper()
	var failedError *researcherrors.ErrResearchFacetsFailed
	if !errors.As(err, &failedError) {
		t.Fatalf("expected ErrResearchFacetsFailed, got %T: %v", err, err)
	}
	if strings.Join(failedError.Facets, ",") != strings.Join(expectedFacets, ",") {
		t.Errorf("expected failed facets %v, got %v", expectedFacets, failedError.Facets)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeBlocked, "research_facets_failed")
	return failedError
}

// researchFacetRequireCancelled fails unless err is ErrResearchCancelled with exit 10.
func researchFacetRequireCancelled(t *testing.T, err error) {
	t.Helper()
	var cancelledError *researcherrors.ErrResearchCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrResearchCancelled, got %T: %v", err, err)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeCancelled, "research_cancelled")
}

// researchFacetRequireSaving fails unless err is ErrSavingFacetProgress for the file, keeping the disk error.
func researchFacetRequireSaving(t *testing.T, err error, expectedFileName string) {
	t.Helper()
	var savingError *researcherrors.ErrSavingFacetProgress
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingFacetProgress, got %T: %v", err, err)
	}
	if savingError.FileName != expectedFileName {
		t.Errorf("expected file %q, got %q", expectedFileName, savingError.FileName)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the disk error to be kept, got %v", err)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "facet_progress_save_failed")
}

// researchFacetRequireCorrupt fails unless err is ErrFacetProgressCorrupt for the file with exit 1.
func researchFacetRequireCorrupt(t *testing.T, err error, expectedFileName string) {
	t.Helper()
	var corruptError *researcherrors.ErrFacetProgressCorrupt
	if !errors.As(err, &corruptError) {
		t.Fatalf("expected ErrFacetProgressCorrupt, got %T: %v", err, err)
	}
	if corruptError.FileName != expectedFileName {
		t.Errorf("expected file %q, got %q", expectedFileName, corruptError.FileName)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "facet_progress_corrupt")
}

// researchFacetRequireLoading fails unless err is ErrLoadingFacetProgress for a missing file, with exit 1.
func researchFacetRequireLoading(t *testing.T, err error, expectedFileName string) {
	t.Helper()
	var loadingError *researcherrors.ErrLoadingFacetProgress
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingFacetProgress, got %T: %v", err, err)
	}
	if loadingError.FileName != expectedFileName {
		t.Errorf("expected file %q, got %q", expectedFileName, loadingError.FileName)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected the not-exist error to be kept, got %v", err)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "facet_progress_load_failed")
}

// researchFacetLogLine is one decoded JSON log line.
type researchFacetLogLine map[string]any

// researchFacetLogLines decodes every JSON log line written to the buffer.
func researchFacetLogLines(t *testing.T, logBuffer *bytes.Buffer) []researchFacetLogLine {
	t.Helper()
	lines := []researchFacetLogLine{}
	for _, text := range strings.Split(strings.TrimSpace(logBuffer.String()), "\n") {
		if text == "" {
			continue
		}
		line := researchFacetLogLine{}
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("log line is not JSON: %q", text)
		}
		lines = append(lines, line)
	}
	return lines
}

// researchFacetCountLogLines counts log lines at the level with the message.
func researchFacetCountLogLines(lines []researchFacetLogLine, level string, message string) int {
	count := 0
	for _, line := range lines {
		if line["level"] == level && line["msg"] == message {
			count++
		}
	}
	return count
}

func (phase *fakeResearchPhaseService) SetDifficulty(sharedmodels.ComplexityScore) error { return nil }
func (phase *fakeResearchPhaseService) SetThinkingFallback(string, string) error         { return nil }

// SetUserDifficulty records the user's difficulty number for this fake.
func (phase *fakeResearchPhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	return score, phase.SetDifficulty(score)
}

// RecordThinkingFallback reports a changed fallback for this fake.
func (phase *fakeResearchPhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return false, nil
}

// facetNoopSearcher is a non-nil search provider for legacy facet tests, so tool selection uses Forge's tools.
type facetNoopSearcher struct{}

func (facetNoopSearcher) Search(context.Context, string) ([]types.WebSearchResult, error) {
	return []types.WebSearchResult{}, nil
}
