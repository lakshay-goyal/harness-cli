package bench_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// benchABBaselinePath is the absolute baseline binary of the A/B service fixtures.
const benchABBaselinePath = "/opt/forge-0.9.0/forge"

// benchABCandidatePath is the absolute candidate binary of the A/B service fixtures.
const benchABCandidatePath = "/work/bin/forge"

// benchABOutputDirectory is the output folder of the A/B service fixtures.
const benchABOutputDirectory = ".forge-bench"

// benchABTasksDirectory is the task folder of the A/B service fixtures; it has a space in it (N19).
const benchABTasksDirectory = "my tasks"

// benchABFilter is the task filter of the A/B service fixtures.
const benchABFilter = "job_search"

// benchABTaskTimeout is the per-task timeout of the A/B service fixtures.
const benchABTaskTimeout = 20 * time.Minute

// benchABRunID is the run id the fixed clock and benchABRandomSource give.
const benchABRunID = "run-20261128T090000-a1b2c3"

// benchABResultPath is where the fixture run's ab_result.json is saved.
const benchABResultPath = ".forge-bench/ab/" + benchABRunID + "/ab_result.json"

// benchABSecretRequestText is the start of every fixture task's request; it must never reach the log.
const benchABSecretRequestText = "SECRET-TASK-REQUEST-TEXT"

// benchABSecretPersonaText is the fixture persona's name; it must never reach the log.
const benchABSecretPersonaText = "SECRET-PERSONA-TEXT"

// benchABBaselineLabel and benchABCandidateLabel are the S67 run labels of the two arms (R05).
const (
	benchABBaselineLabel  = "ab-baseline"
	benchABCandidateLabel = "ab-candidate"
)

// benchABFailureLogText starts the A/B service's own failure log line. S67's errors must not get one: S67 logs them.
const benchABFailureLogText = "A/B run failed"

// benchABRandomSource returns random bytes that make the run id end in a1b2c3.
func benchABRandomSource() io.Reader {
	return bytes.NewReader([]byte{0xa1, 0xb2, 0xc3})
}

// benchABRequest returns a valid request over the fixture binaries with one worker.
func benchABRequest() requests.BenchABRequest {
	return requests.BenchABRequest{
		BaselineBinary:  benchABBaselinePath,
		CandidateBinary: benchABCandidatePath,
		TaskDirectory:   benchABTasksDirectory,
		Filter:          benchABFilter,
		OutputDirectory: benchABOutputDirectory,
		TaskTimeout:     benchABTaskTimeout,
		Workers:         1,
	}
}

// benchABTask returns a fixture task whose request and persona hold secret text.
func benchABTask(taskID string) benchmodels.BenchTask {
	return benchmodels.BenchTask{
		SchemaVersion: 1, ID: taskID, Request: benchABSecretRequestText + " for " + taskID,
		Category: "job_search", Difficulty: "easy", Feasibility: "feasible",
		Persona: &sharedmodels.Persona{ID: "persona-" + taskID, Name: benchABSecretPersonaText},
	}
}

// benchABTasks returns fixture tasks in the given order.
func benchABTasks(taskIDs ...string) []benchmodels.BenchTask {
	tasks := []benchmodels.BenchTask{}
	for _, taskID := range taskIDs {
		tasks = append(tasks, benchABTask(taskID))
	}
	return tasks
}

// benchABArmRunID is the S67 run id the fake runner gives one arm of one task.
func benchABArmRunID(label string, taskID string) string {
	return "run-" + label + "-" + taskID
}

// benchABArmRunFolder is the S67 run folder of one arm of one task.
func benchABArmRunFolder(label string, taskID string) string {
	return benchrepositories.BenchRunFolder(benchABOutputDirectory, benchABArmRunID(label, taskID))
}

// benchABStepKey is the key of one arm step: "<label>/<task id>".
func benchABStepKey(label string, taskID string) string {
	return label + "/" + taskID
}

// benchABVersionStep is what one fake `<binary> version` call does.
type benchABVersionStep struct {
	result types.ProcessResult
	err    error
}

// benchABFakeProcessRunner resolves known programs and plays scripted `version` runs. It is only used
// before any pair runs, so it needs no lock.
type benchABFakeProcessRunner struct {
	lookPathResults map[string]string             // program → resolved path; missing = not found
	versionSteps    map[string]benchABVersionStep // resolved path → what version does; missing = prints "forge test"
	lookPathed      []string
	requests        []types.ProcessRequest
}

// LookPath returns the scripted path or exec's not-found error.
func (runner *benchABFakeProcessRunner) LookPath(program string) (string, error) {
	runner.lookPathed = append(runner.lookPathed, program)
	resolvedPath, isKnown := runner.lookPathResults[program]
	if !isKnown {
		return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
	}
	return resolvedPath, nil
}

// Run records the request, stops on a done context like the real runner, and plays the version step.
func (runner *benchABFakeProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	runner.requests = append(runner.requests, request)
	if err := ctx.Err(); err != nil {
		return types.ProcessResult{}, err
	}
	step, isScripted := runner.versionSteps[request.Command[0]]
	if !isScripted {
		return types.ProcessResult{ExitCode: 0, Stdout: []byte("forge test\n")}, nil
	}
	return step.result, step.err
}

// newBenchABFakeProcessRunner knows both fixture binaries and their versions.
func newBenchABFakeProcessRunner() *benchABFakeProcessRunner {
	return &benchABFakeProcessRunner{
		lookPathResults: map[string]string{benchABBaselinePath: benchABBaselinePath, benchABCandidatePath: benchABCandidatePath},
		versionSteps: map[string]benchABVersionStep{
			benchABBaselinePath:  {result: types.ProcessResult{Stdout: []byte("forge 0.9.0\n")}},
			benchABCandidatePath: {result: types.ProcessResult{Stdout: []byte("forge 0.10.0-dev\nbuilt today\n")}},
		},
	}
}

// benchABArmStep is what the fake S67 runner does for one arm of one task.
type benchABArmStep struct {
	status      benchmodels.BenchTaskStatus  // "" = completed
	infraReason benchmodels.BenchInfraReason // with status error_infra
	err         error                        // returned with the run (or alone when noRun)
	noRun       bool                         // return no run at all
	taskCount   int                          // 0 = one task; above 0 = this many task rows; below 0 = no task rows
	taskRuns    []benchmodels.BenchTaskRun   // when set, the exact task rows of the run (multi-combination tests)
	wrongTaskID bool                         // the one task row names another task
	cancelRun   bool                         // cancel the run context, then answer like S67 does on cancel
}

// benchABRunnerCall is one recorded RunTasks call.
type benchABRunnerCall struct {
	options benchmodels.BenchRunOptions
	tasks   []benchmodels.BenchTask
}

// benchABFakeRunnerService is S67's BenchRunnerService: scripted tasks, and scripted arm results keyed by
// "<label>/<task id>" (missing = completed). With recordNothing it changes no field, so --workers > 1 needs no lock.
type benchABFakeRunnerService struct {
	tasks              []benchmodels.BenchTask
	loadError          error
	loadCalls          []string // "<tasks directory>|<filter>"
	steps              map[string]benchABArmStep
	calls              []benchABRunnerCall
	recordNothing      bool
	cancelRunContext   context.CancelFunc
	cancelWithoutError bool            // on a done context, return the cancelled task status but no error
	watchedStore       types.FileStore // when set, each call checks that no ab_result.json exists yet
	sawResultDuringRun bool
}

// LoadBenchTasks records the call and returns the scripted tasks or error.
func (runner *benchABFakeRunnerService) LoadBenchTasks(tasksDirectory string, filter string) ([]benchmodels.BenchTask, error) {
	runner.loadCalls = append(runner.loadCalls, tasksDirectory+"|"+filter)
	return runner.tasks, runner.loadError
}

// RunBench is not used by the A/B service.
func (runner *benchABFakeRunnerService) RunBench(ctx context.Context, options benchmodels.BenchRunOptions) (*benchmodels.BenchRun, error) {
	return nil, errors.New("RunBench must not be called by the A/B service")
}

