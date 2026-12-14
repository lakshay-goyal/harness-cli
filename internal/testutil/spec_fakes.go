package testutil

import (
	"embed"
	"testing"

	"harness_cli/internal/storage"
	"harness_cli/internal/types"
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
func NewMemoryStoreWithSpec(t *testing.T, fileName string, path string) types.FileStore {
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
	types.FileStore
}

// FileExists always says the file is there, so the code goes on to read it.
func (UnreadableSpecFileStore) FileExists(string) (bool, error) { return true, nil }

// ReadFile always fails.
func (UnreadableSpecFileStore) ReadFile(string) ([]byte, error) { return nil, ErrDiskFull }

// ChangingSpecFileStore counts every ReadFile call. The first read returns the stored bytes;
// every later read returns LaterContent. Code that reads the spec twice sees two different specs.
type ChangingSpecFileStore struct {
	types.FileStore
	LaterContent []byte
	ReadCount    int
}

// ReadFile counts the read, then returns the stored bytes the first time and LaterContent after that.
func (store *ChangingSpecFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.ReadCount++
	if store.ReadCount > 1 {
		return store.LaterContent, nil
	}
	return store.FileStore.ReadFile(relativePath)
}
