package bench

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"path/filepath"
	"strings"
	"time"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/shared"
)

// The defaults and limits of forge bench run (spec S67 §4.6).
const (
	DefaultBenchOutputDirectory = ".forge-bench"
	DefaultBenchParallelism     = 2
	MaxBenchParallelism         = 8
	DefaultBenchTaskTimeout     = 30 * time.Minute
	MinBenchTaskTimeout         = time.Minute
	MaxBenchTaskTimeout         = 6 * time.Hour
	maxBenchFilterLength        = 100
)

// benchEmbeddedTaskSource names the embedded seed tasks in messages.
const benchEmbeddedTaskSource = "embedded tasks"

// benchExitCodeNotExited is the exit code of a child that never started or did not exit by itself.
const benchExitCodeNotExited = -1

// BenchRunnerService runs ForgeBench tasks through forge exec, one isolated folder per task.
// It keeps no state of its own between calls, so two RunTasks calls may run at the same time (S70 --workers);
// each call gets its own random run id and writes only its own run folder.
type BenchRunnerService interface {
	// LoadBenchTasks reads, filters and checks tasks (R04–R08).
	LoadBenchTasks(tasksDirectory string, filter string) ([]benchmodels.BenchTask, error)
	// RunBench is LoadBenchTasks followed by RunTasks.
	RunBench(ctx context.Context, options benchmodels.BenchRunOptions) (*benchmodels.BenchRun, error)
	// RunTasks runs the given tasks in the given order (S70 passes its own order).
	RunTasks(ctx context.Context, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error)
}

// AblatedBenchRunnerService runs ForgeBench tasks with one part of Forge switched off in every child (S75 D13).
// It is a second interface over the same runner, so BenchRunnerService stays as S67 wrote it.
type AblatedBenchRunnerService interface {
	// RunAblatedTasks is RunTasks with "--ablation <name>" given to every child forge exec; "" behaves like RunTasks.
	RunAblatedTasks(ctx context.Context, options benchmodels.BenchRunOptions, ablation string, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error)
}

// BenchRunnerDependencies are the ports the runner needs.
type BenchRunnerDependencies struct {
	ProcessRunner          processadapters.ProcessRunner
	BenchRunRepository     benchrepositories.BenchRunRepository
	EmbeddedTaskRepository benchrepositories.BenchTaskRepository                                // assets.BenchTaskFiles, assets.BenchTaskDirectory
	OpenTaskDirectory      func(absoluteDirectory string) benchrepositories.BenchTaskRepository // NewBenchTaskRepository(os.DirFS(dir), ".")
	// LoginService gives the user's saved OpenRouter key; each task gets a copy in its own forge folder (ADR 0008).
	LoginService shared.LoginService
	// OpenTaskCredentials opens the credentials of a task's forge folder (NewCredentialsRepository on a LocalFileStore).
	OpenTaskCredentials func(absoluteForgeDirectory string) sharedrepositories.CredentialsRepository
	Logger              *slog.Logger
	Clock               func() time.Time
	RandomSource        io.Reader // crypto/rand.Reader in production
}

// BenchRunnerSettings are fixed for the process. All paths are absolute.
type BenchRunnerSettings struct {
	ProjectDirectory string   // absolute FORGE_PROJECT_DIR
	ForgeDirectory   string   // absolute FORGE_DIR (out must not be inside it)
	ForgeBinaryPath  string   // os.Executable()
	BaseEnvironment  []string // os.Environ()
}

type benchRunnerService struct {
	processRunner          processadapters.ProcessRunner
	benchRunRepository     benchrepositories.BenchRunRepository
	embeddedTaskRepository benchrepositories.BenchTaskRepository
	openTaskDirectory      func(absoluteDirectory string) benchrepositories.BenchTaskRepository
	loginService           shared.LoginService
	openTaskCredentials    func(absoluteForgeDirectory string) sharedrepositories.CredentialsRepository
	logger                 *slog.Logger
	clock                  func() time.Time
	randomSource           io.Reader
	settings               BenchRunnerSettings
}

// NewBenchRunnerService builds the runner.
func NewBenchRunnerService(dependencies BenchRunnerDependencies, settings BenchRunnerSettings) BenchRunnerService {
	return newBenchRunner(dependencies, settings)
}