// RunTasks records the call and returns the scripted run of this arm and task.
func (runner *benchABFakeRunnerService) RunTasks(ctx context.Context, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
	if !runner.recordNothing {
		runner.calls = append(runner.calls, benchABRunnerCall{options: options, tasks: tasks})
		runner.checkNoResultYet()
	}
	if len(tasks) == 0 {
		return nil, bencherrors.NewErrNoBenchTasks(options.Filter, "embedded tasks")
	}
	taskID := tasks[0].ID
	step := runner.steps[benchABStepKey(options.Label, taskID)]
	if step.cancelRun && runner.cancelRunContext != nil {
		runner.cancelRunContext()
	}
	if ctx.Err() != nil && runner.cancelWithoutError {
		cancelledRun, _ := benchABCancelledRun(options, taskID)
		return cancelledRun, nil
	}
	if ctx.Err() != nil {
		return benchABCancelledRun(options, taskID)
	}
	return benchABScriptedRun(options, taskID, step)
}

// checkNoResultYet remembers when ab_result.json already exists while an arm runs.
func (runner *benchABFakeRunnerService) checkNoResultYet() {
	if runner.watchedStore == nil {
		return
	}
	exists, err := runner.watchedStore.FileExists(benchABResultPath)
	if err == nil && exists {
		runner.sawResultDuringRun = true
	}
}

// benchABNewRun builds a one-task S67 run of one arm with the given status.
func benchABNewRun(options benchmodels.BenchRunOptions, taskID string, status benchmodels.BenchTaskStatus, infraReason benchmodels.BenchInfraReason) *benchmodels.BenchRun {
	runID := benchABArmRunID(options.Label, taskID)
	return &benchmodels.BenchRun{
		SchemaVersion: benchmodels.CurrentBenchRunSchemaVersion, RunID: runID, Label: options.Label, Status: benchmodels.BenchRunStatusCompleted,
		BinaryPath: options.BinaryPath, OutputDirectory: options.OutputDirectory, Parallelism: options.Parallelism, StartedAt: testutil.FixedTime,
		Tasks: []benchmodels.BenchTaskRun{{
			SchemaVersion: benchmodels.CurrentBenchRunSchemaVersion, RunID: runID, TaskID: taskID, Status: status, InfraReason: infraReason,
			TaskFolder: benchrepositories.BenchTaskFolder(options.OutputDirectory, runID, taskID),
		}},
	}
}

// benchABCancelledRun is what S67 returns when the run context is done: the task cancelled and ErrBenchRunCancelled.
func benchABCancelledRun(options benchmodels.BenchRunOptions, taskID string) (*benchmodels.BenchRun, error) {
	run := benchABNewRun(options, taskID, benchmodels.BenchTaskStatusCancelled, benchmodels.BenchInfraReasonNone)
	run.Status = benchmodels.BenchRunStatusCancelled
	return run, bencherrors.NewErrBenchRunCancelled(run.RunID, benchrepositories.BenchRunFolder(options.OutputDirectory, run.RunID)+"/run.json")
}

// benchABScriptedRun turns an arm step into the run and error S67 would return.
func benchABScriptedRun(options benchmodels.BenchRunOptions, taskID string, step benchABArmStep) (*benchmodels.BenchRun, error) {
	if step.noRun {
		return nil, step.err
	}
	status := step.status
	if status == "" {
		status = benchmodels.BenchTaskStatusCompleted
	}
	run := benchABNewRun(options, taskID, status, step.infraReason)
	if len(step.taskRuns) > 0 {
		run.Tasks = append([]benchmodels.BenchTaskRun{}, step.taskRuns...)
		for index := range run.Tasks {
			run.Tasks[index].RunID = run.RunID
			if run.Tasks[index].Status == "" {
				run.Tasks[index].Status = benchmodels.BenchTaskStatusCompleted
			}
		}
	}
	if step.wrongTaskID {
		run.Tasks[0].TaskID = "some-other-task"
	}
	if step.taskCount > 0 {
		run.Tasks = []benchmodels.BenchTaskRun{}
		for taskNumber := 0; taskNumber < step.taskCount; taskNumber++ {
			run.Tasks = append(run.Tasks, benchmodels.BenchTaskRun{TaskID: taskID, Status: benchmodels.BenchTaskStatusCompleted})
		}
	}
	if step.taskCount < 0 {
		run.Tasks = []benchmodels.BenchTaskRun{}
	}
	return run, step.err
}

// benchABTaskCost is each fixture task's baseline cost, different per task so a row mix-up shows.
func benchABTaskCost(taskID string) float64 {
	if taskID == "task-b" {
		return 0.50
	}
	return 0.30
}

// benchABScoredRow is one scored S66 row: verified, oracle passed, no false pass.
func benchABScoredRow(taskID string, costUSD float64) benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{
		TaskID: taskID, Category: "job_search", Difficulty: "easy", Status: benchmodels.ScorecardTaskScored,
		HiddenRequirementRecall: bench.NewScorecardRate(1, 2), QuestionsAsked: 2, GapRecall: bench.NewScorecardRate(1, 1),
		GapPrecision: bench.NewScorecardRate(1, 1), CitationSupport: bench.NewScorecardRate(3, 4), SpecValidity: bench.NewScorecardRate(1, 1),
		Verified: true, OracleChecks: bench.NewScorecardRate(1, 1), OracleSuccess: true, CostUSD: costUSD, WallSeconds: 600,
		WithinLatencyTarget: true,
	}
}

// benchABFakeScorecardService is S66's BenchScorecardService: one scored row per call, a blocked row, no row or
// an error per run folder, and a candidate cost raised by candidateCostIncrease.
type benchABFakeScorecardService struct {
	blockedRunFolders     map[string]string // run folder → blocked reason
	failingRunFolders     map[string]error
	rowlessRunFolders     map[string]bool // run folder → the scorecard has no task rows
	candidateCostIncrease float64
	rowsPerRun            int // when > 1, return this many combination rows per run
	knownTaskIDs          []string
	requests              []types.ScoreRunRequest
	recordNothing         bool
}

// ScoreRun records the request and returns the scripted one-row scorecard.
func (scorer *benchABFakeScorecardService) ScoreRun(ctx context.Context, request types.ScoreRunRequest) (*benchmodels.Scorecard, error) {
	if !scorer.recordNothing {
		scorer.requests = append(scorer.requests, request)
	}
	if err, isFailing := scorer.failingRunFolders[request.RunDirectory]; isFailing {
		return nil, err
	}
	if scorer.rowlessRunFolders[request.RunDirectory] {
		return &benchmodels.Scorecard{RunDirectory: request.RunDirectory, Tasks: []benchmodels.ScorecardTask{}, BlockedTaskIDs: []string{}}, nil
	}
	taskID := scorer.taskIDOfScoreRequest(request)
	if reason, isBlocked := scorer.blockedRunFolders[request.RunDirectory]; isBlocked {
		row := benchmodels.ScorecardTask{TaskID: taskID, Status: benchmodels.ScorecardTaskInfraBlocked, BlockedReason: reason}
		return &benchmodels.Scorecard{RunDirectory: request.RunDirectory, Tasks: []benchmodels.ScorecardTask{row}, BlockedTaskIDs: []string{taskID}}, nil
	}
	costUSD := benchABTaskCost(taskID)
	if strings.Contains(request.RunDirectory, benchABCandidateLabel) {
		costUSD += scorer.candidateCostIncrease
	}
	row := benchABScoredRow(taskID, costUSD)
	rows := []benchmodels.ScorecardTask{row}
	if scorer.rowsPerRun > 1 {
		for index := 1; index < scorer.rowsPerRun; index++ {
			copied := row
			copied.CombinationID = taskID + "--framework-" + string(rune('a'+index))
			copied.Framework = "framework-" + string(rune('a'+index))
			rows = append(rows, copied)
		}
	}
	headline := bench.BuildScorecardHeadline(rows)
	return &benchmodels.Scorecard{RunDirectory: request.RunDirectory, Tasks: rows, BlockedTaskIDs: []string{}, HeadlinePublished: true, Headline: &headline}, nil
}

