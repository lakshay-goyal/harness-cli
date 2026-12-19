package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// verifyLadderTestRunID is the simulation run id the fake simulation returns.
const verifyLadderTestRunID = "run-20261128T090000-a1b2c3"

// verifyLadderTestHTMLPath is the page path the fake HTML writer returns.
const verifyLadderTestHTMLPath = "reports/verify-2026-11-28T09-00.html"

// verifyLadderCallLog records, in order, every call the fakes received ("StartPhase verify", "RunNodeTests fetch,publish" …).
type verifyLadderCallLog struct {
	entries []string
}

// add records one call.
func (log *verifyLadderCallLog) add(entry string) {
	log.entries = append(log.entries, entry)
}

// count returns how many entries start with the prefix.
func (log *verifyLadderCallLog) count(prefix string) int {
	total := 0
	for _, entry := range log.entries {
		if strings.HasPrefix(entry, prefix) {
			total++
		}
	}
	return total
}

// indexOf returns the position of the first entry that starts with the prefix, or -1.
func (log *verifyLadderCallLog) indexOf(prefix string) int {
	for position, entry := range log.entries {
		if strings.HasPrefix(entry, prefix) {
			return position
		}
	}
	return -1
}

// lastIndexOf returns the position of the last entry that starts with the prefix, or -1.
func (log *verifyLadderCallLog) lastIndexOf(prefix string) int {
	last := -1
	for position, entry := range log.entries {
		if strings.HasPrefix(entry, prefix) {
			last = position
		}
	}
	return last
}

// verifyLadderFakePhaseService records every phase call and returns canned errors.
type verifyLadderFakePhaseService struct {
	types.PhaseService
	log           *verifyLadderCallLog
	state         *sharedmodels.ProjectState
	stateError    error
	startError    error
	recordError   error
	completeError error
	blockError    error
	gates         []sharedmodels.GateRecord
	blockReasons  []string
	phaseCalls    int
}

// CurrentState returns the canned state.
func (service *verifyLadderFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	service.phaseCalls++
	service.log.add("CurrentState")
	return service.state, service.stateError
}

// StartPhase records the phase.
func (service *verifyLadderFakePhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	service.phaseCalls++
	service.log.add("StartPhase " + string(phase))
	return service.startError
}

// RecordGate records the gate.
func (service *verifyLadderFakePhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	service.phaseCalls++
	service.log.add("RecordGate " + string(gate.Gate))
	service.gates = append(service.gates, gate)
	return service.recordError
}

// CompletePhase records the phase.
func (service *verifyLadderFakePhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	service.phaseCalls++
	service.log.add("CompletePhase " + string(phase))
	return service.completeError
}

// BlockPhase records the phase and the reason.
func (service *verifyLadderFakePhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	service.phaseCalls++
	service.log.add("BlockPhase " + string(phase))
	service.blockReasons = append(service.blockReasons, reason)
	return service.blockError
}

// verifyLadderFakeLintService returns a canned lint report and error.
type verifyLadderFakeLintService struct {
	log    *verifyLadderCallLog
	report designmodels.LintReport
	err    error
}

// LintSpec records the path and returns the canned answer.
func (service *verifyLadderFakeLintService) LintSpec(specPath string) (designmodels.LintReport, error) {
	service.log.add("LintSpec " + specPath)
	return service.report, service.err
}

// verifyLadderFakeCostService returns a canned projection and error.
type verifyLadderFakeCostService struct {
	types.CostService
	projection sharedmodels.CostProjection
	err        error
}

