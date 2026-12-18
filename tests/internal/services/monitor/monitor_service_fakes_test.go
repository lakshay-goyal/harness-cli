package monitor_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Fixed values of every monitor service fixture.
const (
	monitorTestSpecHash    = "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3"
	monitorTestRunTimeout  = 5 * time.Minute
	monitorTestJudgeModel  = "monitor-test-judge-model"
	monitorTestRunDuration = 30 * time.Second
	monitorTestSpanCostUSD = 0.01
	monitorTestFailureCode = "runtime_exit_1"
	monitorAlertsFile      = "alerts.jsonl"
	monitorFixturesFolder  = "regressions"
)

// monitorTestDeployedAt is when the fixture deployment was installed; the fixed clock is eight days later.
var monitorTestDeployedAt = time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

// monitorTestSecret is a fake Anthropic-style key, built at run time so no literal secret sits in the repo.
func monitorTestSecret() string {
	return "sk-" + "ant-" + strings.Repeat("m0N1", 10)
}

// monitorTestRunID is the run id of fixture run number index; ids sort in the same order as their numbers.
func monitorTestRunID(index int) string {
	return fmt.Sprintf("run-%03d", index)
}

// monitorTestStartTime is when fixture run number index started: index hours after the deployment.
func monitorTestStartTime(index int) time.Time {
	return monitorTestDeployedAt.Add(time.Duration(index) * time.Hour)
}

// monitorTestRun is one final runs.jsonl entry. Finished runs get FinishedAt = StartedAt + duration.
func monitorTestRun(runID string, status string, startedAt time.Time, duration time.Duration, errorCode string) deploymodels.RunIndexEntry {
	entry := deploymodels.RunIndexEntry{
		SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion,
		RunID:         runID,
		Status:        status,
		Trigger:       deploymodels.RunTriggerSchedule,
		StartedAt:     startedAt,
		RecordedAt:    startedAt.Add(duration),
	}
	if status == deploymodels.RunStatusFailed {
		entry.FailedNode = "publish"
		entry.ErrorCode = errorCode
		entry.Reason = "publish failed"
	}
	if status == deploymodels.RunStatusSucceeded || status == deploymodels.RunStatusFailed {
		finishedAt := startedAt.Add(duration)
		entry.FinishedAt = &finishedAt
	}
	return entry
}

// monitorTestSpan is one trace span with the given output JSON and cost.
func monitorTestSpan(runID string, nodeID string, outputJSON string, costUSD float64) deploymodels.TraceSpan {
	return deploymodels.TraceSpan{
		SchemaVersion: 1,
		RunID:         runID,
		NodeID:        nodeID,
		LatencyMS:     250,
		Output:        json.RawMessage(outputJSON),
		CostUSD:       costUSD,
		Status:        "ok",
	}
}

// monitorFakeRunRepository is an S51 RunRepository holding fixed index lines, records and spans, with canned errors.
type monitorFakeRunRepository struct {
	entries             []deploymodels.RunIndexEntry
	listError           error
	recordsByRunID      map[string]*deploymodels.RuntimeRunRecord
	recordErrorsByRunID map[string]error
	spansByRunID        map[string][]deploymodels.TraceSpan
	spanErrorsByRunID   map[string]error
	listCalls           int
	traceReadsByRunID   map[string]int
}

// newMonitorFakeRunRepository returns an empty fake run repository.
func newMonitorFakeRunRepository() *monitorFakeRunRepository {
	return &monitorFakeRunRepository{
		recordsByRunID:      map[string]*deploymodels.RuntimeRunRecord{},
		recordErrorsByRunID: map[string]error{},
		spansByRunID:        map[string][]deploymodels.TraceSpan{},
		spanErrorsByRunID:   map[string]error{},
		traceReadsByRunID:   map[string]int{},
	}
}

// AppendRunIndexEntry adds a line to the fake index.
func (repository *monitorFakeRunRepository) AppendRunIndexEntry(entry deploymodels.RunIndexEntry) error {
	repository.entries = append(repository.entries, entry)
	return nil
}

