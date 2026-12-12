package shared

import (
	"encoding/json"
	"sync"

	"harness_cli/internal/adapters/eventadapters"
)

// ObservedEventLogService is the event log plus one listener that sees every event as it is written. The forge
// agent's terminal UI listens, so the user sees the tool calls the phase services' own agents make (ADR 0009).
type ObservedEventLogService interface {
	EventLogService
	// SetListener replaces the listener; nil stops listening. The listener must be safe to call from any
	// goroutine, because research facets emit from RunBounded's goroutines.
	SetListener(listener func(event eventadapters.Event))
}

type observedEventLogService struct {
	EventLogService
	redactor EventRedactor
	// listenerMutex guards listener (ADR 0009 amends ADR 0005 for this one mutex).
	listenerMutex sync.Mutex
	listener      func(event eventadapters.Event)
}

// NewObservedEventLogService wraps an event log so a listener can watch it. The listener sees the event's data
// redacted by the same redactor the log uses, so a secret in a tool input never reaches the screen.
func NewObservedEventLogService(inner EventLogService, redactor EventRedactor) ObservedEventLogService {
	return &observedEventLogService{EventLogService: inner, redactor: redactor}
}

// SetListener replaces the listener.
func (service *observedEventLogService) SetListener(listener func(event eventadapters.Event)) {
	service.listenerMutex.Lock()
	defer service.listenerMutex.Unlock()
	service.listener = listener
}

// Emit writes the event to the log first, then tells the listener. The listener sees the event even when the
// write failed, because the screen should show what happened either way.
func (service *observedEventLogService) Emit(event eventadapters.Event) error {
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
func (service *observedEventLogService) redactedForListener(event eventadapters.Event) eventadapters.Event {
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
