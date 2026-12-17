package bench_test

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"path/filepath"
	"testing"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/research"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// scorecardTestRunDirectory has a space on purpose (spec E29).
const scorecardTestRunDirectory = "bench runs/run-20261128T090000-ab12cd"

// scorecardTestTaskRepository is a BenchTaskRepository that returns prepared tasks and prepared errors.
type scorecardTestTaskRepository struct {
	listedTaskIDs []string
	tasks         map[string]*benchmodels.BenchTask
	findErrors    map[string]error
	findCalls     []string
	listError     error
}

// ListTaskIDs returns the prepared ids in the order they were added.
func (repository *scorecardTestTaskRepository) ListTaskIDs() ([]string, error) {
	if repository.listError != nil {
		return nil, repository.listError
	}
	return repository.listedTaskIDs, nil
}

// FindTask remembers the id, then returns the prepared error or task, or a not-exist error.
func (repository *scorecardTestTaskRepository) FindTask(taskID string) (*benchmodels.BenchTask, error) {
	repository.findCalls = append(repository.findCalls, taskID)
	if findError, hasError := repository.findErrors[taskID]; hasError {
		return nil, findError
	}
	task, found := repository.tasks[taskID]
	if !found {
		return nil, &fs.PathError{Op: "open", Path: taskID, Err: fs.ErrNotExist}
	}
	return task, nil
}

// FindPersona is not used by scoring.
func (repository *scorecardTestTaskRepository) FindPersona(path string) (*sharedmodels.Persona, error) {
	return nil, fs.ErrNotExist
}

// scorecardTestRecordingStore counts every write, append and delete that reaches the store below it.
type scorecardTestRecordingStore struct {
	types.FileStore
	changeCount int
}

// WriteFile counts the call and passes it on.
func (store *scorecardTestRecordingStore) WriteFile(relativePath string, data []byte) error {
	store.changeCount++
	return store.FileStore.WriteFile(relativePath, data)
}

// ListAllFiles delegates to the wrapped store when it can list recursively.
func (store *scorecardTestRecordingStore) ListAllFiles(relativeDirectory string) ([]string, error) {
	lister, canList := store.FileStore.(interface {
		ListAllFiles(string) ([]string, error)
	})
	if !canList {
		return []string{}, nil
	}
	return lister.ListAllFiles(relativeDirectory)
}

// AppendFile counts the call and passes it on.
func (store *scorecardTestRecordingStore) AppendFile(relativePath string, data []byte) error {
	store.changeCount++
	return store.FileStore.AppendFile(relativePath, data)
}

// DeleteFile counts the call and passes it on.
func (store *scorecardTestRecordingStore) DeleteFile(relativePath string) error {
	store.changeCount++
	return store.FileStore.DeleteFile(relativePath)
}

// scorecardTestVerifier is a QuoteVerifierService that records the claims it was asked about.
type scorecardTestVerifier struct {
	checkedClaimIDs []string
	sourceOutcomes  map[string][]string // claim id → outcomes; a missing id gets one "supported" source
	failOnClaimID   string
	failWith        error
}

// VerifyClaims is not used by scoring.
func (verifier *scorecardTestVerifier) VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error) {
	return claims, nil
}

// CheckClaim remembers the claim and returns the prepared sources, or the prepared error.
func (verifier *scorecardTestVerifier) CheckClaim(ctx context.Context, claim researchmodels.Claim) (types.ClaimCheck, error) {
	verifier.checkedClaimIDs = append(verifier.checkedClaimIDs, claim.ID)
	if verifier.failWith != nil && verifier.failOnClaimID == claim.ID {
		return types.ClaimCheck{}, verifier.failWith
	}
	outcomes, hasOutcomes := verifier.sourceOutcomes[claim.ID]
	if !hasOutcomes {
		outcomes = []string{research.SourceOutcomeSupported}
	}
	sources := []types.SourceCheck{}
	for _, outcome := range outcomes {
		sources = append(sources, types.SourceCheck{URL: "https://example.test/page", Outcome: outcome})
	}
	return types.ClaimCheck{Claim: claim, Sources: sources}, nil
}

// scorecardTestNetworkError is an error with exit code 9, like a verifier whose network is down.
type scorecardTestNetworkError struct{}

