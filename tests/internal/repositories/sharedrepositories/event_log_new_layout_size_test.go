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

// A running process sees another process's new events: a log that grew is read again, and a new run log is taken in.
func TestFindLastSequenceReadsAChangedLogAndANewRunLogAgain(t *testing.T) {
	store := storage.NewLocalFileStore(t.TempDir())
	const firstRunID = "run-20261128T090000-aaaaaa"
	const secondRunID = "run-20261128T090000-bbbbbb"
	if err := sharedrepositories.RegisterRunID(store, firstRunID); err != nil {
		t.Fatal(err)
	}
	firstLogPath := "runs/" + firstRunID + "/events.jsonl"
	firstLine := `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":1}` + "\n"
	if err := store.WriteFile(firstLogPath, []byte(firstLine)); err != nil {
		t.Fatal(err)
	}
	repository := sharedrepositories.NewEventRepository(store, firstRunID)
	if sequence, err := repository.FindLastSequence(); err != nil || sequence != 1 {
		t.Fatalf("FindLastSequence = %d (%v), want 1", sequence, err)
	}

	secondLine := `{"at":"2026-11-28T09:00:01Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":5}` + "\n"
	if err := store.AppendFile(firstLogPath, []byte(secondLine)); err != nil {
		t.Fatal(err)
	}
	if sequence, err := repository.FindLastSequence(); err != nil || sequence != 5 {
		t.Fatalf("after growth FindLastSequence = %d (%v), want 5", sequence, err)
	}
	if err := sharedrepositories.RegisterRunID(store, secondRunID); err != nil {
		t.Fatal(err)
	}
	newLine := `{"at":"2026-11-28T09:00:02Z","run_id":"run-2","type":"assistant_text","data":{},"schema_version":2,"seq":9}` + "\n"
	if err := store.WriteFile("runs/"+secondRunID+"/events.jsonl", []byte(newLine)); err != nil {
		t.Fatal(err)
	}
	if sequence, err := repository.FindLastSequence(); err != nil || sequence != 9 {
		t.Fatalf("after a new run log FindLastSequence = %d (%v), want 9", sequence, err)
	}
}

// countingLastLineLocalStore counts every last-line read while keeping the local store's FileSize.
type countingLastLineLocalStore struct {
	*storage.LocalFileStore
	lastLineReads int
}

func (store *countingLastLineLocalStore) ReadLastLine(relativePath string) ([]byte, error) {
	store.lastLineReads++
	return store.LocalFileStore.ReadLastLine(relativePath)
}

// An unchanged log is not read again: only the log that grew is read, the other logs are answered from their size.
func TestFindLastSequenceSkipsUnchangedLogsAndReadsTheGrownOne(t *testing.T) {
	store := &countingLastLineLocalStore{LocalFileStore: storage.NewLocalFileStore(t.TempDir())}
	const firstRunID = "run-20261128T090000-aaaaaa"
	const secondRunID = "run-20261128T090000-bbbbbb"
	if err := sharedrepositories.RegisterRunID(store, firstRunID); err != nil {
		t.Fatal(err)
	}
	if err := sharedrepositories.RegisterRunID(store, secondRunID); err != nil {
		t.Fatal(err)
	}
	firstLine := `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":1}` + "\n"
	secondLine := `{"at":"2026-11-28T09:00:01Z","run_id":"run-2","type":"assistant_text","data":{},"schema_version":2,"seq":2}` + "\n"
	if err := store.WriteFile("runs/"+firstRunID+"/events.jsonl", []byte(firstLine)); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("runs/"+secondRunID+"/events.jsonl", []byte(secondLine)); err != nil {
		t.Fatal(err)
	}
	repository := sharedrepositories.NewEventRepository(store, firstRunID)
	if sequence, err := repository.FindLastSequence(); err != nil || sequence != 2 {
		t.Fatalf("FindLastSequence = %d (%v), want 2", sequence, err)
	}
	if store.lastLineReads != 2 {
		t.Fatalf("first FindLastSequence read %d logs, want 2", store.lastLineReads)
	}

	if sequence, err := repository.FindLastSequence(); err != nil || sequence != 2 {
		t.Fatalf("second FindLastSequence = %d (%v), want 2", sequence, err)
	}
	if store.lastLineReads != 2 {
		t.Fatalf("unchanged logs were read again: %d reads, want 2", store.lastLineReads)
	}

	thirdLine := `{"at":"2026-11-28T09:00:02Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":7}` + "\n"
	if err := store.AppendFile("runs/"+firstRunID+"/events.jsonl", []byte(thirdLine)); err != nil {
		t.Fatal(err)
	}
	if sequence, err := repository.FindLastSequence(); err != nil || sequence != 7 {
		t.Fatalf("third FindLastSequence = %d (%v), want 7", sequence, err)
	}
	if store.lastLineReads != 3 {
		t.Fatalf("after one log grew there were %d reads, want 3", store.lastLineReads)
	}
}

