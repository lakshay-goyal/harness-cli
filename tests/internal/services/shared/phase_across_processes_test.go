package shared_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// forgeProcess is what one Forge process has in memory: its event log and its phase service with events. Two of them
// on one store are two processes in one project.
type forgeProcess struct {
	events types.EventLogService
	phases types.EventEmittingPhaseService
}

// startForgeProcess builds a new process on the saved files.
func startForgeProcess(fileStore types.FileStore, clock *steppingClock) forgeProcess {
	events := newClockedEventLogService(fileStore, clock.now)
	phases := shared.NewEventEmittingPhaseService(newTestPhaseService(fileStore, clock.now), events, events,
		func() string { return testRunID }, clock.now)
	return forgeProcess{events: events, phases: phases}
}

// requireAllWorked fails the test on the first error of the list.
func requireAllWorked(t *testing.T, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

// passIntake approves the gate of intake and completes it.
func passIntake(phases types.PhaseService) error {
	gate := sharedmodels.GateRecord{Gate: sharedmodels.GateIntentSigned, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
	return errors.Join(phases.RecordGate(gate), phases.CompletePhase(sharedmodels.PhaseIntake))
}

// phaseEventsOf returns the phase events of the log in order, each as "research started" or "research passed 1500ms".
func phaseEventsOf(t *testing.T, fileStore types.FileStore) []string {
	t.Helper()
	events, _, err := sharedrepositories.NewEventRepository(fileStore).ListReadableEvents()
	requireAllWorked(t, err)
	lines := []string{}
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypePhaseStarted:
			lines = append(lines, event.Phase+" started")
		case eventadapters.EventTypePhaseFinished:
			finished := phaseFinishedOf(t, event)
			lines = append(lines, fmt.Sprintf("%s %s %dms", finished.Phase, finished.Result, finished.DurationMS))
		}
	}
	return lines
}

// requirePhaseEvents compares the phase events of the log with the expected ones.
func requirePhaseEvents(t *testing.T, fileStore types.FileStore, expected ...string) {
	t.Helper()
	if actual := phaseEventsOf(t, fileStore); !slices.Equal(actual, expected) {
		t.Errorf("expected the phase events %v, got %v", expected, actual)
	}
}

// requireEveryEventHasPhase checks that each event between the first start and the last end carries the phase.
func requireEveryEventHasPhase(t *testing.T, fileStore types.FileStore, phase string) {
	t.Helper()
	events, _, err := sharedrepositories.NewEventRepository(fileStore).ListReadableEvents()
	requireAllWorked(t, err)
	for _, event := range events {
		if event.Phase != phase {
			t.Errorf("expected %s on event %d %s, got %q", phase, event.Seq, event.Type, event.Phase)
		}
	}
}

// D102 point 2: a phase that goes on in a later process has one start and one end. The time counts from the first
// start, and every event in between carries the phase.
func TestAPhaseGoesOnInALaterProcess(t *testing.T) {
	goOnInLaterProcess := map[string]func(phases types.PhaseService) error{
		"the later process starts the phase again":          func(phases types.PhaseService) error { return phases.StartPhase(sharedmodels.PhaseIntake) },
		"the later process continues the running phase":     func(phases types.PhaseService) error { return phases.ContinuePhase(sharedmodels.PhaseIntake) },
		"the later process only records how the phase ends": func(types.PhaseService) error { return nil },
	}
	for name, goOn := range goOnInLaterProcess {
		t.Run(name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			clock := newSteppingClock(0)
			firstProcess := startForgeProcess(fileStore, clock)
			requireAllWorked(t, firstProcess.phases.StartPhase(sharedmodels.PhaseIntake))
			firstProcess.phases.EndRun(context.Background(), nil)
			clock.advance(2 * time.Second)

			laterProcess := startForgeProcess(fileStore, clock)
			emitOfType(t, laterProcess.events, "run-later", eventadapters.EventTypeAssistantText, `{"text":"before"}`)
			requireAllWorked(t, goOn(laterProcess.phases))
			emitOfType(t, laterProcess.events, "run-later", eventadapters.EventTypeAssistantText, `{"text":"after"}`)
			clock.advance(time.Second)
			requireAllWorked(t, passIntake(laterProcess.phases))

			requirePhaseEvents(t, fileStore, "intake started", "intake passed 3000ms")
			requireEveryEventHasPhase(t, fileStore, "intake")
		})
	}
}

