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
//
// Every phase_started gets one phase_finished. Which phases are open, and since when, comes from the saved event log, so
// a phase can start in one Forge process and end in a later one.
type eventEmittingPhaseService struct {
	types.PhaseService
	sink       types.EventSink
	openPhases types.OpenPhaseFinder
	runID      func() string
	clock      func() time.Time
	// unsavedStarts are the starts that the event log could not save. Only this process knows them.
	unsavedStarts map[sharedmodels.ProjectPhase]time.Time
	// startedInRun are the phases that the running command or tool call started or continued and did not finish yet.
	startedInRun []sharedmodels.ProjectPhase
	// keptOpenPhase is tried several times (KeepPhaseOpen), and keptEnd is the failed end of its last try.
	keptOpenPhase sharedmodels.ProjectPhase
	keptEnd       *types.PhaseFinishedData
	candidates    []types.PhaseRunReporter
}

// cancelledRunReason is the reason of a phase that stopped because the user cancelled the command or the tool call.
const cancelledRunReason = "the run was cancelled"

// restartedPhaseReasonSuffix follows the name of the earlier phase that started again and made an open phase out of date.
const restartedPhaseReasonSuffix = " started again"

// NewEventEmittingPhaseService returns a PhaseService that also sends phase_started and phase_finished events.
func NewEventEmittingPhaseService(inner types.PhaseService, sink types.EventSink, openPhases types.OpenPhaseFinder, runID func() string, clock func() time.Time) types.EventEmittingPhaseService {
	return &eventEmittingPhaseService{PhaseService: inner, sink: sink, openPhases: openPhases, runID: runID, clock: clock,
		unsavedStarts: map[sharedmodels.ProjectPhase]time.Time{}}
}

// StartPhase starts the phase and sends phase_started when it did start. An open phase goes on, so it gets no second
// phase_started. A later phase that is still open is out of date now, so it ends.
func (service *eventEmittingPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	if err := service.PhaseService.StartPhase(phase); err != nil {
		return err
	}
	service.endLaterPhases(phase)
	service.reportStart(phase)
	return nil
}

// ContinuePhase sends phase_started when the running phase is not open in the events.
func (service *eventEmittingPhaseService) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	if err := service.PhaseService.ContinuePhase(phase); err != nil {
		return err
	}
	service.reportStart(phase)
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
	end := types.PhaseFinishedData{Phase: string(phase), Result: eventadapters.PhaseResultFailed, Reason: reason}
	if phase == service.keptOpenPhase {
		service.keptEnd = &end
		return nil
	}
	service.emitFinished(end)
	return nil
}

// CancelPhase cancels the phase, so it can start again, and sends phase_finished with the result cancelled and the reason.
func (service *eventEmittingPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	if err := service.PhaseService.CancelPhase(phase, reason); err != nil {
		return err
	}
	service.emitFinished(types.PhaseFinishedData{Phase: string(phase), Result: eventadapters.PhaseResultCancelled, Reason: reason})
	return nil
}

// KeepPhaseOpen makes a failed end of the phase wait until EndKeptPhase.
func (service *eventEmittingPhaseService) KeepPhaseOpen(phase sharedmodels.ProjectPhase) {
	service.keptOpenPhase = phase
	service.keptEnd = nil
}

// EndKeptPhase sends the failed end of the last try. After a cancel it sends nothing: EndRun ends the phase then.
func (service *eventEmittingPhaseService) EndKeptPhase(ctx context.Context) {
	lastEnd := service.keptEnd
	service.keptOpenPhase = ""
	service.keptEnd = nil
	if lastEnd == nil || ctx.Err() != nil {
		return
	}
	service.emitFinished(*lastEnd)
}

// EndRun sends the missing phase_finished of every phase that the ended command or tool call started and left open. After
// that another Forge process may work on the phases of this project.
func (service *eventEmittingPhaseService) EndRun(ctx context.Context, runError error) {
	defer service.releasePhaseLock()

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
		if _, isOpen := service.findStart(phase); !isOpen {
			continue // another Forge process ended it
		}
		service.emitFinished(types.PhaseFinishedData{Phase: string(phase), Result: result, Reason: reason})
	}
}

