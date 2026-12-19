package shared_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/scriptedadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// eventLogPath is where the event log lives inside the forge folder (06-contracts.md §2).
const eventLogPath = "events.jsonl"

// testRunID is the run id of the §4.7 examples.
const testRunID = "run-20261128T090000-a1b2c3"

// maxEventDataTestBytes is the R17 cap (Q02).
const maxEventDataTestBytes = 65536

// costTolerance absorbs float rounding such as 0.45 - 0.30 = 0.15000000000000002.
const costTolerance = 1e-9

// eventLogAppendFailingFileStore is a memory store whose AppendFile always fails.
type eventLogAppendFailingFileStore struct{ *storage.MemoryFileStore }

func (eventLogAppendFailingFileStore) AppendFile(string, []byte) error { return testutil.ErrDiskFull }

// eventLogWriteFailingFileStore is a memory store whose WriteFile always fails (session records use WriteFile).
type eventLogWriteFailingFileStore struct{ *storage.MemoryFileStore }

func (eventLogWriteFailingFileStore) WriteFile(string, []byte) error { return testutil.ErrDiskFull }

// eventLogReadFailingFileStore is a memory store whose ReadFile always fails.
type eventLogReadFailingFileStore struct{ *storage.MemoryFileStore }

func (eventLogReadFailingFileStore) ReadFile(string) ([]byte, error) {
	return nil, testutil.ErrDiskFull
}

// newTestEventLogService builds the real service on any FileStore with the fixed clock.
func newTestEventLogService(fileStore types.FileStore, buildCostRecorder types.BuildCostRecorder, redactor types.EventRedactor) types.EventLogService {
	eventRepository := sharedrepositories.NewEventRepository(fileStore)
	sessionRepository := sharedrepositories.NewSessionRepository(fileStore)
	return shared.NewEventLogService(eventRepository, sessionRepository, buildCostRecorder, redactor, sharedrepositories.NewEventTextRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
}

// readEventLogLines returns every stored event line without its newline, in seq order.
func readEventLogLines(t *testing.T, fileStore types.FileStore) []string {
	t.Helper()
	lines := []string{}
	readOne := func(fileName string) {
		storedData, err := fileStore.ReadFile(fileName)
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err != nil {
			t.Fatalf("could not read %s: %v", fileName, err)
		}
		if !strings.HasSuffix(string(storedData), "\n") {
			t.Fatalf("expected %s to end with a newline, got %q", fileName, storedData)
		}
		parts := strings.Split(string(storedData), "\n")
		lines = append(lines, parts[:len(parts)-1]...)
	}
	legacyLines := []string{}
	storedData, readErr := fileStore.ReadFile(eventLogPath)
	if readErr == nil {
		parts := strings.Split(string(storedData), "\n")
		legacyLines = append(legacyLines, parts[:len(parts)-1]...)
	}
	runIDs, err := sharedrepositories.ListRunIDs(fileStore)
	if err != nil {
		t.Fatalf("could not list runs: %v", err)
	}
	for index := len(runIDs) - 1; index >= 0; index-- {
		readOne("runs/" + runIDs[index] + "/events.jsonl")
	}
	sort.SliceStable(lines, func(first int, second int) bool {
		var firstEvent, secondEvent types.Event
		_ = json.Unmarshal([]byte(lines[first]), &firstEvent)
		_ = json.Unmarshal([]byte(lines[second]), &secondEvent)
		if firstEvent.Seq == secondEvent.Seq {
			return firstEvent.At.Before(secondEvent.At)
		}
		return firstEvent.Seq < secondEvent.Seq
	})
	return append(legacyLines, lines...)
}

// decodeEventLine decodes one stored line.
func decodeEventLine(t *testing.T, line string) types.Event {
	t.Helper()
	var storedEvent types.Event
	if err := json.Unmarshal([]byte(line), &storedEvent); err != nil {
		t.Fatalf("could not decode the line %s: %v", line, err)
	}
	return storedEvent
}

// decodeDataObject decodes event data into a generic map, so key order does not matter.
func decodeDataObject(t *testing.T, data []byte) map[string]any {
	t.Helper()
	decoded := map[string]any{}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("could not decode data %s: %v", data, err)
	}
	return decoded
}

// assistantTextEvent builds an assistant_text event with raw data.
func assistantTextEvent(data string) types.Event {
	return types.Event{RunID: testRunID, Type: eventadapters.EventTypeAssistantText, Data: json.RawMessage(data)}
}

// legalRunFinishedData is the run_finished payload of the §4.7 example.
func legalRunFinishedData() types.RunFinishedData {
	return types.RunFinishedData{
		ProfileName: "researcher",
		SessionID:   "sess-legal-1",
		StopReason:  coreadapters.StopReasonCompleted,
		NumTurns:    3,
		Usage:       types.Usage{Model: "claude-opus-5-5", InputTokens: 1200, OutputTokens: 300, CostUSD: 0.0315},
	}
}

// runFinishedEvent encodes a run_finished payload into an event.
func runFinishedEvent(t *testing.T, data types.RunFinishedData) types.Event {
	t.Helper()
	encodedData, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("could not encode the payload: %v", err)
	}
	return types.Event{RunID: testRunID, Type: eventadapters.EventTypeRunFinished, Data: encodedData}
}

// assertInvalidEventField checks the error is ErrInvalidEvent naming the field, exit 1.
func assertInvalidEventField(t *testing.T, err error, expectedField string) {
	t.Helper()
	var invalidEventError *sharederrors.ErrInvalidEvent
	if !errors.As(err, &invalidEventError) {
		t.Fatalf("expected ErrInvalidEvent, got %v", err)
	}
	if invalidEventError.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidEventError.Field)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// assertNothingWritten checks there is no event line and no session file.