// D102 point 2: a killed process leaves the phase open, and its last line may be only half there. The next process
// goes on with the same start.
func TestAPhaseGoesOnAfterAKilledProcess(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newSteppingClock(0)
	requireAllWorked(t, startForgeProcess(fileStore, clock).phases.StartPhase(sharedmodels.PhaseIntake))
	requireAllWorked(t, fileStore.AppendFile("events.jsonl", []byte(`{"at":"2026-12-17T09:`)))
	clock.advance(4 * time.Second)

	nextProcess := startForgeProcess(fileStore, clock)
	requireAllWorked(t, nextProcess.phases.StartPhase(sharedmodels.PhaseIntake), passIntake(nextProcess.phases))

	requirePhaseEvents(t, fileStore, "intake started", "intake passed 4000ms")
	requireEveryEventHasPhase(t, fileStore, "intake")
}

// D102 point 2: after a cancel the phase ended in the events, but the saved state still says running. Going on with it
// is a new start, and the time counts from there.
func TestAContinuedPhaseStartsAgainAfterACancel(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newSteppingClock(0)
	firstProcess := startForgeProcess(fileStore, clock)
	requireAllWorked(t, firstProcess.phases.StartPhase(sharedmodels.PhaseIntake))
	clock.advance(time.Second)
	firstProcess.phases.EndRun(cancelledRunContext(), context.Canceled)
	clock.advance(time.Minute)

	laterProcess := startForgeProcess(fileStore, clock)
	requireAllWorked(t, laterProcess.phases.ContinuePhase(sharedmodels.PhaseIntake))
	clock.advance(2 * time.Second)
	laterProcess.phases.EndRun(cancelledRunContext(), context.Canceled)

	requirePhaseEvents(t, fileStore, "intake started", "intake cancelled 1000ms", "intake started", "intake cancelled 2000ms")
}

// D102 point 2: ContinuePhase is only for a running phase, and it leaves the saved state as it is.
func TestContinuePhaseNeedsARunningPhaseAndKeepsTheState(t *testing.T) {
	fileStore := newInitializedStore(t)
	process := startForgeProcess(fileStore, newSteppingClock(0))

	if err := process.phases.ContinuePhase(sharedmodels.PhaseIntake); err == nil {
		t.Error("expected an error for a phase that does not run")
	}
	requireAllWorked(t, process.phases.StartPhase(sharedmodels.PhaseIntake))
	stateBefore, err := fileStore.ReadFile(testStateFileName)
	requireAllWorked(t, err, process.phases.ContinuePhase(sharedmodels.PhaseIntake))
	stateAfter, err := fileStore.ReadFile(testStateFileName)

	if err != nil || !bytes.Equal(stateBefore, stateAfter) {
		t.Errorf("expected the same state.json, got\n%s\nand then\n%s (%v)", stateBefore, stateAfter, err)
	}
	requirePhaseEvents(t, fileStore, "intake started")
}

// D102 point 2: when an earlier phase starts again, a later one that still waits is out of date. It ends first.
func TestAnEarlierPhaseThatStartsAgainEndsTheOpenLaterOne(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newSteppingClock(0)
	firstProcess := startForgeProcess(fileStore, clock)
	requireAllWorked(t, firstProcess.phases.StartPhase(sharedmodels.PhaseIntake), passIntake(firstProcess.phases),
		firstProcess.phases.StartPhase(sharedmodels.PhaseResearch))
	clock.advance(time.Second)

	laterProcess := startForgeProcess(fileStore, clock)
	requireAllWorked(t, laterProcess.phases.StartPhase(sharedmodels.PhaseIntake), passIntake(laterProcess.phases))

	requirePhaseEvents(t, fileStore, "intake started", "intake passed 0ms", "research started", "research cancelled 1000ms",
		"intake started", "intake passed 0ms")
}

// D102 point 2: an older Forge started the phase without an event. Its end gets a start, so an end never stands alone.
func TestAPhaseOfAnOlderForgeGetsItsStartWithItsEnd(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newSteppingClock(0)
	requireAllWorked(t, newTestPhaseService(fileStore, clock.now).StartPhase(sharedmodels.PhaseIntake))

	requireAllWorked(t, passIntake(startForgeProcess(fileStore, clock).phases))

	requirePhaseEvents(t, fileStore, "intake started", "intake passed 0ms")
}

// D102 point 2: while this process runs, another one can start and end a phase. The next event here knows it.
func TestAnEventKnowsThePhaseThatAnotherRunningProcessStarted(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newSteppingClock(0)
	firstProcess, secondProcess := startForgeProcess(fileStore, clock), startForgeProcess(fileStore, clock)
	emitOfType(t, firstProcess.events, "run-first", eventadapters.EventTypeAssistantText, `{"text":"one"}`)
	requireAllWorked(t, secondProcess.phases.StartPhase(sharedmodels.PhaseIntake))
	emitOfType(t, firstProcess.events, "run-first", eventadapters.EventTypeAssistantText, `{"text":"two"}`)
	requireAllWorked(t, passIntake(secondProcess.phases))
	emitOfType(t, firstProcess.events, "run-first", eventadapters.EventTypeAssistantText, `{"text":"three"}`)

	events, err := firstProcess.events.ListEvents("run-first")

	if err != nil || len(events) != 3 || events[0].Phase != "" || events[1].Phase != "intake" || events[2].Phase != "" {
		t.Errorf("expected no phase, intake and no phase, got %+v (%v)", events, err)
	}
}

