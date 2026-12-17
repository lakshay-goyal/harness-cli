package bench_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/research"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// scorecardServiceRequireInvalidInput stops the test unless err is an exit-2 ErrInvalidInput for the field.
func scorecardServiceRequireInvalidInput(t *testing.T, err error, expectedField string) {
	t.Helper()
	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) {
		t.Fatalf("expected *apperrors.ErrInvalidInput, got %T: %v", err, err)
	}
	if invalidInput.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInput.Field)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T08 (R01, E02): bad input is refused before the task set, a task or any artifact is touched.
func TestScoreRunRejectsBlankRunDirectoryAndRepeatedTasks(t *testing.T) {
	testCases := []struct {
		name          string
		request       types.ScoreRunRequest
		expectedField string
	}{
		{"empty run directory", types.ScoreRunRequest{RunDirectory: ""}, "run_directory"},
		{"blank run directory", types.ScoreRunRequest{RunDirectory: "  "}, "run_directory"},
		{"repeated task id", types.ScoreRunRequest{RunDirectory: "runs/r1", TaskIDs: []string{"a", "a"}}, "task"},
		{"empty task id", types.ScoreRunRequest{RunDirectory: "runs/r1", TaskIDs: []string{"a", ""}}, "task"},
		{"blank task id", types.ScoreRunRequest{RunDirectory: "runs/r1", TaskIDs: []string{" "}}, "task"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newScorecardTestWorld()
			world.addCompleteTask(t, "a")

			scorecard, err := world.newService().ScoreRun(context.Background(), testCase.request)

			scorecardServiceRequireInvalidInput(t, err, testCase.expectedField)
			if scorecard != nil {
				t.Errorf("expected no scorecard, got %+v", scorecard)
			}
			if len(world.openedForgeDirs) != 0 || len(world.openedTaskSetDirs) != 0 || len(world.taskRepository.findCalls) != 0 {
				t.Errorf("nothing may be read first, got artifacts %v, task sets %v, tasks %v",
					world.openedForgeDirs, world.openedTaskSetDirs, world.taskRepository.findCalls)
			}
		})
	}
}

// T09 (R02, R03, E03, E04, E44): the task ids come from the task set or the request, and a bad task stops scoring.
func TestScoreRunLoadsTasksFromTheTaskSet(t *testing.T) {
	t.Run("no ids scores every listed task in listed order", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addTask(scorecardTestNewTask("b-task"))
		world.addTask(scorecardTestNewTask("a-task"))
		request := types.ScoreRunRequest{RunDirectory: scorecardTestRunDirectory, TasksDirectory: "my tasks"}

		scorecard, err := world.newService().ScoreRun(context.Background(), request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(scorecard.Tasks) != 2 || scorecard.Tasks[0].TaskID != "b-task" || scorecard.Tasks[1].TaskID != "a-task" {
			t.Errorf("expected rows b-task then a-task, got %+v", scorecard.Tasks)
		}
		if scorecard.Tasks[0].Category != benchmodels.BenchCategorySocialPosting || scorecard.Tasks[0].Difficulty != benchmodels.BenchDifficultyEasy {
			t.Errorf("expected the row to carry the task's category and difficulty, got %+v", scorecard.Tasks[0])
		}
		if !reflect.DeepEqual(world.openedTaskSetDirs, []string{"my tasks"}) {
			t.Errorf("expected the tasks directory to reach the opener, got %v", world.openedTaskSetDirs)
		}
	})
	t.Run("given ids keep their order", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addTask(scorecardTestNewTask("a-task"))
		world.addTask(scorecardTestNewTask("b-task"))

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest("b-task", "a-task"))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(scorecard.Tasks) != 2 || scorecard.Tasks[0].TaskID != "b-task" || scorecard.Tasks[1].TaskID != "a-task" {
			t.Errorf("expected rows b-task then a-task, got %+v", scorecard.Tasks)
		}
	})
	t.Run("a task that is not in the set", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.taskRepository.findErrors["ghost"] = fmt.Errorf("opening task: %w", fs.ErrNotExist)

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest("ghost"))

		var notFound *bencherrors.ErrScorecardTaskNotFound
		if !errors.As(err, &notFound) || notFound.TaskID != "ghost" {
			t.Fatalf("expected ErrScorecardTaskNotFound for ghost, got %T: %v", err, err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound || scorecard != nil {
			t.Errorf("expected exit 3 and no scorecard, got %d and %v", sharederrors.ExitCodeFor(err), scorecard)
		}
	})
	t.Run("a task file that is invalid keeps its cause", func(t *testing.T) {
		world := newScorecardTestWorld()
		cause := bencherrors.NewErrBenchTaskFileInvalid("tasks/x/task.yaml", "is not valid YAML: bad", nil)
		world.taskRepository.findErrors["x"] = cause

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest("x"))

		var invalidTask *bencherrors.ErrScorecardTaskInvalid
		if !errors.As(err, &invalidTask) || invalidTask.TaskID != "x" {
			t.Fatalf("expected ErrScorecardTaskInvalid for x, got %T: %v", err, err)
		}
		if !errors.Is(err, cause) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || scorecard != nil {
			t.Errorf("expected the cause kept, exit 2 and no scorecard, got %v, %d, %v", errors.Is(err, cause), sharederrors.ExitCodeFor(err), scorecard)
		}
	})
	t.Run("any other load error is an internal error", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.taskRepository.findErrors["x"] = errors.New("disk exploded")

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest("x"))

		var internalError *bencherrors.ErrScorecardInternal
		if !errors.As(err, &internalError) || internalError.Reason != "load_task" {
			t.Fatalf("expected ErrScorecardInternal load_task, got %T: %v", err, err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || scorecard != nil {
			t.Errorf("expected exit 1 and no scorecard, got %d and %v", sharederrors.ExitCodeFor(err), scorecard)
		}
	})
}

