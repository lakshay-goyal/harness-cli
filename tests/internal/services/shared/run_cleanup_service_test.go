package shared_test

import (
	"fmt"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// T4 (S08-036, S08-074, S08-086): keep the last 10 runs with full logs, remove only older work/, keep summaries,
// never touch a deployed run, and say what was removed. cache/ can be deleted at any time.
func TestCleanupKeepsLastTenRunsAndNeverDeletesDeployedRun(t *testing.T) {
	store := storage.NewMemoryFileStore()
	summaryRepository := sharedrepositories.NewRunSummaryRepository(store)
	for number := 1; number <= 12; number++ {
		runID := fmt.Sprintf("run-%02d", number)
		if err := summaryRepository.SaveRunSummary(&sharedmodels.RunSummary{SchemaVersion: 1, RunID: runID, Target: "typescript", Result: sharedmodels.RunResultReady, Tokens: sharedmodels.RunTokenCounts{}, Proof: sharedmodels.RunProofCounts{}}); err != nil {
			t.Fatalf("summary %s: %v", runID, err)
		}
		for _, file := range []string{"work/file.txt", "outputs/step.json", "events.jsonl", "proof.json"} {
			if err := store.WriteFile("runs/"+runID+"/"+file, []byte("data")); err != nil {
				t.Fatal(err)
			}
		}
	}
	// run-01 is deployed according to the deploy run index.
	if err := store.WriteFile("deploy/runs.jsonl", []byte(`{"schema_version":1,"run_id":"run-01","status":"succeeded"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	// Cache can be deleted at any time.
	pageCache := researchrepositories.NewPageCacheRepository(store)
	if err := pageCache.SavePageText("https://example.com/page", "cached page text"); err != nil {
		t.Fatal(err)
	}

	service := shared.NewRunCleanupService(store)
	result, err := service.Clean()
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if len(result.RemovedWork) == 0 || !strings.Contains(result.Message, "run-02") {
		t.Fatalf("result = %+v, want the removed run-02 work and a message", result)
	}
	// Older run-02 lost only its work folder; its summary, events and proof stay.
	for _, file := range []string{"summary.json", "events.jsonl", "proof.json"} {
		if exists, _ := store.FileExists("runs/run-02/" + file); !exists {
			t.Errorf("expected runs/run-02/%s to stay", file)
		}
	}
	if exists, _ := store.FileExists("runs/run-02/work/file.txt"); exists {
		t.Error("expected runs/run-02/work to be removed")
	}
	if exists, _ := store.FileExists("runs/run-02/outputs/step.json"); exists {
		t.Error("expected runs/run-02/outputs to be removed with its work")
	}
	// Deployed run-01 keeps its work and saved step outputs even though it is older than the last 10.
	for _, file := range []string{"work/file.txt", "outputs/step.json"} {
		if exists, _ := store.FileExists("runs/run-01/" + file); !exists {
			t.Errorf("expected the deployed run-01 %s to stay", file)
		}
	}
	// The last 10 runs keep everything.
	for number := 3; number <= 12; number++ {
		runID := fmt.Sprintf("run-%02d", number)
		for _, file := range []string{"summary.json", "events.jsonl", "proof.json", "work/file.txt", "outputs/step.json"} {
			if exists, _ := store.FileExists("runs/" + runID + "/" + file); !exists {
				t.Errorf("expected runs/%s/%s to keep its full logs and work", runID, file)
			}
		}
	}

	cacheResult, err := service.ClearCache()
	if err != nil {
		t.Fatalf("ClearCache: %v", err)
	}
	if len(cacheResult.RemovedCache) == 0 || cacheResult.Message == "" {
		t.Errorf("cache result = %+v, want removed cache files and a message", cacheResult)
	}
	if _, err := pageCache.FindPageText("https://example.com/page"); err == nil {
		t.Error("expected the cache to be gone after ClearCache")
	}
	if exists, _ := store.FileExists("runs/run-03/summary.json"); !exists {
		t.Error("clearing cache must not touch runs")
	}
}