// D102 point 3: while a phase is kept open, a failed try saves the state but does not end the phase in the events. The
// phase ends once, after the last try.
func TestAKeptPhaseEndsOnceAfterTheLastTry(t *testing.T) {
	const phase = sharedmodels.PhaseIntake
	testCases := []struct {
		name         string
		lastTry      func(phases types.PhaseService) error
		ctx          context.Context
		runError     error
		expectedEnd  string
		expectedStop sharedmodels.PhaseStatus
	}{
		{"the last try passes", passIntake,
			context.Background(), nil, "intake passed 3000ms", sharedmodels.PhaseStatusPassed},
		{"the last try fails too", func(phases types.PhaseService) error { return phases.BlockPhase(phase, "L1 failed again") },
			context.Background(), errors.New("the fix budget is spent"), "intake failed 3000ms", sharedmodels.PhaseStatusBlocked},
		{"the user cancels after a failed try", func(phases types.PhaseService) error { return phases.BlockPhase(phase, "L1 failed again") },
			cancelledRunContext(), context.Canceled, "intake cancelled 3000ms", sharedmodels.PhaseStatusBlocked},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			clock := newSteppingClock(0)
			process := startForgeProcess(fileStore, clock)

			process.phases.KeepPhaseOpen(phase)
			requireAllWorked(t, process.phases.StartPhase(phase))
			clock.advance(time.Second)
			requireAllWorked(t, process.phases.BlockPhase(phase, "L1 failed"))
			stateAfterFirstTry, err := process.phases.CurrentState()
			requireAllWorked(t, err)
			emitOfType(t, process.events, "run-repair", eventadapters.EventTypeAssistantText, `{"text":"repairing"}`)
			clock.advance(2 * time.Second)
			requireAllWorked(t, process.phases.StartPhase(phase), testCase.lastTry(process.phases))
			process.phases.EndKeptPhase(testCase.ctx)
			process.phases.EndRun(testCase.ctx, testCase.runError)

			requirePhaseEvents(t, fileStore, "intake started", testCase.expectedEnd)
			requireEveryEventHasPhase(t, fileStore, "intake")
			if stateAfterFirstTry.Phases[phase].Status != sharedmodels.PhaseStatusBlocked {
				t.Errorf("the failed try must be saved at once, got %+v", stateAfterFirstTry.Phases[phase])
			}
			if state, err := process.phases.CurrentState(); err != nil || state.Phases[phase].Status != testCase.expectedStop {
				t.Errorf("expected the saved state %s, got %+v (%v)", testCase.expectedStop, state, err)
			}
		})
	}
}

// D102 point 3: without KeepPhaseOpen every failure ends the phase at once, also after an earlier kept phase.
func TestAPhaseEndsAtOnceAfterTheKeptOneIsReleased(t *testing.T) {
	fileStore := newInitializedStore(t)
	process := startForgeProcess(fileStore, newSteppingClock(0))
	process.phases.KeepPhaseOpen(sharedmodels.PhaseIntake)
	process.phases.EndKeptPhase(context.Background())

	requireAllWorked(t, process.phases.StartPhase(sharedmodels.PhaseIntake), process.phases.BlockPhase(sharedmodels.PhaseIntake, "broken"))

	requirePhaseEvents(t, fileStore, "intake started", "intake failed 0ms")
}

// noEventsFileStore cannot append to the event log.
type noEventsFileStore struct{ *storage.MemoryFileStore }

func (fileStore noEventsFileStore) AppendFile(relativePath string, data []byte) error {
	if strings.HasSuffix(relativePath, "/events.jsonl") || relativePath == "events.jsonl" {
		return errors.New("the disk is full")
	}
	return fileStore.MemoryFileStore.AppendFile(relativePath, data)
}

// D102 point 2: when the log cannot be written the phase still works.
func TestAPhaseWorksWhenItsEventsCannotBeSaved(t *testing.T) {
	fileStore := noEventsFileStore{newInitializedStore(t)}
	process := startForgeProcess(fileStore, newSteppingClock(0))

	requireAllWorked(t, process.phases.StartPhase(sharedmodels.PhaseIntake), process.phases.StartPhase(sharedmodels.PhaseIntake),
		passIntake(process.phases))

	requirePhaseEvents(t, fileStore)
}
