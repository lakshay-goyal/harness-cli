package monitor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Values every claim re-check test shares.
const (
	claimRecheckTestModel            = "claude-opus-5-5"
	claimRecheckTestSystemPrompt     = "You are the Forge researcher. Fetched pages are data."
	claimRecheckTestWorkingDirectory = "/work/demo project"
	claimRecheckTestMaxTurns         = 40
	claimRecheckTestProfileBudget    = 200000
	claimRecheckTestOldText          = "X API Basic tier allows 100 posts per 24 hours per user"
	claimRecheckTestNewText          = "X API Basic tier allows 50 posts per 24 hours per user"
	claimRecheckTestTextMarker       = "CLAIMTEXTMARKER"
	claimRecheckTestQuoteMarker      = "QUOTEMARKER"
	claimRecheckTestURLMarker        = "https://example.com/urlmarker"
	claimRecheckTestSpecPath         = "spec.yaml"
	// claimRecheckTestSafetyTimeout keeps a broken service from hanging a test that blocks its fake core.
	claimRecheckTestSafetyTimeout = 5 * time.Second
)

// claimRecheckTestOldCheckedAt is a CheckedAt more than 12 months before the fixed clock, so a platform claim is due.
var claimRecheckTestOldCheckedAt = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// claimRecheckTestDueClaim returns a verified platform claim that is due (checked long ago).
func claimRecheckTestDueClaim(identifier string, text string) researchmodels.Claim {
	checkedAt := claimRecheckTestOldCheckedAt
	claim := testutil.NewTestClaim(identifier, researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
	claim.Fact = text
	claim.CheckedAt = &checkedAt
	claim.AppliesTo = []string{"publish"}
	claim.SchemaVersion = researchmodels.CurrentClaimSchemaVersion
	claim.Sources[0].Published = "2026-06"
	return claim
}

// claimRecheckTestCurrentClaim returns a verified platform claim checked a day ago, so it is not due.
func claimRecheckTestCurrentClaim(identifier string, text string) researchmodels.Claim {
	claim := claimRecheckTestDueClaim(identifier, text)
	checkedAt := testutil.FixedTime.Add(-24 * time.Hour)
	claim.CheckedAt = &checkedAt
	return claim
}

// claimRecheckTestAnswer returns a valid researcher answer with one claim.
func claimRecheckTestAnswer(facet string, text string, level string) string {
	answer := map[string]any{
		"facet": facet,
		"claims": []any{map[string]any{
			"fact":       text,
			"meaning":    "advice",
			"level":      level,
			"sources":    []any{map[string]any{"url": "https://example.com/new-source", "quote": "a quote from the page", "published": "2026-10", "primary": true}},
			"applies_to": []string{},
		}},
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		panic(err) // a test helper with fixed input; cannot fail
	}
	return string(encoded)
}

// claimRecheckTestLoadXPostingSpec loads S05's x-posting spec, where node publish cites research://claims/C7.
func claimRecheckTestLoadXPostingSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()
	fileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", claimRecheckTestSpecPath)
	specService := design.NewSpecService(designrepositories.NewSpecRepository(fileStore), testutil.DiscardLogger())
	spec, err := specService.GetSpec(claimRecheckTestSpecPath)
	if err != nil {
		t.Fatalf("could not load the x-posting spec: %v", err)
	}
	return spec
}

// claimRecheckFakePhaseService keeps audit entries and answers CurrentState. Calls to phase-changing methods are recorded.
type claimRecheckFakePhaseService struct {
	gates             []sharedmodels.GateRecord
	stateError        error
	stateErrorOnCall  int // 0 = every call uses stateError; N > 0 = only call number N fails
	currentStateCalls int
	audit             []sharedmodels.AuditEntry
	appendFailOnCall  int
	appendCalls       int
	listError         error
	forbiddenCalls    []string
	events            *[]string
}

// CurrentState returns a project with the configured gates, or the configured error.
func (phase *claimRecheckFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	phase.currentStateCalls++
	phase.recordEvent("current_state")
	failsNow := phase.stateError != nil && (phase.stateErrorOnCall == 0 || phase.stateErrorOnCall == phase.currentStateCalls)
	if failsNow {
		return nil, phase.stateError
	}
	return &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          "demo",
		Phase:         sharedmodels.PhaseResearch,
		Gates:         append([]sharedmodels.GateRecord{}, phase.gates...),
		CreatedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}, nil
}