// taskIDOfScoreRequest derives the task id from explicit ids or the fake arm run folder.
func (scorer *benchABFakeScorecardService) taskIDOfScoreRequest(request types.ScoreRunRequest) string {
	if len(request.TaskIDs) == 1 {
		return request.TaskIDs[0]
	}
	matched := ""
	for _, taskID := range scorer.knownTaskIDs {
		if strings.HasSuffix(request.RunDirectory, "-"+taskID) && len(taskID) > len(matched) {
			matched = taskID
		}
	}
	return matched
}

// benchABTestWorld holds the fakes and the store of one A/B service under test.
type benchABTestWorld struct {
	processRunner    *benchABFakeProcessRunner
	benchRunner      *benchABFakeRunnerService
	scorecardService *benchABFakeScorecardService
	resultStore      types.FileStore
	randomSource     io.Reader
	logger           *slog.Logger
}

// newBenchABTestWorld builds a world whose tasks load in the given order, every arm completes and scores equal.
func newBenchABTestWorld(taskIDs ...string) *benchABTestWorld {
	resultStore := storage.NewMemoryFileStore()
	return &benchABTestWorld{
		processRunner:    newBenchABFakeProcessRunner(),
		benchRunner:      &benchABFakeRunnerService{tasks: benchABTasks(taskIDs...), steps: map[string]benchABArmStep{}},
		scorecardService: &benchABFakeScorecardService{blockedRunFolders: map[string]string{}, failingRunFolders: map[string]error{}, knownTaskIDs: taskIDs},
		resultStore:      resultStore,
		randomSource:     benchABRandomSource(),
		logger:           testutil.DiscardLogger(),
	}
}

// newService builds the real A/B service on the world's fakes.
func (world *benchABTestWorld) newService() types.BenchABService {
	return bench.NewBenchABService(types.BenchABDependencies{
		BenchRunner:        world.benchRunner,
		ScorecardService:   world.scorecardService,
		ProcessRunner:      world.processRunner,
		ABResultRepository: benchrepositories.NewABResultRepository(world.resultStore),
		RandomSource:       world.randomSource,
		Logger:             world.logger,
		CurrentTime:        testutil.FixedClock(),
	})
}

// runAB builds the service and runs it with the given request.
func (world *benchABTestWorld) runAB(request requests.BenchABRequest) (*benchmodels.ABResult, error) {
	return world.newService().RunAB(context.Background(), request)
}

// benchABResultSaved reports whether ab_result.json of the fixture run exists.
func benchABResultSaved(t *testing.T, fileStore types.FileStore) bool {
	t.Helper()
	exists, err := fileStore.FileExists(benchABResultPath)
	if err != nil {
		t.Fatalf("could not check %s: %v", benchABResultPath, err)
	}
	return exists
}

// benchABReadSavedResult reads the saved ab_result.json back.
func benchABReadSavedResult(t *testing.T, fileStore types.FileStore) benchmodels.ABResult {
	t.Helper()
	data, err := fileStore.ReadFile(benchABResultPath)
	if err != nil {
		t.Fatalf("expected %s to be saved, got %v", benchABResultPath, err)
	}
	var savedResult benchmodels.ABResult
	if err := json.Unmarshal(data, &savedResult); err != nil {
		t.Fatalf("expected valid JSON in %s, got %v", benchABResultPath, err)
	}
	return savedResult
}

// benchABRequireExitCode fails the test unless err has the expected exit code.
func benchABRequireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()
	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// benchABRequireResult stops the test when the service returned no result.
func benchABRequireResult(t *testing.T, result *benchmodels.ABResult) {
	t.Helper()
	if result == nil {
		t.Fatalf("expected a result, got nil")
	}
}

// benchABRequireNothingRan fails the test when any task ran or a result was saved.
func benchABRequireNothingRan(t *testing.T, world *benchABTestWorld) {
	t.Helper()
	if len(world.benchRunner.calls) != 0 {
		t.Errorf("expected no RunTasks call, got %d", len(world.benchRunner.calls))
	}
	if benchABResultSaved(t, world.resultStore) {
		t.Errorf("expected no %s", benchABResultPath)
	}
}

// T11 (R02, E03–E06, N09, N11, N13, N15): a broken arm binary stops the run with exit 9 naming the arm,
// before any task is loaded or run and without writing a file; a broken baseline means the candidate is not checked.
func TestRunABWithBrokenArmBinaryReturnsArmUnavailable(t *testing.T) {
	testCases := []struct {
		name           string
		change         func(runner *benchABFakeProcessRunner)
		expectedArm    string
		expectedReason string // checked as a prefix
	}{
		{"baseline not found (E03)", func(runner *benchABFakeProcessRunner) { delete(runner.lookPathResults, benchABBaselinePath) },
			benchmodels.ABArmBaseline, "not found"},
		{"baseline cannot start (N09)", func(runner *benchABFakeProcessRunner) {
			runner.versionSteps[benchABBaselinePath] = benchABVersionStep{err: errors.New("permission denied")}
		}, benchmodels.ABArmBaseline, ""},
		{"candidate version times out (E06)", func(runner *benchABFakeProcessRunner) {
			runner.versionSteps[benchABCandidatePath] = benchABVersionStep{err: context.DeadlineExceeded}
		}, benchmodels.ABArmCandidate, "version timed out after 30s"},
		{"candidate version exits 2 (E04)", func(runner *benchABFakeProcessRunner) {
			runner.versionSteps[benchABCandidatePath] = benchABVersionStep{result: types.ProcessResult{ExitCode: 2, Stdout: []byte("forge 1\n")}}
		}, benchmodels.ABArmCandidate, "version exited 2"},
		{"candidate version killed by a signal (N13)", func(runner *benchABFakeProcessRunner) {
			runner.versionSteps[benchABCandidatePath] = benchABVersionStep{result: types.ProcessResult{ExitCode: -1}}
		}, benchmodels.ABArmCandidate, "version exited -1"},
		{"candidate version prints nothing (E05)", func(runner *benchABFakeProcessRunner) {
			runner.versionSteps[benchABCandidatePath] = benchABVersionStep{result: types.ProcessResult{ExitCode: 0}}
		}, benchmodels.ABArmCandidate, "version printed nothing"},
		{"candidate version prints a blank first line (N11)", func(runner *benchABFakeProcessRunner) {
			runner.versionSteps[benchABCandidatePath] = benchABVersionStep{result: types.ProcessResult{Stdout: []byte("   \nforge 1.0\n")}}
		}, benchmodels.ABArmCandidate, "version printed nothing"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a")
			testCase.change(world.processRunner)

			result, err := world.runAB(benchABRequest())

			var armUnavailableError *bencherrors.ErrBenchArmUnavailable
			if !errors.As(err, &armUnavailableError) {
				t.Fatalf("expected ErrBenchArmUnavailable, got %v", err)
			}
			benchABRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if armUnavailableError.Arm != testCase.expectedArm {
				t.Errorf("expected arm %q, got %q", testCase.expectedArm, armUnavailableError.Arm)
			}
			if !strings.HasPrefix(armUnavailableError.Reason, testCase.expectedReason) || armUnavailableError.Reason == "" {
				t.Errorf("expected a reason starting with %q, got %q", testCase.expectedReason, armUnavailableError.Reason)
			}
			if result != nil {
				t.Errorf("expected no result, got %+v", result)
			}
			if len(world.benchRunner.loadCalls) != 0 {
				t.Errorf("expected no LoadBenchTasks call, got %v", world.benchRunner.loadCalls)
			}
			benchABRequireNothingRan(t, world)
			if testCase.expectedArm == benchmodels.ABArmBaseline {
				for _, program := range world.processRunner.lookPathed {
					if program == benchABCandidatePath {
						t.Errorf("expected the candidate not to be checked after a broken baseline")
					}
				}
			}
		})
	}
}