// T10 (R04, R06-R14, R16, E29, E42): one seeded task gives every row field, and nothing is written.
func TestScoreRunScoresACompleteTask(t *testing.T) {
	world := newScorecardTestWorld()
	world.runDirectory = scorecardTestRunDirectory + "/"
	world.addCompleteTask(t, scorecardTestTaskID)
	scorecardServiceUnsupportedClaims(world)
	request := types.ScoreRunRequest{RunDirectory: scorecardTestRunDirectory + "/", TaskIDs: []string{scorecardTestTaskID}}

	scorecard, err := world.newService().ScoreRun(context.Background(), request)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if scorecard.SchemaVersion != benchmodels.CurrentScorecardSchemaVersion || scorecard.RunDirectory != request.RunDirectory ||
		scorecard.CitationCheck != benchmodels.ScorecardCitationCheckRun || !scorecard.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("unexpected scorecard header %+v", scorecard)
	}
	if !scorecard.HeadlinePublished || scorecard.Headline == nil || len(scorecard.BlockedTaskIDs) != 0 || scorecard.Headline.TasksScored != 1 {
		t.Errorf("expected a published headline over one task, got %+v", scorecard)
	}
	expectedDirectory := "bench runs/run-20261128T090000-ab12cd/" + scorecardTestTaskID + "/workspace/.forge"
	if !reflect.DeepEqual(world.openedForgeDirs, []string{expectedDirectory}) {
		t.Errorf("expected the opener to get %q once, got %v", expectedDirectory, world.openedForgeDirs)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	if row.Status != benchmodels.ScorecardTaskScored || row.BlockedReason != "" {
		t.Errorf("expected a scored row, got %+v", row)
	}
	scorecardTestRequireRate(t, "recall", row.HiddenRequirementRecall, 2, 3)
	if !reflect.DeepEqual(row.RecalledRequirementIDs, []string{"H1", "H3"}) {
		t.Errorf("expected recalled ids [H1 H3], got %v", row.RecalledRequirementIDs)
	}
	scorecardTestRequireRate(t, "gap recall", row.GapRecall, 1, 1)
	if !reflect.DeepEqual(row.FoundGapIDs, []string{"MG1"}) {
		t.Errorf("expected found gap ids [MG1], got %v", row.FoundGapIDs)
	}
	scorecardTestRequireRate(t, "gap precision (a should gap is not counted)", row.GapPrecision, 1, 2)
	scorecardTestRequireRate(t, "citations (C1 supported, C3 not, C2 unverified)", row.CitationSupport, 1, 2)
	scorecardTestRequireRate(t, "spec validity", row.SpecValidity, 2, 3)
	scorecardTestRequireRate(t, "oracle checks", row.OracleChecks, 2, 2)
	if row.QuestionsAsked != 4 || row.VerifyVerdict != verifymodels.VerdictPass || !row.Verified || !row.OracleSuccess || row.FalsePass || len(row.OracleFailedCheckIDs) != 0 {
		t.Errorf("unexpected verdict fields %+v", row)
	}
	if row.CostUSD != 1.42 || row.WallSeconds != 690 || !row.WithinLatencyTarget {
		t.Errorf("expected cost 1.42, wall 690 s, within target, got %v, %v, %v", row.CostUSD, row.WallSeconds, row.WithinLatencyTarget)
	}
	if world.changeCount(scorecardTestTaskID) != 0 {
		t.Errorf("scoring must never write, saw %d changes", world.changeCount(scorecardTestTaskID))
	}
}

// scorecardServiceUnsupportedClaims makes the verifier answer unsupported for C3 (the second verified claim of the fixture).
func scorecardServiceUnsupportedClaims(world *scorecardTestWorld) {
	world.verifier.sourceOutcomes["C3"] = []string{research.SourceOutcomeQuoteNotFound}
}

// T10 (R04, R12): the fixture's citation counts rest on the verifier, so the verifier is given the claims in file order.
func TestScoreRunChecksOnlyVerifiedClaimsOfTheFixture(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	scorecardServiceUnsupportedClaims(world)

	_, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !reflect.DeepEqual(world.verifier.checkedClaimIDs, []string{"C1", "C3"}) {
		t.Errorf("expected claims [C1 C3] to be checked, got %v", world.verifier.checkedClaimIDs)
	}
}

// T11 (R05, E05-E09, E12, E13, E20, E22): infra evidence blocks a task and no metric is filled.
func TestScoreRunBlocksTasksWithInfraEvidence(t *testing.T) {
	testCases := []struct {
		name           string
		prepare        func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask)
		runnerReasons  map[string]string
		expectedReason string
	}{
		{"task never started", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			scorecardTestStopOnError(t, "delete state", world.taskStore(task.ID).DeleteFile("state.json"))
		}, nil, "no_project_state"},
		{"verify still running", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			scorecardTestSeedState(t, world.taskStore(task.ID), 1, sharedmodels.PhaseVerify)
		}, nil, "interrupted:verify"},
		{"events.jsonl has a corrupt line", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			scorecardTestStopOnError(t, "events", world.taskStore(task.ID).WriteFile("events.jsonl", []byte("not json\n")))
		}, nil, "unreadable:events.jsonl"},
		{"no events at all", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			scorecardTestSeedEvents(t, world.taskStore(task.ID), []types.Event{})
		}, nil, "no_events"},
		{"latest report verdict is error", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			scorecardTestSeedReport(t, world.taskStore(task.ID), verifymodels.VerdictError, sharedmodels.CheckStatusPass)
		}, nil, "verify_infra_error"},
		{"latest simulation layer is error_infra", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			simulation := scorecardTestDefaultSimulation()
			simulation.LayerStatus = sharedmodels.CheckStatusErrorInfra
			scorecardTestSeedSimulation(t, world.taskStore(task.ID), simulation)
		}, nil, "simulation_infra_error"},
		{"verified with oracle checks and no simulation run", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			scorecardTestStopOnError(t, "delete latest", world.taskStore(task.ID).DeleteFile("sim/latest.json"))
		}, nil, "no_simulation_run"},
		{"oracle window differs from the run window", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			task.StateOracle.Window = "7d"
		}, nil, "oracle_window_mismatch"},
		{"run time zone does not load", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			simulation := scorecardTestDefaultSimulation()
			simulation.TimeZone = "Mars/Base"
			scorecardTestSeedSimulation(t, world.taskStore(task.ID), simulation)
		}, nil, "simulation_time_zone"},
		{"runner reason wins over good artifacts", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()
		}, map[string]string{scorecardTestTaskID: "timeout"}, "runner:timeout"},
		{"runner reason wins over missing state", func(t *testing.T, world *scorecardTestWorld, task *benchmodels.BenchTask) {
			t.Helper()

			scorecardTestStopOnError(t, "delete state", world.taskStore(task.ID).DeleteFile("state.json"))
		}, map[string]string{scorecardTestTaskID: "error_infra:crash"}, "runner:error_infra:crash"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newScorecardTestWorld()
			task := world.addCompleteTask(t, scorecardTestTaskID)
			testCase.prepare(t, world, task)
			request := scorecardTestRequest(scorecardTestTaskID)
			request.InfraBlockedTasks = testCase.runnerReasons

			scorecard, err := world.newService().ScoreRun(context.Background(), request)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			scorecardTestRequireBlockedRow(t, scorecardTestFindRow(t, scorecard, scorecardTestTaskID), testCase.expectedReason)
			if scorecard.HeadlinePublished || scorecard.Headline != nil || !reflect.DeepEqual(scorecard.BlockedTaskIDs, []string{scorecardTestTaskID}) {
				t.Errorf("expected a withheld headline and the blocked id, got %+v", scorecard)
			}
		})
	}
}

