package sharedrepositories_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/storage"
)

// eventLogTestPath is where the event log lives inside the forge folder (06-contracts.md §2).
const eventLogTestPath = "events.jsonl"

// appendCountingFileStore is a memory store that counts AppendFile calls.
type appendCountingFileStore struct {
	*storage.MemoryFileStore
	appendCalls int
}

func (store *appendCountingFileStore) AppendFile(relativePath string, data []byte) error {
	store.appendCalls++
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// validEventLine is one well-formed events.jsonl line without its newline.
const validEventLine = `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{"text":"hi"},"schema_version":1}`

// T18 (R15, D22): each event is one compact line ending in \n, written with one AppendFile call, read back in file order.
func TestEventRepositoryAppendsAndListsLinesInOrder(t *testing.T) {
	fileStore := &appendCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	repository := sharedrepositories.NewEventRepository(fileStore)
	firstEvent := types.Event{
		At: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), RunID: "run-1", Type: eventadapters.EventTypeAssistantText,
		Data: []byte(`{"text":"<b>Tom & Jerry</b>"}`), SchemaVersion: 1,
	}
	secondEvent := types.Event{
		At: time.Date(2026, 11, 28, 9, 0, 1, 0, time.UTC), RunID: "run-1", Type: eventadapters.EventTypeUsage,
		Data: []byte(`{"usage":{"cost_usd":0.01}}`), SchemaVersion: 1,
	}

	firstError := repository.AppendEvent(firstEvent)
	secondError := repository.AppendEvent(secondEvent)
	listedEvents, listError := repository.ListEvents()

	if firstError != nil || secondError != nil || listError != nil {
		t.Fatalf("expected no errors, got %v, %v, %v", firstError, secondError, listError)
	}
	if fileStore.appendCalls != 2 {
		t.Errorf("expected one AppendFile call per event, got %d calls", fileStore.appendCalls)
	}
	storedData, err := fileStore.ReadFile("runs/run-1/events.jsonl")
	if err != nil {
		t.Fatalf("expected runs/run-1/events.jsonl, got %v", err)
	}
	if _, oldErr := fileStore.ReadFile(eventLogTestPath); oldErr == nil {
		t.Fatal("expected the old top-level events.jsonl not to be written")
	}
	expectedContent := `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{"text":"<b>Tom & Jerry</b>"},"schema_version":1}` + "\n" +
		`{"at":"2026-11-28T09:00:01Z","run_id":"run-1","type":"usage","data":{"usage":{"cost_usd":0.01}},"schema_version":1}` + "\n"
	if string(storedData) != expectedContent {
		t.Errorf("expected compact lines with HTML escaping off:\n%s\ngot:\n%s", expectedContent, storedData)
	}
	if len(listedEvents) != 2 || listedEvents[0].Type != eventadapters.EventTypeAssistantText || listedEvents[1].Type != eventadapters.EventTypeUsage {
		t.Fatalf("expected the two events in file order, got %+v", listedEvents)
	}
	if !listedEvents[0].At.Equal(firstEvent.At) || string(listedEvents[0].Data) != `{"text":"<b>Tom & Jerry</b>"}` {
		t.Errorf("expected the first event back unchanged, got %+v", listedEvents[0])
	}
}

// T19 (R24, D22, edge cases E34, E35, E59, E61): a bad line is ErrEventLogCorrupt with its 1-based number.
func TestEventRepositoryRejectsACorruptLineWithItsNumber(t *testing.T) {
	testCases := []struct {
		name               string
		fileContent        string
		expectedLineNumber int
	}{
		{name: "blank line 2", fileContent: validEventLine + "\n\n" + validEventLine + "\n", expectedLineNumber: 2},
		{name: "truncated line 3", fileContent: validEventLine + "\n" + validEventLine + "\n" + `{"at":"2026-11-28T09:00:00Z","run_` + "\n", expectedLineNumber: 3},
		{name: "schema_version 3 on line 1", fileContent: strings.Replace(validEventLine, `"schema_version":1`, `"schema_version":3`, 1) + "\n", expectedLineNumber: 1},
		{name: "line 1 is not an object", fileContent: `[1]` + "\n", expectedLineNumber: 1},
		{name: "line 1 has no schema_version (E61)", fileContent: `{"run_id":"run-1","type":"usage","data":{}}` + "\n", expectedLineNumber: 1},
		{name: "line 1 has a field of the wrong type (n2)", fileContent: `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"usage","data":{},"schema_version":1,"seq":"not-a-number"}` + "\n", expectedLineNumber: 1},
		{name: "a file of only a newline is a blank line 1 (E59)", fileContent: "\n", expectedLineNumber: 1},
		{name: "two newlines at the end are a blank line (E59)", fileContent: validEventLine + "\n\n", expectedLineNumber: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(eventLogTestPath, []byte(testCase.fileContent)); err != nil {
				t.Fatalf("could not write the log: %v", err)
			}
			repository := sharedrepositories.NewEventRepository(fileStore)

			_, err := repository.ListEvents()

			var corruptError *sharederrors.ErrEventLogCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrEventLogCorrupt, got %v", err)
			}
			if corruptError.LineNumber != testCase.expectedLineNumber {
				t.Errorf("expected line %d, got %d", testCase.expectedLineNumber, corruptError.LineNumber)
			}
		})
	}

	t.Run("a missing file is an empty, non-nil list (E34)", func(t *testing.T) {
		repository := sharedrepositories.NewEventRepository(storage.NewMemoryFileStore())

		listedEvents, err := repository.ListEvents()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if listedEvents == nil || len(listedEvents) != 0 {
			t.Errorf("expected an empty, non-nil list, got %#v", listedEvents)
		}
	})

	t.Run("a valid last line without a final newline loads (E59)", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile(eventLogTestPath, []byte(validEventLine+"\n"+validEventLine)); err != nil {
			t.Fatalf("could not write the log: %v", err)
		}
		repository := sharedrepositories.NewEventRepository(fileStore)

		listedEvents, err := repository.ListEvents()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(listedEvents) != 2 {
			t.Errorf("expected 2 events, got %d", len(listedEvents))
		}
	})
}

