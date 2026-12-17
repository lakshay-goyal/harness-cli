package shared_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// cancelledRunContext is the context of a command after Ctrl-C.
func cancelledRunContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// D97: a phase that a command or a tool call leaves open gets its phase_finished when the call ends, for every phase
// and without touching the saved state. A phase that waits for the user is not over, so it gets none.
func TestEndRunFinishesAPhaseThatWasLeftOpen(t *testing.T) {
	testCases := []struct {
		name       string
		ctx        context.Context
		runError   error
		wantResult string // "" means no event
	}{
		{"Ctrl-C", cancelledRunContext(), errors.New("build cancelled"), eventadapters.PhaseResultCancelled},
		{"a wrapped cancel", context.Background(), fmt.Errorf("the core: %w", context.Canceled), eventadapters.PhaseResultCancelled},
		{"an error with the cancelled exit code", context.Background(), sharederrors.NewErrPromptInputClosed("budget"), eventadapters.PhaseResultCancelled},
		{"another error", context.Background(), errors.New("spec.yaml is broken"), eventadapters.PhaseResultFailed},
		{"no error: the next gate is open", context.Background(), nil, ""},
		{"a pause at a gate", context.Background(), pipelineerrors.NewErrPipelinePaused("build", "fill in .env", "forge resume"), ""},
		{"an answer is missing in the answers file", context.Background(), sharederrors.NewErrAnswerMissing("design.pick_variant", "", "answers.json"), ""},
	}
	phases := []sharedmodels.ProjectPhase{sharedmodels.PhaseIntake, sharedmodels.PhaseResearch, sharedmodels.PhaseDesign,
		sharedmodels.PhaseBuild, sharedmodels.PhaseVerify, sharedmodels.PhaseSimulate, sharedmodels.PhaseDeploy}
	for _, testCase := range testCases {
		for _, phase := range phases {
			t.Run(testCase.name+"/"+string(phase), func(t *testing.T) {
				decorated, inner, sink, clock := newPhaseRunFixture()
				_ = decorated.StartPhase(phase)
				clock.advance(700 * time.Millisecond)

				decorated.EndRun(testCase.ctx, testCase.runError)
				decorated.EndRun(testCase.ctx, testCase.runError)

				if len(inner.calls) != 1 {
					t.Errorf("the saved state must not change, got the calls %v", inner.calls)
				}
				if testCase.wantResult == "" {
					if len(sink.Events) != 1 {
						t.Errorf("expected only phase_started, got %+v", sink.Events)
					}
					return
				}
				if len(sink.Events) != 2 || sink.Events[1].Type != eventadapters.EventTypePhaseFinished {
					t.Fatalf("expected one phase_finished, got %+v", sink.Events)
				}
				finished := phaseFinishedOf(t, sink.Events[1])
				if finished.Phase != string(phase) || finished.Result != testCase.wantResult || finished.DurationMS != 700 || finished.Reason == "" {
					t.Errorf("expected %s %s after 700 ms with a reason, got %+v", phase, testCase.wantResult, finished)
				}
			})
		}
	}
}

// newPhaseRunFixture is newPhaseEventsFixture with the run end in the returned type.
func newPhaseRunFixture() (types.EventEmittingPhaseService, *phaseEventsInnerService, *testutil.RecordingEventSink, *steppingClock) {
	inner := &phaseEventsInnerService{}
	sink := &testutil.RecordingEventSink{}
	clock := newSteppingClock(0)
	log := &phaseEventsLog{sink: sink, clock: clock.now}
	decorated := shared.NewEventEmittingPhaseService(inner, log, log, func() string { return testRunID }, clock.now)
	return decorated, inner, sink, clock
}