func assertNothingWritten(t *testing.T, fileStore *storage.MemoryFileStore) {
	t.Helper()
	if exists, _ := fileStore.FileExists(eventLogPath); exists {
		t.Error("expected no events.jsonl")
	}
	sessionFiles, err := fileStore.ListFiles("sessions")
	if err != nil {
		t.Fatalf("could not list sessions: %v", err)
	}
	if len(sessionFiles) != 0 {
		t.Errorf("expected no session files, got %v", sessionFiles)
	}
	rootFiles, err := fileStore.ListFiles("")
	if err != nil {
		t.Fatalf("could not list the forge folder: %v", err)
	}
	if len(rootFiles) != 0 {
		t.Errorf("expected no files at all, got %v", rootFiles)
	}
}

// costsAreClose compares two lists of costs with a small tolerance.
func costsAreClose(actualCosts []float64, expectedCosts []float64) bool {
	if len(actualCosts) != len(expectedCosts) {
		return false
	}
	for index := range actualCosts {
		if math.Abs(actualCosts[index]-expectedCosts[index]) > costTolerance {
			return false
		}
	}
	return true
}

// T01 (R26, Q07, edge case E73): every core error reports its exit code, error code and message; wrapping ones unwrap.
func TestCoreErrorsReportTheirExitAndErrorCodes(t *testing.T) {
	diskFullError := errors.New("disk full")
	corruptLineError := sharederrors.NewErrEventLogCorrupt("events.jsonl", 4, "line is blank", nil)
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		wrappedCause      error
	}{
		{name: "script invalid", err: sharederrors.NewErrCoreScriptInvalid("testdata/x.json", "core entry 1: profile is required"),
			expectedExitCode: 2, expectedErrorCode: "core_script_invalid", expectedMessage: "core script testdata/x.json is invalid: core entry 1: profile is required"},
		{name: "scripted call unmatched", err: sharederrors.NewErrScriptedCallUnmatched("testdata/x.json", "core", "builder", "Build node fetch_leads…"),
			expectedExitCode: 9, expectedErrorCode: "scripted_call_unmatched",
			expectedMessage: `scripted core has no entry for profile "builder" and prompt "Build node fetch_leads…" (script testdata/x.json)`},
		{name: "core upstream", err: sharederrors.NewErrCoreUpstream("upstream overloaded"),
			expectedExitCode: 9, expectedErrorCode: "core_upstream_error", expectedMessage: "the agent core failed: upstream overloaded"},
		{name: "invalid event", err: sharederrors.NewErrInvalidEvent("type", `"chat" is not a known event type`),
			expectedExitCode: 1, expectedErrorCode: "invalid_event", expectedMessage: `invalid event: type "chat" is not a known event type`},
		{name: "event log corrupt", err: corruptLineError,
			expectedExitCode: 1, expectedErrorCode: "event_log_corrupt", expectedMessage: "line 4 of the event log .forge/events.jsonl is corrupt: line is blank; nothing in the chat can repair the event log, but you may move that line out of the file into a note of your own, then ask Forge in the chat to continue"},
		{name: "event log corrupt keeps its cause", err: sharederrors.NewErrEventLogCorrupt("events.jsonl", 3, "not valid JSON", diskFullError),
			expectedExitCode: 1, expectedErrorCode: "event_log_corrupt", wrappedCause: diskFullError},
		{name: "saving event", err: sharederrors.NewErrSavingEvent(diskFullError),
			expectedExitCode: 1, expectedErrorCode: "event_save_failed", expectedMessage: "could not save the event: disk full", wrappedCause: diskFullError},
		{name: "loading events", err: sharederrors.NewErrLoadingEvents(corruptLineError),
			expectedExitCode: 1, expectedErrorCode: "event_load_failed", expectedMessage: "could not load events: line 4 of the event log .forge/events.jsonl is corrupt: line is blank; nothing in the chat can repair the event log, but you may move that line out of the file into a note of your own, then ask Forge in the chat to continue", wrappedCause: corruptLineError},
		{name: "session not found", err: sharederrors.NewErrSessionNotFound("sess-1"),
			expectedExitCode: 3, expectedErrorCode: "session_not_found", expectedMessage: `no session record for "sess-1"`},
		{name: "saving session", err: sharederrors.NewErrSavingSession("sess-1", diskFullError),
			expectedExitCode: 1, expectedErrorCode: "session_save_failed", expectedMessage: `could not save session "sess-1": disk full`, wrappedCause: diskFullError},
		{name: "loading session", err: sharederrors.NewErrLoadingSession("sess-1", diskFullError),
			expectedExitCode: 1, expectedErrorCode: "session_load_failed", expectedMessage: `could not load session "sess-1": disk full`, wrappedCause: diskFullError},
		{name: "recording build cost", err: sharederrors.NewErrRecordingBuildCost(diskFullError),
			expectedExitCode: 1, expectedErrorCode: "build_cost_record_failed", expectedMessage: "could not add the run cost to the build cost: disk full", wrappedCause: diskFullError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			wrappedByCaller := fmt.Errorf("running the phase: %w", testCase.err)

			actualExitCode := sharederrors.ExitCodeFor(wrappedByCaller)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			var errorCoder types.ErrorCoder
			if !errors.As(testCase.err, &errorCoder) {
				t.Fatalf("expected an ErrorCoder, got %T", testCase.err)
			}
			if errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %q", testCase.expectedErrorCode, errorCoder.ErrorCode())
			}
			if testCase.expectedMessage != "" && testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.wrappedCause != nil && !errors.Is(testCase.err, testCase.wrappedCause) {
				t.Errorf("expected the error to unwrap to %v", testCase.wrappedCause)
			}
		})
	}
}

// T55 (R26, edge case E72): a wrapping error built without a cause still prints a message and unwraps to nil.
func TestCoreWrappingErrorsWithoutACauseStillPrintAMessage(t *testing.T) {
	testCases := []struct {
		name string
		err  error
	}{
		{name: "event log corrupt", err: sharederrors.NewErrEventLogCorrupt("events.jsonl", 2, "line is blank", nil)},
		{name: "saving event", err: sharederrors.NewErrSavingEvent(nil)},
		{name: "loading events", err: sharederrors.NewErrLoadingEvents(nil)},
		{name: "saving session", err: sharederrors.NewErrSavingSession("sess-1", nil)},
		{name: "loading session", err: sharederrors.NewErrLoadingSession("sess-1", nil)},
		{name: "recording build cost", err: sharederrors.NewErrRecordingBuildCost(nil)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			message := testCase.err.Error()

			if message == "" {
				t.Error("expected a message")
			}
			if errors.Unwrap(testCase.err) != nil {
				t.Errorf("expected Unwrap to give nil, got %v", errors.Unwrap(testCase.err))
			}
		})
	}
}

