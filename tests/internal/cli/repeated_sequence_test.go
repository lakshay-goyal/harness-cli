package cli_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/app"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// outdatedLogFileStore is the store of a second Forge process that read the event logs a moment too early: it sees
// the old logs and run list, but its own lines land at the end of the real store.
type outdatedLogFileStore struct {
	types.FileStore
	oldLog            []byte
	oldRunDirectories []string
	oldRunIndex       []byte
	oldRunIndexExists bool
}

// snapshotRunLogs records the run log view before another process starts writing.
func (fileStore *outdatedLogFileStore) snapshotRunLogs(t *testing.T) {
	t.Helper()
	directories, err := fileStore.FileStore.(types.DirectoryListingFileStore).ListDirectories("runs")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("snapshot runs directories: %v", err)
	}
	fileStore.oldRunDirectories = directories
	index, err := fileStore.FileStore.ReadFile("runs/index.jsonl")
	if err == nil {
		fileStore.oldRunIndex = index
		fileStore.oldRunIndexExists = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("snapshot run index: %v", err)
	}
	fileStore.oldLog, _ = fileStore.FileStore.ReadFile("events.jsonl")
}

// ReadFile returns the old log view for the event logs and the real content for every other file.
func (fileStore *outdatedLogFileStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == "events.jsonl" {
		return fileStore.oldLog, nil
	}
	if relativePath == "runs/index.jsonl" {
		if !fileStore.oldRunIndexExists {
			return nil, fs.ErrNotExist
		}
		return append([]byte{}, fileStore.oldRunIndex...), nil
	}
	return fileStore.FileStore.ReadFile(relativePath)
}

// FileExists mirrors the snapshot view of runs/index.jsonl.
func (fileStore *outdatedLogFileStore) FileExists(relativePath string) (bool, error) {
	if relativePath == "runs/index.jsonl" {
		return fileStore.oldRunIndexExists, nil
	}
	return fileStore.FileStore.FileExists(relativePath)
}

// ListDirectories returns the snapshot of the runs folder, hiding runs created after the snapshot.
func (fileStore *outdatedLogFileStore) ListDirectories(relativeDirectory string) ([]string, error) {
	if relativeDirectory == "runs" {
		return append([]string{}, fileStore.oldRunDirectories...), nil
	}
	return fileStore.FileStore.(types.DirectoryListingFileStore).ListDirectories(relativeDirectory)
}

// newAppOnStore builds the whole App, like one Forge process, on the given forge store.
func newAppOnStore(t *testing.T, forgeFileStore types.FileStore) *app.App {
	t.Helper()
	application, err := app.NewAppWithDependencies(types.Config{ProjectDirectory: t.TempDir()}, forgeFileStore,
		storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	return application
}

// emitPaidRunAndCodexCall sends the events of one run that cost half a dollar and of one Codex call.
func emitPaidRunAndCodexCall(t *testing.T, application *app.App, runID string) {
	t.Helper()
	for _, event := range []types.Event{
		{RunID: runID, Type: eventadapters.EventTypeRunFinished, Data: json.RawMessage(`{"session_id":"session-` + runID +
			`","stop_reason":"completed","usage":{"model":"m","input_tokens":10,"output_tokens":5,"cost_usd":0.5,"cost_source":"openrouter_cost"}}`)},
		{RunID: runID, Type: eventadapters.EventTypeModelCall, Data: json.RawMessage(
			`{"role":"holistic","provider":"codex","input_tokens":100,"output_tokens":20,"cost_usd":null}`)},
	} {
		if err := application.EventLogService.Emit(event); err != nil {
			t.Fatal(err)
		}
	}
}

// Feature 012 slice 2a: two Forge processes that write at the same moment can give two events the same seq. No reader
// loses or refuses such an event: the log, the cost, forge status, forge logs, the observers and the run times.
func TestRepeatedSequenceNumbersLoseNoEvent(t *testing.T) {
	// 1. A project with one finished live run.
	store := storage.NewMemoryFileStore()
	firstProcess := newAppOnStore(t, store)
	if result := runForge(firstProcess, "init", "demo", "--goal", "post to X"); result.exitCode != 0 {
		t.Fatalf("init failed: %s", result.errorOutput)
	}
	const liveRunID = "run-20261217T090000-abc123"
	if err := deployrepositories.NewRunRepository(store).AppendRunIndexEntry(deploymodels.RunIndexEntry{SchemaVersion: 1, RunID: liveRunID,
		Status: "succeeded", StartedAt: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	logsBefore := runForge(firstProcess, "logs", liveRunID)

	// 2. Both processes read the same last number and then write.
	outdatedStore := &outdatedLogFileStore{FileStore: store}
	outdatedStore.snapshotRunLogs(t)
	secondProcess := newAppOnStore(t, outdatedStore)
	observed := 0
	secondProcess.EventObserver.SetListener(func(types.Event) { observed++ })
	emitPaidRunAndCodexCall(t, firstProcess, "run-a")
	emitPaidRunAndCodexCall(t, secondProcess, "run-b")

	// 3. The numbers repeat, and every event is still there, in file order.
	events, err := firstProcess.EventLogService.ListEvents("")
	if err != nil {
		t.Fatalf("expected a readable log, got %v", err)
	}
	sequences, runIDs := []int64{}, []string{}
	for _, event := range events {
		sequences, runIDs = append(sequences, event.Seq), append(runIDs, event.RunID)
	}
	if len(events) != 4 || sequences[0] != sequences[2] || sequences[1] != sequences[3] || strings.Join(runIDs, " ") != "run-a run-a run-b run-b" {
		t.Fatalf("expected four events with repeated numbers, got %v of %v", sequences, runIDs)
	}
	if runEvents, err := firstProcess.EventLogService.ListEvents("run-b"); err != nil || len(runEvents) != 2 {
		t.Errorf("expected both events of run-b, got %d (%v)", len(runEvents), err)
	}
	if observed != 2 {
		t.Errorf("expected the observer to see its 2 events, got %d", observed)
	}
	if split := shared.SplitRunTime(events, "run-b"); split.TotalMS != events[3].ElapsedMS {
		t.Errorf("expected the run time of run-b, got %+v", split)
	}

	// 4. forge status counts both runs and both Codex calls, forge logs is unchanged, and the next number goes on.
	status := runForge(firstProcess, "status")
	if !strings.Contains(status.standardOutput, "Build cost: $1.00\nCodex: 2 calls, 240 tokens, no price\n") {
		t.Errorf("expected both costs in the status, got\n%s%s", status.standardOutput, status.errorOutput)
	}
	if logsAfter := runForge(firstProcess, "logs", liveRunID); logsBefore.exitCode != 0 || logsAfter != logsBefore {
		t.Errorf("expected forge logs unchanged, got %+v and then %+v", logsBefore, logsAfter)
	}
	emitPaidRunAndCodexCall(t, firstProcess, "run-c")
	events, err = firstProcess.EventLogService.ListEvents("run-c")
	if err != nil || len(events) != 2 || events[0].Seq != sequences[3]+1 {
		t.Errorf("expected run-c to go on after the highest number, got %+v (%v)", events, err)
	}
}
