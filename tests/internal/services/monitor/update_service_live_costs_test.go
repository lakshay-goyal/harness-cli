package monitor_test

import (
	"errors"
	"testing"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// D112 (2A-1): what another command counted while the update ran must be in state.json after an install, after a failed
// install and after an abort. Only the costs stay live: the phases and the gates belong to the installed version.
func TestUpdateKeepsTheCostsCountedInBetween(t *testing.T) {
	t.Run("install", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.deployService.cancelOnUndeploy = func() {
			countOneRunAndOneCodexCall(t, kit)
			approveSimulationInCandidate(t, kit)
		}

		kit.runUpdateToCanary(t)

		expectCountedState(t, kit, 1, 1)
	})
	t.Run("rollback of a failed install", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.deployService.cancelOnUndeploy = func() {
			countOneRunAndOneCodexCall(t, kit)
			approveSimulationInCandidate(t, kit)
		}
		kit.deployService.deployErrors = []error{testutil.ErrDiskFull}

		_, err := kit.runUpdate(t, types.UpdateRequest{Change: updateTestChange})

		var installFailed *monitorerrors.ErrUpdateInstallFailed
		if !errors.As(err, &installFailed) {
			t.Fatalf("expected ErrUpdateInstallFailed, got %v", err)
		}
		expectCountedState(t, kit, 1, 0)
	})
	t.Run("abort of a canary", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.runUpdateToCanary(t)
		countOneRunAndOneCodexCall(t, kit)
		countOneRunAndOneCodexCall(t, kit)

		if _, err := kit.service(t).AbortUpdate(kit.ctx); err != nil {
			t.Fatal(err)
		}

		expectCountedState(t, kit, 2, 0)
	})
}

// D38, D112: a live state.json that is missing or broken has no costs to keep, and must not stop the way back.
func TestAbortUpdateRestoresABrokenLiveState(t *testing.T) {
	testCases := []struct {
		name   string
		damage func(t *testing.T, kit *updateTestKit)
	}{
		{name: "broken", damage: func(t *testing.T, kit *updateTestKit) {
			t.Helper()
			updateTestWrite(t, kit.forgeStore, "state.json", `{"schema_version":3,`)
		}},
		{name: "missing", damage: func(t *testing.T, kit *updateTestKit) {
			t.Helper()
			if err := kit.forgeStore.DeleteFile("state.json"); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			kit := newUpdateTestKit(t)
			kit.runUpdateToCanary(t)
			testCase.damage(t, kit)

			if _, err := kit.service(t).AbortUpdate(kit.ctx); err != nil {
				t.Fatal(err)
			}

			if _, err := sharedrepositories.NewProjectRepository(kit.forgeStore).FindProjectState(); err != nil {
				t.Errorf("expected the state.json from before the update, got %v", err)
			}
		})
	}
}

// D112 (2A-1): the install reads and writes state.json while it holds the lock, so no count can come in between.
func TestUpdateWritesTheLiveStateUnderTheLock(t *testing.T) {
	kit := newUpdateTestKit(t)
	lockedStore := &lockWatchingStore{updateTrackingFileStore: kit.forgeStore}
	kit.dependencies.StateLock = lockedStore
	kit.dependencies.WorkspaceRepository = monitorrepositories.NewUpdateWorkspaceRepository(lockedStore, kit.projectStore)

	kit.runUpdateToCanary(t)
	if _, err := kit.service(t).AbortUpdate(kit.ctx); err != nil {
		t.Fatal(err)
	}

	if lockedStore.lockedWrites != 2 || lockedStore.unlockedWrites != 0 {
		t.Errorf("expected 2 writes of state.json, all under the lock, got %d with and %d without it", lockedStore.lockedWrites, lockedStore.unlockedWrites)
	}
}

