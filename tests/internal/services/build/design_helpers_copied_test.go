package build_test

import (
	"testing"

	"harness_cli/internal/storage"
)

// Test helpers copied from the design package tests, because a test can only use helpers of its own package.

// newMemoryStoreWithText returns a memory store holding the text at path.
func newMemoryStoreWithText(t *testing.T, path string, text string) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(path, []byte(text)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
	return fileStore
}
