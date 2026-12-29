package bench_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// benchPricesTaskHome is the Forge home of a task when the bench runs in projectDirectory.
func benchPricesTaskHome(projectDirectory string, taskID string) string {
	return filepath.Join(projectDirectory, filepath.FromSlash(benchRunnerRunFolder), taskID, "forge-home")
}

// newBenchPricesFixture returns a runner for two tasks in a real temporary project folder, for a person whose global Forge
// folder is globalForgeDirectory.
func newBenchPricesFixture(t *testing.T, globalForgeDirectory string) *benchRunnerFixture {
	t.Helper()

	fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	fixture.settings.ProjectDirectory = t.TempDir()
	fixture.settings.GlobalForgeDirectory = globalForgeDirectory
	return fixture
}

// TE-3: a task has a Forge home of its own, but its costs must come from the price list the person already has. Without
// the copy a model that is not in Forge's built-in Claude list would have an unknown cost. The rest is not copied.
func TestRunBenchCopiesOnlyThePriceListIntoEveryTaskHome(t *testing.T) {
	globalForgeDirectory := t.TempDir()
	globalStore := storage.NewLocalFileStore(globalForgeDirectory)
	savedPrices := types.ModelPriceList{FetchedAt: testutil.FixedTime, Models: []types.ModelListPrice{{Model: "z-ai/glm-5.2", InputPerMillionUSD: 0.5, OutputPerMillionUSD: 2}}}
	if err := sharedrepositories.NewModelPriceRepository(globalStore).SaveModelPrices(savedPrices); err != nil {
		t.Fatalf("could not save the price list: %v", err)
	}
	if err := globalStore.WriteFile("cache/research/answer.json", []byte("{}")); err != nil {
		t.Fatalf("could not save a research answer: %v", err)
	}
	fixture := newBenchPricesFixture(t, globalForgeDirectory)

	_, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, task := range benchRunnerTwoTasks() {
		taskHome := benchPricesTaskHome(fixture.settings.ProjectDirectory, task.ID)
		copiedPrices, err := sharedrepositories.NewModelPriceRepository(storage.NewLocalFileStore(taskHome)).FindModelPrices()
		if err != nil || !reflect.DeepEqual(copiedPrices, savedPrices) {
			t.Errorf("task %s: expected the person's price list, got %+v (%v)", task.ID, copiedPrices, err)
		}
		if _, err := os.Stat(filepath.Join(taskHome, "cache", "research")); !os.IsNotExist(err) {
			t.Errorf("task %s: the research cache must not be copied (%v)", task.ID, err)
		}
	}
}

// TE-3b: without a known home folder there is no global Forge folder, so no price list is opened anywhere. A blank folder
// would mean the current one.
func TestRunBenchWithoutAGlobalForgeFolderOpensNoPriceList(t *testing.T) {
	fixture := newBenchPricesFixture(t, "")

	run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	if err != nil || run.Counts != (benchmodels.BenchRunCounts{Completed: 2}) {
		t.Fatalf("expected both tasks completed, got %+v (%v)", run, err)
	}
	if openedFolders := fixture.openedPriceFolders.list(); len(openedFolders) != 0 {
		t.Errorf("expected no price list to be opened, got %q", openedFolders)
	}
}

// TE-3: a person without a price list, or with a broken one, gets the same bench as before: the tasks run with Forge's
// built-in prices. A broken list is logged.
func TestRunBenchRunsTheTasksWithoutAUsablePriceList(t *testing.T) {
	testCases := []struct {
		name         string
		savedContent string
		expectedLog  string
	}{
		{name: "no list"},
		{name: "a broken list", savedContent: "{not json", expectedLog: "copying the model price list"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			globalForgeDirectory := t.TempDir()
			if testCase.savedContent != "" {
				err := storage.NewLocalFileStore(globalForgeDirectory).WriteFile(sharedrepositories.ModelPricesFileName, []byte(testCase.savedContent))
				if err != nil {
					t.Fatalf("could not write the broken list: %v", err)
				}
			}
			fixture := newBenchPricesFixture(t, globalForgeDirectory)

			run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

			if err != nil || run.Counts != (benchmodels.BenchRunCounts{Completed: 2}) {
				t.Fatalf("expected both tasks completed, got %+v (%v)", run, err)
			}
			if !strings.Contains(fixture.logOutput.String(), testCase.expectedLog) {
				t.Errorf("expected the log to hold %q, got:\n%s", testCase.expectedLog, fixture.logOutput.String())
			}
		})
	}
}

// TE-3: when the price list cannot be saved in the task's Forge home, the task stops before its child starts. A task that
// ran without the list would report an unknown cost and nobody would know why.
func TestRunBenchWithAnUnwritableTaskHomeFailsThatTaskWorkspace(t *testing.T) {
	globalForgeDirectory := t.TempDir()
	savedPrices := types.ModelPriceList{FetchedAt: testutil.FixedTime, Models: []types.ModelListPrice{{Model: "z-ai/glm-5.2", InputPerMillionUSD: 0.5, OutputPerMillionUSD: 2}}}
	if err := sharedrepositories.NewModelPriceRepository(storage.NewLocalFileStore(globalForgeDirectory)).SaveModelPrices(savedPrices); err != nil {
		t.Fatalf("could not save the price list: %v", err)
	}
	fixture := newBenchPricesFixture(t, globalForgeDirectory)
	blockedTaskID := benchRunnerTwoTasks()[0].ID
	blockedTaskHome := benchPricesTaskHome(fixture.settings.ProjectDirectory, blockedTaskID)
	if err := os.MkdirAll(filepath.Dir(blockedTaskHome), 0o755); err != nil {
		t.Fatalf("could not create the task folder: %v", err)
	}
	if err := os.WriteFile(blockedTaskHome, []byte("a file, not a folder"), 0o644); err != nil {
		t.Fatalf("could not block the task's Forge home: %v", err)
	}

	run, _ := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	if run == nil {
		t.Fatal("expected the run back")
	}
	taskRun := benchRunnerTaskRunOf(t, run, blockedTaskID)
	if taskRun.Status != benchmodels.BenchTaskStatusErrorInfra || taskRun.InfraReason != benchmodels.BenchInfraReasonWorkspaceFailed {
		t.Errorf("expected error_infra/workspace_failed, got %+v", taskRun)
	}
	if _, started := fixture.processRunner.requestFor(blockedTaskID); started {
		t.Error("expected the child of the blocked task not to start")
	}
	if run.Counts.Completed != 1 {
		t.Errorf("expected the other task completed, got %+v", run.Counts)
	}
}
