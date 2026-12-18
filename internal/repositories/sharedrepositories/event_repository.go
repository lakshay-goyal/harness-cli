package sharedrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// eventLogFileName is the old top-level event log path, still read for two releases.
const eventLogFileName = "events.jsonl"

// runEventLogFile returns runs/<run-id>/events.jsonl, the new event log path of one run.
func runEventLogFile(runID string) string {
	return RunFilePath(runID, RunEventsFileName)
}

// eventLogLineSeparator ends every line of events.jsonl.
const eventLogLineSeparator = "\n"

// numberedEventLine is the line of an event that has a number. Its own ElapsedMS takes the place of the event's, so the
// first event of a run says "elapsed_ms":0 instead of leaving the field out.
type numberedEventLine struct {
	types.Event
	ElapsedMS int64 `json:"elapsed_ms"`
}

type eventRepository struct {
	fileStore     types.LastLineFileStore
	baseFileStore types.FileStore
	storageRunID  string

	// cacheMutex guards the two caches below. They let one process find the last number without opening every
	// unchanged log for every event it writes; a log whose size changed, or a new log in the run index, is read again.
	cacheMutex       sync.Mutex
	sequenceByLog    map[string]lastSequenceAtSize
	registeredRunIDs map[string]bool
}

// lastSequenceAtSize is the last sequence read from one event log of a store that can tell a file's size.
type lastSequenceAtSize struct {
	size int64
	seq  int64
}

// fileSizer is implemented by LocalFileStore. A store without it reads every log's last line, as before.
type fileSizer interface {
	FileSize(relativePath string) (int64, error)
}

// NewEventRepository creates an EventRepository on top of any FileStore. The optional run id is the invocation
// folder every event of this process is stored in; without one the folder is the event's own run id.
func NewEventRepository(fileStore types.FileStore, storageRunID ...string) types.EventRepository {
	configuredRunID := ""
	if len(storageRunID) > 0 {
		configuredRunID = strings.TrimSpace(storageRunID[0])
	}
	return &eventRepository{fileStore: storage.AsLastLineFileStore(fileStore), baseFileStore: fileStore, storageRunID: configuredRunID}
}

// AppendEvent writes the event as one line ending in "\n" in runs/<run-id>/events.jsonl. When the log ends
// with half a line, because a process was stopped while it wrote, the event starts on a new line. So only that
// half line is lost. An older top-level events.jsonl is read but never written again.
func (repository *eventRepository) AppendEvent(event types.Event) error {
	if !IsSafeRunID(event.RunID) {
		return &fs.PathError{Op: "append event", Path: event.RunID, Err: fs.ErrInvalid}
	}
	storageRunID := event.RunID
	if repository.storageRunID != "" {
		storageRunID = repository.storageRunID
	}
	if !IsSafeRunID(storageRunID) {
		return &fs.PathError{Op: "append event", Path: storageRunID, Err: fs.ErrInvalid}
	}
	// The index lets readers see this run in recorded order; ListRunIDs merges it with the folders under runs/.
	if err := repository.registerRunID(storageRunID); err != nil {
		return sharederrors.NewErrSavingEvent(err)
	}
	eventPath := runEventLogFile(storageRunID)
	var line bytes.Buffer
	lineCanStart, err := repository.fileStore.EndsWithLineBreak(eventPath)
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
	return repository.fileStore.AppendFile(eventPath, line.Bytes())
}

// eventLogFiles returns the old top-level log first (when it exists) and then every runs/<id>/events.jsonl,
// sorted by run id. Each pair is the path and its lines.
func (repository *eventRepository) eventLogFiles() ([]string, error) {
	paths := []string{}
	exists, err := repository.baseFileStore.FileExists(eventLogFileName)
	if err != nil {
		return nil, err
	}
	if exists {
		paths = append(paths, eventLogFileName)
	}
	runIDs, err := ListRunIDs(repository.baseFileStore)
	if err != nil {
		return nil, err
	}
	for _, runID := range runIDs {
		runPath := runEventLogFile(runID)
		runExists, existsErr := repository.baseFileStore.FileExists(runPath)
		if existsErr != nil {
			return nil, existsErr
		}
		if runExists {
			paths = append(paths, runPath)
		}
	}
	return paths, nil
}

