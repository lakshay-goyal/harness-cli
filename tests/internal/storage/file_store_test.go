package storage_test

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	storage "harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// Both FileStore versions must behave the same way (Liskov substitution),
// so every test below runs against both of them.
func fileStoresUnderTest(t *testing.T) map[string]types.FileStore {
	t.Helper()

	return map[string]types.FileStore{
		"local":  storage.NewLocalFileStore(filepath.Join(t.TempDir(), ".forge")),
		"memory": storage.NewMemoryFileStore(),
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

// readFileForTest reads a file and stops the test when it cannot.
func readFileForTest(t *testing.T, fileStore types.FileStore, relativePath string) string {
	t.Helper()

	data, err := fileStore.ReadFile(relativePath)
	if err != nil {
		t.Fatalf("read %q failed: %v", relativePath, err)
	}
	return string(data)
}

// writeFilesForTest saves every file with a short body and stops the test on failure.
func writeFilesForTest(t *testing.T, fileStore types.FileStore, relativePaths ...string) {
	t.Helper()

	for _, relativePath := range relativePaths {
		if err := fileStore.WriteFile(relativePath, []byte("content of "+relativePath)); err != nil {
			t.Fatalf("write %q failed: %v", relativePath, err)
		}
	}
}

// expectFileList stops the test unless the listing is exactly the expected one, in order.
func expectFileList(t *testing.T, expectedFiles []string, actualFiles []string) {
	t.Helper()

	if strings.Join(actualFiles, "|") != strings.Join(expectedFiles, "|") || len(actualFiles) != len(expectedFiles) {
		t.Fatalf("expected files %q, got %q", expectedFiles, actualFiles)
	}
}

// T03 (R02, E07): append creates missing folders and the file, and a second append goes after the first.
func TestFileStoreAppendCreatesFoldersAndAddsToTheEnd(t *testing.T) {
	firstLine := "{\"kind\":\"a\"}\n"
	secondLine := "{\"kind\":\"b\"}\n"
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			if err := fileStore.AppendFile("a/b/events.jsonl", []byte(firstLine)); err != nil {
				t.Fatalf("first append failed: %v", err)
			}
			contentAfterFirstAppend := readFileForTest(t, fileStore, "a/b/events.jsonl")

			err := fileStore.AppendFile("a/b/events.jsonl", []byte(secondLine))

			if err != nil {
				t.Fatalf("second append failed: %v", err)
			}
			if contentAfterFirstAppend != firstLine {
				t.Errorf("expected %q after the first append, got %q", firstLine, contentAfterFirstAppend)
			}
			contentAfterSecondAppend := readFileForTest(t, fileStore, "a/b/events.jsonl")
			if contentAfterSecondAppend != firstLine+secondLine {
				t.Errorf("expected two lines %q, got %q", firstLine+secondLine, contentAfterSecondAppend)
			}
		})
	}
}

// T04 (R02, E08): appending no bytes creates the file and leaves an existing file unchanged.
func TestFileStoreAppendWithEmptyDataCreatesTheFile(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			if err := fileStore.WriteFile("existing.jsonl", []byte("line\n")); err != nil {
				t.Fatalf("write failed: %v", err)
			}

			newFileError := fileStore.AppendFile("new.jsonl", []byte{})
			existingFileError := fileStore.AppendFile("existing.jsonl", []byte{})

			if newFileError != nil || existingFileError != nil {
				t.Fatalf("expected no errors, got %v and %v", newFileError, existingFileError)
			}
			exists, err := fileStore.FileExists("new.jsonl")
			if err != nil || !exists {
				t.Errorf("expected new.jsonl to exist, got exists=%v err=%v", exists, err)
			}
			if content := readFileForTest(t, fileStore, "new.jsonl"); content != "" {
				t.Errorf("expected new.jsonl to be empty, got %q", content)
			}
			if content := readFileForTest(t, fileStore, "existing.jsonl"); content != "line\n" {
				t.Errorf("expected existing.jsonl unchanged, got %q", content)
			}
		})
	}
}

