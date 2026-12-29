package bench_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// benchRunnerProjectDirectory is the absolute project folder of the runner fixtures; it has a space in it (E17).
const benchRunnerProjectDirectory = "/work/bench project"

// benchRunnerForgeDirectory is the absolute Forge folder of the runner fixtures.
const benchRunnerForgeDirectory = "/work/bench project/.forge"

// benchRunnerBinaryPath is the running forge binary of the runner fixtures.
const benchRunnerBinaryPath = "/opt/forge/bin/forge"

// benchRunnerRunID is the run id the fixed clock and benchRunnerRandomSource give.
const benchRunnerRunID = "run-20261128T090000-0a1b2c"

// benchRunnerRunFolder is the fixture run's folder relative to the project.
const benchRunnerRunFolder = ".forge-bench/runs/" + benchRunnerRunID

// benchRunnerRunFilePath is the fixture run's run.json relative to the project.
const benchRunnerRunFilePath = benchRunnerRunFolder + "/run.json"

// benchRunnerFakeAnthropicKey is an obviously fake secret value that the parent environment holds.
const benchRunnerFakeAnthropicKey = "fake-anthropic-key-runner-tests"

// benchRunnerJSONStdout is what a well-behaved child prints: two JSONL event lines.
const benchRunnerJSONStdout = "{\"type\":\"start\"}\n{\"type\":\"end\"}\n"

// benchRunnerMaxOutputBytes is the 16 MiB output cap of R14, written out so the test does not read the constant.
const benchRunnerMaxOutputBytes = 16 * 1024 * 1024

// benchRunnerBaseEnvironment is the parent environment of the runner fixtures.
var benchRunnerBaseEnvironment = []string{
	"PATH=/usr/bin", "HOME=/home/sam", "ANTHROPIC_API_KEY=" + benchRunnerFakeAnthropicKey,
	"GITHUB_TOKEN=fake-github-token", "FORGE_DIR=/real/.forge", "FORGE_DEPLOYER=live",
}

// benchRunnerRandomSource returns random bytes that make the run id end in 0a1b2c.
func benchRunnerRandomSource() io.Reader {
	return bytes.NewReader([]byte{0x0a, 0x1b, 0x2c})
}

// benchRunnerStep is what the fake child does for one task.
type benchRunnerStep struct {
	exitCode     int
	stdout       string
	stderr       string
	err          error
	truncated    bool
	cancelRun    bool          // when true, the run's context is cancelled and context.Canceled returned
	advanceClock time.Duration // how far the fake clock moves while the child runs
	sleep        time.Duration // how long the child takes in real time (parallelism test)
	onRun        func(request types.ProcessRequest)
}

// benchRunnerDefaultStep is a child that prints two JSONL lines and exits 0.
func benchRunnerDefaultStep() benchRunnerStep {
	return benchRunnerStep{exitCode: 0, stdout: benchRunnerJSONStdout}
}

// benchRunnerFakeProcessRunner plays one step per task (keyed by task id) and records every request.
type benchRunnerFakeProcessRunner struct {
	mutex         sync.Mutex
	knownBinaries map[string]bool
	lookPathed    []string
	steps         map[string]benchRunnerStep
	requests      []types.ProcessRequest
	running       int
	maxRunning    int
	cancelRun     context.CancelFunc
	clock         *benchRunnerClock
}

// LookPath returns the program when it is a known binary, or exec's not-found error.
func (runner *benchRunnerFakeProcessRunner) LookPath(program string) (string, error) {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()

	runner.lookPathed = append(runner.lookPathed, program)
	if !runner.knownBinaries[program] {
		return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
	}
	return program, nil
}