// Error returns a fixed message.
func (scorecardTestNetworkError) Error() string { return "network is down" }

// ExitCode returns 9.
func (scorecardTestNetworkError) ExitCode() int { return 9 }

// scorecardTestWorld holds the fakes behind one BenchScorecardService under test.
type scorecardTestWorld struct {
	runDirectory      string
	taskSet           types.BenchTaskRepository
	taskRepository    *scorecardTestTaskRepository
	verifier          *scorecardTestVerifier
	innerStores       map[string]*storage.MemoryFileStore
	recordingStores   map[string]*scorecardTestRecordingStore
	openedForgeDirs   []string
	openedTaskSetDirs []string
	afterOpenHook     func(forgeDirectory string)
}

// newScorecardTestWorld builds a world with an empty task set and a verifier that supports every claim.
func newScorecardTestWorld() *scorecardTestWorld {
	taskRepository := &scorecardTestTaskRepository{tasks: map[string]*benchmodels.BenchTask{}, findErrors: map[string]error{}}
	return &scorecardTestWorld{
		runDirectory:    scorecardTestRunDirectory,
		taskSet:         taskRepository,
		taskRepository:  taskRepository,
		verifier:        &scorecardTestVerifier{sourceOutcomes: map[string][]string{}},
		innerStores:     map[string]*storage.MemoryFileStore{},
		recordingStores: map[string]*scorecardTestRecordingStore{},
	}
}

// addTask registers a task in the task set (listed after the earlier ones).
func (world *scorecardTestWorld) addTask(task *benchmodels.BenchTask) {
	world.taskRepository.tasks[task.ID] = task
	world.taskRepository.listedTaskIDs = append(world.taskRepository.listedTaskIDs, task.ID)
}

// forgeDirectory is the FORGE_DIR the service must open for a task.
func (world *scorecardTestWorld) forgeDirectory(taskID string) string {
	return filepath.Join(world.runDirectory, taskID, "workspace", ".forge")
}

// taskStore returns the store under a task's FORGE_DIR, for seeding. It is created on first use.
func (world *scorecardTestWorld) taskStore(taskID string) *storage.MemoryFileStore {
	forgeDirectory := world.forgeDirectory(taskID)
	if _, found := world.innerStores[forgeDirectory]; !found {
		world.innerStores[forgeDirectory] = storage.NewMemoryFileStore()
	}
	return world.innerStores[forgeDirectory]
}

// changeCount is how many writes, appends and deletes the service made in a task's store.
func (world *scorecardTestWorld) changeCount(taskID string) int {
	recordingStore, found := world.recordingStores[world.forgeDirectory(taskID)]
	if !found {
		return 0
	}
	return recordingStore.changeCount
}

// openTaskArtifacts is the OpenTaskArtifacts dependency: real repositories over the task's recording store.
func (world *scorecardTestWorld) openTaskArtifacts(forgeDirectory string) types.ScorecardTaskArtifacts {
	world.openedForgeDirs = append(world.openedForgeDirs, forgeDirectory)
	if world.afterOpenHook != nil {
		world.afterOpenHook(forgeDirectory)
	}
	if _, found := world.innerStores[forgeDirectory]; !found {
		world.innerStores[forgeDirectory] = storage.NewMemoryFileStore()
	}
	recordingStore := &scorecardTestRecordingStore{FileStore: world.innerStores[forgeDirectory]}
	world.recordingStores[forgeDirectory] = recordingStore
	return types.ScorecardTaskArtifacts{
		ProjectRepository:    sharedrepositories.NewProjectRepository(recordingStore),
		IntentRepository:     intakerepositories.NewIntentRepository(recordingStore),
		ResearchRepository:   researchrepositories.NewResearchRepository(recordingStore),
		EventRepository:      sharedrepositories.NewEventRepository(recordingStore),
		VariantRepository:    designrepositories.NewVariantRepository(recordingStore),
		ReportRepository:     verifyrepositories.NewReportRepository(recordingStore),
		SimulationRepository: simulaterepositories.NewSimulationRepository(recordingStore, storage.NewMemoryFileStore()),
	}
}

