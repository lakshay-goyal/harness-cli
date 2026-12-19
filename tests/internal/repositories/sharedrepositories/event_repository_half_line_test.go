package sharedrepositories_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// halfWrittenLog is a log whose process was killed while it wrote the third event.
const halfWrittenLog = `{"at":"2026-12-17T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":6}
{"at":"2026-12-17T09:00:01Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":7}
{"at":"2026-12-17T09:00:02Z","run_id":"run-1","ty`

// D102 (m3): after a half-written last line the next event starts on its own line and the numbers go on from the last
// readable event. Only the half line is lost.
func TestEventRepositoryGoesOnAfterAHalfWrittenLine(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(eventLogTestPath, []byte(halfWrittenLog)); err != nil {
		t.Fatal(err)
	}
	repository := sharedrepositories.NewEventRepository(fileStore)

	lastSequence, err := repository.FindLastSequence()
	if err != nil || lastSequence != 7 {
		t.Errorf("expected the numbers to go on from 7, got %d (%v)", lastSequence, err)
	}
	nextEvent := types.Event{At: time.Date(2026, 12, 17, 9, 1, 0, 0, time.UTC), RunID: "run-2",
		Type: eventadapters.EventTypeAssistantText, Data: []byte(`{}`), SchemaVersion: 2, Seq: 8}
	if err := repository.AppendEvent(nextEvent); err != nil {
		t.Fatal(err)
	}

	readableEvents, skippedLines, err := repository.ListReadableEvents()
	if err != nil || len(readableEvents) != 3 || readableEvents[2].Seq != 8 || readableEvents[2].RunID != "run-2" {
		t.Errorf("expected the two old events and the new one, got %+v (%v)", readableEvents, err)
	}
	if skippedLines != 1 {
		t.Errorf("expected 1 skipped line, got %d", skippedLines)
	}
	// The half line is still the last line of the old log (the new event went to the run's own log), so it is an
	// append that never finished: the strict reader leaves it out too and reads the same three events.
	strictEvents, err := repository.ListEvents()
	if err != nil || len(strictEvents) != 3 || strictEvents[0].Seq != 6 || strictEvents[1].Seq != 7 || strictEvents[2].Seq != 8 {
		t.Errorf("expected the strict reader to leave out the unfinished half line, got %+v (%v)", strictEvents, err)
	}
}

// An unfinished last line (no line break after it) is an append that never finished: the strict reader leaves it out
// and the readable reader counts it as skipped. A bad line with a line break after it stays an error that names the
// log and the line, because it may be the event that fails a check.
func TestEventRepositoryLeavesOutOnlyAnUnfinishedLastLine(t *testing.T) {
	const runLogPath = "runs/run-1/events.jsonl"
	finishedLine := `{"at":"2026-12-17T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":6}`
	testCases := []struct {
		name                 string
		fileContent          string
		expectedStrictEvents int
		expectedSkipped      int
		expectedCorruptLine  int // 0 when the strict reader must not fail
	}{
		{name: "half line at the end is left out", fileContent: finishedLine + "\n" + `{"at":"2026-12-17T09:00:02Z","run_id":"run-1","ty`,
			expectedStrictEvents: 1, expectedSkipped: 1},
		{name: "an unfinished line that is not JSON is left out", fileContent: finishedLine + "\n" + `{`,
			expectedStrictEvents: 1, expectedSkipped: 1},
		{name: "half line with a line break after it is corrupt", fileContent: `{"at":"2026-12-17T09:00:02Z","run_id":"run-1","ty` + "\n" + finishedLine + "\n",
			expectedSkipped: 1, expectedCorruptLine: 1},
		{name: "half line followed by an unfinished line is corrupt", fileContent: finishedLine + "\n" + `{"at":` + "\n" + `{"at":`,
			expectedSkipped: 2, expectedCorruptLine: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(runLogPath, []byte(testCase.fileContent)); err != nil {
				t.Fatal(err)
			}
			if err := sharedrepositories.RegisterRunID(fileStore, "run-1"); err != nil {
				t.Fatal(err)
			}
			repository := sharedrepositories.NewEventRepository(fileStore)
			strictRunLister, isStrictRunLister := repository.(interface {
				ListEventsInRun(string) ([]types.Event, error)
			})
			if !isStrictRunLister {
				t.Fatal("event repository has no strict in-run reader")
			}

			strictEvents, strictError := repository.ListEvents()
			runEvents, runError := strictRunLister.ListEventsInRun("run-1")
			_, skippedLines, readableError := repository.ListReadableEvents()

			if readableError != nil || skippedLines != testCase.expectedSkipped {
				t.Errorf("readable reader: skipped %d (%v), want %d", skippedLines, readableError, testCase.expectedSkipped)
			}
			if testCase.expectedCorruptLine == 0 {
				if strictError != nil || len(strictEvents) != testCase.expectedStrictEvents || runError != nil || len(runEvents) != testCase.expectedStrictEvents {
					t.Errorf("strict reader: got %d events (%v) and %d in the run (%v), want %d", len(strictEvents), strictError,
						len(runEvents), runError, testCase.expectedStrictEvents)
				}
				return
			}
			for _, err := range []error{strictError, runError} {
				var corruptError *sharederrors.ErrEventLogCorrupt
				if !errors.As(err, &corruptError) || corruptError.LineNumber != testCase.expectedCorruptLine || corruptError.File != runLogPath {
					t.Fatalf("expected ErrEventLogCorrupt for %s line %d, got %v", runLogPath, testCase.expectedCorruptLine, err)
				}
				if !strings.Contains(err.Error(), ".forge/"+runLogPath) || !strings.Contains(err.Error(), "ask Forge in the chat to continue") {
					t.Errorf("expected the message to name the file and how to go on, got %q", err.Error())
				}
			}
		})
	}
}

