package shared

import (
	"sync"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

type observedEventLogService struct {
	types.EventLogService
	redactor types.EventRedactor
	// listenerMutex guards listeners (ADR 0009 amends ADR 0005 for this one mutex).
	listenerMutex sync.Mutex
	listeners     []eventListener
	nextListener  int
}

type eventListener struct {
	id int
	fn func(event types.Event)
}

// NewObservedEventLogService wraps an event log so a listener can watch it. The listener sees the event's data
// redacted by the same redactor the log uses, so a secret in a tool input never reaches the screen.
func NewObservedEventLogService(inner types.EventLogService, redactor types.EventRedactor) types.ObservedEventLogService {
	return &observedEventLogService{EventLogService: inner, redactor: redactor}
}

// SetListener replaces every listener with one listener (nil clears them).
func (service *observedEventLogService) SetListener(listener func(event types.Event)) {
	service.listenerMutex.Lock()
	defer service.listenerMutex.Unlock()
	if listener == nil {
		service.listeners = nil
		return
	}
	service.nextListener++
	service.listeners = []eventListener{{id: service.nextListener, fn: listener}}
}

// AddListener adds one listener and returns a function that removes that listener again.
func (service *observedEventLogService) AddListener(listener func(event types.Event)) func() {
	service.listenerMutex.Lock()
	service.nextListener++
	id := service.nextListener
	service.listeners = append(service.listeners, eventListener{id: id, fn: listener})
	service.listenerMutex.Unlock()
	return func() {
		service.listenerMutex.Lock()
		defer service.listenerMutex.Unlock()
		for index, entry := range service.listeners {
			if entry.id == id {
				service.listeners = append(service.listeners[:index], service.listeners[index+1:]...)
				return
			}
		}
	}
}

// Emit writes the event to the log first, then tells every listener. A listener sees the event even when the
// write failed, because the screen should show what happened either way.
func (service *observedEventLogService) Emit(event types.Event) error {
	err := service.EventLogService.Emit(event)
	service.listenerMutex.Lock()
	listeners := append([]eventListener{}, service.listeners...)
	service.listenerMutex.Unlock()
	if len(listeners) == 0 {
		return err
	}
	redacted := service.redactedForListener(service.withPhaseOfFinishedRun(event))
	for _, listener := range listeners {
		listener.fn(redacted)
	}
	return err
}

// withPhaseOfFinishedRun adds the open phase to a run_finished event, so the screen can show the cost of each phase. The
// saved events are asked, because a phase that goes on in a later turn or Forge process has no second phase_started.
func (service *observedEventLogService) withPhaseOfFinishedRun(event types.Event) types.Event {
	if event.Type == eventadapters.EventTypeRunFinished {
		event.Phase = lastOpenPhase(service.FindOpenPhases())
	}
	return event
}

// redactedForListener returns a copy of the event whose data has been through the redactor. Data that is no
// longer a JSON object after redaction is replaced by the same marker the log stores.
func (service *observedEventLogService) redactedForListener(event types.Event) types.Event {
	if len(event.Data) == 0 {
		return event
	}
	event.Data = redactedEventData(service.redactor, event)
	return event
}