// Run records the request, plays the task's step and returns its result.
func (runner *benchRunnerFakeProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	step := runner.startRun(request)
	defer runner.finishRun()

	if step.onRun != nil {
		step.onRun(request)
	}
	if step.sleep > 0 {
		time.Sleep(step.sleep)
	}
	if runner.clock != nil {
		runner.clock.advance(step.advanceClock)
	}
	if step.cancelRun {
		runner.cancelRun()
		return types.ProcessResult{}, context.Canceled
	}
	if step.err != nil {
		return types.ProcessResult{}, step.err
	}
	return types.ProcessResult{
		ExitCode:        step.exitCode,
		Stdout:          []byte(step.stdout),
		Stderr:          []byte(step.stderr),
		StdoutTruncated: step.truncated,
	}, nil
}

// startRun records the request, counts it as running and returns the step of its task.
func (runner *benchRunnerFakeProcessRunner) startRun(request types.ProcessRequest) benchRunnerStep {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()

	runner.requests = append(runner.requests, request)
	runner.running++
	if runner.running > runner.maxRunning {
		runner.maxRunning = runner.running
	}
	step, found := runner.steps[benchRunnerTaskIDOf(request)]
	if !found {
		return benchRunnerDefaultStep()
	}
	return step
}

// finishRun counts one running child as ended.
func (runner *benchRunnerFakeProcessRunner) finishRun() {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()

	runner.running--
}

// runCount returns how many children were started.
func (runner *benchRunnerFakeProcessRunner) runCount() int {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()

	return len(runner.requests)
}

// requestFor returns the request of a task, and whether there was one.
func (runner *benchRunnerFakeProcessRunner) requestFor(taskID string) (types.ProcessRequest, bool) {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()

	for _, request := range runner.requests {
		if benchRunnerTaskIDOf(request) == taskID {
			return request, true
		}
	}
	return types.ProcessRequest{}, false
}

// benchRunnerTaskIDOf reads the task id from the request's working directory <task>/workspace.
func benchRunnerTaskIDOf(request types.ProcessRequest) string {
	return filepath.Base(filepath.Dir(request.WorkingDirectory))
}

// benchRunnerClock is a clock the fake child can move on; it starts at testutil.FixedTime.
type benchRunnerClock struct {
	mutex sync.Mutex
	now   time.Time
}

// newBenchRunnerClock returns a clock that starts at start.
func newBenchRunnerClock(start time.Time) *benchRunnerClock {
	return &benchRunnerClock{now: start}
}

// currentTime returns the clock's time.
func (clock *benchRunnerClock) currentTime() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()

	return clock.now
}

// advance moves the clock by duration (a negative duration moves it back).
func (clock *benchRunnerClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()

	clock.now = clock.now.Add(duration)
}

// benchRunnerFileStore is a memory store that records every written path and can fail chosen writes.
type benchRunnerFileStore struct {
	*storage.MemoryFileStore
	mutex           sync.Mutex
	writtenPaths    []string
	failingSuffixes map[string]int // path suffix → how many writes of it succeed before every next one fails
	writeCounts     map[string]int
	existsError     error // when set, FileExists fails with it
}

// newBenchRunnerFileStore returns an empty store that never fails.
func newBenchRunnerFileStore() *benchRunnerFileStore {
	return &benchRunnerFileStore{
		MemoryFileStore: storage.NewMemoryFileStore(),
		failingSuffixes: map[string]int{},
		writeCounts:     map[string]int{},
	}
}

