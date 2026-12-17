package sharedrepositories_test

import (
	"bytes"
	"strings"
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
)

// eventLogSizeCountingStore counts whole-file reads of events.jsonl, to guard the last-line read path (D114).
type eventLogSizeCountingStore struct {
	*storage.MemoryFileStore
	wholeReads int
}

func (store *eventLogSizeCountingStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == "events.jsonl" {
		store.wholeReads++
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// T5 (D114): after growing the log to 6 MB, finding the next event number still reads only the last line.
func TestFindLastSequenceReadsOnlyTheLastLineOfABigLog(t *testing.T) {
	store := &eventLogSizeCountingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	var bigLog bytes.Buffer
	singleLine := `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{"text":"` + strings.Repeat("x", 200) + `"},"schema_version":2,"seq":`
	for number := 1; bigLog.Len() < 6*1024*1024; number++ {
		bigLog.WriteString(singleLine)
		bigLog.WriteString("1}\n")
	}
	if err := store.MemoryFileStore.WriteFile("events.jsonl", bigLog.Bytes()); err != nil {
		t.Fatal(err)
	}
	// Make the last line end with a real high sequence number.
	data := bigLog.Bytes()
	lastStart := bytes.LastIndexByte(data[:len(data)-1], '\n') + 1
	lastLine := strings.Replace(string(data[lastStart:]), `"seq":1`, `"seq":999999`, 1)
	if err := store.MemoryFileStore.WriteFile("events.jsonl", append(append([]byte{}, data[:lastStart]...), []byte(lastLine)...)); err != nil {
		t.Fatal(err)
	}

	sequence, err := sharedrepositories.NewEventRepository(store).FindLastSequence()

	if err != nil || sequence != 999999 {
		t.Fatalf("FindLastSequence = %d (%v), want 999999", sequence, err)
	}
	if store.wholeReads != 0 {
		t.Errorf("FindLastSequence read the whole %d-byte log %d time(s)", bigLog.Len(), store.wholeReads)
	}
}