// F05: ListEventLogs reports the unfinished last line of each log, with its number and the run it names, instead of
// hiding it; a log that ends cleanly reports none; any other bad line is still ErrEventLogCorrupt.
func TestListEventLogsReportsAnUnfinishedLastLine(t *testing.T) {
	finishedLine := `{"at":"2026-12-17T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":6}`
	testCases := []struct {
		name                    string
		fileContent             string
		expectedEvents          int
		expectedUnfinishedLine  int
		expectedUnfinishedRunID string
		expectedCorruptLine     int // 0 when the read must not fail
	}{
		{name: "clean log", fileContent: finishedLine + "\n", expectedEvents: 1},
		{name: "half line names its run", fileContent: finishedLine + "\n" + `{"at":"2026-12-17T09:00:02Z","run_id":"agent-eval-1","type":"outcome_ch`,
			expectedEvents: 1, expectedUnfinishedLine: 2, expectedUnfinishedRunID: "agent-eval-1"},
		{name: "half line cut inside its run id", fileContent: finishedLine + "\n" + `{"at":"2026-12-17T09:00:02Z","run_id":"agent-ev`,
			expectedEvents: 1, expectedUnfinishedLine: 2},
		{name: "half line with a line break after it", fileContent: `{"at":"2026` + "\n" + finishedLine + "\n", expectedCorruptLine: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile("runs/run-1/events.jsonl", []byte(testCase.fileContent)); err != nil {
				t.Fatal(err)
			}
			if err := sharedrepositories.RegisterRunID(fileStore, "run-1"); err != nil {
				t.Fatal(err)
			}

			eventLogs, err := sharedrepositories.NewEventRepository(fileStore).ListEventLogs()

			if testCase.expectedCorruptLine != 0 {
				var corruptError *sharederrors.ErrEventLogCorrupt
				if !errors.As(err, &corruptError) || corruptError.LineNumber != testCase.expectedCorruptLine {
					t.Fatalf("expected ErrEventLogCorrupt for line %d, got %v", testCase.expectedCorruptLine, err)
				}
				return
			}
			if err != nil || len(eventLogs) != 1 {
				t.Fatalf("expected one log, got %+v (%v)", eventLogs, err)
			}
			eventLog := eventLogs[0]
			if eventLog.File != "runs/run-1/events.jsonl" || len(eventLog.Events) != testCase.expectedEvents ||
				eventLog.UnfinishedLine != testCase.expectedUnfinishedLine || eventLog.UnfinishedRunID != testCase.expectedUnfinishedRunID {
				t.Errorf("got file %q, %d events, unfinished line %d of %q; want %d events, line %d of %q", eventLog.File,
					len(eventLog.Events), eventLog.UnfinishedLine, eventLog.UnfinishedRunID, testCase.expectedEvents,
					testCase.expectedUnfinishedLine, testCase.expectedUnfinishedRunID)
			}
		})
	}
}