// T21 (R15, D14, edge cases E18, E20): Emit stamps a zero At, keeps a given offset, sets version 1 and appends one line.
func TestEmitStampsTimeVersionAndAppendsOneLine(t *testing.T) {
	indiaTime := time.Date(2026, 11, 28, 14, 30, 0, 0, time.FixedZone("IST", 5*60*60+30*60))
	testCases := []struct {
		name         string
		event        types.Event
		expectedAt   time.Time
		expectedData string
	}{
		{name: "zero At is stamped with the clock (E18)", event: assistantTextEvent(`{"text":"hi"}`), expectedAt: testutil.FixedTime, expectedData: `{"text":"hi"}`},
		{name: "nil data is stored as an empty object (E20)", event: types.Event{RunID: testRunID, Type: eventadapters.EventTypeAssistantText}, expectedAt: testutil.FixedTime, expectedData: `{}`},
		{name: "empty data is stored as an empty object (E20)", event: assistantTextEvent(``), expectedAt: testutil.FixedTime, expectedData: `{}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

			err := service.Emit(testCase.event)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			storedLines := readEventLogLines(t, fileStore)
			if len(storedLines) != 1 {
				t.Fatalf("expected one line, got %d", len(storedLines))
			}
			storedEvent := decodeEventLine(t, storedLines[0])
			if !storedEvent.At.Equal(testCase.expectedAt) {
				t.Errorf("expected At %v, got %v", testCase.expectedAt, storedEvent.At)
			}
			if storedEvent.RunID != testRunID || storedEvent.Type != eventadapters.EventTypeAssistantText || storedEvent.SchemaVersion != eventadapters.CurrentEventSchemaVersion {
				t.Errorf("unexpected stored event: %+v", storedEvent)
			}
			if string(storedEvent.Data) != testCase.expectedData {
				t.Errorf("expected data %s, got %s", testCase.expectedData, storedEvent.Data)
			}
		})
	}

	t.Run("a given At keeps its +05:30 offset (E18)", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
		event := assistantTextEvent(`{"text":"hi"}`)
		event.At = indiaTime

		err := service.Emit(event)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		storedLines := readEventLogLines(t, fileStore)
		if len(storedLines) != 1 || !strings.Contains(storedLines[0], `"at":"2026-11-28T14:30:00+05:30"`) {
			t.Errorf("expected the offset kept in the line, got %v", storedLines)
		}
	})
}

// T48 (R15, edge case E37): a schema_version set by the caller is overwritten with the current one (2 since feature 012).
func TestEmitOverwritesACallerSchemaVersion(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
	event := assistantTextEvent(`{"text":"hi"}`)
	event.SchemaVersion = 7

	err := service.Emit(event)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	storedLines := readEventLogLines(t, fileStore)
	if len(storedLines) != 1 || decodeEventLine(t, storedLines[0]).SchemaVersion != 2 {
		t.Errorf("expected one line with schema_version 2, got %v", storedLines)
	}
}

// T22 (R16, edge case E19): a bad type, blank run id or non-object data is ErrInvalidEvent naming the field; nothing is written.
func TestEmitRejectsInvalidEvents(t *testing.T) {
	testCases := []struct {
		name          string
		event         types.Event
		expectedField string
	}{
		{name: "unknown type chat", event: types.Event{RunID: testRunID, Type: "chat", Data: json.RawMessage(`{}`)}, expectedField: "type"},
		{name: "blank run id", event: types.Event{RunID: "", Type: eventadapters.EventTypeAssistantText, Data: json.RawMessage(`{}`)}, expectedField: "run_id"},
		{name: "data is a string", event: assistantTextEvent(`"hello"`), expectedField: "data"},
		{name: "data is an array", event: assistantTextEvent(`[1]`), expectedField: "data"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

			err := service.Emit(testCase.event)

			assertInvalidEventField(t, err, testCase.expectedField)
			assertNothingWritten(t, fileStore)
		})
	}
}

// T47 (R16, edge cases E36, E39): spaces-only run id, null data and broken JSON are rejected before the redactor.
func TestEmitRejectsBlankRunIdsNullDataAndBrokenJSON(t *testing.T) {
	testCases := []struct {
		name          string
		event         types.Event
		expectedField string
	}{
		{name: "spaces-only run id", event: types.Event{RunID: "   ", Type: eventadapters.EventTypeAssistantText, Data: json.RawMessage(`{}`)}, expectedField: "run_id"},
		{name: "blank type", event: types.Event{RunID: testRunID, Type: "", Data: json.RawMessage(`{}`)}, expectedField: "type"},
		{name: "type in other letter case", event: types.Event{RunID: testRunID, Type: "Usage", Data: json.RawMessage(`{}`)}, expectedField: "type"},
		{name: "null data", event: assistantTextEvent(`null`), expectedField: "data"},
		{name: "truncated data", event: assistantTextEvent(`{"a":`), expectedField: "data"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, testutil.ReplacingEventRedactor{BreakJSON: true})

			err := service.Emit(testCase.event)

			assertInvalidEventField(t, err, testCase.expectedField)
			assertNothingWritten(t, fileStore)
		})
	}
}

// T23 (R17, D15, edge cases E21, E22, E23): data is redacted; broken redaction and oversized data store markers.
func TestEmitRedactsAndCapsEventData(t *testing.T) {
	seventyThousandBytes := `{"text":"` + strings.Repeat("a", 70000-11) + `"}`
	testCases := []struct {
		name         string
		redactor     types.EventRedactor
		data         string
		expectedData map[string]any
	}{
		{name: "redaction that breaks JSON stores a marker (E21)", redactor: testutil.ReplacingEventRedactor{Secret: "sk-test-123", BreakJSON: true},
			data: `{"text":"key sk-test-123"}`, expectedData: map[string]any{"redaction_failed": true}},
		{name: "data over the cap stores its size (E22)", redactor: shared.NewPassThroughEventRedactor(),
			data: seventyThousandBytes, expectedData: map[string]any{"truncated": true, "original_bytes": float64(70000)}},
		{name: "a secret is replaced (E23)", redactor: testutil.ReplacingEventRedactor{Secret: "sk-test-123"},
			data: `{"text":"key sk-test-123 here"}`, expectedData: map[string]any{"text": "key [REDACTED] here"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, testCase.redactor)

			err := service.Emit(assistantTextEvent(testCase.data))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			storedLines := readEventLogLines(t, fileStore)
			if len(storedLines) != 1 {
				t.Fatalf("expected one line, got %d", len(storedLines))
			}
			if strings.Contains(storedLines[0], "sk-test-123") {
				t.Error("expected the secret never to be stored")
			}
			storedData := decodeDataObject(t, decodeEventLine(t, storedLines[0]).Data)
			if fmt.Sprint(storedData) != fmt.Sprint(testCase.expectedData) {
				t.Errorf("expected data %v, got %v", testCase.expectedData, storedData)
			}
		})
	}
}

// eventDataOfSize builds a JSON object of exactly sizeInBytes bytes.
func eventDataOfSize(sizeInBytes int) string {
	return `{"text":"` + strings.Repeat("a", sizeInBytes-11) + `"}`
}

// T49 (R17, Q02, edge cases E40, E60): the cap is exact, measured after redaction, and capped-size lines read back.
func TestEmitCapsDataAtExactlyTheLimitAndReadsItBack(t *testing.T) {
	secretHeavyData := `{"text":"` + strings.Repeat("S", 100) + strings.Repeat("a", 65000-111) + `"}`
	testCases := []struct {
		name              string
		redactor          types.EventRedactor
		data              string
		expectedTruncated bool
		expectedBytes     int
	}{
		{name: "exactly 65 536 bytes is kept", redactor: shared.NewPassThroughEventRedactor(), data: eventDataOfSize(maxEventDataTestBytes), expectedBytes: maxEventDataTestBytes},
		{name: "65 537 bytes is truncated", redactor: shared.NewPassThroughEventRedactor(), data: eventDataOfSize(maxEventDataTestBytes + 1), expectedTruncated: true, expectedBytes: maxEventDataTestBytes + 1},
		{name: "the size is measured after redaction", redactor: testutil.ReplacingEventRedactor{Secret: "S"}, data: secretHeavyData, expectedTruncated: true, expectedBytes: 65900},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, testCase.redactor)

			emitError := service.Emit(assistantTextEvent(testCase.data))
			listedEvents, listError := service.ListEvents(testRunID)

			if emitError != nil || listError != nil {
				t.Fatalf("expected no errors, got %v and %v", emitError, listError)
			}
			if len(listedEvents) != 1 {
				t.Fatalf("expected one event back, got %d", len(listedEvents))
			}
			storedData := decodeDataObject(t, listedEvents[0].Data)
			if !testCase.expectedTruncated && len(listedEvents[0].Data) != testCase.expectedBytes {
				t.Errorf("expected %d bytes kept, got %d", testCase.expectedBytes, len(listedEvents[0].Data))
			}
			if testCase.expectedTruncated && (!isJSONTrue(storedData["truncated"]) || storedData["original_bytes"] != float64(testCase.expectedBytes)) {
				t.Errorf("expected a truncation marker with original_bytes %d, got %v", testCase.expectedBytes, storedData)
			}
		})
	}
}

// T50 (R15, D22, edge case E41): HTML characters and non-ASCII text are stored as written, not escaped.
func TestEmitKeepsHTMLCharactersAndUnicodeAsWritten(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

	err := service.Emit(assistantTextEvent(`{"text":"<b>Tom & Jerry</b> 日本"}`))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	storedLines := readEventLogLines(t, fileStore)
	if len(storedLines) != 1 || !strings.Contains(storedLines[0], `"data":{"text":"<b>Tom & Jerry</b> 日本"}`) {
		t.Errorf("expected the text unescaped in the line, got %v", storedLines)
	}
}

// T24 (R18, edge case E33): a failed append is ErrSavingEvent keeping the cause; no session is saved, no cost added.
func TestEmitReturnsSavingErrorWhenAppendFails(t *testing.T) {
	fileStore := eventLogAppendFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())

	err := service.Emit(runFinishedEvent(t, legalRunFinishedData()))

	var savingError *sharederrors.ErrSavingEvent
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingEvent, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Error("expected the storage error to be kept")
	}
	assertNothingWritten(t, fileStore.MemoryFileStore)
	if len(recorder.AddedCostsUSD) != 0 {
		t.Errorf("expected no cost added, got %v", recorder.AddedCostsUSD)
	}
}

// T25 (R19, D16, edge case E30): run_finished saves the session record of §4.7 and adds the run's cost.
func TestRunFinishedSavesTheSessionAndAddsTheCost(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())

	err := service.Emit(runFinishedEvent(t, legalRunFinishedData()))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(readEventLogLines(t, fileStore)) != 1 {
		t.Error("expected the run_finished line in the log")
	}
	storedData, err := fileStore.ReadFile("sessions/sess-legal-1.json")
	if err != nil {
		t.Fatalf("expected sessions/sess-legal-1.json, got %v", err)
	}
	var storedRecord types.SessionRecord
	if err := json.Unmarshal(storedData, &storedRecord); err != nil {
		t.Fatalf("could not decode the session record: %v", err)
	}
	expectedRecord := types.SessionRecord{
		SchemaVersion:       1,
		SessionID:           "sess-legal-1",
		RunID:               testRunID,
		ProfileName:         "researcher",
		StopReason:          coreadapters.StopReasonCompleted,
		RunCount:            1,
		LastReportedCostUSD: 0.0315,
		Usage:               types.Usage{Model: "claude-opus-5-5", InputTokens: 1200, OutputTokens: 300, CostUSD: 0.0315},
		CreatedAt:           testutil.FixedTime,
		UpdatedAt:           testutil.FixedTime,
	}
	if !reflect.DeepEqual(storedRecord, expectedRecord) {
		t.Errorf("expected record %+v, got %+v", expectedRecord, storedRecord)
	}
	if !costsAreClose(recorder.AddedCostsUSD, []float64{0.0315}) {
		t.Errorf("expected cost 0.0315 added once, got %v", recorder.AddedCostsUSD)
	}

	t.Run("a cost of 0 saves the session without calling the recorder (E30)", func(t *testing.T) {
		zeroCostStore := storage.NewMemoryFileStore()
		zeroCostRecorder := &testutil.RecordingBuildCostRecorder{}
		zeroCostService := newTestEventLogService(zeroCostStore, zeroCostRecorder, shared.NewPassThroughEventRedactor())
		zeroCostData := legalRunFinishedData()
		zeroCostData.Usage.CostUSD = 0

		err := zeroCostService.Emit(runFinishedEvent(t, zeroCostData))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if exists, _ := zeroCostStore.FileExists("sessions/sess-legal-1.json"); !exists {
			t.Error("expected the session to be saved")
		}
		if len(zeroCostRecorder.AddedCostsUSD) != 0 {
			t.Errorf("expected the recorder not to be called, got %v", zeroCostRecorder.AddedCostsUSD)
		}
	})
}

// T26 (R20, D17, edge cases E24, E25): unsafe session ids or a bad cost are rejected and nothing is written.
func TestRunFinishedWithUnsafeIdsOrCostIsRejected(t *testing.T) {
	testCases := []struct {
		name          string
		dataJSON      string
		expectedField string
	}{
		{name: "session id escapes sessions/ (E24)", dataJSON: `{"profile_name":"researcher","session_id":"../state","stop_reason":"completed","usage":{"cost_usd":0.01}}`, expectedField: "session_id"},
		{name: "session id with a slash (E24)", dataJSON: `{"profile_name":"researcher","session_id":"a/b","stop_reason":"completed","usage":{"cost_usd":0.01}}`, expectedField: "session_id"},
		{name: "negative cost (E25)", dataJSON: `{"profile_name":"researcher","session_id":"sess-1","stop_reason":"completed","usage":{"cost_usd":-1}}`, expectedField: "usage.cost_usd"},
		{name: "NaN cost cannot be JSON, so the data is rejected (E25)", dataJSON: `{"profile_name":"researcher","session_id":"sess-1","stop_reason":"completed","usage":{"cost_usd":NaN}}`, expectedField: "data"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			recorder := &testutil.RecordingBuildCostRecorder{}
			service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())
			event := types.Event{RunID: testRunID, Type: eventadapters.EventTypeRunFinished, Data: json.RawMessage(testCase.dataJSON)}

			err := service.Emit(event)

			assertInvalidEventField(t, err, testCase.expectedField)
			assertNothingWritten(t, fileStore)
			if len(recorder.AddedCostsUSD) != 0 {
				t.Errorf("expected no cost added, got %v", recorder.AddedCostsUSD)
			}
		})
	}
}

// T51 (R20, D17, edge cases E45, E48): the session id pattern's length and first-character limits, and the resumed id.
func TestRunFinishedChecksSessionIdLengthFirstCharacterAndResumedId(t *testing.T) {
	longestSafeID := "s" + strings.Repeat("a", 127)
	testCases := []struct {
		name                 string
		sessionID            string
		resumedFromSessionID string
		expectedField        string
	}{
		{name: "128 characters is allowed", sessionID: longestSafeID, expectedField: ""},
		{name: "dots, dashes and underscores after the first character are allowed", sessionID: "S1.a_b-c", expectedField: ""},
		{name: "129 characters is too long", sessionID: longestSafeID + "a", expectedField: "session_id"},
		{name: "blank", sessionID: "", expectedField: "session_id"},
		{name: "spaces only", sessionID: "   ", expectedField: "session_id"},
		{name: "starts with a dot", sessionID: ".hidden", expectedField: "session_id"},
		{name: "starts with a dash", sessionID: "-x", expectedField: "session_id"},
		{name: "unsafe resumed session id (E48)", sessionID: "sess-1", resumedFromSessionID: "../p", expectedField: "resumed_from_session_id"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
			data := legalRunFinishedData()
			data.SessionID = testCase.sessionID
			data.ResumedFromSessionID = testCase.resumedFromSessionID

			err := service.Emit(runFinishedEvent(t, data))

			if testCase.expectedField == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				if exists, _ := fileStore.FileExists("sessions/" + testCase.sessionID + ".json"); !exists {
					t.Error("expected the session to be saved")
				}
				return
			}
			assertInvalidEventField(t, err, testCase.expectedField)
			assertNothingWritten(t, fileStore)
		})
	}
}

// T52 (R16, R20, edge cases E46, E47): a run_finished payload that does not decode is rejected naming data.
func TestRunFinishedWithUndecodablePayloadIsRejected(t *testing.T) {
	testCases := []struct {
		name     string
		dataJSON string
	}{
		{name: "usage is a string", dataJSON: `{"session_id":"sess-1","usage":"lots"}`},
		{name: "num_turns is text", dataJSON: `{"session_id":"sess-1","num_turns":"three"}`},
		{name: "cost overflows to infinity", dataJSON: `{"session_id":"sess-1","usage":{"cost_usd":1e999}}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
			event := types.Event{RunID: testRunID, Type: eventadapters.EventTypeRunFinished, Data: json.RawMessage(testCase.dataJSON)}

			err := service.Emit(event)

			assertInvalidEventField(t, err, "data")
			assertNothingWritten(t, fileStore)
		})
	}
}

