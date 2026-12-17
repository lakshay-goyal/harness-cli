package shared_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// Needs shared.NewEventEmittingPhaseService and the phase event payloads (feature 012, slice 2).

// phaseEventsInnerService is the real service's stand-in: it records the calls and answers as programmed.
// Methods the decorator must not use are left to the nil embedded interface and would panic.
type phaseEventsInnerService struct {
	types.PhaseService
	startError    error
	completeError error
	blockError    error
	calls         []string
}

func (inner *phaseEventsInnerService) StartPhase(phase sharedmodels.ProjectPhase) error {
	inner.calls = append(inner.calls, "start "+string(phase))
	return inner.startError
}

func (inner *phaseEventsInnerService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	inner.calls = append(inner.calls, "complete "+string(phase))
	return inner.completeError
}

func (inner *phaseEventsInnerService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	inner.calls = append(inner.calls, "block "+string(phase)+": "+reason)
	return inner.blockError
}

func (inner *phaseEventsInnerService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	inner.calls = append(inner.calls, "cancel "+string(phase)+": "+reason)
	return inner.blockError
}

// ContinuePhase records the call: the running phase stays as it is.
func (inner *phaseEventsInnerService) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	inner.calls = append(inner.calls, "continue "+string(phase))
	return nil
}

// phaseEventsLog is the event log's stand-in: it passes every event to the recording sink and knows which phases are
// open, like the saved log.
type phaseEventsLog struct {
	sink       *testutil.RecordingEventSink
	clock      func() time.Time
	openPhases []types.OpenPhase
}

func (log *phaseEventsLog) Emit(event types.Event) error {
	if err := log.sink.Emit(event); err != nil {
		return err
	}
	var data types.PhaseStartedData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	if event.Type == eventadapters.EventTypePhaseStarted {
		log.openPhases = append(log.openPhases, types.OpenPhase{Phase: data.Phase, StartedAt: log.clock()})
		return nil
	}
	log.openPhases = slices.DeleteFunc(log.openPhases, func(open types.OpenPhase) bool { return open.Phase == data.Phase })
	return nil
}

func (log *phaseEventsLog) FindOpenPhases() []types.OpenPhase { return slices.Clone(log.openPhases) }

// newPhaseEventsFixture returns the decorator, its inner fake, the events it sends and the clock.
func newPhaseEventsFixture() (types.PhaseService, *phaseEventsInnerService, *testutil.RecordingEventSink, *steppingClock) {
	inner := &phaseEventsInnerService{}
	sink := &testutil.RecordingEventSink{}
	clock := newSteppingClock(0)
	log := &phaseEventsLog{sink: sink, clock: clock.now}
	decorated := shared.NewEventEmittingPhaseService(inner, log, log, func() string { return testRunID }, clock.now)
	return decorated, inner, sink, clock
}

// phaseEventData decodes the data of the n-th event into a PhaseFinishedData.
func phaseFinishedOf(t *testing.T, event types.Event) types.PhaseFinishedData {
	t.Helper()
	var data types.PhaseFinishedData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.Fatalf("event data is not PhaseFinishedData: %s", event.Data)
	}
	return data
}

// T3 (S08-016): a phase that starts and passes gives phase_started and phase_finished with the time in between.
func TestPhaseServiceEmitsStartedAndFinishedWithTheDuration(t *testing.T) {
	decorated, inner, sink, clock := newPhaseEventsFixture()

	startError := decorated.StartPhase(sharedmodels.PhaseResearch)
	clock.advance(1500 * time.Millisecond)
	completeError := decorated.CompletePhase(sharedmodels.PhaseResearch)

	if startError != nil || completeError != nil {
		t.Fatalf("expected no errors, got %v and %v", startError, completeError)
	}
	if len(inner.calls) != 2 {
		t.Errorf("expected both calls to reach the inner service, got %v", inner.calls)
	}
	if len(sink.Events) != 2 || sink.Events[0].Type != eventadapters.EventTypePhaseStarted || sink.Events[1].Type != eventadapters.EventTypePhaseFinished {
		t.Fatalf("expected phase_started then phase_finished, got %+v", sink.Events)
	}
	if sink.Events[0].RunID != testRunID || sink.Events[1].RunID != testRunID {
		t.Errorf("expected the run id on both events, got %q and %q", sink.Events[0].RunID, sink.Events[1].RunID)
	}
	if !sink.Events[0].At.Equal(testutil.FixedTime) || !sink.Events[1].At.Equal(testutil.FixedTime.Add(1500*time.Millisecond)) {
		t.Errorf("expected event times to match the measured duration, got %v and %v", sink.Events[0].At, sink.Events[1].At)
	}
	var started types.PhaseStartedData
	if err := json.Unmarshal(sink.Events[0].Data, &started); err != nil || started.Phase != "research" {
		t.Errorf("expected phase research, got %s", sink.Events[0].Data)
	}
	finished := phaseFinishedOf(t, sink.Events[1])
	if finished.Phase != "research" || finished.Result != eventadapters.PhaseResultPassed || finished.DurationMS != 1500 {
		t.Errorf("expected research passed after 1500 ms, got %+v", finished)
	}
}

