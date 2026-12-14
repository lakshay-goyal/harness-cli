package sharedrepositories_test

import (
	"reflect"
	"strings"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// lockRepositoryTestFileName is where the lock repository keeps the lock in the project store.
const lockRepositoryTestFileName = "forge.lock"

// T15 (R13, E32): save then find gives an equal lock, and the text has 2-space indent and [] for empty lists.
func TestLockRepositoryRoundTripsTheLockFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewLockRepository(fileStore)
	lock := &sharedmodels.ForgeLock{
		SchemaVersion: 1,
		Recipes:       []sharedmodels.LockedItem{{ID: "social/x-posting", Version: "v1.0.0", Hash: strings.Repeat("a", 64)}},
	}

	saveError := repository.SaveLock(lock)
	foundLock, findError := repository.FindLock()
	existsAfter, existsError := repository.LockExists()
	text, readError := fileStore.ReadFile(lockRepositoryTestFileName)

	if saveError != nil || findError != nil || existsError != nil || readError != nil {
		t.Fatalf("unexpected errors: %v %v %v %v", saveError, findError, existsError, readError)
	}
	if !existsAfter {
		t.Errorf("LockExists should be true after a save")
	}
	if foundLock.SchemaVersion != 1 || len(foundLock.Recipes) != 1 || foundLock.Recipes[0] != lock.Recipes[0] {
		t.Errorf("round trip changed the lock: %+v", foundLock)
	}
	expectedText := "schema_version: 1\nrecipes:\n  - id: social/x-posting\n    version: v1.0.0\n    hash: " + strings.Repeat("a", 64) + "\nconnectors: []\nprompts: []\n"
	if string(text) != expectedText {
		t.Errorf("unexpected lock text:\n%s\nwant:\n%s", text, expectedText)
	}
}

// T16 (R17): unknown keys, broken YAML and an empty file are errors.
func TestLockRepositoryRejectsUnknownKeysAndBrokenYAML(t *testing.T) {
	testCases := map[string]string{
		"unknown key": "schema_version: 1\nrecipes: []\nmystery: 1\n",
		"broken yaml": "schema_version: [1\n",
		"empty file":  "",
	}
	for name, content := range testCases {
		t.Run(name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(lockRepositoryTestFileName, []byte(content)); err != nil {
				t.Fatalf("could not write the lock: %v", err)
			}

			_, err := sharedrepositories.NewLockRepository(fileStore).FindLock()

			if err == nil {
				t.Errorf("expected an error for %s", name)
			}
		})
	}
}

// T35 (E32): a null recipes list is read as an empty list, and a missing lock does not exist.
func TestLockRepositoryReadsNullListsAndReportsMissingLock(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewLockRepository(fileStore)
	existsBefore, _ := repository.LockExists()
	if err := fileStore.WriteFile(lockRepositoryTestFileName, []byte("schema_version: 1\nrecipes: null\n")); err != nil {
		t.Fatalf("could not write the lock: %v", err)
	}

	lock, err := repository.FindLock()

	if existsBefore {
		t.Errorf("no lock should exist yet")
	}
	if err != nil || lock == nil {
		t.Fatalf("expected a lock, got %v and %v", lock, err)
	}
	if len(lock.Recipes) != 0 || !reflect.DeepEqual(lock.Connectors, lock.Prompts) {
		t.Errorf("expected empty lists, got %+v", lock)
	}
}