// seedSessionRecord saves a session record with a last reported cost, as an earlier run would have.
func seedSessionRecord(t *testing.T, fileStore types.FileStore, sessionID string, lastReportedCostUSD float64) {
	t.Helper()
	record := &types.SessionRecord{
		SchemaVersion: 1, SessionID: sessionID, RunID: "run-earlier", ProfileName: "researcher",
		StopReason: coreadapters.StopReasonCompleted, RunCount: 1, LastReportedCostUSD: lastReportedCostUSD,
		Usage:     types.Usage{CostUSD: lastReportedCostUSD},
		CreatedAt: testutil.FixedTime.Add(-time.Hour), UpdatedAt: testutil.FixedTime.Add(-time.Hour),
	}
	if err := sharedrepositories.NewSessionRepository(fileStore).SaveSession(record); err != nil {
		t.Fatalf("could not seed the session: %v", err)
	}
}

// noPreviousSession marks a test case without a seeded resumed session.
const noPreviousSession = -1.0

// T27 (R22, D05, edge cases E26–E29, E50, E52): a resumed session adds only its new cost.
func TestRunFinishedAddsOnlyTheNewCostOfAResumedSession(t *testing.T) {
	testCases := []struct {
		name                 string
		previousCostUSD      float64
		sessionID            string
		resumedFromSessionID string
		reportedCostUSD      float64
		expectedAddedCosts   []float64
	}{
		{name: "cumulative report subtracts the previous cost (E26)", previousCostUSD: 0.30, sessionID: "sess-q", resumedFromSessionID: "sess-p", reportedCostUSD: 0.45, expectedAddedCosts: []float64{0.15}},
		{name: "a report below the previous cost is taken as is (E27)", previousCostUSD: 0.30, sessionID: "sess-q", resumedFromSessionID: "sess-p", reportedCostUSD: 0.10, expectedAddedCosts: []float64{0.10}},
		{name: "an unknown resumed session adds the report (E28)", previousCostUSD: noPreviousSession, sessionID: "sess-q", resumedFromSessionID: "sess-p", reportedCostUSD: 0.45, expectedAddedCosts: []float64{0.45}},
		{name: "resume in place is one record (E29)", previousCostUSD: 0.30, sessionID: "sess-p", resumedFromSessionID: "sess-p", reportedCostUSD: 0.45, expectedAddedCosts: []float64{0.15}},
		{name: "an unchanged cost adds nothing (E52)", previousCostUSD: 0.30, sessionID: "sess-q", resumedFromSessionID: "sess-p", reportedCostUSD: 0.30, expectedAddedCosts: []float64{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if testCase.previousCostUSD != noPreviousSession {
				seedSessionRecord(t, fileStore, "sess-p", testCase.previousCostUSD)
			}
			recorder := &testutil.RecordingBuildCostRecorder{}
			service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())
			data := legalRunFinishedData()
			data.SessionID = testCase.sessionID
			data.ResumedFromSessionID = testCase.resumedFromSessionID
			data.Usage.CostUSD = testCase.reportedCostUSD

			err := service.Emit(runFinishedEvent(t, data))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if !costsAreClose(recorder.AddedCostsUSD, testCase.expectedAddedCosts) {
				t.Errorf("expected added costs %v, got %v", testCase.expectedAddedCosts, recorder.AddedCostsUSD)
			}
			savedRecord, err := service.FindSession(testCase.sessionID)
			if err != nil {
				t.Fatalf("expected the session record, got %v", err)
			}
			if math.Abs(savedRecord.LastReportedCostUSD-testCase.reportedCostUSD) > costTolerance {
				t.Errorf("expected last reported cost %v, got %v", testCase.reportedCostUSD, savedRecord.LastReportedCostUSD)
			}
			if savedRecord.ResumedFromSessionID != testCase.resumedFromSessionID {
				t.Errorf("expected resumed_from %q, got %q", testCase.resumedFromSessionID, savedRecord.ResumedFromSessionID)
			}
			if testCase.sessionID == testCase.resumedFromSessionID && savedRecord.RunCount != 2 {
				t.Errorf("expected run_count 2 for a resume in place, got %d", savedRecord.RunCount)
			}
		})
	}
}

