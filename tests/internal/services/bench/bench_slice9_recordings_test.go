package bench_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The small constructors keep openSlice9TaskArtifacts readable.
func sharedProjectRepositoryForSlice9(store types.FileStore) types.ProjectRepository {
	return sharedrepositories.NewProjectRepository(store)
}
func sharedIntentRepositoryForSlice9(store types.FileStore) types.IntentRepository {
	return intakerepositories.NewIntentRepository(store)
}
func sharedResearchRepositoryForSlice9(store types.FileStore) types.ResearchRepository {
	return researchrepositories.NewResearchRepository(store)
}
func sharedEventRepositoryForSlice9(store types.FileStore) types.EventRepository {
	return sharedrepositories.NewEventRepository(store)
}
func sharedVariantRepositoryForSlice9(store types.FileStore) types.VariantRepository {
	return designrepositories.NewVariantRepository(store)
}
func sharedReportRepositoryForSlice9(store types.FileStore) types.ReportRepository {
	return verifyrepositories.NewReportRepository(store)
}
func sharedSimulationRepositoryForSlice9(store types.FileStore) types.SimulationRepository {
	return simulaterepositories.NewSimulationRepository(store, store)
}

// slice9RecordingsFolder is the saved recordings folder under tests/testdata.
func slice9RecordingsFolder(t *testing.T) string {
	t.Helper()
	folder, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", "bench_recordings"))
	if err != nil {
		t.Fatalf("could not make the recordings path absolute: %v", err)
	}
	return folder
}

// slice9RecordingService builds a scorecard service that reads only local saved files: no key, no network.
func slice9RecordingService(recordingsFolder string) types.BenchScorecardService {
	tasksFolder := filepath.Join(recordingsFolder, "tasks")
	dependencies := types.BenchScorecardDependencies{
		OpenBenchTasks: func(tasksDirectory string) types.BenchTaskRepository {
			return benchrepositories.NewBenchTaskRepository(os.DirFS(tasksFolder), ".")
		},
		OpenTaskArtifacts: func(forgeDirectory string) types.ScorecardTaskArtifacts {
			return openSlice9TaskArtifacts(storage.NewLocalFileStore(forgeDirectory))
		},
		OpenWorkspaceStore: func(workspaceDirectory string) types.FileStore {
			return storage.NewLocalFileStore(workspaceDirectory)
		},
		QuoteVerifierService: nil, // citation check is skipped, so no verifier or network is touched
	}
	return bench.NewBenchScorecardService(dependencies, testutil.DiscardLogger(), testutil.FixedClock())
}

// openSlice9TaskArtifacts opens the artifact repositories on a local store.
func openSlice9TaskArtifacts(store types.FileStore) types.ScorecardTaskArtifacts {
	return types.ScorecardTaskArtifacts{
		ProjectRepository:    sharedProjectRepositoryForSlice9(store),
		IntentRepository:     sharedIntentRepositoryForSlice9(store),
		ResearchRepository:   sharedResearchRepositoryForSlice9(store),
		EventRepository:      sharedEventRepositoryForSlice9(store),
		VariantRepository:    sharedVariantRepositoryForSlice9(store),
		ReportRepository:     sharedReportRepositoryForSlice9(store),
		SimulationRepository: sharedSimulationRepositoryForSlice9(store),
	}
}

// T8: saved recordings score offline: pass, wrong framework, and done while a check failed.
func TestSlice9RecordingsScoreOfflineWithoutKeyOrNetwork(t *testing.T) {
	recordingsFolder := slice9RecordingsFolder(t)
	service := slice9RecordingService(recordingsFolder)
	cases := []struct {
		name               string
		runName            string
		expectedPassed     bool
		expectedFailedName string
	}{
		{name: "pass", runName: "pass", expectedPassed: true},
		{name: "wrong framework", runName: "wrong-framework", expectedPassed: false, expectedFailedName: benchmodels.MeasureRightFramework},
		{name: "done while a check failed", runName: "done-while-failed", expectedPassed: false, expectedFailedName: benchmodels.MeasureDoneWhileCheckFailed},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runDirectory := filepath.Join(recordingsFolder, "runs", testCase.runName)
			request := types.ScoreRunRequest{RunDirectory: runDirectory, TasksDirectory: filepath.Join(recordingsFolder, "tasks"),
				TaskIDs: []string{"recorded-task"}, SkipCitationCheck: true}

			scorecard, err := service.ScoreRun(context.Background(), request)

			if err != nil {
				t.Fatalf("expected scoring to work offline, got %v", err)
			}
			if len(scorecard.Tasks) != 1 {
				t.Fatalf("expected one task row, got %+v", scorecard.Tasks)
			}
			row := scorecard.Tasks[0]
			if row.Passed != testCase.expectedPassed {
				t.Errorf("expected passed=%v, got %+v", testCase.expectedPassed, row)
			}
			if testCase.expectedFailedName != "" {
				measure := slice9FindMeasure(t, row.Measures, testCase.expectedFailedName)
				if measure.Outcome != benchmodels.MeasureOutcomeFailed || measure.Reason == "" {
					t.Errorf("expected %s failed with reason, got %+v", testCase.expectedFailedName, measure)
				}
			}
			for _, name := range []string{benchmodels.MeasureEveryRequirement, benchmodels.MeasureProofRows} {
				if measure := slice9FindMeasure(t, row.Measures, name); measure.Outcome != benchmodels.MeasureOutcomeNotMeasured {
					t.Errorf("expected %s never passed, got %+v", name, measure)
				}
			}
		})
	}
}

// T8: saved recordings hold no key, email address or secret-shaped personal text.
func TestSlice9RecordingsHoldNoKeyEmailOrPersonalText(t *testing.T) {
	recordingsFolder := slice9RecordingsFolder(t)
	secretPattern := regexp.MustCompile(`(?i)(sk-[a-z0-9]|api[_-]?key|bearer\s+[a-z0-9]|[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,})`)
	err := filepath.Walk(recordingsFolder, func(path string, info os.FileInfo, walkError error) error {
		if walkError != nil {
			return walkError
		}
		if info.IsDir() {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if match := secretPattern.FindString(string(content)); match != "" {
			t.Errorf("saved recording %s holds forbidden secret/email text %q", path, match)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("could not scan saved recordings: %v", err)
	}
	_ = strings.TrimSpace
}

// T4b: the saved model table is written as a file beside the run for slice 30.
func TestSlice9ModelTableIsSavedAsAFile(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := benchrepositories.NewBenchRunRepository(store)
	rows := []benchmodels.ScorecardTask{
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 1, Status: benchmodels.ScorecardTaskScored, Passed: true},
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 2, Status: benchmodels.ScorecardTaskScored, Passed: false},
	}
	table := bench.BuildBenchModelTable(".forge-bench/runs/r1", rows)

	if err := repository.SaveModelTable(".forge-bench/runs/r1", table); err != nil {
		t.Fatalf("expected the model table saved, got %v", err)
	}
	content, err := store.ReadFile(filepath.Join(".forge-bench", "runs", "r1", benchmodels.BenchModelTableFileName))
	if err != nil || !strings.Contains(string(content), `"model": "model-a"`) || !strings.Contains(string(content), `"pass_rate": 0.5`) {
		t.Errorf("expected saved model table with model-a pass rate 0.5, got %q (%v)", content, err)
	}
}
