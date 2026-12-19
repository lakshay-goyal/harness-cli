package benchcommands_test

import (
	"bytes"
	"context"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	benchcommands "harness_cli/internal/cli/benchcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// benchRunCommandRunID is the run id of the §4.2 example run.
const benchRunCommandRunID = "run-20261128T090000-0a1b2c"

// benchRunCommandFakeService records the options of every RunBench call and returns a canned run and error.
type benchRunCommandFakeService struct {
	run        *benchmodels.BenchRun
	err        error
	runOptions []benchmodels.BenchRunOptions
	otherCalls int
}

// LoadBenchTasks is not called by the command; it is counted so a test can say so.
func (service *benchRunCommandFakeService) LoadBenchTasks(tasksDirectory string, filter string) ([]benchmodels.BenchTask, error) {
	service.otherCalls++
	return nil, nil
}

// RunBench records the options and returns the canned run and error.
func (service *benchRunCommandFakeService) RunBench(ctx context.Context, options benchmodels.BenchRunOptions) (*benchmodels.BenchRun, error) {
	service.runOptions = append(service.runOptions, options)
	return service.run, service.err
}

// RunTasks is not called by the command; it is counted so a test can say so.
func (service *benchRunCommandFakeService) RunTasks(ctx context.Context, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
	service.otherCalls++
	return service.run, service.err
}

// benchRunCommandFakeProcessRunner finds no binary and never runs one; the guard tests stop before both.
type benchRunCommandFakeProcessRunner struct{}

// LookPath always fails with exec's not-found error.
func (benchRunCommandFakeProcessRunner) LookPath(program string) (string, error) {
	return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
}

// Run always fails: the command tests never start a child.
func (benchRunCommandFakeProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	return types.ProcessResult{}, exec.ErrNotFound
}

// benchRunCommandOpenCredentials opens a fresh in-memory credentials store; the command tests start no child.
func benchRunCommandOpenCredentials(absoluteForgeDirectory string) types.CredentialsRepository {
	return sharedrepositories.NewCredentialsRepository(storage.NewMemoryFileStore())
}

// benchRunCommandRealService builds the real runner on a memory store, with no tasks and a binary that is missing.
func benchRunCommandRealService() types.BenchRunnerService {
	emptyTasks := benchrepositories.NewBenchTaskRepository(fstest.MapFS{}, ".")
	dependencies := types.BenchRunnerDependencies{
		ProcessRunner:          benchRunCommandFakeProcessRunner{},
		BenchRunRepository:     benchrepositories.NewBenchRunRepository(storage.NewMemoryFileStore()),
		EmbeddedTaskRepository: emptyTasks,
		OpenTaskDirectory:      benchRunCommandOpenNoTasks,
		LoginService:           testutil.LoggedInLoginService(),
		OpenTaskCredentials:    benchRunCommandOpenCredentials,
		Logger:                 testutil.DiscardLogger(),
		Clock:                  testutil.FixedClock(),
		RandomSource:           bytes.NewReader([]byte{0x0a, 0x1b, 0x2c}),
	}
	settings := types.BenchRunnerSettings{
		ProjectDirectory: "/work/bench project",
		ForgeDirectory:   "/work/bench project/.forge",
		ForgeBinaryPath:  "/opt/forge/bin/forge",
		BaseEnvironment:  []string{"PATH=/usr/bin"},
	}
	return bench.NewBenchRunnerService(dependencies, settings)
}

// benchRunCommandOpenNoTasks returns a task repository with no tasks for any folder.
func benchRunCommandOpenNoTasks(absoluteDirectory string) types.BenchTaskRepository {
	return benchrepositories.NewBenchTaskRepository(fstest.MapFS{}, ".")
}

// benchRunCommandExampleRun is the §4.2 example: one completed task and one that timed out.
func benchRunCommandExampleRun() *benchmodels.BenchRun {
	finishedAt := testutil.FixedTime.Add(1805 * time.Second)
	return &benchmodels.BenchRun{
		SchemaVersion:   benchmodels.CurrentBenchRunSchemaVersion,
		RunID:           benchRunCommandRunID,
		Status:          benchmodels.BenchRunStatusIncomplete,
		OutputDirectory: ".forge-bench",
		StartedAt:       testutil.FixedTime,
		FinishedAt:      &finishedAt,
		Tasks: []benchmodels.BenchTaskRun{
			{TaskID: "job-search-agent", Status: benchmodels.BenchTaskStatusCompleted, ExitCode: 8, WallSeconds: 250},
			{TaskID: "social-weekly-post", Status: benchmodels.BenchTaskStatusErrorInfra, InfraReason: benchmodels.BenchInfraReasonTimeout, ExitCode: -1, WallSeconds: 1800},
		},
		Counts: benchmodels.BenchRunCounts{Completed: 1, ErrorInfra: 1},
	}
}

// benchRunCommandExpectedSummary is the §4.8 summary of the example run, with runs of spaces made single.
var benchRunCommandExpectedSummary = []string{
	"Bench run " + benchRunCommandRunID + ": 2 tasks · 1 completed · 1 error_infra · 0 cancelled",
	"job-search-agent completed exit 8 250s",
	"social-weekly-post error_infra timeout 1800s",
	"Results: .forge-bench/runs/" + benchRunCommandRunID + "/run.json",
}

// benchRunCommandNormalisedLines splits stdout into lines and makes every run of spaces a single space.
func benchRunCommandNormalisedLines(stdout string) []string {
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		lines = append(lines, strings.Join(strings.Fields(line), " "))
	}
	return lines
}

