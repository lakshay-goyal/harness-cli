package simulate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// simulationTestRunID is the run id the fixed clock (Sat 28 Nov 2026 09:00 UTC) and bytes 0a 1b 2c give.
const simulationTestRunID = "run-20261128T090000-0a1b2c"

// simulationTestProjectDirectory has a space on purpose (E34): it must reach node as one argument.
const simulationTestProjectDirectory = "/tmp/my project"

// simulationTestStateDirectory is <project>/.forge, the only FORGE_DIR simulate accepts.
const simulationTestStateDirectory = "/tmp/my project/.forge"

// simulationTestRandomBytes are the three random bytes every test run uses.
var simulationTestRandomBytes = []byte{0x0a, 0x1b, 0x2c}

// fakeSimulationNodeRunner records each request; on Run it writes S35-shaped outputs into the forge store under
// sim/<run id from --run-id>/ and returns the configured exit code, stderr or error.
type fakeSimulationNodeRunner struct {
	forgeStore     types.FileStore
	version        string
	versionError   error
	versionCalls   int
	exitCode       int
	stderr         string
	runError       error
	outputs        *simulationHarnessOutputs // nil writes nothing
	overrideFiles  map[string]string         // file name → content that replaces the encoded file
	omitFiles      map[string]bool           // file names not written
	cancelInRun    context.CancelFunc        // called inside Run before it returns
	runRequests    []types.NodeRunRequest
	planExistedRun []bool
	writeErrors    []error
}

// CheckVersion counts the call and returns the canned version.
func (runner *fakeSimulationNodeRunner) CheckVersion(ctx context.Context) (string, error) {
	runner.versionCalls++
	return runner.version, runner.versionError
}

// Run records the request, writes the outputs of the run and returns the canned answer.
func (runner *fakeSimulationNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.runRequests = append(runner.runRequests, request)
	runner.recordWhetherPlanExists(request.Arguments)
	if runner.cancelInRun != nil {
		runner.cancelInRun()
	}
	if runner.runError != nil {
		return types.NodeRunResult{}, runner.runError
	}
	if ctx.Err() != nil && runner.cancelInRun == nil {
		return types.NodeRunResult{}, ctx.Err()
	}
	runID := simulationArgumentAfter(request.Arguments, "--run-id")
	runner.writeOutputs(runID)
	return types.NodeRunResult{ExitCode: runner.exitCode, Stderr: []byte(runner.stderr)}, nil
}

// recordWhetherPlanExists notes whether the --faults file was already in the forge store when Run started.
func (runner *fakeSimulationNodeRunner) recordWhetherPlanExists(arguments []string) {
	planPath := simulationArgumentAfter(arguments, "--faults")
	if planPath == "" {
		return
	}
	relativePath := strings.TrimPrefix(planPath, simulationTestStateDirectory+"/")
	exists, err := runner.forgeStore.FileExists(relativePath)
	runner.planExistedRun = append(runner.planExistedRun, exists && err == nil)
}

// writeOutputs writes summary.json, ledger.jsonl and transcript.jsonl of the run, with the overrides applied.
func (runner *fakeSimulationNodeRunner) writeOutputs(runID string) {
	files := map[string]string{}
	if runner.outputs != nil {
		files = runner.outputs.encode(runID)
	}
	for fileName, content := range runner.overrideFiles {
		files[fileName] = content
	}
	for fileName, content := range files {
		if runner.omitFiles[fileName] {
			continue
		}
		if err := runner.forgeStore.WriteFile("sim/"+runID+"/"+fileName, []byte(content)); err != nil {
			runner.writeErrors = append(runner.writeErrors, err)
		}
	}
}

// simulationArgumentAfter returns the argument after a flag, or "" when the flag is absent.
func simulationArgumentAfter(arguments []string, flag string) string {
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == flag {
			return arguments[index+1]
		}
	}
	return ""
}

// simulationFakePhaseService records StartPhase and BlockPhase and returns canned errors.
type simulationFakePhaseService struct {
	types.PhaseService
	startError    error
	blockError    error
	startedPhases []sharedmodels.ProjectPhase
	blockedPhases []sharedmodels.ProjectPhase
	blockReasons  []string
}