// NewAblatedBenchRunnerService builds the same runner, seen through its ablated interface (S75 §4.7).
func NewAblatedBenchRunnerService(dependencies BenchRunnerDependencies, settings BenchRunnerSettings) AblatedBenchRunnerService {
	return newBenchRunner(dependencies, settings)
}

// newBenchRunner builds the one runner struct both constructors return.
func newBenchRunner(dependencies BenchRunnerDependencies, settings BenchRunnerSettings) *benchRunnerService {
	return &benchRunnerService{
		processRunner:          dependencies.ProcessRunner,
		benchRunRepository:     dependencies.BenchRunRepository,
		embeddedTaskRepository: dependencies.EmbeddedTaskRepository,
		openTaskDirectory:      dependencies.OpenTaskDirectory,
		loginService:           dependencies.LoginService,
		openTaskCredentials:    dependencies.OpenTaskCredentials,
		logger:                 dependencies.Logger,
		clock:                  dependencies.Clock,
		randomSource:           dependencies.RandomSource,
		settings:               settings,
	}
}

// RunBench checks the options, loads the tasks and runs them (forge bench run).
func (service *benchRunnerService) RunBench(ctx context.Context, options benchmodels.BenchRunOptions) (*benchmodels.BenchRun, error) {
	// 1. Check the options before any task is read.
	if err := service.guardBenchRunOptions(options); err != nil {
		return nil, service.logBenchFailure(err, "")
	}
	// 2. Load, filter and check the tasks.
	tasks, err := service.LoadBenchTasks(options.TasksDirectory, options.Filter)
	if err != nil {
		return nil, err
	}
	// 3. Run them.
	return service.RunTasks(ctx, options, tasks)
}

// LoadBenchTasks reads every task of the source, keeps the ones the filter names and checks them (R04–R08).
func (service *benchRunnerService) LoadBenchTasks(tasksDirectory string, filter string) ([]benchmodels.BenchTask, error) {
	// 1. Choose where the tasks come from: the embedded seed tasks or a folder.
	source := service.benchTaskSourceName(tasksDirectory)
	taskRepository := service.benchTaskRepositoryFor(tasksDirectory, source)
	// 2. Read every task, in the order the repository lists them.
	tasks, err := readAllBenchTasks(taskRepository, source)
	if err != nil {
		return nil, service.logBenchFailure(err, "")
	}
	// 3. Keep the tasks the filter names, and check them.
	keptTasks := filterBenchTasks(tasks, filter)
	if err := guardBenchTaskList(keptTasks, filter, source); err != nil {
		return nil, service.logBenchFailure(err, "")
	}
	return keptTasks, nil
}

// RunTasks runs the given tasks, each in its own folder, and saves run.json at the start and at the end.
func (service *benchRunnerService) RunTasks(ctx context.Context, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
	return service.runTasksWithAblation(ctx, options, "", tasks)
}

// RunAblatedTasks runs the given tasks like RunTasks, with the ablation passed to every child forge exec (S75 R05).
func (service *benchRunnerService) RunAblatedTasks(ctx context.Context, options benchmodels.BenchRunOptions, ablation string, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
	return service.runTasksWithAblation(ctx, options, ablation, tasks)
}

