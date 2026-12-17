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
	"harness_cli/internal/types"
)

// eventLogFileName is where the event log lives inside the forge folder.
const eventLogFileName = "events.jsonl"

// eventLogLineSeparator ends every line of events.jsonl.
const eventLogLineSeparator = "\n"

// numberedEventLine is the line of an event that has a number. Its own ElapsedMS takes the place of the event's, so the
// first event of a run says "elapsed_ms":0 instead of leaving the field out.
type numberedEventLine struct {
	types.Event
	ElapsedMS int64 `json:"elapsed_ms"`
}

type eventRepository struct {
	fileStore types.LastLineFileStore
}

// NewEventRepository creates an EventRepository on top of any FileStore.
func NewEventRepository(fileStore types.FileStore) types.EventRepository {
	return &eventRepository{fileStore: storage.AsLastLineFileStore(fileStore)}
}

// AppendEvent writes the event as one line ending in "\n". When the log ends with half a line, because a process was
// stopped while it wrote, the event starts on a new line. So only that half line is lost.
func (repository *eventRepository) AppendEvent(event types.Event) error {
	var line bytes.Buffer
	lineCanStart, err := repository.fileStore.EndsWithLineBreak(eventLogFileName)
	if err != nil {
		return err
	}
	if !lineCanStart {
		line.WriteString(eventLogLineSeparator)
	}
	encoder := json.NewEncoder(&line)
	// Keep "<", ">" and "&" as written, so the log reads like the text the agent saw.
	encoder.SetEscapeHTML(false)
	// Encode writes compact JSON followed by one "\n".
	var eventLine any = event
	if event.Seq > 0 {
		eventLine = numberedEventLine{Event: event, ElapsedMS: event.ElapsedMS}
	}
	if err := encoder.Encode(eventLine); err != nil {
		return err
	}
	return repository.fileStore.AppendFile(eventLogFileName, line.Bytes())
}

// ListEvents reads the whole log and decodes it line by line. One line that is not an event is an error.
func (repository *eventRepository) ListEvents() ([]types.Event, error) {
	lines, err := repository.readLines()
	if err != nil {
		return nil, err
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

// ListReadableEvents reads the whole log like ListEvents, leaves out every line that is not an event and counts them.
func (repository *eventRepository) ListReadableEvents() ([]types.Event, int, error) {
	lines, err := repository.readLines()
	if err != nil {
		return nil, 0, err
	}
	events := []types.Event{}
	skippedLines := 0
	for lineIndex, line := range lines {
		event, err := decodeEventLine(lineIndex+1, line)
		if err != nil {
			skippedLines++ // half a line of a process that was stopped
			continue
		}
		events = append(events, event)
	}
	return events, skippedLines, nil
}

// readLines returns the lines of the log, or none when there is no log yet.
func (repository *eventRepository) readLines() ([]string, error) {
	fileContent, err := repository.fileStore.ReadFile(eventLogFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(fileContent), eventLogLineSeparator)
	// The piece after the final "\n" is empty and is not a line.
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, nil
}

// FindLastSequence returns the highest seq of the log. The last line has it, because seq only rises.
func (repository *eventRepository) FindLastSequence() (int64, error) {
	lastLine, err := repository.fileStore.ReadLastLine(eventLogFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var lastEvent types.Event
	if err := json.Unmarshal(lastLine, &lastEvent); err == nil && lastEvent.Seq > 0 {
		return lastEvent.Seq, nil
	}

	// The last line has no number: an older Forge wrote it, or a process was stopped while it wrote it. So look through
	// the whole log once.
	events, _, err := repository.ListReadableEvents()
	if err != nil {
		return 0, err
	}
	highestSequence := int64(0)
	for _, event := range events {
		highestSequence = max(highestSequence, event.Seq)
	}
	return highestSequence, nil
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
	if !eventadapters.IsKnownEventSchemaVersion(event.SchemaVersion) {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(lineNumber, "schema_version must be 1 or 2", nil)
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
