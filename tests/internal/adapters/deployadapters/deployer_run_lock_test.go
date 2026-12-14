package deployadapters_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"harness_cli/internal/adapters/deployadapters"
)

// deployerLockPath returns <temp>/deploy/run.lock; the deploy folder does not exist yet.
func deployerLockPath(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "deploy", "run.lock")
}

// deployerReadFile returns the file's content, failing the test when it cannot be read.
func deployerReadFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected %s to exist, got %v", path, err)
	}
	return string(data)
}

// T14 (R18, R19): the lock is an exclusive create: a second TryAcquire is false, ReadHolder returns the content,
// Release frees it (twice is fine) and ReadHolder on a free lock is fs.ErrNotExist.
func TestFileRunLockIsExclusive(t *testing.T) {
	lockPath := deployerLockPath(t)
	runLock := deployadapters.NewFileRunLock(lockPath)
	firstHolder := []byte(`{"run_id":"run-20261128T090000-0a1b2c","started_at":"2026-11-28T09:00:00Z"}`)

	firstAcquired, firstError := runLock.TryAcquire(firstHolder)
	secondAcquired, secondError := runLock.TryAcquire([]byte(`{"run_id":"other"}`))
	holder, holderError := runLock.ReadHolder()
	releaseError := runLock.Release()
	secondReleaseError := runLock.Release()
	_, freeError := runLock.ReadHolder()
	thirdAcquired, thirdError := runLock.TryAcquire(firstHolder)

	if firstError != nil || secondError != nil || holderError != nil || releaseError != nil || secondReleaseError != nil || thirdError != nil {
		t.Fatalf("expected no errors, got %v %v %v %v %v %v", firstError, secondError, holderError, releaseError, secondReleaseError, thirdError)
	}
	if !firstAcquired || secondAcquired || !thirdAcquired {
		t.Errorf("expected acquired, held, acquired again; got %v %v %v", firstAcquired, secondAcquired, thirdAcquired)
	}
	if !bytes.Equal(holder, firstHolder) {
		t.Errorf("expected the first holder, got %q", holder)
	}
	if !errors.Is(freeError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist on a free lock, got %v", freeError)
	}
	if deployerReadFile(t, lockPath) != string(firstHolder) {
		t.Errorf("expected the lock file to hold the content")
	}
}

// T14b (R19, D20; E45, E46; finder E26): ReplaceStale is a compare-and-swap: an equal holder is replaced and no takeover
// file is left; a changed or vanished holder gives false and leaves the lock alone; a takeover file left by a crash
// gives false and both files stay.
func TestFileRunLockReplaceStaleIsCompareAndSwap(t *testing.T) {
	staleHolder := []byte(`{"run_id":"run-20261128T080000-aaaaaa","started_at":"2026-11-28T08:00:00Z"}`)
	newHolder := []byte(`{"run_id":"run-20261128T090000-0a1b2c","started_at":"2026-11-28T09:00:00Z"}`)

	t.Run("equal holder is replaced", func(t *testing.T) {
		lockPath := deployerLockPath(t)
		runLock := deployadapters.NewFileRunLock(lockPath)
		if acquired, err := runLock.TryAcquire(staleHolder); !acquired || err != nil {
			t.Fatalf("could not take the lock: %v %v", acquired, err)
		}

		replaced, err := runLock.ReplaceStale(staleHolder, newHolder)

		if err != nil || !replaced {
			t.Fatalf("expected the stale holder replaced, got %v and %v", replaced, err)
		}
		if deployerReadFile(t, lockPath) != string(newHolder) {
			t.Errorf("expected the new holder in the lock")
		}
		if _, statError := os.Stat(lockPath + ".takeover"); !errors.Is(statError, os.ErrNotExist) {
			t.Errorf("expected no takeover file left, got %v", statError)
		}
	})

	t.Run("changed holder is kept (E45)", func(t *testing.T) {
		lockPath := deployerLockPath(t)
		runLock := deployadapters.NewFileRunLock(lockPath)
		if acquired, err := runLock.TryAcquire(newHolder); !acquired || err != nil {
			t.Fatalf("could not take the lock: %v %v", acquired, err)
		}

		replaced, err := runLock.ReplaceStale(staleHolder, []byte(`{"run_id":"third"}`))

		if err != nil || replaced {
			t.Fatalf("expected false without an error, got %v and %v", replaced, err)
		}
		if deployerReadFile(t, lockPath) != string(newHolder) {
			t.Errorf("expected the lock unchanged")
		}
		if _, statError := os.Stat(lockPath + ".takeover"); !errors.Is(statError, os.ErrNotExist) {
			t.Errorf("expected no takeover file left, got %v", statError)
		}
	})

	t.Run("vanished holder (finder E26)", func(t *testing.T) {
		lockPath := deployerLockPath(t)
		runLock := deployadapters.NewFileRunLock(lockPath)

		replaced, err := runLock.ReplaceStale(staleHolder, newHolder)

		if err != nil || replaced {
			t.Errorf("expected false without an error, got %v and %v", replaced, err)
		}
	})

	t.Run("takeover file left by a crash (E46)", func(t *testing.T) {
		lockPath := deployerLockPath(t)
		runLock := deployadapters.NewFileRunLock(lockPath)
		if acquired, err := runLock.TryAcquire(staleHolder); !acquired || err != nil {
			t.Fatalf("could not take the lock: %v %v", acquired, err)
		}
		if err := os.WriteFile(lockPath+".takeover", nil, 0o644); err != nil {
			t.Fatalf("could not write the takeover file: %v", err)
		}

		replaced, err := runLock.ReplaceStale(staleHolder, newHolder)

		if err != nil || replaced {
			t.Fatalf("expected false without an error, got %v and %v", replaced, err)
		}
		if deployerReadFile(t, lockPath) != string(staleHolder) {
			t.Errorf("expected the lock unchanged")
		}
		if _, statError := os.Stat(lockPath + ".takeover"); statError != nil {
			t.Errorf("expected the crash's takeover file to stay, got %v", statError)
		}
	})
}