// T12 (R02, E07, E28, N08): a bare name and a relative path are resolved and stored absolute, version runs with
// a 30 s timeout and a 4096-byte cap, and only its first line is kept, cut to 200 bytes.
func TestRunABResolvesBareBinaryNameToAbsolutePath(t *testing.T) {
	t.Run("bare name on PATH", func(t *testing.T) {
		world := newBenchABTestWorld("task-a")
		world.processRunner.lookPathResults["forge"] = "/usr/local/bin/forge"
		world.processRunner.versionSteps["/usr/local/bin/forge"] = benchABVersionStep{
			result: types.ProcessResult{Stdout: []byte(strings.Repeat("v", 250) + "\nsecond line\n")},
		}
		request := benchABRequest()
		request.BaselineBinary = "forge"

		result, err := world.runAB(request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		benchABRequireResult(t, result)
		if result.Baseline.BinaryPath != "/usr/local/bin/forge" {
			t.Errorf("expected the baseline stored as /usr/local/bin/forge, got %q", result.Baseline.BinaryPath)
		}
		if result.Baseline.Version != strings.Repeat("v", 200) {
			t.Errorf("expected the version cut to 200 bytes, got %d bytes", len(result.Baseline.Version))
		}
		if result.Candidate.Version != "forge 0.10.0-dev" {
			t.Errorf("expected the candidate version's first line, got %q", result.Candidate.Version)
		}
		if len(world.processRunner.requests) != 2 {
			t.Fatalf("expected two version runs, got %d", len(world.processRunner.requests))
		}
		versionRequest := world.processRunner.requests[0]
		if !reflect.DeepEqual(versionRequest.Command, []string{"/usr/local/bin/forge", "version"}) {
			t.Errorf("expected the command [/usr/local/bin/forge version], got %v", versionRequest.Command)
		}
		if versionRequest.Timeout != 30*time.Second || versionRequest.MaxOutputBytes != 4096 {
			t.Errorf("expected a 30s timeout and a 4096-byte cap, got %v and %d", versionRequest.Timeout, versionRequest.MaxOutputBytes)
		}
		if len(world.benchRunner.calls) == 0 || world.benchRunner.calls[0].options.BinaryPath != "/usr/local/bin/forge" {
			t.Errorf("expected the absolute path to reach the first RunTasks call, got %+v", world.benchRunner.calls)
		}
	})
	t.Run("relative path is made absolute", func(t *testing.T) {
		world := newBenchABTestWorld("task-a")
		world.processRunner.lookPathResults["bin/forge"] = "bin/forge"
		request := benchABRequest()
		request.CandidateBinary = "bin/forge"
		expectedPath, absError := filepath.Abs("bin/forge")
		if absError != nil {
			t.Fatalf("could not make the expected path: %v", absError)
		}

		result, err := world.runAB(request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		benchABRequireResult(t, result)
		if result.Candidate.BinaryPath != expectedPath || !filepath.IsAbs(result.Candidate.BinaryPath) {
			t.Errorf("expected the candidate stored as %q, got %q", expectedPath, result.Candidate.BinaryPath)
		}
	})
}

// T13 (R03, E09, E10): an error from LoadBenchTasks comes back unchanged, before any arm runs and with no file;
// the A/B service does not log it again, because S67 already logged it.
func TestRunABPassesLoadBenchTasksErrorsThrough(t *testing.T) {
	testCases := []struct {
		name             string
		loadError        error
		expectedExitCode int
	}{
		{"no task matches the filter (E09)", bencherrors.NewErrNoBenchTasks("zzz", "embedded tasks"), sharederrors.ExitCodeNotFound},
		{"a task has a bad enum (E10)", bencherrors.NewErrInvalidBenchTask("task-a", "category is not known", nil), sharederrors.ExitCodeInvalidInput},
		{"invalid input", sharederrors.NewErrInvalidInput("filter", "must be at most 100 characters"), sharederrors.ExitCodeInvalidInput},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld()
			world.benchRunner.loadError = testCase.loadError
			var logOutput bytes.Buffer
			world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))

			result, err := world.runAB(benchABRequest())

			if !errors.Is(err, testCase.loadError) {
				t.Errorf("expected the load error unchanged, got %v", err)
			}
			benchABRequireExitCode(t, err, testCase.expectedExitCode)
			if result != nil {
				t.Errorf("expected no result, got %+v", result)
			}
			if !reflect.DeepEqual(world.benchRunner.loadCalls, []string{benchABTasksDirectory + "|" + benchABFilter}) {
				t.Errorf("expected one LoadBenchTasks call with the request's folder and filter, got %v", world.benchRunner.loadCalls)
			}
			if strings.Contains(logOutput.String(), benchABFailureLogText) {
				t.Errorf("expected S67's error not to be logged again, got:\n%s", logOutput.String())
			}
			benchABRequireNothingRan(t, world)
		})
	}
}

// T14 (R21, E26, N06, N29, N30): ErrInvalidInput from RunTasks (S67's option guard) on the first or a later
// arm is returned with exit 2 and no result is saved; the A/B service does not log it again (S67 did).
func TestRunABWhenRunTasksRejectsOptionsReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name     string
		stepKeys []string
	}{
		{"first arm rejected", []string{benchABStepKey(benchABBaselineLabel, "task-a"), benchABStepKey(benchABCandidateLabel, "task-a"),
			benchABStepKey(benchABBaselineLabel, "task-b"), benchABStepKey(benchABCandidateLabel, "task-b")}},
		{"second arm rejected", []string{benchABStepKey(benchABCandidateLabel, "task-a")}},
		{"second pair rejected", []string{benchABStepKey(benchABCandidateLabel, "task-b")}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a", "task-b")
			rejection := sharederrors.NewErrInvalidInput("out", "must not be inside the .forge folder")
			for _, stepKey := range testCase.stepKeys {
				world.benchRunner.steps[stepKey] = benchABArmStep{noRun: true, err: rejection}
			}
			var logOutput bytes.Buffer
			world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))

			_, err := world.runAB(benchABRequest())

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "out" {
				t.Fatalf("expected S67's ErrInvalidInput for out, got %v", err)
			}
			benchABRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
			if benchABResultSaved(t, world.resultStore) {
				t.Errorf("expected no %s", benchABResultPath)
			}
			if len(world.scorecardService.requests) != 0 {
				t.Errorf("expected no scoring, got %d ScoreRun calls", len(world.scorecardService.requests))
			}
			if strings.Contains(logOutput.String(), benchABFailureLogText) {
				t.Errorf("expected S67's error not to be logged again, got:\n%s", logOutput.String())
			}
		})
	}
}