// T26 (R26; §4.8, finder E43): forge bench run passes the flag defaults and every given flag to RunBench, and prints
// the §4.8 summary with the task ids padded to the longest id.
func TestBenchRunCommandPrintsSummaryAndPassesFlags(t *testing.T) {
	t.Run("defaults and summary", func(t *testing.T) {
		benchRunnerService := &benchRunCommandFakeService{run: benchRunCommandExampleRun()}
		benchRunnerService.run.Status = benchmodels.BenchRunStatusIncomplete

		result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunnerService), "", "run")

		expectedOptions := []benchmodels.BenchRunOptions{{
			TasksDirectory: "", Filter: "", OutputDirectory: ".forge-bench", Parallelism: 2,
			TaskTimeout: 30 * time.Minute, BinaryPath: "", Label: "", Repetitions: 1,
		}}
		if !reflect.DeepEqual(benchRunnerService.runOptions, expectedOptions) {
			t.Errorf("expected the default options %+v, got %+v", expectedOptions, benchRunnerService.runOptions)
		}
		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected exit 0 for a run returned without error, got %d (%q)", result.ExitCode, result.Stderr)
		}
		if lines := benchRunCommandNormalisedLines(result.Stdout); !reflect.DeepEqual(lines, benchRunCommandExpectedSummary) {
			t.Errorf("expected the summary\n%q\ngot\n%q", benchRunCommandExpectedSummary, lines)
		}
		rawLines := strings.Split(result.Stdout, "\n")
		if len(rawLines) < 3 || !strings.HasPrefix(rawLines[1], "  job-search-agent ") {
			t.Fatalf("expected indented task rows, got %q", result.Stdout)
		}
		if strings.Index(rawLines[1], "completed") != strings.Index(rawLines[2], "error_infra") {
			t.Errorf("expected the status column aligned after the longest id, got\n%s\n%s", rawLines[1], rawLines[2])
		}
	})

	t.Run("every flag", func(t *testing.T) {
		benchRunnerService := &benchRunCommandFakeService{run: benchRunCommandExampleRun()}

		result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunnerService), "", "run",
			"--tasks", "my-tasks", "--filter", "job_search,social-weekly-post", "--out", "results/bench",
			"--parallel", "4", "--task-timeout", "45m", "--binary", "./forge-old", "--label", "baseline",
			"--repetitions", "3", "--models", "a,b", "--max-cost", "2.5")
		maxCost := 2.5
		expectedOptions := []benchmodels.BenchRunOptions{{
			TasksDirectory: "my-tasks", Filter: "job_search,social-weekly-post", OutputDirectory: "results/bench", Parallelism: 4,
			TaskTimeout: 45 * time.Minute, BinaryPath: "./forge-old", Label: "baseline", Repetitions: 3, Models: "a,b", MaxCostUSD: &maxCost,
		}}
		if result.ExitCode != sharederrors.ExitCodeSuccess || !reflect.DeepEqual(benchRunnerService.runOptions, expectedOptions) {
			t.Errorf("expected %+v passed on, got %+v (exit %d, %q)", expectedOptions, benchRunnerService.runOptions, result.ExitCode, result.Stderr)
		}
		if benchRunnerService.otherCalls != 0 {
			t.Errorf("expected only RunBench called, got %d other calls", benchRunnerService.otherCalls)
		}
	})
}