// StartPhase records the phase and returns the canned error.
func (service *simulationFakePhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	service.startedPhases = append(service.startedPhases, phase)
	return service.startError
}

// BlockPhase records the phase and reason and returns the canned error.
func (service *simulationFakePhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	service.blockedPhases = append(service.blockedPhases, phase)
	service.blockReasons = append(service.blockReasons, reason)
	return service.blockError
}

// simulationFakeSpecService returns a fixed spec or error.
type simulationFakeSpecService struct {
	types.SpecService
	spec         *designmodels.WorkflowSpec
	getError     error
	getSpecPaths []string
}

// GetSpec records the path and returns the fixed spec or error.
func (service *simulationFakeSpecService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	service.getSpecPaths = append(service.getSpecPaths, path)
	return service.spec, service.getError
}

// SpecHash returns the fixed test hash used by the n8n fixture product.
func (service *simulationFakeSpecService) SpecHash(*designmodels.WorkflowSpec) (string, error) {
	return strings.Repeat("a", 64), nil
}

// simulationFakeIntentService returns a fixed intent or error.
type simulationFakeIntentService struct {
	types.IntentService
	intent   *intakemodels.IntentContract
	getError error
}

// GetIntent returns the fixed intent or error.
func (service *simulationFakeIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return service.intent, service.getError
}

// simulationPathFailingFileStore is a memory store whose writes fail for paths that contain failingPart.
type simulationPathFailingFileStore struct {
	*storage.MemoryFileStore
	failingPart string
}