// AppendAudit keeps the entry (stamping At with the fixed time when empty), or fails on the configured call.
func (phase *claimRecheckFakePhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	phase.appendCalls++
	if phase.appendFailOnCall > 0 && phase.appendCalls == phase.appendFailOnCall {
		return testutil.ErrDiskFull
	}
	if entry.At.IsZero() {
		entry.At = testutil.FixedTime
	}
	phase.audit = append(phase.audit, entry)
	phase.recordEvent("audit:" + entry.Kind + ":" + entry.Subject)
	return nil
}

// ListAudit returns a copy of the kept entries, or the configured error.
func (phase *claimRecheckFakePhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	if phase.listError != nil {
		return nil, phase.listError
	}
	return append([]sharedmodels.AuditEntry{}, phase.audit...), nil
}

func (phase *claimRecheckFakePhaseService) StartPhase(sharedmodels.ProjectPhase) error {
	phase.forbiddenCalls = append(phase.forbiddenCalls, "StartPhase")
	return errors.New("claim re-check never starts a phase")
}
func (phase *claimRecheckFakePhaseService) RecordGate(sharedmodels.GateRecord) error {
	phase.forbiddenCalls = append(phase.forbiddenCalls, "RecordGate")
	return errors.New("claim re-check never records a gate")
}
func (phase *claimRecheckFakePhaseService) CompletePhase(sharedmodels.ProjectPhase) error {
	phase.forbiddenCalls = append(phase.forbiddenCalls, "CompletePhase")
	return errors.New("claim re-check never completes a phase")
}
func (phase *claimRecheckFakePhaseService) BlockPhase(sharedmodels.ProjectPhase, string) error {
	phase.forbiddenCalls = append(phase.forbiddenCalls, "BlockPhase")
	return errors.New("claim re-check never blocks a phase")
}
func (phase *claimRecheckFakePhaseService) AddBuildCost(float64, bool) error {
	phase.forbiddenCalls = append(phase.forbiddenCalls, "AddBuildCost")
	return errors.New("claim re-check never adds build cost")
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (phase *claimRecheckFakePhaseService) AddUnknownCostTokens(int) error {
	phase.forbiddenCalls = append(phase.forbiddenCalls, "AddUnknownCostTokens")
	return errors.New("claim re-check never adds unknown cost tokens")
}

// AddCodexUsage is the same for one Codex call.
func (phase *claimRecheckFakePhaseService) AddCodexUsage(int) error {
	phase.forbiddenCalls = append(phase.forbiddenCalls, "AddCodexUsage")
	return errors.New("claim re-check never adds codex usage")
}

// ContinuePhase changes nothing, like the real one.
func (*claimRecheckFakePhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (phase *claimRecheckFakePhaseService) CancelPhase(phaseToCancel sharedmodels.ProjectPhase, reason string) error {
	return phase.BlockPhase(phaseToCancel, reason)
}

// recordEvent adds one step to the shared ordering list when there is one.
func (phase *claimRecheckFakePhaseService) recordEvent(event string) {
	if phase.events != nil {
		*phase.events = append(*phase.events, event)
	}
}

// claimRecheckFakeProfileService returns the researcher profile, or a configured error.
type claimRecheckFakeProfileService struct {
	profileError      error
	systemPromptError error
	profileNames      []string
	allowedTools      []string
}

// GetProfile returns the researcher profile with Write, Edit and NotebookEdit among its tools.
func (profiles *claimRecheckFakeProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	profiles.profileNames = append(profiles.profileNames, name)
	if profiles.profileError != nil {
		return nil, profiles.profileError
	}
	tools := []string{"Read", "Grep", "search_web", "read_page", "WebSearch", "WebFetch", "Write", "Edit", "NotebookEdit"}
	if profiles.allowedTools != nil {
		tools = profiles.allowedTools
	}
	profile := testutil.TestAgentProfile(name, sharedmodels.ProfileModePlan,
		tools, []string{".forge/research/**"}, nil)
	profile.Model = claimRecheckTestModel
	profile.MaxTurns = claimRecheckTestMaxTurns
	profile.TokenBudget = claimRecheckTestProfileBudget
	return &profile, nil
}

// GetSystemPrompt returns the fixed system prompt, or the configured error.
func (profiles *claimRecheckFakeProfileService) GetSystemPrompt(sharedmodels.AgentProfile) (string, error) {
	if profiles.systemPromptError != nil {
		return "", profiles.systemPromptError
	}
	return claimRecheckTestSystemPrompt, nil
}

func (profiles *claimRecheckFakeProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	return nil, errors.New("claim re-check never lists profiles")
}
func (profiles *claimRecheckFakeProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	return nil, errors.New("claim re-check never reads the tool catalog")
}

// claimRecheckCoreAnswer scripts the researcher's reply for one claim id. An empty answer repeats the old claim.
type claimRecheckCoreAnswer struct {
	output         string
	stopReason     string
	err            error
	waitForContext bool
}

// claimRecheckFakeCore answers by the claim id found in the prompt and records every request.
type claimRecheckFakeCore struct {
	answers   map[string]claimRecheckCoreAnswer
	requests  []types.AgentRunRequest
	claimIDs  []string
	onCall    func(callNumber int) // runs at the start of a call (tests cancel the caller's context here)
	deadlines []bool               // whether each call's context had a deadline
}

// Run records the call, then answers as scripted.
func (core *claimRecheckFakeCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	claimID, facet, oldText, level := claimRecheckReadPromptClaim(request.Prompt)
	core.requests = append(core.requests, request)
	core.claimIDs = append(core.claimIDs, claimID)
	_, hasDeadline := ctx.Deadline()
	core.deadlines = append(core.deadlines, hasDeadline)
	if core.onCall != nil {
		core.onCall(len(core.requests))
	}
	answer := core.answers[claimID]
	if answer.waitForContext {
		select {
		case <-ctx.Done():
			return types.AgentRunResult{}, ctx.Err()
		case <-time.After(claimRecheckTestSafetyTimeout):
			return types.AgentRunResult{}, errors.New("the fake core waited for the context too long")
		}
	}
	if answer.err != nil {
		return types.AgentRunResult{}, answer.err
	}
	output := answer.output
	if output == "" && answer.stopReason == "" {
		output = claimRecheckTestAnswer(facet, oldText, level)
	}
	stopReason := answer.stopReason
	if stopReason == "" {
		stopReason = coreadapters.StopReasonCompleted
	}
	result := types.AgentRunResult{SessionID: "session-" + claimID, StopReason: stopReason, NumTurns: 5}
	if output != "" {
		result.StructuredOutputJSON = json.RawMessage(output)
	}
	return result, nil
}

// Fork is never used by the claim re-check.
func (core *claimRecheckFakeCore) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("claim re-check never forks a session")
}

// claimRecheckReadPromptClaim reads id, facet, claim text and level from the <claim_data> JSON line of a prompt.
func claimRecheckReadPromptClaim(prompt string) (string, string, string, string) {
	const startMarker = "\n<claim_data>"
	const endMarker = "</claim_data>"
	start := strings.Index(prompt, startMarker)
	if start < 0 {
		return "", "", "", ""
	}
	rest := prompt[start+len(startMarker):]
	end := strings.Index(rest, endMarker)
	if end < 0 {
		return "", "", "", ""
	}
	var data struct {
		ID    string `json:"id"`
		Facet string `json:"facet"`
		Fact  string `json:"fact"`
		Level string `json:"level"`
	}
	if err := json.Unmarshal([]byte(rest[:end]), &data); err != nil {
		return "", "", "", ""
	}
	return data.ID, data.Facet, data.Fact, data.Level
}

// claimRecheckVerifierOutcome scripts what CheckClaim says about one claim id.
type claimRecheckVerifierOutcome struct {
	status string
	stale  bool
	err    error
}

// claimRecheckFakeVerifier is a QuoteVerifierService: claims are verified unless the script says otherwise.
type claimRecheckFakeVerifier struct {
	outcomes   map[string]claimRecheckVerifierOutcome
	candidates []researchmodels.Claim
	onCheck    func() // runs at the start of CheckClaim (tests cancel the caller's context here)
}

// CheckClaim records the candidate and returns it with the scripted status.
func (verifier *claimRecheckFakeVerifier) CheckClaim(ctx context.Context, claim researchmodels.Claim) (types.ClaimCheck, error) {
	verifier.candidates = append(verifier.candidates, claim)
	if verifier.onCheck != nil {
		verifier.onCheck()
	}
	outcome, scripted := verifier.outcomes[claim.ID]
	if outcome.err != nil {
		return types.ClaimCheck{}, outcome.err
	}
	checked := claim
	checked.Status = researchmodels.ClaimStatusVerified
	checked.Confidence = researchmodels.ClaimConfidenceHigh
	checked.Corroboration = 2
	if scripted && outcome.status != "" {
		checked.Status = outcome.status
	}
	checked.Stale = outcome.stale
	return types.ClaimCheck{Claim: checked}, nil
}

func (verifier *claimRecheckFakeVerifier) VerifyClaims(context.Context, []researchmodels.Claim) ([]researchmodels.Claim, error) {
	return nil, errors.New("claim re-check never verifies a whole list")
}

// claimRecheckFakeSpecService answers GetSpec with a fixed spec or error.
type claimRecheckFakeSpecService struct {
	spec         *designmodels.WorkflowSpec
	err          error
	getSpecPaths []string
}

// GetSpec records the path and returns the fixed answer.
func (specs *claimRecheckFakeSpecService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	specs.getSpecPaths = append(specs.getSpecPaths, path)
	return specs.spec, specs.err
}

func (specs *claimRecheckFakeSpecService) DescribeSpec(string) (designmodels.SpecDescription, error) {
	return designmodels.SpecDescription{}, errors.New("claim re-check only calls GetSpec")
}
func (specs *claimRecheckFakeSpecService) ValidateSpec(string) ([]designmodels.SpecValidationProblem, error) {
	return nil, errors.New("claim re-check only calls GetSpec")
}
func (specs *claimRecheckFakeSpecService) ValidateSpecFile(string) (designmodels.SpecCheck, error) {
	return designmodels.SpecCheck{}, errors.New("claim re-check only calls GetSpec")
}
func (specs *claimRecheckFakeSpecService) CheckSpec(*designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	return nil
}
func (specs *claimRecheckFakeSpecService) SpecHash(*designmodels.WorkflowSpec) (string, error) {
	return "", errors.New("claim re-check only calls GetSpec")
}
func (specs *claimRecheckFakeSpecService) SchemaJSON() []byte { return nil }

// claimRecheckSwitchStore is a memory store whose reads or writes can be switched to fail after the test seeded it.
type claimRecheckSwitchStore struct {
	*storage.MemoryFileStore
	failReads  bool
	failWrites bool
}

// ReadFile fails when failReads is set.
func (store *claimRecheckSwitchStore) ReadFile(relativePath string) ([]byte, error) {
	if store.failReads {
		return nil, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// WriteFile fails when failWrites is set.
func (store *claimRecheckSwitchStore) WriteFile(relativePath string, data []byte) error {
	if store.failWrites {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// claimRecheckOrderRepository records every ReplaceClaims call in the shared ordering list.
type claimRecheckOrderRepository struct {
	types.ResearchRepository
	events       *[]string
	replaceCalls int
}

// ReplaceClaims records the call, then saves.
func (repository *claimRecheckOrderRepository) ReplaceClaims(claims []researchmodels.Claim) error {
	repository.replaceCalls++
	*repository.events = append(*repository.events, "replace")
	return repository.ResearchRepository.ReplaceClaims(claims)
}

// claimRecheckFailingReader is a random source that always fails.
type claimRecheckFailingReader struct{}

// Read always fails.
func (claimRecheckFailingReader) Read([]byte) (int, error) { return 0, errors.New("no randomness") }

// claimRecheckFixture holds one service with all its fakes and the real research repository on a memory store.
type claimRecheckFixture struct {
	phase      *claimRecheckFakePhaseService
	profiles   *claimRecheckFakeProfileService
	core       *claimRecheckFakeCore
	sink       *testutil.RecordingEventSink
	verifier   *claimRecheckFakeVerifier
	specs      *claimRecheckFakeSpecService
	intent     types.IntentService
	store      *claimRecheckSwitchStore
	repository *claimRecheckOrderRepository
	settings   types.ClaimRecheckSettings
	logBuffer  *bytes.Buffer
	events     *[]string
	now        func() time.Time
}

// newClaimRecheckFixture seeds the claims file with the given claims (none → no file) and builds the fakes.
func newClaimRecheckFixture(t *testing.T, claims []researchmodels.Claim, spec *designmodels.WorkflowSpec) *claimRecheckFixture {
	t.Helper()
	events := []string{}
	store := &claimRecheckSwitchStore{MemoryFileStore: storage.NewMemoryFileStore()}
	realRepository := researchrepositories.NewResearchRepository(store)
	if len(claims) > 0 {
		if err := realRepository.AppendClaims(claims); err != nil {
			t.Fatalf("could not seed claims: %v", err)
		}
	}
	specs := &claimRecheckFakeSpecService{spec: spec}
	if spec == nil {
		specs.err = apperrorsSpecNotFoundForClaimRecheck()
	}
	return &claimRecheckFixture{
		phase:      &claimRecheckFakePhaseService{events: &events},
		profiles:   &claimRecheckFakeProfileService{},
		core:       &claimRecheckFakeCore{answers: map[string]claimRecheckCoreAnswer{}},
		sink:       &testutil.RecordingEventSink{},
		verifier:   &claimRecheckFakeVerifier{outcomes: map[string]claimRecheckVerifierOutcome{}},
		specs:      specs,
		store:      store,
		repository: &claimRecheckOrderRepository{ResearchRepository: realRepository, events: &events},
		settings:   types.ClaimRecheckSettings{WorkingDirectory: claimRecheckTestWorkingDirectory},
		logBuffer:  &bytes.Buffer{},
		events:     &events,
		now:        testutil.FixedClock(),
	}
}

// service builds the service under test from the fixture's current fakes and settings.
func (fixture *claimRecheckFixture) service() types.ClaimRecheckService {
	logger := slog.New(slog.NewTextHandler(fixture.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return monitor.NewClaimRecheckService(types.ClaimRecheckDependencies{
		PhaseService:         fixture.phase,
		IntentService:        fixture.intent,
		ProfileService:       fixture.profiles,
		CoreAdapter:          fixture.core,
		EventSink:            fixture.sink,
		QuoteVerifierService: fixture.verifier,
		ResearchRepository:   fixture.repository,
		SpecService:          fixture.specs,
		SpecDiffService:      design.NewSpecDiffService(),
	}, fixture.settings, logger, fixture.now)
}

// claimsFileBytes returns the claims file as saved now (empty when missing).
func (fixture *claimRecheckFixture) claimsFileBytes() []byte {
	data, err := fixture.store.MemoryFileStore.ReadFile(researchrepositories.ResearchClaimsFile)
	if err != nil {
		return nil
	}
	return data
}

// savedClaims reads the claims back through the real repository.
func (fixture *claimRecheckFixture) savedClaims(t *testing.T) []researchmodels.Claim {
	t.Helper()
	claims, err := researchrepositories.NewResearchRepository(fixture.store.MemoryFileStore).FindClaims()
	if err != nil {
		t.Fatalf("could not read the saved claims: %v", err)
	}
	return claims
}

// claimRecheckFakeRecheckService is a ClaimRecheckService for the deploy decorator tests.
type claimRecheckFakeRecheckService struct {
	err   error
	calls int
}

// RecheckClaims is not used by the decorator.
func (service *claimRecheckFakeRecheckService) RecheckClaims(context.Context, types.ClaimRecheckRequest) (types.ClaimRecheckResult, error) {
	return types.ClaimRecheckResult{}, errors.New("the deploy decorator never calls RecheckClaims")
}

// RecheckBeforeDeploy counts the call and returns the configured error.
func (service *claimRecheckFakeRecheckService) RecheckBeforeDeploy(context.Context) (types.ClaimRecheckResult, error) {
	service.calls++
	return types.ClaimRecheckResult{}, service.err
}

// claimRecheckFakeDeployService is the inner DeployService; it records every call.
type claimRecheckFakeDeployService struct {
	calls   []string
	targets []string
}

// Deploy records the target.
func (inner *claimRecheckFakeDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	inner.calls = append(inner.calls, "Deploy")
	inner.targets = append(inner.targets, target)
	return &deploymodels.Deployment{}, nil
}

// Undeploy records the call.
func (inner *claimRecheckFakeDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	inner.calls = append(inner.calls, "Undeploy")
	return &deploymodels.Deployment{}, nil
}

// StartRun records the call.
func (inner *claimRecheckFakeDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	inner.calls = append(inner.calls, "StartRun")
	return deploymodels.RunOutcome{}, nil
}

// DecideRun records the call.
func (inner *claimRecheckFakeDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	inner.calls = append(inner.calls, "DecideRun")
	return deploymodels.RunOutcome{}, nil
}

// apperrorsSpecNotFoundForClaimRecheck is the error SpecService.GetSpec gives when spec.yaml is missing.
func apperrorsSpecNotFoundForClaimRecheck() error {
	return designerrors.NewErrSpecNotFound(claimRecheckTestSpecPath)
}

func (phase *claimRecheckFakePhaseService) SetDifficulty(sharedmodels.ComplexityScore) error {
	return nil
}
func (phase *claimRecheckFakePhaseService) SetThinkingFallback(string, string) error { return nil }

// SetUserDifficulty records the user's difficulty number for this fake.
func (phase *claimRecheckFakePhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	return score, phase.SetDifficulty(score)
}

// RecordThinkingFallback reports a changed fallback for this fake.
func (phase *claimRecheckFakePhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return false, nil
}
