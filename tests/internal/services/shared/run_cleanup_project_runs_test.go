package shared_test

import (
	"fmt"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// B2: cleanup keeps the last ten project runs; event-only child run folders and the current folder never count as
// runs and are never deleted.
func TestCleanupIgnoresEventOnlyRunFoldersAndKeepsRecentProjectWork(t *testing.T) {
	store := storage.NewMemoryFileStore()
	summaryRepository := sharedrepositories.NewRunSummaryRepository(store)
	for number := 1; number <= 12; number++ {
		runID := fmt.Sprintf("run-p%02d", number)
		if err := summaryRepository.SaveRunSummary(&sharedmodels.RunSummary{SchemaVersion: 1, RunID: runID, Target: "typescript", Result: sharedmodels.RunResultReady, Tokens: sharedmodels.RunTokenCounts{}, Proof: sharedmodels.RunProofCounts{}}); err != nil {
			t.Fatalf("summary %s: %v", runID, err)
		}
		for _, file := range []string{"work/file.txt", "events.jsonl", "proof.json"} {
			if err := store.WriteFile("runs/"+runID+"/"+file, []byte("data")); err != nil {
				t.Fatal(err)
			}
		}
	}
	eventOnly := []string{"run-zzzz-intake", "run-20261231T235959-ffffff"}
	for _, runID := range eventOnly {
		if err := store.WriteFile("runs/"+runID+"/events.jsonl", []byte(`{"at":"2026-12-31T23:59:59Z","run_id":"`+runID+`","type":"question","data":{},"schema_version":2,"seq":1}`+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.WriteFile("runs/current/work/now.txt", []byte("current work")); err != nil {
		t.Fatal(err)
	}

	result, err := shared.NewRunCleanupService(store).Clean()
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	for _, removed := range []string{"run-p01", "run-p02"} {
		if exists, _ := store.FileExists("runs/" + removed + "/work/file.txt"); exists {
			t.Errorf("expected old project run %s work removed", removed)
		}
	}
	for number := 3; number <= 12; number++ {
		runID := fmt.Sprintf("run-p%02d", number)
		if exists, _ := store.FileExists("runs/" + runID + "/work/file.txt"); !exists {
			t.Errorf("expected recent project run %s work kept", runID)
		}
		if exists, _ := store.FileExists("runs/" + runID + "/summary.json"); !exists {
			t.Errorf("expected recent project run %s summary kept", runID)
		}
	}
	for _, runID := range eventOnly {
		if exists, _ := store.FileExists("runs/" + runID + "/events.jsonl"); !exists {
			t.Errorf("expected event-only child run %s untouched", runID)
		}
	}
	if exists, _ := store.FileExists("runs/current/work/now.txt"); !exists {
		t.Error("expected runs/current work untouched")
	}
	if len(result.RemovedWork) == 0 {
		t.Error("expected removed work reported")
	}
}
