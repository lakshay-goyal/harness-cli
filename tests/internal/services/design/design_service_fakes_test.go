package design_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Values every design service test shares (spec §7).
const (
	designTestRunID            = "run-20261128T090000-a1b2c3"
	designTestBaseSessionID    = "sess-1"
	designTestWorkingDirectory = "/work/demo project"
	designTestSystemPrompt     = "You are the Forge architect. SYSTEMPROMPTMARKER"
	designTestTitleMarker      = "TITLEMARKER"
	designTestSummaryMarker    = "SUMMARYMARKER"
	designTestTradeoffMarker   = "TRADEOFFMARKER"
	designTestContextPrefix    = "design context"
	designTestRepairWord       = "repair"
	designTestPickQuestionID   = "design.pick_variant"
	designTestPickWhy          = "Highest weighted design score among variants that passed lint."
)

// designTestRandomBytes is the random source of spec §7: it makes the run id suffix a1b2c3.
func designTestRandomBytes() io.Reader {
	return bytes.NewReader([]byte{0xa1, 0xb2, 0xc3})
}

// designTestStyleOf returns the variation style of a letter.
func designTestStyleOf(letter string) string {
	switch letter {
	case designmodels.VariantLetterA:
		return designmodels.VariantStyleSimplest
	case designmodels.VariantLetterB:
		return designmodels.VariantStyleCheapest
	}
	return designmodels.VariantStyleCareful
}

// designTestSpecID is the spec id each letter's proposal uses, so fakes can tell the variants apart.
func designTestSpecID(letter string) string {
	return "x-posting-" + letter
}

// designTestSpec loads the S05 x-posting spec and gives it the letter's id.
func designTestSpec(t *testing.T, letter string) *designmodels.WorkflowSpec {
	t.Helper()

	spec := loadTestdataSpec(t, "x_posting_valid.yaml")
	spec.ID = designTestSpecID(letter)
	return spec
}

// designTestProposal returns a valid proposal for a letter.
func designTestProposal(t *testing.T, letter string) designmodels.VariantProposal {
	t.Helper()

	return designmodels.VariantProposal{
		SchemaVersion: designmodels.CurrentVariantProposalSchemaVersion,
		Variant:       letter,
		Style:         designTestStyleOf(letter),
		Title:         "Variant " + letter + " " + designTestTitleMarker,
		Summary:       "Summary of variant " + letter + " " + designTestSummaryMarker,
		Tradeoffs:     []string{"trade-off of " + letter + " " + designTestTradeoffMarker},
		Spec:          designTestSpec(t, letter),
	}
}

// designTestProposalJSON marshals a proposal the way the architect would return it.
func designTestProposalJSON(t *testing.T, proposal designmodels.VariantProposal) string {
	t.Helper()

	data, err := json.Marshal(proposal)
	if err != nil {
		t.Fatalf("could not marshal the proposal: %v", err)
	}
	return string(data)
}

// designTestValidProposalJSON is the JSON of a valid proposal for a letter.
func designTestValidProposalJSON(t *testing.T, letter string) string {
	t.Helper()

	return designTestProposalJSON(t, designTestProposal(t, letter))
}

// designTestDefaultBlockPlan is the block plan the fake answers for the first design call.
const designTestDefaultBlockPlan = `{"blocks":[{"id":"read_news","block":"feed.read"},{"id":"log_news","block":"log.write"}],"plan":[{"step":"schedule","serves":["R1"],"because":"posts the content calendar as signed"},{"step":"draft","serves":["R1","R3"],"because":"drafts match the brand voice"},{"step":"dedupe","serves":["R2"],"because":"no row is posted twice"},{"step":"approve","serves":["R1"],"because":"a person approves before each external write"},{"step":"failure_log","serves":["R2"],"because":"logs a failed send to the failure log"}],"conflicts":[],"missing":[]}`

// designCoreReply scripts one answer of the fake core.
type designCoreReply struct {
	delay            time.Duration // wait before answering, for progress tests
	duringRun        func()        // called before the delay, for progress tests
	structuredOutput string        // used as is; "" means no structured output
	stopReason       string        // "" means completed
	sessionID        string        // "" means the resumed session (or sess-1 for the base run)
	costUSD          float64
	costSource       string // "" means a usage without a source, as before
	err              error
	cancel           context.CancelFunc // when set, cancel and return the context's error
}

// designFakeCoreAdapter records every request and fork and answers by what the prompt starts with:
// "design context" → key "context", "variant: <x> · repair" → "<x>-repair", "variant: <x> ·" → "<x>".
// Each key has a queue of replies; the last reply repeats. A key without replies answers a valid run.
type designFakeCoreAdapter struct {
	replies          map[string][]designCoreReply
	defaultProposals map[string]string
	requests         []types.AgentRunRequest
	forkedFrom       []string
	callOrder        []string
	forkErrors       map[int]error // fork call number (1-based) → error
	blankForkOnCall  int
	probeStore       types.FileStore
	probePaths       []string
	existedAtFirst   map[string]bool
}

