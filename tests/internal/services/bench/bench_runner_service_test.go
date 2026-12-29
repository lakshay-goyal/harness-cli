package bench_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/testutil"
)

// benchRunnerErrorKind names the S67 error type err holds, so table tests can expect one by name.
func benchRunnerErrorKind(err error) string {
	var invalidInputError *sharederrors.ErrInvalidInput
	var binaryError *bencherrors.ErrForgeBinaryUnavailable
	var notFoundError *bencherrors.ErrBenchTasksNotFound
	var invalidTaskError *bencherrors.ErrInvalidBenchTask
	var loadingError *bencherrors.ErrLoadingBenchTasks
	var noTasksError *bencherrors.ErrNoBenchTasks
	switch {
	case err == nil:
		return "none"
	case errors.As(err, &invalidInputError):
		return "invalid_input"
	case errors.As(err, &binaryError):
		return "binary_unavailable"
	case errors.As(err, &notFoundError):
		return "tasks_not_found"
	case errors.As(err, &invalidTaskError):
		return "invalid_task"
	case errors.As(err, &loadingError):
		return "loading_tasks"
	case errors.As(err, &noTasksError):
		return "no_tasks"
	}
	return "other: " + err.Error()
}

// benchRunnerTaskFolder returns the absolute folder of a task of the fixture run.
func benchRunnerTaskFolder(taskID string) string {
	return filepath.Join(benchRunnerProjectDirectory, ".forge-bench", "runs", benchRunnerRunID, taskID)
}

// T11 (R01; E01, E02, E04, E05, E06, finder E07, E08, E09, E10, E11, E42): every option rule fails with
// ErrInvalidInput naming its field, before the binary is looked up or a task is read, and nothing is written.
func TestRunBenchWithBadOptionsReturnsInvalidInput(t *testing.T) {
	defaultTimeout := 30 * time.Minute
	testCases := []struct {
		name          string
		options       benchmodels.BenchRunOptions
		expectedField string
	}{
		{name: "parallel 0", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 0, TaskTimeout: defaultTimeout}, expectedField: "parallel"},
		{name: "parallel 9", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 9, TaskTimeout: defaultTimeout}, expectedField: "parallel"},
		{name: "parallel -1", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: -1, TaskTimeout: defaultTimeout}, expectedField: "parallel"},
		{name: "timeout 30s", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: 30 * time.Second}, expectedField: "task-timeout"},
		{name: "timeout 7h", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: 7 * time.Hour}, expectedField: "task-timeout"},
		{name: "timeout 0", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: 0}, expectedField: "task-timeout"},
		{name: "timeout -5m", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: -5 * time.Minute}, expectedField: "task-timeout"},
		{name: "out absolute", options: benchmodels.BenchRunOptions{OutputDirectory: "/tmp/bench", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out parent", options: benchmodels.BenchRunOptions{OutputDirectory: "../x", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out with a dot-dot element", options: benchmodels.BenchRunOptions{OutputDirectory: "a/../b", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out dot", options: benchmodels.BenchRunOptions{OutputDirectory: ".", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out empty", options: benchmodels.BenchRunOptions{OutputDirectory: "", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out with a trailing slash", options: benchmodels.BenchRunOptions{OutputDirectory: "out/", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out starting with dot slash", options: benchmodels.BenchRunOptions{OutputDirectory: "./out", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out inside the Forge folder", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge/bench", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "out equal to the Forge folder", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge", Parallelism: 2, TaskTimeout: defaultTimeout}, expectedField: "out"},
		{name: "filter of 101 bytes", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Filter: strings.Repeat("a", 101)}, expectedField: "filter"},
		{name: "filter of 34 three-byte runes (102 bytes)", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Filter: strings.Repeat("日", 34)}, expectedField: "filter"},
		{name: "filter with a control character", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Filter: "job\x01search"}, expectedField: "filter"},
		{name: "filter with a tab", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Filter: "job\tsearch"}, expectedField: "filter"},
		{name: "filter with a newline", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Filter: "job\nsearch"}, expectedField: "filter"},
		{name: "filter with DEL", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Filter: "job\x7fsearch"}, expectedField: "filter"},
		{name: "filter with invalid UTF-8", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Filter: "job\xffsearch"}, expectedField: "filter"},
		{name: "label with upper case", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Label: "Baseline"}, expectedField: "label"},
		{name: "label with a leading dash", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Label: "-baseline"}, expectedField: "label"},
		{name: "label of 41 characters", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Label: strings.Repeat("a", 41)}, expectedField: "label"},
		{name: "label with unicode", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Label: "bäseline"}, expectedField: "label"},
		{name: "label of only spaces", options: benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", Parallelism: 2, TaskTimeout: defaultTimeout, Label: "   "}, expectedField: "label"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)

			run, err := fixture.service().RunBench(fixture.runContext, testCase.options)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q (%s)", testCase.expectedField, invalidInputError.Field, invalidInputError.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || run != nil {
				t.Errorf("expected exit 2 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
			}
			if len(fixture.processRunner.lookPathed) != 0 || len(fixture.embeddedRepository.findCalls) != 0 {
				t.Errorf("expected the options checked first, got LookPath %v and FindTask %v", fixture.processRunner.lookPathed, fixture.embeddedRepository.findCalls)
			}
			benchRunnerRequireNothingWritten(t, fixture)
		})
	}

	t.Run("the Forge folder reason names the Forge folder", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
		options := benchRunnerOptions()
		options.OutputDirectory = ".forge/bench"

		_, err := fixture.service().RunBench(fixture.runContext, options)

		var invalidInputError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInputError) || !strings.Contains(strings.ToLower(invalidInputError.Reason), "forge folder") {
			t.Errorf("expected a reason naming the Forge folder, got %v", err)
		}
	})
}

// R01, §4.6 (review F01): RunTasks re-runs the option guard, because S70 calls it directly with tasks it loaded
// itself; a bad option is ErrInvalidInput naming its field, the binary is never looked up and nothing is written.
func TestRunTasksWithBadOptionsReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name          string
		parallelism   int
		taskTimeout   time.Duration
		out           string
		label         string
		expectedField string
	}{
		{name: "parallel 0", parallelism: 0, taskTimeout: 30 * time.Minute, out: ".forge-bench", expectedField: "parallel"},
		{name: "timeout 30s", parallelism: 2, taskTimeout: 30 * time.Second, out: ".forge-bench", expectedField: "task-timeout"},
		{name: "out outside the project", parallelism: 2, taskTimeout: 30 * time.Minute, out: "../x", expectedField: "out"},
		{name: "out inside the Forge folder", parallelism: 2, taskTimeout: 30 * time.Minute, out: ".forge/bench", expectedField: "out"},
		{name: "label with upper case", parallelism: 2, taskTimeout: 30 * time.Minute, out: ".forge-bench", label: "Bad", expectedField: "label"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t)
			options := benchmodels.BenchRunOptions{OutputDirectory: testCase.out, Parallelism: testCase.parallelism,
				TaskTimeout: testCase.taskTimeout, Label: testCase.label}

			run, err := fixture.service().RunTasks(fixture.runContext, options, benchRunnerTwoTasks())

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q (%s)", testCase.expectedField, invalidInputError.Field, invalidInputError.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || run != nil {
				t.Errorf("expected exit 2 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
			}
			if len(fixture.processRunner.lookPathed) != 0 {
				t.Errorf("expected the options checked before the binary, got LookPath %v", fixture.processRunner.lookPathed)
			}
			benchRunnerRequireNothingWritten(t, fixture)
		})
	}
}

