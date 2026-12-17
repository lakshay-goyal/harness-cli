package sharedrepositories_test

import (
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/storage"
)

// Needs the new Event fields Seq, Phase and ElapsedMS, so it lives in its own file.

// T1: a version 2 line loads with seq, phase and elapsed time.
func TestEventRepositoryLoadsAVersionTwoLineWithItsNewFields(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(eventLogTestPath, []byte(versionTwoEventLine+"\n")); err != nil {
		t.Fatalf("could not write the log: %v", err)
	}
	repository := sharedrepositories.NewEventRepository(fileStore)

	listedEvents, err := repository.ListEvents()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(listedEvents) != 1 || listedEvents[0].SchemaVersion != 2 {
		t.Fatalf("expected one version 2 event, got %+v", listedEvents)
	}
	if listedEvents[0].Seq != 7 || listedEvents[0].Phase != "research" || listedEvents[0].ElapsedMS != 1500 {
		t.Errorf("expected seq 7, phase research and 1500 ms, got %+v", listedEvents[0])
	}
}
