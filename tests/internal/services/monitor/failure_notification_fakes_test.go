package monitor_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Fixed texts of the post-run fixtures.
const (
	postRunTestSpecHash      = "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3"
	postRunNotificationsFile = "notifications.jsonl"
	postRunSeenFile          = "notifications_seen.json"
	postRunRunIndexFile      = "deploy/runs.jsonl"
	postRunTestSecretValue   = "sk-ant-postruntest-0123456789abcdef"
)

// postRunLogger returns a debug-level logger that writes into the buffer it also returns.
func postRunLogger() (*slog.Logger, *bytes.Buffer) {
	logBuffer := &bytes.Buffer{}
	return slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug})), logBuffer
}

// postRunLogLinesWith returns the log lines that contain every given text.
func postRunLogLinesWith(logBuffer *bytes.Buffer, texts ...string) []string {
	matchingLines := []string{}
	for _, line := range strings.Split(logBuffer.String(), "\n") {
		matches := line != ""
		for _, text := range texts {
			if !strings.Contains(line, text) {
				matches = false
			}
		}
		if matches {
			matchingLines = append(matchingLines, line)
		}
	}
	return matchingLines
}

// postRunFakeDeployService records the calls of all four methods and returns a set outcome and error.
type postRunFakeDeployService struct {
	deployment     *deploymodels.Deployment
	outcome        deploymodels.RunOutcome
	err            error
	deployTargets  []string
	undeployCalls  int
	startScheduled []bool
	decisions      []deploymodels.ApprovalDecision
	startContexts  []context.Context
	decideContexts []context.Context
	callOrder      *[]string // when set, "inner" is appended on StartRun and DecideRun
}

// Deploy records the target.
func (service *postRunFakeDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	service.deployTargets = append(service.deployTargets, target)
	return service.deployment, service.err
}

// Undeploy counts the call.
func (service *postRunFakeDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	service.undeployCalls++
	return service.deployment, service.err
}

// StartRun records the call and returns the set outcome and error.
func (service *postRunFakeDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	service.startScheduled = append(service.startScheduled, scheduled)
	service.startContexts = append(service.startContexts, ctx)
	if service.callOrder != nil {
		*service.callOrder = append(*service.callOrder, "inner")
	}
	return service.outcome, service.err
}

// DecideRun records the call and returns the set outcome and error.
func (service *postRunFakeDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	service.decisions = append(service.decisions, decision)
	service.decideContexts = append(service.decideContexts, ctx)
	if service.callOrder != nil {
		*service.callOrder = append(*service.callOrder, "inner")
	}
	return service.outcome, service.err
}

// postRunFakeMonitorService returns a set report and error and counts its calls.
type postRunFakeMonitorService struct {
	report    monitormodels.MonitorReport
	err       error
	calls     int
	contexts  []context.Context
	callOrder *[]string
}

// CheckMonitors counts the call and returns the set answer.
func (service *postRunFakeMonitorService) CheckMonitors(ctx context.Context) (monitormodels.MonitorReport, error) {
	service.calls++
	service.contexts = append(service.contexts, ctx)
	if service.callOrder != nil {
		*service.callOrder = append(*service.callOrder, "monitor")
	}
	return service.report, service.err
}

// postRunFakeFailureNotificationService records its requests and returns a set result and error.
type postRunFakeFailureNotificationService struct {
	result    monitor.FailureNotificationResult
	err       error
	requests  []monitor.FailureNotificationRequest
	contexts  []context.Context
	callOrder *[]string
}

// NotifyAfterRun records the request.
func (service *postRunFakeFailureNotificationService) NotifyAfterRun(ctx context.Context, request monitor.FailureNotificationRequest) (monitor.FailureNotificationResult, error) {
	service.requests = append(service.requests, request)
	service.contexts = append(service.contexts, ctx)
	if service.callOrder != nil {
		*service.callOrder = append(*service.callOrder, "notifier")
	}
	return service.result, service.err
}

// postRunPathFailingFileStore wraps a store and fails chosen reads, appends and writes by path.
type postRunPathFailingFileStore struct {
	storage.FileStore
	failReadPath          string
	failWritePath         string
	failAppendPath        string
	failAppendFromCall    int // the nth append (1-based) of failAppendPath and every later one fail
	appendCallsOfFailPath int
	writeCalls            map[string]int
}

// ReadFile fails for failReadPath.
func (store *postRunPathFailingFileStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == store.failReadPath {
		return nil, testutil.ErrDiskFull
	}
	return store.FileStore.ReadFile(relativePath)
}

// WriteFile counts the call and fails for failWritePath.
func (store *postRunPathFailingFileStore) WriteFile(relativePath string, data []byte) error {
	if store.writeCalls == nil {
		store.writeCalls = map[string]int{}
	}
	store.writeCalls[relativePath]++
	if relativePath == store.failWritePath {
		return testutil.ErrDiskFull
	}
	return store.FileStore.WriteFile(relativePath, data)
}

// AppendFile fails from the chosen call on for failAppendPath.
func (store *postRunPathFailingFileStore) AppendFile(relativePath string, data []byte) error {
	if relativePath == store.failAppendPath {
		store.appendCallsOfFailPath++
		if store.appendCallsOfFailPath >= store.failAppendFromCall {
			return testutil.ErrDiskFull
		}
	}
	return store.FileStore.AppendFile(relativePath, data)
}