// ListEvents reads the old top-level log and every run's log and decodes every line. One line that is not
// an event is an error naming its 1-based line in its file.
func (repository *eventRepository) ListEvents() ([]types.Event, error) {
	events, _, err := repository.listEvents(false)
	return events, err
}

// ListReadableEvents reads the log like ListEvents, leaves out every line that is not an event and counts them.
func (repository *eventRepository) ListReadableEvents() ([]types.Event, int, error) {
	return repository.listEvents(true)
}

// listEvents reads every event file; readable drops bad lines and counts them, strict fails on the first.
func (repository *eventRepository) listEvents(readable bool) ([]types.Event, int, error) {
	paths, err := repository.eventLogFiles()
	if err != nil {
		return nil, 0, err
	}
	if len(paths) == 0 {
		if _, readErr := repository.readLines(eventLogFileName); readErr != nil {
			return nil, 0, readErr
		}
	}
	return repository.listEventsFromPaths(readable, paths)
}

// ListEventsInRun reads runs/<run-id>/events.jsonl only and fails on the first line that is not an event.
func (repository *eventRepository) ListEventsInRun(runID string) ([]types.Event, error) {
	events, _, err := repository.listEventsInRun(runID, false)
	return events, err
}

// ListReadableEventsInRun reads runs/<run-id>/events.jsonl only, leaves out bad lines and counts them.
func (repository *eventRepository) ListReadableEventsInRun(runID string) ([]types.Event, int, error) {
	return repository.listEventsInRun(runID, true)
}

// listEventsInRun reads one run's log; readable drops bad lines and counts them, strict fails on the first.
func (repository *eventRepository) listEventsInRun(runID string, readable bool) ([]types.Event, int, error) {
	if !IsSafeRunID(runID) {
		return nil, 0, &fs.PathError{Op: "list run events", Path: runID, Err: fs.ErrInvalid}
	}
	eventPath := runEventLogFile(runID)
	exists, err := repository.baseFileStore.FileExists(eventPath)
	if err != nil {
		return nil, 0, err
	}
	if !exists {
		return []types.Event{}, 0, nil
	}
	return repository.listEventsFromPaths(readable, []string{eventPath})
}

// listEventsFromPaths decodes the event files in order.
func (repository *eventRepository) listEventsFromPaths(readable bool, paths []string) ([]types.Event, int, error) {
	events := []types.Event{}
	skippedLines := 0
	for _, eventPath := range paths {
		lines, readErr := repository.readLines(eventPath)
		if readErr != nil {
			return nil, skippedLines, readErr
		}
		for lineIndex, line := range lines {
			event, decodeErr := decodeEventLine(lineIndex+1, line)
			if decodeErr != nil {
				if readable {
					skippedLines++
					continue
				}
				return nil, skippedLines, decodeErr
			}
			events = append(events, event)
		}
	}
	if allEventsNumbered(events) {
		sort.SliceStable(events, func(first int, second int) bool {
			if events[first].At.Equal(events[second].At) {
				return events[first].Seq < events[second].Seq
			}
			return events[first].At.Before(events[second].At)
		})
	}
	return events, skippedLines, nil
}

// allEventsNumbered reports whether every event has a seq, so the files can be merged by number.
func allEventsNumbered(events []types.Event) bool {
	for _, event := range events {
		if event.Seq <= 0 {
			return false
		}
	}
	return len(events) > 0
}