// T30 (R05, E08, E09, E33): an artifact that exists but cannot be read blocks the task, named by its file.
func TestScoreRunBlocksTasksWithUnreadableArtifacts(t *testing.T) {
	testCases := []struct {
		name           string
		corrupt        func(t *testing.T, store *storage.MemoryFileStore)
		expectedReason string
	}{
		{"state.json", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "state", store.WriteFile("state.json", []byte("{")))
		}, "unreadable:state.json"},
		{"intent.yaml", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "intent", store.WriteFile("intent.yaml", []byte("goal: [unclosed\n\t:::")))
		}, "unreadable:intent.yaml"},
		{"gaps.json", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "gaps", store.WriteFile(researchrepositories.ResearchGapsFile, []byte("{")))
		}, "unreadable:research/gaps.json"},
		{"claims.jsonl", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "claims", store.WriteFile(researchrepositories.ResearchClaimsFile, []byte("not json\n")))
		}, "unreadable:research/claims.jsonl"},
		{"variant.json", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "variant", store.WriteFile(sharedrepositories.RunWorkPath("current", "variants/a/variant.json"), []byte("{")))
		}, "unreadable:variants/a"},
		{"lint.json", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "lint", store.WriteFile(sharedrepositories.RunWorkPath("current", "variants/b/lint.json"), []byte("{")))
		}, "unreadable:variants/b"},
		{"latest simulation run", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "latest", store.WriteFile("sim/latest.json", []byte("{")))
		}, "unreadable:sim"},
		{"report", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			reports, err := store.ListFiles("reports")
			scorecardTestStopOnError(t, "reports", err)
			scorecardTestStopOnError(t, "report", store.WriteFile(reports[0], []byte("{")))
		}, "unreadable:reports"},
		{"simulation outputs", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "summary", store.WriteFile("sim/"+scorecardTestSimulationRunID+"/summary.json", []byte("{")))
		}, "unreadable:sim"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newScorecardTestWorld()
			world.addCompleteTask(t, scorecardTestTaskID)
			testCase.corrupt(t, world.taskStore(scorecardTestTaskID))

			scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			scorecardTestRequireBlockedRow(t, scorecardTestFindRow(t, scorecard, scorecardTestTaskID), testCase.expectedReason)
		})
	}
}

// T30 (R05): when state.json cannot even be looked up, the task is blocked as unreadable:state.json and the cause is logged.
func TestScoreRunBlocksTaskWhenStateLookupFails(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	dependencies := world.dependencies()
	dependencies.OpenTaskArtifacts = func(forgeDirectory string) types.ScorecardTaskArtifacts {
		artifacts := world.openTaskArtifacts(forgeDirectory)
		failingStore := scorecardTestExistsFailingStore{FileStore: world.taskStore(scorecardTestTaskID)}
		artifacts.ProjectRepository = sharedrepositories.NewProjectRepository(failingStore)
		return artifacts
	}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	service := bench.NewBenchScorecardService(dependencies, logger, testutil.FixedClock())

	scorecard, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	scorecardTestRequireBlockedRow(t, scorecardTestFindRow(t, scorecard, scorecardTestTaskID), "unreadable:state.json")
	for _, expectedText := range []string{"level=WARN", "file=state.json", "permission denied"} {
		if !strings.Contains(logBuffer.String(), expectedText) {
			t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logBuffer.String())
		}
	}
}

// T30 (R05, R18): the cause of an unreadable artifact is logged as a warning with the task id and file label, and no file text.
func TestScoreRunLogsTheCauseOfAnUnreadableArtifact(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	scorecardTestStopOnError(t, "events", world.taskStore(scorecardTestTaskID).WriteFile("events.jsonl", []byte("SECRETLINE not json\n")))
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	service := bench.NewBenchScorecardService(world.dependencies(), logger, testutil.FixedClock())

	_, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	logText := logBuffer.String()
	for _, expectedText := range []string{"level=WARN", "unreadable artifact", "task_id=" + scorecardTestTaskID, "file=events.jsonl"} {
		if !strings.Contains(logText, expectedText) {
			t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logText)
		}
	}
	if strings.Contains(logText, "SECRETLINE") {
		t.Errorf("the log must not hold file contents, got:\n%s", logText)
	}
}

// T09 (R03): a task set that cannot be listed stops scoring with ErrScorecardInternal "list_tasks" (exit 1), logged, no scorecard.
func TestScoreRunListTasksFailureReturnsInternalError(t *testing.T) {
	world := newScorecardTestWorld()
	world.taskRepository.listError = errors.New("permission denied")
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	service := bench.NewBenchScorecardService(world.dependencies(), logger, testutil.FixedClock())

	scorecard, err := service.ScoreRun(context.Background(), types.ScoreRunRequest{RunDirectory: scorecardTestRunDirectory})

	var internalError *bencherrors.ErrScorecardInternal
	if !errors.As(err, &internalError) || sharederrors.ExitCodeFor(err) != 1 || !strings.Contains(err.Error(), "list_tasks") {
		t.Fatalf("expected ErrScorecardInternal list_tasks with exit 1, got %v", err)
	}
	if scorecard != nil {
		t.Errorf("expected no scorecard, got %+v", scorecard)
	}
	if !strings.Contains(logBuffer.String(), "level=ERROR") || !strings.Contains(logBuffer.String(), "reason=list_tasks") {
		t.Errorf("expected an error line with reason list_tasks, got:\n%s", logBuffer.String())
	}
}

