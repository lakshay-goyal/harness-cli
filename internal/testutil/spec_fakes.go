package testutil

import (
	"embed"
	"testing"

	"harness_cli/internal/storage"
)

// specTestdataFolder is where the workflow spec test data lives inside specTestdataFiles.
const specTestdataFolder = "testdata/specs/"

// specTestdataFiles holds the workflow spec test data of S05 §4.6.
//
//go:embed testdata/specs/*.yaml
var specTestdataFiles embed.FS

// SpecTestdata returns one test-data file by name (for example "x_posting_valid.yaml").
// A missing name fails the test.
func SpecTestdata(t *testing.T, fileName string) []byte {
	t.Helper()

	data, err := specTestdataFiles.ReadFile(specTestdataFolder + fileName)
	if err != nil {
		t.Fatalf("spec test data %q is missing: %v", fileName, err)
	}
	return data
}

// NewMemoryStoreWithSpec returns a memory FileStore holding that test-data file at path.
func NewMemoryStoreWithSpec(t *testing.T, fileName string, path string) storage.FileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(path, SpecTestdata(t, fileName)); err != nil {
		t.Fatalf("could not put %q into the memory store: %v", fileName, err)
	}
	return fileStore
}

// UnreadableSpecFileStore says every file exists, but reading any file fails with ErrDiskFull.
// Every other call goes to the FileStore inside it.
type UnreadableSpecFileStore struct {
	storage.FileStore
}

// FileExists always says the file is there, so the code goes on to read it.
func (UnreadableSpecFileStore) FileExists(string) (bool, error) { return true, nil }

// ReadFile always fails.
func (UnreadableSpecFileStore) ReadFile(string) ([]byte, error) { return nil, ErrDiskFull }
