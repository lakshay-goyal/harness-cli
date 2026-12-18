package sharedrepositories_test

import (
	"bytes"
	"path"
	"strings"
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
)

// B6: in the new layout FindLastSequence uses runs/index.jsonl, reads no whole log and does not walk work files.
func TestFindLastSequenceInNewLayoutUsesIndexAndReadsOnlyLastLine(t *testing.T) {
	base := &newLayoutCountingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	store := base
	const runID = "run-20261128T090000-a1b2c3"
	if err := sharedrepositories.RegisterRunID(store, runID); err != nil {
		t.Fatal(err)
	}
	var bigLog bytes.Buffer
	singleLine := `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{"text":"` + strings.Repeat("x", 200) + `"},"schema_version":2,"seq":`
	for number := 1; bigLog.Len() < 6*1024*1024; number++ {
		bigLog.WriteString(singleLine)
		bigLog.WriteString("1}\n")
	}
	data := bigLog.Bytes()
	lastStart := bytes.LastIndexByte(data[:len(data)-1], '\n') + 1
	lastLine := strings.Replace(string(data[lastStart:]), `"seq":1`, `"seq":999999`, 1)
	if err := store.WriteFile("runs/"+runID+"/events.jsonl", append(append([]byte{}, data[:lastStart]...), []byte(lastLine)...)); err != nil {
		t.Fatal(err)
	}
	for number := 0; number < 200; number++ {
		if err := store.WriteFile(path.Join("runs", runID, "work", "variants", "a", "file-"+strings.Repeat("x", number)+".txt"), []byte("work")); err != nil {
			t.Fatal(err)
		}
	}

	sequence, err := sharedrepositories.NewEventRepository(store).FindLastSequence()
	if err != nil || sequence != 999999 {
		t.Fatalf("FindLastSequence = %d (%v), want 999999", sequence, err)
	}
	if base.wholeReads != 0 {
		t.Errorf("FindLastSequence read whole event log %d time(s)", base.wholeReads)
	}
	if base.recursiveWalks != 0 {
		t.Errorf("FindLastSequence walked runs/ recursively %d time(s)", base.recursiveWalks)
	}
}

type newLayoutCountingStore struct {
	*storage.MemoryFileStore
	wholeReads     int
	recursiveWalks int
}

func (store *newLayoutCountingStore) ReadFile(relativePath string) ([]byte, error) {
	if strings.HasSuffix(relativePath, "events.jsonl") {
		store.wholeReads++
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

func (store *newLayoutCountingStore) ListAllFiles(relativeDirectory string) ([]string, error) {
	store.recursiveWalks++
	return store.MemoryFileStore.ListAllFiles(relativeDirectory)
}

// A new invocation with its own storage run id still continues the sequence of earlier run logs.
func TestFindLastSequenceWithStorageRunIDReadsEveryRunLog(t *testing.T) {
	store := storage.NewMemoryFileStore()
	earlierRun := "run-20261128T090000-aaaaaa"
	currentRun := "run-20261128T090100-bbbbbb"
	for _, runID := range []string{earlierRun, currentRun} {
		if err := sharedrepositories.RegisterRunID(store, runID); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.WriteFile("runs/"+earlierRun+"/events.jsonl", []byte(`{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":7}`+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("runs/"+currentRun+"/events.jsonl", []byte(`{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":2}`+"\n")); err != nil {
		t.Fatal(err)
	}

	sequence, err := sharedrepositories.NewEventRepository(store, currentRun).FindLastSequence()
	if err != nil || sequence != 7 {
		t.Fatalf("FindLastSequence = %d (%v), want 7 from the earlier run log", sequence, err)
	}
}