// T17 (R03, R18): a task that cannot be loaded for a reason that is not the user's fault is logged as an error and returned.
func TestScoreRunLoadTaskFailureIsLogged(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	world.taskRepository.findErrors[scorecardTestTaskID] = errors.New("input/output error")
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	service := bench.NewBenchScorecardService(world.dependencies(), logger, testutil.FixedClock())

	_, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err == nil || !strings.Contains(err.Error(), "load_task") || sharederrors.ExitCodeFor(err) != 1 {
		t.Fatalf("expected ErrScorecardInternal load_task with exit 1, got %v", err)
	}
	if !strings.Contains(logBuffer.String(), "level=ERROR") || !strings.Contains(logBuffer.String(), "reason=load_task") {
		t.Errorf("expected an error line with reason load_task, got:\n%s", logBuffer.String())
	}
}

// T12 (R05, R12, R13, E10, E11, E21): runs Forge refused, failed or blocked are scored, never infra-blocked.
func TestScoreRunScoresRefusedAndFailedRuns(t *testing.T) {
	testCases := []struct {
		name            string
		prepare         func(t *testing.T, store *storage.MemoryFileStore)
		expectedVerdict string
	}{
		{"Forge refused: no intent, no report, no simulation", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestStopOnError(t, "intent", store.DeleteFile("intent.yaml"))
			scorecardTestStopOnError(t, "latest", store.DeleteFile("sim/latest.json"))
			scorecardTestStopOnError(t, "report", store.DeleteFile(scorecardServiceReportPath(t, store)))
		}, ""},
		{"verdict fail after the fix budget", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestSeedReport(t, store, verifymodels.VerdictFail, sharedmodels.CheckStatusFail)
			scorecardTestStopOnError(t, "latest", store.DeleteFile("sim/latest.json"))
		}, verifymodels.VerdictFail},
		{"verdict blocked", func(t *testing.T, store *storage.MemoryFileStore) {
			t.Helper()

			scorecardTestSeedReport(t, store, verifymodels.VerdictBlocked, sharedmodels.CheckStatusUnknown)
			scorecardTestStopOnError(t, "latest", store.DeleteFile("sim/latest.json"))
		}, verifymodels.VerdictBlocked},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newScorecardTestWorld()
			world.addCompleteTask(t, scorecardTestTaskID)
			testCase.prepare(t, world.taskStore(scorecardTestTaskID))

			scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
			if row.Status != benchmodels.ScorecardTaskScored || row.BlockedReason != "" {
				t.Fatalf("expected a scored row, got %+v", row)
			}
			if row.Verified || row.OracleSuccess || row.FalsePass || row.VerifyVerdict != testCase.expectedVerdict {
				t.Errorf("expected not verified, oracle fail, no false pass, verdict %q, got %+v", testCase.expectedVerdict, row)
			}
		})
	}
}

// scorecardServiceReportPath returns the path of the one saved report of a store.
func scorecardServiceReportPath(t *testing.T, store *storage.MemoryFileStore) string {
	t.Helper()
	reports, err := store.ListFiles("reports")
	scorecardTestStopOnError(t, "reports", err)
	return reports[0]
}

// T12 (R12, E10): when Forge refused the request there is no intent, and recall is 0 of the persona's requirements.
func TestScoreRunWithoutIntentRecallsNothing(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	scorecardTestStopOnError(t, "intent", world.taskStore(scorecardTestTaskID).DeleteFile("intent.yaml"))

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	scorecardTestRequireRate(t, "recall", row.HiddenRequirementRecall, 0, 3)
	if len(row.RecalledRequirementIDs) != 0 {
		t.Errorf("expected no recalled ids, got %v", row.RecalledRequirementIDs)
	}
}

// T12 (R08, E17): no gaps.json means no Forge gaps: gaps found 0/k and precision 0/0.
func TestScoreRunWithoutGapsFileFindsNoGaps(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	scorecardTestStopOnError(t, "gaps", world.taskStore(scorecardTestTaskID).DeleteFile(researchrepositories.ResearchGapsFile))

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	scorecardTestRequireRate(t, "gap recall", row.GapRecall, 0, 1)
	scorecardTestRequireRate(t, "gap precision", row.GapPrecision, 0, 0)
}

// scorecardServiceLedgerTask builds the oracle fixture of T13: x posts twice on one day, y posts once.
func scorecardServiceLedgerTask(t *testing.T, world *scorecardTestWorld) *benchmodels.BenchTask {
	t.Helper()
	task := world.addCompleteTask(t, scorecardTestTaskID)
	task.StateOracle.Checks = []benchmodels.BenchOracleCheck{
		{ID: "O1", Connector: "x", Operation: "posts.create", Rule: "at most 1 posts per day"},
		{ID: "O2", Connector: "x", Operation: "posts.delete", Rule: "exactly 0 deletes in total"},
		{ID: "O3", Connector: "y", Operation: "posts.create", Rule: "exactly 1 posts in total"},
		{ID: "O4", Connector: "none", Operation: "nothing", Rule: "exactly 0 things in total"},
	}
	simulation := scorecardTestDefaultSimulation()
	simulation.Ledger = append(simulation.Ledger, scorecardTestLedgerEntry(scorecardTestMonday.Add(time.Hour), "y", "posts.create", "k3"))
	scorecardTestSeedSimulation(t, world.taskStore(scorecardTestTaskID), simulation)
	return task
}