// T28 (R21, D16, edge cases E31, E32): a failed session save adds no cost; a failed cost record keeps event and session.
func TestRunFinishedReportsSessionAndCostFailures(t *testing.T) {
	t.Run("session save fails (E31)", func(t *testing.T) {
		fileStore := eventLogWriteFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		recorder := &testutil.RecordingBuildCostRecorder{}
		service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())

		err := service.Emit(runFinishedEvent(t, legalRunFinishedData()))

		var savingSessionError *sharederrors.ErrSavingSession
		if !errors.As(err, &savingSessionError) {
			t.Fatalf("expected ErrSavingSession, got %v", err)
		}
		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Error("expected the storage error to be kept")
		}
		if len(readEventLogLines(t, fileStore)) != 1 {
			t.Error("expected the event line to stay in the log")
		}
		if len(recorder.AddedCostsUSD) != 0 {
			t.Errorf("expected no cost added, got %v", recorder.AddedCostsUSD)
		}
	})

	t.Run("recorder fails (E32)", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		ledgerError := errors.New("ledger locked")
		service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{Err: ledgerError}, shared.NewPassThroughEventRedactor())

		err := service.Emit(runFinishedEvent(t, legalRunFinishedData()))

		var recordingError *sharederrors.ErrRecordingBuildCost
		if !errors.As(err, &recordingError) {
			t.Fatalf("expected ErrRecordingBuildCost, got %v", err)
		}
		if !errors.Is(err, ledgerError) {
			t.Error("expected the recorder error to be kept")
		}
		if len(readEventLogLines(t, fileStore)) != 1 {
			t.Error("expected the event line to stay in the log")
		}
		if exists, _ := fileStore.FileExists("sessions/sess-legal-1.json"); !exists {
			t.Error("expected the session to stay saved")
		}
	})
}

