package shared

import (
	"encoding/json"
	"sync"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

type observedEventLogService struct {
	types.EventLogService
	redactor types.EventRedactor
	// listenerMutex guards listener (ADR 0009 amends ADR 0005 for this one mutex).
	listenerMutex sync.Mutex
	listener      func(event types.Event)
}

// NewObservedEventLogService wraps an event log so a listener can watch it. The listener sees the event's data
// redacted by the same redactor the log uses, so a secret in a tool input never reaches the screen.
func NewObservedEventLogService(inner types.EventLogService, redactor types.EventRedactor) types.ObservedEventLogService {
	return &observedEventLogService{EventLogService: inner, redactor: redactor}
}

// SetListener replaces the listener.
func (service *observedEventLogService) SetListener(listener func(event types.Event)) {
	service.listenerMutex.Lock()
	defer service.listenerMutex.Unlock()
	service.listener = listener
}

// Emit writes the event to the log first, then tells the listener. The listener sees the event even when the
// write failed, because the screen should show what happened either way.
func (service *observedEventLogService) Emit(event types.Event) error {
	err := service.EventLogService.Emit(event)
	service.listenerMutex.Lock()
	listener := service.listener
	service.listenerMutex.Unlock()
	if listener != nil {
		listener(service.redactedForListener(event))
	}
	return err
}

// redactedForListener returns a copy of the event whose data has been through the redactor. Data that is no
// longer a JSON object after redaction is replaced by the same marker the log stores.
func (service *observedEventLogService) redactedForListener(event types.Event) types.Event {
	if len(event.Data) == 0 {
		return event
	}
	redactedData := []byte(service.redactor.RedactText(string(event.Data)))
	if !eventadapters.IsJSONObject(redactedData) {
		redactedData = []byte(redactionFailedEventData)
	}
	event.Data = json.RawMessage(redactedData)
	return event
}
