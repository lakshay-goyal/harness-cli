package verify_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// holisticTestRunID is the simulation run every holistic judge test judges.
const holisticTestRunID = "run-20261130T000000-a1b2c3"

// holisticTestWorkflow is the workflow name the simulation summary carries.
const holisticTestWorkflow = "x_posting"

// holisticTestFailureRunID is the fire run id of the one failed fire in the standard summary.
const holisticTestFailureRunID = "run-20261202T130000-9a41d2"

// holisticTestRecordPath is where the judge record of holisticTestRunID is saved.
const holisticTestRecordPath = "judge/holistic/" + holisticTestRunID + ".json"

// holisticTestSimulationFolder is the folder of the judged simulation inside FORGE_DIR.
const holisticTestSimulationFolder = "sim/" + holisticTestRunID + "/"

// The fixed layer notes of spec §4.6 and R03.
const (
	holisticNoAgreementNote = "no human labels could be compared for this run, so judge–human agreement is unknown"
	holisticMissingGapsNote = "research/gaps.json is missing, so no adopted gaps were given to the judge"
	holisticNoCriteriaNote  = "the intent has no success criteria, so there is nothing to judge"
	holisticFallbackNote    = "the judge fell back to the core judge (anthropic) because codex is missing"
)

// holisticTestJudgeRunIDPattern is the judge run id the fixed clock (28 Nov 2026 09:00 UTC) gives.
var holisticTestJudgeRunIDPattern = regexp.MustCompile(`^run-20261128T090000-[0-9a-f]{6}$`)

// errHolisticJudgeOutOfAnswers is what the fake judge returns when a test gave it too few answers.
var errHolisticJudgeOutOfAnswers = errors.New("the holistic test judge has no answer left")

// holisticJudgeAnswer is one canned answer of the fake judge. cancel, when set, is called before answering.
type holisticJudgeAnswer struct {
	verdict     string
	modelFamily string
	fellBack    bool
	usage       eventadapters.Usage
	err         error
	cancel      context.CancelFunc
}

// holisticRecordingJudgeAdapter returns queued answers in order and keeps every request it was sent.
type holisticRecordingJudgeAdapter struct {
	answers  []holisticJudgeAnswer
	requests []judgeadapters.JudgeRequest
}

// Judge records the request and returns the next canned answer.
func (judge *holisticRecordingJudgeAdapter) Judge(ctx context.Context, request judgeadapters.JudgeRequest) (judgeadapters.JudgeResult, error) {
	judge.requests = append(judge.requests, request)
	attemptIndex := len(judge.requests) - 1
	if attemptIndex >= len(judge.answers) {
		return judgeadapters.JudgeResult{}, errHolisticJudgeOutOfAnswers
	}
	answer := judge.answers[attemptIndex]
	if answer.cancel != nil {
		answer.cancel()
	}
	if answer.err != nil {
		return judgeadapters.JudgeResult{}, answer.err
	}
	return judgeadapters.JudgeResult{
		VerdictJSON: json.RawMessage(answer.verdict),
		ModelFamily: answer.modelFamily,
		FellBack:    answer.fellBack,
		Usage:       answer.usage,
	}, nil
}

// holisticFixedLabelSource returns fixed human labels or a fixed error, and counts its calls.
type holisticFixedLabelSource struct {
	labels []verify.HumanLabel
	err    error
	calls  int
}

// FindHumanLabels returns the fixed labels or error.
func (source *holisticFixedLabelSource) FindHumanLabels(simulationRunID string) ([]verify.HumanLabel, error) {
	source.calls++
	return source.labels, source.err
}

// holisticReadRecordingStore wraps a store and records every path that is read, checked or listed.
type holisticReadRecordingStore struct {
	storage.FileStore
	readPaths []string
}

// ReadFile records the path, then reads from the wrapped store.
func (store *holisticReadRecordingStore) ReadFile(relativePath string) ([]byte, error) {
	store.readPaths = append(store.readPaths, relativePath)
	return store.FileStore.ReadFile(relativePath)
}

// FileExists records the path, then asks the wrapped store.
func (store *holisticReadRecordingStore) FileExists(relativePath string) (bool, error) {
	store.readPaths = append(store.readPaths, relativePath)
	return store.FileStore.FileExists(relativePath)
}

// ListFiles records the folder, then lists the wrapped store.
func (store *holisticReadRecordingStore) ListFiles(relativeDirectory string) ([]string, error) {
	store.readPaths = append(store.readPaths, relativeDirectory)
	return store.FileStore.ListFiles(relativeDirectory)
}

// holisticWriteFailingStore fails every write whose path starts with failingPrefix.
type holisticWriteFailingStore struct {
	storage.FileStore
	failingPrefix string
}

// WriteFile fails with testutil.ErrDiskFull under failingPrefix and writes everything else.
func (store holisticWriteFailingStore) WriteFile(relativePath string, data []byte) error {
	if strings.HasPrefix(relativePath, store.failingPrefix) {
		return testutil.ErrDiskFull
	}
	return store.FileStore.WriteFile(relativePath, data)
}

// holisticReadFailingStore fails reads of one path with a fixed raw error.
type holisticReadFailingStore struct {
	storage.FileStore
	failingPath string
	failure     error
}

// ReadFile returns the fixed failure for failingPath and reads everything else.
func (store holisticReadFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == store.failingPath {
		return nil, store.failure
	}
	return store.FileStore.ReadFile(relativePath)
}

// holisticTestRig is one service with its recording store, fake judge, fake labels and log buffer.
type holisticTestRig struct {
	memoryStore *storage.MemoryFileStore
	store       *holisticReadRecordingStore
	judge       *holisticRecordingJudgeAdapter
	labels      *holisticFixedLabelSource
	logs        *bytes.Buffer
	service     verify.HolisticJudgeService
}

// newHolisticTestService builds the real service with real S04, S06 and S44 pieces on one store.
func newHolisticTestService(fileStore storage.FileStore, judge judgeadapters.JudgeAdapter, labelSource verify.HumanLabelSource, logger *slog.Logger, clock func() time.Time) verify.HolisticJudgeService {
	intentService := intake.NewIntentService(intakerepositories.NewIntentRepository(fileStore), testutil.DiscardLogger())
	return verify.NewHolisticJudgeService(
		intentService,
		researchrepositories.NewResearchRepository(fileStore),
		simulaterepositories.NewSimulationOutputReader(fileStore),
		verifyrepositories.NewHolisticJudgeRepository(fileStore),
		labelSource,
		judge,
		logger,
		clock,
	)
}

// newHolisticBufferLogger returns a text logger at debug level that writes into the returned buffer.
func newHolisticBufferLogger() (*slog.Logger, *bytes.Buffer) {
	buffer := &bytes.Buffer{}
	handler := slog.NewTextHandler(buffer, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(handler), buffer
}

// newHolisticRigOnStore builds a rig whose service reads and writes through fileStore.
func newHolisticRigOnStore(memoryStore *storage.MemoryFileStore, fileStore storage.FileStore, answers ...holisticJudgeAnswer) *holisticTestRig {
	recordingStore := &holisticReadRecordingStore{FileStore: fileStore}
	judge := &holisticRecordingJudgeAdapter{answers: answers}
	labels := &holisticFixedLabelSource{}
	logger, logs := newHolisticBufferLogger()
	service := newHolisticTestService(recordingStore, judge, labels, logger, testutil.FixedClock())
	return &holisticTestRig{memoryStore: memoryStore, store: recordingStore, judge: judge, labels: labels, logs: logs, service: service}
}

// newHolisticStandardRig builds a rig on a memory store that holds the standard project.
func newHolisticStandardRig(t *testing.T, answers ...holisticJudgeAnswer) *holisticTestRig {
	t.Helper()

	memoryStore := storage.NewMemoryFileStore()
	holisticWriteStandardProject(t, memoryStore)
	return newHolisticRigOnStore(memoryStore, memoryStore, answers...)
}

// newHolisticTestIntent is the §4.4 intent: SC1 deterministic, SC2 judged against a rubric.
func newHolisticTestIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Post three times each weekday about my product",
		OwnerTimezone: "Europe/Berlin",
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "weekday 09:00"},
		Autonomy:      intakemodels.AutonomyApproveEach,
		Constraints:   []string{"never post on weekends"},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "no post is published twice", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC2", Text: "drafts keep a professional tone", Check: intakemodels.CriterionCheckJudge, Rubric: "rubric/voice.md"},
		},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: 5},
		FailurePolicy: intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error"}},
	}
}

// holisticSaveIntent saves an intent through the real S04 repository.
func holisticSaveIntent(t *testing.T, fileStore storage.FileStore, intent *intakemodels.IntentContract) {
	t.Helper()

	if err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent for the test: %v", err)
	}
}

// holisticSaveGaps saves a gap list through the real S06 repository.
func holisticSaveGaps(t *testing.T, fileStore storage.FileStore, gaps []researchmodels.Gap) {
	t.Helper()

	if err := researchrepositories.NewResearchRepository(fileStore).SaveGaps(testutil.NewTestGapList(gaps)); err != nil {
		t.Fatalf("could not save the gaps for the test: %v", err)
	}
}

// holisticStandardGaps are one pending, one adopted (the §4.4 G2) and one rejected gap.
func holisticStandardGaps() []researchmodels.Gap {
	adoptedGap := researchmodels.Gap{ID: "G2", Severity: researchmodels.GapSeverityMust, RequestSays: "post at 9:00", PracticeSays: "honor X rate limits (C7)", ClaimIDs: []string{"C7"}, Decision: researchmodels.GapDecisionAdopted}
	return []researchmodels.Gap{
		testutil.NewTestGap("G1", researchmodels.GapSeverityShould, researchmodels.GapDecisionPending),
		adoptedGap,
		testutil.NewTestGap("G3", researchmodels.GapSeverityCould, researchmodels.GapDecisionRejected),
	}
}

// holisticLedgerLine is one S27 ledger line whose payload names its 1-based line number.
func holisticLedgerLine(lineNumber int) string {
	return fmt.Sprintf(`{"schema_version":1,"at":"2026-11-30T09:00:30Z","run_id":"run-20261130T090000-5f0c3e","node_id":"publish","connector":"x","operation":"posts.create","effects":"external_write","payload":{"text":"post number %d"},"idempotency_key":"key-%d"}`, lineNumber, lineNumber)
}