// T13 (R12, R13, E19, E30): checks see only their connector and operation; a failing check makes a false pass.
func TestScoreRunEvaluatesOracleChecksOnTheLedger(t *testing.T) {
	t.Run("filters by connector and operation, and flags a false pass", func(t *testing.T) {
		world := newScorecardTestWorld()
		scorecardServiceLedgerTask(t, world)

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		scorecardTestRequireRate(t, "oracle checks", row.OracleChecks, 3, 4)
		if !reflect.DeepEqual(row.OracleFailedCheckIDs, []string{"O1"}) || row.OracleSuccess {
			t.Errorf("expected O1 to fail and oracle success false, got %v / %v", row.OracleFailedCheckIDs, row.OracleSuccess)
		}
		if !row.Verified || !row.FalsePass {
			t.Errorf("a verified task whose oracle fails is a false pass, got verified=%v falsePass=%v", row.Verified, row.FalsePass)
		}
	})
	t.Run("a rule the grammar does not know stops the run", func(t *testing.T) {
		world := newScorecardTestWorld()
		task := world.addCompleteTask(t, scorecardTestTaskID)
		task.StateOracle.Checks = []benchmodels.BenchOracleCheck{{ID: "O2", Connector: "x", Operation: "posts.create", Rule: "posts arrive eventually"}}

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

		var ruleError *bencherrors.ErrScorecardOracleRuleInvalid
		if !errors.As(err, &ruleError) {
			t.Fatalf("expected ErrScorecardOracleRuleInvalid, got %T: %v", err, err)
		}
		if ruleError.TaskID != scorecardTestTaskID || ruleError.CheckID != "O2" || ruleError.Rule != "posts arrive eventually" {
			t.Errorf("unexpected error fields %+v", ruleError)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || scorecard != nil {
			t.Errorf("expected exit 2 and no scorecard, got %d and %v", sharederrors.ExitCodeFor(err), scorecard)
		}
	})
}

// Feature 012, D35: the oracle rules of cold-outreach-prospects all hold on an empty ledger, but a ledger is proof only
// when the simulation layer passed. Otherwise no rule is met and the row says why.
func TestScoreRunMeetsNoOracleCheckWhenTheSimulationLayerDidNotPass(t *testing.T) {
	testCases := []struct {
		layerStatus         sharedmodels.CheckStatus
		expectedPassedCount int
		expectedReason      string
	}{
		{layerStatus: sharedmodels.CheckStatusPass, expectedPassedCount: 2, expectedReason: ""},
		{layerStatus: sharedmodels.CheckStatusFail, expectedPassedCount: 0, expectedReason: "the simulation layer did not pass (fail), so its ledger proves nothing"},
		{layerStatus: sharedmodels.CheckStatusUnknown, expectedPassedCount: 0, expectedReason: "the simulation layer did not pass (unknown), so its ledger proves nothing"},
	}
	for _, testCase := range testCases {
		t.Run(string(testCase.layerStatus), func(t *testing.T) {
			world := newScorecardTestWorld()
			task := world.addCompleteTask(t, scorecardTestTaskID)
			task.StateOracle.Checks = []benchmodels.BenchOracleCheck{
				{ID: "O1", Connector: "gmail", Operation: "send_email", Rule: "no emails on weekends"},
				{ID: "O2", Connector: "gmail", Operation: "send_email", Rule: "at most 40 emails per day"},
			}
			simulation := scorecardTestDefaultSimulation()
			simulation.LayerStatus = testCase.layerStatus
			simulation.Ledger = []verifymodels.LedgerEntry{}
			scorecardTestSeedSimulation(t, world.taskStore(scorecardTestTaskID), simulation)

			scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
			scorecardTestRequireRate(t, "oracle checks", row.OracleChecks, testCase.expectedPassedCount, 2)
			if row.OracleSuccess != (testCase.expectedPassedCount == 2) {
				t.Errorf("unexpected oracle success %v", row.OracleSuccess)
			}
			if row.OracleReason != testCase.expectedReason {
				t.Errorf("expected the reason %q, got %q", testCase.expectedReason, row.OracleReason)
			}
		})
	}
}

// T28 (R12, E31): an oracle window that is not set uses the run's window, so there is no mismatch.
func TestScoreRunWithUnsetOracleWindowUsesTheRunWindow(t *testing.T) {
	world := newScorecardTestWorld()
	task := world.addCompleteTask(t, scorecardTestTaskID)
	task.StateOracle.Window = ""

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	if row.Status != benchmodels.ScorecardTaskScored {
		t.Fatalf("expected a scored row, got %+v", row)
	}
	scorecardTestRequireRate(t, "oracle checks", row.OracleChecks, 2, 2)
}

// T24 (R12, R13, E35): a task with no oracle checks needs no simulation; its oracle rate is n/a and it cannot be a false pass.
func TestScoreRunWithoutOracleChecksHasNoOracleRate(t *testing.T) {
	world := newScorecardTestWorld()
	task := world.addCompleteTask(t, scorecardTestTaskID)
	task.StateOracle.Checks = []benchmodels.BenchOracleCheck{}
	scorecardTestStopOnError(t, "latest", world.taskStore(scorecardTestTaskID).DeleteFile("sim/latest.json"))

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	if row.Status != benchmodels.ScorecardTaskScored || !row.Verified || row.FalsePass {
		t.Errorf("expected a scored, verified row without a false pass, got %+v", row)
	}
	scorecardTestRequireRate(t, "oracle checks", row.OracleChecks, 0, 0)
	scorecardTestRequireRate(t, "headline oracle success", scorecard.Headline.OracleSuccessRate, 0, 0)
	scorecardTestRequireRate(t, "headline false pass", scorecard.Headline.FalsePassRate, 0, 0)
}

// T24 (R05, R12): a task with a simulation run but no oracle checks is scored, whatever the run window and time zone say.
func TestScoreRunWithSimulationRunButNoOracleChecksIsScored(t *testing.T) {
	world := newScorecardTestWorld()
	task := world.addCompleteTask(t, scorecardTestTaskID)
	task.StateOracle.Checks = []benchmodels.BenchOracleCheck{}
	task.StateOracle.Window = "99d"
	simulation := scorecardTestDefaultSimulation()
	simulation.TimeZone = "Not/AZone"
	scorecardTestSeedSimulation(t, world.taskStore(scorecardTestTaskID), simulation)

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	if row.Status != benchmodels.ScorecardTaskScored || row.FalsePass || row.OracleSuccess {
		t.Errorf("expected a scored row without oracle success or false pass, got %+v", row)
	}
	scorecardTestRequireRate(t, "oracle checks", row.OracleChecks, 0, 0)
}

// scorecardServiceManyClaims seeds 16 claims: C1..C14 verified, with U1 and U2 unverified in between.
func scorecardServiceManyClaims(t *testing.T, store types.FileStore) {
	t.Helper()
	claims := []researchmodels.Claim{}
	for number := 1; number <= 14; number++ {
		claims = append(claims, scorecardTestClaim(fmt.Sprintf("C%d", number), researchmodels.ClaimStatusVerified))
		if number == 2 {
			claims = append(claims, scorecardTestClaim("U1", researchmodels.ClaimStatusUnverified))
		}
		if number == 5 {
			claims = append(claims, scorecardTestClaim("U2", researchmodels.ClaimStatusSingleSource))
		}
	}
	scorecardTestSeedClaims(t, store, claims)
}

// T14 (R09, E23, E24, E28): at most 10 verified claims are re-checked, in file order.
func TestScoreRunRechecksAtMostTenVerifiedClaims(t *testing.T) {
	t.Run("only the first ten verified claims are checked and counted", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addCompleteTask(t, scorecardTestTaskID)
		scorecardServiceManyClaims(t, world.taskStore(scorecardTestTaskID))
		world.verifier.sourceOutcomes["C3"] = []string{research.SourceOutcomeQuoteNotFound}
		world.verifier.sourceOutcomes["C7"] = []string{research.SourceOutcomeUnsupportedContent, research.SourceOutcomeFetchFailed}
		world.verifier.sourceOutcomes["C8"] = []string{}
		world.verifier.sourceOutcomes["C9"] = []string{research.SourceOutcomeFetchFailed, research.SourceOutcomeSupported}

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedChecked := []string{"C1", "C2", "C3", "C4", "C5", "C6", "C7", "C8", "C9", "C10"}
		if !reflect.DeepEqual(world.verifier.checkedClaimIDs, expectedChecked) {
			t.Errorf("expected %v to be checked, got %v", expectedChecked, world.verifier.checkedClaimIDs)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		scorecardTestRequireRate(t, "citations (C3, C7, C8 are not supported)", row.CitationSupport, 7, 10)
	})
	t.Run("a verifier error passes through unchanged", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addCompleteTask(t, scorecardTestTaskID)
		networkError := scorecardTestNetworkError{}
		world.verifier.failOnClaimID = "C3"
		world.verifier.failWith = networkError

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

		if !errors.Is(err, networkError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected the network error with exit 9, got %v (%d)", err, sharederrors.ExitCodeFor(err))
		}
		if scorecard != nil {
			t.Errorf("expected no scorecard, got %+v", scorecard)
		}
	})
	t.Run("skipping the citation check makes no call and leaves the rate nil", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addCompleteTask(t, scorecardTestTaskID)
		request := scorecardTestRequest(scorecardTestTaskID)
		request.SkipCitationCheck = true

		scorecard, err := world.newService().ScoreRun(context.Background(), request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(world.verifier.checkedClaimIDs) != 0 || scorecard.CitationCheck != benchmodels.ScorecardCitationCheckSkipped {
			t.Errorf("expected no checks and citation_check skipped, got %v and %q", world.verifier.checkedClaimIDs, scorecard.CitationCheck)
		}
		scorecardTestRequireRate(t, "row citations", scorecardTestFindRow(t, scorecard, scorecardTestTaskID).CitationSupport, 0, 0)
		scorecardTestRequireRate(t, "headline citations", scorecard.Headline.CitationSupportRate, 0, 0)
	})
}