// T35 (R01; finder E06, E07, E08, E10, E11): the inclusive limits of every option pass, and so do an out folder with
// a space or unicode, a sibling of the Forge folder whose name starts the same, and a Forge folder outside the project.
func TestRunTasksAcceptsOptionsAtTheirLimits(t *testing.T) {
	testCases := []struct {
		name           string
		parallelism    int
		taskTimeout    time.Duration
		filter         string
		label          string
		out            string
		forgeDirectory string
	}{
		{name: "parallel 1", parallelism: 1, taskTimeout: 30 * time.Minute, out: ".forge-bench"},
		{name: "parallel 8", parallelism: 8, taskTimeout: 30 * time.Minute, out: ".forge-bench"},
		{name: "timeout 1m", parallelism: 2, taskTimeout: time.Minute, out: ".forge-bench"},
		{name: "timeout 6h", parallelism: 2, taskTimeout: 6 * time.Hour, out: ".forge-bench"},
		{name: "filter of exactly 100 bytes", parallelism: 2, taskTimeout: 30 * time.Minute, filter: strings.Repeat("a", 100), out: ".forge-bench"},
		{name: "filter with printable unicode", parallelism: 2, taskTimeout: 30 * time.Minute, filter: "日本,job_search", out: ".forge-bench"},
		{name: "label of 40 characters", parallelism: 2, taskTimeout: 30 * time.Minute, label: strings.Repeat("a", 40), out: ".forge-bench"},
		{name: "label with digits and dashes", parallelism: 2, taskTimeout: 30 * time.Minute, label: "0-baseline-2", out: ".forge-bench"},
		{name: "out with a space", parallelism: 2, taskTimeout: 30 * time.Minute, out: "bench out"},
		{name: "out with unicode", parallelism: 2, taskTimeout: 30 * time.Minute, out: "bänch"},
		{name: "out nested", parallelism: 2, taskTimeout: 30 * time.Minute, out: "results/bench"},
		{name: "out a sibling of the Forge folder", parallelism: 2, taskTimeout: 30 * time.Minute, out: ".forge-x"},
		{name: "Forge folder outside the project", parallelism: 2, taskTimeout: 30 * time.Minute, out: ".forge", forgeDirectory: "/elsewhere/.forge"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t)
			if testCase.forgeDirectory != "" {
				fixture.settings.ForgeDirectory = testCase.forgeDirectory
			}
			options := benchmodels.BenchRunOptions{OutputDirectory: testCase.out, Parallelism: testCase.parallelism,
				TaskTimeout: testCase.taskTimeout, Filter: testCase.filter, Label: testCase.label}

			run, err := fixture.service().RunTasks(fixture.runContext, options, []benchmodels.BenchTask{benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch)})

			if err != nil {
				t.Fatalf("expected the options accepted, got %v", err)
			}
			if run == nil || run.Status != benchmodels.BenchRunStatusCompleted || run.Label != testCase.label {
				t.Errorf("expected a completed run with label %q, got %+v", testCase.label, run)
			}
		})
	}
}

// T12 (R02, R03; E14, E15, finder E15, E16): the binary is made absolute against the project folder and looked up
// once; a binary that cannot be found is ErrForgeBinaryUnavailable (exit 9) naming the path, logged, and nothing is
// written; a relative binary that exists is run by its absolute path.
func TestRunBenchWithMissingBinaryReturnsForgeBinaryUnavailable(t *testing.T) {
	testCases := []struct {
		name             string
		binaryPath       string
		forgeBinaryPath  string
		expectedLookPath string // "" = do not check the looked-up path
	}{
		{name: "default binary deleted after start", binaryPath: "", forgeBinaryPath: "/opt/forge/bin/forge-deleted", expectedLookPath: "/opt/forge/bin/forge-deleted"},
		{name: "relative binary", binaryPath: "./forge-old", forgeBinaryPath: benchRunnerBinaryPath, expectedLookPath: filepath.Join(benchRunnerProjectDirectory, "forge-old")},
		{name: "bare name is relative to the project, not PATH", binaryPath: "forge", forgeBinaryPath: benchRunnerBinaryPath, expectedLookPath: filepath.Join(benchRunnerProjectDirectory, "forge")},
		{name: "absolute binary missing", binaryPath: "/usr/local/bin/forge-missing", forgeBinaryPath: benchRunnerBinaryPath, expectedLookPath: "/usr/local/bin/forge-missing"},
		{name: "both blank", binaryPath: "", forgeBinaryPath: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
			fixture.settings.ForgeBinaryPath = testCase.forgeBinaryPath
			options := benchRunnerOptions()
			options.BinaryPath = testCase.binaryPath

			run, err := fixture.service().RunBench(fixture.runContext, options)

			var binaryError *bencherrors.ErrForgeBinaryUnavailable
			if !errors.As(err, &binaryError) {
				t.Fatalf("expected ErrForgeBinaryUnavailable, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable || run != nil {
				t.Errorf("expected exit 9 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
			}
			if testCase.expectedLookPath != "" && binaryError.Path != testCase.expectedLookPath {
				t.Errorf("expected the error to name %q, got %q", testCase.expectedLookPath, binaryError.Path)
			}
			if testCase.expectedLookPath != "" && !errors.Is(err, exec.ErrNotFound) {
				t.Errorf("expected LookPath's exec.ErrNotFound kept inside, got %v", err)
			}
			if binaryError.ErrorCode() != "forge_binary_unavailable" {
				t.Errorf("expected error code forge_binary_unavailable, got %q", binaryError.ErrorCode())
			}
			if testCase.expectedLookPath != "" && !reflect.DeepEqual(fixture.processRunner.lookPathed, []string{testCase.expectedLookPath}) {
				t.Errorf("expected LookPath(%q) once, got %v", testCase.expectedLookPath, fixture.processRunner.lookPathed)
			}
			if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
				t.Errorf("expected the error logged, got %q", fixture.logOutput.String())
			}
			benchRunnerRequireNothingWritten(t, fixture)
		})
	}

	t.Run("relative binary that exists is run by its absolute path", func(t *testing.T) {
		absoluteBinary := filepath.Join(benchRunnerProjectDirectory, "tools", "forge")
		fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
		fixture.processRunner.knownBinaries[absoluteBinary] = true
		options := benchRunnerOptions()
		options.BinaryPath = "tools/forge"

		run, err := fixture.service().RunBench(fixture.runContext, options)

		if err != nil || run == nil || run.BinaryPath != absoluteBinary {
			t.Fatalf("expected a run with binary %q, got %+v (%v)", absoluteBinary, run, err)
		}
		request, found := fixture.processRunner.requestFor("job-search-agent")
		if !found || request.Command[0] != absoluteBinary {
			t.Errorf("expected the child started as %q, got %v", absoluteBinary, request.Command)
		}
	})
}

// T13 (R04, R05; E10, E11, finder E19): repository errors map to typed errors: a missing source is exit 3, an
// invalid task file is exit 2 (even when the filter would skip that task), anything else is exit 1; a tasks folder
// is made absolute against the project folder and named in the error.
func TestLoadBenchTasksMapsRepositoryErrors(t *testing.T) {
	invalidFileError := bencherrors.NewErrBenchTaskFileInvalid("tasks/social-weekly-post/task.yaml", "is not valid YAML: unknown key", nil)
	missingError := &fs.PathError{Op: "open", Path: "tasks", Err: fs.ErrNotExist}
	testCases := []struct {
		name             string
		tasksDirectory   string
		filter           string
		listError        error
		findErrorTaskID  string
		findError        error
		expectedKind     string
		expectedExitCode int
		expectedSource   string
	}{
		{name: "embedded list missing", listError: missingError, expectedKind: "tasks_not_found", expectedExitCode: 3, expectedSource: "embedded tasks"},
		{name: "embedded task missing", findErrorTaskID: "social-weekly-post", findError: missingError, expectedKind: "tasks_not_found", expectedExitCode: 3, expectedSource: "embedded tasks"},
		{name: "list invalid", listError: invalidFileError, expectedKind: "invalid_task", expectedExitCode: 2},
		{name: "invalid task skipped by the filter still fails", filter: "job-search-agent", findErrorTaskID: "social-weekly-post", findError: invalidFileError, expectedKind: "invalid_task", expectedExitCode: 2},
		{name: "other list error", listError: testutil.ErrDiskFull, expectedKind: "loading_tasks", expectedExitCode: 1, expectedSource: "embedded tasks"},
		{name: "other find error", findErrorTaskID: "job-search-agent", findError: testutil.ErrDiskFull, expectedKind: "loading_tasks", expectedExitCode: 1, expectedSource: "embedded tasks"},
		{name: "missing tasks folder", tasksDirectory: "missing-dir", listError: missingError, expectedKind: "tasks_not_found", expectedExitCode: 3, expectedSource: filepath.Join(benchRunnerProjectDirectory, "missing-dir")},
		{name: "absolute tasks folder kept as is", tasksDirectory: "/data/tasks", listError: testutil.ErrDiskFull, expectedKind: "loading_tasks", expectedExitCode: 1, expectedSource: "/data/tasks"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
			taskRepository := fixture.embeddedRepository
			if testCase.tasksDirectory != "" {
				taskRepository = fixture.directoryRepository
			}
			taskRepository.listError = testCase.listError
			if testCase.findError != nil {
				taskRepository.findErrors[testCase.findErrorTaskID] = testCase.findError
			}

			tasks, err := fixture.service().LoadBenchTasks(testCase.tasksDirectory, testCase.filter)

			if kind := benchRunnerErrorKind(err); kind != testCase.expectedKind {
				t.Fatalf("expected %s, got %s", testCase.expectedKind, kind)
			}
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode || tasks != nil {
				t.Errorf("expected exit %d and no tasks, got %d and %v", testCase.expectedExitCode, sharederrors.ExitCodeFor(err), tasks)
			}
			if testCase.expectedSource != "" && !strings.Contains(err.Error(), testCase.expectedSource) {
				t.Errorf("expected the message to name %q, got %q", testCase.expectedSource, err.Error())
			}
			if testCase.findError != nil && !errors.Is(err, testCase.findError) && testCase.expectedKind != "tasks_not_found" {
				t.Errorf("expected the repository error kept, got %v", err)
			}
			if testCase.tasksDirectory != "" && !reflect.DeepEqual(fixture.openedDirectories, []string{testCase.expectedSource}) {
				t.Errorf("expected the folder opened as %q, got %v", testCase.expectedSource, fixture.openedDirectories)
			}
		})
	}

	t.Run("an invalid task file is kept inside ErrInvalidBenchTask", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
		fixture.embeddedRepository.findErrors["social-weekly-post"] = invalidFileError

		_, err := fixture.service().LoadBenchTasks("", "")

		var fileError *bencherrors.ErrBenchTaskFileInvalid
		if !errors.As(err, &fileError) {
			t.Errorf("expected S59's ErrBenchTaskFileInvalid inside, got %v", err)
		}
	})

	t.Run("an invalid task file found while listing is named by its path (review F09)", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
		fixture.embeddedRepository.listError = bencherrors.NewErrBenchTaskFileInvalid("tasks/BAD", "is not a valid task id", nil)

		_, err := fixture.service().LoadBenchTasks("", "")

		if err == nil || err.Error() != `bench task "tasks/BAD": is not a valid task id` {
			t.Errorf("expected the file path to name the task, got %v", err)
		}
	})
}