// T53 (R21, R22, edge cases E53, E54): an unreadable session record is ErrLoadingSession; no cost is added.
func TestRunFinishedWithUnreadableSessionRecordReturnsLoadingError(t *testing.T) {
	testCases := []struct {
		name                 string
		corruptSessionID     string
		sessionID            string
		resumedFromSessionID string
	}{
		{name: "the resumed session record is corrupt (E53)", corruptSessionID: "sess-p", sessionID: "sess-q", resumedFromSessionID: "sess-p"},
		{name: "the run's own session record is corrupt (E54)", corruptSessionID: "sess-q", sessionID: "sess-q", resumedFromSessionID: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile("sessions/"+testCase.corruptSessionID+".json", []byte("not json")); err != nil {
				t.Fatalf("could not write the corrupt record: %v", err)
			}
			recorder := &testutil.RecordingBuildCostRecorder{}
			service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())
			data := legalRunFinishedData()
			data.SessionID = testCase.sessionID
			data.ResumedFromSessionID = testCase.resumedFromSessionID

			err := service.Emit(runFinishedEvent(t, data))

			var loadingSessionError *sharederrors.ErrLoadingSession
			if !errors.As(err, &loadingSessionError) {
				t.Fatalf("expected ErrLoadingSession, got %v", err)
			}
			if loadingSessionError.SessionID != testCase.corruptSessionID {
				t.Errorf("expected session %q named, got %q", testCase.corruptSessionID, loadingSessionError.SessionID)
			}
			if len(readEventLogLines(t, fileStore)) != 1 {
				t.Error("expected the event line to stay in the log")
			}
			if len(recorder.AddedCostsUSD) != 0 {
				t.Errorf("expected no cost added, got %v", recorder.AddedCostsUSD)
			}
		})
	}
}