// ProjectMonthlyCost returns the canned projection.
func (service *verifyLadderFakeCostService) ProjectMonthlyCost(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (sharedmodels.CostProjection, error) {
	return service.projection, service.err
}

// verifyLadderFakeNodeTestService answers RunNodeTests with the canned result of every asked node it knows.
type verifyLadderFakeNodeTestService struct {
	log         *verifyLadderCallLog
	resultsByID map[string]verifymodels.NodeResult
	status      sharedmodels.CheckStatus
	err         error
	calls       [][]string
}

// RunNodeTests records the ids and returns one node result per known id.
func (service *verifyLadderFakeNodeTestService) RunNodeTests(ctx context.Context, nodeIDs []string) (verifymodels.LayerResult, error) {
	service.log.add("RunNodeTests " + strings.Join(nodeIDs, ","))
	service.calls = append(service.calls, append([]string{}, nodeIDs...))
	if service.err != nil {
		return verifymodels.LayerResult{}, service.err
	}
	layer := verifymodels.LayerResult{Status: service.status}
	for _, nodeID := range nodeIDs {
		result, found := service.resultsByID[nodeID]
		if found {
			layer.Nodes = append(layer.Nodes, result)
		}
	}
	return layer, nil
}

// verifyLadderLLMEvalCall is one EvaluateNode call.
type verifyLadderLLMEvalCall struct {
	nodeID string
	k      int
}

// verifyLadderFakeLLMEvalService answers EvaluateNode from canned results and errors.
type verifyLadderFakeLLMEvalService struct {
	types.LLMEvalService
	log         *verifyLadderCallLog
	resultsByID map[string]verifymodels.NodeResult
	errorsByID  map[string]error
	calls       []verifyLadderLLMEvalCall
}

// EvaluateNode records the call and returns the canned answer.
func (service *verifyLadderFakeLLMEvalService) EvaluateNode(ctx context.Context, nodeID string, k int) (verifymodels.NodeResult, error) {
	service.log.add("EvaluateNode " + nodeID)
	service.calls = append(service.calls, verifyLadderLLMEvalCall{nodeID: nodeID, k: k})
	return service.resultsByID[nodeID], service.errorsByID[nodeID]
}

// verifyLadderFakeTrajectoryEvalService answers EvaluateAgentNode from canned results and errors.
type verifyLadderFakeTrajectoryEvalService struct {
	log         *verifyLadderCallLog
	resultsByID map[string]verifymodels.NodeResult
	errorsByID  map[string]error
	calls       []string
}

// EvaluateAgentNode records the call and returns the canned error, the canned result, or unknown for a node it does not know.
func (service *verifyLadderFakeTrajectoryEvalService) EvaluateAgentNode(ctx context.Context, nodeID string) (verifymodels.NodeResult, error) {
	service.log.add("EvaluateAgentNode " + nodeID)
	service.calls = append(service.calls, nodeID)
	if err := service.errorsByID[nodeID]; err != nil {
		return verifymodels.NodeResult{}, err
	}
	result, found := service.resultsByID[nodeID]
	if !found {
		return verifymodels.NodeResult{ID: nodeID, Kind: designmodels.NodeKindAgent, Status: sharedmodels.CheckStatusUnknown}, nil
	}
	return result, nil
}

// verifyLadderFakeEdgeTestService returns a canned L2 layer and error.
type verifyLadderFakeEdgeTestService struct {
	log   *verifyLadderCallLog
	layer verifymodels.LayerResult
	err   error
}

// RunEdgeTests records the call and returns the canned answer.
func (service *verifyLadderFakeEdgeTestService) RunEdgeTests(ctx context.Context) (verifymodels.LayerResult, error) {
	service.log.add("RunEdgeTests")
	return service.layer, service.err
}

// verifyLadderFakeSimulationService returns a canned L3 layer, run id and error.
type verifyLadderFakeSimulationService struct {
	types.SimulationService
	log      *verifyLadderCallLog
	layer    verifymodels.LayerResult
	runID    string
	err      error
	requests []requests.SimulateRequest
}

// Simulate records the request and returns the canned answer.
func (service *verifyLadderFakeSimulationService) Simulate(ctx context.Context, request requests.SimulateRequest) (verifymodels.LayerResult, string, error) {
	service.log.add("Simulate")
	service.requests = append(service.requests, request)
	return service.layer, service.runID, service.err
}

// verifyLadderFakeHolisticJudgeService returns a canned outcome and error.
type verifyLadderFakeHolisticJudgeService struct {
	types.HolisticJudgeService
	log     *verifyLadderCallLog
	outcome types.HolisticJudgeOutcome
	err     error
	runIDs  []string
}

// JudgeSimulation records the run id and returns the canned answer.
func (service *verifyLadderFakeHolisticJudgeService) JudgeSimulation(ctx context.Context, simulationRunID string) (types.HolisticJudgeOutcome, error) {
	service.log.add("JudgeSimulation " + simulationRunID)
	service.runIDs = append(service.runIDs, simulationRunID)
	return service.outcome, service.err
}

// verifyLadderFakeTraceabilityService returns a canned outcome and error and keeps every evidence it got.
type verifyLadderFakeTraceabilityService struct {
	types.TraceabilityService
	log       *verifyLadderCallLog
	outcome   types.TraceabilityOutcome
	err       error
	evidences []types.TraceabilityEvidence
}

// ScoreMatrix records the evidence and returns the canned answer.
func (service *verifyLadderFakeTraceabilityService) ScoreMatrix(ctx context.Context, evidence types.TraceabilityEvidence) (types.TraceabilityOutcome, error) {
	service.log.add("ScoreMatrix")
	service.evidences = append(service.evidences, evidence)
	return service.outcome, service.err
}

// verifyLadderFakeHTMLWriter returns a canned path and error and checks the JSON report was saved first.
type verifyLadderFakeHTMLWriter struct {
	log                *verifyLadderCallLog
	forgeStore         types.FileStore
	path               string
	err                error
	reports            []*verifymodels.VerifyReport
	reportSavedAtWrite []bool
}

// WriteHTMLReport records the report and whether a report file was already in reports/.
func (writer *verifyLadderFakeHTMLWriter) WriteHTMLReport(report *verifymodels.VerifyReport) (string, error) {
	writer.log.add("WriteHTMLReport")
	writer.reports = append(writer.reports, report)
	files, err := writer.forgeStore.ListFiles("reports")
	writer.reportSavedAtWrite = append(writer.reportSavedAtWrite, err == nil && len(files) > 0)
	return writer.path, writer.err
}

// verifyLadderAgentEvalCall is one RunAgentEval call.
type verifyLadderAgentEvalCall struct {
	nodeID    string
	runID     string
	caseID    string
	caseInput string
	specID    string
}

// verifyLadderFakeAgentEvalRunner records every call and returns the canned error of a case.
type verifyLadderFakeAgentEvalRunner struct {
	log          *verifyLadderCallLog
	errorsByCase map[string]error
	calls        []verifyLadderAgentEvalCall
}

// RunAgentEval records the call and returns the canned error of the case.
func (runner *verifyLadderFakeAgentEvalRunner) RunAgentEval(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode, runID string, caseID string, caseInput json.RawMessage) error {
	runner.log.add("RunAgentEval " + runID)
	specID := ""
	if spec != nil {
		specID = spec.ID
	}
	runner.calls = append(runner.calls, verifyLadderAgentEvalCall{nodeID: node.ID, runID: runID, caseID: caseID, caseInput: string(caseInput), specID: specID})
	return runner.errorsByCase[caseID]
}

// verifyLadderSpecHashFailingService is the real spec service whose SpecHash always fails.
type verifyLadderSpecHashFailingService struct {
	types.SpecService
	err error
}

// SpecHash returns the canned error.
func (service *verifyLadderSpecHashFailingService) SpecHash(spec *designmodels.WorkflowSpec) (string, error) {
	return "", service.err
}

// verifyLadderCountingEventRepository is the real event repository that counts how often the whole log is listed.
type verifyLadderCountingEventRepository struct {
	types.EventRepository
	listCount int
}

// ListEvents counts the call and lists the real log.
func (repository *verifyLadderCountingEventRepository) ListEvents() ([]types.Event, error) {
	repository.listCount++
	return repository.EventRepository.ListEvents()
}

// ListEventLogs counts the call and lists the real logs one file at a time.
func (repository *verifyLadderCountingEventRepository) ListEventLogs() ([]types.EventLog, error) {
	repository.listCount++
	return repository.EventRepository.ListEventLogs()
}

// verifyLadderReadFailingStore is a memory store whose reads fail with ErrDiskFull (not "not found").
type verifyLadderReadFailingStore struct {
	*storage.MemoryFileStore
}

// ReadFile always fails.
func (store *verifyLadderReadFailingStore) ReadFile(string) ([]byte, error) {
	return nil, testutil.ErrDiskFull
}

// verifyLadderServiceFixture holds every fake and store one verify service test needs.
type verifyLadderServiceFixture struct {
	forgeStore              *storage.MemoryFileStore
	projectStore            *storage.MemoryFileStore
	reportStore             types.FileStore                      // nil means forgeStore
	evalProjectStore        types.FileStore                      // nil means projectStore
	specHashError           error                                // nil means the real SpecHash
	countingEventRepository *verifyLadderCountingEventRepository // nil means the real event repository, uncounted
	spec                    *designmodels.WorkflowSpec
	intent                  *intakemodels.IntentContract
	log                     *verifyLadderCallLog
	phaseService            *verifyLadderFakePhaseService
	lintService             *verifyLadderFakeLintService
	costService             *verifyLadderFakeCostService
	nodeTestService         *verifyLadderFakeNodeTestService
	llmEvalService          *verifyLadderFakeLLMEvalService
	trajectoryEvalService   *verifyLadderFakeTrajectoryEvalService
	edgeTestService         *verifyLadderFakeEdgeTestService
	simulationService       *verifyLadderFakeSimulationService
	holisticJudgeService    *verifyLadderFakeHolisticJudgeService
	traceabilityService     *verifyLadderFakeTraceabilityService
	htmlWriter              *verifyLadderFakeHTMLWriter      // nil means no HTML writer
	agentEvalRunner         *verifyLadderFakeAgentEvalRunner // nil means no runner
	frameworkChangeService  types.FrameworkChangeService     // nil means a fake that always passes
	clock                   func() time.Time
	logOutput               *bytes.Buffer
}

// verifyLadderTestSpec is fetch (action, read) → draft (llm) → publish (action, external_write), with data edges.
func verifyLadderTestSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "x-scheduled-posts",
		Intent:  "intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5"},
		Nodes: []designmodels.SpecNode{
			{ID: "fetch", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
			{ID: "draft", Kind: designmodels.NodeKindLLM, Effects: designmodels.NodeEffectNone, In: map[string]string{"item": "fetch.out"}},
			{ID: "publish", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite, In: map[string]string{"text": "draft.out.text"}},
		},
		Edges: [][2]string{{"fetch", "draft"}, {"draft", "publish"}},
	}
}