// longEventDataBytes is larger than bufio.Scanner's 64 KiB default token size.
const longEventDataBytes = 100000

// T54 (R23, edge case E60): a line longer than 64 KiB is read back whole.
func TestEventRepositoryReadsLinesLongerThanSixtyFourKilobytes(t *testing.T) {
	repository := sharedrepositories.NewEventRepository(storage.NewMemoryFileStore())
	longData := `{"text":"` + strings.Repeat("a", longEventDataBytes-11) + `"}`
	longEvent := types.Event{At: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), RunID: "run-1", Type: eventadapters.EventTypeAssistantText, Data: []byte(longData), SchemaVersion: 1}
	if err := repository.AppendEvent(longEvent); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	listedEvents, err := repository.ListEvents()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(listedEvents) != 1 || len(listedEvents[0].Data) != longEventDataBytes {
		t.Errorf("expected one event with %d bytes of data, got %d events", longEventDataBytes, len(listedEvents))
	}
}

// indexWriteFailingStore fails every write of runs/index.jsonl.
type indexWriteFailingStore struct {
	*storage.MemoryFileStore
	err error
}

func (store *indexWriteFailingStore) WriteFile(relativePath string, data []byte) error {
	if strings.HasSuffix(relativePath, "index.jsonl") {
		return store.err
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

func (store *indexWriteFailingStore) AppendFile(relativePath string, data []byte) error {
	if strings.HasSuffix(relativePath, "index.jsonl") {
		return store.err
	}
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// M2: the in-run readers read only runs/<run-id>/events.jsonl; strict fails on a corrupt line, readable counts it.
func TestEventRepositoryInRunReadersAreStrictAndReadable(t *testing.T) {
	store := storage.NewMemoryFileStore()
	const runID = "run-2"
	runEvent := `{"at":"2026-11-28T09:00:00Z","run_id":"run-2","type":"usage","data":{},"schema_version":1}` + "\n"
	if err := store.WriteFile("runs/"+runID+"/events.jsonl", []byte(runEvent+"\n"+runEvent)); err != nil {
		t.Fatal(err)
	}
	repository := sharedrepositories.NewEventRepository(store)
	strictLister, ok := repository.(interface {
		ListEventsInRun(string) ([]types.Event, error)
	})
	if !ok {
		t.Fatal("event repository has no strict in-run reader")
	}

	events, err := strictLister.ListEventsInRun(runID)
	var corruptError *sharederrors.ErrEventLogCorrupt
	if !errors.As(err, &corruptError) || corruptError.LineNumber != 2 || len(events) != 0 {
		t.Fatalf("ListEventsInRun = %+v (%v), want ErrEventLogCorrupt naming line 2", events, err)
	}
	readableLister, ok := repository.(interface {
		ListReadableEventsInRun(string) ([]types.Event, int, error)
	})
	if !ok {
		t.Fatal("event repository has no readable in-run reader")
	}
	readableEvents, skippedLines, err := readableLister.ListReadableEventsInRun(runID)
	if err != nil || len(readableEvents) != 2 || skippedLines != 1 {
		t.Fatalf("ListReadableEventsInRun = %d events, %d skipped (%v), want 2 and 1", len(readableEvents), skippedLines, err)
	}
}

// m5: a failed run index write is a typed save error, not ignored.
func TestEventRepositoryAppendReturnsSavingEventWhenIndexWriteFails(t *testing.T) {
	cause := errors.New("disk full")
	store := &indexWriteFailingStore{MemoryFileStore: storage.NewMemoryFileStore(), err: cause}
	repository := sharedrepositories.NewEventRepository(store)
	event := types.Event{At: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), RunID: "run-1", Type: eventadapters.EventTypeAssistantText, Data: []byte(`{"text":"hi"}`), SchemaVersion: 1}

	err := repository.AppendEvent(event)

	var savingError *sharederrors.ErrSavingEvent
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingEvent, got %v", err)
	}
	if !errors.Is(err, cause) {
		t.Errorf("expected the cause to be kept, got %v", err)
	}
}