// D97: a phase that already ended gets no second phase_finished.
func TestEndRunSendsNothingForAPhaseThatEnded(t *testing.T) {
	endings := map[string]func(service types.PhaseService) error{
		"passed": func(service types.PhaseService) error { return service.CompletePhase(sharedmodels.PhaseDesign) },
		"failed": func(service types.PhaseService) error { return service.BlockPhase(sharedmodels.PhaseDesign, "broken") },
		"cancelled": func(service types.PhaseService) error {
			return service.CancelPhase(sharedmodels.PhaseDesign, "cancelled")
		},
	}
	for wantResult, endPhase := range endings {
		t.Run(wantResult, func(t *testing.T) {
			decorated, _, sink, _ := newPhaseRunFixture()
			_ = decorated.StartPhase(sharedmodels.PhaseDesign)
			_ = endPhase(decorated)

			decorated.EndRun(cancelledRunContext(), context.Canceled)

			if len(sink.Events) != 2 || phaseFinishedOf(t, sink.Events[1]).Result != wantResult {
				t.Errorf("expected one phase_finished with %s, got %+v", wantResult, sink.Events)
			}
		})
	}
}

// D97: in a chat a phase can wait for the user after one tool call. Cancelling a later call that did not start it
// leaves it waiting; starting it again goes on with the same phase_started.
func TestEndRunLeavesAPhaseOfAnEarlierCallOpen(t *testing.T) {
	decorated, _, sink, _ := newPhaseRunFixture()
	_ = decorated.StartPhase(sharedmodels.PhaseResearch)
	decorated.EndRun(context.Background(), nil)

	decorated.EndRun(cancelledRunContext(), context.Canceled)
	if len(sink.Events) != 1 {
		t.Fatalf("expected research still open, got %+v", sink.Events)
	}

	_ = decorated.StartPhase(sharedmodels.PhaseResearch)
	decorated.EndRun(cancelledRunContext(), context.Canceled)
	if len(sink.Events) != 2 || phaseFinishedOf(t, sink.Events[1]).Result != eventadapters.PhaseResultCancelled {
		t.Errorf("expected one phase_started and one cancelled phase_finished, got %+v", sink.Events)
	}
}

// D97: after a cancel the next start is a new phase_started with its own phase_finished.
func TestPhaseStartsAgainAfterACancelledRun(t *testing.T) {
	decorated, _, sink, _ := newPhaseRunFixture()
	_ = decorated.StartPhase(sharedmodels.PhaseBuild)
	decorated.EndRun(cancelledRunContext(), context.Canceled)
	_ = decorated.StartPhase(sharedmodels.PhaseBuild)
	_ = decorated.CompletePhase(sharedmodels.PhaseBuild)

	eventTypes := []string{}
	for _, event := range sink.Events {
		eventTypes = append(eventTypes, event.Type)
	}
	if len(eventTypes) != 4 || eventTypes[2] != eventadapters.EventTypePhaseStarted || phaseFinishedOf(t, sink.Events[3]).Result != eventadapters.PhaseResultPassed {
		t.Errorf("expected started, cancelled, started, passed, got %v", eventTypes)
	}
}

// D97: an update works in a candidate project with its own phases. They end together with the run of the live one.
func TestEndRunAlsoEndsThePhasesOfACandidate(t *testing.T) {
	live, _, liveSink, _ := newPhaseRunFixture()
	candidate, _, candidateSink, _ := newPhaseRunFixture()
	live.AddCandidate(candidate)
	_ = candidate.StartPhase(sharedmodels.PhaseVerify)

	live.EndRun(cancelledRunContext(), context.Canceled)

	if len(liveSink.Events) != 0 || len(candidateSink.Events) != 2 {
		t.Errorf("expected started and finished in the candidate's log only, got %d and %d events", len(liveSink.Events), len(candidateSink.Events))
	}
}

// D112 (2A-7): a cancel reaches the inner service as a cancel, not as a block.
func TestCancelPhaseCancelsTheInnerPhase(t *testing.T) {
	phases, inner, _, _ := newPhaseRunFixture()

	if err := phases.CancelPhase(sharedmodels.PhaseDesign, "cancelled"); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(inner.calls, []string{"cancel design: cancelled"}) {
		t.Errorf("expected one cancel, got %v", inner.calls)
	}
}
