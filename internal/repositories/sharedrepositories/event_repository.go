package sharedrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"strings"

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

	// These caches let one process find the last number without opening every unchanged log for every event it
	// writes; a log whose size changed, or a new log in the run index, is read again. Event logs are append-only.
	// EventLogService.emitMutex already serializes every AppendEvent and FindLastSequence call on one repository.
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
		if _, _, readErr := repository.readLines(eventLogFileName); readErr != nil {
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

// ListEventLogs reads every log as strictly as ListEvents, one entry per file in the same order, and reports an
// unfinished last line instead of hiding it. Any other bad line is ErrEventLogCorrupt, as in ListEvents.
func (repository *eventRepository) ListEventLogs() ([]types.EventLog, error) {
	paths, err := repository.eventLogFiles()
	if err != nil {
		return nil, err
	}
	// Like listEvents: with no log found, read the old path once, so a store that cannot be read says so.
	if len(paths) == 0 {
		if _, _, readErr := repository.readLines(eventLogFileName); readErr != nil {
			return nil, readErr
		}
	}
	eventLogs := []types.EventLog{}
	for _, eventPath := range paths {
		eventLog, _, readErr := repository.decodeEventPath(eventPath, false)
		if readErr != nil {
			return nil, readErr
		}
		eventLogs = append(eventLogs, eventLog)
	}
	return eventLogs, nil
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
		eventLog, pathSkipped, readErr := repository.decodeEventPath(eventPath, readable)
		if readErr != nil {
			return nil, skippedLines, readErr
		}
		events = append(events, eventLog.Events...)
		skippedLines += pathSkipped
	}
	sortEventsByTime(events)
	return events, skippedLines, nil
}

// decodeEventPath decodes one log and says how many lines the readable reader left out. A last line without its line
// break that cannot be read is an append that never finished (a Forge was stopped while it wrote, or is writing it
// now): the strict reader does not fail on it, but reports it in the EventLog, so a reader that proves what a run did
// can tell that one of its events may be missing. The readable reader also counts it, so the services that log skipped
// lines tell about it. Any other bad line stays an error for the strict reader, because it may be the event that fails
// a check.
func (repository *eventRepository) decodeEventPath(eventPath string, readable bool) (types.EventLog, int, error) {
	lines, lastLineUnfinished, readErr := repository.readLines(eventPath)
	if readErr != nil {
		return types.EventLog{}, 0, readErr
	}
	eventLog := types.EventLog{File: eventPath, Events: []types.Event{}}
	skipped := 0
	for lineIndex, line := range lines {
		event, decodeErr := decodeEventLine(eventPath, lineIndex+1, line)
		if decodeErr == nil {
			eventLog.Events = append(eventLog.Events, event)
			continue
		}
		isUnfinishedAppend := lastLineUnfinished && lineIndex == len(lines)-1
		if !readable && !isUnfinishedAppend {
			return types.EventLog{}, skipped, decodeErr
		}
		if isUnfinishedAppend {
			eventLog.UnfinishedLine = lineIndex + 1
			eventLog.UnfinishedRunID = runIDOfUnfinishedLine(line)
		}
		skipped++
	}
	if !readable {
		return eventLog, 0, nil
	}
	return eventLog, skipped, nil
}

// unfinishedLineRunIDKey starts the run id of an event line; every event writes it right after "at".
const unfinishedLineRunIDKey = `"run_id":"`

// runIDOfUnfinishedLine returns the run id a half-written line names, or "" when the line was cut before its run id
// ended. The first run_id key is the event's own: the data, which could hold the same text, comes after it.
func runIDOfUnfinishedLine(line string) string {
	_, afterKey, hasKey := strings.Cut(line, unfinishedLineRunIDKey)
	if !hasKey {
		return ""
	}
	runID, _, isClosed := strings.Cut(afterKey, `"`)
	if !isClosed || !IsSafeRunID(runID) {
		return ""
	}
	return runID
}