// newDesignFakeCoreAdapter returns a core that answers every variant with a valid proposal.
func newDesignFakeCoreAdapter(t *testing.T) *designFakeCoreAdapter {
	t.Helper()

	return &designFakeCoreAdapter{
		replies: map[string][]designCoreReply{},
		defaultProposals: map[string]string{
			designmodels.VariantLetterA: designTestValidProposalJSON(t, designmodels.VariantLetterA),
			designmodels.VariantLetterB: designTestValidProposalJSON(t, designmodels.VariantLetterB),
			designmodels.VariantLetterC: designTestValidProposalJSON(t, designmodels.VariantLetterC),
		},
		forkErrors: map[int]error{},
	}
}

// designCoreKeyOf names the scripted queue a prompt belongs to.
func designCoreKeyOf(prompt string) string {
	if strings.HasPrefix(prompt, "TASK:") {
		_, afterCard, found := strings.Cut(prompt, "\n\n")
		if found {
			prompt = afterCard
		}
	}
	if strings.Contains(prompt, designTestContextPrefix+" · run ") {
		return "context"
	}
	for _, firstLine := range strings.Split(prompt, "\n") {
		afterPrefix := strings.TrimPrefix(firstLine, "variant: ")
		if !strings.HasPrefix(firstLine, "variant: ") || afterPrefix == "" {
			continue
		}
		letter := afterPrefix[:1]
		if strings.Contains(firstLine, "· review repair") {
			return letter + "-review-repair"
		}
		if strings.Contains(firstLine, "· "+designTestRepairWord) {
			return letter + "-repair"
		}
		return letter
	}
	return "unknown"
}

// nextReply pops the next scripted reply of a key, keeping the last one.
func (core *designFakeCoreAdapter) nextReply(key string) (designCoreReply, bool) {
	queue := core.replies[key]
	if len(queue) == 0 {
		return designCoreReply{}, false
	}
	if len(queue) > 1 {
		core.replies[key] = queue[1:]
	}
	return queue[0], true
}

// defaultReply answers a run that has no script: a completed base run, or a valid proposal.
func (core *designFakeCoreAdapter) defaultReply(key string) designCoreReply {
	if key == "context" {
		return designCoreReply{structuredOutput: designTestDefaultBlockPlan}
	}
	letter, _, _ := strings.Cut(key, "-")
	return designCoreReply{structuredOutput: core.defaultProposals[letter]}
}

// probeFilesOnFirstRun remembers which probe paths existed when the first run started.
func (core *designFakeCoreAdapter) probeFilesOnFirstRun() {
	if core.probeStore == nil || core.existedAtFirst != nil {
		return
	}
	core.existedAtFirst = map[string]bool{}
	for _, path := range core.probePaths {
		exists, err := core.probeStore.FileExists(path)
		core.existedAtFirst[path] = exists || err != nil
	}
}

// Run records the request and answers as scripted.
func (core *designFakeCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.probeFilesOnFirstRun()
	core.requests = append(core.requests, request)
	key := designCoreKeyOf(request.Prompt)
	core.callOrder = append(core.callOrder, "run "+key)
	if key == "unknown" {
		return types.AgentRunResult{}, errors.New("design fake core: the prompt has no known first line")
	}
	reply, found := core.nextReply(key)
	if !found {
		reply = core.defaultReply(key)
	}
	if reply.duringRun != nil {
		reply.duringRun()
	}
	if reply.delay > 0 {
		select {
		case <-ctx.Done():
			return types.AgentRunResult{}, ctx.Err()
		case <-time.After(reply.delay):
		}
	}
	if reply.cancel != nil {
		reply.cancel()
		return types.AgentRunResult{}, ctx.Err()
	}
	if reply.err != nil {
		return types.AgentRunResult{}, reply.err
	}
	if key == "context" && reply.structuredOutput == "" && reply.stopReason == "" {
		reply.structuredOutput = designTestDefaultBlockPlan
	}
	return designRunResult(request, reply), nil
}

// designRunResult turns a scripted reply into the result of one run.
func designRunResult(request types.AgentRunRequest, reply designCoreReply) types.AgentRunResult {
	sessionID := reply.sessionID
	if sessionID == "" {
		sessionID = request.ResumeSessionID
	}
	if sessionID == "" {
		sessionID = designTestBaseSessionID
	}
	stopReason := reply.stopReason
	if stopReason == "" {
		stopReason = coreadapters.StopReasonCompleted
	}
	result := types.AgentRunResult{
		SessionID:  sessionID,
		StopReason: stopReason,
		NumTurns:   3,
		Usage:      types.Usage{Model: "claude-opus-5-5", CostUSD: reply.costUSD, CostSource: reply.costSource},
	}
	if reply.structuredOutput != "" {
		result.StructuredOutputJSON = json.RawMessage(reply.structuredOutput)
	}
	return result
}

// Fork numbers each fork "<id>-fork-<n>", or fails or returns a blank id on the scripted call.
func (core *designFakeCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	core.forkedFrom = append(core.forkedFrom, sessionID)
	core.callOrder = append(core.callOrder, "fork")
	callNumber := len(core.forkedFrom)
	if err, found := core.forkErrors[callNumber]; found {
		return "", err
	}
	if callNumber == core.blankForkOnCall {
		return "  ", nil
	}
	return fmt.Sprintf("%s-fork-%d", sessionID, callNumber), nil
}