// holisticLedgerLines returns count ledger lines numbered from 1.
func holisticLedgerLines(count int) []string {
	lines := []string{}
	for lineNumber := 1; lineNumber <= count; lineNumber++ {
		lines = append(lines, holisticLedgerLine(lineNumber))
	}
	return lines
}

// holisticStandardTranscriptLines are a run start, a successful fire and one injected fault (seq 3).
func holisticStandardTranscriptLines() []string {
	return []string{
		`{"schema_version":1,"seq":1,"at":"2026-11-30T09:00:00Z","type":"run_started","data":{}}`,
		`{"schema_version":1,"seq":2,"at":"2026-11-30T09:00:00Z","type":"fire_finished","data":{"fire":1,"fire_run_id":"run-20261130T090000-5f0c3e","attempt":1,"status":"succeeded"}}`,
		`{"schema_version":1,"seq":3,"at":"2026-11-30T09:00:00Z","type":"fault_injected","data":{"kind":"429"}}`,
	}
}

// holisticStandardFailures is the one failed fire of the §4.4 example.
func holisticStandardFailures() []verifymodels.SimulationFailure {
	return []verifymodels.SimulationFailure{{
		Fire:        6,
		FireRunID:   holisticTestFailureRunID,
		ScheduledAt: time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC),
		Reason:      "retry_exhausted",
		Message:     "RetryExhaustedError: gave up after 4 attempts",
	}}
}

// holisticSummaryJSON encodes an S35 summary for runID with the given status and failures.
func holisticSummaryJSON(t *testing.T, runID string, status string, failures []verifymodels.SimulationFailure) string {
	t.Helper()

	summary := verifymodels.SimulationSummary{
		SchemaVersion: verifymodels.CurrentSimulationSchemaVersion,
		RunID:         runID,
		Workflow:      holisticTestWorkflow,
		Status:        status,
		Window:        "7d",
		Fires:         verifymodels.SimulationFireCounts{Planned: 15, Succeeded: 14, Failed: 1},
		Restarts:      1,
		Failures:      failures,
	}
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("could not encode the summary: %v", err)
	}
	return string(data)
}

// holisticWriteSimulationFixture writes S35 output files of runID. A nil line list or an empty summary
// leaves that file out, so the S44 reader sees it as missing.
func holisticWriteSimulationFixture(t *testing.T, fileStore storage.FileStore, runID string, ledgerLines []string, transcriptLines []string, summaryJSON string) {
	t.Helper()

	folder := "sim/" + runID + "/"
	if summaryJSON != "" {
		holisticWriteTestFile(t, fileStore, folder+verifymodels.SimulationSummaryFileName, summaryJSON)
	}
	if ledgerLines != nil {
		holisticWriteTestFile(t, fileStore, folder+verifymodels.SimulationLedgerFileName, holisticJoinLines(ledgerLines))
	}
	if transcriptLines != nil {
		holisticWriteTestFile(t, fileStore, folder+verifymodels.SimulationTranscriptFileName, holisticJoinLines(transcriptLines))
	}
}

// holisticJoinLines joins JSONL lines, each ending with a newline.
func holisticJoinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// holisticWriteTestFile writes one file into the store or stops the test.
func holisticWriteTestFile(t *testing.T, fileStore storage.FileStore, relativePath string, content string) {
	t.Helper()

	if err := fileStore.WriteFile(relativePath, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// holisticWriteStandardProject writes the intent, three gaps and a completed simulation with 3 ledger lines.
func holisticWriteStandardProject(t *testing.T, fileStore storage.FileStore) {
	t.Helper()

	holisticWriteProjectWithLedger(t, fileStore, 3)
}

// holisticWriteProjectWithLedger writes the standard project with ledgerCount ledger lines.
func holisticWriteProjectWithLedger(t *testing.T, fileStore storage.FileStore, ledgerCount int) {
	t.Helper()

	holisticSaveIntent(t, fileStore, newHolisticTestIntent())
	holisticSaveGaps(t, fileStore, holisticStandardGaps())
	summaryJSON := holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusCompleted, holisticStandardFailures())
	holisticWriteSimulationFixture(t, fileStore, holisticTestRunID, holisticLedgerLines(ledgerCount), holisticStandardTranscriptLines(), summaryJSON)
}

// holisticTestVerdict is a judge answer in the §4.1 schema shape, for encoding in tests.
type holisticTestVerdict struct {
	Criteria []holisticTestCriterion `json:"criteria"`
	Risks    []holisticTestRisk      `json:"unstated_expectation_risks"`
	Outputs  []holisticTestRating    `json:"outputs"`
}

// holisticTestCriterion is one criteria[] entry of a test verdict.
type holisticTestCriterion struct {
	ID        string   `json:"id"`
	Verdict   string   `json:"verdict"`
	Evidence  string   `json:"evidence"`
	OutputIDs []string `json:"output_ids"`
}

// holisticTestRisk is one unstated_expectation_risks[] entry of a test verdict.
type holisticTestRisk struct {
	Risk      string   `json:"risk"`
	Evidence  string   `json:"evidence"`
	OutputIDs []string `json:"output_ids"`
}

// holisticTestRating is one outputs[] entry of a test verdict.
type holisticTestRating struct {
	OutputID   string `json:"output_id"`
	Acceptable bool   `json:"acceptable"`
	Reason     string `json:"reason"`
}

// holisticEncodeVerdict encodes a test verdict with every list as [] rather than null.
func holisticEncodeVerdict(t *testing.T, verdict holisticTestVerdict) string {
	t.Helper()

	if verdict.Criteria == nil {
		verdict.Criteria = []holisticTestCriterion{}
	}
	if verdict.Risks == nil {
		verdict.Risks = []holisticTestRisk{}
	}
	if verdict.Outputs == nil {
		verdict.Outputs = []holisticTestRating{}
	}
	for index := range verdict.Criteria {
		if verdict.Criteria[index].OutputIDs == nil {
			verdict.Criteria[index].OutputIDs = []string{}
		}
	}
	for index := range verdict.Risks {
		if verdict.Risks[index].OutputIDs == nil {
			verdict.Risks[index].OutputIDs = []string{}
		}
	}
	data, err := json.Marshal(verdict)
	if err != nil {
		t.Fatalf("could not encode the verdict: %v", err)
	}
	return string(data)
}

// holisticAllPassVerdict is a valid verdict: SC1 and SC2 pass, no risks, no ratings.
func holisticAllPassVerdict(t *testing.T) string {
	t.Helper()

	return holisticEncodeVerdict(t, holisticTestVerdict{Criteria: []holisticTestCriterion{
		{ID: "SC1", Verdict: "pass"},
		{ID: "SC2", Verdict: "pass"},
	}})
}

// holisticVerdictAnswer is a judge answer from the codex (openai) judge.
func holisticVerdictAnswer(verdict string) holisticJudgeAnswer {
	return holisticJudgeAnswer{verdict: verdict, modelFamily: judgeadapters.ModelFamilyOpenAI}
}

// holisticErrorAnswer is a judge answer that fails with err.
func holisticErrorAnswer(err error) holisticJudgeAnswer {
	return holisticJudgeAnswer{err: err}
}

// holisticMaterialsOf decodes the materials the judge was sent on one attempt.
func holisticMaterialsOf(t *testing.T, judge *holisticRecordingJudgeAdapter, attemptIndex int) map[string]any {
	t.Helper()

	if attemptIndex >= len(judge.requests) {
		t.Fatalf("expected at least %d judge requests, got %d", attemptIndex+1, len(judge.requests))
	}
	materials := map[string]any{}
	if err := json.Unmarshal(judge.requests[attemptIndex].MaterialsJSON, &materials); err != nil {
		t.Fatalf("the materials are not one JSON object: %v", err)
	}
	return materials
}

// holisticObjectField returns object[key] as an object or stops the test.
func holisticObjectField(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()

	value, isObject := object[key].(map[string]any)
	if !isObject {
		t.Fatalf("expected %q to be an object, got %#v", key, object[key])
	}
	return value
}

// holisticListField returns object[key] as a list or stops the test.
func holisticListField(t *testing.T, object map[string]any, key string) []any {
	t.Helper()

	value, isList := object[key].([]any)
	if !isList {
		t.Fatalf("expected %q to be a list, got %#v", key, object[key])
	}
	return value
}

// holisticOutputIDs lists the output_id of every materials output, in order.
func holisticOutputIDs(t *testing.T, outputs []any) []string {
	t.Helper()

	outputIDs := []string{}
	for _, output := range outputs {
		outputObject, isObject := output.(map[string]any)
		if !isObject {
			t.Fatalf("expected every output to be an object, got %#v", output)
		}
		outputID, _ := outputObject["output_id"].(string)
		outputIDs = append(outputIDs, outputID)
	}
	return outputIDs
}

// holisticReadRecord decodes the saved judge record of holisticTestRunID.
func holisticReadRecord(t *testing.T, fileStore storage.FileStore) (map[string]any, []byte) {
	t.Helper()

	data, err := fileStore.ReadFile(holisticTestRecordPath)
	if err != nil {
		t.Fatalf("expected a judge record at %s, got %v", holisticTestRecordPath, err)
	}
	record := map[string]any{}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("the judge record is not one JSON object: %v", err)
	}
	return record, data
}

// holisticRecordExists reports whether a judge record of holisticTestRunID was saved.
func holisticRecordExists(t *testing.T, fileStore storage.FileStore) bool {
	t.Helper()

	exists, err := fileStore.FileExists(holisticTestRecordPath)
	if err != nil {
		t.Fatalf("could not check the judge record: %v", err)
	}
	return exists
}

// holisticAttemptOutcomes lists attempts[].outcome of a decoded record.
func holisticAttemptOutcomes(t *testing.T, record map[string]any) []string {
	t.Helper()

	outcomes := []string{}
	for _, attempt := range holisticListField(t, record, "attempts") {
		attemptObject, isObject := attempt.(map[string]any)
		if !isObject {
			t.Fatalf("expected every attempt to be an object, got %#v", attempt)
		}
		outcome, _ := attemptObject["outcome"].(string)
		outcomes = append(outcomes, outcome)
	}
	return outcomes
}