// T15 (R03, R04, R05, R06, D13, N19): tasks loaded as c, a, b run as a, b, c; with one worker the arms run
// baseline, candidate | candidate, baseline | baseline, candidate; every call carries one task and the arm's options.
func TestRunABRunsBothArmsOfEachPairInCounterbalancedOrder(t *testing.T) {
	world := newBenchABTestWorld("task-c", "task-a", "task-b")
	expectedCalls := []struct{ label, binaryPath, taskID string }{
		{benchABBaselineLabel, benchABBaselinePath, "task-a"}, {benchABCandidateLabel, benchABCandidatePath, "task-a"},
		{benchABCandidateLabel, benchABCandidatePath, "task-b"}, {benchABBaselineLabel, benchABBaselinePath, "task-b"},
		{benchABBaselineLabel, benchABBaselinePath, "task-c"}, {benchABCandidateLabel, benchABCandidatePath, "task-c"},
	}

	result, err := world.runAB(benchABRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	benchABRequireResult(t, result)
	if len(world.benchRunner.calls) != len(expectedCalls) {
		t.Fatalf("expected %d RunTasks calls, got %d", len(expectedCalls), len(world.benchRunner.calls))
	}
	for callIndex, expectedCall := range expectedCalls {
		call := world.benchRunner.calls[callIndex]
		expectedOptions := benchmodels.BenchRunOptions{
			TasksDirectory: benchABTasksDirectory, Filter: benchABFilter, OutputDirectory: benchABOutputDirectory,
			Parallelism: 1, TaskTimeout: benchABTaskTimeout, BinaryPath: expectedCall.binaryPath, Label: expectedCall.label,
		}
		if call.options != expectedOptions {
			t.Errorf("call %d: expected options %+v, got %+v", callIndex, expectedOptions, call.options)
		}
		if len(call.tasks) != 1 || call.tasks[0].ID != expectedCall.taskID {
			t.Errorf("call %d: expected exactly task %s, got %d tasks", callIndex, expectedCall.taskID, len(call.tasks))
		}
	}
	for pairStart := 0; pairStart < len(expectedCalls); pairStart += 2 {
		if !reflect.DeepEqual(world.benchRunner.calls[pairStart].tasks, world.benchRunner.calls[pairStart+1].tasks) {
			t.Errorf("expected both arms of pair %d to get equal task values", pairStart/2)
		}
	}
	expectedPairs := []benchmodels.ABPair{
		{Index: 0, TaskID: "task-a", FirstArm: benchmodels.ABArmBaseline,
			Baseline:  benchABCompletedArmRun(1, benchABBaselineLabel, "task-a"),
			Candidate: benchABCompletedArmRun(2, benchABCandidateLabel, "task-a")},
		{Index: 1, TaskID: "task-b", FirstArm: benchmodels.ABArmCandidate,
			Baseline:  benchABCompletedArmRun(2, benchABBaselineLabel, "task-b"),
			Candidate: benchABCompletedArmRun(1, benchABCandidateLabel, "task-b")},
		{Index: 2, TaskID: "task-c", FirstArm: benchmodels.ABArmBaseline,
			Baseline:  benchABCompletedArmRun(1, benchABBaselineLabel, "task-c"),
			Candidate: benchABCompletedArmRun(2, benchABCandidateLabel, "task-c")},
	}
	if !reflect.DeepEqual(result.Pairs, expectedPairs) {
		t.Errorf("expected pairs:\n%+v\ngot:\n%+v", expectedPairs, result.Pairs)
	}
	if result.BaselineFirstCount != 2 || result.CandidateFirstCount != 1 {
		t.Errorf("expected first-arm counts 2 and 1, got %d and %d", result.BaselineFirstCount, result.CandidateFirstCount)
	}
}

// benchABCompletedArmRun is the ABArmRun of a completed arm in the fake runner's layout.
func benchABCompletedArmRun(order int, label string, taskID string) benchmodels.ABArmRun {
	runID := benchABArmRunID(label, taskID)
	return benchmodels.ABArmRun{
		Order: order, Status: string(benchmodels.BenchTaskStatusCompleted), BenchRunID: runID,
		TaskFolder: benchrepositories.BenchTaskFolder(benchABOutputDirectory, runID, taskID),
	}
}

// T16 (R06, D10, E25, N37): eight workers over two pairs give the same pairs, verdict and headline as one
// worker; only the workers field differs. Run with -race: the fakes record nothing here.
func TestRunABWithMoreWorkersThanPairsProducesSamePairs(t *testing.T) {
	results := []*benchmodels.ABResult{}
	for _, workers := range []int{1, 8} {
		world := newBenchABTestWorld("task-a", "task-b")
		world.benchRunner.recordNothing = true
		world.scorecardService.recordNothing = true
		request := benchABRequest()
		request.Workers = workers

		result, err := world.runAB(request)

		if err != nil {
			t.Fatalf("workers %d: expected no error, got %v", workers, err)
		}
		benchABRequireResult(t, result)
		results = append(results, result)
	}

	if !reflect.DeepEqual(results[0].Pairs, results[1].Pairs) {
		t.Errorf("expected the same pairs, got:\n%+v\n%+v", results[0].Pairs, results[1].Pairs)
	}
	if results[0].Verdict != results[1].Verdict || !reflect.DeepEqual(results[0].Headline, results[1].Headline) {
		t.Errorf("expected the same verdict and headline, got %q and %q", results[0].Verdict, results[1].Verdict)
	}
	if results[0].Workers != 1 || results[1].Workers != 8 {
		t.Errorf("expected workers 1 and 8, got %d and %d", results[0].Workers, results[1].Workers)
	}
}

// T17 (R07, R08, D03, D12, E13, E14, N27, N32, N38): an arm that is not completed is error_infra, every other
// arm still runs, the scorer is not called, the headline stays null and the run ends with ErrABNoHeadline (exit 6).
func TestRunABWithInfraBlockedPairReturnsNoHeadline(t *testing.T) {
	infraFailed := bencherrors.NewErrBenchTasksInfraFailed("run-x", 1, ".forge-bench/runs/run-x/run.json")
	testCases := []struct {
		name           string
		step           benchABArmStep
		expectedReason string // checked exactly when set, else only the prefix
	}{
		{"error_infra with ErrBenchTasksInfraFailed (E13)", benchABArmStep{status: benchmodels.BenchTaskStatusErrorInfra, infraReason: benchmodels.BenchInfraReasonTimeout, err: infraFailed},
			"pair 1 (task-b) blocked: candidate error_infra: timeout"},
		{"error and no run (E14)", benchABArmStep{noRun: true, err: errors.New("exec format error")}, ""},
		{"run with zero tasks (E14)", benchABArmStep{taskCount: -1}, ""},
		{"run with two tasks (E14)", benchABArmStep{taskCount: 2}, ""},
		{"run whose task is another task (N27)", benchABArmStep{wrongTaskID: true}, ""},
		{"task cancelled while the run goes on (N32)", benchABArmStep{status: benchmodels.BenchTaskStatusCancelled}, ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a", "task-b")
			world.benchRunner.steps[benchABStepKey(benchABCandidateLabel, "task-b")] = testCase.step

			result, err := world.runAB(benchABRequest())

			var noHeadlineError *bencherrors.ErrABNoHeadline
			if !errors.As(err, &noHeadlineError) {
				t.Fatalf("expected ErrABNoHeadline, got %v", err)
			}
			benchABRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
			if !reflect.DeepEqual(noHeadlineError.BlockedTaskIDs, []string{"task-b"}) || noHeadlineError.ResultPath != benchABResultPath {
				t.Errorf("expected blocked task-b and the result path, got %v and %q", noHeadlineError.BlockedTaskIDs, noHeadlineError.ResultPath)
			}
			if len(world.benchRunner.calls) != 4 {
				t.Errorf("expected every arm to run (4 calls), got %d", len(world.benchRunner.calls))
			}
			if len(world.scorecardService.requests) != 0 {
				t.Errorf("expected no scoring, got %d ScoreRun calls", len(world.scorecardService.requests))
			}
			if result == nil || result.Verdict != benchmodels.ABVerdictNoHeadline || result.Headline != nil {
				t.Fatalf("expected a no_headline result with a null headline, got %+v", result)
			}
			if len(result.Pairs) != 2 {
				t.Fatalf("expected 2 pairs, got %d", len(result.Pairs))
			}
			blockedArm := result.Pairs[1].Candidate
			if blockedArm.Status != string(benchmodels.BenchTaskStatusErrorInfra) || blockedArm.InfraReason == "" {
				t.Errorf("expected the blocked arm error_infra with a reason, got %+v", blockedArm)
			}
			if result.Pairs[0].Baseline.Status != "completed" || result.Pairs[0].Candidate.Status != "completed" || result.Pairs[1].Baseline.Status != "completed" {
				t.Errorf("expected the other arms completed, got %+v", result.Pairs)
			}
			if len(result.Reasons) != 1 || !strings.HasPrefix(result.Reasons[0], "pair 1 (task-b) blocked: candidate error_infra") {
				t.Errorf("expected one reason naming pair 1, got %v", result.Reasons)
			}
			if testCase.expectedReason != "" && len(result.Reasons) == 1 && result.Reasons[0] != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, result.Reasons[0])
			}
			savedResult := benchABReadSavedResult(t, world.resultStore)
			if savedResult.Verdict != benchmodels.ABVerdictNoHeadline || savedResult.Headline != nil {
				t.Errorf("expected the saved result to say no_headline with a null headline, got %q", savedResult.Verdict)
			}
		})
	}
	t.Run("several blocked pairs are listed in pair order (N38)", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b", "task-c")
		world.benchRunner.steps[benchABStepKey(benchABCandidateLabel, "task-c")] = benchABArmStep{status: benchmodels.BenchTaskStatusErrorInfra, infraReason: benchmodels.BenchInfraReasonCrashed}
		world.benchRunner.steps[benchABStepKey(benchABBaselineLabel, "task-a")] = benchABArmStep{status: benchmodels.BenchTaskStatusErrorInfra, infraReason: benchmodels.BenchInfraReasonDependencyUnavailable}

		result, err := world.runAB(benchABRequest())

		var noHeadlineError *bencherrors.ErrABNoHeadline
		if !errors.As(err, &noHeadlineError) || !reflect.DeepEqual(noHeadlineError.BlockedTaskIDs, []string{"task-a", "task-c"}) {
			t.Fatalf("expected ErrABNoHeadline for task-a and task-c, got %v", err)
		}
		benchABRequireResult(t, result)
		expectedReasons := []string{
			"pair 0 (task-a) blocked: baseline error_infra: dependency_unavailable",
			"pair 2 (task-c) blocked: candidate error_infra: crashed",
		}
		if !reflect.DeepEqual(result.Reasons, expectedReasons) {
			t.Errorf("expected reasons %v, got %v", expectedReasons, result.Reasons)
		}
	})
}

