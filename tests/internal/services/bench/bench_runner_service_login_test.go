package bench_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/testutil"
)

// benchRunnerTaskForgeFolder is the forge folder of a task's workspace (the child's FORGE_DIR).
func benchRunnerTaskForgeFolder(taskID string) string {
	return filepath.Join(benchRunnerTaskFolder(taskID), "workspace", ".forge")
}

// ADR 0008: every task's own forge folder gets a copy of the user's OpenRouter key, so its child calls models with
// it; a key the child prints is scrubbed from the saved output.
func TestRunBenchCopiesTheSavedKeyIntoEveryTaskAndScrubsIt(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	fixture.loginService = testutil.LoggedInLoginService()
	options := benchRunnerOptions()
	maxCost := 5.0
	options.MaxCostUSD = &maxCost
	fixture.processRunner.steps["job-search-agent"] = benchRunnerStep{
		exitCode: 0,
		stdout:   "{\"type\":\"note\",\"text\":\"" + testutil.TestOpenRouterAPIKey + "\"}\n",
		stderr:   "key " + testutil.TestOpenRouterAPIKey + "\n",
	}

	_, err := fixture.service().RunBench(fixture.runContext, options)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, task := range benchRunnerTwoTasks() {
		store, found := fixture.taskCredentials.Stores[benchRunnerTaskForgeFolder(task.ID)]
		if !found {
			t.Fatalf("task %s: expected credentials in its forge folder", task.ID)
		}
		credentials, err := sharedrepositories.NewCredentialsRepository(store).FindCredentials()
		if err != nil || credentials.OpenRouterAPIKey != testutil.TestOpenRouterAPIKey {
			t.Errorf("task %s: expected the saved key, got %+v (%v)", task.ID, credentials, err)
		}
	}
	for _, fileName := range []string{"stdout.jsonl", "stderr.log"} {
		savedBytes, err := fixture.fileStore.ReadFile(benchRunnerRunFolder + "/job-search-agent/" + fileName)
		if err != nil || strings.Contains(string(savedBytes), testutil.TestOpenRouterAPIKey) || !strings.Contains(string(savedBytes), "[redacted]") {
			t.Errorf("expected the key scrubbed from %s, got %q (%v)", fileName, savedBytes, err)
		}
	}
}

// ADR 0008: without a saved key nothing is copied and the tasks still run (a scripted-core bench needs no key).
func TestRunBenchWithoutASavedKeyRunsTheTasksWithoutCopying(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	fixture.loginService = &testutil.FakeLoginService{Err: sharederrors.NewErrNotLoggedIn("/real/.forge")}

	run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if run.Counts != (benchmodels.BenchRunCounts{Completed: 2}) {
		t.Errorf("expected both tasks completed, got %+v", run.Counts)
	}
	if len(fixture.taskCredentials.Stores) != 0 {
		t.Errorf("expected no credentials copied, got %d folders", len(fixture.taskCredentials.Stores))
	}
}

// ADR 0008: an unreadable saved key stops each task before its child starts, as a workspace failure.
func TestRunBenchWithAnUnreadableSavedKeyFailsEachTaskWorkspace(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	fixture.loginService = &testutil.FakeLoginService{Err: sharederrors.NewErrLoadingCredentials(errors.New("bad json"))}

	run, _ := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	if run == nil {
		t.Fatal("expected the run back")
	}
	for _, task := range benchRunnerTwoTasks() {
		taskRun := benchRunnerTaskRunOf(t, run, task.ID)
		if taskRun.Status != benchmodels.BenchTaskStatusErrorInfra || taskRun.InfraReason != benchmodels.BenchInfraReasonWorkspaceFailed {
			t.Errorf("task %s: expected error_infra/workspace_failed, got %+v", task.ID, taskRun)
		}
		if _, started := fixture.processRunner.requestFor(task.ID); started {
			t.Errorf("task %s: expected the child not to start", task.ID)
		}
	}
}