// AddCandidate makes the next EndRun also end the phases of a candidate project. The candidate belongs to this run, and
// an update opens the same candidate more than once, so it works without a lock of its own.
func (service *eventEmittingPhaseService) AddCandidate(candidate types.PhaseRunReporter) {
	service.candidates = append(service.candidates, candidate)
	if holder, holdsLock := candidate.(phaseLockHolder); holdsLock {
		holder.workAsCandidate()
	}
}

// releasePhaseLock goes straight to the wrapped service, which holds the lock.
func (service *eventEmittingPhaseService) releasePhaseLock() {
	if holder, holdsLock := service.PhaseService.(phaseLockHolder); holdsLock {
		holder.releasePhaseLock()
	}
}

// workAsCandidate goes straight to the wrapped service, which holds the lock.
func (service *eventEmittingPhaseService) workAsCandidate() {
	if holder, holdsLock := service.PhaseService.(phaseLockHolder); holdsLock {
		holder.workAsCandidate()
	}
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

// reportStart sends phase_started, unless the phase is open already. The running command now works on the phase.
func (service *eventEmittingPhaseService) reportStart(phase sharedmodels.ProjectPhase) {
	if !slices.Contains(service.startedInRun, phase) {
		service.startedInRun = append(service.startedInRun, phase)
	}
	if phase == service.keptOpenPhase {
		service.keptEnd = nil // the next try runs, so the failure of the last one is not the end
	}
	if _, isOpen := service.findStart(phase); isOpen {
		return
	}
	startedAt := service.clock()
	event, eventError := eventadapters.NewEvent(service.runID(), eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: string(phase)})
	if eventError == nil {
		event.At = startedAt
		eventError = service.sink.Emit(event)
	}
	if eventError != nil { // the event log has logged it
		service.unsavedStarts[phase] = startedAt
	}
}

// endLaterPhases ends every open phase that comes after the started one, because it has to run again.
func (service *eventEmittingPhaseService) endLaterPhases(startedPhase sharedmodels.ProjectPhase) {
	for _, openPhase := range service.openPhases.FindOpenPhases() {
		phase := sharedmodels.ProjectPhase(openPhase.Phase)
		if phaseIndexOf(phase) > phaseIndexOf(startedPhase) {
			service.emitFinished(types.PhaseFinishedData{Phase: openPhase.Phase, Result: eventadapters.PhaseResultCancelled,
				Reason: string(startedPhase) + restartedPhaseReasonSuffix})
		}
	}
}

// findStart returns when an open phase started, and false for a phase that is not open.
func (service *eventEmittingPhaseService) findStart(phase sharedmodels.ProjectPhase) (time.Time, bool) {
	for _, openPhase := range service.openPhases.FindOpenPhases() {
		if openPhase.Phase == string(phase) {
			return openPhase.StartedAt, true
		}
	}
	startedAt, isOpen := service.unsavedStarts[phase]
	return startedAt, isOpen
}

// emitFinished adds the time since the first start of the phase and sends the event. A phase that an older Forge started
// has no start in the events, so it gets one here: an end never stands alone.
func (service *eventEmittingPhaseService) emitFinished(data types.PhaseFinishedData) {
	phase := sharedmodels.ProjectPhase(data.Phase)
	startedAt, isOpen := service.findStart(phase)
	if !isOpen {
		startedAt = service.clock()
		service.reportStart(phase)
	}
	finishedAt := service.clock()
	data.DurationMS = finishedAt.Sub(startedAt).Milliseconds()
	delete(service.unsavedStarts, phase)
	service.startedInRun = slices.DeleteFunc(service.startedInRun, func(open sharedmodels.ProjectPhase) bool { return open == phase })
	eventadapters.EmitPayloadAt(service.sink, service.runID(), eventadapters.EventTypePhaseFinished, data, finishedAt)
}
