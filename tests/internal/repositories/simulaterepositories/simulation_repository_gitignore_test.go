package simulaterepositories_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T2: .forge/sim stays out of git because raw simulation files can hold .env values (D44).
func TestSimulationRepositoryKeepsSimAndRunsOutOfGit(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := simulaterepositories.NewSimulationRepository(store, storage.NewMemoryFileStore())
	run := &verifymodels.SimulationRun{
		SchemaVersion: verifymodels.CurrentSimulationSchemaVersion,
		RunID:         "run-20261128T090000-0a1b2c",
		Layer:         verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass},
		CreatedAt:     testutil.FixedTime,
	}
	if err := repository.SaveRun(run); err != nil {
		t.Fatalf("SaveRun: %v", err)
	}
	if err := store.WriteFile("runs/run-x/work/file.txt", []byte("work")); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.SaveFaultPlan(run.RunID, verifymodels.FaultPlan{SchemaVersion: 1, Faults: []verifymodels.FaultRule{}}); err != nil {
		t.Fatalf("SaveFaultPlan: %v", err)
	}
	if err := sharedrepositories.NewRunSummaryRepository(store).SaveRunSummary(&sharedmodels.RunSummary{
		SchemaVersion: sharedmodels.CurrentRunSummarySchemaVersion, RunID: run.RunID, Result: sharedmodels.RunResultReady,
		Tokens: sharedmodels.RunTokenCounts{}, Proof: sharedmodels.RunProofCounts{},
	}); err != nil {
		t.Fatalf("SaveRunSummary: %v", err)
	}
	gitignore, err := store.ReadFile(".gitignore")
	if err != nil {
		t.Fatalf("expected .forge/.gitignore: %v", err)
	}
	if !strings.Contains(string(gitignore), "sim/\n") {
		t.Errorf(".gitignore = %q, want the sim/ line", gitignore)
	}
	if !strings.Contains(string(gitignore), "runs/\n") {
		t.Errorf(".gitignore = %q, want the runs/ line added by SaveRunSummary", gitignore)
	}
}