// T45 (R02, edge case E22): the store keeps its own copy of the appended bytes.
func TestFileStoreAppendKeepsACopyOfTheData(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			callerData := []byte("abc\n")
			if err := fileStore.AppendFile("events.jsonl", callerData); err != nil {
				t.Fatalf("append failed: %v", err)
			}

			callerData[0] = 'X'

			if content := readFileForTest(t, fileStore, "events.jsonl"); content != "abc\n" {
				t.Errorf("expected the saved data to stay %q after the caller changed its slice, got %q", "abc\n", content)
			}
		})
	}
}

// T06 (R04): the §4.2 example — direct children only, sorted, as root-relative paths.
func TestFileStoreListFilesReturnsSortedDirectChildren(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			writeFilesForTest(t, fileStore, "research/claims.jsonl", "research/brief.md", "research/pages/ab.txt")

			researchFiles, researchError := fileStore.ListFiles("research")
			pageFiles, pagesError := fileStore.ListFiles("research/pages")

			if researchError != nil || pagesError != nil {
				t.Fatalf("expected no errors, got %v and %v", researchError, pagesError)
			}
			expectFileList(t, []string{"research/brief.md", "research/claims.jsonl"}, researchFiles)
			expectFileList(t, []string{"research/pages/ab.txt"}, pageFiles)
		})
	}
}

// T41 (R04, edge case E15): the listing is in byte order (digits, upper case, spaces, non-ASCII).
func TestFileStoreListFilesSortsByByteOrder(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			writeFilesForTest(t, fileStore, "order/émile.txt", "order/alpha.txt", "order/Zeta.txt",
				"order/alpha beta.txt", "order/9.txt", "order/10.txt")

			files, err := fileStore.ListFiles("order")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			expectFileList(t, []string{"order/10.txt", "order/9.txt", "order/Zeta.txt",
				"order/alpha beta.txt", "order/alpha.txt", "order/émile.txt"}, files)
		})
	}
}

// T07 (R04, E01): a folder that does not exist gives an empty, non-nil list.
func TestFileStoreListFilesOfAMissingFolderIsEmpty(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			files, err := fileStore.ListFiles("research")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if files == nil || len(files) != 0 {
				t.Errorf("expected an empty non-nil list, got %#v", files)
			}
		})
	}
}

// T08 (R04, E02): "" and "." list the files at the root only, never files in sub-folders.
func TestFileStoreListFilesOfTheRootListsRootFilesOnly(t *testing.T) {
	for _, rootName := range []string{"", "."} {
		for storeName, fileStore := range fileStoresUnderTest(t) {
			t.Run(storeName+" "+strconv.Quote(rootName), func(t *testing.T) {
				writeFilesForTest(t, fileStore, "state.json", "research/claims.jsonl")

				files, err := fileStore.ListFiles(rootName)

				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				expectFileList(t, []string{"state.json"}, files)
			})
		}
	}
}

// T40 (R04, R07, edge case E14): "research/", "./research" and "a/.." are cleaned like any other path.
func TestFileStoreListFilesCleansTheFolderPath(t *testing.T) {
	testCases := []struct {
		name          string
		directory     string
		expectedFiles []string
	}{
		{name: "trailing slash", directory: "research/", expectedFiles: []string{"research/brief.md"}},
		{name: "leading dot", directory: "./research", expectedFiles: []string{"research/brief.md"}},
		{name: "cleans to the root", directory: "a/..", expectedFiles: []string{"state.json"}},
	}

	for _, testCase := range testCases {
		for storeName, fileStore := range fileStoresUnderTest(t) {
			t.Run(testCase.name+" "+storeName, func(t *testing.T) {
				writeFilesForTest(t, fileStore, "state.json", "research/brief.md")

				files, err := fileStore.ListFiles(testCase.directory)

				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				expectFileList(t, testCase.expectedFiles, files)
			})
		}
	}
}

// T09 (R04, E04): a temporary file left by a crash is not listed.
func TestFileStoreListFilesHidesTemporaryFiles(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			writeFilesForTest(t, fileStore, "research/claims.jsonl", "research/claims.jsonl"+storage.TemporaryFileSuffix)

			files, err := fileStore.ListFiles("research")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			expectFileList(t, []string{"research/claims.jsonl"}, files)
		})
	}
}