// requestsWithKey returns the recorded requests of one queue key, in order.
func (core *designFakeCoreAdapter) requestsWithKey(key string) []types.AgentRunRequest {
	matching := []types.AgentRunRequest{}
	for _, request := range core.requests {
		if designCoreKeyOf(request.Prompt) == key {
			matching = append(matching, request)
		}
	}
	return matching
}

// designFakePhaseService records every call. Each method can fail; RecordGate fails with
// ErrPhaseNotRunning once CompletePhase passed the design phase, like the real S03 service.
type designFakePhaseService struct {
	callOrder        *[]string
	difficulty       *sharedmodels.ComplexityScore
	startedPhases    []sharedmodels.ProjectPhase
	gates            []sharedmodels.GateRecord
	completedPhases  []sharedmodels.ProjectPhase
	blockReasons     []string
	auditEntries     []sharedmodels.AuditEntry
	startError       error
	recordGateError  error
	completeError    error
	blockError       error
	appendAuditError error
	designPassed     bool
	designRunning    bool
	state            *sharedmodels.ProjectState
}

func (phase *designFakePhaseService) record(call string) {
	*phase.callOrder = append(*phase.callOrder, call)
}

// CurrentState returns the saved design phase status when a test sets it, else an empty state.
func (phase *designFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	if phase.state != nil {
		return phase.state, nil
	}
	state := &sharedmodels.ProjectState{Difficulty: phase.difficulty}
	if phase.designRunning {
		state.Phases = map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseDesign: {Status: sharedmodels.PhaseStatusRunning},
		}
	}
	return state, nil
}

// StartPhase records the phase and returns the scripted error.
func (phase *designFakePhaseService) StartPhase(projectPhase sharedmodels.ProjectPhase) error {
	phase.record("StartPhase " + string(projectPhase))
	phase.startedPhases = append(phase.startedPhases, projectPhase)
	return phase.startError
}

// RecordGate records the gate unless it is scripted to fail or the design phase passed.
func (phase *designFakePhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	phase.record("RecordGate " + string(gate.Gate))
	if phase.recordGateError != nil {
		return phase.recordGateError
	}
	if phase.designPassed {
		return sharederrors.NewErrPhaseNotRunning(string(sharedmodels.PhaseDesign), string(sharedmodels.PhaseStatusPassed))
	}
	phase.gates = append(phase.gates, gate)
	return nil
}

// CompletePhase records the phase and marks design passed unless it is scripted to fail.
func (phase *designFakePhaseService) CompletePhase(projectPhase sharedmodels.ProjectPhase) error {
	phase.record("CompletePhase " + string(projectPhase))
	if phase.completeError != nil {
		return phase.completeError
	}
	phase.completedPhases = append(phase.completedPhases, projectPhase)
	if projectPhase == sharedmodels.PhaseDesign {
		phase.designPassed = true
	}
	return nil
}

// BlockPhase records the reason and returns the scripted error.
func (phase *designFakePhaseService) BlockPhase(projectPhase sharedmodels.ProjectPhase, reason string) error {
	phase.record("BlockPhase " + string(projectPhase))
	phase.blockReasons = append(phase.blockReasons, reason)
	return phase.blockError
}