// T27 (R24, R26; E24, E27, finder E43): a run returned with an error is summarised on stdout, then Execute prints the
// error once on stderr with its exit code (9 infra, 10 cancelled); an error without a run prints no summary.
func TestBenchRunCommandPrintsSummaryBeforeInfraError(t *testing.T) {
	summaryPath := ".forge-bench/runs/" + benchRunCommandRunID + "/run.json"
	cancelledRun := benchRunCommandExampleRun()
	cancelledRun.Status = benchmodels.BenchRunStatusCancelled
	cancelledRun.Tasks[1] = benchmodels.BenchTaskRun{TaskID: "social-weekly-post", Status: benchmodels.BenchTaskStatusCancelled, ExitCode: -1}
	cancelledRun.Counts = benchmodels.BenchRunCounts{Completed: 1, Cancelled: 1}
	testCases := []struct {
		name             string
		run              *benchmodels.BenchRun
		err              error
		expectedExitCode int
		expectedMessage  string
		expectSummary    bool
		expectedTaskLine string // "" = do not check a task line; runs of spaces are made single
	}{
		{
			name:             "infra failure",
			run:              benchRunCommandExampleRun(),
			err:              &bencherrors.ErrBenchTasksInfraFailed{RunID: benchRunCommandRunID, FailedCount: 1, SummaryPath: summaryPath},
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable,
			expectedMessage:  "1 bench task(s) hit an infrastructure error; see " + summaryPath,
			expectSummary:    true,
		},
		{
			name:             "cancelled",
			run:              cancelledRun,
			err:              &bencherrors.ErrBenchRunCancelled{RunID: benchRunCommandRunID, SummaryPath: summaryPath},
			expectedExitCode: sharederrors.ExitCodeCancelled,
			expectedMessage:  "bench run " + benchRunCommandRunID + " was cancelled; see " + summaryPath,
			expectSummary:    true,
			expectedTaskLine: "social-weekly-post cancelled - 0s",
		},
		{
			name:             "no run",
			run:              nil,
			err:              &bencherrors.ErrNoBenchTasks{Filter: "nothing-matches", Source: "embedded tasks"},
			expectedExitCode: sharederrors.ExitCodeNotFound,
			expectedMessage:  `no bench task in embedded tasks matches filter "nothing-matches"`,
			expectSummary:    false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			benchRunnerService := &benchRunCommandFakeService{run: testCase.run, err: testCase.err}

			result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunnerService), "", "run")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
			}
			if result.Stderr != "Error: "+testCase.expectedMessage+"\n" {
				t.Errorf("expected the error printed once, got %q", result.Stderr)
			}
			if testCase.expectSummary && !strings.HasPrefix(result.Stdout, "Bench run "+benchRunCommandRunID+": 2 tasks") {
				t.Errorf("expected the summary on stdout, got %q", result.Stdout)
			}
			if !testCase.expectSummary && result.Stdout != "" {
				t.Errorf("expected no summary without a run, got %q", result.Stdout)
			}
			if testCase.expectedTaskLine != "" && !strings.Contains(strings.Join(benchRunCommandNormalisedLines(result.Stdout), "\n"), testCase.expectedTaskLine) {
				t.Errorf("expected the task line %q, got %q", testCase.expectedTaskLine, result.Stdout)
			}
		})
	}
}