// holisticSHA256 is the lowercase hex SHA-256 of data.
func holisticSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// holisticCountLogLines counts log lines that hold every one of the given parts.
func holisticCountLogLines(logs string, parts ...string) int {
	count := 0
	for _, line := range strings.Split(logs, "\n") {
		if holisticLineHasAll(line, parts) {
			count++
		}
	}
	return count
}

// holisticLineHasAll reports whether line contains every part.
func holisticLineHasAll(line string, parts []string) bool {
	if line == "" {
		return false
	}
	for _, part := range parts {
		if !strings.Contains(line, part) {
			return false
		}
	}
	return true
}

// T01 (R02, R05, R22; E04, E08): outputs come from the S44 reader, ledger:<n> is Ledger[n-1], a missing ledger is
// empty, and only the intent, the gaps and sim/<id>/ files are read.
func TestJudgeSimulationReadsOutputsOnlyThroughTheSimulationOutputReader(t *testing.T) {
	allowedReadPaths := map[string]bool{
		"intent.yaml":        true,
		"research/gaps.json": true,
		holisticTestSimulationFolder + verifymodels.SimulationSummaryFileName:    true,
		holisticTestSimulationFolder + verifymodels.SimulationLedgerFileName:     true,
		holisticTestSimulationFolder + verifymodels.SimulationTranscriptFileName: true,
	}

	t.Run("ledger:3 is the third ledger line", func(t *testing.T) {
		rig := newHolisticStandardRig(t, holisticVerdictAnswer(holisticAllPassVerdict(t)))

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		simulation := holisticObjectField(t, holisticMaterialsOf(t, rig.judge, 0), "simulation")
		outputs := holisticListField(t, simulation, "outputs")
		if len(outputs) != 3 {
			t.Fatalf("expected 3 ledger outputs, got %d", len(outputs))
		}
		thirdOutput, _ := outputs[2].(map[string]any)
		entry, _ := thirdOutput["entry"].(map[string]any)
		payload, _ := entry["payload"].(map[string]any)
		if thirdOutput["output_id"] != "ledger:3" || payload["text"] != "post number 3" {
			t.Errorf("expected ledger:3 to hold the third ledger line, got %#v", thirdOutput)
		}
		for _, readPath := range rig.store.readPaths {
			if !allowedReadPaths[readPath] {
				t.Errorf("read %q, which is not the intent, the gaps or a sim/%s/ output file", readPath, holisticTestRunID)
			}
		}
	})

	t.Run("a missing ledger counts as no entries and the judge is still called", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticSaveIntent(t, memoryStore, newHolisticTestIntent())
		holisticSaveGaps(t, memoryStore, holisticStandardGaps())
		summaryJSON := holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusCompleted, nil)
		holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, nil, holisticStandardTranscriptLines(), summaryJSON)
		rig := newHolisticRigOnStore(memoryStore, memoryStore, holisticVerdictAnswer(holisticAllPassVerdict(t)))

		outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(rig.judge.requests) != 1 {
			t.Fatalf("expected one judge call, got %d", len(rig.judge.requests))
		}
		simulation := holisticObjectField(t, holisticMaterialsOf(t, rig.judge, 0), "simulation")
		if simulation["ledger_total"] != float64(0) {
			t.Errorf("expected ledger_total 0, got %#v", simulation["ledger_total"])
		}
		if outputs := holisticListField(t, simulation, "outputs"); len(outputs) != 0 {
			t.Errorf("expected outputs [], got %#v", outputs)
		}
		if outcome.Layer.JudgeHumanAgreement != nil {
			t.Errorf("expected no agreement without labels, got %v", *outcome.Layer.JudgeHumanAgreement)
		}
	})
}

