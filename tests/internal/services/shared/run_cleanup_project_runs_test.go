package shared_test

import (
	"fmt"
	"reflect"
	"strings"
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

// B2: cleanup follows the recorded run index order, skipping event-only ids, even when ids are interleaved and not
// in lexical order.
func TestCleanupFollowsInterleavedRunIndexOrderAndSkipsEventOnlyRuns(t *testing.T) {
	store := storage.NewMemoryFileStore()
	summaryRepository := sharedrepositories.NewRunSummaryRepository(store)
	projectRunIDs := []string{
		"run-z01", "run-a02", "run-m03", "run-b04", "run-y05", "run-c06",
		"run-x07", "run-d08", "run-w09", "run-e10", "run-v11", "run-f12",
	}
	for _, runID := range projectRunIDs {
		if err := summaryRepository.SaveRunSummary(&sharedmodels.RunSummary{
			SchemaVersion: 1, RunID: runID, Target: "typescript", Result: sharedmodels.RunResultReady,
			Tokens: sharedmodels.RunTokenCounts{}, Proof: sharedmodels.RunProofCounts{},
		}); err != nil {
			t.Fatalf("summary %s: %v", runID, err)
		}
		if err := store.WriteFile("runs/"+runID+"/work/file.txt", []byte("data")); err != nil {
			t.Fatal(err)
		}
	}
	eventOnlyRunIDs := []string{"run-00-intake", "run-mm-helper"}
	for _, runID := range eventOnlyRunIDs {
		if err := store.WriteFile("runs/"+runID+"/events.jsonl", []byte(`{"at":"2026-12-31T23:59:59Z","run_id":"`+runID+`","type":"question","data":{},"schema_version":2,"seq":1}`+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	indexedOrder := []string{
		projectRunIDs[0], eventOnlyRunIDs[0], projectRunIDs[1], projectRunIDs[2], eventOnlyRunIDs[1],
		projectRunIDs[3], projectRunIDs[4], projectRunIDs[5], projectRunIDs[6],
		projectRunIDs[7], projectRunIDs[8], projectRunIDs[9], projectRunIDs[10], projectRunIDs[11],
	}
	if err := store.WriteFile("runs/index.jsonl", []byte(strings.Join(indexedOrder, "\n")+"\n")); err != nil {
		t.Fatal(err)
	}

	result, err := shared.NewRunCleanupService(store).Clean()
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	expectedRemoved := []string{"runs/" + projectRunIDs[0] + "/work/file.txt", "runs/" + projectRunIDs[1] + "/work/file.txt"}
	if !reflect.DeepEqual(result.RemovedWork, expectedRemoved) {
		t.Errorf("RemovedWork = %v, want %v", result.RemovedWork, expectedRemoved)
	}
	expectedKept := projectRunIDs[len(projectRunIDs)-10:]
	if !reflect.DeepEqual(result.KeptRuns, expectedKept) {
		t.Errorf("KeptRuns = %v, want %v", result.KeptRuns, expectedKept)
	}
	for _, runID := range eventOnlyRunIDs {
		if exists, _ := store.FileExists("runs/" + runID + "/events.jsonl"); !exists {
			t.Errorf("expected event-only run %s untouched", runID)
		}
	}
}