// T14 (R06, R07; E07, E08, E09): the filter keeps a task when a trimmed term equals its id or category, keeps the
// load order, ignores blank terms, runs a task named twice once, and a filter that keeps nothing is ErrNoBenchTasks.
func TestLoadBenchTasksFiltersByIDOrCategory(t *testing.T) {
	loadOrderTasks := []benchmodels.BenchTask{
		benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch),
		benchRunnerTask("monthly-invoicing", benchmodels.BenchCategoryInvoicing),
		benchRunnerTask("social-weekly-post", benchmodels.BenchCategorySocialPosting),
	}
	testCases := []struct {
		name            string
		filter          string
		expectedTaskIDs []string
	}{
		{name: "no filter", filter: "", expectedTaskIDs: []string{"job-search-agent", "monthly-invoicing", "social-weekly-post"}},
		{name: "only blank terms", filter: " , ,", expectedTaskIDs: []string{"job-search-agent", "monthly-invoicing", "social-weekly-post"}},
		{name: "category and id keep load order", filter: "social_posting,job-search-agent", expectedTaskIDs: []string{"job-search-agent", "social-weekly-post"}},
		{name: "both terms match one task", filter: "job_search,job-search-agent", expectedTaskIDs: []string{"job-search-agent"}},
		{name: "terms are trimmed", filter: " invoicing ", expectedTaskIDs: []string{"monthly-invoicing"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, loadOrderTasks...)

			tasks, err := fixture.service().LoadBenchTasks("", testCase.filter)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			taskIDs := []string{}
			for _, task := range tasks {
				taskIDs = append(taskIDs, task.ID)
			}
			if !reflect.DeepEqual(taskIDs, testCase.expectedTaskIDs) {
				t.Errorf("expected %v, got %v", testCase.expectedTaskIDs, taskIDs)
			}
			if !reflect.DeepEqual(fixture.embeddedRepository.findCalls, []string{"job-search-agent", "monthly-invoicing", "social-weekly-post"}) {
				t.Errorf("expected every task loaded in list order, got %v", fixture.embeddedRepository.findCalls)
			}
		})
	}

	t.Run("nothing matches", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, loadOrderTasks...)
		options := benchRunnerOptions()
		options.Filter = "nothing-matches"

		run, err := fixture.service().RunBench(fixture.runContext, options)

		var noTasksError *bencherrors.ErrNoBenchTasks
		if !errors.As(err, &noTasksError) {
			t.Fatalf("expected ErrNoBenchTasks, got %v", err)
		}
		if noTasksError.Filter != "nothing-matches" || noTasksError.Source != "embedded tasks" {
			t.Errorf("expected the filter and the source named, got %+v", noTasksError)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound || run != nil {
			t.Errorf("expected exit 3 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
		}
		benchRunnerRequireNothingWritten(t, fixture)
	})
}

// T15 (R08; E12, E13, finder E23): a task with an unknown enum value, a blank request or a persona that fails
// CheckPersona is ErrInvalidBenchTask (exit 2) naming the task and the rule, and nothing is written.
func TestLoadBenchTasksRejectsBadEnumsAndPersonas(t *testing.T) {
	brutalTask := benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch)
	brutalTask.Difficulty = "brutal"
	datingTask := benchRunnerTask("job-search-agent", "dating")
	maybeTask := benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch)
	maybeTask.Feasibility = "maybe"
	blankRequestTask := benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch)
	blankRequestTask.Request = "  \n "
	badPersonaTask := benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch)
	badPersonaTask.Persona.HiddenRequirements = nil
	testCases := []struct {
		name           string
		task           benchmodels.BenchTask
		expectedReason string
	}{
		{name: "difficulty", task: brutalTask, expectedReason: `difficulty "brutal" is not easy, medium or hard`},
		{name: "category", task: datingTask, expectedReason: `category "dating"`},
		{name: "feasibility", task: maybeTask, expectedReason: `feasibility "maybe"`},
		{name: "blank request", task: blankRequestTask, expectedReason: "request"},
		{name: "persona", task: badPersonaTask, expectedReason: "a persona needs at least one hidden requirement"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, testCase.task, benchRunnerTask("social-weekly-post", benchmodels.BenchCategorySocialPosting))

			run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

			var invalidTaskError *bencherrors.ErrInvalidBenchTask
			if !errors.As(err, &invalidTaskError) {
				t.Fatalf("expected ErrInvalidBenchTask, got %v", err)
			}
			if invalidTaskError.TaskID != "job-search-agent" || !strings.Contains(invalidTaskError.Reason, testCase.expectedReason) {
				t.Errorf("expected task job-search-agent and reason %q, got %+v", testCase.expectedReason, invalidTaskError)
			}
			if !strings.Contains(err.Error(), `bench task "job-search-agent": `) {
				t.Errorf("expected the §4.7 message, got %q", err.Error())
			}
			if !strings.Contains(fixture.logOutput.String(), "task_id=job-search-agent") {
				t.Errorf("expected the failure logged with its task id, got %q", fixture.logOutput.String())
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || run != nil {
				t.Errorf("expected exit 2 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
			}
			benchRunnerRequireNothingWritten(t, fixture)
		})
	}
}