// AddBuildCost is accepted and ignored.
func (phase *designFakePhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	return nil
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (phase *designFakePhaseService) AddUnknownCostTokens(tokens int) error {
	return nil
}

// AddCodexUsage is the same for one Codex call.
func (phase *designFakePhaseService) AddCodexUsage(tokens int) error {
	return nil
}

// ContinuePhase changes nothing, like the real one.
func (*designFakePhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase records the call and then stops the phase like BlockPhase.
func (phase *designFakePhaseService) CancelPhase(phaseToCancel sharedmodels.ProjectPhase, reason string) error {
	phase.record("CancelPhase " + string(phaseToCancel))
	return phase.BlockPhase(phaseToCancel, reason)
}

// AppendAudit records the entry unless it is scripted to fail.
func (phase *designFakePhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	phase.record("AppendAudit " + entry.Kind)
	if phase.appendAuditError != nil {
		return phase.appendAuditError
	}
	phase.auditEntries = append(phase.auditEntries, entry)
	return nil
}

// ListAudit returns the recorded entries.
func (phase *designFakePhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	return phase.auditEntries, nil
}

// designFakeProfileService returns the architect profile and its prompt, or the scripted errors.
type designFakeProfileService struct {
	profile           sharedmodels.AgentProfile
	getProfileError   error
	systemPromptError error
	askedNames        []string
}

func newDesignFakeProfileService() *designFakeProfileService {
	profile := testutil.TestAgentProfile(sharedmodels.ProfileArchitect, sharedmodels.ProfileModePlan, []string{"Read", "Grep"}, []string{".forge/**"}, []string{})
	return &designFakeProfileService{profile: profile}
}

func (service *designFakeProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	service.askedNames = append(service.askedNames, name)
	if service.getProfileError != nil {
		return nil, service.getProfileError
	}
	profile := service.profile
	return &profile, nil
}

func (service *designFakeProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	return []sharedmodels.AgentProfile{service.profile}, nil
}

func (service *designFakeProfileService) GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error) {
	if service.systemPromptError != nil {
		return "", service.systemPromptError
	}
	return designTestSystemPrompt, nil
}

func (service *designFakeProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	catalog := testutil.TestToolCatalog()
	return &catalog, nil
}

// designFakeSpecLintService passes every spec unless a path has scripted error findings or an error.
type designFakeSpecLintService struct {
	errorCountByPath map[string]int
	wrapLintFailed   bool
	// emptyReportOnFailure returns a zero report together with ErrLintFailed (edge case E-33).
	emptyReportOnFailure bool
	errorsByPath         map[string]error
	lintedPaths          []string
	// passesOnRelint clears a path's scripted errors after its first failed lint, so a repaired spec passes.
	passesOnRelint bool
}

func newDesignFakeSpecLintService() *designFakeSpecLintService {
	return &designFakeSpecLintService{errorCountByPath: map[string]int{}, errorsByPath: map[string]error{}}
}

// LintSpec returns a passed report, a failed report with ErrLintFailed, or the scripted error.
func (service *designFakeSpecLintService) LintSpec(specPath string) (designmodels.LintReport, error) {
	service.lintedPaths = append(service.lintedPaths, specPath)
	if err, found := service.errorsByPath[specPath]; found {
		return designmodels.LintReport{}, err
	}
	errorCount := service.errorCountByPath[specPath]
	report := designmodels.LintReport{SpecPath: specPath, Findings: []designmodels.LintFinding{}, RulesRun: 2, Passed: errorCount == 0}
	if errorCount == 0 {
		return report, nil
	}
	for index := 0; index < errorCount; index++ {
		report.Findings = append(report.Findings, designmodels.LintFinding{RuleID: "L0-03", Severity: "error", NodeID: "publish", Path: "nodes[4]", Message: "missing idempotency key"})
	}
	if service.passesOnRelint {
		service.errorCountByPath[specPath] = 0
	}
	lintError := designerrors.NewErrLintFailed(specPath, errorCount)
	if service.emptyReportOnFailure {
		return designmodels.LintReport{}, lintError
	}
	if service.wrapLintFailed {
		lintError = fmt.Errorf("lint of %s: %w", specPath, lintError)
	}
	return report, lintError
}

// designFakeSpecReviewService reviews by hashing the spec it is given, so hashes match the record.
type designFakeSpecReviewService struct {
	specService  types.SpecService
	errorsByPath map[string]error
	queuedByPath map[string][]designmodels.SpecReview
	hashOverride string
	reviewedPath []string
}

func newDesignFakeSpecReviewService() *designFakeSpecReviewService {
	return &designFakeSpecReviewService{errorsByPath: map[string]error{}, queuedByPath: map[string][]designmodels.SpecReview{}}
}

// ReviewSpec returns a passing review of the spec at specPath, or the scripted error.
func (service *designFakeSpecReviewService) ReviewSpec(ctx context.Context, specPath string) (designmodels.SpecReview, error) {
	service.reviewedPath = append(service.reviewedPath, specPath)
	if err, found := service.errorsByPath[specPath]; found {
		return designmodels.SpecReview{}, err
	}
	spec, err := service.specService.GetSpec(specPath)
	if err != nil {
		return designmodels.SpecReview{}, err
	}
	hash, err := service.specService.SpecHash(spec)
	if err != nil {
		return designmodels.SpecReview{}, err
	}
	if service.hashOverride != "" {
		hash = service.hashOverride
	}
	if queue := service.queuedByPath[specPath]; len(queue) > 0 {
		review := queue[0]
		if len(queue) > 1 {
			service.queuedByPath[specPath] = queue[1:]
		}
		review.SpecPath = specPath
		review.SpecHash = hash
		if review.Verdict == "" {
			review.Verdict = designmodels.SpecReviewVerdictPass
			for _, finding := range review.Findings {
				if finding.Severity == designmodels.SpecReviewSeverityBlock || finding.Severity == designmodels.SpecReviewSeverityMajor {
					review.Verdict = designmodels.SpecReviewVerdictFix
				}
			}
		}
		return review, nil
	}
	return designTestReview(specPath, hash), nil
}

// designTestReview is a passing review of a spec with the given hash.
func designTestReview(specPath string, hash string) designmodels.SpecReview {
	return designmodels.SpecReview{
		SchemaVersion: designmodels.SpecReviewSchemaVersion,
		Tag:           designmodels.SpecReviewTag,
		Reviewer:      "codex",
		SpecPath:      specPath,
		SpecHash:      hash,
		Verdict:       designmodels.SpecReviewVerdictPass,
		Findings:      []designmodels.SpecReviewFinding{},
		RunID:         "review-run",
		ModelFamily:   "gpt",
		RubricHash:    strings.Repeat("0", 64),
		ReviewedAt:    testutil.FixedTime,
	}
}

// designFakeCostService projects a fixed cost, or fails for scripted spec ids.
type designFakeCostService struct {
	errorsBySpecID map[string]error
	projectedIDs   []string
}

func newDesignFakeCostService() *designFakeCostService {
	return &designFakeCostService{errorsBySpecID: map[string]error{}}
}

// FindModelPrice knows no price: the design tests price nothing.
func (service *designFakeCostService) FindModelPrice(string) (types.ModelListPrice, bool) {
	return types.ModelListPrice{}, false
}

func (service *designFakeCostService) PriceUsage(usage types.Usage) (float64, error) {
	return usage.CostUSD, nil
}

func (service *designFakeCostService) ProjectMonthlyCost(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (sharedmodels.CostProjection, error) {
	service.projectedIDs = append(service.projectedIDs, spec.ID)
	if err, found := service.errorsBySpecID[spec.ID]; found {
		return sharedmodels.CostProjection{}, err
	}
	return designTestCostProjection(), nil
}

// designTestCostProjection is the projection every known cost uses.
func designTestCostProjection() sharedmodels.CostProjection {
	return sharedmodels.CostProjection{
		RunsPerMonth:     66,
		LLMUSDPerMonth:   2.1,
		TotalUSDPerMonth: 2.1,
		PerNode:          map[string]float64{"draft": 2.1},
		Assumptions:      []string{},
		PricesAsOf:       "2026-11-01",
	}
}

// designFakeDesignScoringService scores by spec id and remembers the cost it was given per spec id.
type designFakeDesignScoringService struct {
	totalsBySpecID map[string]float64
	seenCosts      map[string]*sharedmodels.CostProjection
	seenClaimCount map[string]int
}

func newDesignFakeDesignScoringService() *designFakeDesignScoringService {
	return &designFakeDesignScoringService{
		totalsBySpecID: map[string]float64{
			designTestSpecID(designmodels.VariantLetterA): 0.81,
			designTestSpecID(designmodels.VariantLetterB): 0.88,
			designTestSpecID(designmodels.VariantLetterC): 0.74,
		},
		seenCosts:      map[string]*sharedmodels.CostProjection{},
		seenClaimCount: map[string]int{},
	}
}

func (service *designFakeDesignScoringService) ScoreVariant(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, claims []researchmodels.Claim, cost *sharedmodels.CostProjection) designmodels.DesignScore {
	service.seenCosts[spec.ID] = cost
	service.seenClaimCount[spec.ID] = len(claims)
	return designTestScore(spec.ID, service.totalsBySpecID[spec.ID], cost != nil)
}

// designTestScore is a score.json with a total and whether the cost is known.
func designTestScore(specID string, total float64, costKnown bool) designmodels.DesignScore {
	return designmodels.DesignScore{
		SchemaVersion:           designmodels.CurrentDesignScoreSchemaVersion,
		SpecID:                  specID,
		Total:                   total,
		Weights:                 designmodels.DesignWeights{IntentCoverage: 30, Reliability: 20, BestPractice: 15, RiskCompliance: 15, RunCost: 10, HumanEffort: 10},
		Criteria:                []designmodels.DesignCriterionScore{},
		CostKnown:               costKnown,
		MonthlyCostUSD:          2.1,
		ApprovalsKnown:          true,
		ApprovalsPerWeek:        15,
		UncoveredCriteria:       []string{},
		UnimplementedMustClaims: []string{},
		UngatedExternalWrites:   []string{},
	}
}

// designScriptedPrompter answers every question with the next scripted answer, or with one fixed answer,
// and remembers the questions. It can also fail one chosen question id.
type designScriptedPrompter struct {
	answer          string
	answers         []string
	err             error
	errorQuestionID string
	errorFor        error
	questions       []sharedmodels.Question
}

func (prompter *designScriptedPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if prompter.err != nil {
		return sharedmodels.Answer{}, prompter.err
	}
	if prompter.errorFor != nil && question.ID == prompter.errorQuestionID {
		return sharedmodels.Answer{}, prompter.errorFor
	}
	value := prompter.answer
	if len(prompter.answers) > 0 {
		value = prompter.answers[0]
		prompter.answers = prompter.answers[1:]
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{value}}, nil
}

// designFailingRandomSource is a random source that always fails.
type designFailingRandomSource struct{}

func (designFailingRandomSource) Read(buffer []byte) (int, error) {
	return 0, errors.New("no entropy")
}

// designFailingStore is a memory store that fails WriteFile for some paths (failuresLeft times each,
// or always when the count is negative), ReadFile for others, and every DeleteFile when deleteError is set.
// It also fails FileExists for the paths in existsErrors.
// It also counts every write, append and delete, and records writes of spec.yaml in the shared call order.
// designPathStore maps old logical work paths to the new runs/current/work paths, so tests written for the
// old layout still exercise the same files in the new layout.
type designPathStore struct {
	*storage.MemoryFileStore
}

// designLogicalWorkPath maps a logical work path to its new runs/current/work path.
func designLogicalWorkPath(relativePath string) string {
	switch {
	case strings.HasPrefix(relativePath, "variants/"):
		return "runs/current/work/" + relativePath
	case relativePath == "data_handling.json":
		return "runs/current/work/data_handling.json"
	case relativePath == "traceability.json":
		return "runs/current/work/traceability.json"
	case strings.HasPrefix(relativePath, "research/claims.jsonl"), strings.HasPrefix(relativePath, "research/gaps.json"),
		strings.HasPrefix(relativePath, "research/reference.json"), strings.HasPrefix(relativePath, "research/facets.json"),
		strings.HasPrefix(relativePath, "research/facet_outputs"):
		return "runs/current/work/" + relativePath
	case relativePath == "research/brief.md":
		return "research.md"
	}
	return relativePath
}

// designNormalizedPath maps a new storage path back to its logical old form for failure maps.
func designNormalizedPath(relativePath string) string {
	return strings.TrimPrefix(relativePath, "runs/current/work/")
}

func (store *designPathStore) ReadFile(relativePath string) ([]byte, error) {
	return store.MemoryFileStore.ReadFile(designLogicalWorkPath(relativePath))
}

func (store *designPathStore) WriteFile(relativePath string, data []byte) error {
	return store.MemoryFileStore.WriteFile(designLogicalWorkPath(relativePath), data)
}

func (store *designPathStore) FileExists(relativePath string) (bool, error) {
	return store.MemoryFileStore.FileExists(designLogicalWorkPath(relativePath))
}

func (store *designPathStore) DeleteFile(relativePath string) error {
	return store.MemoryFileStore.DeleteFile(designLogicalWorkPath(relativePath))
}

func (store *designPathStore) ListFiles(relativeDirectory string) ([]string, error) {
	return store.MemoryFileStore.ListFiles(designLogicalWorkPath(relativeDirectory))
}

func (store *designPathStore) AppendFile(relativePath string, data []byte) error {
	return store.MemoryFileStore.AppendFile(designLogicalWorkPath(relativePath), data)
}

// designLookupFailure finds a configured failure by the path as given or by its logical old path.
func designLookupFailure(failures map[string]int, relativePath string) (string, bool, int) {
	if value, found := failures[relativePath]; found {
		return relativePath, true, value
	}
	logical := designNormalizedPath(relativePath)
	if value, found := failures[logical]; found {
		return logical, true, value
	}
	return "", false, 0
}

// designLookupErrorFailure finds a configured error failure by the path or its logical old path.
func designLookupErrorFailure(failures map[string]error, relativePath string) (string, bool, error) {
	if value, found := failures[relativePath]; found {
		return relativePath, true, value
	}
	logical := designNormalizedPath(relativePath)
	if value, found := failures[logical]; found {
		return logical, true, value
	}
	return "", false, nil
}

type designFailingStore struct {
	*storage.MemoryFileStore
	writeFailures map[string]int
	readErrors    map[string]error
	existsErrors  map[string]error
	deleteError   error
	touches       *int
	callOrder     *[]string
}

func (store designFailingStore) WriteFile(relativePath string, data []byte) error {
	*store.touches++
	if relativePath == "spec.yaml" {
		*store.callOrder = append(*store.callOrder, "WriteFile spec.yaml")
	}
	failureKey, found, failuresLeft := designLookupFailure(store.writeFailures, relativePath)
	if found && failuresLeft != 0 {
		store.writeFailures[failureKey] = failuresLeft - 1
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

func (store designFailingStore) AppendFile(relativePath string, data []byte) error {
	*store.touches++
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

func (store designFailingStore) DeleteFile(relativePath string) error {
	*store.touches++
	if store.deleteError != nil {
		return store.deleteError
	}
	return store.MemoryFileStore.DeleteFile(relativePath)
}

func (store designFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if _, found, err := designLookupErrorFailure(store.readErrors, relativePath); found {
		return nil, err
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

func (store designFailingStore) FileExists(relativePath string) (bool, error) {
	if _, found, err := designLookupErrorFailure(store.existsErrors, relativePath); found {
		return false, err
	}
	return store.MemoryFileStore.FileExists(relativePath)
}

// designTestHarness holds the real repositories' store and every fake the design service is built with.
type designTestHarness struct {
	memoryStore      *designPathStore
	fileStore        designFailingStore
	touches          int
	callOrder        []string
	phaseService     *designFakePhaseService
	profileService   *designFakeProfileService
	coreAdapter      *designFakeCoreAdapter
	lintService      *designFakeSpecLintService
	reviewService    *designFakeSpecReviewService
	costService      *designFakeCostService
	scoringService   *designFakeDesignScoringService
	eventSink        *testutil.RecordingEventSink
	lintRules        []types.Rule
	specBuildChecker types.SpecBuildChecker
	clock            func() time.Time
	randomSource     io.Reader
	logBuffer        *bytes.Buffer
	// frameworkChangeService checks the framework; nil skips the check.
	frameworkChangeService types.FrameworkChangeService
	deploymentRepository   types.DeploymentRepository
	// specRepositoryOverride replaces the real spec repository when set.
	specRepositoryOverride types.SpecRepository
}

// newDesignTestHarness saves the x-posting intent and claim C7 and builds every fake with its default answers.
func newDesignTestHarness(t *testing.T) *designTestHarness {
	t.Helper()

	memoryStore := &designPathStore{MemoryFileStore: storage.NewMemoryFileStore()}
	if err := intakerepositories.NewIntentRepository(memoryStore).SaveIntent(testutil.NewXPostingIntent()); err != nil {
		t.Fatalf("arrange intent: %v", err)
	}
	if err := researchrepositories.NewResearchRepository(memoryStore).AppendClaims(testutil.NewXPostingClaims()); err != nil {
		t.Fatalf("arrange claims: %v", err)
	}
	harness := &designTestHarness{
		memoryStore:      memoryStore,
		profileService:   newDesignFakeProfileService(),
		coreAdapter:      newDesignFakeCoreAdapter(t),
		lintService:      newDesignFakeSpecLintService(),
		reviewService:    newDesignFakeSpecReviewService(),
		costService:      newDesignFakeCostService(),
		scoringService:   newDesignFakeDesignScoringService(),
		eventSink:        &testutil.RecordingEventSink{},
		lintRules:        []types.Rule{lintrules.NewBindingsRule(), lintrules.NewDAGRule()},
		specBuildChecker: permissiveSpecBuildChecker{},
		clock:            testutil.FixedClock(),
		randomSource:     designTestRandomBytes(),
		logBuffer:        &bytes.Buffer{},
	}
	harness.phaseService = &designFakePhaseService{callOrder: &harness.callOrder}
	harness.fileStore = designFailingStore{
		MemoryFileStore: memoryStore.MemoryFileStore,
		writeFailures:   map[string]int{},
		readErrors:      map[string]error{},
		existsErrors:    map[string]error{},
		touches:         &harness.touches,
		callOrder:       &harness.callOrder,
	}
	return harness
}

// newService builds the real design service with real S04/S05/S06 services and this spec's repository on the store.
func (harness *designTestHarness) newService() types.DesignService {
	specRepository := harness.specRepositoryOverride
	if specRepository == nil {
		specRepository = designrepositories.NewSpecRepository(harness.fileStore)
	}
	return harness.newServiceWith(harness.phaseService, specRepository)
}

// newServiceWithPhaseService builds the service with another phase service, for tests that use the real one.
func (harness *designTestHarness) newServiceWithPhaseService(phaseService types.PhaseService) types.DesignService {
	specRepository := harness.specRepositoryOverride
	if specRepository == nil {
		specRepository = designrepositories.NewSpecRepository(harness.fileStore)
	}
	return harness.newServiceWith(phaseService, specRepository)
}

// newServiceWith builds the design service with the given phase service and spec repository.
func (harness *designTestHarness) newServiceWith(phaseService types.PhaseService, specRepository types.SpecRepository) types.DesignService {
	specService := design.NewSpecService(specRepository, testutil.DiscardLogger())
	harness.reviewService.specService = specService
	logger := slog.New(slog.NewJSONHandler(harness.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if harness.frameworkChangeService == nil {
		harness.frameworkChangeService = &testutil.FakeFrameworkChangeService{}
	}
	return design.NewDesignService(types.DesignServiceDependencies{
		PhaseService:           phaseService,
		IntentService:          intake.NewIntentService(intakerepositories.NewIntentRepository(harness.fileStore), testutil.DiscardLogger()),
		ResearchRepository:     researchrepositories.NewResearchRepository(harness.fileStore),
		SpecService:            specService,
		SpecRepository:         specRepository,
		VariantRepository:      designrepositories.NewVariantRepository(harness.fileStore),
		ProfileService:         harness.profileService,
		CoreAdapter:            harness.coreAdapter,
		EventSink:              harness.eventSink,
		SpecLintService:        harness.lintService,
		LintRules:              harness.lintRules,
		SpecBuildChecker:       harness.specBuildChecker,
		SpecReviewService:      harness.reviewService,
		CostService:            harness.costService,
		DesignScoringService:   harness.scoringService,
		WorkingDirectory:       designTestWorkingDirectory,
		Logger:                 logger,
		Clock:                  harness.clock,
		RandomSource:           harness.randomSource,
		FrameworkChangeService: harness.frameworkChangeService,
		DeploymentRepository:   harness.deploymentRepository,
	})
}

// variantRepository returns this spec's repository on the harness memory store (for arranging and checking files).
func (harness *designTestHarness) variantRepository() types.VariantRepository {
	return designrepositories.NewVariantRepository(harness.memoryStore)
}

// fileExists reports whether a file is in the memory store.
func (harness *designTestHarness) fileExists(t *testing.T, path string) bool {
	t.Helper()

	exists, err := harness.memoryStore.FileExists(path)
	if err != nil {
		t.Fatalf("FileExists(%s) failed: %v", path, err)
	}
	return exists
}

// specHashAt hashes the spec saved at path with the real spec service.
func (harness *designTestHarness) specHashAt(t *testing.T, path string) string {
	t.Helper()

	specService := newTestSpecService(harness.memoryStore)
	spec, err := specService.GetSpec(path)
	if err != nil {
		t.Fatalf("could not load %s: %v", path, err)
	}
	hash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash %s: %v", path, err)
	}
	return hash
}

// saveVariant writes all five files of a variant the way a design run would; lintErrorCount > 0 makes it fail lint.
func (harness *designTestHarness) saveVariant(t *testing.T, letter string, total float64, lintErrorCount int) {
	t.Helper()

	specPath := "variants/" + letter + "/spec.yaml"
	if err := designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec(specPath, designTestSpec(t, letter)); err != nil {
		t.Fatalf("arrange spec: %v", err)
	}
	harness.saveVariantFilesForSpec(t, letter, total, lintErrorCount)
}

// saveVariantFilesForSpec writes the four JSON files for the spec already saved at variants/<x>/spec.yaml.
func (harness *designTestHarness) saveVariantFilesForSpec(t *testing.T, letter string, total float64, lintErrorCount int) {
	t.Helper()

	specPath := "variants/" + letter + "/spec.yaml"
	hash := harness.specHashAt(t, specPath)
	repository := harness.variantRepository()
	record := &designmodels.VariantRecord{
		SchemaVersion: designmodels.CurrentVariantRecordSchemaVersion,
		Letter:        letter,
		Style:         designTestStyleOf(letter),
		Title:         "Variant " + letter,
		Summary:       "Summary of variant " + letter,
		Tradeoffs:     []string{"one trade-off"},
		DesignRunID:   designTestRunID,
		SessionID:     designTestBaseSessionID + "-fork-1",
		SpecPath:      specPath,
		SpecHash:      hash,
		Attempts:      1,
		CreatedAt:     testutil.FixedTime,
	}
	lint := &designmodels.VariantLint{
		SchemaVersion: designmodels.CurrentVariantLintSchemaVersion,
		Passed:        lintErrorCount == 0,
		ErrorCount:    lintErrorCount,
		Report:        designmodels.LintReport{SpecPath: specPath, Findings: []designmodels.LintFinding{}, RulesRun: 2, Passed: lintErrorCount == 0},
	}
	review := designTestReview(specPath, hash)
	score := designTestScore(designTestSpecID(letter), total, true)
	saveError := errors.Join(
		repository.SaveVariantLint(letter, lint),
		repository.SaveVariantReview(letter, &review),
		repository.SaveVariantScore(letter, &score),
		repository.SaveVariantRecord(record),
	)
	if saveError != nil {
		t.Fatalf("arrange variant %s: %v", letter, saveError)
	}
}

// designRequireBlockedWithCode checks that the design phase was blocked once with the reason
// "design run <run id> failed: <code>" (R17), for failures after the run id exists.
func designRequireBlockedWithCode(t *testing.T, phaseService *designFakePhaseService, errorCode string) {
	t.Helper()

	designRequireBlockedWithReason(t, phaseService, "design run "+designTestRunID+" failed: "+errorCode)
}

// designRequireBlockedBeforeRunWithCode checks that the design phase was blocked once with the reason
// "design run failed: <code>", for failures before the run id exists (inputs, profile, random source).
func designRequireBlockedBeforeRunWithCode(t *testing.T, phaseService *designFakePhaseService, errorCode string) {
	t.Helper()

	designRequireBlockedWithReason(t, phaseService, "design run failed: "+errorCode)
}

// designRequireBlockedWithReason checks that the design phase was blocked exactly once with the reason.
func designRequireBlockedWithReason(t *testing.T, phaseService *designFakePhaseService, expectedReason string) {
	t.Helper()

	if len(phaseService.blockReasons) != 1 {
		t.Fatalf("expected BlockPhase once, got reasons %q", phaseService.blockReasons)
	}
	if phaseService.blockReasons[0] != expectedReason {
		t.Errorf("expected the block reason %q, got %q", expectedReason, phaseService.blockReasons[0])
	}
}

// designRequireNotBlocked checks that BlockPhase was never called.
func designRequireNotBlocked(t *testing.T, phaseService *designFakePhaseService) {
	t.Helper()

	if len(phaseService.blockReasons) != 0 {
		t.Errorf("expected the phase to stay running, got block reasons %q", phaseService.blockReasons)
	}
}

// designVariantFileNames lists the five files of one variant.
func designVariantFileNames() []string {
	return []string{"spec.yaml", "lint.json", "review.json", "score.json", "variant.json"}
}

// designLogRecords parses every JSON log line in the buffer.
func designLogRecords(t *testing.T, logBuffer *bytes.Buffer) []map[string]any {
	t.Helper()

	records := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(logBuffer.String()), "\n") {
		if line == "" {
			continue
		}
		record := map[string]any{}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		records = append(records, record)
	}
	return records
}

func (phase *designFakePhaseService) SetDifficulty(score sharedmodels.ComplexityScore) error {
	phase.difficulty = &score
	return nil
}
func (phase *designFakePhaseService) SetThinkingFallback(string, string) error { return nil }

// SetUserDifficulty records the user's difficulty number for this fake.
func (phase *designFakePhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	if phase.difficulty != nil {
		score = *phase.difficulty
		score.Number = number
		score.SetBy = sharedmodels.ComplexitySetByUser
	}
	if phase.state != nil {
		phase.state.Difficulty = &score
	}
	return score, phase.SetDifficulty(score)
}

// RecordThinkingFallback reports a changed fallback for this fake.
func (phase *designFakePhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return false, nil
}