// T18 (R09, R13, R14): with every arm completed, each arm's one-task run is scored once, the two headlines are
// built from the rows in pair order, equal scores ship with a nil error, and the result is saved.
func TestRunABWithNoRegressionShips(t *testing.T) {
	world := newBenchABTestWorld("task-b", "task-a")

	result, err := world.runAB(benchABRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	benchABRequireResult(t, result)
	if result.Verdict != benchmodels.ABVerdictShip || result.Reasons == nil || len(result.Reasons) != 0 {
		t.Errorf("expected ship with an empty reason list, got %q %#v", result.Verdict, result.Reasons)
	}
	if len(world.scorecardService.requests) != 4 {
		t.Fatalf("expected one ScoreRun per arm per pair (4), got %d", len(world.scorecardService.requests))
	}
	scoredFolders := map[string]bool{}
	for _, scoreRequest := range world.scorecardService.requests {
		scoredFolders[scoreRequest.RunDirectory] = true
		if scoreRequest.TasksDirectory != benchABTasksDirectory || len(scoreRequest.TaskIDs) != 0 || len(scoreRequest.InfraBlockedTasks) != 0 || scoreRequest.SkipCitationCheck {
			t.Errorf("expected the task folder, no explicit ids (saved run entries) and no blocked tasks, got %+v", scoreRequest)
		}
	}
	for _, taskID := range []string{"task-a", "task-b"} {
		foundForTask := false
		for _, scoreRequest := range world.scorecardService.requests {
			if strings.HasSuffix(scoreRequest.RunDirectory, "-"+taskID) {
				foundForTask = true
			}
		}
		if !foundForTask {
			t.Errorf("expected a score request for task %s, got %+v", taskID, world.scorecardService.requests)
		}
	}
	for _, label := range []string{benchABBaselineLabel, benchABCandidateLabel} {
		for _, taskID := range []string{"task-a", "task-b"} {
			if !scoredFolders[benchABArmRunFolder(label, taskID)] {
				t.Errorf("expected %s to be scored, got %v", benchABArmRunFolder(label, taskID), scoredFolders)
			}
		}
	}
	expectedHeadline := bench.BuildScorecardHeadline([]benchmodels.ScorecardTask{benchABScoredRow("task-a", 0.30), benchABScoredRow("task-b", 0.50)})
	if result.Headline == nil || !reflect.DeepEqual(result.Headline.Baseline, expectedHeadline) || !reflect.DeepEqual(result.Headline.Candidate, expectedHeadline) {
		t.Fatalf("expected both headlines %+v, got %+v", expectedHeadline, result.Headline)
	}
	if len(result.Headline.Comparisons) != 14 {
		t.Errorf("expected 14 comparisons, got %d", len(result.Headline.Comparisons))
	}
	savedResult := benchABReadSavedResult(t, world.resultStore)
	if savedResult.SchemaVersion != benchmodels.CurrentABResultSchemaVersion || savedResult.RunID != benchABRunID || savedResult.ResultPath != benchABResultPath {
		t.Errorf("expected schema 1, run id %s and result path %s, got %d, %s, %s", benchABRunID, benchABResultPath, savedResult.SchemaVersion, savedResult.RunID, savedResult.ResultPath)
	}
	if savedResult.Verdict != benchmodels.ABVerdictShip || savedResult.Headline == nil || !savedResult.StartedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected the saved result to ship with a headline at the fixed time, got %q %v", savedResult.Verdict, savedResult.StartedAt)
	}
	if savedResult.TaskDirectory != benchABTasksDirectory || savedResult.Filter != benchABFilter || savedResult.OutputDirectory != benchABOutputDirectory ||
		savedResult.TaskTimeoutSeconds != 1200 || savedResult.Workers != 1 {
		t.Errorf("expected the request's settings in the saved result, got %+v", savedResult)
	}
}

// T19 (R13): a regressed metric gives must_not_ship, ErrCandidateMustNotShip (exit 6) naming the metrics,
// and the result is saved with the reasons.
func TestRunABWithRegressedMetricReturnsMustNotShip(t *testing.T) {
	world := newBenchABTestWorld("task-a", "task-b")
	world.scorecardService.candidateCostIncrease = 0.01

	result, err := world.runAB(benchABRequest())

	var mustNotShipError *bencherrors.ErrCandidateMustNotShip
	if !errors.As(err, &mustNotShipError) {
		t.Fatalf("expected ErrCandidateMustNotShip, got %v", err)
	}
	benchABRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
	if !reflect.DeepEqual(mustNotShipError.RegressedMetrics, []string{"total_cost_usd", "mean_cost_usd"}) {
		t.Errorf("expected total_cost_usd and mean_cost_usd, got %v", mustNotShipError.RegressedMetrics)
	}
	if mustNotShipError.RunID != benchABRunID || mustNotShipError.ResultPath != benchABResultPath {
		t.Errorf("expected run id %s and path %s, got %s and %s", benchABRunID, benchABResultPath, mustNotShipError.RunID, mustNotShipError.ResultPath)
	}
	if result == nil || result.Verdict != benchmodels.ABVerdictMustNotShip || len(result.Reasons) != 2 || result.Headline == nil {
		t.Fatalf("expected a must_not_ship result with two reasons and a headline, got %+v", result)
	}
	if !strings.HasPrefix(result.Reasons[0], "total_cost_usd regressed: ") || !strings.HasPrefix(result.Reasons[1], "mean_cost_usd regressed: ") {
		t.Errorf("expected the cost reasons in table order, got %v", result.Reasons)
	}
	savedResult := benchABReadSavedResult(t, world.resultStore)
	if savedResult.Verdict != benchmodels.ABVerdictMustNotShip || !reflect.DeepEqual(savedResult.Reasons, result.Reasons) {
		t.Errorf("expected the saved result to hold the verdict and reasons, got %q %v", savedResult.Verdict, savedResult.Reasons)
	}
}

