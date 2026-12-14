package bencherrors_test

import (
	"errors"
	"testing"

	bencherrors "harness_cli/internal/apperrors/bencherrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errBenchErrorsTestCause is the wrapped cause of the bench runner error tests.
var errBenchErrorsTestCause = errors.New("disk full")

// S67 §4.7 (review F05): every bench runner error has its documented error code, exit code and message, and a
// wrapping error unwraps to its cause, so scripts and S70 can rely on them.
func TestBenchErrorsHaveTheDocumentedCodesAndMessages(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
		expectedCause    error // nil = the error wraps nothing
	}{
		{"forge binary unavailable", bencherrors.NewErrForgeBinaryUnavailable("/opt/forge", errBenchErrorsTestCause), "forge_binary_unavailable", sharederrors.ExitCodeDependencyUnavailable, `forge binary "/opt/forge" cannot be run: disk full`, errBenchErrorsTestCause},
		{"bench tasks not found", bencherrors.NewErrBenchTasksNotFound("embedded tasks", errBenchErrorsTestCause), "bench_tasks_not_found", sharederrors.ExitCodeNotFound, "no bench tasks found in embedded tasks", errBenchErrorsTestCause},
		{"invalid bench task", bencherrors.NewErrInvalidBenchTask("job-search-agent", "request is blank", errBenchErrorsTestCause), "bench_task_invalid", sharederrors.ExitCodeInvalidInput, `bench task "job-search-agent": request is blank`, errBenchErrorsTestCause},
		{"loading bench tasks", bencherrors.NewErrLoadingBenchTasks("/data/tasks", errBenchErrorsTestCause), "bench_tasks_load_failed", sharederrors.ExitCodeInternalError, "could not load bench tasks from /data/tasks: disk full", errBenchErrorsTestCause},
		{"no bench tasks", bencherrors.NewErrNoBenchTasks("nothing", "embedded tasks"), "bench_tasks_none_match", sharederrors.ExitCodeNotFound, `no bench task in embedded tasks matches filter "nothing"`, nil},
		{"preparing bench run", bencherrors.NewErrPreparingBenchRun(errBenchErrorsTestCause), "bench_run_prepare_failed", sharederrors.ExitCodeInternalError, "could not prepare the bench run: disk full", errBenchErrorsTestCause},
		{"bench run exists", bencherrors.NewErrBenchRunExists("run-20261128T090000-0a1b2c"), "bench_run_exists", sharederrors.ExitCodeConflict, "bench run run-20261128T090000-0a1b2c already exists", nil},
		{"saving bench run", bencherrors.NewErrSavingBenchRun(".forge-bench/runs/r/run.json", errBenchErrorsTestCause), "bench_run_save_failed", sharederrors.ExitCodeInternalError, "could not save .forge-bench/runs/r/run.json: disk full", errBenchErrorsTestCause},
		{"unsupported bench run version", bencherrors.NewErrUnsupportedBenchRunVersion(".forge-bench/runs/r/run.json", 2, 1), "bench_run_version_unsupported", sharederrors.ExitCodeInternalError, ".forge-bench/runs/r/run.json has schema_version 2; this forge reads 1", nil},
		{"bench tasks infra failed", bencherrors.NewErrBenchTasksInfraFailed("r", 2, ".forge-bench/runs/r/run.json"), "bench_tasks_infra_failed", sharederrors.ExitCodeDependencyUnavailable, "2 bench task(s) hit an infrastructure error; see .forge-bench/runs/r/run.json", nil},
		{"bench run cancelled", bencherrors.NewErrBenchRunCancelled("r", ".forge-bench/runs/r/run.json"), "bench_run_cancelled", sharederrors.ExitCodeCancelled, "bench run r was cancelled; see .forge-bench/runs/r/run.json", nil},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })
			cause := errors.Unwrap(testCase.err)

			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedCode, testCase.err)
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if !errors.Is(cause, testCase.expectedCause) {
				t.Errorf("expected Unwrap to give %v, got %v", testCase.expectedCause, cause)
			}
		})
	}
}