// ListRunIndexEntries returns a copy of the lines in file order, or the canned error.
func (repository *monitorFakeRunRepository) ListRunIndexEntries() ([]deploymodels.RunIndexEntry, error) {
	repository.listCalls++
	if repository.listError != nil {
		return nil, repository.listError
	}
	entries := []deploymodels.RunIndexEntry{}
	entries = append(entries, repository.entries...)
	return entries, nil
}

// FindRuntimeRunRecord returns the canned error, the record, or an fs.ErrNotExist error like the real repository.
func (repository *monitorFakeRunRepository) FindRuntimeRunRecord(runID string) (*deploymodels.RuntimeRunRecord, error) {
	if recordError, found := repository.recordErrorsByRunID[runID]; found {
		return nil, recordError
	}
	record, found := repository.recordsByRunID[runID]
	if !found {
		return nil, &fs.PathError{Op: "open", Path: "runs/" + runID + "/run.json", Err: fs.ErrNotExist}
	}
	return record, nil
}

// FindTraceSpans counts the read and returns the canned error, or the spans; a run without spans has an empty
// list like the real one.
func (repository *monitorFakeRunRepository) FindTraceSpans(runID string) ([]deploymodels.TraceSpan, error) {
	repository.traceReadsByRunID[runID]++
	if spanError, found := repository.spanErrorsByRunID[runID]; found {
		return nil, spanError
	}
	spans := []deploymodels.TraceSpan{}
	spans = append(spans, repository.spansByRunID[runID]...)
	return spans, nil
}

// AppendRunOutput is not used by the monitors.
func (repository *monitorFakeRunRepository) AppendRunOutput(runID string, text string) error {
	return nil
}

// FindRunOutput is not used by the monitors.
func (repository *monitorFakeRunRepository) FindRunOutput(runID string) (string, error) {
	return "", nil
}

// monitorFakeStore is a memory store that can fail one path's reads, the n-th fixture write or the n-th alert
// append, and can cancel a context after the n-th fixture write.
type monitorFakeStore struct {
	*storage.MemoryFileStore
	failReadPath             string
	failFixtureWriteNumber   int
	failAlertAppendNumber    int
	cancelAfterFixtureWrites int
	cancel                   context.CancelFunc
	fixtureWrites            int
	alertAppends             int
}

