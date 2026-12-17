package sharedrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// eventLogFileName is where the event log lives inside the forge folder.
const eventLogFileName = "events.jsonl"

// eventLogLineSeparator ends every line of events.jsonl.
const eventLogLineSeparator = "\n"

type eventRepository struct {
	fileStore types.FileStore
}

// NewEventRepository creates an EventRepository on top of any FileStore.
func NewEventRepository(fileStore types.FileStore) types.EventRepository {
	return &eventRepository{fileStore: fileStore}
}

// AppendEvent writes the event as one line ending in "\n".
func (repository *eventRepository) AppendEvent(event types.Event) error {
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
func (repository *eventRepository) ListEvents() ([]types.Event, error) {
	fileContent, err := repository.fileStore.ReadFile(eventLogFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []types.Event{}, nil
	}
	if err != nil {
		return nil, err
	}

	lines := strings.Split(string(fileContent), eventLogLineSeparator)
	// The piece after the final "\n" is empty and is not a line.
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	events := []types.Event{}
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
func decodeEventLine(lineNumber int, line string) (types.Event, error) {
	if strings.TrimSpace(line) == "" {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "line is blank", nil)
	}
	if !json.Valid([]byte(line)) {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "not valid JSON", nil)
	}
	if !eventadapters.IsJSONObject([]byte(line)) {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "not a JSON object", nil)
	}

	var event types.Event
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "not a valid event", err)
	}
	if event.SchemaVersion != eventadapters.CurrentEventSchemaVersion {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "schema_version must be 1", nil)
	}
	return markOldRunCostAsLegacy(event), nil
}

// markOldRunCostAsLegacy gives a run_finished event of an older Forge, whose usage names no cost source, the source
// "legacy_sdk": its cost is the Agent SDK's own figure. Only the copy in memory changes, the saved file does not.
func markOldRunCostAsLegacy(event types.Event) types.Event {
	if event.Type != eventadapters.EventTypeRunFinished {
		return event
	}
	var data map[string]json.RawMessage
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(event.Data, &data); err != nil || json.Unmarshal(data["usage"], &usage) != nil {
		return event
	}
	if string(usage["cost_source"]) != "" && string(usage["cost_source"]) != `""` {
		return event
	}
	usage["cost_source"] = json.RawMessage(`"` + types.CostSourceLegacySDK + `"`)
	encodedUsage, err := json.Marshal(usage)
	if err != nil {
		return event
	}
	data["usage"] = encodedUsage
	encodedData, err := json.Marshal(data)
	if err != nil {
		return event
	}
	event.Data = encodedData
	return event
}
