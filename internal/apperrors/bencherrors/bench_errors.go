package bencherrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrForgeBinaryUnavailable means the forge binary a bench run would start cannot be found or run.
type ErrForgeBinaryUnavailable struct {
	Path string
	Err  error
}

// NewErrForgeBinaryUnavailable creates an ErrForgeBinaryUnavailable.
func NewErrForgeBinaryUnavailable(path string, err error) error {
	return &ErrForgeBinaryUnavailable{Path: path, Err: err}
}

func (e *ErrForgeBinaryUnavailable) Error() string {
	return fmt.Sprintf("forge binary %q cannot be run: %v", e.Path, e.Err)
}

func (e *ErrForgeBinaryUnavailable) Unwrap() error     { return e.Err }
func (e *ErrForgeBinaryUnavailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrForgeBinaryUnavailable) ErrorCode() string { return "forge_binary_unavailable" }

// ErrBenchTasksNotFound means the bench task source (embedded or a folder) does not exist.
type ErrBenchTasksNotFound struct {
	Source string
	Err    error
}

// NewErrBenchTasksNotFound creates an ErrBenchTasksNotFound.
func NewErrBenchTasksNotFound(source string, err error) error {
	return &ErrBenchTasksNotFound{Source: source, Err: err}
}

func (e *ErrBenchTasksNotFound) Error() string {
	return fmt.Sprintf("no bench tasks found in %s", e.Source)
}

func (e *ErrBenchTasksNotFound) Unwrap() error     { return e.Err }
func (e *ErrBenchTasksNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrBenchTasksNotFound) ErrorCode() string { return "bench_tasks_not_found" }

// ErrInvalidBenchTask means one bench task breaks a rule (bad file, unknown enum value, bad persona, duplicate id).
type ErrInvalidBenchTask struct {
	TaskID string
	Reason string
	Err    error
}

// NewErrInvalidBenchTask creates an ErrInvalidBenchTask. cause may be nil.
func NewErrInvalidBenchTask(taskID string, reason string, cause error) error {
	return &ErrInvalidBenchTask{TaskID: taskID, Reason: reason, Err: cause}
}

func (e *ErrInvalidBenchTask) Error() string {
	return fmt.Sprintf("bench task %q: %s", e.TaskID, e.Reason)
}

func (e *ErrInvalidBenchTask) Unwrap() error     { return e.Err }
func (e *ErrInvalidBenchTask) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrInvalidBenchTask) ErrorCode() string { return "bench_task_invalid" }

// ErrLoadingBenchTasks wraps any other failure while reading bench tasks.
type ErrLoadingBenchTasks struct {
	Source string
	Err    error
}

// NewErrLoadingBenchTasks creates an ErrLoadingBenchTasks.
func NewErrLoadingBenchTasks(source string, err error) error {
	return &ErrLoadingBenchTasks{Source: source, Err: err}
}

func (e *ErrLoadingBenchTasks) Error() string {
	return fmt.Sprintf("could not load bench tasks from %s: %v", e.Source, e.Err)
}

func (e *ErrLoadingBenchTasks) Unwrap() error     { return e.Err }
func (e *ErrLoadingBenchTasks) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingBenchTasks) ErrorCode() string { return "bench_tasks_load_failed" }

// ErrNoBenchTasks means no bench task is left to run after the filter.
type ErrNoBenchTasks struct {
	Filter string
	Source string
}

// NewErrNoBenchTasks creates an ErrNoBenchTasks.
func NewErrNoBenchTasks(filter string, source string) error {
	return &ErrNoBenchTasks{Filter: filter, Source: source}
}

func (e *ErrNoBenchTasks) Error() string {
	return fmt.Sprintf("no bench task in %s matches filter %q", e.Source, e.Filter)
}

func (e *ErrNoBenchTasks) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNoBenchTasks) ErrorCode() string { return "bench_tasks_none_match" }

// ErrPreparingBenchRun means the run id could not be made or checked.
type ErrPreparingBenchRun struct {
	Err error
}

// NewErrPreparingBenchRun creates an ErrPreparingBenchRun.
func NewErrPreparingBenchRun(err error) error {
	return &ErrPreparingBenchRun{Err: err}
}

func (e *ErrPreparingBenchRun) Error() string {
	return fmt.Sprintf("could not prepare the bench run: %v", e.Err)
}

func (e *ErrPreparingBenchRun) Unwrap() error     { return e.Err }
func (e *ErrPreparingBenchRun) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPreparingBenchRun) ErrorCode() string { return "bench_run_prepare_failed" }