// T14c (R18, D20; review F05): the lock appears with its whole content at once (written to a temporary file, then
// linked), so it is never seen empty. Taking, refusing and replacing the lock leave no temporary file behind, the lock
// has mode 0644, and an empty lock file left by an older forge is replaced like any stale holder.
func TestFileRunLockAppearsWithItsContentAndLeavesNoTemporaryFile(t *testing.T) {
	holder := []byte(`{"run_id":"run-20261128T090000-0a1b2c","started_at":"2026-11-28T09:00:00Z"}`)
	newHolder := []byte(`{"run_id":"run-20261128T100000-0b1c2d","started_at":"2026-11-28T10:00:00Z"}`)

	t.Run("take, refuse and replace", func(t *testing.T) {
		lockPath := deployerLockPath(t)
		runLock := deployadapters.NewFileRunLock(lockPath)

		firstAcquired, firstError := runLock.TryAcquire(holder)
		secondAcquired, secondError := runLock.TryAcquire(newHolder)
		replaced, replaceError := runLock.ReplaceStale(holder, newHolder)

		if firstError != nil || secondError != nil || replaceError != nil || !firstAcquired || secondAcquired || !replaced {
			t.Fatalf("expected taken, held, replaced; got %v %v %v (%v %v %v)", firstAcquired, secondAcquired, replaced, firstError, secondError, replaceError)
		}
		if deployerReadFile(t, lockPath) != string(newHolder) {
			t.Errorf("expected the new holder in the lock")
		}
		deployerRequireOnlyLockFile(t, lockPath)
	})

	t.Run("an empty lock file is replaced", func(t *testing.T) {
		lockPath := deployerLockPath(t)
		if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
			t.Fatalf("could not make the deploy folder: %v", err)
		}
		if err := os.WriteFile(lockPath, nil, 0o644); err != nil {
			t.Fatalf("could not write the empty lock: %v", err)
		}
		runLock := deployadapters.NewFileRunLock(lockPath)

		acquired, acquireError := runLock.TryAcquire(holder)
		replaced, replaceError := runLock.ReplaceStale([]byte{}, holder)

		if acquireError != nil || replaceError != nil || acquired || !replaced {
			t.Fatalf("expected held, then replaced; got %v %v (%v %v)", acquired, replaced, acquireError, replaceError)
		}
		if deployerReadFile(t, lockPath) != string(holder) {
			t.Errorf("expected the holder in the lock")
		}
		deployerRequireOnlyLockFile(t, lockPath)
	})
}

// deployerRequireOnlyLockFile fails the test unless the lock's folder holds only the lock file, with mode 0644.
func deployerRequireOnlyLockFile(t *testing.T, lockPath string) {
	t.Helper()

	folderEntries, err := os.ReadDir(filepath.Dir(lockPath))
	if err != nil {
		t.Fatalf("could not list the lock folder: %v", err)
	}
	if len(folderEntries) != 1 || folderEntries[0].Name() != filepath.Base(lockPath) {
		names := []string{}
		for _, folderEntry := range folderEntries {
			names = append(names, folderEntry.Name())
		}
		t.Errorf("expected only %s in the folder, got %v", filepath.Base(lockPath), names)
	}
	info, err := os.Stat(lockPath)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("expected the lock with mode 0644, got %v (%v)", info, err)
	}
}
