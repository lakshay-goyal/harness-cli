package shared_test

import (
	"fmt"
	"strings"
	"testing"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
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

// saveCleanupRuns saves a summary for each run, oldest first.
func saveCleanupRuns(t *testing.T, store *storage.MemoryFileStore, runIDs []string) {
	t.Helper()
	summaryRepository := sharedrepositories.NewRunSummaryRepository(store)
	for _, runID := range runIDs {
		if err := summaryRepository.SaveRunSummary(&sharedmodels.RunSummary{SchemaVersion: 1, RunID: runID, Target: "typescript", Result: sharedmodels.RunResultReady}); err != nil {
			t.Fatalf("summary %s: %v", runID, err)
		}
	}
}

// cleanupRunIDs returns run-01 up to the number.
func cleanupRunIDs(count int) []string {
	runIDs := []string{}
	for number := 1; number <= count; number++ {
		runIDs = append(runIDs, fmt.Sprintf("run-%02d", number))
	}
	return runIDs
}

// SE-1 (feature 013): eleven later chats write no research, so the claims of run 1 are the only copy and must stay.
func TestCleanupKeepsTheNewestCopyOfEveryWorkFile(t *testing.T) {
	store := storage.NewMemoryFileStore()
	saveCleanupRuns(t, store, cleanupRunIDs(12))
	claim := testutil.NewTestClaim("C01", researchmodels.ResearchFacetNames()[0], "must")
	if err := researchrepositories.NewResearchRepository(store, "run-01").AppendClaims([]researchmodels.Claim{claim}); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("runs/run-01/outputs/step.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}

	result, err := shared.NewRunCleanupService(store).Clean()

	if err != nil {
		t.Fatal(err)
	}
	claims, err := researchrepositories.NewResearchRepository(store, "run-13").FindClaims()
	if err != nil || len(claims) != 1 {
		t.Errorf("a new run must still find the claim, got %d (%v)", len(claims), err)
	}
	if len(result.RemovedWork) != 1 || result.RemovedWork[0] != "runs/run-01/outputs/step.json" {
		t.Errorf("only the old outputs may go, got %v", result.RemovedWork)
	}
}

// SE-1 (feature 013): of two old copies of one file only the older one goes, in the order the readers use, which is
// not the order of the names.
func TestCleanupDeletesAnOldWorkFileOnlyWhenANewerRunHasIt(t *testing.T) {
	store := storage.NewMemoryFileStore()
	runIDs := cleanupRunIDs(15)
	runIDs[0], runIDs[4] = runIDs[4], runIDs[0] // the first recorded run is run-05, the fifth is run-01
	saveCleanupRuns(t, store, runIDs)
	files := map[string]string{
		"runs/run-05/work/research/claims.jsonl": "older claims",
		"runs/run-05/work/traceability.json":     "only copy",
		"runs/run-01/work/research/claims.jsonl": "newer claims",
	}
	for filePath, content := range files {
		if err := store.WriteFile(filePath, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	result, err := shared.NewRunCleanupService(store).Clean()

	if err != nil {
		t.Fatal(err)
	}
	if len(result.RemovedWork) != 1 || result.RemovedWork[0] != "runs/run-05/work/research/claims.jsonl" {
		t.Errorf("only the older claims may go, got %v", result.RemovedWork)
	}
	for relativePath, want := range map[string]string{"research/claims.jsonl": "newer claims", "traceability.json": "only copy"} {
		content, _, err := sharedrepositories.ReadRunWorkFile(store, "run-16", relativePath, "")
		if err != nil || string(content) != want {
			t.Errorf("%s = %q (%v), want %q", relativePath, content, err, want)
		}
	}
}
