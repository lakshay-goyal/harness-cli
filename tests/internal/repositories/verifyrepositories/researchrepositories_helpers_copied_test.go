package verifyrepositories_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Test helpers copied from the researchrepositories package tests, because a test can only use helpers of its own package.

// writeFailingFileStore is a memory store whose WriteFile always fails.
type writeFailingFileStore struct{ *storage.MemoryFileStore }

func (store writeFailingFileStore) WriteFile(string, []byte) error { return testutil.ErrDiskFull }

// readFailingFileStore is a memory store whose ReadFile always fails.
type readFailingFileStore struct{ *storage.MemoryFileStore }

func (store readFailingFileStore) ReadFile(string) ([]byte, error) { return nil, testutil.ErrDiskFull }

func readStoredText(t *testing.T, store types.FileStore, fileName string) string {
	t.Helper()
	data, err := store.ReadFile(fileName)
	if err != nil {
		t.Fatalf("read %s failed: %v", fileName, err)
	}
	return string(data)
}

// requireFileExists reports whether the file exists and stops the test if the check itself fails.
func requireFileExists(t *testing.T, store types.FileStore, fileName string) bool {
	t.Helper()
	exists, err := store.FileExists(fileName)
	if err != nil {
		t.Fatalf("check %s failed: %v", fileName, err)
	}
	return exists
}

// marshalForCompare turns a value into JSON text and stops the test if that fails.
func marshalForCompare(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	return string(data)
}