// WriteFile fails for the chosen paths and writes to memory otherwise.
func (store *simulationPathFailingFileStore) WriteFile(relativePath string, data []byte) error {
	if strings.Contains(relativePath, store.failingPart) {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// simulationExistsFailingFileStore is a memory store whose FileExists always fails (not "not found").
type simulationExistsFailingFileStore struct {
	*storage.MemoryFileStore
}

// FileExists always fails.
func (store *simulationExistsFailingFileStore) FileExists(string) (bool, error) {
	return false, testutil.ErrDiskFull
}

// simulationHarnessOutputs is what the fake harness writes for one run.
type simulationHarnessOutputs struct {
	summary    verifymodels.SimulationSummary
	ledger     []verifymodels.LedgerEntry
	transcript []verifymodels.TranscriptEvent
}

// encode returns the three files as S35 writes them. A blank summary run id becomes the run's id.
func (outputs *simulationHarnessOutputs) encode(runID string) map[string]string {
	summary := outputs.summary
	if summary.RunID == "" {
		summary.RunID = runID
	}
	summaryBytes, summaryError := json.Marshal(summary)
	ledgerText, ledgerError := simulationEncodeLines(outputs.ledger)
	transcriptText, transcriptError := simulationEncodeEvents(outputs.transcript)
	if err := errors.Join(summaryError, ledgerError, transcriptError); err != nil {
		return map[string]string{"summary.json": "encoding failed: " + err.Error()}
	}
	return map[string]string{
		verifymodels.SimulationSummaryFileName:    string(summaryBytes),
		verifymodels.SimulationLedgerFileName:     ledgerText,
		verifymodels.SimulationTranscriptFileName: transcriptText,
	}
}

// simulationEncodeLines returns the ledger entries as JSONL with a final newline.
func simulationEncodeLines(entries []verifymodels.LedgerEntry) (string, error) {
	var text strings.Builder
	for _, entry := range entries {
		line, err := json.Marshal(entry)
		if err != nil {
			return "", err
		}
		text.Write(line)
		text.WriteString("\n")
	}
	return text.String(), nil
}

// simulationEncodeEvents returns the transcript events as JSONL with a final newline.
func simulationEncodeEvents(events []verifymodels.TranscriptEvent) (string, error) {
	var text strings.Builder
	for _, event := range events {
		line, err := json.Marshal(event)
		if err != nil {
			return "", err
		}
		text.Write(line)
		text.WriteString("\n")
	}
	return text.String(), nil
}

// simulationFireRunID is the fire run id the fake harness gives the fire at that time.
func simulationFireRunID(fire int, at time.Time) string {
	return fmt.Sprintf("run-%s-%06x", at.UTC().Format("20060102T150405"), fire)
}

// simulationFireFinished returns one fire_finished event.
func simulationFireFinished(sequence int, fire int, at time.Time, attempt int, status string) verifymodels.TranscriptEvent {
	data, _ := json.Marshal(verifymodels.FireFinishedData{Fire: fire, FireRunID: simulationFireRunID(fire, at), Attempt: attempt, Status: status}) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	return verifymodels.TranscriptEvent{SchemaVersion: 1, Seq: sequence, At: at.Add(time.Second), Type: verifymodels.TranscriptFireFinished, Data: data}
}

// simulationOutputsForTimes returns a completed run with one successful fire and one publish post per time,
// keys post-1…post-n.
func simulationOutputsForTimes(times []time.Time) *simulationHarnessOutputs {
	outputs := &simulationHarnessOutputs{
		summary: verifymodels.SimulationSummary{
			SchemaVersion: 1, Workflow: "x-scheduled-posts", WorkflowVersion: "1", Status: verifymodels.SimulationStatusCompleted,
			Window: "7d", Start: testutil.FixedTime, End: testutil.FixedTime.Add(7 * 24 * time.Hour), TimeZone: "Europe/London", Seed: 1,
			Fires:          verifymodels.SimulationFireCounts{Planned: len(times), Succeeded: len(times)},
			FaultsInjected: map[string]int{},
			Ledger:         verifymodels.SimulationLedgerStats{Entries: len(times), DuplicateKeys: []string{}},
			Failures:       []verifymodels.SimulationFailure{},
		},
		ledger:     []verifymodels.LedgerEntry{},
		transcript: []verifymodels.TranscriptEvent{},
	}
	for index, at := range times {
		fire := index + 1
		outputs.ledger = append(outputs.ledger, verifymodels.LedgerEntry{
			SchemaVersion: 1, At: at, RunID: simulationFireRunID(fire, at), NodeID: "publish", Connector: "x",
			Operation: "posts.create", Effects: sharedmodels.EffectExternalWrite,
			Payload:        json.RawMessage(fmt.Sprintf(`{"text":"Post number %d"}`, fire)),
			IdempotencyKey: fmt.Sprintf("post-%d", fire),
		})
		outputs.transcript = append(outputs.transcript, simulationFireFinished(fire, fire, at, 1, verifymodels.FireStatusSucceeded))
	}
	return outputs
}

// simulationWeekdayPostTimes is the x-posting week: 09:00, 13:00, 18:00 UTC from Mon 30 Nov to Fri 4 Dec 2026.
func simulationWeekdayPostTimes() []time.Time {
	times := []time.Time{}
	for day := 30; day <= 34; day++ {
		for _, hour := range []int{9, 13, 18} {
			times = append(times, time.Date(2026, 11, day, hour, 0, 0, 0, time.UTC))
		}
	}
	return times
}

// simulationXPostingOutputs is the fake harness's x-posting week: 15 posts, 15 fires, all succeeded.
func simulationXPostingOutputs() *simulationHarnessOutputs {
	return simulationOutputsForTimes(simulationWeekdayPostTimes())
}

// simulationFailFire marks one fire failed (the post was already written, a later step failed).
func simulationFailFire(outputs *simulationHarnessOutputs, fire int, reason string) string {
	at := outputs.ledger[fire-1].At
	fireRunID := simulationFireRunID(fire, at)
	outputs.summary.Fires.Succeeded--
	outputs.summary.Fires.Failed++
	outputs.summary.Failures = append(outputs.summary.Failures, verifymodels.SimulationFailure{
		Fire: fire, FireRunID: fireRunID, ScheduledAt: at, Reason: reason, Message: "X answered 503 three times",
	})
	outputs.transcript[fire-1] = simulationFireFinished(fire, fire, at, 1, verifymodels.FireStatusFailed)
	return fireRunID
}

// simulationNotifyEntry is a ledger entry that tells the owner about a failed fire.
func simulationNotifyEntry(fireRunID string, connector string) verifymodels.LedgerEntry {
	return verifymodels.LedgerEntry{
		SchemaVersion: 1, At: time.Date(2026, 12, 2, 9, 5, 0, 0, time.UTC), RunID: fireRunID, NodeID: "notify_owner",
		Connector: connector, Operation: "chat.postMessage", Effects: sharedmodels.EffectExternalWrite,
		Payload: json.RawMessage(`{"text":"a run failed"}`), IdempotencyKey: "notify-" + fireRunID,
	}
}

// simulationXPostingSpec is the x-posting spec of the §7 fixture.
func simulationXPostingSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "x-scheduled-posts",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"},
		Nodes: []designmodels.SpecNode{
			{ID: "next_post", Kind: designmodels.NodeKindAction, Uses: "mcp:google-sheets/read_rows", Effects: designmodels.NodeEffectRead},
			{ID: "publish", Kind: designmodels.NodeKindAction, Uses: "mcp:x/create_post", Effects: designmodels.NodeEffectExternalWrite,
				IdempotencyKey: "row.row_id", Replay: designmodels.NodeReplaySafe, Covers: []string{"SC1", "SC2"}},
		},
		Edges:   [][2]string{{"next_post", "publish"}},
		OnError: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"},
	}
}