// T16 (R09, R07; E34, E35): RunTasks refuses two tasks with one id, and an empty task list is ErrNoBenchTasks.
func TestRunTasksWithDuplicateIDsReturnsInvalidBenchTask(t *testing.T) {
	t.Run("duplicate ids", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t)
		tasks := []benchmodels.BenchTask{
			benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch),
			benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch),
		}

		run, err := fixture.service().RunTasks(fixture.runContext, benchRunnerOptions(), tasks)

		var invalidTaskError *bencherrors.ErrInvalidBenchTask
		if !errors.As(err, &invalidTaskError) {
			t.Fatalf("expected ErrInvalidBenchTask, got %v", err)
		}
		if invalidTaskError.TaskID != "job-search-agent" || !strings.Contains(invalidTaskError.Reason, "appears twice") {
			t.Errorf("expected the duplicated id named, got %+v", invalidTaskError)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || run != nil {
			t.Errorf("expected exit 2 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
		}
		benchRunnerRequireNothingWritten(t, fixture)
	})

	for _, emptyTasks := range [][]benchmodels.BenchTask{{}, nil} {
		t.Run(fmt.Sprintf("empty list %v", emptyTasks == nil), func(t *testing.T) {
			fixture := newBenchRunnerFixture(t)

			run, err := fixture.service().RunTasks(fixture.runContext, benchRunnerOptions(), emptyTasks)

			var noTasksError *bencherrors.ErrNoBenchTasks
			if !errors.As(err, &noTasksError) {
				t.Fatalf("expected ErrNoBenchTasks, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound || run != nil {
				t.Errorf("expected exit 3 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
			}
			benchRunnerRequireNothingWritten(t, fixture)
		})
	}
}

// T34 (R08, §4.6; finder E20, E21): RunTasks re-runs the task guards for tasks that did not come through
// LoadBenchTasks (S70): an id that is not one safe folder name, a nil persona or a bad enum is ErrInvalidBenchTask,
// nothing is written and nothing panics.
func TestRunTasksWithUnsafeTasksReturnsInvalidBenchTask(t *testing.T) {
	nilPersonaTask := benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch)
	nilPersonaTask.Persona = nil
	testCases := []struct {
		name string
		task benchmodels.BenchTask
	}{
		{name: "parent folder id", task: benchRunnerTask("../escape", benchmodels.BenchCategoryJobSearch)},
		{name: "nested id", task: benchRunnerTask("a/b", benchmodels.BenchCategoryJobSearch)},
		{name: "empty id", task: benchRunnerTask("", benchmodels.BenchCategoryJobSearch)},
		{name: "dot id", task: benchRunnerTask(".", benchmodels.BenchCategoryJobSearch)},
		{name: "upper case id", task: benchRunnerTask("Job-Search", benchmodels.BenchCategoryJobSearch)},
		{name: "nil persona", task: nilPersonaTask},
		{name: "unknown category", task: benchRunnerTask("job-search-agent", "dating")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t)

			run, err := fixture.service().RunTasks(fixture.runContext, benchRunnerOptions(), []benchmodels.BenchTask{testCase.task})

			var invalidTaskError *bencherrors.ErrInvalidBenchTask
			if !errors.As(err, &invalidTaskError) {
				t.Fatalf("expected ErrInvalidBenchTask, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || run != nil {
				t.Errorf("expected exit 2 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
			}
			benchRunnerRequireNothingWritten(t, fixture)
		})
	}
}

// T17 (R10, R12, R13, R14, R15, R19, R20, R23, R24; finder E36, E45): each task runs in its own folder with the §4.3
// argv and environment; the §4.2 files exist, the workspace holds only the marker, no task.yaml or reference spec is
// written, secrets are scrubbed after the lines are counted, one Info line per task is logged, and run.json is
// completed. No Forge project (state.json) is needed.
func TestRunBenchRunsEveryTaskInItsOwnFolder(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	fixture.processRunner.steps["job-search-agent"] = benchRunnerStep{
		exitCode: 8,
		stdout:   "{\"type\":\"start\"}\n{\"type\":\"note\",\"text\":\"" + benchRunnerFakeAnthropicKey + "\"}\n{\"type\":\"end\"}\n",
		stderr:   "warning: key " + benchRunnerFakeAnthropicKey + "\n",
	}
	options := benchRunnerOptions()
	options.Label = "baseline"

	run, err := fixture.service().RunBench(fixture.runContext, options)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if run == nil || run.RunID != benchRunnerRunID || run.Status != benchmodels.BenchRunStatusCompleted {
		t.Fatalf("expected completed run %s, got %+v", benchRunnerRunID, run)
	}
	expectedCounts := benchmodels.BenchRunCounts{Completed: 2}
	if run.Counts != expectedCounts || run.FinishedAt == nil || run.SchemaVersion != 1 || run.Label != "baseline" {
		t.Errorf("unexpected run summary %+v", run)
	}
	if run.BinaryPath != benchRunnerBinaryPath || run.OutputDirectory != ".forge-bench" || run.Parallelism != 2 || run.TaskTimeoutSeconds != 1800 {
		t.Errorf("expected the options recorded, got %+v", run)
	}
	if len(run.Tasks) != 2 || run.Tasks[0].TaskID != "job-search-agent" || run.Tasks[1].TaskID != "social-weekly-post" {
		t.Fatalf("expected both tasks in load order, got %+v", run.Tasks)
	}
	for _, task := range benchRunnerTwoTasks() {
		benchRunnerCheckChildRequest(t, fixture, task)
		benchRunnerCheckTaskFiles(t, fixture, task.ID)
	}
	jobTaskRun := benchRunnerTaskRunOf(t, run, "job-search-agent")
	if jobTaskRun.Status != benchmodels.BenchTaskStatusCompleted || jobTaskRun.ExitCode != 8 || jobTaskRun.EventLines != 3 {
		t.Errorf("expected completed, exit 8, 3 event lines, got %+v", jobTaskRun)
	}
	if jobTaskRun.TaskFolder != benchRunnerRunFolder+"/job-search-agent" || jobTaskRun.Category != "job_search" || jobTaskRun.Difficulty != "easy" {
		t.Errorf("unexpected task record %+v", jobTaskRun)
	}
	benchRunnerCheckRedactedOutput(t, fixture, "job-search-agent")
	for _, writtenPath := range fixture.fileStore.writtenPathList() {
		if !strings.HasPrefix(writtenPath, benchRunnerRunFolder+"/") {
			t.Errorf("expected every file under the run folder, got %s", writtenPath)
		}
		if strings.HasSuffix(writtenPath, "task.yaml") || strings.HasSuffix(writtenPath, "reference_spec.yaml") {
			t.Errorf("task.yaml and the reference spec must never be written, got %s", writtenPath)
		}
	}
	savedRun := benchRunnerReadSavedRun(t, fixture.fileStore, benchRunnerRunFilePath)
	if savedRun.Status != benchmodels.BenchRunStatusCompleted || savedRun.FinishedAt == nil || len(savedRun.Tasks) != 2 {
		t.Errorf("expected the final run.json completed, got %+v", savedRun)
	}
	logText := fixture.logOutput.String()
	if !strings.Contains(logText, "level=INFO") || !strings.Contains(logText, benchRunnerRunID) || !strings.Contains(logText, "social-weekly-post") {
		t.Errorf("expected one Info line per task with run and task id, got %q", logText)
	}
	if strings.Contains(logText, benchRunnerFakeAnthropicKey) {
		t.Error("the secret must never be logged")
	}
}

// benchRunnerCheckChildRequest checks the argv, folder, timeout, output cap, stdin and environment of one task's child.
func benchRunnerCheckChildRequest(t *testing.T, fixture *benchRunnerFixture, task benchmodels.BenchTask) {
	t.Helper()

	request, found := fixture.processRunner.requestFor(task.ID)
	if !found {
		t.Fatalf("expected a child for task %s", task.ID)
	}
	taskFolder := benchRunnerTaskFolder(task.ID)
	workspaceFolder := filepath.Join(taskFolder, "workspace")
	expectedCommand := []string{benchRunnerBinaryPath, "exec", "--json", "--persona", filepath.Join(taskFolder, "persona.yaml"),
		"--stop-after", "simulate", "--", task.Request}
	if !reflect.DeepEqual(request.Command, expectedCommand) {
		t.Errorf("task %s: expected argv %q, got %q", task.ID, expectedCommand, request.Command)
	}
	if request.WorkingDirectory != workspaceFolder || request.Timeout != 30*time.Minute || request.MaxOutputBytes != benchRunnerMaxOutputBytes || request.Stdin != nil {
		t.Errorf("task %s: unexpected request %+v", task.ID, request)
	}
	expectedEnvironment := []string{
		"ANTHROPIC_API_KEY=" + benchRunnerFakeAnthropicKey,
		"FORGE_DEPLOYER=fake",
		"FORGE_DIR=" + filepath.Join(workspaceFolder, ".forge"),
		"FORGE_HOME=" + filepath.Join(taskFolder, "forge-home"),
		"FORGE_INTERNAL_COMMANDS=1",
		"FORGE_PROJECT_DIR=" + workspaceFolder,
		"HOME=/home/sam",
		"PATH=/usr/bin",
		"TMPDIR=" + filepath.Join(taskFolder, "tmp"),
	}
	if !reflect.DeepEqual(request.Env, expectedEnvironment) {
		t.Errorf("task %s: expected environment\n%q\ngot\n%q", task.ID, expectedEnvironment, request.Env)
	}
}

// benchRunnerCheckTaskFiles checks that the §4.2 files of one task exist and the workspace holds only the marker.
func benchRunnerCheckTaskFiles(t *testing.T, fixture *benchRunnerFixture, taskID string) {
	t.Helper()

	taskFolder := benchRunnerRunFolder + "/" + taskID
	for _, fileName := range []string{"persona.yaml", "stdout.jsonl", "stderr.log", "task.json", "workspace/.forge-bench-workspace", "tmp/.keep"} {
		exists, err := fixture.fileStore.FileExists(taskFolder + "/" + fileName)
		if err != nil || !exists {
			t.Errorf("expected %s/%s, got exists=%v (%v)", taskFolder, fileName, exists, err)
		}
	}
	workspaceFiles, err := fixture.fileStore.ListFiles(taskFolder + "/workspace")
	if err != nil || !reflect.DeepEqual(workspaceFiles, []string{taskFolder + "/workspace/.forge-bench-workspace"}) {
		t.Errorf("expected only the marker in the workspace, got %v (%v)", workspaceFiles, err)
	}
}