// WriteFile records the path and fails with testutil.ErrDiskFull when its suffix has no successful writes left.
func (store *benchRunnerFileStore) WriteFile(relativePath string, data []byte) error {
	if store.shouldFail(relativePath) {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// shouldFail records the write and says whether it must fail.
func (store *benchRunnerFileStore) shouldFail(relativePath string) bool {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	store.writtenPaths = append(store.writtenPaths, relativePath)
	for suffix, allowedWrites := range store.failingSuffixes {
		if !strings.HasSuffix(relativePath, suffix) {
			continue
		}
		store.writeCounts[suffix]++
		if store.writeCounts[suffix] > allowedWrites {
			return true
		}
	}
	return false
}

// FileExists fails with existsError when it is set.
func (store *benchRunnerFileStore) FileExists(relativePath string) (bool, error) {
	if store.existsError != nil {
		return false, store.existsError
	}
	return store.MemoryFileStore.FileExists(relativePath)
}

// writtenPathList returns a copy of every path a write was tried on.
func (store *benchRunnerFileStore) writtenPathList() []string {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	return append([]string(nil), store.writtenPaths...)
}

// benchRunnerFakeTaskRepository returns canned task ids, tasks and errors.
type benchRunnerFakeTaskRepository struct {
	taskIDs    []string
	tasks      map[string]*benchmodels.BenchTask
	listError  error
	findErrors map[string]error
	findCalls  []string
}

// ListTaskIDs returns the canned ids or error.
func (repository *benchRunnerFakeTaskRepository) ListTaskIDs() ([]string, error) {
	return repository.taskIDs, repository.listError
}

// FindTask records the id and returns its canned task or error.
func (repository *benchRunnerFakeTaskRepository) FindTask(taskID string) (*benchmodels.BenchTask, error) {
	repository.findCalls = append(repository.findCalls, taskID)
	if err := repository.findErrors[taskID]; err != nil {
		return nil, err
	}
	return repository.tasks[taskID], nil
}

// FindPersona is not used by the runner.
func (repository *benchRunnerFakeTaskRepository) FindPersona(path string) (*sharedmodels.Persona, error) {
	return nil, exec.ErrNotFound
}

// benchRunnerPersona returns a persona that passes adapters.CheckPersona.
func benchRunnerPersona() *sharedmodels.Persona {
	return &sharedmodels.Persona{
		SchemaVersion:         sharedmodels.CurrentPersonaSchemaVersion,
		ID:                    "career-switcher",
		Name:                  "Sam, a designer moving into product management",
		DefaultFreeTextAnswer: "No preference; use your best judgement.",
		HiddenRequirements: []sharedmodels.HiddenRequirement{{
			ID: "H1", Text: "Only remote roles.", Slots: []string{"preferences"}, Keywords: []string{"remote"},
			Answer: "Remote only.", Recall: sharedmodels.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"remote"}},
		}},
	}
}

// benchRunnerTask returns a valid task with the given id and category.
func benchRunnerTask(taskID string, category string) benchmodels.BenchTask {
	return benchmodels.BenchTask{
		SchemaVersion: benchmodels.CurrentBenchTaskSchemaVersion,
		ID:            taskID,
		Request:       "Build the " + taskID + " workflow for me.",
		Category:      category,
		Difficulty:    benchmodels.BenchDifficultyEasy,
		Feasibility:   benchmodels.BenchFeasibilityFeasible,
		Persona:       benchRunnerPersona(),
		ReferenceSpec: &designmodels.WorkflowSpec{},
	}
}

// benchRunnerTwoTasks are the two tasks of the §4.2 example.
func benchRunnerTwoTasks() []benchmodels.BenchTask {
	return []benchmodels.BenchTask{
		benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch),
		benchRunnerTask("social-weekly-post", benchmodels.BenchCategorySocialPosting),
	}
}

// benchRunnerFixture holds a runner built on fakes, with every fake reachable by the test.
type benchRunnerFixture struct {
	fileStore             *benchRunnerFileStore
	processRunner         *benchRunnerFakeProcessRunner
	embeddedRepository    *benchRunnerFakeTaskRepository
	directoryRepository   *benchRunnerFakeTaskRepository
	openedDirectories     []string
	clock                 *benchRunnerClock
	logOutput             *bytes.Buffer
	randomSource          io.Reader
	settings              types.BenchRunnerSettings
	runContext            context.Context
	cancelRunContext      context.CancelFunc
	openTaskDirectoryHook func(absoluteDirectory string) types.BenchTaskRepository
	projectStoreOverride  types.FileStore // when set, the runner saves here instead of fileStore
	loginService          *testutil.FakeLoginService
	taskCredentials       *benchTaskCredentialsStores
	openedPriceFolders    *benchOpenedPriceFolders
}