// T20 (R09, R17, E15, E16, N40): a failing ScoreRun gives no_headline and ErrBenchABScoringFailed (exit 1); an
// infra_blocked row gives no_headline and ErrABNoHeadline (exit 6); both save the result with a null headline.
func TestRunABWhenScoringFailsOrBlocksSavesNoHeadline(t *testing.T) {
	t.Run("scoring fails (E15)", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		world.scorecardService.failingRunFolders[benchABArmRunFolder(benchABCandidateLabel, "task-a")] = errors.New("run.json is unreadable")

		result, err := world.runAB(benchABRequest())

		var scoringError *bencherrors.ErrBenchABScoringFailed
		if !errors.As(err, &scoringError) {
			t.Fatalf("expected ErrBenchABScoringFailed, got %v", err)
		}
		benchABRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
		if scoringError.Arm != benchmodels.ABArmCandidate || scoringError.ResultPath != benchABResultPath {
			t.Errorf("expected the candidate arm and the result path, got %q and %q", scoringError.Arm, scoringError.ResultPath)
		}
		if result == nil || result.Verdict != benchmodels.ABVerdictNoHeadline || result.Headline != nil {
			t.Fatalf("expected a no_headline result with a null headline, got %+v", result)
		}
		expectedReason := "scoring candidate of pair 0 failed: run.json is unreadable"
		if len(result.Reasons) != 1 || result.Reasons[0] != expectedReason {
			t.Errorf("expected reason %q, got %v", expectedReason, result.Reasons)
		}
		if benchABReadSavedResult(t, world.resultStore).Verdict != benchmodels.ABVerdictNoHeadline {
			t.Errorf("expected the saved result to say no_headline")
		}
	})
	t.Run("a row is infra_blocked (E16)", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		world.scorecardService.blockedRunFolders[benchABArmRunFolder(benchABCandidateLabel, "task-a")] = "no_simulation_run"

		result, err := world.runAB(benchABRequest())

		var noHeadlineError *bencherrors.ErrABNoHeadline
		if !errors.As(err, &noHeadlineError) || !reflect.DeepEqual(noHeadlineError.BlockedTaskIDs, []string{"task-a"}) {
			t.Fatalf("expected ErrABNoHeadline for task-a, got %v", err)
		}
		benchABRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
		if result == nil || result.Verdict != benchmodels.ABVerdictNoHeadline || result.Headline != nil {
			t.Fatalf("expected a no_headline result with a null headline, got %+v", result)
		}
		if len(result.Reasons) != 1 || !strings.Contains(result.Reasons[0], "pair 0 (task-a)") || !strings.Contains(result.Reasons[0], "no_simulation_run") {
			t.Errorf("expected one reason naming pair 0 and no_simulation_run, got %v", result.Reasons)
		}
		if benchABReadSavedResult(t, world.resultStore).Headline != nil {
			t.Errorf("expected the saved headline to be null")
		}
	})
	t.Run("baseline scoring fails", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		world.scorecardService.failingRunFolders[benchABArmRunFolder(benchABBaselineLabel, "task-b")] = errors.New("run.json is unreadable")

		result, err := world.runAB(benchABRequest())

		var scoringError *bencherrors.ErrBenchABScoringFailed
		if !errors.As(err, &scoringError) || scoringError.Arm != benchmodels.ABArmBaseline {
			t.Fatalf("expected ErrBenchABScoringFailed for the baseline arm, got %v", err)
		}
		benchABRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
		benchABRequireResult(t, result)
		expectedReason := "scoring baseline of pair 1 failed: run.json is unreadable"
		if result.Verdict != benchmodels.ABVerdictNoHeadline || len(result.Reasons) != 1 || result.Reasons[0] != expectedReason {
			t.Errorf("expected no_headline with reason %q, got %q and %v", expectedReason, result.Verdict, result.Reasons)
		}
	})
	t.Run("the baseline row is infra_blocked", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		world.scorecardService.blockedRunFolders[benchABArmRunFolder(benchABBaselineLabel, "task-b")] = "no_simulation_run"

		result, err := world.runAB(benchABRequest())

		var noHeadlineError *bencherrors.ErrABNoHeadline
		if !errors.As(err, &noHeadlineError) || !reflect.DeepEqual(noHeadlineError.BlockedTaskIDs, []string{"task-b"}) {
			t.Fatalf("expected ErrABNoHeadline for task-b, got %v", err)
		}
		benchABRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
		benchABRequireResult(t, result)
		expectedReason := "pair 1 (task-b) blocked: baseline infra_blocked: no_simulation_run"
		if result.Headline != nil || len(result.Reasons) != 1 || result.Reasons[0] != expectedReason {
			t.Errorf("expected a null headline and reason %q, got %v", expectedReason, result.Reasons)
		}
	})
	t.Run("the scorecard has no row for the task", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		world.scorecardService.rowlessRunFolders = map[string]bool{benchABArmRunFolder(benchABCandidateLabel, "task-a"): true}

		result, err := world.runAB(benchABRequest())

		var noHeadlineError *bencherrors.ErrABNoHeadline
		if !errors.As(err, &noHeadlineError) || !reflect.DeepEqual(noHeadlineError.BlockedTaskIDs, []string{"task-a"}) {
			t.Fatalf("expected ErrABNoHeadline for task-a, got %v", err)
		}
		benchABRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
		benchABRequireResult(t, result)
		if result.Verdict != benchmodels.ABVerdictNoHeadline || result.Headline != nil {
			t.Errorf("expected no_headline with a null headline, got %q", result.Verdict)
		}
		if len(result.Reasons) != 1 || !strings.Contains(result.Reasons[0], "scorecard has no row for the task") {
			t.Errorf("expected one reason saying the scorecard has no row for the task, got %v", result.Reasons)
		}
	})
}

// T21 (R16, E23, N35): a cancel during pair 2 of 4 keeps the finished arms, marks the rest not_run with their
// run order, saves the result with verdict cancelled and returns ErrBenchABCancelled (exit 10). It holds both when
// S67 answers the cancel with ErrBenchRunCancelled and when it only reports a cancelled task status.
func TestRunABCancelledMidRunMarksUnstartedArmsNotRun(t *testing.T) {
	testCases := []struct {
		name               string
		cancelWithoutError bool
	}{
		{"runner returns ErrBenchRunCancelled", false},
		{"runner returns a cancelled task status and no error", true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a", "task-b", "task-c", "task-d")
			runContext, cancelRunContext := context.WithCancel(context.Background())
			defer cancelRunContext()
			world.benchRunner.cancelRunContext = cancelRunContext
			world.benchRunner.cancelWithoutError = testCase.cancelWithoutError
			world.benchRunner.steps[benchABStepKey(benchABBaselineLabel, "task-c")] = benchABArmStep{cancelRun: true}

			result, err := world.newService().RunAB(runContext, benchABRequest())

			var cancelledError *bencherrors.ErrBenchABCancelled
			if !errors.As(err, &cancelledError) {
				t.Fatalf("expected ErrBenchABCancelled, got %v", err)
			}
			benchABRequireExitCode(t, err, sharederrors.ExitCodeCancelled)
			if cancelledError.RunID != benchABRunID || cancelledError.ResultPath != benchABResultPath {
				t.Errorf("expected run id %s and path %s, got %s and %s", benchABRunID, benchABResultPath, cancelledError.RunID, cancelledError.ResultPath)
			}
			if result == nil || result.Verdict != benchmodels.ABVerdictCancelled || result.Headline != nil || len(result.Pairs) != 4 {
				t.Fatalf("expected a cancelled result with 4 pairs and a null headline, got %+v", result)
			}
			expectedStatuses := [][2]string{
				{"completed", "completed"}, {"completed", "completed"},
				{benchmodels.ABArmStatusNotRun, benchmodels.ABArmStatusNotRun}, {benchmodels.ABArmStatusNotRun, benchmodels.ABArmStatusNotRun},
			}
			for pairIndex, pair := range result.Pairs {
				if pair.Baseline.Status != expectedStatuses[pairIndex][0] || pair.Candidate.Status != expectedStatuses[pairIndex][1] {
					t.Errorf("pair %d: expected %v, got %q and %q", pairIndex, expectedStatuses[pairIndex], pair.Baseline.Status, pair.Candidate.Status)
				}
				expectedBaselineOrder, expectedCandidateOrder := 1, 2
				if pairIndex%2 == 1 {
					expectedBaselineOrder, expectedCandidateOrder = 2, 1
				}
				if pair.Index != pairIndex || pair.Baseline.Order != expectedBaselineOrder || pair.Candidate.Order != expectedCandidateOrder {
					t.Errorf("pair %d: expected index and orders %d %d, got %+v", pairIndex, expectedBaselineOrder, expectedCandidateOrder, pair)
				}
			}
			if len(world.scorecardService.requests) != 0 {
				t.Errorf("expected no scoring, got %d ScoreRun calls", len(world.scorecardService.requests))
			}
			if benchABReadSavedResult(t, world.resultStore).Verdict != benchmodels.ABVerdictCancelled {
				t.Errorf("expected the saved result to say cancelled")
			}
			// No arm starts after the cancel: the candidate of task-c and both arms of task-d never call RunTasks.
			expectedCallKeys := []string{
				benchABStepKey(benchABBaselineLabel, "task-a"), benchABStepKey(benchABCandidateLabel, "task-a"),
				benchABStepKey(benchABCandidateLabel, "task-b"), benchABStepKey(benchABBaselineLabel, "task-b"),
				benchABStepKey(benchABBaselineLabel, "task-c"),
			}
			callKeys := []string{}
			for _, call := range world.benchRunner.calls {
				callKeys = append(callKeys, benchABStepKey(call.options.Label, call.tasks[0].ID))
			}
			if !reflect.DeepEqual(callKeys, expectedCallKeys) {
				t.Errorf("expected RunTasks calls %v, got %v", expectedCallKeys, callKeys)
			}
		})
	}
}