// ReadFile fails for failReadPath and reads the memory store otherwise.
func (store *monitorFakeStore) ReadFile(relativePath string) ([]byte, error) {
	if store.failReadPath != "" && relativePath == store.failReadPath {
		return nil, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// WriteFile counts fixture writes, fails the configured one and cancels after the configured one.
func (store *monitorFakeStore) WriteFile(relativePath string, data []byte) error {
	if !strings.HasPrefix(relativePath, monitorFixturesFolder+"/") {
		return store.MemoryFileStore.WriteFile(relativePath, data)
	}
	store.fixtureWrites++
	if store.fixtureWrites == store.failFixtureWriteNumber {
		return testutil.ErrDiskFull
	}
	if err := store.MemoryFileStore.WriteFile(relativePath, data); err != nil {
		return err
	}
	if store.cancel != nil && store.fixtureWrites == store.cancelAfterFixtureWrites {
		store.cancel()
	}
	return nil
}

// AppendFile counts alert appends and fails the configured one.
func (store *monitorFakeStore) AppendFile(relativePath string, data []byte) error {
	if relativePath == monitorAlertsFile {
		store.alertAppends++
		if store.alertAppends == store.failAlertAppendNumber {
			return testutil.ErrDiskFull
		}
	}
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// monitorFakeJudge is a JudgeAdapter that records each request and what was on disk at the time of the call.
// With no canned verdict it answers answerEveryPairWith for every sent run and criterion.
type monitorFakeJudge struct {
	observedStore       types.FileStore
	verdictJSON         json.RawMessage
	answerEveryPairWith string
	err                 error
	fellBack            bool
	cancel              context.CancelFunc
	cancelDuringCall    bool
	cancelAfterAnswer   bool
	requests            []types.JudgeRequest
	fixtureFilesAtCall  []int
	alertsExistedAtCall []bool
}

// Judge records the request and returns the canned answer.
func (judge *monitorFakeJudge) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	judge.requests = append(judge.requests, request)
	if judge.observedStore != nil {
		fixtureFiles, _ := judge.observedStore.ListFiles(monitorFixturesFolder)
		alertsExist, _ := judge.observedStore.FileExists(monitorAlertsFile)
		judge.fixtureFilesAtCall = append(judge.fixtureFilesAtCall, len(fixtureFiles))
		judge.alertsExistedAtCall = append(judge.alertsExistedAtCall, alertsExist)
	}
	if judge.cancelDuringCall {
		judge.cancel()
		return types.JudgeResult{}, ctx.Err()
	}
	if judge.err != nil {
		return types.JudgeResult{}, judge.err
	}
	verdict := judge.verdictJSON
	if verdict == nil {
		verdict = monitorVerdictForEveryPair(request.MaterialsJSON, judge.answerEveryPairWith)
	}
	if judge.cancelAfterAnswer {
		judge.cancel()
	}
	return types.JudgeResult{VerdictJSON: verdict, ModelFamily: "openai", FellBack: judge.fellBack}, nil
}

// monitorDriftMaterials is the §4.3 materials shape.
type monitorDriftMaterials struct {
	Criteria []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"criteria"`
	Samples []struct {
		RunID  string `json:"run_id"`
		Output string `json:"output"`
	} `json:"samples"`
}

// monitorVerdictForEveryPair builds a §4.3 verdict that gives every sent pair the same answer.
func monitorVerdictForEveryPair(materialsJSON json.RawMessage, answer string) json.RawMessage {
	var materials monitorDriftMaterials
	if err := json.Unmarshal(materialsJSON, &materials); err != nil {
		return json.RawMessage(`{"samples":[]}`)
	}
	var sampleVerdicts []string
	for _, sample := range materials.Samples {
		var criterionVerdicts []string
		for _, criterion := range materials.Criteria {
			criterionVerdicts = append(criterionVerdicts, fmt.Sprintf(`{"id":%q,"verdict":%q,"note":""}`, criterion.ID, answer))
		}
		sampleVerdicts = append(sampleVerdicts, fmt.Sprintf(`{"run_id":%q,"criteria":[%s]}`, sample.RunID, strings.Join(criterionVerdicts, ",")))
	}
	return json.RawMessage(`{"samples":[` + strings.Join(sampleVerdicts, ",") + `]}`)
}

// monitorTestHarness is one deployed project on a memory store: a live deployment, the x-posting intent
// (budget $15, criteria SC1–SC3), a verify report whose L4 baseline is 1.0, a fake run index and a fake judge.
type monitorTestHarness struct {
	store         *monitorFakeStore
	runRepository *monitorFakeRunRepository
	judge         *monitorFakeJudge
	clock         func() time.Time
	modelPrices   testutil.FakeModelPrices
}

// newMonitorTestHarness builds the healthy fixture project with no runs yet.
func newMonitorTestHarness(t *testing.T) *monitorTestHarness {
	t.Helper()
	store := &monitorFakeStore{MemoryFileStore: storage.NewMemoryFileStore()}
	harness := &monitorTestHarness{
		store:         store,
		runRepository: newMonitorFakeRunRepository(),
		judge:         &monitorFakeJudge{observedStore: store, answerEveryPairWith: "pass"},
		clock:         testutil.FixedClock(),
		modelPrices:   testutil.FakeModelPrices{},
	}
	harness.saveDeployment(t, deploymodels.DeploymentStatusLive, monitorTestDeployedAt)
	if err := intakerepositories.NewIntentRepository(store).SaveIntent(testutil.NewXPostingIntent()); err != nil {
		t.Fatalf("arrange intent: %v", err)
	}
	if _, err := verifyrepositories.NewReportRepository(store).SaveReport(monitorTestVerifyReport()); err != nil {
		t.Fatalf("arrange report: %v", err)
	}
	return harness
}

// monitorTestVerifyReport is a report created at the fixed time whose L4 criteria all passed (baseline 1.0).
func monitorTestVerifyReport() *verifymodels.VerifyReport {
	report := testutil.NewTestVerifyReport()
	report.SpecHash = monitorTestSpecHash
	report.Layers[verifymodels.LayerL4] = verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusPass,
		Criteria: []verifymodels.CriterionResult{
			{ID: "SC1", Status: sharedmodels.CheckStatusPass},
			{ID: "SC2", Status: sharedmodels.CheckStatusPass},
			{ID: "SC3", Status: sharedmodels.CheckStatusPass},
		},
	}
	return report
}

// saveDeployment writes deploy/deployment.json with the given status and deploy time.
func (harness *monitorTestHarness) saveDeployment(t *testing.T, status string, deployedAt time.Time) {
	t.Helper()
	deployment := &deploymodels.Deployment{
		SchemaVersion: deploymodels.CurrentDeploymentSchemaVersion,
		Target:        deploymodels.DeployTargetLocalCron,
		Scheduler:     "fake",
		EntryID:       "forge-9f2c41aa07be",
		Status:        status,
		SpecHash:      monitorTestSpecHash,
		Autonomy:      "L1",
		Schedule:      "0 9,13,18 * * 1-5",
		TimeZone:      "Europe/London",
		ScheduleMode:  deploymodels.ScheduleModeCalendar,
		DeployedAt:    deployedAt,
	}
	if err := deployrepositories.NewDeploymentRepository(harness.store).SaveDeployment(deployment); err != nil {
		t.Fatalf("arrange deployment: %v", err)
	}
}

// addRun adds one index line and the run's spans.
func (harness *monitorTestHarness) addRun(entry deploymodels.RunIndexEntry, spans ...deploymodels.TraceSpan) {
	harness.runRepository.entries = append(harness.runRepository.entries, entry)
	if len(spans) > 0 {
		harness.runRepository.spansByRunID[entry.RunID] = spans
	}
}

// addSucceededRun adds fixture run number index as succeeded, with one draft span and one publish span.
func (harness *monitorTestHarness) addSucceededRun(index int) {
	runID := monitorTestRunID(index)
	harness.addRun(
		monitorTestRun(runID, deploymodels.RunStatusSucceeded, monitorTestStartTime(index), monitorTestRunDuration, ""),
		monitorTestSpan(runID, "draft", `{"step":"draft"}`, monitorTestSpanCostUSD),
		monitorTestSpan(runID, "publish", fmt.Sprintf(`{"text":"post %d"}`, index), 0),
	)
}

// addSucceededRuns adds fixture runs firstIndex … lastIndex as succeeded.
func (harness *monitorTestHarness) addSucceededRuns(firstIndex int, lastIndex int) {
	for index := firstIndex; index <= lastIndex; index++ {
		harness.addSucceededRun(index)
	}
}

// addFailedRun adds fixture run number index as failed with the given error code and one span.
func (harness *monitorTestHarness) addFailedRun(index int, errorCode string) {
	runID := monitorTestRunID(index)
	harness.addRun(
		monitorTestRun(runID, deploymodels.RunStatusFailed, monitorTestStartTime(index), monitorTestRunDuration, errorCode),
		monitorTestSpan(runID, "publish", "null", monitorTestSpanCostUSD),
	)
}

// dependencies returns real repositories on the harness store plus the fakes.
func (harness *monitorTestHarness) dependencies(t *testing.T) types.MonitorDependencies {
	t.Helper()
	return types.MonitorDependencies{
		DeploymentRepository:        deployrepositories.NewDeploymentRepository(harness.store),
		RunRepository:               harness.runRepository,
		IntentRepository:            intakerepositories.NewIntentRepository(harness.store),
		ReportRepository:            verifyrepositories.NewReportRepository(harness.store),
		AlertRepository:             monitorrepositories.NewAlertRepository(harness.store),
		RegressionFixtureRepository: monitorrepositories.NewRegressionFixtureRepository(harness.store),
		JudgeAdapter:                harness.judge,
		SecretScanner:               shared.NewSecretScanner(),
		Clock:                       harness.clock,
		SpecRepository:              designrepositories.NewSpecRepository(harness.store),
		CostService:                 testutil.NewCostServiceWithPrices(t, harness.modelPrices),
		Logger:                      testutil.DiscardLogger(),
	}
}

// monitorTestSettings are the deploy run timeout (5m, so the latency limit is 4m0s) and the judge model.
func monitorTestSettings() types.MonitorSettings {
	return types.MonitorSettings{RunTimeout: monitorTestRunTimeout, JudgeModel: monitorTestJudgeModel}
}

// service builds the real monitor service with the default thresholds.
func (harness *monitorTestHarness) service(t *testing.T) types.MonitorService {
	t.Helper()
	return monitorBuildService(t, harness.dependencies(t))
}

// monitorBuildService builds the real monitor service with the given dependencies and the default thresholds.
func monitorBuildService(t *testing.T, dependencies types.MonitorDependencies) types.MonitorService {
	t.Helper()
	monitorService, err := monitor.NewMonitorService(dependencies, monitorTestSettings(), monitor.DefaultMonitorThresholds())
	if err != nil {
		t.Fatalf("expected the monitor service to build, got %v", err)
	}
	return monitorService
}

// fixtureFiles lists regressions/ on the harness store.
func (harness *monitorTestHarness) fixtureFiles(t *testing.T) []string {
	t.Helper()
	fixtureFiles, err := harness.store.MemoryFileStore.ListFiles(monitorFixturesFolder)
	if err != nil {
		t.Fatalf("list fixtures: %v", err)
	}
	return fixtureFiles
}

// alertsFileContent returns alerts.jsonl, or "" when it does not exist.
func (harness *monitorTestHarness) alertsFileContent(t *testing.T) string {
	t.Helper()
	data, err := harness.store.MemoryFileStore.ReadFile(monitorAlertsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatalf("read alerts: %v", err)
	}
	return string(data)
}

// listAlerts reads alerts.jsonl through the real repository.
func (harness *monitorTestHarness) listAlerts(t *testing.T) []monitormodels.Alert {
	t.Helper()
	alerts, err := monitorrepositories.NewAlertRepository(harness.store.MemoryFileStore).ListAlerts()
	if err != nil {
		t.Fatalf("list alerts: %v", err)
	}
	return alerts
}

// requireNothingWritten fails when a fixture, an alert or a judge call happened.
func (harness *monitorTestHarness) requireNothingWritten(t *testing.T) {
	t.Helper()
	if fixtureFiles := harness.fixtureFiles(t); len(fixtureFiles) != 0 {
		t.Errorf("expected no fixture, got %v", fixtureFiles)
	}
	if alertsContent := harness.alertsFileContent(t); alertsContent != "" {
		t.Errorf("expected no alert, got %q", alertsContent)
	}
	if len(harness.judge.requests) != 0 {
		t.Errorf("expected no judge call, got %d", len(harness.judge.requests))
	}
}

// monitorCheckByName returns the report's check with the given name, or fails.
func monitorCheckByName(t *testing.T, report monitormodels.MonitorReport, checkName string) monitormodels.MonitorCheck {
	t.Helper()
	for _, check := range report.Checks {
		if check.Name == checkName {
			return check
		}
	}
	t.Fatalf("expected a %s check in %+v", checkName, report.Checks)
	return monitormodels.MonitorCheck{}
}

// monitorAlertKeys returns the keys of the alerts, in order.
func monitorAlertKeys(alerts []monitormodels.Alert) []string {
	keys := []string{}
	for _, alert := range alerts {
		keys = append(keys, alert.Key)
	}
	return keys
}

// monitorAlertByKey returns the alert with the key, or fails.
func monitorAlertByKey(t *testing.T, alerts []monitormodels.Alert, key string) monitormodels.Alert {
	t.Helper()
	for _, alert := range alerts {
		if alert.Key == key {
			return alert
		}
	}
	t.Fatalf("expected an alert with key %q in %v", key, monitorAlertKeys(alerts))
	return monitormodels.Alert{}
}