func sortEventsByTime(events []types.Event) {
	if !allEventsNumbered(events) {
		return
	}
	sort.SliceStable(events, func(first int, second int) bool {
		if events[first].At.Equal(events[second].At) {
			return events[first].Seq < events[second].Seq
		}
		return events[first].At.Before(events[second].At)
	})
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

// readLines returns the lines of one file, or none when there is no file yet, and whether the last line has no line
// break after it (every finished append ends with one).
func (repository *eventRepository) readLines(fileName string) ([]string, bool, error) {
	fileContent, err := repository.baseFileStore.ReadFile(fileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	lines := strings.Split(string(fileContent), eventLogLineSeparator)
	// The piece after the final "\n" is empty and is not a line.
	if lines[len(lines)-1] == "" {
		return lines[:len(lines)-1], false, nil
	}
	return lines, true, nil
}

// registerRunID records the run id the first time this repository writes an event for it. The index holds every
// run once for the life of the process, so reading it again for every event is not needed.
func (repository *eventRepository) registerRunID(runID string) error {
	if repository.registeredRunIDs[runID] {
		return nil
	}
	if err := RegisterRunID(repository.baseFileStore, runID); err != nil {
		return err
	}
	if repository.registeredRunIDs == nil {
		repository.registeredRunIDs = map[string]bool{}
	}
	repository.registeredRunIDs[runID] = true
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
	entry, found := repository.sequenceByLog[eventPath]
	if !found || entry.size != size {
		return 0, false
	}
	return entry.seq, true
}

// rememberLastSequence keeps the last sequence of a log at the size it had before the last line was read.
func (repository *eventRepository) rememberLastSequence(eventPath string, size int64, sequence int64) {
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
		sequence, scan, sequenceErr := repository.lastSequenceInLog(eventPath, sizer, canSize)
		if sequenceErr != nil {
			return 0, sequenceErr
		}
		highestSequence = max(highestSequence, sequence)
		if scan {
			mustScan = true
		}
	}
	if !mustScan {
		return highestSequence, nil
	}
	// The last line has no number: an older Forge wrote it, or a process was stopped while it wrote it. So look through
	// the whole log once.
	return repository.highestReadableSequence(highestSequence)
}

// logSequenceLookup is the cached sequence state of one event log.
type logSequenceLookup struct {
	size           int64
	knownSize      bool
	cachedSequence int64
	cached         bool
	exists         bool
}

// lastSequenceInLog returns the last sequence of one log and whether the whole log must be scanned.
func (repository *eventRepository) lastSequenceInLog(eventPath string, sizer fileSizer, canSize bool) (int64, bool, error) {
	lookup, err := repository.cachedLogSequence(eventPath, sizer, canSize)
	if err != nil || !lookup.exists {
		return 0, false, err
	}
	if lookup.cached {
		return lookup.cachedSequence, false, nil
	}
	lastLine, readErr := repository.fileStore.ReadLastLine(eventPath)
	if errors.Is(readErr, fs.ErrNotExist) {
		return 0, false, nil
	}
	if readErr != nil {
		return 0, false, readErr
	}
	return repository.sequenceFromLastLine(eventPath, lookup.size, lookup.knownSize, lastLine)
}

func (repository *eventRepository) cachedLogSequence(eventPath string, sizer fileSizer, canSize bool) (logSequenceLookup, error) {
	if !canSize {
		return logSequenceLookup{exists: true}, nil
	}
	fileSize, sizeErr := sizer.FileSize(eventPath)
	if errors.Is(sizeErr, fs.ErrNotExist) {
		return logSequenceLookup{}, nil
	}
	if sizeErr != nil {
		return logSequenceLookup{}, sizeErr
	}
	cachedSequence, cached := repository.cachedLastSequence(eventPath, fileSize)
	return logSequenceLookup{size: fileSize, knownSize: true, cachedSequence: cachedSequence, cached: cached, exists: true}, nil
}

func (repository *eventRepository) sequenceFromLastLine(eventPath string, size int64, knownSize bool, lastLine []byte) (int64, bool, error) {
	var lastEvent types.Event
	if err := json.Unmarshal(lastLine, &lastEvent); err == nil && lastEvent.Seq > 0 {
		if knownSize {
			repository.rememberLastSequence(eventPath, size, lastEvent.Seq)
		}
		return lastEvent.Seq, false, nil
	}
	return 0, true, nil
}

func (repository *eventRepository) highestReadableSequence(highestSequence int64) (int64, error) {
	events, _, err := repository.ListReadableEvents()
	if err != nil {
		return 0, err
	}
	for _, event := range events {
		highestSequence = max(highestSequence, event.Seq)
	}
	return highestSequence, nil
}

// decodeEventLine turns one line into an event, or ErrEventLogCorrupt naming the log and the 1-based line number.
func decodeEventLine(eventPath string, lineNumber int, line string) (types.Event, error) {
	if strings.TrimSpace(line) == "" {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(eventPath, lineNumber, "line is blank", nil)
	}
	if !json.Valid([]byte(line)) {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(eventPath, lineNumber, "not valid JSON", nil)
	}
	if !eventadapters.IsJSONObject([]byte(line)) {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(eventPath, lineNumber, "not a JSON object", nil)
	}

	var event types.Event
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(eventPath, lineNumber, "not a valid event", err)
	}
	if !eventadapters.IsKnownEventSchemaVersion(event.SchemaVersion) {
		return types.Event{}, sharederrors.NewErrEventLogCorrupt(eventPath, lineNumber, "schema_version must be 1 or 2", nil)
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