// benchOpenedPriceFolders opens price lists on disk, as production does, and remembers the folders. Tasks run in
// parallel, so the list is guarded by a mutex.
type benchOpenedPriceFolders struct {
	mutex   sync.Mutex
	folders []string
}

// Open returns the price list repository of that global Forge folder.
func (opened *benchOpenedPriceFolders) Open(globalForgeDirectory string) types.ModelPriceRepository {
	opened.mutex.Lock()
	defer opened.mutex.Unlock()

	opened.folders = append(opened.folders, globalForgeDirectory)
	return sharedrepositories.NewModelPriceRepository(storage.NewLocalFileStore(globalForgeDirectory))
}

// list returns a copy of the opened folders.
func (opened *benchOpenedPriceFolders) list() []string {
	opened.mutex.Lock()
	defer opened.mutex.Unlock()

	return append([]string{}, opened.folders...)
}

// benchTaskCredentialsStores opens one memory credentials store per forge folder and keeps them, so a test can read
// what was saved into each task's folder. Tasks run in parallel, so the map is guarded by a mutex.
type benchTaskCredentialsStores struct {
	mutex  sync.Mutex
	Stores map[string]*storage.MemoryFileStore
}

// Open returns a credentials repository on the memory store of that forge folder.
func (stores *benchTaskCredentialsStores) Open(absoluteForgeDirectory string) types.CredentialsRepository {
	stores.mutex.Lock()
	defer stores.mutex.Unlock()

	store, found := stores.Stores[absoluteForgeDirectory]
	if !found {
		store = storage.NewMemoryFileStore()
		stores.Stores[absoluteForgeDirectory] = store
	}
	return sharedrepositories.NewCredentialsRepository(store)
}

// newBenchRunnerFixture returns a runner whose embedded tasks are the given tasks, in that order.
func newBenchRunnerFixture(t *testing.T, tasks ...benchmodels.BenchTask) *benchRunnerFixture {
	t.Helper()

	runContext, cancelRunContext := context.WithCancel(context.Background())
	t.Cleanup(cancelRunContext)
	clock := newBenchRunnerClock(testutil.FixedTime)
	fixture := &benchRunnerFixture{
		fileStore: newBenchRunnerFileStore(),
		processRunner: &benchRunnerFakeProcessRunner{
			knownBinaries: map[string]bool{benchRunnerBinaryPath: true},
			steps:         map[string]benchRunnerStep{},
			cancelRun:     cancelRunContext,
			clock:         clock,
		},
		embeddedRepository:  benchRunnerRepositoryOf(tasks),
		directoryRepository: benchRunnerRepositoryOf(tasks),
		clock:               clock,
		logOutput:           &bytes.Buffer{},
		randomSource:        benchRunnerRandomSource(),
		settings: types.BenchRunnerSettings{
			ProjectDirectory: benchRunnerProjectDirectory,
			ForgeDirectory:   benchRunnerForgeDirectory,
			ForgeBinaryPath:  benchRunnerBinaryPath,
			BaseEnvironment:  benchRunnerBaseEnvironment,
		},
		runContext:         runContext,
		cancelRunContext:   cancelRunContext,
		loginService:       &testutil.FakeLoginService{Err: sharederrors.NewErrNotLoggedIn(benchRunnerForgeDirectory)},
		taskCredentials:    &benchTaskCredentialsStores{Stores: map[string]*storage.MemoryFileStore{}},
		openedPriceFolders: &benchOpenedPriceFolders{},
	}
	return fixture
}

// benchRunnerRepositoryOf returns a fake task repository that lists the tasks in the given order.
func benchRunnerRepositoryOf(tasks []benchmodels.BenchTask) *benchRunnerFakeTaskRepository {
	repository := &benchRunnerFakeTaskRepository{taskIDs: []string{}, tasks: map[string]*benchmodels.BenchTask{}, findErrors: map[string]error{}}
	for index := range tasks {
		task := tasks[index]
		repository.taskIDs = append(repository.taskIDs, task.ID)
		repository.tasks[task.ID] = &task
	}
	return repository
}