// ErrBenchRunExists means a run.json with this run id is already saved.
type ErrBenchRunExists struct {
	RunID string
}

// NewErrBenchRunExists creates an ErrBenchRunExists.
func NewErrBenchRunExists(runID string) error {
	return &ErrBenchRunExists{RunID: runID}
}

func (e *ErrBenchRunExists) Error() string {
	return fmt.Sprintf("bench run %s already exists", e.RunID)
}

func (e *ErrBenchRunExists) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrBenchRunExists) ErrorCode() string { return "bench_run_exists" }

// ErrSavingBenchRun wraps the first failure while saving a bench run file.
type ErrSavingBenchRun struct {
	Path string
	Err  error
}

// NewErrSavingBenchRun creates an ErrSavingBenchRun.
func NewErrSavingBenchRun(path string, err error) error {
	return &ErrSavingBenchRun{Path: path, Err: err}
}

func (e *ErrSavingBenchRun) Error() string {
	return fmt.Sprintf("could not save %s: %v", e.Path, e.Err)
}

func (e *ErrSavingBenchRun) Unwrap() error     { return e.Err }
func (e *ErrSavingBenchRun) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingBenchRun) ErrorCode() string { return "bench_run_save_failed" }

// ErrUnsupportedBenchRunVersion means run.json has a schema version this binary cannot read.
// Supported is the version this binary reads (models.CurrentBenchRunSchemaVersion).
type ErrUnsupportedBenchRunVersion struct {
	Path      string
	Version   int
	Supported int
}

// NewErrUnsupportedBenchRunVersion creates an ErrUnsupportedBenchRunVersion.
func NewErrUnsupportedBenchRunVersion(path string, version int, supported int) error {
	return &ErrUnsupportedBenchRunVersion{Path: path, Version: version, Supported: supported}
}

func (e *ErrUnsupportedBenchRunVersion) Error() string {
	return fmt.Sprintf("%s has schema_version %d; this forge reads %d", e.Path, e.Version, e.Supported)
}

func (e *ErrUnsupportedBenchRunVersion) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedBenchRunVersion) ErrorCode() string { return "bench_run_version_unsupported" }

// ErrBenchRunFileInvalid means a run.json exists but cannot be read as a bench run, for example corrupt JSON.
type ErrBenchRunFileInvalid struct {
	Path   string
	Reason string
	Err    error
}

// NewErrBenchRunFileInvalid creates an ErrBenchRunFileInvalid. cause may be nil.
func NewErrBenchRunFileInvalid(path string, reason string, cause error) error {
	return &ErrBenchRunFileInvalid{Path: path, Reason: reason, Err: cause}
}

func (e *ErrBenchRunFileInvalid) Error() string {
	return fmt.Sprintf("%s: %s", e.Path, e.Reason)
}

func (e *ErrBenchRunFileInvalid) Unwrap() error     { return e.Err }
func (e *ErrBenchRunFileInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrBenchRunFileInvalid) ErrorCode() string { return "bench_run_file_invalid" }

// ErrBenchTasksInfraFailed means at least one bench task hit an infrastructure error; the run was still saved.
type ErrBenchTasksInfraFailed struct {
	RunID       string
	FailedCount int
	SummaryPath string
}

// NewErrBenchTasksInfraFailed creates an ErrBenchTasksInfraFailed.
func NewErrBenchTasksInfraFailed(runID string, failedCount int, summaryPath string) error {
	return &ErrBenchTasksInfraFailed{RunID: runID, FailedCount: failedCount, SummaryPath: summaryPath}
}

func (e *ErrBenchTasksInfraFailed) Error() string {
	return fmt.Sprintf("%d bench task(s) hit an infrastructure error; see %s", e.FailedCount, e.SummaryPath)
}

func (e *ErrBenchTasksInfraFailed) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrBenchTasksInfraFailed) ErrorCode() string { return "bench_tasks_infra_failed" }

// ErrBenchRunCancelled means the bench run was cancelled (Ctrl-C) before every task ended.
type ErrBenchRunCancelled struct {
	RunID       string
	SummaryPath string
}

// NewErrBenchRunCancelled creates an ErrBenchRunCancelled.
func NewErrBenchRunCancelled(runID string, summaryPath string) error {
	return &ErrBenchRunCancelled{RunID: runID, SummaryPath: summaryPath}
}

func (e *ErrBenchRunCancelled) Error() string {
	return fmt.Sprintf("bench run %s was cancelled; see %s", e.RunID, e.SummaryPath)
}

func (e *ErrBenchRunCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrBenchRunCancelled) ErrorCode() string { return "bench_run_cancelled" }
