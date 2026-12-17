package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// DeleteFolder removes the whole folder and nothing next to it, and a missing folder is fine.
func TestFileStoreDeleteFolderRemovesEverythingBelowIt(t *testing.T) {
	for name, fileStore := range fileStoresUnderTest(t) {
		t.Run(name, func(t *testing.T) {
			folderStore, canDeleteFolders := fileStore.(types.FolderDeletingStore)
			if !canDeleteFolders {
				t.Fatal("the store cannot delete folders")
			}
			writeFilesForTest(t, fileStore, "exports/main.py", "exports/.venv/lib/a/b.py", "exports-old/main.py")

			for range 2 { // the second time the folder is missing
				if err := folderStore.DeleteFolder("exports"); err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
			}

			for path, wantExists := range map[string]bool{"exports/main.py": false, "exports/.venv/lib/a/b.py": false, "exports-old/main.py": true} {
				if exists, err := fileStore.FileExists(path); err != nil || exists != wantExists {
					t.Errorf("%s exists = %v (%v), want %v", path, exists, err, wantExists)
				}
			}
		})
	}
}

// The root folder and everything outside it are refused.
func TestFileStoreDeleteFolderStaysInsideTheStore(t *testing.T) {
	for name, fileStore := range fileStoresUnderTest(t) {
		t.Run(name, func(t *testing.T) {
			writeFilesForTest(t, fileStore, "main.py")
			folderStore, _ := fileStore.(types.FolderDeletingStore)
			for _, directory := range []string{"", ".", "a/..", "..", "../other", "/"} {
				if err := folderStore.DeleteFolder(directory); !errors.Is(err, storage.ErrNotInsideStore) {
					t.Errorf("DeleteFolder(%q) = %v, want ErrNotInsideStore", directory, err)
				}
			}
			if exists, err := fileStore.FileExists("main.py"); err != nil || !exists {
				t.Errorf("main.py exists = %v (%v), want it kept", exists, err)
			}
		})
	}
}

// A link inside the folder is removed; what it points to stays. An environment links to the Python it was made with.
func TestLocalDeleteFolderNeverFollowsALink(t *testing.T) {
	rootDirectory, outsideDirectory := t.TempDir(), t.TempDir()
	outsideFile := filepath.Join(outsideDirectory, "python3.12")
	writeTestFile(t, outsideFile, "python")
	if err := os.MkdirAll(filepath.Join(rootDirectory, "exports"), 0o750); err != nil {
		t.Fatal(err)
	}
	makeTestSymlink(t, outsideDirectory, filepath.Join(rootDirectory, "exports", "bin"))

	if err := storage.NewLocalFileStore(rootDirectory).DeleteFolder("exports"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(outsideFile); err != nil {
		t.Errorf("the file behind the link is gone: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(rootDirectory, "exports")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder is still there: %v", err)
	}
}