// runTasksWithAblation is the story of one bench run; a blank ablation is a plain S67 run.
func (service *benchRunnerService) runTasksWithAblation(ctx context.Context, options benchmodels.BenchRunOptions, ablation string, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
	// 1. Check the options, the ablation and the tasks again: S70 calls RunTasks directly.
	if err := service.guardBenchRunOptions(options); err != nil {
		return nil, service.logBenchFailure(err, "")
	}
	if err := shared.CheckAblationName(ablation); err != nil {
		return nil, service.logBenchFailure(err, "")
	}
	if err := guardBenchTaskList(tasks, options.Filter, service.benchTaskSourceName(options.TasksDirectory)); err != nil {
		return nil, service.logBenchFailure(err, "")
	}
	// 2. Check that the forge binary can be run.
	binaryPath := service.absoluteBenchBinaryPath(options.BinaryPath)
	if err := service.guardForgeBinaryRunnable(binaryPath); err != nil {
		return nil, service.logBenchFailure(err, "")
	}
	// 3. Make a new run id and make sure no saved run uses it.
	startedAt := service.clock().UTC()
	runID, err := deploy.NewLiveRunID(startedAt, service.randomSource)
	if err != nil {
		return nil, service.logBenchFailure(bencherrors.NewErrPreparingBenchRun(err), "")
	}
	if err := service.guardBenchRunIsNew(options.OutputDirectory, runID); err != nil {
		return nil, service.logBenchFailure(err, runID)
	}
	// 4. Save run.json with status running and every task pending, before any task starts.
	run := newRunningBenchRun(runID, startedAt, options, binaryPath, tasks)
	if err := service.benchRunRepository.SaveBenchRun(options.OutputDirectory, *run); err != nil {
		savingError := bencherrors.NewErrSavingBenchRun(BenchRunFilePath(options.OutputDirectory, runID), err)
		return nil, service.logBenchFailure(savingError, runID)
	}
	// 5. Run every task, at most options.Parallelism at once.
	taskRuns, firstSaveError := service.runAllBenchTasks(ctx, run, tasks, options, binaryPath, ablation)
	// 6. Record the result and save the final run.json, even when a task's files could not be saved.
	finishBenchRun(run, taskRuns, ctx.Err(), service.clock().UTC())
	if err := service.benchRunRepository.SaveBenchRun(options.OutputDirectory, *run); err != nil {
		savingError := bencherrors.NewErrSavingBenchRun(BenchRunFilePath(options.OutputDirectory, runID), err)
		firstSaveError = service.keepFirstSaveError(firstSaveError, savingError, runID)
	}
	// 7. Return the run with the error its saves or its final status call for.
	if firstSaveError != nil {
		return run, firstSaveError
	}
	return run, service.logBenchFailure(benchRunStatusError(run), runID)
}

// logBenchFailure logs a typed error once, with the task id when the error names one, and returns it;
// a nil error is returned as is.
func (service *benchRunnerService) logBenchFailure(err error, runID string) error {
	if err == nil {
		return nil
	}
	service.logger.Error("bench run failed", "run_id", runID, "task_id", benchFailureTaskID(err), "error", err)
	return err
}

// benchFailureTaskID is the task an ErrInvalidBenchTask names, or "" for any other error.
func benchFailureTaskID(err error) string {
	var invalidTaskError *bencherrors.ErrInvalidBenchTask
	if errors.As(err, &invalidTaskError) {
		return invalidTaskError.TaskID
	}
	return ""
}

// benchTaskSourceName is "embedded tasks" or the absolute tasks folder.
func (service *benchRunnerService) benchTaskSourceName(tasksDirectory string) string {
	if tasksDirectory == "" {
		return benchEmbeddedTaskSource
	}
	if filepath.IsAbs(tasksDirectory) {
		return filepath.Clean(tasksDirectory)
	}
	return filepath.Join(service.settings.ProjectDirectory, tasksDirectory)
}

// benchTaskRepositoryFor returns the embedded repository, or one opened on the absolute tasks folder.
func (service *benchRunnerService) benchTaskRepositoryFor(tasksDirectory string, source string) benchrepositories.BenchTaskRepository {
	if tasksDirectory == "" {
		return service.embeddedTaskRepository
	}
	return service.openTaskDirectory(source)
}

// readAllBenchTasks lists the task ids once and reads every task in that order (R05).
func readAllBenchTasks(taskRepository benchrepositories.BenchTaskRepository, source string) ([]benchmodels.BenchTask, error) {
	taskIDs, err := taskRepository.ListTaskIDs()
	if err != nil {
		return nil, benchTaskLoadError(source, "", err)
	}
	tasks := []benchmodels.BenchTask{}
	for _, taskID := range taskIDs {
		task, err := taskRepository.FindTask(taskID)
		if err != nil {
			return nil, benchTaskLoadError(source, taskID, err)
		}
		tasks = append(tasks, *task)
	}
	return tasks, nil
}

