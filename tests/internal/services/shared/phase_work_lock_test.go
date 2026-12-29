package shared_test

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// noIndexPoints is a ForgeIndexService that adds nothing.
type noIndexPoints struct{ types.ForgeIndexService }

func (noIndexPoints) AddIndexPointsForPhase(sharedmodels.ProjectPhase) error { return nil }

// startLockingForgeProcess builds the phase services of one Forge process in the order of app.go: the lock inside, then
// FORGE.md, then the events. The process lives until the test ends: without a reference to it, Go could collect its open
// lock file and free the lock in the middle of the test.
func startLockingForgeProcess(t *testing.T, fileStore types.FileStore, clock *steppingClock) forgeProcess {
	t.Helper()
	events := newClockedEventLogService(fileStore, clock.now)
	locked := shared.NewLockedPhaseService(newTestPhaseService(fileStore, clock.now), storage.AsLockingFileStore(fileStore), testutil.DiscardLogger())
	indexed := shared.NewForgeIndexingPhaseService(locked, noIndexPoints{}, testutil.DiscardLogger())
	phases := shared.NewEventEmittingPhaseService(indexed, events, events, func() string { return testRunID }, clock.now)
	t.Cleanup(func() { runtime.KeepAlive(phases) })
	return forgeProcess{events: events, phases: phases}
}

// newProjectOnDisk returns a store of a new folder that has a project.
func newProjectOnDisk(t *testing.T, folder string) *storage.LocalFileStore {
	t.Helper()
	store := storage.NewLocalFileStore(folder)
	state := &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion}
	requireAllWorked(t, sharedrepositories.NewProjectRepository(store).SaveProjectState(state))
	return store
}

// requireProjectInUse checks the error of the window that comes second.
func requireProjectInUse(t *testing.T, err error) {
	t.Helper()
	var inUse *sharederrors.ErrProjectInUse
	if !errors.As(err, &inUse) || inUse.ExitCode() != sharederrors.ExitCodeConflict || !strings.Contains(err.Error(), "another Forge window is working in this project") {
		t.Errorf("expected ErrProjectInUse, got %v", err)
	}
}

// SE-3 (feature 013): while one Forge window works on a phase, a second one cannot start or continue one. It is told
// so at once, it changes nothing and it can still read. When the first window is done, the second one can work.
func TestOnlyOneForgeWindowWorksOnAPhase(t *testing.T) {
	folder := t.TempDir()
	clock := newSteppingClock(0)
	first := startLockingForgeProcess(t, newProjectOnDisk(t, folder), clock)
	secondStore := storage.NewLocalFileStore(folder)
	second := startLockingForgeProcess(t, secondStore, clock)
	requireAllWorked(t, first.phases.StartPhase(sharedmodels.PhaseIntake))
	stateBefore, err := secondStore.ReadFile(testStateFileName)
	requireAllWorked(t, err)

	startError := second.phases.StartPhase(sharedmodels.PhaseIntake)
	continueError := second.phases.ContinuePhase(sharedmodels.PhaseIntake)
	second.phases.EndRun(context.Background(), startError)
	_, readError := second.phases.CurrentState()

	requireProjectInUse(t, startError)
	requireProjectInUse(t, continueError)
	stateAfter, err := secondStore.ReadFile(testStateFileName)
	requireAllWorked(t, readError, err)
	if !bytes.Equal(stateBefore, stateAfter) {
		t.Errorf("the refused window changed state.json:\n%s\nand then\n%s", stateBefore, stateAfter)
	}
	requirePhaseEvents(t, secondStore, "intake started")

	first.phases.EndRun(context.Background(), nil)
	requireAllWorked(t, second.phases.ContinuePhase(sharedmodels.PhaseIntake))
	requireProjectInUse(t, first.phases.StartPhase(sharedmodels.PhaseIntake))
	second.phases.EndRun(cancelledRunContext(), context.Canceled)
	requireAllWorked(t, first.phases.StartPhase(sharedmodels.PhaseIntake))
}