// verifyLadderPassingNode returns a passing result of one node.
func verifyLadderPassingNode(nodeID string, kind string) verifymodels.NodeResult {
	return verifymodels.NodeResult{ID: nodeID, Kind: kind, Status: sharedmodels.CheckStatusPass}
}

// newVerifyLadderServiceFixture returns fakes for a passing full ladder over verifyLadderTestSpec.
func newVerifyLadderServiceFixture(t *testing.T) *verifyLadderServiceFixture {
	t.Helper()

	callLog := &verifyLadderCallLog{}
	forgeStore := storage.NewMemoryFileStore()
	judgeHumanAgreement := 0.88
	return &verifyLadderServiceFixture{
		forgeStore:   forgeStore,
		projectStore: storage.NewMemoryFileStore(),
		spec:         verifyLadderTestSpec(),
		intent:       testutil.NewJobSearchIntent(),
		log:          callLog,
		phaseService: &verifyLadderFakePhaseService{log: callLog, state: &sharedmodels.ProjectState{BuildCostUSD: 1.42}},
		lintService:  &verifyLadderFakeLintService{log: callLog, report: designmodels.LintReport{SpecPath: "spec.yaml", Findings: []designmodels.LintFinding{}, RulesRun: 14, Passed: true}},
		costService:  &verifyLadderFakeCostService{projection: sharedmodels.CostProjection{TotalUSDPerMonth: 3.10}},
		nodeTestService: &verifyLadderFakeNodeTestService{log: callLog, status: sharedmodels.CheckStatusPass, resultsByID: map[string]verifymodels.NodeResult{
			"fetch":   verifyLadderPassingNode("fetch", designmodels.NodeKindAction),
			"publish": verifyLadderPassingNode("publish", designmodels.NodeKindAction),
			"clean":   verifyLadderPassingNode("clean", designmodels.NodeKindTransform),
			"guard":   verifyLadderPassingNode("guard", designmodels.NodeKindCheck),
			"load":    verifyLadderPassingNode("load", designmodels.NodeKindTransform),
			"shape":   verifyLadderPassingNode("shape", designmodels.NodeKindTransform),
		}},
		llmEvalService: &verifyLadderFakeLLMEvalService{log: callLog, errorsByID: map[string]error{}, resultsByID: map[string]verifymodels.NodeResult{
			"draft": {ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"rubric_pass": "0.92"}},
		}},
		trajectoryEvalService: &verifyLadderFakeTrajectoryEvalService{log: callLog, resultsByID: map[string]verifymodels.NodeResult{}, errorsByID: map[string]error{}},
		edgeTestService: &verifyLadderFakeEdgeTestService{log: callLog, layer: verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Edges: []verifymodels.EdgeResult{
			{From: "fetch", To: "draft", Status: sharedmodels.CheckStatusPass},
			{From: "draft", To: "publish", Status: sharedmodels.CheckStatusPass},
		}}},
		simulationService: &verifyLadderFakeSimulationService{log: callLog, runID: verifyLadderTestRunID, layer: verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass, Simulation: &verifymodels.SimulationResult{RunID: verifyLadderTestRunID, Window: "7d"},
		}},
		holisticJudgeService: &verifyLadderFakeHolisticJudgeService{log: callLog, outcome: types.HolisticJudgeOutcome{Layer: verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass, Criteria: []verifymodels.CriterionResult{{ID: "SC3", Status: sharedmodels.CheckStatusPass}},
			JudgeHumanAgreement: &judgeHumanAgreement,
		}}},
		traceabilityService: &verifyLadderFakeTraceabilityService{log: callLog, outcome: types.TraceabilityOutcome{Layer: verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass, Criteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC3", Status: sharedmodels.CheckStatusPass}},
		}}},
		htmlWriter: &verifyLadderFakeHTMLWriter{log: callLog, forgeStore: forgeStore, path: verifyLadderTestHTMLPath},
		clock:      testutil.FixedClock(),
		logOutput:  &bytes.Buffer{},
	}
}