// benchRunnerCheckRedactedOutput checks that the saved stdout and stderr of a task hold [redacted], not the secret.
func benchRunnerCheckRedactedOutput(t *testing.T, fixture *benchRunnerFixture, taskID string) {
	t.Helper()

	for _, fileName := range []string{"stdout.jsonl", "stderr.log"} {
		savedBytes, err := fixture.fileStore.ReadFile(benchRunnerRunFolder + "/" + taskID + "/" + fileName)
		if err != nil {
			t.Fatalf("expected %s, got %v", fileName, err)
		}
		if strings.Contains(string(savedBytes), benchRunnerFakeAnthropicKey) || !strings.Contains(string(savedBytes), "[redacted]") {
			t.Errorf("expected the secret scrubbed from %s, got %q", fileName, savedBytes)
		}
	}
}

// T18 (R12): run.json is saved with status running and every task pending before the first child starts.
func TestRunBenchSavesRunningRunFileBeforeTheFirstTask(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	var runSeenByFirstChild benchmodels.BenchRun
	var readError error
	fixture.processRunner.steps["job-search-agent"] = benchRunnerStep{
		exitCode: 0,
		stdout:   benchRunnerJSONStdout,
		onRun: func(request types.ProcessRequest) {
			runSeenByFirstChild, readError = benchRunnerDecodeRunFile(fixture.fileStore, benchRunnerRunFilePath)
		},
	}
	options := benchRunnerOptions()
	options.Parallelism = 1

	_, err := fixture.service().RunBench(fixture.runContext, options)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if readError != nil {
		t.Fatalf("expected run.json while the first child ran, got %v", readError)
	}
	if runSeenByFirstChild.Status != benchmodels.BenchRunStatusRunning || runSeenByFirstChild.FinishedAt != nil || len(runSeenByFirstChild.Tasks) != 2 {
		t.Fatalf("expected a running run with two tasks and no finish time, got %+v", runSeenByFirstChild)
	}
	for _, taskRun := range runSeenByFirstChild.Tasks {
		if taskRun.Status != benchmodels.BenchTaskStatusPending {
			t.Errorf("expected task %s pending, got %s", taskRun.TaskID, taskRun.Status)
		}
	}
}

// T19 (R17, R18, R19, R24; E21, E22, E24, E25, E26, finder E01): each infra failure is error_infra with its reason
// and exit code, stdout is saved (empty when the runner got none), the run is incomplete, and the error is
// ErrBenchTasksInfraFailed (exit 9) naming the failed count and run.json, returned with the run.
func TestRunBenchWithInfraFailureReturnsInfraFailedWithTheRun(t *testing.T) {
	fixture := newBenchRunnerFixture(t,
		benchRunnerTask("empty-output-task", benchmodels.BenchCategoryReporting),
		benchRunnerTask("log-line-task", benchmodels.BenchCategoryReporting),
		benchRunnerTask("dependency-task", benchmodels.BenchCategoryInvoicing),
		benchRunnerTask("timeout-task", benchmodels.BenchCategorySocialPosting),
		benchRunnerTask("truncated-task", benchmodels.BenchCategoryLeadEnrichment),
		benchRunnerTask("fine-task", benchmodels.BenchCategorySupportTriage),
	)
	fixture.processRunner.steps["empty-output-task"] = benchRunnerStep{exitCode: 0, stdout: ""}
	fixture.processRunner.steps["log-line-task"] = benchRunnerStep{exitCode: 0, stdout: "level=INFO msg=hello\n"}
	fixture.processRunner.steps["dependency-task"] = benchRunnerStep{exitCode: 9, stdout: "{\"type\":\"error\"}\n"}
	fixture.processRunner.steps["timeout-task"] = benchRunnerStep{err: context.DeadlineExceeded}
	fixture.processRunner.steps["truncated-task"] = benchRunnerStep{exitCode: 0, stdout: benchRunnerJSONStdout, truncated: true}
	expectedOutcomes := map[string]struct {
		reason   benchmodels.BenchInfraReason
		exitCode int
	}{
		"empty-output-task": {reason: benchmodels.BenchInfraReasonMalformedOutput, exitCode: 0},
		"log-line-task":     {reason: benchmodels.BenchInfraReasonMalformedOutput, exitCode: 0},
		"dependency-task":   {reason: benchmodels.BenchInfraReasonDependencyUnavailable, exitCode: 9},
		"timeout-task":      {reason: benchmodels.BenchInfraReasonTimeout, exitCode: -1},
		"truncated-task":    {reason: benchmodels.BenchInfraReasonOutputTruncated, exitCode: 0},
	}

	run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	var infraError *bencherrors.ErrBenchTasksInfraFailed
	if !errors.As(err, &infraError) {
		t.Fatalf("expected ErrBenchTasksInfraFailed, got %v", err)
	}
	if infraError.FailedCount != 5 || infraError.RunID != benchRunnerRunID || !strings.HasSuffix(infraError.SummaryPath, benchRunnerRunFilePath) {
		t.Errorf("expected 5 failed tasks and the run.json path, got %+v", infraError)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("expected exit 9, got %d", sharederrors.ExitCodeFor(err))
	}
	expectedCounts := benchmodels.BenchRunCounts{Completed: 1, ErrorInfra: 5}
	if run == nil || run.Status != benchmodels.BenchRunStatusIncomplete || run.Counts != expectedCounts {
		t.Fatalf("expected an incomplete run with counts %+v, got %+v", expectedCounts, run)
	}
	for taskID, expected := range expectedOutcomes {
		taskRun := benchRunnerTaskRunOf(t, run, taskID)
		if taskRun.Status != benchmodels.BenchTaskStatusErrorInfra || taskRun.InfraReason != expected.reason || taskRun.ExitCode != expected.exitCode {
			t.Errorf("task %s: expected error_infra/%s exit %d, got %+v", taskID, expected.reason, expected.exitCode, taskRun)
		}
	}
	logLineStdout, err := fixture.fileStore.ReadFile(benchRunnerRunFolder + "/log-line-task/stdout.jsonl")
	if err != nil || string(logLineStdout) != "level=INFO msg=hello\n" {
		t.Errorf("expected the log line saved as stdout, got %q (%v)", logLineStdout, err)
	}
	timeoutStdout, err := fixture.fileStore.ReadFile(benchRunnerRunFolder + "/timeout-task/stdout.jsonl")
	if err != nil || len(timeoutStdout) != 0 {
		t.Errorf("expected an empty stdout.jsonl for the timed-out task, got %q (%v)", timeoutStdout, err)
	}
	savedRun := benchRunnerReadSavedRun(t, fixture.fileStore, benchRunnerRunFilePath)
	if savedRun.Status != benchmodels.BenchRunStatusIncomplete || savedRun.Counts != expectedCounts {
		t.Errorf("expected the saved run incomplete, got %+v", savedRun)
	}
}

// T20 (R18; E23, finder E39, Q03): a child that exits 8 (policy refused) or 10 (its own budget abort) with JSONL
// output is a completed task, and the run completes with no error.
func TestRunBenchCountsPolicyRefusalAsCompleted(t *testing.T) {
	for _, exitCode := range []int{8, 10} {
		t.Run(fmt.Sprintf("exit %d", exitCode), func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
			fixture.processRunner.steps["job-search-agent"] = benchRunnerStep{exitCode: exitCode, stdout: benchRunnerJSONStdout}

			run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			taskRun := benchRunnerTaskRunOf(t, run, "job-search-agent")
			if taskRun.Status != benchmodels.BenchTaskStatusCompleted || taskRun.ExitCode != exitCode || taskRun.InfraReason != benchmodels.BenchInfraReasonNone {
				t.Errorf("expected completed with exit %d, got %+v", exitCode, taskRun)
			}
			if run.Status != benchmodels.BenchRunStatusCompleted {
				t.Errorf("expected the run completed, got %s", run.Status)
			}
		})
	}
}