// postRunHarness is a real FailureNotificationService on a memory store, plus handles to read and fill it.
type postRunHarness struct {
	memoryStore            *storage.MemoryFileStore
	fileStore              storage.FileStore
	intentRepository       intakerepositories.IntentRepository
	runRepository          deployrepositories.RunRepository
	notificationRepository monitorrepositories.NotificationRepository
	logBuffer              *bytes.Buffer
	clock                  func() time.Time
	service                monitor.FailureNotificationService
}

// postRunNewHarness builds the harness on the given store wrapper (nil means the plain memory store) and saves
// an intent with the given policy (a nil policy saves no intent).
func postRunNewHarness(t *testing.T, wrap func(storage.FileStore) storage.FileStore, policy *intakemodels.FailurePolicy) *postRunHarness {
	t.Helper()

	memoryStore := storage.NewMemoryFileStore()
	var fileStore storage.FileStore = memoryStore
	if wrap != nil {
		fileStore = wrap(memoryStore)
	}
	logger, logBuffer := postRunLogger()
	harness := &postRunHarness{
		memoryStore:            memoryStore,
		fileStore:              fileStore,
		intentRepository:       intakerepositories.NewIntentRepository(fileStore),
		runRepository:          deployrepositories.NewRunRepository(fileStore),
		notificationRepository: monitorrepositories.NewNotificationRepository(fileStore),
		logBuffer:              logBuffer,
		clock:                  testutil.FixedClock(),
	}
	if policy != nil {
		intent := testutil.NewJobSearchIntent()
		intent.FailurePolicy = *policy
		if err := harness.intentRepository.SaveIntent(intent); err != nil {
			t.Fatalf("arrange: could not save the intent: %v", err)
		}
	}
	service, err := monitor.NewFailureNotificationService(monitor.FailureNotificationDependencies{
		IntentRepository:       harness.intentRepository,
		RunRepository:          harness.runRepository,
		NotificationRepository: harness.notificationRepository,
		Clock:                  harness.clock,
		Logger:                 logger,
	})
	if err != nil {
		t.Fatalf("arrange: could not build the service: %v", err)
	}
	harness.service = service
	return harness
}

// postRunStart is the start time of fixture run number index: index hours after the fixed clock's day start.
func postRunStart(index int) time.Time {
	return time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC).Add(time.Duration(index) * time.Hour)
}

// postRunRunID is the run id of fixture run number index.
func postRunRunID(index int) string {
	return "run-" + string(rune('a'+index%26)) + "-" + postRunTwoDigits(index)
}

// postRunTwoDigits writes a number below 100 with two digits.
func postRunTwoDigits(number int) string {
	return string(rune('0'+(number/10)%10)) + string(rune('0'+number%10))
}

// postRunIndexEntry is one runs.jsonl line.
func postRunIndexEntry(runID string, status string, startedAt time.Time, errorCode string) deploymodels.RunIndexEntry {
	return deploymodels.RunIndexEntry{
		SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion,
		RunID:         runID,
		Status:        status,
		Trigger:       deploymodels.RunTriggerSchedule,
		ErrorCode:     errorCode,
		StartedAt:     startedAt,
		RecordedAt:    startedAt.Add(time.Minute),
	}
}

// postRunAppendIndex writes the entries to the run index in the given order.
func postRunAppendIndex(t *testing.T, harness *postRunHarness, entries ...deploymodels.RunIndexEntry) {
	t.Helper()

	for _, entry := range entries {
		if err := harness.runRepository.AppendRunIndexEntry(entry); err != nil {
			t.Fatalf("arrange: could not append a run index entry: %v", err)
		}
	}
}

// postRunFailedOutcome is the outcome of a failed run with the given id and error code.
func postRunFailedOutcome(runID string, errorCode string) deploymodels.RunOutcome {
	return deploymodels.RunOutcome{RunID: runID, Status: deploymodels.RunStatusFailed, Trigger: deploymodels.RunTriggerSchedule, ErrorCode: errorCode}
}

// postRunReport is a monitor report whose auth check has the given status.
func postRunReport(authStatus string) *monitormodels.MonitorReport {
	return &monitormodels.MonitorReport{
		SpecHash:         postRunTestSpecHash,
		DeploymentStatus: deploymodels.DeploymentStatusLive,
		CheckedAt:        testutil.FixedTime,
		Checks: []monitormodels.MonitorCheck{
			{Name: monitormodels.MonitorCheckSuccessRate, Status: monitormodels.MonitorStatusOK},
			{Name: monitormodels.MonitorCheckAuth, Status: authStatus},
		},
		Notes: []string{},
	}
}

// postRunListNotifications reads notifications.jsonl through the repository.
func postRunListNotifications(t *testing.T, harness *postRunHarness) []monitormodels.Notification {
	t.Helper()

	notifications, err := harness.notificationRepository.ListNotifications()
	if err != nil {
		t.Fatalf("could not list the notifications: %v", err)
	}
	return notifications
}

// postRunPolicy is a failure policy on the email channel with the given events.
func postRunPolicy(events ...string) *intakemodels.FailurePolicy {
	return &intakemodels.FailurePolicy{Notify: "email", On: events}
}