// dependencies returns the VerifyDependencies of the fixture. Nil fakes stay untyped nil interfaces.
func (fixture *verifyLadderServiceFixture) dependencies() types.VerifyDependencies {
	reportStore := fixture.reportStore
	if reportStore == nil {
		reportStore = fixture.forgeStore
	}
	evalProjectStore := fixture.evalProjectStore
	if evalProjectStore == nil {
		evalProjectStore = fixture.projectStore
	}
	dependencies := types.VerifyDependencies{
		PhaseService:          fixture.phaseService,
		SpecService:           design.NewSpecService(designrepositories.NewSpecRepository(fixture.forgeStore), testutil.DiscardLogger()),
		IntentRepository:      intakerepositories.NewIntentRepository(fixture.forgeStore),
		LintService:           fixture.lintService,
		CostService:           fixture.costService,
		NodeTestService:       fixture.nodeTestService,
		LLMEvalService:        fixture.llmEvalService,
		TrajectoryEvalService: fixture.trajectoryEvalService,
		EvalRepository:        verifyrepositories.NewEvalRepository(evalProjectStore, fixture.forgeStore),
		EventRepository:       sharedrepositories.NewEventRepository(fixture.forgeStore),
		EdgeTestService:       fixture.edgeTestService,
		SimulationService:     fixture.simulationService,
		HolisticJudgeService:  fixture.holisticJudgeService,
		TraceabilityService:   fixture.traceabilityService,
		ReportRepository:      verifyrepositories.NewReportRepository(reportStore),
		Clock:                 fixture.clock,
		Logger:                slog.New(slog.NewJSONHandler(fixture.logOutput, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	if fixture.countingEventRepository != nil {
		dependencies.EventRepository = fixture.countingEventRepository
	}
	if fixture.specHashError != nil {
		dependencies.SpecService = &verifyLadderSpecHashFailingService{SpecService: dependencies.SpecService, err: fixture.specHashError}
	}
	if fixture.htmlWriter != nil {
		dependencies.HTMLWriter = fixture.htmlWriter
	}
	dependencies.FrameworkChangeService = fixture.frameworkChangeService
	if dependencies.FrameworkChangeService == nil {
		dependencies.FrameworkChangeService = &testutil.FakeFrameworkChangeService{}
	}
	if fixture.agentEvalRunner != nil {
		dependencies.AgentEvalRunner = fixture.agentEvalRunner
	}
	return dependencies
}

// build saves the fixture's spec and intent (when set) and builds the service.
func (fixture *verifyLadderServiceFixture) build(t *testing.T) types.VerifyService {
	t.Helper()

	if fixture.spec != nil {
		if err := designrepositories.NewSpecRepository(fixture.forgeStore).SaveSpec(designmodels.DefaultSpecPath, fixture.spec); err != nil {
			t.Fatalf("could not save the spec: %v", err)
		}
	}
	if fixture.intent != nil {
		if err := intakerepositories.NewIntentRepository(fixture.forgeStore).SaveIntent(fixture.intent); err != nil {
			t.Fatalf("could not save the intent: %v", err)
		}
	}
	service, err := verify.NewVerifyService(fixture.dependencies())
	if err != nil {
		t.Fatalf("could not build the verify service: %v", err)
	}
	return service
}

// run builds the service and runs one verification.
func (fixture *verifyLadderServiceFixture) run(t *testing.T, request requests.VerifyRequest) (types.VerifyOutcome, error) {
	t.Helper()

	return fixture.build(t).RunVerification(context.Background(), request)
}

// runWithReport runs one verification and stops the test when the outcome holds no report.
func (fixture *verifyLadderServiceFixture) runWithReport(t *testing.T, request requests.VerifyRequest) (types.VerifyOutcome, error) {
	t.Helper()

	outcome, err := fixture.run(t, request)
	if outcome.Report == nil {
		t.Fatalf("expected a report in the outcome, got none (error %v)", err)
	}
	return outcome, err
}

// specHash returns the real hash of the fixture's spec.
func (fixture *verifyLadderServiceFixture) specHash(t *testing.T) string {
	t.Helper()

	specService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	specHash, err := specService.SpecHash(fixture.spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return specHash
}

// reportFiles lists the files in reports/ of the forge store.
func (fixture *verifyLadderServiceFixture) reportFiles(t *testing.T) []string {
	t.Helper()

	files, err := fixture.forgeStore.ListFiles("reports")
	if err != nil {
		t.Fatalf("could not list reports/: %v", err)
	}
	return files
}

// saveEvalCases writes the visible eval cases of a node at its default path in the project folder.
func (fixture *verifyLadderServiceFixture) saveEvalCases(t *testing.T, casesPath string, caseIDs ...string) {
	t.Helper()

	cases := []verifymodels.EvalCase{}
	for _, caseID := range caseIDs {
		cases = append(cases, verifymodels.EvalCase{
			SchemaVersion: verifymodels.CurrentEvalCaseSchemaVersion,
			ID:            caseID,
			NodeID:        "triage",
			Category:      verifymodels.EvalCategoryGolden,
			Source:        verifymodels.EvalSourceIntent,
			Input:         json.RawMessage(`{"inbox":"` + caseID + `"}`),
			Expectation:   "JUDGE-ONLY expectation text",
			CanaryToken:   "CANARY-7f3a",
		})
	}
	if err := verifyrepositories.NewEvalRepository(fixture.projectStore, fixture.forgeStore).SaveEvalCases(casesPath, cases); err != nil {
		t.Fatalf("could not save the eval cases: %v", err)
	}
}

// appendEvent writes one event of a run to the forge event log.
func (fixture *verifyLadderServiceFixture) appendEvent(t *testing.T, runID string) {
	t.Helper()

	event := types.Event{At: testutil.FixedTime, RunID: runID, Type: eventadapters.EventTypeRunFinished,
		Data: json.RawMessage(`{"stop_reason":"completed"}`), SchemaVersion: eventadapters.CurrentEventSchemaVersion}
	if err := sharedrepositories.NewEventRepository(fixture.forgeStore).AppendEvent(event); err != nil {
		t.Fatalf("could not append the event: %v", err)
	}
}

// verifyLadderAllNotes returns every note of every layer of the report.
func verifyLadderAllNotes(report *verifymodels.VerifyReport) []string {
	notes := []string{}
	if report == nil {
		return notes
	}
	for _, layerName := range []string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4} {
		notes = append(notes, report.Layers[layerName].Notes...)
	}
	return notes
}

// verifyLadderHasNote reports whether one of the notes contains the text.
func verifyLadderHasNote(notes []string, text string) bool {
	for _, note := range notes {
		if strings.Contains(note, text) {
			return true
		}
	}
	return false
}

// verifyLadderFindNode returns the L1 result of a node.
func verifyLadderFindNode(report *verifymodels.VerifyReport, nodeID string) (verifymodels.NodeResult, bool) {
	if report == nil {
		return verifymodels.NodeResult{}, false
	}
	for _, node := range report.Layers[verifymodels.LayerL1].Nodes {
		if node.ID == nodeID {
			return node, true
		}
	}
	return verifymodels.NodeResult{}, false
}

// verifyLadderLayerNames returns the layer names of the report in ladder order.
func verifyLadderLayerNames(report *verifymodels.VerifyReport) []string {
	names := []string{}
	if report == nil {
		return names
	}
	for _, layerName := range []string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4, verifymodels.LayerL5} {
		if _, found := report.Layers[layerName]; found {
			names = append(names, layerName)
		}
	}
	return names
}

func (service *verifyLadderFakePhaseService) SetDifficulty(sharedmodels.ComplexityScore) error {
	return nil
}
func (service *verifyLadderFakePhaseService) SetThinkingFallback(string, string) error { return nil }