// T21 (R16, R23, R24; E27, finder E02, E03): Ctrl-C during the first task makes it cancelled, the tasks that never
// started are recorded as cancelled with exit -1, run.json says cancelled, and the error is ErrBenchRunCancelled (exit 10).
func TestRunBenchCancelledMidRunMarksRemainingTasksCancelled(t *testing.T) {
	fixture := newBenchRunnerFixture(t,
		benchRunnerTask("first-task", benchmodels.BenchCategoryReporting),
		benchRunnerTask("second-task", benchmodels.BenchCategoryReporting),
		benchRunnerTask("third-task", benchmodels.BenchCategoryReporting),
		benchRunnerTask("fourth-task", benchmodels.BenchCategoryReporting),
	)
	fixture.processRunner.steps["first-task"] = benchRunnerStep{cancelRun: true}
	options := benchRunnerOptions()
	options.Parallelism = 1

	run, err := fixture.service().RunBench(fixture.runContext, options)

	var cancelledError *bencherrors.ErrBenchRunCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrBenchRunCancelled, got %v", err)
	}
	if cancelledError.RunID != benchRunnerRunID || !strings.HasSuffix(cancelledError.SummaryPath, benchRunnerRunFilePath) {
		t.Errorf("expected the run id and run.json path, got %+v", cancelledError)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
		t.Errorf("expected exit 10, got %d", sharederrors.ExitCodeFor(err))
	}
	expectedCounts := benchmodels.BenchRunCounts{Cancelled: 4}
	if run == nil || run.Status != benchmodels.BenchRunStatusCancelled || run.Counts != expectedCounts {
		t.Fatalf("expected a cancelled run with 4 cancelled tasks, got %+v", run)
	}
	for _, taskID := range []string{"first-task", "second-task", "third-task", "fourth-task"} {
		taskRun := benchRunnerTaskRunOf(t, run, taskID)
		if taskRun.Status != benchmodels.BenchTaskStatusCancelled || taskRun.ExitCode != -1 {
			t.Errorf("task %s: expected cancelled with exit -1, got %+v", taskID, taskRun)
		}
		for _, fileName := range []string{"task.json", "stdout.jsonl", "stderr.log"} {
			exists, err := fixture.fileStore.FileExists(benchRunnerRunFolder + "/" + taskID + "/" + fileName)
			if err != nil || !exists {
				t.Errorf("task %s: expected %s saved for a cancelled task (R19, R20), got exists=%v (%v)", taskID, fileName, exists, err)
			}
		}
	}
	if endedLines := strings.Count(fixture.logOutput.String(), "bench task ended"); endedLines != 4 {
		t.Errorf("expected one 'bench task ended' Info line per task, got %d", endedLines)
	}
	if fixture.processRunner.runCount() != 1 {
		t.Errorf("expected only the first child started, got %d", fixture.processRunner.runCount())
	}
	savedRun := benchRunnerReadSavedRun(t, fixture.fileStore, benchRunnerRunFilePath)
	if savedRun.Status != benchmodels.BenchRunStatusCancelled || savedRun.FinishedAt == nil || savedRun.Counts != expectedCounts {
		t.Errorf("expected the saved run cancelled, got %+v", savedRun)
	}
}

// T22 (R22; finder E41): with --parallel 2 and five slow tasks, never more than two children run at once, and every
// task still runs. Run with -race (spec §10).
func TestRunBenchNeverRunsMoreTasksThanParallelism(t *testing.T) {
	taskIDs := []string{"task-one", "task-two", "task-three", "task-four", "task-five"}
	tasks := []benchmodels.BenchTask{}
	for _, taskID := range taskIDs {
		tasks = append(tasks, benchRunnerTask(taskID, benchmodels.BenchCategoryReporting))
	}
	fixture := newBenchRunnerFixture(t, tasks...)
	for _, taskID := range taskIDs {
		fixture.processRunner.steps[taskID] = benchRunnerStep{exitCode: 0, stdout: benchRunnerJSONStdout, sleep: 20 * time.Millisecond}
	}

	run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if fixture.processRunner.maxRunning > 2 || fixture.processRunner.maxRunning < 1 {
		t.Errorf("expected at most 2 children at once, got %d", fixture.processRunner.maxRunning)
	}
	if fixture.processRunner.runCount() != 5 || run.Counts.Completed != 5 {
		t.Errorf("expected all 5 tasks run and completed, got %d runs and %+v", fixture.processRunner.runCount(), run.Counts)
	}
	for index, taskRun := range run.Tasks {
		if taskRun.TaskID != taskIDs[index] {
			t.Errorf("expected task %d to be %s in its own slot, got %s", index, taskIDs[index], taskRun.TaskID)
		}
	}
}

// T23 (R21, R25; E30, E31, finder E12, E31, E32, E33): storage failures: a failing start save starts no task; a
// failing persona write makes the task workspace_failed without starting it; a failing task.json, stdout.jsonl or
// final run.json save is ErrSavingBenchRun (exit 1) wrapping the first save error, which beats exit 9.
func TestRunBenchWithFailingStorageReturnsSavingError(t *testing.T) {
	t.Run("start run.json save fails", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
		fixture.projectStoreOverride = testutil.FailingFileStore{}

		_, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

		benchRunnerRequireSavingError(t, err, "run.json")
		if fixture.processRunner.runCount() != 0 {
			t.Errorf("expected no child started, got %d", fixture.processRunner.runCount())
		}
	})

	t.Run("persona write fails", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
		fixture.fileStore.failingSuffixes["persona.yaml"] = 0

		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

		var infraError *bencherrors.ErrBenchTasksInfraFailed
		if !errors.As(err, &infraError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Fatalf("expected ErrBenchTasksInfraFailed (exit 9), got %v", err)
		}
		benchRunnerRequireWorkspaceFailed(t, fixture, run)
	})

	t.Run("persona and task.json writes fail", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
		fixture.fileStore.failingSuffixes["persona.yaml"] = 0
		fixture.fileStore.failingSuffixes["task.json"] = 0

		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

		benchRunnerRequireSavingError(t, err, "job-search-agent/task.json")
		benchRunnerRequireWorkspaceFailed(t, fixture, run)
		savedRun := benchRunnerReadSavedRun(t, fixture.fileStore, benchRunnerRunFilePath)
		if savedRun.Status != benchmodels.BenchRunStatusIncomplete {
			t.Errorf("expected the final run.json still saved as incomplete, got %s", savedRun.Status)
		}
	})

	t.Run("task.json and the final run.json fail", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
		fixture.fileStore.failingSuffixes["task.json"] = 0
		fixture.fileStore.failingSuffixes["run.json"] = 1

		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

		benchRunnerRequireSavingError(t, err, "job-search-agent/task.json")
		expectedCounts := benchmodels.BenchRunCounts{Completed: 1}
		if run == nil || run.Counts != expectedCounts || run.Status != benchmodels.BenchRunStatusCompleted {
			t.Errorf("expected the run returned with its counts, got %+v", run)
		}
		if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
			t.Errorf("expected the save failures logged, got %q", fixture.logOutput.String())
		}
	})

	t.Run("stdout.jsonl save fails", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
		fixture.fileStore.failingSuffixes["stdout.jsonl"] = 0

		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

		benchRunnerRequireSavingError(t, err, "")
		taskRun := benchRunnerTaskRunOf(t, run, "job-search-agent")
		if taskRun.Status != benchmodels.BenchTaskStatusCompleted {
			t.Errorf("expected the task keep its classified status, got %+v", taskRun)
		}
		savedRun := benchRunnerReadSavedRun(t, fixture.fileStore, benchRunnerRunFilePath)
		if savedRun.Status != benchmodels.BenchRunStatusCompleted || savedRun.FinishedAt == nil {
			t.Errorf("expected the final run.json still saved, got %+v", savedRun)
		}
	})
}

// benchRunnerRequireSavingError checks err is ErrSavingBenchRun (exit 1) around testutil.ErrDiskFull, and that its
// path ends with pathSuffix when one is given.
func benchRunnerRequireSavingError(t *testing.T, err error, pathSuffix string) {
	t.Helper()

	var savingError *bencherrors.ErrSavingBenchRun
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingBenchRun, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit 1 around the storage error, got %d (%v)", sharederrors.ExitCodeFor(err), err)
	}
	if pathSuffix != "" && !strings.HasSuffix(savingError.Path, pathSuffix) {
		t.Errorf("expected the first failed save %q named, got %q", pathSuffix, savingError.Path)
	}
}

// benchRunnerRequireWorkspaceFailed checks the one task is error_infra/workspace_failed and its child never started.
func benchRunnerRequireWorkspaceFailed(t *testing.T, fixture *benchRunnerFixture, run *benchmodels.BenchRun) {
	t.Helper()

	taskRun := benchRunnerTaskRunOf(t, run, "job-search-agent")
	if taskRun.Status != benchmodels.BenchTaskStatusErrorInfra || taskRun.InfraReason != benchmodels.BenchInfraReasonWorkspaceFailed || taskRun.ExitCode != -1 {
		t.Errorf("expected error_infra/workspace_failed with exit -1, got %+v", taskRun)
	}
	if fixture.processRunner.runCount() != 0 {
		t.Errorf("expected the child never started, got %d", fixture.processRunner.runCount())
	}
}