// SE-3 (feature 013): one window may start several phases in one run, and it keeps the project until the run ends, also
// after a phase passed.
func TestAForgeWindowKeepsTheProjectUntilItsRunEnds(t *testing.T) {
	folder := t.TempDir()
	clock := newSteppingClock(0)
	first := startLockingForgeProcess(t, newProjectOnDisk(t, folder), clock)
	second := startLockingForgeProcess(t, storage.NewLocalFileStore(folder), clock)
	requireAllWorked(t, first.phases.StartPhase(sharedmodels.PhaseIntake), passIntake(first.phases),
		first.phases.StartPhase(sharedmodels.PhaseResearch))

	requireProjectInUse(t, second.phases.StartPhase(sharedmodels.PhaseIntake))
}

// SE-3 (feature 013): a phase that could not start leaves the project free, also before the run ends.
func TestAPhaseThatCannotStartLeavesTheProjectFree(t *testing.T) {
	folder := t.TempDir()
	clock := newSteppingClock(0)
	first := startLockingForgeProcess(t, newProjectOnDisk(t, folder), clock)
	second := startLockingForgeProcess(t, storage.NewLocalFileStore(folder), clock)

	if err := first.phases.StartPhase(sharedmodels.PhaseBuild); err == nil {
		t.Fatal("expected an error, because intake did not pass")
	}

	requireAllWorked(t, second.phases.StartPhase(sharedmodels.PhaseIntake))
}

// SE-3 (feature 013): forge update undeploys the live workflow and then deploys again. That deploy starts also while
// another window works on a phase, because a refusal would leave the user with nothing deployed. A deploy of a project
// whose earlier phases are not done is still refused by the phase order.
func TestADeployStartsWhileAnotherWindowWorks(t *testing.T) {
	folder := t.TempDir()
	store := newProjectOnDisk(t, folder)
	clock := newSteppingClock(0)
	first := startLockingForgeProcess(t, store, clock)
	second := startLockingForgeProcess(t, storage.NewLocalFileStore(folder), clock)
	requireAllWorked(t, first.phases.StartPhase(sharedmodels.PhaseIntake))

	var outOfOrder *sharederrors.ErrPhaseOutOfOrder
	if err := second.phases.StartPhase(sharedmodels.PhaseDeploy); !errors.As(err, &outOfOrder) {
		t.Errorf("expected ErrPhaseOutOfOrder, got %v", err)
	}
	installedState := &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
		sharedmodels.PhaseSimulate: {Status: sharedmodels.PhaseStatusPassed},
	}}
	requireAllWorked(t, sharedrepositories.NewProjectRepository(store).SaveProjectState(installedState),
		second.phases.StartPhase(sharedmodels.PhaseDeploy))
	requireProjectInUse(t, second.phases.StartPhase(sharedmodels.PhaseIntake))
}

// SE-3 (feature 013): forge update opens the same candidate folder several times in one run. A candidate belongs to the
// live run, so it takes no lock of its own and never refuses itself.
func TestTwoCandidatesOnOneFolderDoNotRefuseEachOther(t *testing.T) {
	clock := newSteppingClock(0)
	live := startLockingForgeProcess(t, newProjectOnDisk(t, t.TempDir()), clock)
	candidateFolder := t.TempDir()
	first := startLockingForgeProcess(t, newProjectOnDisk(t, candidateFolder), clock)
	second := startLockingForgeProcess(t, storage.NewLocalFileStore(candidateFolder), clock)
	live.phases.AddCandidate(first.phases)
	live.phases.AddCandidate(second.phases)

	requireAllWorked(t, first.phases.StartPhase(sharedmodels.PhaseIntake), second.phases.StartPhase(sharedmodels.PhaseIntake))
}

// SE-3 (feature 013): the lock file is kept out of git, like the other files of Forge that belong to one computer.
func TestTheLockFileIsKeptOutOfGit(t *testing.T) {
	store := newProjectOnDisk(t, t.TempDir())
	process := startLockingForgeProcess(t, store, newSteppingClock(0))

	requireAllWorked(t, process.phases.StartPhase(sharedmodels.PhaseIntake))

	gitignore, err := store.ReadFile(sharedrepositories.ForgeGitignoreFileName)
	if err != nil || !sharedrepositories.GitignoreHasLine(string(gitignore), "phase.lock") {
		t.Errorf("expected phase.lock in the .gitignore, got %q (%v)", gitignore, err)
	}
}