// T3 (S08-016): a phase that fails still gives phase_finished, with the result failed and the reason.
func TestPhaseServiceEmitsFinishedWithResultFailedWhenThePhaseIsBlocked(t *testing.T) {
	decorated, _, sink, clock := newPhaseEventsFixture()
	_ = decorated.StartPhase(sharedmodels.PhaseDesign)
	clock.advance(300 * time.Millisecond)

	err := decorated.BlockPhase(sharedmodels.PhaseDesign, "design run failed: llm_error")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(sink.Events) != 2 || sink.Events[1].Type != eventadapters.EventTypePhaseFinished {
		t.Fatalf("expected phase_finished after the block, got %+v", sink.Events)
	}
	finished := phaseFinishedOf(t, sink.Events[1])
	if finished.Result != eventadapters.PhaseResultFailed || finished.Reason != "design run failed: llm_error" || finished.DurationMS != 300 {
		t.Errorf("expected failed with the reason after 300 ms, got %+v", finished)
	}
}

// T3 (S08-016): a phase that the user cancelled says cancelled, not failed.
func TestPhaseServiceEmitsFinishedWithResultCancelledWhenTheReasonIsACancel(t *testing.T) {
	decorated, _, sink, _ := newPhaseEventsFixture()
	_ = decorated.StartPhase(sharedmodels.PhaseResearch)

	err := decorated.CancelPhase(sharedmodels.PhaseResearch, "research run cancelled by the user")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if finished := phaseFinishedOf(t, sink.Events[len(sink.Events)-1]); finished.Result != eventadapters.PhaseResultCancelled {
		t.Errorf("expected cancelled, got %+v", finished)
	}
}

// T3: an inner error comes back unchanged, and a phase that could not start gives no phase_started.
func TestPhaseServiceReturnsInnerErrorsUnchangedAndEmitsNothingForAFailedStart(t *testing.T) {
	decorated, inner, sink, _ := newPhaseEventsFixture()
	inner.startError = errors.New("state.json is locked")

	err := decorated.StartPhase(sharedmodels.PhaseResearch)

	if !errors.Is(err, inner.startError) {
		t.Errorf("expected the inner error, got %v", err)
	}
	if len(sink.Events) != 0 {
		t.Errorf("expected no event for a phase that did not start, got %+v", sink.Events)
	}
}

// T3: a failing sink never fails the phase (the log is a record, the phase is the work).
func TestPhaseServiceIgnoresAFailingSink(t *testing.T) {
	inner := &phaseEventsInnerService{}
	sink := &testutil.RecordingEventSink{FailOnCall: 1}
	decorated := shared.NewEventEmittingPhaseService(inner, sink, &phaseEventsLog{sink: sink}, func() string { return testRunID }, testutil.FixedClock())

	err := decorated.StartPhase(sharedmodels.PhaseResearch)

	if err != nil {
		t.Errorf("expected the phase to start although the event was not saved, got %v", err)
	}
	if len(inner.calls) != 1 {
		t.Errorf("expected the inner call, got %v", inner.calls)
	}
}

// CurrentState returns the default state for this test phase service.
func (inner *phaseEventsInnerService) CurrentState() (*sharedmodels.ProjectState, error) {
	return &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Phase: sharedmodels.PhaseVerify}, nil
}
