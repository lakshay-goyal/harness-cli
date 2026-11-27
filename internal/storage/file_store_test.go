package storage

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

// Both FileStore versions must behave the same way (Liskov substitution),
// so every test below runs against both of them.
func fileStoresUnderTest(t *testing.T) map[string]FileStore {
	return map[string]FileStore{
		"local":  NewLocalFileStore(filepath.Join(t.TempDir(), ".forge")),
		"memory": NewMemoryFileStore(),
	}
}

func TestFileStoreSavesAndReadsBackAFile(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			if err := fileStore.WriteFile("nested/state.json", []byte("hello")); err != nil {
				t.Fatalf("write failed: %v", err)
			}

			data, err := fileStore.ReadFile("nested/state.json")

			if err != nil {
				t.Fatalf("read failed: %v", err)
			}
			if string(data) != "hello" {
				t.Errorf("expected %q, got %q", "hello", string(data))
			}
		})
	}
}

func TestFileStoreReportsMissingFiles(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			exists, err := fileStore.FileExists("missing.json")
			if err != nil || exists {
				t.Errorf("expected missing file to not exist, got exists=%v err=%v", exists, err)
			}

			_, err = fileStore.ReadFile("missing.json")
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("expected fs.ErrNotExist, got %v", err)
			}
		})
	}
}
