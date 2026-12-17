package sharedrepositories_test

import (
	"errors"
	"strings"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/storage"
)

// Event lines as old and new Forge versions write them. Version 2 adds seq, phase and elapsed_ms.
const (
	versionOneEventLine = `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{"text":"old"},"schema_version":1}`
	versionTwoEventLine = `{"at":"2026-11-28T09:00:01Z","run_id":"run-2","type":"assistant_text","data":{"text":"new"},"schema_version":2,"seq":7,"phase":"research","elapsed_ms":1500}`
)

// T1: a file of version 1 lines still loads, and every old field is there.
func TestEventRepositoryLoadsAVersionOneFileWithAllOldFields(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(eventLogTestPath, []byte(versionOneEventLine+"\n"+versionOneEventLine+"\n")); err != nil {
		t.Fatalf("could not write the log: %v", err)
	}
	repository := sharedrepositories.NewEventRepository(fileStore)

	listedEvents, err := repository.ListEvents()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(listedEvents) != 2 {
		t.Fatalf("expected 2 events, got %d", len(listedEvents))
	}
	firstEvent := listedEvents[0]
	if firstEvent.RunID != "run-1" || firstEvent.Type != "assistant_text" || string(firstEvent.Data) != `{"text":"old"}` || firstEvent.SchemaVersion != 1 {
		t.Errorf("expected every old field to load, got %+v", firstEvent)
	}
}

// T1: one file may hold version 1 lines (an old Forge) followed by version 2 lines (the new one).
func TestEventRepositoryLoadsAFileThatMixesVersionOneAndTwo(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	fileContent := versionOneEventLine + "\n" + versionTwoEventLine + "\n" + versionOneEventLine + "\n"
	if err := fileStore.WriteFile(eventLogTestPath, []byte(fileContent)); err != nil {
		t.Fatalf("could not write the log: %v", err)
	}
	repository := sharedrepositories.NewEventRepository(fileStore)

	listedEvents, err := repository.ListEvents()

	if err != nil {
		t.Fatalf("expected a mixed file to load, got %v", err)
	}
	if len(listedEvents) != 3 || listedEvents[0].SchemaVersion != 1 || listedEvents[1].SchemaVersion != 2 || listedEvents[2].SchemaVersion != 1 {
		t.Errorf("expected versions 1, 2, 1 in file order, got %+v", listedEvents)
	}
}

// T1: a version this Forge does not know is still refused, with the line number, also after a good line.
func TestEventRepositoryStillRefusesVersionThree(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	versionThreeLine := strings.Replace(versionTwoEventLine, `"schema_version":2`, `"schema_version":3`, 1)
	if err := fileStore.WriteFile(eventLogTestPath, []byte(versionTwoEventLine+"\n"+versionThreeLine+"\n")); err != nil {
		t.Fatalf("could not write the log: %v", err)
	}
	repository := sharedrepositories.NewEventRepository(fileStore)

	_, err := repository.ListEvents()

	var corruptError *sharederrors.ErrEventLogCorrupt
	if !errors.As(err, &corruptError) || corruptError.LineNumber != 2 {
		t.Errorf("expected ErrEventLogCorrupt on line 2, got %v", err)
	}
}