// benchTaskLoadError turns a repository error into the typed error of R05.
// A bad task file found while listing has no task id yet, so its file path names it instead.
func benchTaskLoadError(source string, taskID string, err error) error {
	var fileError *bencherrors.ErrBenchTaskFileInvalid
	if errors.As(err, &fileError) && taskID == "" {
		return bencherrors.NewErrInvalidBenchTask(fileError.Path, fileError.Reason, err)
	}
	if errors.As(err, &fileError) {
		return bencherrors.NewErrInvalidBenchTask(taskID, fileError.Error(), err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return bencherrors.NewErrBenchTasksNotFound(source, err)
	}
	return bencherrors.NewErrLoadingBenchTasks(source, err)
}

// filterBenchTasks keeps a task when a comma-separated term equals its id or its category (R06).
// A filter with only blank terms keeps every task.
func filterBenchTasks(tasks []benchmodels.BenchTask, filter string) []benchmodels.BenchTask {
	terms := []string{}
	for _, term := range strings.Split(filter, ",") {
		trimmedTerm := strings.TrimSpace(term)
		if trimmedTerm != "" {
			terms = append(terms, trimmedTerm)
		}
	}
	if len(terms) == 0 {
		return tasks
	}
	keptTasks := []benchmodels.BenchTask{}
	for _, task := range tasks {
		if benchRunnerListHolds(terms, task.ID) || benchRunnerListHolds(terms, task.Category) {
			keptTasks = append(keptTasks, task)
		}
	}
	return keptTasks
}

// absoluteBenchBinaryPath uses the running forge binary when none is given and makes a relative one absolute (R02).
func (service *benchRunnerService) absoluteBenchBinaryPath(binaryPath string) string {
	if binaryPath == "" {
		binaryPath = service.settings.ForgeBinaryPath
	}
	if binaryPath == "" || filepath.IsAbs(binaryPath) {
		return binaryPath
	}
	return filepath.Join(service.settings.ProjectDirectory, binaryPath)
}

// BenchRunFilePath returns "<out>/runs/<run-id>/run.json", the file a run is summarised in (also printed by forge bench run).
func BenchRunFilePath(outputDirectory string, runID string) string {
	return path.Join(benchrepositories.BenchRunFolder(outputDirectory, runID), benchrepositories.BenchRunFileName)
}

// newRunningBenchRun builds the run.json saved before any task starts: status running, every task pending.
func newRunningBenchRun(runID string, startedAt time.Time, options benchmodels.BenchRunOptions, binaryPath string, tasks []benchmodels.BenchTask) *benchmodels.BenchRun {
	pendingTasks := []benchmodels.BenchTaskRun{}
	for _, task := range tasks {
		pendingTasks = append(pendingTasks, newPendingBenchTaskRun(runID, task, options.OutputDirectory))
	}
	return &benchmodels.BenchRun{
		SchemaVersion:      benchmodels.CurrentBenchRunSchemaVersion,
		RunID:              runID,
		Label:              options.Label,
		Status:             benchmodels.BenchRunStatusRunning,
		BinaryPath:         binaryPath,
		TasksDirectory:     options.TasksDirectory,
		Filter:             options.Filter,
		OutputDirectory:    options.OutputDirectory,
		Parallelism:        options.Parallelism,
		TaskTimeoutSeconds: int(options.TaskTimeout / time.Second),
		StartedAt:          startedAt,
		Tasks:              pendingTasks,
	}
}

// newPendingBenchTaskRun is a task that has not run yet; its exit code is -1 until a child exits.
func newPendingBenchTaskRun(runID string, task benchmodels.BenchTask, outputDirectory string) benchmodels.BenchTaskRun {
	return benchmodels.BenchTaskRun{
		SchemaVersion: benchmodels.CurrentBenchRunSchemaVersion,
		RunID:         runID,
		TaskID:        task.ID,
		Category:      task.Category,
		Difficulty:    task.Difficulty,
		Status:        benchmodels.BenchTaskStatusPending,
		ExitCode:      benchExitCodeNotExited,
		TaskFolder:    benchrepositories.BenchTaskFolder(outputDirectory, runID, task.ID),
	}
}

// runAllBenchTasks runs every task through RunBounded; each job writes only its own slot (R22).
// A task RunBounded never started (the run was cancelled) still goes through runOneBenchTask, which sees the
// cancelled context and records it as cancelled with its empty output files, task.json and log line (R16, R19, R20).
// It returns the results in task order and the first save error, in task order.
func (service *benchRunnerService) runAllBenchTasks(ctx context.Context, run *benchmodels.BenchRun, tasks []benchmodels.BenchTask, options benchmodels.BenchRunOptions, binaryPath string, ablation string) ([]benchmodels.BenchTaskRun, error) {
	taskRuns := make([]benchmodels.BenchTaskRun, len(tasks))
	jobs := []func(context.Context) error{}
	for index := range tasks {
		taskIndex := index
		jobs = append(jobs, func(jobContext context.Context) error {
			taskRun, saveError := service.runOneBenchTask(jobContext, run, tasks[taskIndex], options, binaryPath, ablation)
			taskRuns[taskIndex] = taskRun
			return saveError
		})
	}
	jobErrors := shared.RunBounded(ctx, jobs, options.Parallelism)

	var firstSaveError error
	for index := range tasks {
		if taskRuns[index].TaskID == "" {
			taskRuns[index], jobErrors[index] = service.runOneBenchTask(ctx, run, tasks[index], options, binaryPath, ablation)
		}
		if firstSaveError == nil {
			firstSaveError = jobErrors[index]
		}
	}
	return taskRuns, firstSaveError
}

// runOneBenchTask runs one task in its own folder and saves its files. The error is only a save failure (R25).
func (service *benchRunnerService) runOneBenchTask(ctx context.Context, run *benchmodels.BenchRun, task benchmodels.BenchTask, options benchmodels.BenchRunOptions, binaryPath string, ablation string) (benchmodels.BenchTaskRun, error) {
	// 1. Plan the task's folders and its environment, and note when it started.
	workspace := PlanBenchWorkspace(service.settings.ProjectDirectory, options.OutputDirectory, run.RunID, task.ID)
	environment := BuildBenchEnvironment(service.settings.BaseEnvironment, service.settings.ProjectDirectory, workspace)
	taskRun := newPendingBenchTaskRun(run.RunID, task, options.OutputDirectory)
	startedAt := service.clock().UTC()

	// 2. A cancelled run never starts the task; it is recorded as cancelled (R16).
	if ctx.Err() != nil {
		outcome := newNotStartedBenchTaskOutcome(benchmodels.BenchTaskStatusCancelled, benchmodels.BenchInfraReasonNone)
		return service.saveBenchTaskResult(options.OutputDirectory, taskRun, startedAt, outcome, environment, ablation)
	}

	// 3. Write persona.yaml, the workspace marker, tmp/.keep and the user's OpenRouter key; when that fails the child
	//    never starts (R13, R21, ADR 0008).
	if err := service.prepareBenchWorkspace(options.OutputDirectory, run.RunID, task, workspace.ForgeFolder); err != nil {
		service.logger.Error("preparing a bench task folder failed", "run_id", run.RunID, "task_id", task.ID, "error", err)
		outcome := newNotStartedBenchTaskOutcome(benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonWorkspaceFailed)
		return service.saveBenchTaskResult(options.OutputDirectory, taskRun, startedAt, outcome, environment, ablation)
	}

	// 4. Run forge exec in the workspace and classify how it ended (R14, R17, R18).
	outcome := service.runBenchExec(ctx, task, options, binaryPath, workspace, environment, ablation)

	// 5. Record the outcome, save the redacted output and task.json, and log one line (R19, R20).
	return service.saveBenchTaskResult(options.OutputDirectory, taskRun, startedAt, outcome, environment, ablation)
}

// benchTaskOutcome is how one task ended: the child's result (empty when it never started), its status and reason.
type benchTaskOutcome struct {
	result processadapters.ProcessResult
	status benchmodels.BenchTaskStatus
	reason benchmodels.BenchInfraReason
}

// newNotStartedBenchTaskOutcome is the outcome of a task whose child never started: no output and exit code -1.
func newNotStartedBenchTaskOutcome(status benchmodels.BenchTaskStatus, reason benchmodels.BenchInfraReason) benchTaskOutcome {
	return benchTaskOutcome{
		result: processadapters.ProcessResult{ExitCode: benchExitCodeNotExited},
		status: status,
		reason: reason,
	}
}

// prepareBenchWorkspace writes persona.yaml beside the workspace, the workspace marker and tmp/.keep (R13), and
// copies the user's OpenRouter key into the task's own forge folder.
func (service *benchRunnerService) prepareBenchWorkspace(outputDirectory string, runID string, task benchmodels.BenchTask, taskForgeFolder string) error {
	if err := service.benchRunRepository.SaveBenchPersona(outputDirectory, runID, task.ID, task.Persona); err != nil {
		return err
	}
	if err := service.benchRunRepository.SaveBenchTaskMarkers(outputDirectory, runID, task.ID); err != nil {
		return err
	}
	return service.copySavedKeyIntoTask(taskForgeFolder)
}

// copySavedKeyIntoTask gives the task's forge folder a copy of the user's OpenRouter key, so a child that calls a
// model uses the same key (ADR 0008). Without a saved key nothing is copied: a task on the scripted core needs
// none, and a task that calls a model then fails inside with not_logged_in, which its output shows.
func (service *benchRunnerService) copySavedKeyIntoTask(taskForgeFolder string) error {
	apiKey, err := service.loginService.SavedOpenRouterAPIKey()
	var notLoggedInError *sharederrors.ErrNotLoggedIn
	if errors.As(err, &notLoggedInError) {
		return nil
	}
	if err != nil {
		return err
	}
	credentials := sharedmodels.Credentials{SchemaVersion: sharedmodels.CredentialsSchemaVersion, OpenRouterAPIKey: apiKey}
	return service.openTaskCredentials(taskForgeFolder).SaveCredentials(credentials)
}

// runBenchExec runs forge exec for the task in its workspace and classifies the result (§4.4).
// A child that did not exit by itself gets exit code -1. A non-blank ablation goes right after "exec" (S75 R06).
func (service *benchRunnerService) runBenchExec(ctx context.Context, task benchmodels.BenchTask, options benchmodels.BenchRunOptions, binaryPath string, workspace BenchWorkspace, environment []string, ablation string) benchTaskOutcome {
	request := processadapters.ProcessRequest{
		Command:          WithAblationArgument(BuildBenchExecCommand(binaryPath, workspace, task.Request), ablation),
		WorkingDirectory: workspace.WorkspaceFolder,
		Env:              environment,
		Timeout:          options.TaskTimeout,
		MaxOutputBytes:   benchMaxOutputBytes,
	}
	result, runError := service.processRunner.Run(ctx, request)
	status, reason := ClassifyBenchTaskOutcome(ctx.Err(), runError, result)
	if runError != nil {
		result.ExitCode = benchExitCodeNotExited
	}
	return benchTaskOutcome{result: result, status: status, reason: reason}
}

// saveBenchTaskResult records the outcome with the finish time from the clock, saves the task's files and logs
// one Info line (R19, R20); an ablated run adds the ablation to that line (S75 R07). The error is only a save failure.
func (service *benchRunnerService) saveBenchTaskResult(outputDirectory string, taskRun benchmodels.BenchTaskRun, startedAt time.Time, outcome benchTaskOutcome, environment []string, ablation string) (benchmodels.BenchTaskRun, error) {
	recordBenchTaskOutcome(&taskRun, outcome, startedAt, service.clock().UTC())
	saveError := service.saveBenchTaskFiles(outputDirectory, taskRun, outcome.result, environment)
	logAttributes := []any{shared.LogKeyRunID, taskRun.RunID, "task_id", taskRun.TaskID, "status", string(taskRun.Status),
		shared.LogKeyReason, string(taskRun.InfraReason), "exit_code", taskRun.ExitCode}
	if ablation != "" {
		logAttributes = append(logAttributes, "ablation", ablation)
	}
	service.logger.Info("bench task ended", logAttributes...)
	return taskRun, saveError
}

// recordBenchTaskOutcome fills in the status, exit code, times and event lines of a finished task (R20).
// A clock that goes back gives a wall time of 0.
func recordBenchTaskOutcome(taskRun *benchmodels.BenchTaskRun, outcome benchTaskOutcome, startedAt time.Time, finishedAt time.Time) {
	taskRun.Status = outcome.status
	taskRun.InfraReason = outcome.reason
	taskRun.ExitCode = outcome.result.ExitCode
	taskRun.StartedAt = &startedAt
	taskRun.FinishedAt = &finishedAt
	taskRun.WallSeconds = finishedAt.Sub(startedAt).Seconds()
	if taskRun.WallSeconds < 0 {
		taskRun.WallSeconds = 0
	}
	taskRun.EventLines, _ = CountBenchEventLines(outcome.result.Stdout)
}

// saveBenchTaskFiles saves the redacted stdout and stderr, then task.json; it tries both and returns the first failure.
func (service *benchRunnerService) saveBenchTaskFiles(outputDirectory string, taskRun benchmodels.BenchTaskRun, result processadapters.ProcessResult, environment []string) error {
	var firstSaveError error
	stdout := service.redactSavedKey(RedactBenchOutput(result.Stdout, environment))
	stderr := service.redactSavedKey(RedactBenchOutput(result.Stderr, environment))
	if err := service.benchRunRepository.SaveBenchTaskOutput(outputDirectory, taskRun.RunID, taskRun.TaskID, stdout, stderr); err != nil {
		outputPath := path.Join(taskRun.TaskFolder, benchrepositories.BenchStdoutFileName)
		firstSaveError = service.keepFirstSaveError(firstSaveError, bencherrors.NewErrSavingBenchRun(outputPath, err), taskRun.RunID)
	}
	if err := service.benchRunRepository.SaveBenchTaskRun(outputDirectory, taskRun); err != nil {
		taskFilePath := path.Join(taskRun.TaskFolder, benchrepositories.BenchTaskRunFileName)
		firstSaveError = service.keepFirstSaveError(firstSaveError, bencherrors.NewErrSavingBenchRun(taskFilePath, err), taskRun.RunID)
	}
	return firstSaveError
}

// redactSavedKey hides the user's OpenRouter key in a task's output. With no readable saved key there is no key
// that a task could have printed, so the output is returned unchanged.
func (service *benchRunnerService) redactSavedKey(output []byte) []byte {
	apiKey, err := service.loginService.SavedOpenRouterAPIKey()
	if err != nil || len(apiKey) < benchMinimumSecretLength {
		return output
	}
	return bytes.ReplaceAll(output, []byte(apiKey), []byte(benchRedactedText))
}

// keepFirstSaveError logs a save failure and returns the earlier one when there is one (R25).
func (service *benchRunnerService) keepFirstSaveError(firstSaveError error, savingError error, runID string) error {
	service.logger.Error("saving a bench run file failed", "run_id", runID, "error", savingError)
	if firstSaveError != nil {
		return firstSaveError
	}
	return savingError
}

// finishBenchRun records every task, the counts, the finish time and the final status (R23).
func finishBenchRun(run *benchmodels.BenchRun, taskRuns []benchmodels.BenchTaskRun, runContextError error, finishedAt time.Time) {
	run.Tasks = taskRuns
	run.FinishedAt = &finishedAt
	run.Counts = benchmodels.BenchRunCounts{}
	for _, taskRun := range taskRuns {
		switch taskRun.Status {
		case benchmodels.BenchTaskStatusCompleted:
			run.Counts.Completed++
		case benchmodels.BenchTaskStatusErrorInfra:
			run.Counts.ErrorInfra++
		case benchmodels.BenchTaskStatusCancelled:
			run.Counts.Cancelled++
		default:
			// Pending tasks are not counted.
		}
	}
	run.Status = benchmodels.BenchRunStatusCompleted
	if run.Counts.ErrorInfra > 0 {
		run.Status = benchmodels.BenchRunStatusIncomplete
	}
	if runContextError != nil || run.Counts.Cancelled > 0 {
		run.Status = benchmodels.BenchRunStatusCancelled
	}
}

// benchRunStatusError is the error a finished run's status calls for (R24): none, exit 9 or exit 10.
func benchRunStatusError(run *benchmodels.BenchRun) error {
	summaryPath := BenchRunFilePath(run.OutputDirectory, run.RunID)
	switch run.Status {
	case benchmodels.BenchRunStatusIncomplete:
		return bencherrors.NewErrBenchTasksInfraFailed(run.RunID, run.Counts.ErrorInfra, summaryPath)
	case benchmodels.BenchRunStatusCancelled:
		return bencherrors.NewErrBenchRunCancelled(run.RunID, summaryPath)
	default:
		return nil
	}
}