// T03 (R01; E01, finder E02): a bad run id is ErrInvalidInput{run_id}, exit 2, and nothing is read.
func TestJudgeSimulationRejectsBadRunIdentifiersBeforeReading(t *testing.T) {
	testCases := []struct {
		name  string
		runID string
	}{
		{"empty", ""},
		{"parent folder", "../x"},
		{"too short", "run-1"},
		{"path separator", holisticTestRunID + "/../x"},
		{"backslash", `run-20261130T000000-a1b2c\`},
		{"folder prefix", "sim/" + holisticTestRunID},
		{"upper-case hex", "run-20261130T000000-A1B2C3"},
		{"unicode", "run-20261130T000000-a1b2cé"},
		{"NUL byte", "run-20261130T000000-a1b2c\x00"},
		{"very long", holisticTestRunID + strings.Repeat("0", 4000)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newHolisticStandardRig(t, holisticVerdictAnswer(holisticAllPassVerdict(t)))

			_, err := rig.service.JudgeSimulation(context.Background(), testCase.runID)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != "run_id" {
				t.Errorf("expected field run_id, got %q", invalidInputError.Field)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
			if len(rig.store.readPaths) != 0 {
				t.Errorf("expected no read, got %v", rig.store.readPaths)
			}
			if len(rig.judge.requests) != 0 || rig.labels.calls != 0 {
				t.Errorf("expected no judge and no label call, got %d and %d", len(rig.judge.requests), rig.labels.calls)
			}
		})
	}
}

// T04 (R04, R05, R06; E02, E03, E04, E07, finder E03, E06, E07): missing, corrupt and incomplete simulations
// give the right typed error and exit code, and the judge is never called.
func TestJudgeSimulationReportsMissingCorruptAndIncompleteSimulations(t *testing.T) {
	permissionError := &fs.PathError{Op: "open", Path: "ledger.jsonl", Err: fs.ErrPermission}
	testCases := []struct {
		name             string
		summaryStatus    string
		summaryRunID     string
		summaryOverride  string
		ledgerLines      []string
		transcriptLines  []string
		failingReadPath  string
		expectedExitCode int
		checkError       func(t *testing.T, err error)
	}{
		{
			name: "aborted summary", summaryStatus: verifymodels.SimulationStatusAborted, expectedExitCode: sharederrors.ExitCodeGateNotPassed,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notCompletedError *verifyerrors.ErrSimulationNotCompleted
				if !errors.As(err, &notCompletedError) {
					t.Fatalf("expected ErrSimulationNotCompleted, got %v", err)
				}
				if notCompletedError.RunID != holisticTestRunID || notCompletedError.Status != verifymodels.SimulationStatusAborted {
					t.Errorf("expected run %s and status aborted, got %+v", holisticTestRunID, notCompletedError)
				}
			},
		},
		{
			name: "blank status", summaryStatus: "", expectedExitCode: sharederrors.ExitCodeGateNotPassed,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notCompletedError *verifyerrors.ErrSimulationNotCompleted
				if !errors.As(err, &notCompletedError) {
					t.Fatalf("expected ErrSimulationNotCompleted, got %v", err)
				}
			},
		},
		{
			name: "unknown status running", summaryStatus: "running", expectedExitCode: sharederrors.ExitCodeGateNotPassed,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notCompletedError *verifyerrors.ErrSimulationNotCompleted
				if !errors.As(err, &notCompletedError) {
					t.Fatalf("expected ErrSimulationNotCompleted, got %v", err)
				}
			},
		},
		{
			name: "summary of another run", summaryStatus: verifymodels.SimulationStatusCompleted, summaryRunID: "run-20261201T000000-ffffff", expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
				if !errors.As(err, &unreadableError) {
					t.Fatalf("expected ErrSimulationOutputUnreadable, got %v", err)
				}
				expected := simulateerrors.ErrSimulationOutputUnreadable{File: holisticTestSimulationFolder + "summary.json", Line: 0, Reason: "run_id is run-20261201T000000-ffffff"}
				if *unreadableError != expected {
					t.Errorf("expected %+v, got %+v", expected, *unreadableError)
				}
			},
		},
		{
			name: "summary schema version 2", summaryOverride: `{"schema_version":2,"run_id":"` + holisticTestRunID + `","status":"completed"}`, expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
				if !errors.As(err, &unreadableError) {
					t.Fatalf("expected ErrSimulationOutputUnreadable, got %v", err)
				}
				if unreadableError.File != verifymodels.SimulationSummaryFileName || unreadableError.Line != 0 {
					t.Errorf("expected the S44 reader's summary.json error unchanged, got %+v", unreadableError)
				}
			},
		},
		{
			name: "summary missing", summaryOverride: "-", expectedExitCode: sharederrors.ExitCodeNotFound,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notFoundError *verifyerrors.ErrSimulationOutputNotFound
				if !errors.As(err, &notFoundError) {
					t.Fatalf("expected ErrSimulationOutputNotFound, got %v", err)
				}
				if notFoundError.RunID != holisticTestRunID || notFoundError.File != holisticTestSimulationFolder+"summary.json" {
					t.Errorf("expected sim/%s/summary.json, got %+v", holisticTestRunID, notFoundError)
				}
			},
		},
		{
			name: "ledger line 3 is an array", summaryStatus: verifymodels.SimulationStatusCompleted, ledgerLines: []string{holisticLedgerLine(1), holisticLedgerLine(2), "[1]"}, expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				holisticExpectUnreadableLine(t, err, verifymodels.SimulationLedgerFileName, 3)
			},
		},
		{
			name: "blank line between ledger objects", summaryStatus: verifymodels.SimulationStatusCompleted, ledgerLines: []string{holisticLedgerLine(1), "", holisticLedgerLine(3)}, expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				holisticExpectUnreadableLine(t, err, verifymodels.SimulationLedgerFileName, 2)
			},
		},
		{
			name: "truncated last ledger line", summaryStatus: verifymodels.SimulationStatusCompleted, ledgerLines: []string{holisticLedgerLine(1), `{"schema_version":1,"at"`}, expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				holisticExpectUnreadableLine(t, err, verifymodels.SimulationLedgerFileName, 2)
			},
		},
		{
			name: "corrupt transcript line 1", summaryStatus: verifymodels.SimulationStatusCompleted, transcriptLines: []string{`{bad`}, expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				holisticExpectUnreadableLine(t, err, verifymodels.SimulationTranscriptFileName, 1)
			},
		},
		{
			name: "unreadable ledger file", summaryStatus: verifymodels.SimulationStatusCompleted, failingReadPath: holisticTestSimulationFolder + verifymodels.SimulationLedgerFileName, expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var loadingError *verifyerrors.ErrLoadingSimulationOutput
				if !errors.As(err, &loadingError) {
					t.Fatalf("expected ErrLoadingSimulationOutput, got %v", err)
				}
				if !strings.HasPrefix(loadingError.File, holisticTestSimulationFolder) {
					t.Errorf("expected a file under %s, got %q", holisticTestSimulationFolder, loadingError.File)
				}
				if !errors.Is(err, fs.ErrPermission) {
					t.Errorf("expected the permission error to be kept, got %v", err)
				}
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			holisticSaveIntent(t, memoryStore, newHolisticTestIntent())
			holisticSaveGaps(t, memoryStore, holisticStandardGaps())
			summaryRunID := holisticTestRunID
			if testCase.summaryRunID != "" {
				summaryRunID = testCase.summaryRunID
			}
			summaryJSON := holisticSummaryJSON(t, summaryRunID, testCase.summaryStatus, nil)
			if testCase.summaryOverride == "-" {
				summaryJSON = ""
			} else if testCase.summaryOverride != "" {
				summaryJSON = testCase.summaryOverride
			}
			ledgerLines := holisticLedgerLines(3)
			if testCase.ledgerLines != nil {
				ledgerLines = testCase.ledgerLines
			}
			transcriptLines := holisticStandardTranscriptLines()
			if testCase.transcriptLines != nil {
				transcriptLines = testCase.transcriptLines
			}
			holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, ledgerLines, transcriptLines, summaryJSON)
			var serviceStore storage.FileStore = memoryStore
			if testCase.failingReadPath != "" {
				serviceStore = holisticReadFailingStore{FileStore: memoryStore, failingPath: testCase.failingReadPath, failure: permissionError}
			}
			rig := newHolisticRigOnStore(memoryStore, serviceStore, holisticVerdictAnswer(holisticAllPassVerdict(t)))

			_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

			testCase.checkError(t, err)
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(err))
			}
			if len(rig.judge.requests) != 0 {
				t.Errorf("expected no judge call, got %d", len(rig.judge.requests))
			}
			if holisticRecordExists(t, memoryStore) {
				t.Errorf("expected no judge record")
			}
		})
	}
}

// holisticExpectUnreadableLine checks err is the S44 reader's unreadable-line error for file and 1-based line.
func holisticExpectUnreadableLine(t *testing.T, err error, fileName string, lineNumber int) {
	t.Helper()

	var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
	if !errors.As(err, &unreadableError) {
		t.Fatalf("expected ErrSimulationOutputUnreadable, got %v", err)
	}
	if unreadableError.File != fileName || unreadableError.Line != lineNumber {
		t.Errorf("expected %s line %d unchanged, got %+v", fileName, lineNumber, unreadableError)
	}
}

// T05 (R03; E25): an intent without success criteria is unknown, with one note, no judge call and no record.
func TestJudgeSimulationWithoutCriteriaIsUnknownAndCallsNoJudge(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	holisticWriteStandardProject(t, memoryStore)
	intentWithoutCriteria := newHolisticTestIntent()
	intentWithoutCriteria.SuccessCriteria = []intakemodels.SuccessCriterion{}
	holisticSaveIntent(t, memoryStore, intentWithoutCriteria)
	rig := newHolisticRigOnStore(memoryStore, memoryStore, holisticVerdictAnswer(holisticAllPassVerdict(t)))

	outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if outcome.Layer.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected status unknown, got %q", outcome.Layer.Status)
	}
	if !reflect.DeepEqual(outcome.Layer.Notes, []string{holisticNoCriteriaNote}) {
		t.Errorf("expected the single no-criteria note, got %q", outcome.Layer.Notes)
	}
	if len(outcome.Layer.Criteria) != 0 {
		t.Errorf("expected no criteria, got %+v", outcome.Layer.Criteria)
	}
	if len(rig.judge.requests) != 0 {
		t.Errorf("expected no judge call, got %d", len(rig.judge.requests))
	}
	if outcome.Attempts != 0 || outcome.RecordPath != "" {
		t.Errorf("expected 0 attempts and no record path, got %d and %q", outcome.Attempts, outcome.RecordPath)
	}
	if holisticRecordExists(t, memoryStore) {
		t.Errorf("expected no judge record")
	}
}

// T12 (R02, R07, R11; E12, E13): builder files and labels never reach the judge, and every attempt sends the
// same request shape with one judge run id.
func TestJudgeSimulationNeverShowsTheJudgeBuilderSessionsOrLabels(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	holisticWriteStandardProject(t, memoryStore)
	holisticWriteTestFile(t, memoryStore, "sessions/s1.json", `{"transcript":"BUILDER-SECRET-MARKER"}`)
	holisticWriteTestFile(t, memoryStore, "events.jsonl", `{"type":"note","data":"BUILDER-SECRET-MARKER"}`+"\n")
	holisticWriteTestFile(t, memoryStore, "profiles/builder.yaml", "prompt: BUILDER-SECRET-MARKER\n")
	holisticWriteTestFile(t, memoryStore, "acceptance/labels.jsonl", `{"output_id":"ledger:1","accepted":true,"reason":"LABEL-REASON-MARKER"}`+"\n")
	timedOut := holisticErrorAnswer(verifyerrors.NewErrJudgeTimedOut("codex", 10*time.Minute))
	rig := newHolisticRigOnStore(memoryStore, memoryStore, timedOut, holisticVerdictAnswer(holisticAllPassVerdict(t)))
	rig.labels.labels = []verify.HumanLabel{{OutputID: "ledger:1", Accepted: true}, {OutputID: "ledger:2", Accepted: false}}

	_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(rig.judge.requests) != 2 {
		t.Fatalf("expected two attempts, got %d", len(rig.judge.requests))
	}
	for attemptIndex, request := range rig.judge.requests {
		materials := string(request.MaterialsJSON)
		if strings.Contains(materials, "BUILDER-SECRET-MARKER") || strings.Contains(materials, "LABEL-REASON-MARKER") {
			t.Errorf("attempt %d: builder or label text reached the judge", attemptIndex+1)
		}
		if strings.Contains(materials, `"accepted"`) {
			t.Errorf("attempt %d: a human thumb reached the judge", attemptIndex+1)
		}
		if request.RubricText != assets.HolisticJudgeRubric || !bytes.Equal(request.OutputSchemaJSON, assets.HolisticVerdictSchemaJSON) {
			t.Errorf("attempt %d: expected the holistic rubric and verdict schema", attemptIndex+1)
		}
		if request.Model != "" {
			t.Errorf("attempt %d: expected no model, got %q", attemptIndex+1, request.Model)
		}
		if !holisticTestJudgeRunIDPattern.MatchString(request.RunID) {
			t.Errorf("attempt %d: run id %q does not match %s", attemptIndex+1, request.RunID, holisticTestJudgeRunIDPattern)
		}
	}
	if rig.judge.requests[0].RunID != rig.judge.requests[1].RunID {
		t.Errorf("expected one run id for every attempt, got %q and %q", rig.judge.requests[0].RunID, rig.judge.requests[1].RunID)
	}
	for _, readPath := range rig.store.readPaths {
		isBuilderPath := strings.HasPrefix(readPath, "sessions") || strings.HasPrefix(readPath, "events.jsonl") || strings.HasPrefix(readPath, "profiles") || strings.HasPrefix(readPath, "acceptance")
		if isBuilderPath {
			t.Errorf("read builder or label file %q", readPath)
		}
	}
}

// T13 (R13, R14; E14, E15, E16, E17, finder E27, E28): infra failures and invalid verdicts are retried up to 3
// attempts; a missing judge is not retried; with no valid verdict the layer is error_infra with a nil error.
func TestJudgeSimulationRetriesInfraFailuresThenReportsErrorInfra(t *testing.T) {
	judgeFailed := verifyerrors.NewErrJudgeFailed("codex", 2, "boom")
	missingSC2 := `{"criteria":[{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[]}`
	repeatsSC1 := `{"criteria":[{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[]}`
	namesSC9 := `{"criteria":[{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC9","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[]}`
	scoreKey := `{"criteria":[{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[],"score":9}`
	blankEvidenceOnFail := `{"criteria":[{"id":"SC1","verdict":"fail","evidence":" ","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[]}`
	unknownOutput := `{"criteria":[{"id":"SC1","verdict":"pass","evidence":"","output_ids":["ledger:99"]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[]}`
	testCases := []struct {
		name              string
		answers           func(t *testing.T) []holisticJudgeAnswer
		expectedAttempts  int
		expectedStatus    sharedmodels.CheckStatus
		expectedErrorText string // for error_infra: the last error text; "" when it is a verdict problem
		minimumWarnings   int
	}{
		{
			name: "timed out then a valid verdict",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				return []holisticJudgeAnswer{holisticErrorAnswer(verifyerrors.NewErrJudgeTimedOut("codex", 10*time.Minute)), holisticVerdictAnswer(holisticAllPassVerdict(t))}
			},
			expectedAttempts: 2, expectedStatus: sharedmodels.CheckStatusPass, minimumWarnings: 1,
		},
		{
			name: "preparing the judge failed then a valid verdict",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				return []holisticJudgeAnswer{holisticErrorAnswer(verifyerrors.NewErrPreparingJudge(testutil.ErrDiskFull)), holisticVerdictAnswer(holisticAllPassVerdict(t))}
			},
			expectedAttempts: 2, expectedStatus: sharedmodels.CheckStatusPass, minimumWarnings: 1,
		},
		{
			name: "judge failed three times",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				return []holisticJudgeAnswer{holisticErrorAnswer(judgeFailed), holisticErrorAnswer(judgeFailed), holisticErrorAnswer(judgeFailed), holisticVerdictAnswer(holisticAllPassVerdict(t))}
			},
			expectedAttempts: 3, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedErrorText: judgeFailed.Error(), minimumWarnings: 2,
		},
		{
			name: "wrapped timeout three times",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				wrapped := fmt.Errorf("asking the judge: %w", verifyerrors.NewErrJudgeTimedOut("codex", time.Minute))
				return []holisticJudgeAnswer{holisticErrorAnswer(wrapped), holisticErrorAnswer(wrapped), holisticErrorAnswer(wrapped)}
			},
			expectedAttempts: 3, expectedStatus: sharedmodels.CheckStatusErrorInfra, minimumWarnings: 2,
		},
		{
			name: "verdict invalid error three times",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				invalid := verifyerrors.NewErrJudgeVerdictInvalid("codex", "not JSON")
				return []holisticJudgeAnswer{holisticErrorAnswer(invalid), holisticErrorAnswer(invalid), holisticErrorAnswer(invalid)}
			},
			expectedAttempts: 3, expectedStatus: sharedmodels.CheckStatusErrorInfra, minimumWarnings: 2,
		},
		{
			name: "three invalid verdicts",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				return []holisticJudgeAnswer{holisticVerdictAnswer(missingSC2), holisticVerdictAnswer(repeatsSC1), holisticVerdictAnswer(namesSC9), holisticVerdictAnswer(holisticAllPassVerdict(t))}
			},
			expectedAttempts: 3, expectedStatus: sharedmodels.CheckStatusErrorInfra, minimumWarnings: 2,
		},
		{
			name: "score key, blank evidence on fail and unknown output id are invalid too",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				return []holisticJudgeAnswer{holisticVerdictAnswer(scoreKey), holisticVerdictAnswer(blankEvidenceOnFail), holisticVerdictAnswer(unknownOutput)}
			},
			expectedAttempts: 3, expectedStatus: sharedmodels.CheckStatusErrorInfra, minimumWarnings: 2,
		},
		{
			name: "no judge available is not retried",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				noJudge := verifyerrors.NewErrNoJudgeAvailable("codex is not on PATH", "the core is not configured")
				return []holisticJudgeAnswer{holisticErrorAnswer(noJudge), holisticVerdictAnswer(holisticAllPassVerdict(t))}
			},
			expectedAttempts: 1, expectedStatus: sharedmodels.CheckStatusErrorInfra,
			expectedErrorText: verifyerrors.NewErrNoJudgeAvailable("codex is not on PATH", "the core is not configured").Error(),
		},
		{
			name: "judge unavailable is not retried",
			answers: func(t *testing.T) []holisticJudgeAnswer {
				t.Helper()

				unavailable := verifyerrors.NewErrJudgeUnavailable("codex", "not on PATH", nil)
				return []holisticJudgeAnswer{holisticErrorAnswer(unavailable), holisticVerdictAnswer(holisticAllPassVerdict(t))}
			},
			expectedAttempts: 1, expectedStatus: sharedmodels.CheckStatusErrorInfra,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newHolisticStandardRig(t, testCase.answers(t)...)

			outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

			if err != nil {
				t.Fatalf("expected a nil error, got %v", err)
			}
			if len(rig.judge.requests) != testCase.expectedAttempts || outcome.Attempts != testCase.expectedAttempts {
				t.Errorf("expected %d attempts, got %d calls and outcome %d", testCase.expectedAttempts, len(rig.judge.requests), outcome.Attempts)
			}
			if outcome.Layer.Status != testCase.expectedStatus {
				t.Errorf("expected layer status %q, got %q", testCase.expectedStatus, outcome.Layer.Status)
			}
			warnings := holisticCountLogLines(rig.logs.String(), "level=WARN")
			if warnings < testCase.minimumWarnings {
				t.Errorf("expected at least %d warning lines, got %d", testCase.minimumWarnings, warnings)
			}
			if testCase.expectedStatus == sharedmodels.CheckStatusErrorInfra {
				holisticExpectErrorInfraLayer(t, outcome.Layer, testCase.expectedAttempts, testCase.expectedErrorText)
			}
		})
	}

	t.Run("the error text in the notes is at most 200 runes", func(t *testing.T) {
		longFailure := verifyerrors.NewErrJudgeFailed("codex", 1, strings.Repeat("日", 300))
		rig := newHolisticStandardRig(t, holisticErrorAnswer(longFailure), holisticErrorAnswer(longFailure), holisticErrorAnswer(longFailure))

		outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err != nil {
			t.Fatalf("expected a nil error, got %v", err)
		}
		holisticExpectErrorInfraLayer(t, outcome.Layer, 3, "")
		if len(outcome.Layer.Criteria) == 0 {
			t.Fatalf("expected criteria")
		}
		detail := strings.TrimPrefix(outcome.Layer.Criteria[0].Note, "the holistic judge could not run: ")
		if utf8.RuneCountInString(detail) > 200 {
			t.Errorf("expected at most 200 runes, got %d", utf8.RuneCountInString(detail))
		}
		if !utf8.ValidString(detail) || !strings.HasPrefix(longFailure.Error(), strings.TrimSuffix(detail, "…")) {
			t.Errorf("expected a valid prefix of the error text, got %q", detail)
		}
	})
}

// holisticExpectErrorInfraLayer checks an R14 layer: every status error_infra and the notes name the attempts.
// expectedErrorText "" checks only the shape of the notes.
func holisticExpectErrorInfraLayer(t *testing.T, layer verifymodels.LayerResult, attempts int, expectedErrorText string) {
	t.Helper()

	if layer.Status != sharedmodels.CheckStatusErrorInfra {
		t.Errorf("expected layer status error_infra, got %q", layer.Status)
	}
	if len(layer.Criteria) != 2 || layer.Criteria[0].ID != "SC1" || layer.Criteria[1].ID != "SC2" {
		t.Fatalf("expected SC1 and SC2 in intent order, got %+v", layer.Criteria)
	}
	notePrefix := fmt.Sprintf("holistic judge: error_infra after %d attempt(s): ", attempts)
	if len(layer.Notes) == 0 || !strings.HasPrefix(layer.Notes[0], notePrefix) {
		t.Errorf("expected the first note to start with %q, got %q", notePrefix, layer.Notes)
	}
	for _, criterion := range layer.Criteria {
		if criterion.Status != sharedmodels.CheckStatusErrorInfra {
			t.Errorf("%s: expected error_infra, got %q", criterion.ID, criterion.Status)
		}
		if !strings.HasPrefix(criterion.Note, "the holistic judge could not run: ") {
			t.Errorf("%s: unexpected note %q", criterion.ID, criterion.Note)
		}
	}
	if expectedErrorText == "" {
		return
	}
	if layer.Criteria[0].Note != "the holistic judge could not run: "+expectedErrorText {
		t.Errorf("expected the criterion note to carry %q, got %q", expectedErrorText, layer.Criteria[0].Note)
	}
	if len(layer.Notes) > 0 && layer.Notes[0] != notePrefix+expectedErrorText {
		t.Errorf("expected the note %q, got %q", notePrefix+expectedErrorText, layer.Notes[0])
	}
}

// T14 (R15; E18, E19, E28, finder E29, E30): other errors and cancellation stop the call unchanged.
func TestJudgeSimulationReturnsOtherErrorsAndCancellation(t *testing.T) {
	t.Run("an invalid-input error from the judge is returned unchanged", func(t *testing.T) {
		judgeError := sharederrors.NewErrInvalidInput("materials", "too large")
		rig := newHolisticStandardRig(t, holisticErrorAnswer(judgeError), holisticVerdictAnswer(holisticAllPassVerdict(t)))

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if !errors.Is(err, judgeError) {
			t.Fatalf("expected the judge's ErrInvalidInput, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
		}
		if len(rig.judge.requests) != 1 {
			t.Errorf("expected one attempt, got %d", len(rig.judge.requests))
		}
		record, _ := holisticReadRecord(t, rig.memoryStore)
		if record["status"] != "error" {
			t.Errorf("expected record status error, got %#v", record["status"])
		}
	})

	t.Run("a plain error from the judge is returned unchanged", func(t *testing.T) {
		plainError := errors.New("socket closed")
		rig := newHolisticStandardRig(t, holisticErrorAnswer(plainError), holisticVerdictAnswer(holisticAllPassVerdict(t)))

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if !errors.Is(err, plainError) {
			t.Fatalf("expected the plain error, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
		}
		if len(rig.judge.requests) != 1 {
			t.Errorf("expected one attempt, got %d", len(rig.judge.requests))
		}
	})

	t.Run("cancelled before the call reads nothing", func(t *testing.T) {
		rig := newHolisticStandardRig(t, holisticVerdictAnswer(holisticAllPassVerdict(t)))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := rig.service.JudgeSimulation(ctx, holisticTestRunID)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if len(rig.store.readPaths) != 0 || len(rig.judge.requests) != 0 {
			t.Errorf("expected no read and no judge call, got %v and %d", rig.store.readPaths, len(rig.judge.requests))
		}
		if holisticRecordExists(t, rig.memoryStore) {
			t.Errorf("expected no judge record")
		}
	})

	t.Run("cancelled during attempt 1 is saved as cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rig := newHolisticStandardRig(t, holisticJudgeAnswer{cancel: cancel, err: context.Canceled}, holisticVerdictAnswer(holisticAllPassVerdict(t)))

		_, err := rig.service.JudgeSimulation(ctx, holisticTestRunID)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if len(rig.judge.requests) != 1 {
			t.Errorf("expected one attempt, got %d", len(rig.judge.requests))
		}
		record, _ := holisticReadRecord(t, rig.memoryStore)
		if record["status"] != "cancelled" {
			t.Errorf("expected record status cancelled, got %#v", record["status"])
		}
	})

	t.Run("cancelled between attempts stops before attempt 2", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		timedOut := holisticJudgeAnswer{cancel: cancel, err: verifyerrors.NewErrJudgeTimedOut("codex", time.Minute)}
		rig := newHolisticStandardRig(t, timedOut, holisticVerdictAnswer(holisticAllPassVerdict(t)))

		_, err := rig.service.JudgeSimulation(ctx, holisticTestRunID)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if len(rig.judge.requests) != 1 {
			t.Errorf("expected no second attempt, got %d attempts", len(rig.judge.requests))
		}
		record, _ := holisticReadRecord(t, rig.memoryStore)
		if record["status"] != "cancelled" {
			t.Errorf("expected record status cancelled, got %#v", record["status"])
		}
	})

	t.Run("cancelled after an invalid verdict stops before attempt 2", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		missingSC2 := `{"criteria":[{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[]}`
		invalidThenCancelled := holisticJudgeAnswer{verdict: missingSC2, cancel: cancel}
		rig := newHolisticStandardRig(t, invalidThenCancelled, holisticVerdictAnswer(holisticAllPassVerdict(t)))

		_, err := rig.service.JudgeSimulation(ctx, holisticTestRunID)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if len(rig.judge.requests) != 1 {
			t.Errorf("expected no second attempt, got %d attempts", len(rig.judge.requests))
		}
		record, _ := holisticReadRecord(t, rig.memoryStore)
		if record["status"] != "cancelled" {
			t.Errorf("expected record status cancelled, got %#v", record["status"])
		}
		if outcomes := holisticAttemptOutcomes(t, record); !reflect.DeepEqual(outcomes, []string{"invalid_verdict"}) {
			t.Errorf("expected one invalid_verdict attempt, got %v", outcomes)
		}
	})

	t.Run("a label source error is returned unchanged before the judge", func(t *testing.T) {
		labelError := errors.New("labels.jsonl is unreadable")
		rig := newHolisticStandardRig(t, holisticVerdictAnswer(holisticAllPassVerdict(t)))
		rig.labels.err = labelError

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if !errors.Is(err, labelError) {
			t.Fatalf("expected the label source error, got %v", err)
		}
		if len(rig.judge.requests) != 0 {
			t.Errorf("expected no judge call, got %d", len(rig.judge.requests))
		}
	})
}

// T17 (R19; finder E36): every attempted run saves the §4.7 record, whatever the outcome.
func TestJudgeSimulationSavesARecordForEveryAttemptedRun(t *testing.T) {
	t.Run("judged", func(t *testing.T) {
		usage := eventadapters.Usage{Model: "gpt-5-codex", InputTokens: 10, OutputTokens: 4}
		answer := holisticJudgeAnswer{verdict: holisticAllPassVerdict(t), modelFamily: judgeadapters.ModelFamilyOpenAI, usage: usage}
		rig := newHolisticStandardRig(t, answer)

		outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if outcome.RecordPath != holisticTestRecordPath {
			t.Errorf("expected record path %q, got %q", holisticTestRecordPath, outcome.RecordPath)
		}
		record, raw := holisticReadRecord(t, rig.memoryStore)
		request := rig.judge.requests[0]
		expectedFields := map[string]any{
			"schema_version":    float64(1),
			"simulation_run_id": holisticTestRunID,
			"judge_run_id":      request.RunID,
			"workflow":          holisticTestWorkflow,
			"rubric_sha256":     holisticSHA256([]byte(assets.HolisticJudgeRubric)),
			"materials_sha256":  holisticSHA256(request.MaterialsJSON),
			"status":            "judged",
			"model_family":      judgeadapters.ModelFamilyOpenAI,
			"fell_back":         false,
			"judged_at":         "2026-11-28T09:00:00Z",
		}
		for key, expectedValue := range expectedFields {
			if record[key] != expectedValue {
				t.Errorf("%s: expected %#v, got %#v", key, expectedValue, record[key])
			}
		}
		expectedAttempts := []any{map[string]any{"attempt": float64(1), "outcome": "verdict", "error": ""}}
		if !reflect.DeepEqual(record["attempts"], expectedAttempts) {
			t.Errorf("expected attempts %#v, got %#v", expectedAttempts, record["attempts"])
		}
		verdict := holisticObjectField(t, record, "verdict")
		if criteria := holisticListField(t, verdict, "criteria"); len(criteria) != 2 {
			t.Errorf("expected the accepted verdict with 2 criteria, got %#v", verdict)
		}
		agreement := holisticObjectField(t, record, "agreement")
		if agreement["compared"] != float64(0) || agreement["value"] != nil {
			t.Errorf("expected nothing compared and a null value, got %#v", agreement)
		}
		usageObject := holisticObjectField(t, record, "usage")
		if usageObject["model"] != "gpt-5-codex" || usageObject["input_tokens"] != float64(10) {
			t.Errorf("expected the judge usage with S07 tags, got %#v", usageObject)
		}
		holisticExpectRecordLayout(t, raw)
	})

	t.Run("error_infra", func(t *testing.T) {
		judgeFailed := verifyerrors.NewErrJudgeFailed("codex", 2, "boom")
		rig := newHolisticStandardRig(t, holisticErrorAnswer(judgeFailed), holisticErrorAnswer(judgeFailed), holisticErrorAnswer(judgeFailed))

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err != nil {
			t.Fatalf("expected a nil error, got %v", err)
		}
		record, _ := holisticReadRecord(t, rig.memoryStore)
		if record["status"] != "error_infra" || record["verdict"] != nil || record["model_family"] != "" {
			t.Errorf("expected status error_infra, verdict null and no model family, got %#v %#v %#v", record["status"], record["verdict"], record["model_family"])
		}
		if outcomes := holisticAttemptOutcomes(t, record); !reflect.DeepEqual(outcomes, []string{"infra_error", "infra_error", "infra_error"}) {
			t.Errorf("expected three infra_error attempts, got %v", outcomes)
		}
		for _, attempt := range holisticListField(t, record, "attempts") {
			attemptObject, _ := attempt.(map[string]any)
			if attemptObject["error"] == "" {
				t.Errorf("expected the attempt error text, got %#v", attemptObject)
			}
		}
	})

	t.Run("an invalid verdict, then a valid one", func(t *testing.T) {
		missingSC2 := `{"criteria":[{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]}],"unstated_expectation_risks":[],"outputs":[]}`
		rig := newHolisticStandardRig(t, holisticVerdictAnswer(missingSC2), holisticVerdictAnswer(holisticAllPassVerdict(t)))

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		record, _ := holisticReadRecord(t, rig.memoryStore)
		if outcomes := holisticAttemptOutcomes(t, record); !reflect.DeepEqual(outcomes, []string{"invalid_verdict", "verdict"}) {
			t.Errorf("expected invalid_verdict then verdict, got %v", outcomes)
		}
	})

	t.Run("error", func(t *testing.T) {
		rig := newHolisticStandardRig(t, holisticErrorAnswer(errors.New("socket closed")))

		_, _ = rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		record, _ := holisticReadRecord(t, rig.memoryStore)
		if record["status"] != "error" || record["verdict"] != nil {
			t.Errorf("expected status error and verdict null, got %#v and %#v", record["status"], record["verdict"])
		}
		if outcomes := holisticAttemptOutcomes(t, record); !reflect.DeepEqual(outcomes, []string{"error"}) {
			t.Errorf("expected one error attempt, got %v", outcomes)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rig := newHolisticStandardRig(t, holisticJudgeAnswer{cancel: cancel, err: context.Canceled})

		_, _ = rig.service.JudgeSimulation(ctx, holisticTestRunID)

		record, _ := holisticReadRecord(t, rig.memoryStore)
		if record["status"] != "cancelled" {
			t.Errorf("expected status cancelled, got %#v", record["status"])
		}
		if outcomes := holisticAttemptOutcomes(t, record); !reflect.DeepEqual(outcomes, []string{"cancelled"}) {
			t.Errorf("expected one cancelled attempt, got %v", outcomes)
		}
	})

	t.Run("a clock in another zone still gives UTC ids and times", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticWriteStandardProject(t, memoryStore)
		judge := &holisticRecordingJudgeAdapter{answers: []holisticJudgeAnswer{holisticVerdictAnswer(holisticAllPassVerdict(t))}}
		india := time.FixedZone("IST", 5*60*60+30*60)
		indiaClock := func() time.Time { return testutil.FixedTime.In(india) }
		service := newHolisticTestService(memoryStore, judge, &holisticFixedLabelSource{}, testutil.DiscardLogger(), indiaClock)

		_, err := service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(judge.requests) != 1 || !holisticTestJudgeRunIDPattern.MatchString(judge.requests[0].RunID) {
			t.Fatalf("expected a UTC judge run id, got %+v", judge.requests)
		}
		record, _ := holisticReadRecord(t, memoryStore)
		if record["judged_at"] != "2026-11-28T09:00:00Z" {
			t.Errorf("expected judged_at in UTC, got %#v", record["judged_at"])
		}
	})
}

// holisticExpectRecordLayout checks the record is two-space JSON with a final newline and keys in §4.7 order.
func holisticExpectRecordLayout(t *testing.T, raw []byte) {
	t.Helper()

	text := string(raw)
	if !strings.HasSuffix(text, "}\n") || !strings.Contains(text, "\n  \"schema_version\": 1,") {
		t.Errorf("expected two-space indented JSON ending in a newline, got %q", text)
	}
	orderedKeys := []string{"schema_version", "simulation_run_id", "judge_run_id", "workflow", "rubric_sha256", "materials_sha256", "status", "model_family", "fell_back", "attempts", "verdict", "agreement", "usage", "judged_at"}
	previousIndex := -1
	for _, key := range orderedKeys {
		keyIndex := strings.Index(text, "\n  \""+key+"\":")
		if keyIndex <= previousIndex {
			t.Errorf("expected top-level key %q after the previous key", key)
		}
		previousIndex = keyIndex
	}
}

// T18 (R19; E26): a failed record save returns ErrSavingHolisticJudgeRecord (exit 1) and logs an error.
func TestJudgeSimulationReturnsSavingErrorWhenTheRecordCannotBeWritten(t *testing.T) {
	testCases := []struct {
		name    string
		answers func(t *testing.T) []holisticJudgeAnswer
	}{
		{"after a valid verdict", func(t *testing.T) []holisticJudgeAnswer {
			t.Helper()

			return []holisticJudgeAnswer{holisticVerdictAnswer(holisticAllPassVerdict(t))}
		}},
		{"after error_infra", func(t *testing.T) []holisticJudgeAnswer {
			t.Helper()

			judgeFailed := verifyerrors.NewErrJudgeFailed("codex", 2, "boom")
			return []holisticJudgeAnswer{holisticErrorAnswer(judgeFailed), holisticErrorAnswer(judgeFailed), holisticErrorAnswer(judgeFailed)}
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			holisticWriteStandardProject(t, memoryStore)
			failingStore := holisticWriteFailingStore{FileStore: memoryStore, failingPrefix: "judge/"}
			rig := newHolisticRigOnStore(memoryStore, failingStore, testCase.answers(t)...)

			_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

			var savingError *verifyerrors.ErrSavingHolisticJudgeRecord
			if !errors.As(err, &savingError) {
				t.Fatalf("expected ErrSavingHolisticJudgeRecord, got %v", err)
			}
			if savingError.Path != holisticTestRecordPath {
				t.Errorf("expected path %q, got %q", holisticTestRecordPath, savingError.Path)
			}
			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the disk error to be kept, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
			}
			if holisticCountLogLines(rig.logs.String(), "level=ERROR") == 0 {
				t.Errorf("expected an error log line, got %q", rig.logs.String())
			}
		})
	}
}

// T19 (R20): JudgeWorkflow returns JudgeSimulation's layer and the same error.
func TestJudgeWorkflowReturnsTheOutcomeLayer(t *testing.T) {
	t.Run("same layer", func(t *testing.T) {
		verdict := holisticAllPassVerdict(t)
		rig := newHolisticStandardRig(t, holisticVerdictAnswer(verdict), holisticVerdictAnswer(verdict))

		layer, workflowError := rig.service.JudgeWorkflow(context.Background(), holisticTestRunID)
		outcome, simulationError := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if workflowError != nil || simulationError != nil {
			t.Fatalf("expected no errors, got %v and %v", workflowError, simulationError)
		}
		if !reflect.DeepEqual(layer, outcome.Layer) {
			t.Errorf("expected %+v, got %+v", outcome.Layer, layer)
		}
	})

	t.Run("same error for an aborted simulation", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticWriteStandardProject(t, memoryStore)
		holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, nil, nil, holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusAborted, nil))
		rig := newHolisticRigOnStore(memoryStore, memoryStore)

		_, workflowError := rig.service.JudgeWorkflow(context.Background(), holisticTestRunID)
		_, simulationError := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		var notCompletedError *verifyerrors.ErrSimulationNotCompleted
		if !errors.As(workflowError, &notCompletedError) || !errors.As(simulationError, &notCompletedError) {
			t.Fatalf("expected ErrSimulationNotCompleted from both, got %v and %v", workflowError, simulationError)
		}
		if workflowError.Error() != simulationError.Error() {
			t.Errorf("expected the same error, got %q and %q", workflowError, simulationError)
		}
	})
}

// T20 (R21; finder E41): one info line ends the call, and no materials, verdict or label text is logged.
func TestJudgeSimulationLogsOneSummaryLineWithoutMaterials(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	holisticSaveIntent(t, memoryStore, newHolisticTestIntent())
	holisticSaveGaps(t, memoryStore, holisticStandardGaps())
	markedLedgerLine := strings.Replace(holisticLedgerLine(1), "post number 1", "LEDGER-PAYLOAD-MARKER", 1)
	summaryJSON := holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusCompleted, nil)
	holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, []string{markedLedgerLine}, holisticStandardTranscriptLines(), summaryJSON)
	verdict := holisticEncodeVerdict(t, holisticTestVerdict{
		Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "warn", Evidence: "VERDICT-EVIDENCE-MARKER", OutputIDs: []string{"ledger:1"}}},
		Risks:    []holisticTestRisk{{Risk: "RISK-TEXT-MARKER", Evidence: "RISK-EVIDENCE-MARKER"}},
		Outputs:  []holisticTestRating{{OutputID: "ledger:1", Acceptable: true, Reason: "RATING-REASON-MARKER"}},
	})
	timedOut := holisticErrorAnswer(verifyerrors.NewErrJudgeTimedOut("codex", time.Minute))
	rig := newHolisticRigOnStore(memoryStore, memoryStore, timedOut, holisticVerdictAnswer(verdict))
	rig.labels.labels = []verify.HumanLabel{{OutputID: "ledger:1", Accepted: true}}

	_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	logs := rig.logs.String()
	finishedLine := `msg="holistic judge finished"`
	if count := holisticCountLogLines(logs, finishedLine); count != 1 {
		t.Fatalf("expected one finished line, got %d in %q", count, logs)
	}
	expectedParts := []string{
		"level=INFO",
		"simulation_run_id=" + holisticTestRunID,
		"judge_run_id=" + rig.judge.requests[0].RunID,
		"status=",
		"attempts=2",
		"fell_back=false",
		"model_family=openai",
	}
	if holisticCountLogLines(logs, append([]string{finishedLine}, expectedParts...)...) != 1 {
		t.Errorf("expected the finished line to hold %v, got %q", expectedParts, logs)
	}
	forbiddenTexts := []string{"LEDGER-PAYLOAD-MARKER", "VERDICT-EVIDENCE-MARKER", "RISK-TEXT-MARKER", "RISK-EVIDENCE-MARKER", "RATING-REASON-MARKER", "Holistic judge rubric"}
	for _, forbiddenText := range forbiddenTexts {
		if strings.Contains(logs, forbiddenText) {
			t.Errorf("the log holds %q", forbiddenText)
		}
	}
}

