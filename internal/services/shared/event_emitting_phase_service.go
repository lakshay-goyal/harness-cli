package shared

import (
	"context"
	"errors"
	"slices"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// eventEmittingPhaseService wraps a PhaseService and reports when a phase starts and how it ends. Every method it does
// not name goes straight to the wrapped service. A lost event never changes a phase: state.json is the record.
type eventEmittingPhaseService struct {
	types.PhaseService
	sink      types.EventSink
	runID     func() string
	clock     func() time.Time
	startedAt map[sharedmodels.ProjectPhase]time.Time // the phases that started and did not finish yet
	// startedInRun are the phases that the running command or tool call started and did not finish yet, in order.
	startedInRun []sharedmodels.ProjectPhase
	candidates   []types.PhaseRunReporter
}

// cancelledRunReason is the reason of a phase that stopped because the user cancelled the command or the tool call.
const cancelledRunReason = "the run was cancelled"

// NewEventEmittingPhaseService returns a PhaseService that also sends phase_started and phase_finished events.
func NewEventEmittingPhaseService(inner types.PhaseService, sink types.EventSink, runID func() string, clock func() time.Time) types.EventEmittingPhaseService {
	return &eventEmittingPhaseService{PhaseService: inner, sink: sink, runID: runID, clock: clock,
		startedAt: map[sharedmodels.ProjectPhase]time.Time{}}
}

// StartPhase starts the phase and sends phase_started when it did start. A phase that is still open in this process goes
// on, so it gets no second phase_started.
func (service *eventEmittingPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	if err := service.PhaseService.StartPhase(phase); err != nil {
		return err
	}
	if !slices.Contains(service.startedInRun, phase) {
		service.startedInRun = append(service.startedInRun, phase)
	}
	if _, isOpen := service.startedAt[phase]; isOpen {
		return nil
	}
	service.startedAt[phase] = service.clock()
	eventadapters.EmitBestEffort(service.sink, service.runID(), eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: string(phase)})
	return nil
}

// CompletePhase completes the phase and sends phase_finished with the result passed.
func (service *eventEmittingPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	if err := service.PhaseService.CompletePhase(phase); err != nil {
		return err
	}
	service.emitFinished(types.PhaseFinishedData{Phase: string(phase), Result: eventadapters.PhaseResultPassed})
	return nil
}

// BlockPhase blocks the phase and sends phase_finished with the result failed and the reason.
func (service *eventEmittingPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	if err := service.PhaseService.BlockPhase(phase, reason); err != nil {
		return err
	}
	service.emitFinished(types.PhaseFinishedData{Phase: string(phase), Result: eventadapters.PhaseResultFailed, Reason: reason})
	return nil
}

// CancelPhase blocks the phase, so it can start again, and sends phase_finished with the result cancelled and the reason.
func (service *eventEmittingPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	if err := service.PhaseService.BlockPhase(phase, reason); err != nil {
		return err
	}
	service.emitFinished(types.PhaseFinishedData{Phase: string(phase), Result: eventadapters.PhaseResultCancelled, Reason: reason})
	return nil
}

// EndRun sends the missing phase_finished of every phase that the ended command or tool call started and left open.
func (service *eventEmittingPhaseService) EndRun(ctx context.Context, runError error) {
	// 1. End the phases of a candidate project the same way.
	for _, candidate := range service.candidates {
		candidate.EndRun(ctx, runError)
	}
	service.candidates = nil

	// 2. The next command or tool call starts with no phases of its own.
	openPhases := slices.Clone(service.startedInRun)
	service.startedInRun = nil

	// 3. Report each open phase, unless it waits for the user.
	result, reason := resultOfOpenPhase(ctx, runError)
	if result == "" {
		return
	}
	for _, phase := range openPhases {
		service.emitFinished(types.PhaseFinishedData{Phase: string(phase), Result: result, Reason: reason})
	}
}

// AddCandidate makes the next EndRun also end the phases of a candidate project.
func (service *eventEmittingPhaseService) AddCandidate(candidate types.PhaseRunReporter) {
	service.candidates = append(service.candidates, candidate)
}

// resultOfOpenPhase returns how a phase ended that nobody completed or blocked, and why. The result is blank when the
// phase is not over, because it waits for the user.
func resultOfOpenPhase(ctx context.Context, runError error) (string, string) {
	isCancelled := errors.Is(ctx.Err(), context.Canceled) || errors.Is(runError, context.Canceled)
	if isCancelled || sharederrors.ExitCodeFor(runError) == sharederrors.ExitCodeCancelled {
		return eventadapters.PhaseResultCancelled, cancelledRunReason
	}
	if runWaitsForUser(runError) {
		return "", ""
	}
	return eventadapters.PhaseResultFailed, "the run failed: " + PolicyErrorCode(runError)
}

// runWaitsForUser reports whether a command or tool call ended because the user decides next: it worked, a gate is not
// passed yet, or the answers file has no answer for the question.
func runWaitsForUser(runError error) bool {
	var answerMissing *sharederrors.ErrAnswerMissing
	return runError == nil || errors.As(runError, &answerMissing) ||
		sharederrors.ExitCodeFor(runError) == sharederrors.ExitCodeGateNotPassed
}

// emitFinished adds the time since the phase started and sends the event. The time is 0 when another process started
// the phase, because this one does not know when.
func (service *eventEmittingPhaseService) emitFinished(data types.PhaseFinishedData) {
	phase := sharedmodels.ProjectPhase(data.Phase)
	startedAt, isKnown := service.startedAt[phase]
	if isKnown {
		data.DurationMS = service.clock().Sub(startedAt).Milliseconds()
	}
	delete(service.startedAt, phase)
	service.startedInRun = slices.DeleteFunc(service.startedInRun, func(open sharedmodels.ProjectPhase) bool { return open == phase })
	eventadapters.EmitBestEffort(service.sink, service.runID(), eventadapters.EventTypePhaseFinished, data)
}