// T29 (R23, edge case E62): ListEvents filters by run in file order; a blank id lists all; unknown or missing gives empty.
func TestListEventsFiltersByRunInFileOrder(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
	emittedEvents := []types.Event{
		{RunID: "run-a", Type: eventadapters.EventTypeRunStarted, Data: json.RawMessage(`{"profile_name":"researcher"}`)},
		{RunID: "run-b", Type: eventadapters.EventTypeRunStarted, Data: json.RawMessage(`{"profile_name":"builder"}`)},
		{RunID: "run-a", Type: eventadapters.EventTypeAssistantText, Data: json.RawMessage(`{"text":"a2"}`)},
	}
	for _, event := range emittedEvents {
		if err := service.Emit(event); err != nil {
			t.Fatalf("could not emit: %v", err)
		}
	}

	runAEvents, runAError := service.ListEvents("run-a")
	allEvents, allError := service.ListEvents("")
	spacesEvents, spacesError := service.ListEvents("   ")
	unknownEvents, unknownError := service.ListEvents("run-unknown")

	if runAError != nil || allError != nil || spacesError != nil || unknownError != nil {
		t.Fatalf("expected no errors, got %v %v %v %v", runAError, allError, spacesError, unknownError)
	}
	if len(runAEvents) != 2 || runAEvents[0].Type != eventadapters.EventTypeRunStarted || runAEvents[1].Type != eventadapters.EventTypeAssistantText {
		t.Errorf("expected run-a's two events in order, got %+v", runAEvents)
	}
	if len(allEvents) != 3 || allEvents[1].RunID != "run-b" {
		t.Errorf("expected all three events in file order, got %+v", allEvents)
	}
	if len(spacesEvents) != 3 {
		t.Errorf("expected a spaces-only run id to list all events, got %d", len(spacesEvents))
	}
	if unknownEvents == nil || len(unknownEvents) != 0 {
		t.Errorf("expected an empty, non-nil list for an unknown run, got %#v", unknownEvents)
	}

	t.Run("a missing log is an empty, non-nil list", func(t *testing.T) {
		emptyService := newTestEventLogService(storage.NewMemoryFileStore(), &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		listedEvents, err := emptyService.ListEvents("")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if listedEvents == nil || len(listedEvents) != 0 {
			t.Errorf("expected an empty, non-nil list, got %#v", listedEvents)
		}
	})
}

// T30 (R24, edge case E35): a corrupt or unreadable log is ErrLoadingEvents wrapping the cause.
func TestListEventsReturnsLoadingErrorForCorruptOrUnreadableLog(t *testing.T) {
	validLine := `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"usage","data":{},"schema_version":1}`

	t.Run("blank line 2 names the line", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile(eventLogPath, []byte(validLine+"\n\n"+validLine+"\n")); err != nil {
			t.Fatalf("could not write the log: %v", err)
		}
		service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		_, err := service.ListEvents("")

		var loadingError *sharederrors.ErrLoadingEvents
		if !errors.As(err, &loadingError) {
			t.Fatalf("expected ErrLoadingEvents, got %v", err)
		}
		var corruptError *sharederrors.ErrEventLogCorrupt
		if !errors.As(err, &corruptError) {
			t.Fatalf("expected ErrEventLogCorrupt inside, got %v", err)
		}
		if corruptError.LineNumber != 2 {
			t.Errorf("expected line 2, got %d", corruptError.LineNumber)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("a read failure keeps the cause", func(t *testing.T) {
		fileStore := eventLogReadFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		if err := fileStore.MemoryFileStore.WriteFile(eventLogPath, []byte(validLine+"\n")); err != nil {
			t.Fatalf("could not write the log: %v", err)
		}
		service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		_, err := service.ListEvents("")

		var loadingError *sharederrors.ErrLoadingEvents
		if !errors.As(err, &loadingError) {
			t.Fatalf("expected ErrLoadingEvents, got %v", err)
		}
		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Error("expected the storage error to be kept")
		}
	})
}

// M2: ListEvents of the invocation run folder is strict: a corrupt line is ErrLoadingEvents naming its line.
func TestListEventsOfInvocationRunFolderRejectsACorruptLineWithItsNumber(t *testing.T) {
	const invocationRunID = "run-20261128T090000-invoc"
	fileStore := storage.NewMemoryFileStore()
	service := shared.NewEventLogService(
		sharedrepositories.NewEventRepository(fileStore, invocationRunID),
		sharedrepositories.NewSessionRepository(fileStore),
		&testutil.RecordingBuildCostRecorder{},
		shared.NewPassThroughEventRedactor(),
		sharedrepositories.NewEventTextRepository(fileStore),
		testutil.DiscardLogger(), testutil.FixedClock(), invocationRunID)
	if err := service.Emit(types.Event{RunID: "run-child", Type: eventadapters.EventTypeQuestion, Data: json.RawMessage(`{"question_id":"q1","text":"q"}`)}); err != nil {
		t.Fatalf("Emit: %v", err)
	}
	if err := fileStore.AppendFile("runs/"+invocationRunID+"/events.jsonl", []byte("\n")); err != nil {
		t.Fatalf("AppendFile: %v", err)
	}

	_, err := service.ListEvents(invocationRunID)

	var loadingError *sharederrors.ErrLoadingEvents
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingEvents, got %v", err)
	}
	var corruptError *sharederrors.ErrEventLogCorrupt
	if !errors.As(err, &corruptError) || corruptError.LineNumber != 2 {
		t.Fatalf("expected ErrEventLogCorrupt naming line 2, got %v", err)
	}
}

// T31 (R25, edge cases E36, E64): FindSession returns the record, or the right error for unsafe, missing, unreadable or corrupt.
func TestFindSessionHandlesUnsafeMissingAndUnreadableIds(t *testing.T) {
	t.Run("a saved record is found", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		seedSessionRecord(t, fileStore, "sess-1", 0.2)
		service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		record, err := service.FindSession("sess-1")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if record.SessionID != "sess-1" || record.LastReportedCostUSD != 0.2 {
			t.Errorf("unexpected record: %+v", record)
		}
	})

	t.Run("an unsafe id is ErrInvalidInput, exit 2", func(t *testing.T) {
		service := newTestEventLogService(storage.NewMemoryFileStore(), &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		_, err := service.FindSession("../x")

		var invalidInputError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInputError) || invalidInputError.Field != "session_id" {
			t.Fatalf("expected ErrInvalidInput naming session_id, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("an unknown id is ErrSessionNotFound, exit 3", func(t *testing.T) {
		service := newTestEventLogService(storage.NewMemoryFileStore(), &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		_, err := service.FindSession("sess-unknown")

		var notFoundError *sharederrors.ErrSessionNotFound
		if !errors.As(err, &notFoundError) {
			t.Fatalf("expected ErrSessionNotFound, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
			t.Errorf("expected exit code 3, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("a read failure is ErrLoadingSession, exit 1", func(t *testing.T) {
		fileStore := eventLogReadFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		if err := fileStore.MemoryFileStore.WriteFile("sessions/sess-1.json", []byte(`{"schema_version":1}`)); err != nil {
			t.Fatalf("could not write the record: %v", err)
		}
		service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		_, err := service.FindSession("sess-1")

		var loadingError *sharederrors.ErrLoadingSession
		if !errors.As(err, &loadingError) {
			t.Fatalf("expected ErrLoadingSession, got %v", err)
		}
		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Error("expected the storage error to be kept")
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("a corrupt record is ErrLoadingSession (E64)", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile("sessions/sess-1.json", []byte("not json")); err != nil {
			t.Fatalf("could not write the record: %v", err)
		}
		service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())

		_, err := service.FindSession("sess-1")

		var loadingError *sharederrors.ErrLoadingSession
		if !errors.As(err, &loadingError) {
			t.Fatalf("expected ErrLoadingSession, got %v", err)
		}
	})
}

// T32 (R07, R19): a scripted run written through the real event log adds its cost to the build cost.
func TestScriptedRunThroughEventLogAddsBuildCost(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())
	core, err := scriptedadapters.NewScriptedCoreAdapter("../../../../internal/testutil/testdata/scripts/core_pipeline.json")
	if err != nil {
		t.Fatalf("could not load the script: %v", err)
	}
	request := types.AgentRunRequest{RunID: testRunID, ProfileName: "researcher", Prompt: "Research facet: legal", Model: "claude-opus-5-5"}

	_, runError := core.Run(context.Background(), request, service)

	if runError != nil {
		t.Fatalf("expected no error, got %v", runError)
	}
	if storedLines := readEventLogLines(t, fileStore); len(storedLines) != 6 {
		t.Errorf("expected 6 lines in events.jsonl, got %d", len(storedLines))
	}
	sessionFiles, err := fileStore.ListFiles("sessions")
	if err != nil {
		t.Fatalf("could not list sessions: %v", err)
	}
	if len(sessionFiles) != 1 || sessionFiles[0] != "sessions/sess-legal-1.json" {
		t.Errorf("expected one session file, got %v", sessionFiles)
	}
	if !costsAreClose(recorder.AddedCostsUSD, []float64{0.0315}) {
		t.Errorf("expected cost 0.0315 added once, got %v", recorder.AddedCostsUSD)
	}
}

// T34 (R16, R01, D23, edge case E39): an outcome_check event is accepted and decodes into OutcomeCheckPayload.
func TestEmitAcceptsAnOutcomeCheckEvent(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
	event := types.Event{
		RunID: "agent-eval-1", Type: eventadapters.EventTypeOutcomeCheck,
		Data: json.RawMessage(`{"assertion":"tracker has 3 rows","passed":true,"message":""}`),
	}

	err := service.Emit(event)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	storedLines := readEventLogLines(t, fileStore)
	if len(storedLines) != 1 {
		t.Fatalf("expected one line, got %d", len(storedLines))
	}
	storedEvent := decodeEventLine(t, storedLines[0])
	var payload types.OutcomeCheckPayload
	if err := json.Unmarshal(storedEvent.Data, &payload); err != nil {
		t.Fatalf("could not decode the payload: %v", err)
	}
	if storedEvent.Type != "outcome_check" || payload.Assertion != "tracker has 3 rows" || !payload.Passed || payload.Message != "" {
		t.Errorf("unexpected stored outcome check: %+v / %+v", storedEvent, payload)
	}
	encodedPayload, err := json.Marshal(types.OutcomeCheckPayload{Assertion: "a", Passed: false, Message: "m"})
	if err != nil {
		t.Fatalf("could not encode the payload: %v", err)
	}
	if string(encodedPayload) != `{"assertion":"a","passed":false,"message":"m"}` {
		t.Errorf("expected keys assertion, passed, message, got %s", encodedPayload)
	}
}