// T10 (R05, E03): listing a file instead of a folder returns ErrNotDirectory.
func TestFileStoreListFilesOfAFileReturnsNotDirectory(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			writeFilesForTest(t, fileStore, "state.json")

			files, err := fileStore.ListFiles("state.json")

			if !errors.Is(err, storage.ErrNotDirectory) {
				t.Fatalf("expected ErrNotDirectory, got %v", err)
			}
			if files != nil {
				t.Errorf("expected no files, got %q", files)
			}
		})
	}
}

// T11 (R06): deleting a file removes it.
func TestFileStoreDeleteRemovesTheFile(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			writeFilesForTest(t, fileStore, "research/claims.jsonl")

			err := fileStore.DeleteFile("research/claims.jsonl")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			exists, existsError := fileStore.FileExists("research/claims.jsonl")
			if existsError != nil || exists {
				t.Errorf("expected the file to be gone, got exists=%v err=%v", exists, existsError)
			}
		})
	}
}

// T12 (R06, E05): deleting a missing file is not an error, even twice.
func TestFileStoreDeleteOfAMissingFileSucceeds(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			firstError := fileStore.DeleteFile("missing.json")
			secondError := fileStore.DeleteFile("missing.json")

			if firstError != nil || secondError != nil {
				t.Errorf("expected no errors, got %v and %v", firstError, secondError)
			}
		})
	}
}

// T13 (R06, E06): deleting a folder returns ErrIsDirectory and removes nothing.
func TestFileStoreDeleteOfAFolderReturnsIsDirectory(t *testing.T) {
	for storeName, fileStore := range fileStoresUnderTest(t) {
		t.Run(storeName, func(t *testing.T) {
			writeFilesForTest(t, fileStore, "research/claims.jsonl")

			err := fileStore.DeleteFile("research")

			if !errors.Is(err, storage.ErrIsDirectory) {
				t.Fatalf("expected ErrIsDirectory, got %v", err)
			}
			exists, existsError := fileStore.FileExists("research/claims.jsonl")
			if existsError != nil || !exists {
				t.Errorf("expected research/claims.jsonl to still exist, got exists=%v err=%v", exists, existsError)
			}
		})
	}
}

// T14 (R07, E10): a/./b, a//b and a/x/../b all name the file a/b.
func TestFileStoreTreatsEquivalentPathsAsTheSameFile(t *testing.T) {
	testCases := []struct {
		name           string
		equivalentPath string
	}{
		{name: "dot segment", equivalentPath: "a/./b.txt"},
		{name: "double slash", equivalentPath: "a//b.txt"},
		{name: "parent segment", equivalentPath: "a/x/../b.txt"},
	}

	for _, testCase := range testCases {
		for storeName, fileStore := range fileStoresUnderTest(t) {
			t.Run(testCase.name+" "+storeName, func(t *testing.T) {
				if err := fileStore.WriteFile(testCase.equivalentPath, []byte("same bytes")); err != nil {
					t.Fatalf("write failed: %v", err)
				}

				contentByCleanPath := readFileForTest(t, fileStore, "a/b.txt")
				existsByCleanPath, existsError := fileStore.FileExists("a/b.txt")
				if err := fileStore.AppendFile(testCase.equivalentPath, []byte("+more")); err != nil {
					t.Fatalf("append failed: %v", err)
				}
				contentAfterAppend := readFileForTest(t, fileStore, "a/b.txt")

				if contentByCleanPath != "same bytes" {
					t.Errorf("expected %q via a/b.txt, got %q", "same bytes", contentByCleanPath)
				}
				if existsError != nil || !existsByCleanPath {
					t.Errorf("expected a/b.txt to exist, got exists=%v err=%v", existsByCleanPath, existsError)
				}
				if contentAfterAppend != "same bytes+more" {
					t.Errorf("expected the append to reach a/b.txt, got %q", contentAfterAppend)
				}
			})
		}
	}
}
