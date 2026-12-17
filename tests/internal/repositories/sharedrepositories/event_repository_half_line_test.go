package sharedrepositories_test

import (
	"errors"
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
	// The strict reader still names the broken line.
	var corruptError *sharederrors.ErrEventLogCorrupt
	if _, err := repository.ListEvents(); !errors.As(err, &corruptError) || corruptError.LineNumber != 3 {
		t.Errorf("expected ErrEventLogCorrupt for line 3, got %v", err)
	}
}