// T20 (R21; review F04): a call that stops before the judge is asked still ends with one summary line.
func TestJudgeSimulationLogsOneSummaryLineWhenItStopsEarly(t *testing.T) {
	t.Run("an aborted simulation logs its error code", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticWriteStandardProject(t, memoryStore)
		holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, nil, nil, holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusAborted, nil))
		rig := newHolisticRigOnStore(memoryStore, memoryStore)

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if err == nil {
			t.Fatalf("expected ErrSimulationNotCompleted, got nil")
		}
		expectedParts := []string{`msg="holistic judge finished"`, "level=INFO", "simulation_run_id=" + holisticTestRunID,
			`judge_run_id=""`, "status=simulation_not_completed", "attempts=0", "fell_back=false", `model_family=""`}
		if count := holisticCountLogLines(rig.logs.String(), expectedParts...); count != 1 {
			t.Errorf("expected one finished line holding %v, got %q", expectedParts, rig.logs.String())
		}
	})

	t.Run("a cancelled call logs cancelled", func(t *testing.T) {
		rig := newHolisticStandardRig(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := rig.service.JudgeSimulation(ctx, holisticTestRunID)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		expectedParts := []string{`msg="holistic judge finished"`, "simulation_run_id=" + holisticTestRunID, "status=cancelled", "attempts=0"}
		if count := holisticCountLogLines(rig.logs.String(), expectedParts...); count != 1 {
			t.Errorf("expected one finished line holding %v, got %q", expectedParts, rig.logs.String())
		}
	})
}