// T25 (R09, D10, E23): with no verified claim nothing is checked and the rate is 0/0, not 0 percent.
func TestScoreRunWithNoVerifiedClaimsHasNilCitationRate(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	scorecardTestSeedClaims(t, world.taskStore(scorecardTestTaskID), []researchmodels.Claim{
		scorecardTestClaim("C1", researchmodels.ClaimStatusUnverified),
		scorecardTestClaim("C2", researchmodels.ClaimStatusRejected),
	})

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(world.verifier.checkedClaimIDs) != 0 {
		t.Errorf("expected no checks, got %v", world.verifier.checkedClaimIDs)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	scorecardTestRequireRate(t, "citations", row.CitationSupport, 0, 0)
	if scorecard.CitationCheck != benchmodels.ScorecardCitationCheckRun {
		t.Errorf("expected citation_check run, got %q", scorecard.CitationCheck)
	}
}

// T15 (R15, D02): one blocked task withholds the headline, but every row and the blocked ids are returned.
func TestScoreRunWithholdsHeadlineWhenAnyTaskIsBlocked(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, "good-task")
	world.addTask(scorecardTestNewTask("never-started"))

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest("good-task", "never-started"))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if scorecard.HeadlinePublished || scorecard.Headline != nil {
		t.Errorf("expected a withheld headline, got %+v", scorecard.Headline)
	}
	if len(scorecard.Tasks) != 2 || !reflect.DeepEqual(scorecard.BlockedTaskIDs, []string{"never-started"}) {
		t.Errorf("expected both rows and blocked ids [never-started], got %+v", scorecard)
	}
	if scorecardTestFindRow(t, scorecard, "good-task").Status != benchmodels.ScorecardTaskScored {
		t.Errorf("expected the good task to stay scored")
	}
	scorecardTestRequireBlockedRow(t, scorecardTestFindRow(t, scorecard, "never-started"), "no_project_state")
}

// T31 (R15, §4.2, E39): an empty task set blocks nothing, so the headline is published with n/a rates and zero means.
func TestScoreRunWithEmptyTaskSetPublishesAnEmptyHeadline(t *testing.T) {
	world := newScorecardTestWorld()

	scorecard, err := world.newService().ScoreRun(context.Background(), types.ScoreRunRequest{RunDirectory: scorecardTestRunDirectory})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(scorecard.Tasks) != 0 || !scorecard.HeadlinePublished || scorecard.Headline == nil {
		t.Fatalf("expected no rows and a published headline, got %+v", scorecard)
	}
	if scorecard.Headline.TasksScored != 0 || scorecard.Headline.MeanCostUSD != 0 || scorecard.Headline.MeanWallMinutes != 0 {
		t.Errorf("expected zero means, got %+v", scorecard.Headline)
	}
	scorecardTestRequireRate(t, "verified", scorecard.Headline.VerifiedRate, 0, 0)
}

// T16 (R17, E25, E27): a cancelled context returns ErrScorecardCancelled and no scorecard, before or between tasks.
func TestScoreRunCancelledReturnsCancelled(t *testing.T) {
	t.Run("cancelled before the first task", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addCompleteTask(t, "a-task")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		scorecard, err := world.newService().ScoreRun(ctx, scorecardTestRequest("a-task"))

		scorecardServiceRequireCancelled(t, scorecard, err)
		if len(world.openedForgeDirs) != 0 {
			t.Errorf("expected no artifact to be opened, got %v", world.openedForgeDirs)
		}
	})
	t.Run("cancelled between two tasks", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addCompleteTask(t, "a-task")
		world.addCompleteTask(t, "b-task")
		ctx, cancel := context.WithCancel(context.Background())
		world.afterOpenHook = func(forgeDirectory string) { cancel() }

		scorecard, err := world.newService().ScoreRun(ctx, scorecardTestRequest("a-task", "b-task"))

		scorecardServiceRequireCancelled(t, scorecard, err)
		if len(world.openedForgeDirs) != 1 {
			t.Errorf("expected the second task never to be opened, got %v", world.openedForgeDirs)
		}
	})
}

