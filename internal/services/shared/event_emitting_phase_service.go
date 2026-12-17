package shared

import (
	"time"

	"harness_cli/internal/adapters/eventadapters"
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
	startedAt map[sharedmodels.ProjectPhase]time.Time
}

// NewEventEmittingPhaseService returns a PhaseService that also sends phase_started and phase_finished events.
func NewEventEmittingPhaseService(inner types.PhaseService, sink types.EventSink, runID func() string, clock func() time.Time) types.PhaseService {
	return &eventEmittingPhaseService{PhaseService: inner, sink: sink, runID: runID, clock: clock,
		startedAt: map[sharedmodels.ProjectPhase]time.Time{}}
}

// StartPhase starts the phase and sends phase_started when it did start.
func (service *eventEmittingPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	if err := service.PhaseService.StartPhase(phase); err != nil {
		return err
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

// emitFinished adds the time since the phase started and sends the event. The time is 0 when another process started
// the phase, because this one does not know when.
func (service *eventEmittingPhaseService) emitFinished(data types.PhaseFinishedData) {
	phase := sharedmodels.ProjectPhase(data.Phase)
	startedAt, isKnown := service.startedAt[phase]
	if isKnown {
		data.DurationMS = service.clock().Sub(startedAt).Milliseconds()
	}
	delete(service.startedAt, phase)
	eventadapters.EmitBestEffort(service.sink, service.runID(), eventadapters.EventTypePhaseFinished, data)
}
