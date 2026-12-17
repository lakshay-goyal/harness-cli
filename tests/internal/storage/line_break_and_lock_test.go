package storage_test

import (
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	storage "harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// noLastLineFileStore hides every extra method of a store, so AsLastLineFileStore has to wrap it.
type noLastLineFileStore struct{ types.FileStore }

// D102 (m3): a store says whether the next line can start at the end of the file. A half-written line has no line break.
func TestEndsWithLineBreakSeesAHalfWrittenLine(t *testing.T) {
	testCases := []struct {
		name, content string
		expected      bool
	}{
		{"complete lines", "first\nsecond\n", true},
		{"half a line at the end", "first\nsec", false},
		{"empty file", "", true},
	}
	for _, testCase := range testCases {
		stores := map[string]types.LastLineFileStore{
			"local":   storage.NewLocalFileStore(t.TempDir()),
			"memory":  storage.NewMemoryFileStore(),
			"wrapped": storage.AsLastLineFileStore(noLastLineFileStore{storage.NewMemoryFileStore()}),
		}
		for storeName, fileStore := range stores {
			t.Run(testCase.name+" "+storeName, func(t *testing.T) {
				missing, err := fileStore.EndsWithLineBreak("log")
				if err != nil || !missing {
					t.Errorf("a missing file: expected true, got %v (%v)", missing, err)
				}
				if err := fileStore.WriteFile("log", []byte(testCase.content)); err != nil {
					t.Fatal(err)
				}

				endsWithLineBreak, err := fileStore.EndsWithLineBreak("log")

				if err != nil || endsWithLineBreak != testCase.expected {
					t.Errorf("expected %v, got %v (%v)", testCase.expected, endsWithLineBreak, err)
				}
			})
		}
	}
}

// D102 (m2): two stores on one folder are two Forge processes. Only one of them may change a file at a time, so no
// change is lost.
func TestWithLockLosesNoChangeOfTwoStoresOnOneFolder(t *testing.T) {
	const changesPerStore = 50
	folder := t.TempDir()
	stores := []types.LockingFileStore{storage.NewLocalFileStore(folder), storage.NewLocalFileStore(folder)}
	var workers sync.WaitGroup
	for _, fileStore := range stores {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for range changesPerStore {
				if err := fileStore.WithLock(func() error { return addOneToCount(fileStore) }); err != nil {
					t.Errorf("expected the change to work, got %v", err)
				}
			}
		}()
	}
	workers.Wait()

	count, err := stores[0].ReadFile("count")

	if err != nil || string(count) != strconv.Itoa(2*changesPerStore) {
		t.Errorf("expected %d changes, got %s (%v)", 2*changesPerStore, count, err)
	}
}

// addOneToCount reads the file "count", adds one and writes it.
func addOneToCount(fileStore types.FileStore) error {
	exists, err := fileStore.FileExists("count")
	if err != nil {
		return err
	}
	count := 0
	if exists {
		data, err := fileStore.ReadFile("count")
		if err != nil {
			return err
		}
		if count, err = strconv.Atoi(string(data)); err != nil {
			return err
		}
	}
	return fileStore.WriteFile("count", []byte(strconv.Itoa(count+1)))
}

// D102 (m2): the error of the action comes back unchanged, the lock is free again, and a folder that does not exist yet
// has nobody to wait for.
func TestWithLockReturnsTheErrorAndFreesTheLock(t *testing.T) {
	for name, fileStore := range map[string]types.LockingFileStore{
		"local":       storage.NewLocalFileStore(t.TempDir()),
		"new folder":  storage.NewLocalFileStore(filepath.Join(t.TempDir(), "missing")),
		"memory":      storage.NewMemoryFileStore(),
		"other store": storage.AsLockingFileStore(noLastLineFileStore{storage.NewMemoryFileStore()}),
	} {
		actionError := errors.New("the action failed")
		firstError := fileStore.WithLock(func() error { return actionError })
		secondError := fileStore.WithLock(func() error { return nil })
		if !errors.Is(firstError, actionError) || secondError != nil {
			t.Errorf("%s: expected the action's error and then none, got %v and %v", name, firstError, secondError)
		}
	}
}