// T22 (R15, E24, N24, N25, N26): when saving fails, the run returns ErrSavingABResult (exit 1) whatever the
// verdict, keeps the storage error and logs it.
func TestRunABWhenSavingFailsReturnsSavingError(t *testing.T) {
	testCases := []struct {
		name   string
		change func(world *benchABTestWorld)
	}{
		{"ship", func(world *benchABTestWorld) {}},
		{"must not ship", func(world *benchABTestWorld) { world.scorecardService.candidateCostIncrease = 0.01 }},
		{"no headline", func(world *benchABTestWorld) {
			world.benchRunner.steps[benchABStepKey(benchABCandidateLabel, "task-a")] = benchABArmStep{status: benchmodels.BenchTaskStatusErrorInfra, infraReason: benchmodels.BenchInfraReasonTimeout}
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a", "task-b")
			world.resultStore = testutil.FailingFileStore{}
			var logOutput bytes.Buffer
			world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))
			testCase.change(world)

			_, err := world.runAB(benchABRequest())

			var savingError *bencherrors.ErrSavingABResult
			if !errors.As(err, &savingError) {
				t.Fatalf("expected ErrSavingABResult, got %v", err)
			}
			benchABRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the storage error to be kept, got %v", err)
			}
			if !strings.Contains(logOutput.String(), "disk full") {
				t.Errorf("expected the save error to be logged, got:\n%s", logOutput.String())
			}
		})
	}
}

// T23 (R14): ab_result.json is written last: it does not exist while any arm runs, and it exists afterwards.
func TestRunABWritesResultLastAfterEveryArm(t *testing.T) {
	world := newBenchABTestWorld("task-a", "task-b")
	world.benchRunner.watchedStore = world.resultStore

	_, err := world.runAB(benchABRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(world.benchRunner.calls) != 4 {
		t.Fatalf("expected 4 RunTasks calls, got %d", len(world.benchRunner.calls))
	}
	if world.benchRunner.sawResultDuringRun {
		t.Errorf("expected no ab_result.json while arms were still running")
	}
	if !benchABResultSaved(t, world.resultStore) {
		t.Errorf("expected %s after the run", benchABResultPath)
	}
}

// T24 (R18, E28, N51): the log names the run id, the pair count, each arm's task, arm and status, and the
// verdict; it never holds task requests or persona text, and a long reason is logged cut to 200 bytes.
func TestRunABLogsStartArmsAndVerdictWithoutTaskText(t *testing.T) {
	t.Run("ship run", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		var logOutput bytes.Buffer
		world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))

		_, err := world.runAB(benchABRequest())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		logText := logOutput.String()
		for _, expectedText := range []string{benchABRunID, "task-a", "task-b", benchmodels.ABArmBaseline, benchmodels.ABArmCandidate, "completed", benchmodels.ABVerdictShip} {
			if !strings.Contains(logText, expectedText) {
				t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logText)
			}
		}
		if !regexp.MustCompile(`pair[a-z_]*=2\b`).MatchString(logText) {
			t.Errorf("expected the log to hold the pair count 2, got:\n%s", logText)
		}
		if strings.Contains(logText, benchABSecretRequestText) || strings.Contains(logText, benchABSecretPersonaText) {
			t.Errorf("expected no task request or persona text in the log, got:\n%s", logText)
		}
	})
	t.Run("long reason is cut in the log but kept whole in the result", func(t *testing.T) {
		world := newBenchABTestWorld("task-a")
		var logOutput bytes.Buffer
		world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))
		longErrorText := strings.Repeat("x", 300)
		world.benchRunner.steps[benchABStepKey(benchABCandidateLabel, "task-a")] = benchABArmStep{noRun: true, err: errors.New(longErrorText)}

		result, _ := world.runAB(benchABRequest())

		if strings.Contains(logOutput.String(), strings.Repeat("x", 201)) {
			t.Errorf("expected reasons in the log cut to 200 bytes, got:\n%s", logOutput.String())
		}
		if result == nil || len(result.Reasons) != 1 || !strings.Contains(result.Reasons[0], longErrorText) {
			t.Errorf("expected the whole reason in the result, got %+v", result)
		}
	})
}

// T34 (R02, N14): a context cancelled before the run starts stops it before any task is loaded or run, with
// no file written; the preflight's version run notices it and returns ErrBenchABCancelled (exit 10), not exit 9.
func TestRunABWithCancelledContextStopsBeforeAnyTask(t *testing.T) {
	world := newBenchABTestWorld("task-a")
	runContext, cancelRunContext := context.WithCancel(context.Background())
	cancelRunContext()

	_, err := world.newService().RunAB(runContext, benchABRequest())

	var cancelledError *bencherrors.ErrBenchABCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrBenchABCancelled, got %v", err)
	}
	benchABRequireExitCode(t, err, sharederrors.ExitCodeCancelled)
	if len(world.processRunner.requests) != 1 {
		t.Errorf("expected only the baseline version run, got %d runs", len(world.processRunner.requests))
	}
	if len(world.benchRunner.loadCalls) != 0 {
		t.Errorf("expected no LoadBenchTasks call, got %v", world.benchRunner.loadCalls)
	}
	benchABRequireNothingRan(t, world)
}

// T35 (R03, D03, N16): an empty task list with no error is refused with ErrNoBenchTasks (exit 3), so an A/B
// run with zero pairs can never ship.
func TestRunABWithNoTasksLoadedReturnsNoBenchTasks(t *testing.T) {
	testCases := []struct {
		name           string
		taskDirectory  string
		expectedSource string
	}{
		{"tasks folder given", benchABTasksDirectory, benchABTasksDirectory},
		{"embedded tasks", "", "embedded tasks"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld()
			request := benchABRequest()
			request.TaskDirectory = testCase.taskDirectory
			var logOutput bytes.Buffer
			world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))

			result, err := world.runAB(request)

			var noTasksError *bencherrors.ErrNoBenchTasks
			if !errors.As(err, &noTasksError) {
				t.Fatalf("expected ErrNoBenchTasks, got %v", err)
			}
			benchABRequireExitCode(t, err, sharederrors.ExitCodeNotFound)
			if noTasksError.Source != testCase.expectedSource || noTasksError.Filter != benchABFilter {
				t.Errorf("expected source %q and filter %q, got %q and %q", testCase.expectedSource, benchABFilter, noTasksError.Source, noTasksError.Filter)
			}
			if !strings.Contains(logOutput.String(), benchABFailureLogText) {
				t.Errorf("expected the A/B run's own refusal to be logged, got:\n%s", logOutput.String())
			}
			if result != nil {
				t.Errorf("expected no result, got %+v", result)
			}
			benchABRequireNothingRan(t, world)
		})
	}
}

// T36 (§4.4 step 3, N23): when the run id cannot be made (random source empty), the run returns
// ErrPreparingABRun (exit 1) before any arm runs and writes no file.
func TestRunABWhenRunIDCannotBeMadeReturnsPreparingError(t *testing.T) {
	world := newBenchABTestWorld("task-a")
	world.randomSource = bytes.NewReader(nil)

	result, err := world.runAB(benchABRequest())

	var preparingError *bencherrors.ErrPreparingABRun
	if !errors.As(err, &preparingError) {
		t.Fatalf("expected ErrPreparingABRun, got %v", err)
	}
	benchABRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if result != nil {
		t.Errorf("expected no result, got %+v", result)
	}
	benchABRequireNothingRan(t, world)
}