// T21 (R02, R06; finder E08, E11): intent and gap errors come back unchanged, raw gap read errors become
// ErrLoadingResearch, and the judge is never called.
func TestJudgeSimulationPassesIntentAndGapErrorsThrough(t *testing.T) {
	testCases := []struct {
		name             string
		prepare          func(t *testing.T, memoryStore *storage.MemoryFileStore) storage.FileStore
		expectedExitCode int
		checkError       func(t *testing.T, err error)
	}{
		{
			name: "intent missing",
			prepare: func(t *testing.T, memoryStore *storage.MemoryFileStore) storage.FileStore {
				t.Helper()

				if err := memoryStore.DeleteFile("intent.yaml"); err != nil {
					t.Fatalf("could not delete the intent: %v", err)
				}
				return memoryStore
			},
			expectedExitCode: sharederrors.ExitCodeNotFound,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notFoundError *intakeerrors.ErrIntentNotFound
				if !errors.As(err, &notFoundError) {
					t.Fatalf("expected ErrIntentNotFound, got %v", err)
				}
			},
		},
		{
			name: "intent malformed",
			prepare: func(t *testing.T, memoryStore *storage.MemoryFileStore) storage.FileStore {
				t.Helper()

				holisticWriteTestFile(t, memoryStore, "intent.yaml", "goal: [\n")
				return memoryStore
			},
			expectedExitCode: sharederrors.ExitCodeFor(intakeerrors.NewErrIntentMalformed("intent.yaml", errors.New("bad"))),
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var malformedError *intakeerrors.ErrIntentMalformed
				if !errors.As(err, &malformedError) {
					t.Fatalf("expected ErrIntentMalformed, got %v", err)
				}
			},
		},
		{
			name: "gaps corrupt",
			prepare: func(t *testing.T, memoryStore *storage.MemoryFileStore) storage.FileStore {
				t.Helper()

				holisticWriteTestFile(t, memoryStore, "research/gaps.json", "{not json")
				return memoryStore
			},
			expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var corruptError *researcherrors.ErrResearchFileCorrupt
				if !errors.As(err, &corruptError) {
					t.Fatalf("expected ErrResearchFileCorrupt, got %v", err)
				}
			},
		},
		{
			name: "gaps from a newer forge",
			prepare: func(t *testing.T, memoryStore *storage.MemoryFileStore) storage.FileStore {
				t.Helper()

				holisticWriteTestFile(t, memoryStore, "research/gaps.json", `{"schema_version":9,"gaps":[]}`)
				return memoryStore
			},
			expectedExitCode: sharederrors.ExitCodeFor(researcherrors.NewErrUnsupportedResearchVersion("research/gaps.json", 0, 9, 1)),
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var versionError *researcherrors.ErrUnsupportedResearchVersion
				if !errors.As(err, &versionError) {
					t.Fatalf("expected ErrUnsupportedResearchVersion, got %v", err)
				}
			},
		},
		{
			name: "gaps unreadable",
			prepare: func(t *testing.T, memoryStore *storage.MemoryFileStore) storage.FileStore {
				t.Helper()

				return holisticReadFailingStore{FileStore: memoryStore, failingPath: "research/gaps.json", failure: fs.ErrPermission}
			},
			expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var loadingError *researcherrors.ErrLoadingResearch
				if !errors.As(err, &loadingError) {
					t.Fatalf("expected ErrLoadingResearch, got %v", err)
				}
				if !errors.Is(err, fs.ErrPermission) {
					t.Errorf("expected the permission error to be kept, got %v", err)
				}
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			holisticWriteStandardProject(t, memoryStore)
			serviceStore := testCase.prepare(t, memoryStore)
			rig := newHolisticRigOnStore(memoryStore, serviceStore, holisticVerdictAnswer(holisticAllPassVerdict(t)))

			_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

			testCase.checkError(t, err)
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(err))
			}
			if len(rig.judge.requests) != 0 {
				t.Errorf("expected no judge call, got %d", len(rig.judge.requests))
			}
		})
	}
}