// wholeReadCountingLocalStore counts the whole reads of every event log while keeping the local store's FileSize.
type wholeReadCountingLocalStore struct {
	*storage.LocalFileStore
	wholeReads map[string]int
}

func (store *wholeReadCountingLocalStore) ReadFile(relativePath string) ([]byte, error) {
	if strings.HasSuffix(relativePath, "events.jsonl") {
		store.wholeReads[relativePath]++
	}
	return store.LocalFileStore.ReadFile(relativePath)
}

// GO-1 (feature 013): a log whose last line has no number is read whole once and remembered, and no other log is read
// whole. A log that grows is read again.
func TestFindLastSequenceReadsALogWithoutALastNumberWholeOnlyOnce(t *testing.T) {
	const numberedStart = `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":2,"seq":`
	const oldLine = `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"assistant_text","data":{},"schema_version":1}` + "\n"
	const oddRunID = "run-20261128T090000-aaaaaa"
	const goodRunID = "run-20261128T090000-bbbbbb"
	testCases := []struct {
		name         string
		oddLog       string
		wantSequence int64
	}{
		{name: "old log without numbers", oddLog: oldLine + oldLine, wantSequence: 3},
		{name: "half-written last line", oddLog: numberedStart + "8}\n" + numberedStart, wantSequence: 8},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := &wholeReadCountingLocalStore{LocalFileStore: storage.NewLocalFileStore(t.TempDir()), wholeReads: map[string]int{}}
			oddLogPath, goodLogPath := "runs/"+oddRunID+"/events.jsonl", "runs/"+goodRunID+"/events.jsonl"
			for logPath, content := range map[string]string{oddLogPath: testCase.oddLog, goodLogPath: numberedStart + "3}\n"} {
				if err := store.WriteFile(logPath, []byte(content)); err != nil {
					t.Fatal(err)
				}
			}
			repository := sharedrepositories.NewEventRepository(store, goodRunID)

			for call := 1; call <= 11; call++ {
				if sequence, err := repository.FindLastSequence(); err != nil || sequence != testCase.wantSequence {
					t.Fatalf("call %d: FindLastSequence = %d (%v), want %d", call, sequence, err, testCase.wantSequence)
				}
			}

			if store.wholeReads[oddLogPath] != 1 || store.wholeReads[goodLogPath] != 0 {
				t.Errorf("whole reads = %v, want one read of %s only", store.wholeReads, oddLogPath)
			}
			if err := store.AppendFile(oddLogPath, []byte("\n"+numberedStart+"12}\n")); err != nil {
				t.Fatal(err)
			}
			if sequence, err := repository.FindLastSequence(); err != nil || sequence != 12 {
				t.Errorf("after the log grew FindLastSequence = %d (%v), want 12", sequence, err)
			}
		})
	}
}
