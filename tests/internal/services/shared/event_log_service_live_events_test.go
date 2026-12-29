package shared_test

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// These tests need the new Event fields (Seq, Phase, ElapsedMS), the new event types and their payload structs
// (feature 012, slice 2), so they live in their own file.

// steppingClock is a clock the test moves by hand. It is safe to call from many goroutines.
type steppingClock struct {
	mutex   sync.Mutex
	current time.Time
	step    time.Duration
}

// newSteppingClock starts at the fixed test time and moves forward by step on every call.
func newSteppingClock(step time.Duration) *steppingClock {
	return &steppingClock{current: testutil.FixedTime, step: step}
}

// now returns the current time, then moves the clock by one step.
func (clock *steppingClock) now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	returned := clock.current
	clock.current = clock.current.Add(clock.step)
	return returned
}

// advance moves the clock forward without a call.
func (clock *steppingClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.current = clock.current.Add(duration)
}

// newClockedEventLogService builds the real service on a store with the given clock.
func newClockedEventLogService(fileStore types.FileStore, clock func() time.Time) types.EventLogService {
	eventRepository := sharedrepositories.NewEventRepository(fileStore)
	sessionRepository := sharedrepositories.NewSessionRepository(fileStore)
	return shared.NewEventLogService(eventRepository, sessionRepository, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor(), sharedrepositories.NewEventTextRepository(fileStore), testutil.DiscardLogger(), clock)
}

// emitOfType emits one event of a run with the given type and data, failing the test on an error.
func emitOfType(t *testing.T, service types.EventLogService, runID string, eventType string, data string) {
	t.Helper()
	event := types.Event{RunID: runID, Type: eventType, Data: json.RawMessage(data)}
	if err := service.Emit(event); err != nil {
		t.Fatalf("expected %s to be emitted, got %v", eventType, err)
	}
}

// T1: a new event is saved as version 2 and keeps every old field; the new ones are on the line.
func TestEmitWritesVersionTwoWithTheOldFieldsAndTheNewOnes(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newClockedEventLogService(fileStore, testutil.FixedClock())

	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"hi"}`)

	storedLines := readEventLogLines(t, fileStore)
	if len(storedLines) != 1 {
		t.Fatalf("expected one line, got %v", storedLines)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(storedLines[0]), &fields); err != nil {
		t.Fatalf("expected JSON, got %v", err)
	}
	for _, name := range []string{"at", "run_id", "type", "data", "schema_version", "seq", "elapsed_ms"} {
		if _, found := fields[name]; !found {
			t.Errorf("expected the field %q on the line %s", name, storedLines[0])
		}
	}
	if string(fields["schema_version"]) != "2" || eventadapters.CurrentEventSchemaVersion != 2 {
		t.Errorf("expected version 2, got line %s and constant %d", fields["schema_version"], eventadapters.CurrentEventSchemaVersion)
	}
}

// T1, seq: it rises by one in one project file, across two runs, and carries on after the process restarts.
func TestEmitNumbersEventsAcrossRunsAndARestart(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	firstProcess := newClockedEventLogService(fileStore, testutil.FixedClock())
	emitOfType(t, firstProcess, "run-a", eventadapters.EventTypeRunStarted, `{"profile_name":"p","model":"m"}`)
	emitOfType(t, firstProcess, "run-a", eventadapters.EventTypeAssistantText, `{"text":"one"}`)
	emitOfType(t, firstProcess, "run-b", eventadapters.EventTypeAssistantText, `{"text":"two"}`)
	restartedProcess := newClockedEventLogService(fileStore, testutil.FixedClock())

	emitOfType(t, restartedProcess, "run-c", eventadapters.EventTypeAssistantText, `{"text":"three"}`)

	for index, line := range readEventLogLines(t, fileStore) {
		storedEvent := decodeEventLine(t, line)
		if storedEvent.Seq != int64(index+1) {
			t.Errorf("line %d: expected seq %d, got %d", index+1, index+1, storedEvent.Seq)
		}
	}
}

// T2 (race detector): parallel workers share one service. seq is unique and rises along the file, and the
// events carry different times.
func TestEmitFromParallelWorkersGivesUniqueRisingSeqAndDifferentTimes(t *testing.T) {
	const workerCount = 8
	const eventsPerWorker = 25
	fileStore := storage.NewMemoryFileStore()
	clock := newSteppingClock(time.Millisecond)
	service := newClockedEventLogService(fileStore, clock.now)
	emitOfType(t, service, testRunID, eventadapters.EventTypeRunStarted, `{"profile_name":"p","model":"m"}`)
	var workers sync.WaitGroup

	for worker := 0; worker < workerCount; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for count := 0; count < eventsPerWorker; count++ {
				event := types.Event{RunID: testRunID, Type: eventadapters.EventTypeAssistantText, Data: json.RawMessage(`{"text":"x"}`)}
				if err := service.Emit(event); err != nil {
					t.Errorf("expected no error, got %v", err)
					return
				}
			}
		}()
	}
	workers.Wait()

	storedLines := readEventLogLines(t, fileStore)
	if len(storedLines) != workerCount*eventsPerWorker+1 {
		t.Fatalf("expected %d lines, got %d", workerCount*eventsPerWorker+1, len(storedLines))
	}
	distinctTimes := map[int64]bool{}
	for index, line := range storedLines {
		storedEvent := decodeEventLine(t, line)
		if storedEvent.Seq != int64(index+1) {
			t.Fatalf("line %d: expected seq %d, got %d", index+1, index+1, storedEvent.Seq)
		}
		distinctTimes[storedEvent.ElapsedMS] = true
	}
	if len(distinctTimes) < 2 {
		t.Errorf("expected different elapsed times, got %v", distinctTimes)
	}
}

// T1: elapsed_ms counts from the first event of the run (run_started), by the injected clock.
func TestEmitStampsTheTimeSinceTheRunStarted(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	clock := newSteppingClock(0)
	service := newClockedEventLogService(fileStore, clock.now)
	emitOfType(t, service, testRunID, eventadapters.EventTypeRunStarted, `{"profile_name":"p","model":"m"}`)
	clock.advance(2500 * time.Millisecond)

	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"later"}`)

	storedLines := readEventLogLines(t, fileStore)
	if first, second := decodeEventLine(t, storedLines[0]), decodeEventLine(t, storedLines[1]); first.ElapsedMS != 0 || second.ElapsedMS != 2500 {
		t.Errorf("expected 0 ms and 2500 ms, got %d and %d", first.ElapsedMS, second.ElapsedMS)
	}
}

