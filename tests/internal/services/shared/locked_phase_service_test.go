package shared_test

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// brokenLockStore is a memory store whose WithLock fails while lockError is set.
type brokenLockStore struct {
	*storage.MemoryFileStore
	lockError error
}

func (store *brokenLockStore) WithLock(action func() error) error {
	if store.lockError != nil {
		return store.lockError
	}
	return store.MemoryFileStore.WithLock(action)
}

// newLockedPhaseServiceOn returns a phase service with a lock on a store that already has a project.
func newLockedPhaseServiceOn(t *testing.T, store *brokenLockStore, logger *slog.Logger) types.PhaseService {
	t.Helper()
	repository := sharedrepositories.NewProjectRepository(store)
	if err := repository.SaveProjectState(&sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion}); err != nil {
		t.Fatal(err)
	}
	inner := shared.NewPhaseService(repository, sharedrepositories.NewAuditRepository(store), logger, testutil.FixedClock())
	return shared.NewLockedPhaseService(inner, store, logger)
}

// D112 (2A-2), D114 (N1, N4): a lock that cannot be taken is a typed and logged error that says what to do.
func TestLockedPhaseServiceExplainsALockItCannotGet(t *testing.T) {
	testCases := []struct {
		name         string
		lockError    error
		expectedText string
		exitCode     int
	}{
		{"another process holds it", storage.ErrLockTimeout, "another Forge process holds this project", sharederrors.ExitCodeConflict},
		{"a folder it may not read", &fs.PathError{Op: "open", Path: ".forge", Err: fs.ErrPermission}, "chmod u+r", sharederrors.ExitCodeInternalError},
		{"a broken disk", testutil.ErrDiskFull, "could not lock the project folder", sharederrors.ExitCodeInternalError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var logText bytes.Buffer
			store := &brokenLockStore{MemoryFileStore: storage.NewMemoryFileStore(), lockError: testCase.lockError}
			service := newLockedPhaseServiceOn(t, store, slog.New(slog.NewTextHandler(&logText, nil)))

			err := service.StartPhase(sharedmodels.PhaseIntake)

			var exitCoder types.ExitCoder
			if !errors.As(err, &exitCoder) || exitCoder.ExitCode() != testCase.exitCode || !strings.Contains(err.Error(), testCase.expectedText) {
				t.Errorf("expected exit code %d and a text with %q, got %v", testCase.exitCode, testCase.expectedText, err)
			}
			if !strings.Contains(logText.String(), "locking the project failed") {
				t.Errorf("expected a log line, got %q", logText.String())
			}
		})
	}
}

// D114 (N1): a model call that is already paid keeps its result when the project is busy. Its count waits and is saved
// with the next change.
func TestLockedPhaseServiceCountsLaterWhenTheProjectIsBusy(t *testing.T) {
	const parallelCalls = 20
	store := &brokenLockStore{MemoryFileStore: storage.NewMemoryFileStore(), lockError: storage.ErrLockTimeout}
	service := newLockedPhaseServiceOn(t, store, testutil.DiscardLogger())
	var workers sync.WaitGroup
	for range parallelCalls {
		workers.Add(1)
		go func() {
			defer workers.Done()
			countError := errors.Join(service.AddBuildCost(1, false), service.AddUnknownCostTokens(10), service.AddCodexUsage(100))
			if countError != nil {
				t.Errorf("expected no error for a paid call, got %v", countError)
			}
		}()
	}
	workers.Wait()
	store.lockError = nil

	if err := service.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatal(err)
	}
	if err := service.AddBuildCost(1, false); err != nil { // the waiting counts must not be added twice
		t.Fatal(err)
	}

	state, err := sharedrepositories.NewProjectRepository(store).FindProjectState()
	if err != nil {
		t.Fatal(err)
	}
	if state.BuildCostUSD != parallelCalls+1 || state.UnknownCostTokens != 10*parallelCalls || state.CodexCalls != parallelCalls || state.CodexTokens != 100*parallelCalls {
		t.Errorf("expected every count once, got %+v", state)
	}
}

// D112 (2A-2): a count that fails for another reason than a busy project is an error, as before.
func TestLockedPhaseServiceReportsABrokenLockForACount(t *testing.T) {
	store := &brokenLockStore{MemoryFileStore: storage.NewMemoryFileStore(), lockError: testutil.ErrDiskFull}
	service := newLockedPhaseServiceOn(t, store, testutil.DiscardLogger())

	err := service.AddBuildCost(1, false)

	var lockingFailed *sharederrors.ErrLockingProject
	if !errors.As(err, &lockingFailed) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected ErrLockingProject with its cause, got %v", err)
	}
}

// D112 (2A-1): a model call of an update's candidate counts in the live project and in the candidate.
func TestCandidateCostRecorderCountsInBothProjects(t *testing.T) {
	stores := []*brokenLockStore{{MemoryFileStore: storage.NewMemoryFileStore()}, {MemoryFileStore: storage.NewMemoryFileStore()}}
	recorder := shared.NewCandidateCostRecorder(newLockedPhaseServiceOn(t, stores[0], testutil.DiscardLogger()),
		newLockedPhaseServiceOn(t, stores[1], testutil.DiscardLogger()))

	if err := errors.Join(recorder.AddBuildCost(2, true), recorder.AddUnknownCostTokens(10), recorder.AddCodexUsage(100)); err != nil {
		t.Fatal(err)
	}

	for _, store := range stores {
		state, err := sharedrepositories.NewProjectRepository(store).FindProjectState()
		if err != nil {
			t.Fatal(err)
		}
		if state.BuildCostUSD != 2 || !state.CostIsEstimate || state.UnknownCostTokens != 10 || state.CodexCalls != 1 || state.CodexTokens != 100 {
			t.Errorf("expected every count, got %+v", state)
		}
	}
}
