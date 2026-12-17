package shared_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T4 (S08-023): the event log uses SplitRunTime for a finished run and logs working and waiting time separately.
func TestFinishingARunLogsWorkingAndWaitingTimeSeparately(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	var logText bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logText, &slog.HandlerOptions{Level: slog.LevelDebug}))
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	service := shared.NewEventLogService(sharedrepositories.NewEventRepository(fileStore),
		sharedrepositories.NewSessionRepository(fileStore), &testutil.RecordingBuildCostRecorder{},
		shared.NewPassThroughEventRedactor(), logger, clock)

	emit := func(eventType string, data any) {
		t.Helper()
		event, err := eventadapters.NewEvent("run-time", eventType, data)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.Emit(event); err != nil {
			t.Fatalf("expected the event to be saved, got %v", err)
		}
	}
	emit(eventadapters.EventTypeRunStarted, types.RunStartedData{ProfileName: "p", Model: "m"})
	now = now.Add(10 * time.Second)
	emit(eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateStarted})
	now = now.Add(40 * time.Second)
	emit(eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateEnded, Result: eventadapters.WaitResultAnswered, WaitedMS: 40000})
	now = now.Add(10 * time.Second)
	runFinishedData, _ := json.Marshal(types.RunFinishedData{ProfileName: "p", SessionID: "sess-1", StopReason: "completed",
		Usage:      types.Usage{Model: "m", InputTokens: 1, OutputTokens: 1, CostUSD: 0.1, CostSource: types.CostSourceOpenRouterCost},
		RunCostUSD: ptrCost(0.1), SessionCostUSD: ptrCost(0.1)})
	finished := types.Event{RunID: "run-time", Type: eventadapters.EventTypeRunFinished, Data: runFinishedData}
	if err := service.Emit(finished); err != nil {
		t.Fatalf("expected run_finished to be saved, got %v", err)
	}

	logged := logText.String()
	if !strings.Contains(logged, "working_ms=20000") || !strings.Contains(logged, "waiting_ms=40000") {
		t.Errorf("expected separate working and waiting times in %q", logged)
	}
}

func ptrCost(value float64) *float64 { return &value }