// T24 (R11; E32): a run id whose run.json already exists is ErrBenchRunExists (exit 4) and nothing changes.
func TestRunBenchWithExistingRunIDReturnsBenchRunExists(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	existingContent := []byte("{\"schema_version\": 1, \"run_id\": \"" + benchRunnerRunID + "\"}")
	if err := fixture.fileStore.MemoryFileStore.WriteFile(benchRunnerRunFilePath, existingContent); err != nil {
		t.Fatalf("could not write the earlier run: %v", err)
	}

	run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

	var existsError *bencherrors.ErrBenchRunExists
	if !errors.As(err, &existsError) {
		t.Fatalf("expected ErrBenchRunExists, got %v", err)
	}
	if existsError.RunID != benchRunnerRunID || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict || run != nil {
		t.Errorf("expected run id %s, exit 4 and no run, got %+v, %d, %+v", benchRunnerRunID, existsError, sharederrors.ExitCodeFor(err), run)
	}
	storedContent, err := fixture.fileStore.ReadFile(benchRunnerRunFilePath)
	if err != nil || !bytes.Equal(storedContent, existingContent) {
		t.Errorf("expected the earlier run.json untouched, got %q (%v)", storedContent, err)
	}
	benchRunnerRequireNothingWritten(t, fixture)
}

// T37 (R10, R11; finder E24, E26): a random source that fails, or a store that cannot say whether the run exists, is
// ErrPreparingBenchRun (exit 1), and nothing is written.
func TestRunBenchWithBrokenRunIDSourcesReturnsPreparingBenchRun(t *testing.T) {
	t.Run("random source too short", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
		fixture.randomSource = bytes.NewReader([]byte{0x0a})

		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

		benchRunnerRequirePreparingError(t, err, run)
		benchRunnerRequireNothingWritten(t, fixture)
	})

	t.Run("run exists check fails", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
		fixture.fileStore.existsError = testutil.ErrDiskFull

		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

		benchRunnerRequirePreparingError(t, err, run)
		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the storage error kept, got %v", err)
		}
		benchRunnerRequireNothingWritten(t, fixture)
	})
}

// benchRunnerRequirePreparingError checks err is ErrPreparingBenchRun (exit 1) and no run came back.
func benchRunnerRequirePreparingError(t *testing.T, err error, run *benchmodels.BenchRun) {
	t.Helper()

	var preparingError *bencherrors.ErrPreparingBenchRun
	if !errors.As(err, &preparingError) {
		t.Fatalf("expected ErrPreparingBenchRun, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || run != nil {
		t.Errorf("expected exit 1 and no run, got %d and %+v", sharederrors.ExitCodeFor(err), run)
	}
}

// T25 (R20, R10; E36, finder E40): start, finish and wall time come from the injected clock; a fixed clock gives
// wall 0; a clock in another time zone still gives a UTC run id and UTC times; a clock that goes back gives wall 0.
func TestRunBenchRecordsWallTimeFromTheClock(t *testing.T) {
	testCases := []struct {
		name                string
		clockStart          time.Time
		advance             time.Duration
		expectedWallSeconds float64
		expectedFinishedAt  time.Time
	}{
		{name: "stepping clock", clockStart: testutil.FixedTime, advance: 250 * time.Second, expectedWallSeconds: 250, expectedFinishedAt: testutil.FixedTime.Add(250 * time.Second)},
		{name: "fixed clock", clockStart: testutil.FixedTime, advance: 0, expectedWallSeconds: 0, expectedFinishedAt: testutil.FixedTime},
		{name: "clock in another time zone", clockStart: testutil.FixedTime.In(time.FixedZone("UTC+5", 5*60*60)), advance: 0, expectedWallSeconds: 0, expectedFinishedAt: testutil.FixedTime},
		{name: "clock going back", clockStart: testutil.FixedTime, advance: -10 * time.Second, expectedWallSeconds: 0, expectedFinishedAt: testutil.FixedTime.Add(-10 * time.Second)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
			fixture.clock.now = testCase.clockStart
			fixture.processRunner.steps["job-search-agent"] = benchRunnerStep{exitCode: 0, stdout: benchRunnerJSONStdout, advanceClock: testCase.advance}

			run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if run.RunID != benchRunnerRunID || !run.StartedAt.Equal(testutil.FixedTime) || run.StartedAt.Location() != time.UTC {
				t.Errorf("expected run id %s started at %v UTC, got %s at %v", benchRunnerRunID, testutil.FixedTime, run.RunID, run.StartedAt)
			}
			taskRun := benchRunnerTaskRunOf(t, run, "job-search-agent")
			if taskRun.WallSeconds != testCase.expectedWallSeconds {
				t.Errorf("expected wall %v s, got %v", testCase.expectedWallSeconds, taskRun.WallSeconds)
			}
			if taskRun.StartedAt == nil || !taskRun.StartedAt.Equal(testutil.FixedTime) {
				t.Errorf("expected the task started at %v, got %v", testutil.FixedTime, taskRun.StartedAt)
			}
			if taskRun.FinishedAt == nil || !taskRun.FinishedAt.Equal(testCase.expectedFinishedAt) {
				t.Errorf("expected the task finished at %v, got %v", testCase.expectedFinishedAt, taskRun.FinishedAt)
			}
			savedBytes, err := fixture.fileStore.ReadFile(benchRunnerRunFilePath)
			if err != nil || !strings.Contains(string(savedBytes), "\"started_at\": \"2026-11-28T09:00:00Z\"") {
				t.Errorf("expected UTC times in run.json, got %q (%v)", savedBytes, err)
			}
		})
	}
}

// T40 (R10, R11; E33, finder E25, E46): the same command run twice makes two run folders with different ids and
// leaves the first run.json untouched.
func TestRunBenchTwiceWritesTwoRunFolders(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
	fixture.randomSource = bytes.NewReader([]byte{0x0a, 0x1b, 0x2c, 0xff, 0xee, 0xdd})
	service := fixture.service()

	firstRun, firstError := service.RunBench(fixture.runContext, benchRunnerOptions())
	firstContent, firstReadError := fixture.fileStore.ReadFile(benchRunnerRunFilePath)
	secondRun, secondError := service.RunBench(fixture.runContext, benchRunnerOptions())

	if firstError != nil || secondError != nil || firstReadError != nil {
		t.Fatalf("expected both runs to work, got %v, %v, %v", firstError, secondError, firstReadError)
	}
	if firstRun.RunID != benchRunnerRunID || secondRun.RunID != "run-20261128T090000-ffeedd" {
		t.Errorf("expected two run ids, got %s and %s", firstRun.RunID, secondRun.RunID)
	}
	contentAfterSecondRun, err := fixture.fileStore.ReadFile(benchRunnerRunFilePath)
	if err != nil || !bytes.Equal(firstContent, contentAfterSecondRun) {
		t.Errorf("expected the first run.json untouched, got %v", err)
	}
	exists, err := fixture.fileStore.FileExists(".forge-bench/runs/run-20261128T090000-ffeedd/run.json")
	if err != nil || !exists {
		t.Errorf("expected the second run folder, got exists=%v (%v)", exists, err)
	}
}