// T23 (R05, R07; finder E09): a gaps.json without adopted gaps is recorded, so the missing-gaps note is absent.
func TestJudgeSimulationWithAnEmptyGapListRecordsGapsWithoutTheMissingNote(t *testing.T) {
	testCases := []struct {
		name string
		gaps []researchmodels.Gap
	}{
		{"no gaps at all", []researchmodels.Gap{}},
		{"only pending, rejected and deferred gaps", []researchmodels.Gap{
			testutil.NewTestGap("G1", researchmodels.GapSeverityMust, researchmodels.GapDecisionPending),
			testutil.NewTestGap("G2", researchmodels.GapSeverityShould, researchmodels.GapDecisionRejected),
			testutil.NewTestGap("G3", researchmodels.GapSeverityCould, researchmodels.GapDecisionDeferred),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			holisticWriteStandardProject(t, memoryStore)
			holisticSaveGaps(t, memoryStore, testCase.gaps)
			rig := newHolisticRigOnStore(memoryStore, memoryStore, holisticVerdictAnswer(holisticAllPassVerdict(t)))

			outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			materials := holisticMaterialsOf(t, rig.judge, 0)
			if !isJSONTrue(materials["gaps_recorded"]) {
				t.Errorf("expected gaps_recorded true, got %#v", materials["gaps_recorded"])
			}
			if adopted := holisticListField(t, materials, "adopted_gaps"); len(adopted) != 0 {
				t.Errorf("expected adopted_gaps [], got %#v", adopted)
			}
			for _, note := range outcome.Layer.Notes {
				if note == holisticMissingGapsNote {
					t.Errorf("expected no missing-gaps note when gaps.json exists")
				}
			}
		})
	}
}