// readLines returns the lines of one file, or none when there is no file yet.
func (repository *eventRepository) readLines(fileName string) ([]string, error) {
	fileContent, err := repository.baseFileStore.ReadFile(fileName)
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

// registerRunID records the run id the first time this repository writes an event for it. The index holds every
// run once for the life of the process, so reading it again for every event is not needed.
func (repository *eventRepository) registerRunID(runID string) error {
	repository.cacheMutex.Lock()
	if repository.registeredRunIDs[runID] {
		repository.cacheMutex.Unlock()
		return nil
	}
	repository.cacheMutex.Unlock()
	if err := RegisterRunID(repository.baseFileStore, runID); err != nil {
		return err
	}
	repository.cacheMutex.Lock()
	if repository.registeredRunIDs == nil {
		repository.registeredRunIDs = map[string]bool{}
	}
	repository.registeredRunIDs[runID] = true
	repository.cacheMutex.Unlock()
	return nil
}

// sequenceLogFiles lists the logs whose last lines give the next sequence. Every invocation has its own run log,
// so the next event must follow the highest sequence of all indexed logs, not only the current invocation's log.
func (repository *eventRepository) sequenceLogFiles() ([]string, error) {
	paths := []string{}
	legacyExists, err := repository.baseFileStore.FileExists(eventLogFileName)
	if err != nil {
		return nil, err
	}
	if legacyExists {
		paths = append(paths, eventLogFileName)
	}
	runIDs, err := ListRunIDs(repository.baseFileStore)
	if err != nil {
		return nil, err
	}
	for _, runID := range runIDs {
		paths = append(paths, runEventLogFile(runID))
	}
	return paths, nil
}

// cachedLastSequence returns the sequence remembered for a log of this size.
func (repository *eventRepository) cachedLastSequence(eventPath string, size int64) (int64, bool) {
	repository.cacheMutex.Lock()
	defer repository.cacheMutex.Unlock()
	entry, found := repository.sequenceByLog[eventPath]
	if !found || entry.size != size {
		return 0, false
	}
	return entry.seq, true
}

// rememberLastSequence keeps the last sequence of a log at the size it had before the last line was read.
func (repository *eventRepository) rememberLastSequence(eventPath string, size int64, sequence int64) {
	repository.cacheMutex.Lock()
	defer repository.cacheMutex.Unlock()
	if repository.sequenceByLog == nil {
		repository.sequenceByLog = map[string]lastSequenceAtSize{}
	}
	repository.sequenceByLog[eventPath] = lastSequenceAtSize{size: size, seq: sequence}
}

// FindLastSequence returns the highest seq of all event logs. It reads only the last line of each log, unless a
// last line has no seq (an older Forge wrote it) or is only half there; then it looks through the log once.
// A store that reports file sizes skips reading a log whose size did not change since its last line was read.
func (repository *eventRepository) FindLastSequence() (int64, error) {
	paths, err := repository.sequenceLogFiles()
	if err != nil {
		return 0, err
	}
	sizer, canSize := repository.baseFileStore.(fileSizer)
	highestSequence := int64(0)
	mustScan := false
	for _, eventPath := range paths {
		var size int64
		knownSize := false
		if canSize {
			fileSize, sizeErr := sizer.FileSize(eventPath)
			if errors.Is(sizeErr, fs.ErrNotExist) {
				continue
			}
			if sizeErr != nil {
				return 0, sizeErr
			}
			size, knownSize = fileSize, true
			if cachedSequence, found := repository.cachedLastSequence(eventPath, size); found {
				highestSequence = max(highestSequence, cachedSequence)
				continue
			}
		}
		lastLine, readErr := repository.fileStore.ReadLastLine(eventPath)
		if errors.Is(readErr, fs.ErrNotExist) {
			continue
		}
		if readErr != nil {
			return 0, readErr
		}
		var lastEvent types.Event
		if err := json.Unmarshal(lastLine, &lastEvent); err == nil && lastEvent.Seq > 0 {
			highestSequence = max(highestSequence, lastEvent.Seq)
			if knownSize {
				repository.rememberLastSequence(eventPath, size, lastEvent.Seq)
			}
			continue
		}
		mustScan = true
	}
	if !mustScan {
		return highestSequence, nil
	}
	// The last line has no number: an older Forge wrote it, or a process was stopped while it wrote it. So look through
	// the whole log once.
	events, _, err := repository.ListReadableEvents()
	if err != nil {
		return 0, err
	}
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