// T39 (R04, R05, R07; finder E17, E18): on real folders, a missing tasks folder is exit 3, an empty one is
// ErrNoBenchTasks with a blank filter (exit 3), and a file given as the folder is ErrLoadingBenchTasks (exit 1).
func TestLoadBenchTasksFromRealFolders(t *testing.T) {
	projectDirectory := t.TempDir()
	if err := os.Mkdir(filepath.Join(projectDirectory, "empty-dir"), 0o755); err != nil {
		t.Fatalf("could not make the empty folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projectDirectory, "tasks-file"), []byte("not a folder\n"), 0o644); err != nil {
		t.Fatalf("could not write the file: %v", err)
	}
	testCases := []struct {
		name             string
		tasksDirectory   string
		expectedKind     string
		expectedExitCode int
	}{
		{name: "missing folder", tasksDirectory: "missing-dir", expectedKind: "tasks_not_found", expectedExitCode: 3},
		{name: "empty folder", tasksDirectory: "empty-dir", expectedKind: "no_tasks", expectedExitCode: 3},
		{name: "a file, not a folder", tasksDirectory: "tasks-file", expectedKind: "loading_tasks", expectedExitCode: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBenchRunnerFixture(t)
			fixture.settings.ProjectDirectory = projectDirectory
			fixture.settings.ForgeDirectory = filepath.Join(projectDirectory, ".forge")
			fixture.openTaskDirectoryHook = benchRunnerOpenRealTaskDirectory

			_, err := fixture.service().LoadBenchTasks(testCase.tasksDirectory, "")

			if kind := benchRunnerErrorKind(err); kind != testCase.expectedKind {
				t.Fatalf("expected %s, got %s", testCase.expectedKind, kind)
			}
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(err))
			}
			absoluteFolder := filepath.Join(projectDirectory, testCase.tasksDirectory)
			if !strings.Contains(err.Error(), absoluteFolder) {
				t.Errorf("expected the message to name %q, got %q", absoluteFolder, err.Error())
			}
			var noTasksError *bencherrors.ErrNoBenchTasks
			if errors.As(err, &noTasksError) && (noTasksError.Filter != "" || noTasksError.Source != absoluteFolder) {
				t.Errorf("expected a blank filter and the folder as source, got %+v", noTasksError)
			}
		})
	}
}

// benchRunnerOpenRealTaskDirectory is the production OpenTaskDirectory of spec §8: S59's repository over os.DirFS.
func benchRunnerOpenRealTaskDirectory(absoluteDirectory string) types.BenchTaskRepository {
	return benchrepositories.NewBenchTaskRepository(os.DirFS(absoluteDirectory), ".")
}

// ablationBenchRunnerDependencies builds the S67 runner dependencies on the fixture, exactly as fixture.service() does.
func ablationBenchRunnerDependencies(fixture *benchRunnerFixture) types.BenchRunnerDependencies {
	return types.BenchRunnerDependencies{
		ProcessRunner:          fixture.processRunner,
		BenchRunRepository:     benchrepositories.NewBenchRunRepository(fixture.fileStore),
		EmbeddedTaskRepository: fixture.embeddedRepository,
		OpenTaskDirectory:      fixture.openTaskDirectory,
		LoginService:           fixture.loginService,
		OpenTaskCredentials:    fixture.taskCredentials.Open,
		OpenModelPrices:        fixture.openedPriceFolders.Open,
		Logger:                 slog.New(slog.NewTextHandler(fixture.logOutput, nil)),
		Clock:                  fixture.clock.currentTime,
		RandomSource:           fixture.randomSource,
	}
}

// ablationBenchRunnerService builds the ablated runner (S75 §4.7) on the fixture's fakes.
func ablationBenchRunnerService(fixture *benchRunnerFixture) types.AblatedBenchRunnerService {
	return bench.NewAblatedBenchRunnerService(ablationBenchRunnerDependencies(fixture), fixture.settings)
}

// ablationBenchLogLines returns the "bench task ended" log lines.
func ablationBenchLogLines(logOutput *bytes.Buffer) []string {
	lines := []string{}
	for _, line := range strings.Split(logOutput.String(), "\n") {
		if strings.Contains(line, "bench task ended") {
			lines = append(lines, line)
		}
	}
	return lines
}

// T27 (S75 R05, D15, E08): RunAblatedTasks refuses an unknown ablation with ErrInvalidInput field "ablation"
// (exit 2), writing nothing and starting no child.
func TestRunAblatedTasksWithUnknownAblationWritesNothing(t *testing.T) {
	for _, ablation := range []string{"bogus", "No-Research", " l1-only", "   "} {
		t.Run("ablation ["+ablation+"]", func(t *testing.T) {
			fixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)

			run, err := ablationBenchRunnerService(fixture).RunAblatedTasks(fixture.runContext, benchRunnerOptions(), ablation, benchRunnerTwoTasks())

			if run != nil {
				t.Errorf("expected no run, got %+v", run)
			}
			ablationRequireInvalidAblation(t, err)
			benchRunnerRequireNothingWritten(t, fixture)
		})
	}
}

// T28 (S75 R06, R07, D14; finder E21): every child of an ablated run gets "--ablation <name>" right after "exec",
// with the rest of the argv, the environment and the timeout exactly as RunTasks sends them, and the per-task log
// line carries ablation=<name>.
func TestRunAblatedTasksPassesTheAblationToEveryChild(t *testing.T) {
	plainFixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	ablatedFixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	_, plainError := plainFixture.service().RunTasks(plainFixture.runContext, benchRunnerOptions(), benchRunnerTwoTasks())

	run, err := ablationBenchRunnerService(ablatedFixture).RunAblatedTasks(ablatedFixture.runContext, benchRunnerOptions(), "l1-only", benchRunnerTwoTasks())

	if plainError != nil || err != nil {
		t.Fatalf("expected both runs to finish, got %v and %v", plainError, err)
	}
	if run == nil || len(run.Tasks) != 2 {
		t.Fatalf("expected a run of two tasks, got %+v", run)
	}
	for _, task := range benchRunnerTwoTasks() {
		plainRequest, plainFound := plainFixture.processRunner.requestFor(task.ID)
		ablatedRequest, ablatedFound := ablatedFixture.processRunner.requestFor(task.ID)
		if !plainFound || !ablatedFound {
			t.Fatalf("expected a child for %s in both runs", task.ID)
		}
		expectedCommand := bench.WithAblationArgument(plainRequest.Command, "l1-only")
		if !reflect.DeepEqual(ablatedRequest.Command, expectedCommand) {
			t.Errorf("task %s: expected argv %q, got %q", task.ID, expectedCommand, ablatedRequest.Command)
		}
		if len(ablatedRequest.Command) < 4 || ablatedRequest.Command[1] != "exec" || ablatedRequest.Command[2] != "--ablation" || ablatedRequest.Command[3] != "l1-only" {
			t.Errorf("task %s: expected --ablation l1-only right after exec, got %q", task.ID, ablatedRequest.Command)
		}
		if !reflect.DeepEqual(ablatedRequest.Env, plainRequest.Env) || ablatedRequest.Timeout != plainRequest.Timeout ||
			ablatedRequest.WorkingDirectory != plainRequest.WorkingDirectory {
			t.Errorf("task %s: expected environment, timeout and folder unchanged", task.ID)
		}
	}
	logLines := ablationBenchLogLines(ablatedFixture.logOutput)
	if len(logLines) != 2 {
		t.Fatalf("expected two 'bench task ended' lines, got %q", logLines)
	}
	for _, line := range logLines {
		if !strings.Contains(line, "ablation=l1-only") {
			t.Errorf("expected ablation=l1-only on %q", line)
		}
	}
}

// T29 (S75 R05, R07, E03): RunTasks is RunAblatedTasks without an ablation: the argv is S67's with no
// "--ablation", and no log line has an "ablation" key; a blank ablation sends exactly the same argv.
func TestRunTasksIsRunAblatedTasksWithoutAblation(t *testing.T) {
	plainFixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)
	blankFixture := newBenchRunnerFixture(t, benchRunnerTwoTasks()...)

	_, plainError := plainFixture.service().RunTasks(plainFixture.runContext, benchRunnerOptions(), benchRunnerTwoTasks())
	_, blankError := ablationBenchRunnerService(blankFixture).RunAblatedTasks(blankFixture.runContext, benchRunnerOptions(), "", benchRunnerTwoTasks())

	if plainError != nil || blankError != nil {
		t.Fatalf("expected both runs to finish, got %v and %v", plainError, blankError)
	}
	for _, task := range benchRunnerTwoTasks() {
		plainRequest, _ := plainFixture.processRunner.requestFor(task.ID)
		blankRequest, _ := blankFixture.processRunner.requestFor(task.ID)
		if len(plainRequest.Command) < 3 || plainRequest.Command[1] != "exec" || plainRequest.Command[2] != "--json" {
			t.Errorf("task %s: expected the S67 argv, got %q", task.ID, plainRequest.Command)
		}
		for _, argument := range plainRequest.Command {
			if argument == "--ablation" {
				t.Errorf("task %s: expected no --ablation, got %q", task.ID, plainRequest.Command)
			}
		}
		if !reflect.DeepEqual(blankRequest.Command, plainRequest.Command) {
			t.Errorf("task %s: expected a blank ablation to send %q, got %q", task.ID, plainRequest.Command, blankRequest.Command)
		}
	}
	for _, logOutput := range []*bytes.Buffer{plainFixture.logOutput, blankFixture.logOutput} {
		if strings.Contains(logOutput.String(), "ablation=") {
			t.Errorf("expected no ablation key in the log, got:\n%s", logOutput.String())
		}
	}
}