// simulationXPostingIntent is the x-posting intent with SC1 and SC2 as simulated-clock criteria and SC3 judged.
func simulationXPostingIntent() *intakemodels.IntentContract {
	intent := testutil.NewXPostingIntent()
	intent.SuccessCriteria = []intakemodels.SuccessCriterion{
		{ID: "SC1", Text: "≤ 3 posts per weekday", Check: intakemodels.CriterionCheckSimulatedClock},
		{ID: "SC2", Text: "exactly 15 posts on weekdays and 0 on weekends", Check: intakemodels.CriterionCheckSimulatedClock},
		{ID: "SC3", Text: "drafts match the brand voice", Check: intakemodels.CriterionCheckJudge, Rubric: "rubrics/voice.md"},
	}
	return intent
}

// simulationServiceFixture holds every fake one simulation service test needs.
type simulationServiceFixture struct {
	phaseService           *simulationFakePhaseService
	specService            *simulationFakeSpecService
	intentService          *simulationFakeIntentService
	nodeRunner             *fakeSimulationNodeRunner
	secretService          types.SecretEnvFileService // nil by default: the harness gets Forge's own environment
	environmentCheck       types.ProductEnvironmentChecker
	proofService           types.ProofService
	n8nContainer           types.N8nContainerRunner
	forgeStore             types.FileStore
	projectStore           types.FileStore
	eventSink              *testutil.RecordingEventSink
	frameworkChangeService *testutil.FakeFrameworkChangeService
	settings               types.SimulationSettings
	clock                  func() time.Time
	logOutput              *bytes.Buffer
}

// newSimulationServiceFixture returns fakes for a passing x-posting week: built project, node v22.18.0.
func newSimulationServiceFixture(t *testing.T) *simulationServiceFixture {
	t.Helper()

	projectStore := storage.NewMemoryFileStore()
	if err := projectStore.WriteFile(verifymodels.CompiledEntryFile, []byte("// main\n")); err != nil {
		t.Fatalf("could not write src/main.ts: %v", err)
	}
	return &simulationServiceFixture{
		phaseService:  &simulationFakePhaseService{},
		specService:   &simulationFakeSpecService{spec: simulationXPostingSpec()},
		intentService: &simulationFakeIntentService{intent: simulationXPostingIntent()},
		nodeRunner:    &fakeSimulationNodeRunner{version: "v22.18.0", outputs: simulationXPostingOutputs()},
		forgeStore:    storage.NewMemoryFileStore(),
		projectStore:  projectStore,
		eventSink:     &testutil.RecordingEventSink{},
		settings: types.SimulationSettings{
			ProjectDirectory: simulationTestProjectDirectory,
			StateDirectory:   simulationTestStateDirectory,
			RandomSource:     bytes.NewReader(simulationTestRandomBytes),
			NodeCommand:      "node",
		},
		clock:                  testutil.FixedClock(),
		logOutput:              &bytes.Buffer{},
		frameworkChangeService: &testutil.FakeFrameworkChangeService{},
	}
}