// T1: the phase of an event is the phase that is running; phase_finished still names its own phase, the next event none.
func TestEmitStampsTheCurrentPhase(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newClockedEventLogService(fileStore, testutil.FixedClock())

	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"before"}`)
	emitOfType(t, service, testRunID, eventadapters.EventTypePhaseStarted, `{"phase":"research"}`)
	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"during"}`)
	emitOfType(t, service, testRunID, eventadapters.EventTypePhaseFinished, `{"phase":"research","result":"passed","ms":10}`)
	emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"after"}`)

	expectedPhases := []string{"", "research", "research", "research", ""}
	for index, line := range readEventLogLines(t, fileStore) {
		if storedEvent := decodeEventLine(t, line); storedEvent.Phase != expectedPhases[index] {
			t.Errorf("event %d (%s): expected phase %q, got %q", index+1, storedEvent.Type, expectedPhases[index], storedEvent.Phase)
		}
	}
}

// T3: the log accepts every new event type with its payload struct, and gives the data back unchanged.
func TestEmitAcceptsEveryNewEventTypeWithItsPayload(t *testing.T) {
	cost := 0.0123
	payloads := []struct {
		eventType string
		payload   any
	}{
		{eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: "research"}},
		{eventadapters.EventTypePhaseFinished, types.PhaseFinishedData{Phase: "research", Result: eventadapters.PhaseResultPassed, DurationMS: 1200}},
		{eventadapters.EventTypeProgress, types.ProgressData{Label: "facets", Done: 2, Total: 6}},
		{eventadapters.EventTypeModelCall, types.ModelCallData{Role: "judge", Provider: "openrouter", Model: "m", InputTokens: 10, OutputTokens: 5, ThinkingTokens: 2, DurationMS: 800, Result: eventadapters.ModelCallResultOK, CostUSD: &cost, CostSource: types.CostSourceOpenRouterCost}},
		{eventadapters.EventTypeRepair, types.RepairData{Cause: "L1 failed on draft", Attempt: 1}},
		{eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateStarted}},
		{eventadapters.EventTypeFrameworkCheck, types.FrameworkCheckData{Stage: "build", Expected: "3 nodes", Found: "3 nodes", Source: "docs", Result: "ok"}},
		{eventadapters.EventTypeToolLimit, types.ToolLimitData{Role: "researcher", Tool: "WebFetch", Count: 40}},
		{eventadapters.EventTypeChatTool, types.ChatToolData{SessionID: "s", Turn: 2, ToolUseID: "call_1", Tool: "run_build", Arguments: json.RawMessage(`{"a":1}`), ResultLength: 40, DurationMS: 7}},
	}
	for _, testCase := range payloads {
		t.Run(testCase.eventType, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newClockedEventLogService(fileStore, testutil.FixedClock())
			event, err := eventadapters.NewEvent(testRunID, testCase.eventType, testCase.payload)
			if err != nil {
				t.Fatalf("could not encode the payload: %v", err)
			}

			emitError := service.Emit(event)

			if emitError != nil {
				t.Fatalf("expected the type %q to be accepted, got %v", testCase.eventType, emitError)
			}
			listedEvents, err := service.ListEvents(testRunID)
			if err != nil || len(listedEvents) != 1 || listedEvents[0].Type != testCase.eventType {
				t.Fatalf("expected the event back, got %+v, %v", listedEvents, err)
			}
			if string(listedEvents[0].Data) != string(event.Data) {
				t.Errorf("expected data %s, got %s", event.Data, listedEvents[0].Data)
			}
		})
	}
}

// T1: a reader gets the events in the order of seq.
func TestListEventsReturnsEventsInSeqOrder(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newClockedEventLogService(fileStore, testutil.FixedClock())
	for count := 0; count < 5; count++ {
		emitOfType(t, service, testRunID, eventadapters.EventTypeAssistantText, `{"text":"x"}`)
	}

	listedEvents, err := service.ListEvents("")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for index, listedEvent := range listedEvents {
		if listedEvent.Seq != int64(index+1) {
			t.Errorf("event %d: expected seq %d, got %d", index, index+1, listedEvent.Seq)
		}
	}
}