// D114 (N1): an update that cannot get the lock says that another process holds the project.
func TestUpdateSaysThatTheProjectIsBusy(t *testing.T) {
	kit := newUpdateTestKit(t)
	kit.dependencies.StateLock = busyStore{kit.forgeStore}

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: updateTestChange})

	var busy *sharederrors.ErrProjectBusy
	if !errors.As(err, &busy) {
		t.Errorf("expected ErrProjectBusy inside, got %v", err)
	}
}

// busyStore is a store whose lock another process never gives back.
type busyStore struct{ types.FileStore }

func (busyStore) WithLock(func() error) error { return storage.ErrLockTimeout }

// lockWatchingStore counts the writes of the live state.json with and without the lock.
type lockWatchingStore struct {
	*updateTrackingFileStore
	isLocked                     bool
	lockedWrites, unlockedWrites int
}

func (store *lockWatchingStore) WithLock(action func() error) error {
	store.isLocked = true
	defer func() { store.isLocked = false }()
	return action()
}

func (store *lockWatchingStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == sharedrepositories.ProjectStateFileName {
		if store.isLocked {
			store.lockedWrites++
		} else {
			store.unlockedWrites++
		}
	}
	return store.updateTrackingFileStore.WriteFile(relativePath, data)
}

// countOneRunAndOneCodexCall changes the live state.json like another Forge process does after a model call.
func countOneRunAndOneCodexCall(t *testing.T, kit *updateTestKit) {
	t.Helper()
	repository := sharedrepositories.NewProjectRepository(kit.forgeStore)
	state, err := repository.FindProjectState()
	if err != nil {
		t.Fatal(err)
	}
	state.BuildCostUSD++
	state.CostIsEstimate = true
	state.UnknownCostRuns++
	state.UnknownCostTokens += 40
	state.HasUnknownCost = true
	state.CodexCalls++
	state.CodexTokens += 300
	if err := repository.SaveProjectState(state); err != nil {
		t.Fatal(err)
	}
}

// approveSimulationInCandidate adds a gate to the state of the candidate, like the accept stage does.
func approveSimulationInCandidate(t *testing.T, kit *updateTestKit) {
	t.Helper()
	const candidateState = "updates/current/candidate/project/.forge/state.json"
	updateTestWrite(t, kit.forgeStore, candidateState, `{"schema_version":3,"gates":[{"gate":"simulation_accepted"}]}`)
}

// expectCountedState checks the costs of the live state after so many counted runs, and the number of its gates.
func expectCountedState(t *testing.T, kit *updateTestKit, countedRuns int, gates int) {
	t.Helper()
	state, err := sharedrepositories.NewProjectRepository(kit.forgeStore).FindProjectState()
	if err != nil {
		t.Fatal(err)
	}
	if state.BuildCostUSD != float64(countedRuns) || state.UnknownCostRuns != countedRuns || state.UnknownCostTokens != 40*countedRuns ||
		state.CodexCalls != countedRuns || state.CodexTokens != 300*countedRuns {
		t.Errorf("expected the costs of %d runs, got %+v", countedRuns, state)
	}
	if (state.CostQuality != sharedmodels.CostQuality{HasUnknownCost: true, CostIsEstimate: true}) {
		t.Errorf("expected an estimate with an unknown part, got %+v", state.CostQuality)
	}
	if len(state.Gates) != gates {
		t.Errorf("expected the %d gates of the installed version, got %+v", gates, state.Gates)
	}
}

// D121 R2-1: a busy state lock stops an update before Undeploy, so the live workflow is never left undeployed.
func TestUpdateDoesNotUndeployWhenTheLockIsBusy(t *testing.T) {
	kit := newUpdateTestKit(t)
	kit.dependencies.StateLock = busyStore{kit.forgeStore}

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: updateTestChange})

	if err == nil {
		t.Fatal("expected the busy lock to stop the update")
	}
	if kit.deployService.undeployCalls != 0 {
		t.Errorf("expected Undeploy not to be called, got %d calls", kit.deployService.undeployCalls)
	}
}