// T28 (R01, R26; E01, E02, E03, E37, finder E42): option values the service refuses exit 2 with no summary; values
// Cobra cannot parse exit 1 and extra arguments exit 2, both without calling the service.
func TestBenchRunCommandWithBadFlagsExits(t *testing.T) {
	serviceGuardCases := []struct {
		name          string
		arguments     []string
		expectedField string
	}{
		{name: "parallel 0", arguments: []string{"run", "--parallel", "0"}, expectedField: "parallel"},
		{name: "parallel -1", arguments: []string{"run", "--parallel", "-1"}, expectedField: "parallel"},
		{name: "parallel 9", arguments: []string{"run", "--parallel", "9"}, expectedField: "parallel"},
		{name: "task timeout 0", arguments: []string{"run", "--task-timeout", "0"}, expectedField: "task-timeout"},
		{name: "task timeout -5m", arguments: []string{"run", "--task-timeout", "-5m"}, expectedField: "task-timeout"},
		{name: "out absolute", arguments: []string{"run", "--out", "/tmp/bench"}, expectedField: "out"},
	}
	for _, testCase := range serviceGuardCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunCommandRealService()), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%q)", result.ExitCode, result.Stderr)
			}
			if !strings.HasPrefix(result.Stderr, "Error: invalid "+testCase.expectedField+":") || result.Stdout != "" {
				t.Errorf("expected only the %s error, got stdout %q and stderr %q", testCase.expectedField, result.Stdout, result.Stderr)
			}
		})
	}

	commandCases := []struct {
		name             string
		arguments        []string
		expectedExitCode int
	}{
		{name: "parallel two", arguments: []string{"run", "--parallel", "two"}, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "parallel 2.5", arguments: []string{"run", "--parallel", "2.5"}, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "task timeout abc", arguments: []string{"run", "--task-timeout", "abc"}, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "task timeout without a unit", arguments: []string{"run", "--task-timeout", "90"}, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "extra argument", arguments: []string{"run", "extra"}, expectedExitCode: sharederrors.ExitCodeInvalidInput},
	}
	for _, testCase := range commandCases {
		t.Run(testCase.name, func(t *testing.T) {
			benchRunnerService := &benchRunCommandFakeService{run: benchRunCommandExampleRun()}

			result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunnerService), "", testCase.arguments...)

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (%q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if len(benchRunnerService.runOptions) != 0 || benchRunnerService.otherCalls != 0 {
				t.Errorf("expected the service not called, got %+v", benchRunnerService.runOptions)
			}
			if strings.Count(result.Stderr, "Error: ") != 1 {
				t.Errorf("expected the error printed once, got %q", result.Stderr)
			}
		})
	}

	t.Run("extra argument names the arguments field", func(t *testing.T) {
		result := clitest.RunCommand(t, benchcommands.NewBenchCommand(&benchRunCommandFakeService{}), "", "run", "extra")

		if !strings.HasPrefix(result.Stderr, "Error: invalid arguments:") {
			t.Errorf("expected ErrInvalidInput field arguments, got %q", result.Stderr)
		}
	})
}

// T29 (R27): forge bench alone prints help that lists run, and exits 0.
func TestBenchCommandWithoutSubCommandPrintsHelp(t *testing.T) {
	benchRunnerService := &benchRunCommandFakeService{}

	result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunnerService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected exit 0 with no error, got %d (%q)", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "Available Commands:") || !strings.Contains(result.Stdout, "  run ") {
		t.Errorf("expected help listing run, got:\n%s", result.Stdout)
	}
	if len(benchRunnerService.runOptions) != 0 {
		t.Errorf("expected the service not called, got %+v", benchRunnerService.runOptions)
	}
}

// T36 (R27; finder E44): a mistyped sub-command is left to Cobra, as for the other group commands (spec, recipes):
// help or Cobra's unknown-command error (exit 0 or 1, depending on whether bench is the root), pointing at `run`,
// with no summary; `run -h` prints the run help with every flag and exits 0. Neither calls the service.
func TestBenchCommandWithUnknownSubCommandOrHelpFlagDoesNotRun(t *testing.T) {
	t.Run("unknown sub-command", func(t *testing.T) {
		benchRunnerService := &benchRunCommandFakeService{}

		result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunnerService), "", "runn")

		if result.ExitCode != sharederrors.ExitCodeSuccess && result.ExitCode != sharederrors.ExitCodeInternalError {
			t.Errorf("expected Cobra's help (exit 0) or unknown-command error (exit 1), got %d (%q)", result.ExitCode, result.Stderr)
		}
		if strings.Contains(result.Stdout, "Bench run ") || !strings.Contains(result.Stdout+result.Stderr, "run") {
			t.Errorf("expected no summary and a pointer to run, got stdout %q and stderr %q", result.Stdout, result.Stderr)
		}
		if strings.Count(result.Stderr, "Error: ") > 1 {
			t.Errorf("expected the error printed at most once, got %q", result.Stderr)
		}
		if len(benchRunnerService.runOptions) != 0 || benchRunnerService.otherCalls != 0 {
			t.Errorf("expected the service not called, got %+v", benchRunnerService.runOptions)
		}
	})

	t.Run("run help flag", func(t *testing.T) {
		benchRunnerService := &benchRunCommandFakeService{}

		result := clitest.RunCommand(t, benchcommands.NewBenchCommand(benchRunnerService), "", "run", "-h")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
			t.Fatalf("expected exit 0 with no error, got %d (%q)", result.ExitCode, result.Stderr)
		}
		for _, flagName := range []string{"--tasks", "--filter", "--out", "--parallel", "--task-timeout", "--binary", "--label"} {
			if !strings.Contains(result.Stdout, flagName) {
				t.Errorf("expected the help to list %s, got:\n%s", flagName, result.Stdout)
			}
		}
		if len(benchRunnerService.runOptions) != 0 || benchRunnerService.otherCalls != 0 {
			t.Errorf("expected the service not called, got %+v", benchRunnerService.runOptions)
		}
	})
}
