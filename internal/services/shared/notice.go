package shared

import (
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// EmitNotice sends one line that Forge itself says to the person (not a model) to the event sink.
func EmitNotice(sink types.EventSink, runID string, at time.Time, text string) error {
	event, err := eventadapters.NewEvent(runID, eventadapters.EventTypeAssistantText, types.AssistantTextData{Text: text, Notice: true})
	if err != nil {
		return err
	}
	event.At = at
	event.SchemaVersion = eventadapters.CurrentEventSchemaVersion
	return sink.Emit(event)
}