// T24 (R08, §4.6 note 3; E09, finder E16): with 1 500 ledger entries the judge sees 200, labelled lines first,
// malformed or out-of-range labels are ignored, and the same files give the same selection.
func TestJudgeSimulationShowsLabelledLedgerLinesFirstWhenTheLedgerIsLarge(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	holisticWriteProjectWithLedger(t, memoryStore, 1500)
	verdict := holisticAllPassVerdict(t)
	rig := newHolisticRigOnStore(memoryStore, memoryStore, holisticVerdictAnswer(verdict), holisticVerdictAnswer(verdict))
	rig.labels.labels = []verify.HumanLabel{
		{OutputID: "ledger:1400", Accepted: true},
		{OutputID: "ledger:7", Accepted: false},
		{OutputID: "ledger:0", Accepted: true},
		{OutputID: "ledger:9999", Accepted: true},
		{OutputID: "ledger:x", Accepted: true},
		{OutputID: "failure:" + holisticTestFailureRunID, Accepted: true},
		{OutputID: "nonsense", Accepted: true},
	}

	firstOutcome, firstError := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)
	_, secondError := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	firstSimulation := holisticObjectField(t, holisticMaterialsOf(t, rig.judge, 0), "simulation")
	secondSimulation := holisticObjectField(t, holisticMaterialsOf(t, rig.judge, 1), "simulation")
	if firstSimulation["ledger_total"] != float64(1500) || firstSimulation["ledger_shown"] != float64(200) {
		t.Errorf("expected 200 of 1500 shown, got %#v of %#v", firstSimulation["ledger_shown"], firstSimulation["ledger_total"])
	}
	firstIDs := holisticOutputIDs(t, holisticListField(t, firstSimulation, "outputs"))
	secondIDs := holisticOutputIDs(t, holisticListField(t, secondSimulation, "outputs"))
	if len(firstIDs) != 200 {
		t.Fatalf("expected 200 outputs, got %d", len(firstIDs))
	}
	expectedStart := []string{"ledger:1", "ledger:7", "ledger:8", "ledger:16", "ledger:23", "ledger:31"}
	if !reflect.DeepEqual(firstIDs[:6], expectedStart) {
		t.Errorf("expected the selection to start %v, got %v", expectedStart, firstIDs[:6])
	}
	if !holisticContainsText(firstIDs, "ledger:1400") {
		t.Errorf("expected the labelled ledger:1400 to be shown")
	}
	if !reflect.DeepEqual(firstIDs, secondIDs) {
		t.Errorf("expected the same selection on the second call")
	}
	if !holisticContainsText(firstOutcome.Layer.Notes, "the judge saw 200 of 1500 ledger entries") {
		t.Errorf("expected the ledger note, got %q", firstOutcome.Layer.Notes)
	}
}

// holisticContainsText reports whether texts holds wanted.
func holisticContainsText(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}

// T25 (§4.4 failures cap, R12; finder E20, E26): only the first 50 failures reach the judge, so a rating of
// failure 51 is an invalid verdict and is retried.
func TestJudgeSimulationListsOnlyTheFirstFiftyFailures(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	holisticWriteStandardProject(t, memoryStore)
	failures := []verifymodels.SimulationFailure{}
	for fireNumber := 1; fireNumber <= 51; fireNumber++ {
		failures = append(failures, verifymodels.SimulationFailure{Fire: fireNumber, FireRunID: fmt.Sprintf("fire-%02d", fireNumber), Reason: "workflow_failed", Message: "failed"})
	}
	holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, holisticLedgerLines(3), holisticStandardTranscriptLines(), holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusCompleted, failures))
	ratesFailure51 := holisticEncodeVerdict(t, holisticTestVerdict{
		Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "pass"}},
		Outputs:  []holisticTestRating{{OutputID: "failure:fire-51", Acceptable: false, Reason: "failed"}},
	})
	ratesFailure50 := holisticEncodeVerdict(t, holisticTestVerdict{
		Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "pass"}},
		Outputs:  []holisticTestRating{{OutputID: "failure:fire-50", Acceptable: false, Reason: "failed"}},
	})
	rig := newHolisticRigOnStore(memoryStore, memoryStore, holisticVerdictAnswer(ratesFailure51), holisticVerdictAnswer(ratesFailure50))

	outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	simulation := holisticObjectField(t, holisticMaterialsOf(t, rig.judge, 0), "simulation")
	failureIDs := holisticOutputIDs(t, holisticListField(t, simulation, "failures"))
	if len(failureIDs) != 50 || failureIDs[0] != "failure:fire-01" || failureIDs[49] != "failure:fire-50" {
		t.Errorf("expected failure:fire-01 … failure:fire-50, got %v", failureIDs)
	}
	if outcome.Attempts != 2 || outcome.Layer.Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected the failure:fire-51 verdict to be retried and the second to pass, got %d attempts, status %q", outcome.Attempts, outcome.Layer.Status)
	}
}

// T26 (R19, D08; finder E31): judging the same simulation twice keeps one record, the newest run's.
func TestJudgeSimulationTwiceOverwritesTheRecordOfThatSimulation(t *testing.T) {
	verdict := holisticAllPassVerdict(t)
	rig := newHolisticStandardRig(t, holisticVerdictAnswer(verdict), holisticVerdictAnswer(verdict))

	_, firstError := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)
	_, secondError := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	recordFiles, err := rig.memoryStore.ListFiles("judge/holistic")
	if err != nil {
		t.Fatalf("could not list the records: %v", err)
	}
	if !reflect.DeepEqual(recordFiles, []string{holisticTestRecordPath}) {
		t.Errorf("expected one record file, got %v", recordFiles)
	}
	record, _ := holisticReadRecord(t, rig.memoryStore)
	if len(rig.judge.requests) != 2 || record["judge_run_id"] != rig.judge.requests[1].RunID {
		t.Errorf("expected the record of the second run, got %#v", record["judge_run_id"])
	}
}

// T27 (R15, R19; finder E33): when the judge already failed or was cancelled, a failed record save is logged
// and the original error is returned.
func TestJudgeSimulationKeepsTheJudgeErrorWhenTheRecordSaveAlsoFails(t *testing.T) {
	t.Run("judge error", func(t *testing.T) {
		judgeError := sharederrors.NewErrInvalidInput("materials", "too large")
		memoryStore := storage.NewMemoryFileStore()
		holisticWriteStandardProject(t, memoryStore)
		failingStore := holisticWriteFailingStore{FileStore: memoryStore, failingPrefix: "judge/"}
		rig := newHolisticRigOnStore(memoryStore, failingStore, holisticErrorAnswer(judgeError))

		_, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

		if !errors.Is(err, judgeError) {
			t.Fatalf("expected the judge error, got %v", err)
		}
		var savingError *verifyerrors.ErrSavingHolisticJudgeRecord
		if errors.As(err, &savingError) {
			t.Errorf("expected the judge error, not the saving error")
		}
		if holisticCountLogLines(rig.logs.String(), "level=ERROR") == 0 {
			t.Errorf("expected the failed save to be logged as an error")
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		memoryStore := storage.NewMemoryFileStore()
		holisticWriteStandardProject(t, memoryStore)
		failingStore := holisticWriteFailingStore{FileStore: memoryStore, failingPrefix: "judge/"}
		rig := newHolisticRigOnStore(memoryStore, failingStore, holisticJudgeAnswer{cancel: cancel, err: context.Canceled})

		_, err := rig.service.JudgeSimulation(ctx, holisticTestRunID)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if holisticCountLogLines(rig.logs.String(), "level=ERROR") == 0 {
			t.Errorf("expected the failed save to be logged as an error")
		}
	})
}