// dependencies returns the service dependencies wired to this world.
func (world *scorecardTestWorld) dependencies() types.BenchScorecardDependencies {
	return types.BenchScorecardDependencies{
		OpenBenchTasks: func(tasksDirectory string) types.BenchTaskRepository {
			world.openedTaskSetDirs = append(world.openedTaskSetDirs, tasksDirectory)
			return world.taskSet
		},
		OpenTaskArtifacts:    world.openTaskArtifacts,
		QuoteVerifierService: world.verifier,
	}
}

// newService builds the service with a discard logger and the fixed clock.
func (world *scorecardTestWorld) newService() types.BenchScorecardService {
	return bench.NewBenchScorecardService(world.dependencies(), testutil.DiscardLogger(), testutil.FixedClock())
}

// addCompleteTask registers the fixture task and seeds every artifact of it.
func (world *scorecardTestWorld) addCompleteTask(t *testing.T, taskID string) *benchmodels.BenchTask {
	t.Helper()
	task := scorecardTestNewTask(taskID)
	world.addTask(task)
	scorecardTestSeedCompleteTask(t, world.taskStore(taskID))
	return task
}

// scorecardTestRequest is a request for the whole task set on the default run directory.
func scorecardTestRequest(taskIDs ...string) types.ScoreRunRequest {
	return types.ScoreRunRequest{RunDirectory: scorecardTestRunDirectory, TaskIDs: taskIDs}
}

// scorecardTestFindRow returns the row of a task id, or stops the test.
func scorecardTestFindRow(t *testing.T, scorecard *benchmodels.Scorecard, taskID string) benchmodels.ScorecardTask {
	t.Helper()
	if scorecard == nil {
		t.Fatalf("expected a scorecard, got nil")
	}
	for _, row := range scorecard.Tasks {
		if row.TaskID == taskID {
			return row
		}
	}
	t.Fatalf("no row for task %q in %+v", taskID, scorecard.Tasks)
	return benchmodels.ScorecardTask{}
}

// scorecardTestRequireRate checks the parts of a rate, and its value (nil exactly when the denominator is 0).
func scorecardTestRequireRate(t *testing.T, label string, rate benchmodels.ScorecardRate, numerator int, denominator int) {
	t.Helper()
	if rate.Numerator != numerator || rate.Denominator != denominator {
		t.Errorf("%s: expected %d/%d, got %d/%d", label, numerator, denominator, rate.Numerator, rate.Denominator)
		return
	}
	if denominator == 0 {
		if rate.Value != nil {
			t.Errorf("%s: expected a nil value for %d/0, got %v", label, numerator, *rate.Value)
		}
		return
	}
	expectedValue := float64(numerator) / float64(denominator)
	if rate.Value == nil || math.Abs(*rate.Value-expectedValue) > 1e-9 {
		t.Errorf("%s: expected value %v, got %v", label, expectedValue, rate.Value)
	}
}

// scorecardTestRequireBlockedRow checks that a row is infra-blocked for the reason and carries no metrics.
func scorecardTestRequireBlockedRow(t *testing.T, row benchmodels.ScorecardTask, expectedReason string) {
	t.Helper()
	if row.Status != benchmodels.ScorecardTaskInfraBlocked || row.BlockedReason != expectedReason {
		t.Errorf("expected infra_blocked (%s), got status %q reason %q", expectedReason, row.Status, row.BlockedReason)
	}
	hasMetrics := row.HiddenRequirementRecall.Denominator != 0 || row.QuestionsAsked != 0 || row.GapRecall.Denominator != 0 ||
		row.GapPrecision.Denominator != 0 || row.CitationSupport.Denominator != 0 || row.SpecValidity.Denominator != 0 ||
		row.OracleChecks.Denominator != 0 || row.Verified || row.OracleSuccess || row.FalsePass ||
		row.CostUSD != 0 || row.WallSeconds != 0 || row.WithinLatencyTarget || len(row.RecalledRequirementIDs) != 0
	if hasMetrics {
		t.Errorf("a blocked row must not carry metrics, got %+v", row)
	}
}

// scorecardTestExistsFailingStore is a FileStore whose FileExists always fails.
type scorecardTestExistsFailingStore struct {
	types.FileStore
}

// FileExists fails like a folder without the right to look inside.
func (store scorecardTestExistsFailingStore) FileExists(relativePath string) (bool, error) {
	return false, errors.New("permission denied")
}