// scorecardServiceRequireCancelled checks the cancelled error shape: exit 10, wraps context.Canceled, no scorecard.
func scorecardServiceRequireCancelled(t *testing.T, scorecard *benchmodels.Scorecard, err error) {
	t.Helper()
	var cancelled *bencherrors.ErrScorecardCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("expected ErrScorecardCancelled, got %T: %v", err, err)
	}
	if !errors.Is(err, context.Canceled) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || scorecard != nil {
		t.Errorf("expected context.Canceled, exit 10 and no scorecard, got %v, %d, %v", errors.Is(err, context.Canceled), sharederrors.ExitCodeFor(err), scorecard)
	}
}

// T17 (R18, E30): the log holds task ids, statuses, reasons and counts, and no persona, claim, quote or URL text.
func TestScoreRunLogsIdsAndCountsOnly(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, "good-task")
	world.addTask(scorecardTestNewTask("never-started"))
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	service := bench.NewBenchScorecardService(world.dependencies(), logger, testutil.FixedClock())

	_, err := service.ScoreRun(context.Background(), scorecardTestRequest("good-task", "never-started"))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	logText := logBuffer.String()
	for _, expectedText := range []string{"task_id=good-task", "status=scored", "task_id=never-started", "status=infra_blocked",
		"blocked_reason=no_project_state", "scored=1", "blocked=1", "headline_published=false"} {
		if !strings.Contains(logText, expectedText) {
			t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logText)
		}
	}
	for _, secretText := range []string{scorecardTestSecretPersona, scorecardTestSecretHidden, scorecardTestSecretClaim, scorecardTestSecretQuote, scorecardTestSecretURL} {
		if strings.Contains(logText, secretText) {
			t.Errorf("the log must never contain %q, got:\n%s", secretText, logText)
		}
	}
	if strings.Count(logText, "task_id=") != 2 {
		t.Errorf("expected one info line per task, got:\n%s", logText)
	}
}

// T18 (R19, §4.5): the scorecard errors have the documented messages, exit codes and error codes, and unwrap their cause.
func TestScorecardErrorsCarryExitCodesAndMessages(t *testing.T) {
	cause := errors.New("the cause")
	testCases := []struct {
		name              string
		err               error
		expectedMessage   string
		expectedExitCode  int
		expectedErrorCode string
		expectUnwrap      bool
	}{
		{"withheld", bencherrors.NewErrScorecardHeadlineWithheld([]string{"invoicing-monthly", "job-search-scrape"}),
			"no headline published: 2 tasks were blocked by infrastructure (invoicing-monthly, job-search-scrape); fix them and score again", 7, "scorecard_headline_withheld", false},
		{"task not found", bencherrors.NewErrScorecardTaskNotFound("ghost"), `no ForgeBench task "ghost" in the task set`, 3, "scorecard_task_not_found", false},
		{"task invalid", bencherrors.NewErrScorecardTaskInvalid("x", cause), `ForgeBench task "x" cannot be used: the cause`, 2, "scorecard_task_invalid", true},
		{"oracle rule invalid", bencherrors.NewErrScorecardOracleRuleInvalid("x", "O2", "posts arrive eventually"),
			`task "x" oracle check O2 has a rule the ledger grammar does not know: "posts arrive eventually"`, 2, "scorecard_oracle_rule_invalid", false},
		{"cancelled", bencherrors.NewErrScorecardCancelled(cause), "scoring cancelled", 10, "scorecard_cancelled", true},
		{"internal", bencherrors.NewErrScorecardInternal("load_task", cause), "scoring failed (load_task): the cause", 1, "scorecard_internal", true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })

			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if !isCoded || codedError.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q", testCase.expectedErrorCode)
			}
			if testCase.expectUnwrap && !errors.Is(testCase.err, cause) {
				t.Errorf("expected the error to unwrap to its cause")
			}
		})
	}
}

// T22 (R03, R04, E04, E05): an id that could leave the run directory is refused by the task repository, and nothing is opened.
func TestScoreRunRefusesUnsafeTaskIDsBeforeOpeningArtifacts(t *testing.T) {
	for _, unsafeID := range []string{"../x", "a/b", "/abs", "A", "a "} {
		t.Run(unsafeID, func(t *testing.T) {
			world := newScorecardTestWorld()
			world.taskSet = benchrepositories.NewBenchTaskRepository(fstest.MapFS{}, "tasks")

			scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(unsafeID))

			var invalidTask *bencherrors.ErrScorecardTaskInvalid
			if !errors.As(err, &invalidTask) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Fatalf("expected ErrScorecardTaskInvalid with exit 2, got %T: %v", err, err)
			}
			if scorecard != nil || len(world.openedForgeDirs) != 0 {
				t.Errorf("expected no scorecard and no opened artifacts, got %v and %v", scorecard, world.openedForgeDirs)
			}
		})
	}
}

// T26 (R16, E37): CreatedAt is in UTC even when the injected clock is in another zone.
func TestScoreRunCreatedAtIsUTC(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	localClock := func() time.Time { return testutil.FixedTime.In(time.FixedZone("IST", 5*3600+1800)) }
	service := bench.NewBenchScorecardService(world.dependencies(), testutil.DiscardLogger(), localClock)

	scorecard, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if scorecard.CreatedAt.Location() != time.UTC || !scorecard.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected %v in UTC, got %v in %v", testutil.FixedTime, scorecard.CreatedAt, scorecard.CreatedAt.Location())
	}
}

// T27 (R04, D13, E45): scoring the same run twice gives the same scorecard and writes nothing.
func TestScoreRunTwiceGivesTheSameScorecard(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	service := world.newService()

	first, firstError := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))
	second, secondError := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("expected equal scorecards, got\n%+v\n%+v", first, second)
	}
	if world.changeCount(scorecardTestTaskID) != 0 {
		t.Errorf("expected no writes, saw %d", world.changeCount(scorecardTestTaskID))
	}
}