// openTaskDirectory records the folder and returns the directory repository (or the hook's repository).
func (fixture *benchRunnerFixture) openTaskDirectory(absoluteDirectory string) types.BenchTaskRepository {
	fixture.openedDirectories = append(fixture.openedDirectories, absoluteDirectory)
	if fixture.openTaskDirectoryHook != nil {
		return fixture.openTaskDirectoryHook(absoluteDirectory)
	}
	return fixture.directoryRepository
}

// service builds the real runner on the fixture's fakes.
func (fixture *benchRunnerFixture) service() types.BenchRunnerService {
	var projectStore types.FileStore = fixture.fileStore
	if fixture.projectStoreOverride != nil {
		projectStore = fixture.projectStoreOverride
	}
	dependencies := types.BenchRunnerDependencies{
		ProcessRunner:          fixture.processRunner,
		BenchRunRepository:     benchrepositories.NewBenchRunRepository(projectStore),
		EmbeddedTaskRepository: fixture.embeddedRepository,
		OpenTaskDirectory:      fixture.openTaskDirectory,
		LoginService:           fixture.loginService,
		OpenTaskCredentials:    fixture.taskCredentials.Open,
		OpenModelPrices:        fixture.openedPriceFolders.Open,
		Logger:                 slog.New(slog.NewTextHandler(fixture.logOutput, nil)),
		Clock:                  fixture.clock.currentTime,
		RandomSource:           fixture.randomSource,
	}
	return bench.NewBenchRunnerService(dependencies, fixture.settings)
}

// benchRunnerOptions returns the default options of forge bench run.
func benchRunnerOptions() benchmodels.BenchRunOptions {
	return benchmodels.BenchRunOptions{
		OutputDirectory: ".forge-bench",
		Parallelism:     2,
		TaskTimeout:     30 * time.Minute,
	}
}

// benchRunnerReadSavedRun decodes the run.json saved in the store, or fails the test.
func benchRunnerReadSavedRun(t *testing.T, fileStore types.FileStore, runFilePath string) benchmodels.BenchRun {
	t.Helper()

	run, err := benchRunnerDecodeRunFile(fileStore, runFilePath)
	if err != nil {
		t.Fatalf("expected a readable %s, got %v", runFilePath, err)
	}
	return run
}

// benchRunnerDecodeRunFile decodes the run.json saved in the store; safe to call from a fake child's goroutine.
func benchRunnerDecodeRunFile(fileStore types.FileStore, runFilePath string) (benchmodels.BenchRun, error) {
	var run benchmodels.BenchRun
	runBytes, err := fileStore.ReadFile(runFilePath)
	if err != nil {
		return run, err
	}
	err = json.Unmarshal(runBytes, &run)
	return run, err
}

// benchRunnerTaskRunOf returns the run's result for one task.
func benchRunnerTaskRunOf(t *testing.T, run *benchmodels.BenchRun, taskID string) benchmodels.BenchTaskRun {
	t.Helper()

	if run == nil {
		t.Fatalf("expected a run holding task %s, got nil", taskID)
	}
	for _, taskRun := range run.Tasks {
		if taskRun.TaskID == taskID {
			return taskRun
		}
	}
	t.Fatalf("expected task %s in the run, got %+v", taskID, run.Tasks)
	return benchmodels.BenchTaskRun{}
}

// benchRunnerRequireNothingWritten fails when the runner wrote any file or started any child.
func benchRunnerRequireNothingWritten(t *testing.T, fixture *benchRunnerFixture) {
	t.Helper()

	if written := fixture.fileStore.writtenPathList(); len(written) != 0 {
		t.Errorf("expected nothing written, got %v", written)
	}
	if fixture.processRunner.runCount() != 0 {
		t.Errorf("expected no child started, got %d", fixture.processRunner.runCount())
	}
}
