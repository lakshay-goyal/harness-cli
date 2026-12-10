package sharedrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/storage"
)

// eventLogFileName is where the event log lives inside the forge folder.
const eventLogFileName = "events.jsonl"

// eventLogLineSeparator ends every line of events.jsonl.
const eventLogLineSeparator = "\n"

// EventRepository appends to and reads .forge/events.jsonl.
type EventRepository interface {
	// AppendEvent writes the event as one compact JSON line (HTML escaping off) with one AppendFile call.
	AppendEvent(event eventadapters.Event) error
	// ListEvents returns every event in file order. A missing file gives an empty list;
	// a bad line gives ErrEventLogCorrupt; a read failure is returned as it is.
	ListEvents() ([]eventadapters.Event, error)
}

type eventRepository struct {
	fileStore storage.FileStore
}

// NewEventRepository creates an EventRepository on top of any FileStore.
func NewEventRepository(fileStore storage.FileStore) EventRepository {
	return &eventRepository{fileStore: fileStore}
}

// AppendEvent writes the event as one line ending in "\n".
func (repository *eventRepository) AppendEvent(event eventadapters.Event) error {
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	// Keep "<", ">" and "&" as written, so the log reads like the text the agent saw.
	encoder.SetEscapeHTML(false)
	// Encode writes compact JSON followed by one "\n".
	if err := encoder.Encode(event); err != nil {
		return err
	}
	return repository.fileStore.AppendFile(eventLogFileName, line.Bytes())
}

// ListEvents reads the whole log and decodes it line by line.
func (repository *eventRepository) ListEvents() ([]eventadapters.Event, error) {
	fileContent, err := repository.fileStore.ReadFile(eventLogFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []eventadapters.Event{}, nil
	}
	if err != nil {
		return nil, err
	}

	lines := strings.Split(string(fileContent), eventLogLineSeparator)
	// The piece after the final "\n" is empty and is not a line.
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	events := []eventadapters.Event{}
	for lineIndex, line := range lines {
		event, err := decodeEventLine(lineIndex+1, line)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

// decodeEventLine turns one line into an event, or ErrEventLogCorrupt naming the 1-based line number.
func decodeEventLine(lineNumber int, line string) (eventadapters.Event, error) {
	if strings.TrimSpace(line) == "" {
		return eventadapters.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "line is blank", nil)
	}
	if !json.Valid([]byte(line)) {
		return eventadapters.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "not valid JSON", nil)
	}
	if !eventadapters.IsJSONObject([]byte(line)) {
		return eventadapters.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "not a JSON object", nil)
	}

	var event eventadapters.Event
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return eventadapters.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "not a valid event", err)
	}
	if event.SchemaVersion != eventadapters.CurrentEventSchemaVersion {
		return eventadapters.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "schema_version must be 1", nil)
	}
	return event, nil
}