// build makes the simulation service from the fixture on a real repository.
func (fixture *simulationServiceFixture) build() types.SimulationService {
	fixture.nodeRunner.forgeStore = fixture.forgeStore
	simulationRepository := simulaterepositories.NewSimulationRepository(fixture.forgeStore, fixture.projectStore)
	logger := slog.New(slog.NewJSONHandler(fixture.logOutput, &slog.HandlerOptions{Level: slog.LevelDebug}))
	dependencies := types.SimulationDependencies{
		PhaseService:              fixture.phaseService,
		SpecService:               fixture.specService,
		IntentService:             fixture.intentService,
		SimulationRepository:      simulationRepository,
		NodeRunner:                fixture.nodeRunner,
		SecretEnvFileService:      fixture.secretService,
		FrameworkChangeService:    fixture.frameworkChangeService,
		EventSink:                 fixture.eventSink,
		EventRunID:                func() string { return "run-simulate-progress" },
		ProductEnvironmentChecker: fixture.environmentCheck,
		ProofService:              fixture.proofService,
		ProjectFileStore:          fixture.projectStore,
		N8nContainer:              fixture.n8nContainer,
	}
	return simulate.NewSimulationService(dependencies, fixture.settings, logger, fixture.clock)
}

// savedRun reads sim/<run id>/result.json back, failing the test when it is missing.
func (fixture *simulationServiceFixture) savedRun(t *testing.T, runID string) *verifymodels.SimulationRun {
	t.Helper()

	run, err := simulaterepositories.NewSimulationOutputReader(fixture.forgeStore).FindRun(runID)
	if err != nil {
		t.Fatalf("expected a saved result.json for %s, got %v", runID, err)
	}
	return run
}

// simulationFindAssertion returns the assertion with that id, failing the test when there is none.
func simulationFindAssertion(t *testing.T, run *verifymodels.SimulationRun, assertionID string) verifymodels.LedgerAssertionResult {
	t.Helper()

	for _, assertion := range run.Assertions {
		if assertion.ID == assertionID {
			return assertion
		}
	}
	t.Fatalf("expected assertion %s, got %+v", assertionID, run.Assertions)
	return verifymodels.LedgerAssertionResult{}
}

// simulationHasAssertion says whether the run has an assertion with that id.
func simulationHasAssertion(run *verifymodels.SimulationRun, assertionID string) bool {
	for _, assertion := range run.Assertions {
		if assertion.ID == assertionID {
			return true
		}
	}
	return false
}

// simulationFindCriterion returns the criterion result with that id and whether there is one.
func simulationFindCriterion(layer verifymodels.LayerResult, criterionID string) (verifymodels.CriterionResult, bool) {
	for _, criterion := range layer.Criteria {
		if criterion.ID == criterionID {
			return criterion, true
		}
	}
	return verifymodels.CriterionResult{}, false
}

// simulationNotesContain says whether any layer note contains the text.
func simulationNotesContain(notes []string, text string) bool {
	for _, note := range notes {
		if strings.Contains(note, text) {
			return true
		}
	}
	return false
}

// simulationExpectNothingSaved fails the test when a plan, result or latest pointer of the run was written.
func simulationExpectNothingSaved(t *testing.T, forgeStore types.FileStore, runID string) {
	t.Helper()

	for _, relativePath := range []string{"sim/latest.json", "sim/" + runID + "/result.json", "sim/fault-plans/" + runID + ".json"} {
		exists, _ := forgeStore.FileExists(relativePath)
		if exists {
			t.Errorf("expected %s not to be written", relativePath)
		}
	}
}

// simulationExpectHarnessNotStarted fails the test when node's Run was called.
func simulationExpectHarnessNotStarted(t *testing.T, fixture *simulationServiceFixture) {
	t.Helper()

	if len(fixture.nodeRunner.runRequests) != 0 {
		t.Errorf("expected the harness not to start, got %d runs", len(fixture.nodeRunner.runRequests))
	}
}

// CurrentState returns the default state for this test phase service.
func (service *simulationFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Phase: sharedmodels.PhaseVerify}, nil
}