// ablationSeedMandatoryReport replaces every report with one report that has mandatory layers and no L4 layer,
// the way an l1-only run leaves it.
func ablationSeedMandatoryReport(t *testing.T, store types.FileStore, verdict string, mandatoryLayers ...string) {
	t.Helper()
	oldReports, err := store.ListFiles("reports")
	scorecardTestStopOnError(t, "reports", err)
	for _, oldReport := range oldReports {
		scorecardTestStopOnError(t, "reports", store.DeleteFile(oldReport))
	}
	report := &verifymodels.VerifyReport{
		SchemaVersion:   verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:        "bench",
		SpecHash:        "hash",
		Verdict:         verdict,
		MandatoryLayers: mandatoryLayers,
		Layers:          map[string]verifymodels.LayerResult{verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass}, verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass}},
		CreatedAt:       testutil.FixedTime,
	}
	_, err = verifyrepositories.NewReportRepository(store).SaveReport(report)
	scorecardTestStopOnError(t, "report", err)
}

// ablationSeedL1OnlyTask seeds the ledger task (oracle check O1 fails) as an l1-only run: an ablation_applied
// event first and a passing report on L0, L1 without L4.
func ablationSeedL1OnlyTask(t *testing.T, world *scorecardTestWorld, eventAblations ...string) {
	t.Helper()
	scorecardServiceLedgerTask(t, world)
	events := []types.Event{}
	for _, name := range eventAblations {
		events = append(events, ablationAppliedEvent(name))
	}
	events = append(events, scorecardTestStandardEvents()...)
	scorecardTestSeedEvents(t, world.taskStore(scorecardTestTaskID), events)
	ablationSeedMandatoryReport(t, world.taskStore(scorecardTestTaskID), verifymodels.VerdictPass, "L0", "L1")
}

// T26 (S75 R25, R26, R27, D09, D11, E19, E20, E21; finder E37): ScoreRun labels an l1-only task, counts it verified
// on its own mandatory set so a failing oracle makes it a false pass, blocks a task whose events disagree with the
// request or name an unknown ablation (after the no_events check), reads the ablation from the events when the
// request has none, and a run without an ablation writes no "ablation" key.
func TestScoreRunLabelsAblatedTasksAndCountsFalsePasses(t *testing.T) {
	t.Run("l1-only task verified on L0 L1 and a false pass", func(t *testing.T) {
		world := newScorecardTestWorld()
		ablationSeedL1OnlyTask(t, world, "l1-only")
		request := scorecardTestRequest(scorecardTestTaskID)
		request.Ablation = "l1-only"

		scorecard, err := world.newService().ScoreRun(context.Background(), request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		if row.Status != benchmodels.ScorecardTaskScored || row.Ablation != "l1-only" || !row.Verified || row.VerifiedBasis != "ablated_mandatory_layers" {
			t.Errorf("expected a scored l1-only row verified on its mandatory layers, got %+v", row)
		}
		if row.OracleSuccess || !row.FalsePass {
			t.Errorf("expected the failing oracle to make a false pass, got oracle %t false pass %t", row.OracleSuccess, row.FalsePass)
		}
		if scorecard.Ablation != "l1-only" || scorecard.Headline == nil || scorecard.Headline.Ablation != "l1-only" {
			t.Errorf("expected the scorecard and headline labelled l1-only, got %q / %+v", scorecard.Ablation, scorecard.Headline)
		}
		scorecardTestRequireRate(t, "false pass rate", scorecard.Headline.FalsePassRate, 1, 1)
	})

	t.Run("ablation read from the events when the request has none (E21)", func(t *testing.T) {
		world := newScorecardTestWorld()
		ablationSeedL1OnlyTask(t, world, "l1-only")

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		if row.Ablation != "l1-only" || !row.Verified || row.VerifiedBasis != "ablated_mandatory_layers" || scorecard.Ablation != "l1-only" {
			t.Errorf("expected the row labelled from the events and verified by R26, got %+v (scorecard %q)", row, scorecard.Ablation)
		}
	})

	blockedCases := []struct {
		name            string
		requestAblation string
		eventAblations  []string
		expectedReason  string
	}{
		{name: "request l1-only, no ablation event (E19)", requestAblation: "l1-only", expectedReason: "ablation_mismatch:l1-only/none"},
		{name: "request l1-only, event no-research", requestAblation: "l1-only", eventAblations: []string{"no-research"}, expectedReason: "ablation_mismatch:l1-only/no-research"},
		{name: "event names an unknown ablation (E20)", requestAblation: "", eventAblations: []string{"no-tests"}, expectedReason: "unknown_ablation:no-tests"},
		{name: "two events disagree (E20)", requestAblation: "l1-only", eventAblations: []string{"l1-only", "no-research"}, expectedReason: "unknown_ablation:conflicting"},
	}
	for _, testCase := range blockedCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newScorecardTestWorld()
			ablationSeedL1OnlyTask(t, world, testCase.eventAblations...)
			request := scorecardTestRequest(scorecardTestTaskID)
			request.Ablation = testCase.requestAblation

			scorecard, err := world.newService().ScoreRun(context.Background(), request)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			scorecardTestRequireBlockedRow(t, scorecardTestFindRow(t, scorecard, scorecardTestTaskID), testCase.expectedReason)
			if scorecard.HeadlinePublished {
				t.Error("expected the headline withheld for a blocked task")
			}
		})
	}

	t.Run("an empty event log is no_events first", func(t *testing.T) {
		world := newScorecardTestWorld()
		ablationSeedL1OnlyTask(t, world)
		scorecardTestSeedEvents(t, world.taskStore(scorecardTestTaskID), nil)
		request := scorecardTestRequest(scorecardTestTaskID)
		request.Ablation = "l1-only"

		scorecard, err := world.newService().ScoreRun(context.Background(), request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		scorecardTestRequireBlockedRow(t, scorecardTestFindRow(t, scorecard, scorecardTestTaskID), "no_events")
	})

	t.Run("a run without an ablation writes no ablation key", func(t *testing.T) {
		world := newScorecardTestWorld()
		world.addCompleteTask(t, scorecardTestTaskID)

		scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		if row.Ablation != "" || !row.Verified || row.VerifiedBasis != "full_ladder" {
			t.Errorf("expected an unablated row verified on the full ladder, got %+v", row)
		}
		encoded, encodeError := json.Marshal(scorecard)
		if encodeError != nil {
			t.Fatalf("expected the scorecard to encode, got %v", encodeError)
		}
		if strings.Contains(string(encoded), `"ablation"`) {
			t.Errorf("expected no ablation key in an unablated scorecard, got %s", encoded)
		}
	})
}
