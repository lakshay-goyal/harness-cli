// This file uses the external test package so that a later testutil/<domain>_fakes.go
// may import storage without an import cycle.
package storage_test

import (
	"errors"
	"testing"

	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// FailingFileStore must still be a complete FileStore.
var _ storage.FileStore = testutil.FailingFileStore{}

// T15 (R08): every new method of the failing store returns ErrDiskFull.
func TestFailingFileStoreFailsEveryNewMethod(t *testing.T) {
	failingFileStore := testutil.FailingFileStore{}

	appendError := failingFileStore.AppendFile("events.jsonl", []byte("line\n"))
	files, listError := failingFileStore.ListFiles("research")
	deleteError := failingFileStore.DeleteFile("state.json")

	if !errors.Is(appendError, testutil.ErrDiskFull) {
		t.Errorf("expected AppendFile to return ErrDiskFull, got %v", appendError)
	}
	if !errors.Is(listError, testutil.ErrDiskFull) || files != nil {
		t.Errorf("expected ListFiles to return nil, ErrDiskFull, got %q, %v", files, listError)
	}
	if !errors.Is(deleteError, testutil.ErrDiskFull) {
		t.Errorf("expected DeleteFile to return ErrDiskFull, got %v", deleteError)
	}
}
