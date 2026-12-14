package storage_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	storage "harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// Both a real local store and the no-links wrapper answer IsSymbolicLink.
var _ types.LinkCheckingFileStore = (*storage.LocalFileStore)(nil)

// T23 (R04.11): IsSymbolicLink looks at the path itself and never follows it.
func TestLocalFileStoreIsSymbolicLinkSeesTheLinkItself(t *testing.T) {
	testCases := []struct {
		name           string
		prepare        func(t *testing.T, rootDirectory string, outsideDirectory string)
		pathToCheck    string
		expectedIsLink bool
	}{
		{
			name: "regular file",
			prepare: func(t *testing.T, rootDirectory string, _ string) {
				t.Helper()
				writeTestFile(t, filepath.Join(rootDirectory, "plain.md"), "text")
			},
			pathToCheck: "plain.md",
		},
		{
			name: "link to a file",
			prepare: func(t *testing.T, rootDirectory string, outsideDirectory string) {
				t.Helper()
				writeTestFile(t, filepath.Join(outsideDirectory, "target.md"), "text")
				makeTestSymlink(t, filepath.Join(outsideDirectory, "target.md"), filepath.Join(rootDirectory, "link.md"))
			},
			pathToCheck:    "link.md",
			expectedIsLink: true,
		},
		{
			name: "dangling link",
			prepare: func(t *testing.T, rootDirectory string, outsideDirectory string) {
				t.Helper()
				makeTestSymlink(t, filepath.Join(outsideDirectory, "missing.md"), filepath.Join(rootDirectory, "link.md"))
			},
			pathToCheck:    "link.md",
			expectedIsLink: true,
		},
		{
			name: "link to a folder",
			prepare: func(t *testing.T, rootDirectory string, outsideDirectory string) {
				t.Helper()
				makeTestSymlink(t, outsideDirectory, filepath.Join(rootDirectory, "link.md"))
			},
			pathToCheck:    "link.md",
			expectedIsLink: true,
		},
		{
			name:        "missing path",
			prepare:     func(*testing.T, string, string) {},
			pathToCheck: "missing.md",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rootDirectory := t.TempDir()
			outsideDirectory := t.TempDir()
			testCase.prepare(t, rootDirectory, outsideDirectory)
			fileStore := storage.NewLocalFileStore(rootDirectory)

			isLink, err := fileStore.IsSymbolicLink(testCase.pathToCheck)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if isLink != testCase.expectedIsLink {
				t.Errorf("expected IsSymbolicLink to be %v, got %v", testCase.expectedIsLink, isLink)
			}
		})
	}
}

// T23 (R04.11, E28): a file in a store whose root is reached through a linked folder is not refused.
func TestLocalFileStoreIsSymbolicLinkDoesNotRefuseAFileUnderALinkedRoot(t *testing.T) {
	realDirectory := t.TempDir()
	writeTestFile(t, filepath.Join(realDirectory, "FORGE.md"), "text")
	linkedRoot := filepath.Join(t.TempDir(), "linked-root")
	makeTestSymlink(t, realDirectory, linkedRoot)
	fileStore := storage.NewLocalFileStore(linkedRoot)

	isLink, err := fileStore.IsSymbolicLink("FORGE.md")

	if err != nil || isLink {
		t.Errorf("expected false and no error, got %v and %v", isLink, err)
	}
}

// T24 (R04.11, E29): another Lstat error comes back unchanged and is not "not exist".
func TestLocalFileStoreIsSymbolicLinkReturnsOtherLstatErrors(t *testing.T) {
	rootDirectory := t.TempDir()
	writeTestFile(t, filepath.Join(rootDirectory, "plain"), "a file, not a folder")
	fileStore := storage.NewLocalFileStore(rootDirectory)

	isLink, err := fileStore.IsSymbolicLink("plain/child")

	if isLink {
		t.Error("expected false")
	}
	if err == nil {
		t.Fatal("expected an error")
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected an error that is not fs.ErrNotExist, got %v", err)
	}
}

// noLinkCheckFileStore is a FileStore with no IsSymbolicLink method (storage tests cannot import testutil).
type noLinkCheckFileStore struct {
	types.FileStore
}

// T25 (R04.11, E30): link checkers come back as the same value; other stores report no link and still read.
func TestAsLinkCheckingFileStoreKeepsLinkCheckersAndReportsNoLinkForOthers(t *testing.T) {
	localStore := storage.NewLocalFileStore(t.TempDir())
	memoryStore := storage.NewMemoryFileStore()
	if err := memoryStore.WriteFile("FORGE.md", []byte("text")); err != nil {
		t.Fatalf("arrange: %v", err)
	}

	if storage.AsLinkCheckingFileStore(localStore) != types.LinkCheckingFileStore(localStore) {
		t.Error("expected the local store back as the same value")
	}
	for name, otherStore := range map[string]types.FileStore{
		"memory store":      memoryStore,
		"fake without link": noLinkCheckFileStore{FileStore: memoryStore},
	} {
		wrappedStore := storage.AsLinkCheckingFileStore(otherStore)

		isLink, linkError := wrappedStore.IsSymbolicLink("FORGE.md")
		data, readError := wrappedStore.ReadFile("FORGE.md")

		if isLink || linkError != nil {
			t.Errorf("%s: expected false and no error, got %v and %v", name, isLink, linkError)
		}
		if readError != nil || string(data) != "text" {
			t.Errorf("%s: expected the read to reach the wrapped store, got %q and %v", name, data, readError)
		}
	}
}

// writeTestFile writes a file for a test arrangement.
func writeTestFile(t *testing.T, fullPath string, text string) {
	t.Helper()

	if err := os.WriteFile(fullPath, []byte(text), 0o644); err != nil {
		t.Fatalf("arrange: could not write %s: %v", fullPath, err)
	}
}

// makeTestSymlink creates a symbolic link, or skips the test when the host refuses.
func makeTestSymlink(t *testing.T, targetPath string, linkPath string) {
	t.Helper()

	if err := os.Symlink(targetPath, linkPath); err != nil {
		t.Skipf("symlinks are not supported here: %v", err)
	}
}
