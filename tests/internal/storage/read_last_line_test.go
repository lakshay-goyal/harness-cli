package storage_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	storage "harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// Feature 012 slice 2: both stores return the same last line, also when it is longer than one block of the file.
func TestReadLastLineReturnsTheLastLineOfTheFile(t *testing.T) {
	longLine := strings.Repeat("x", 40*1024)
	exactBlock := strings.Repeat("y", 16*1024-1)
	testCases := []struct{ name, content, expected string }{
		{"one line", "first\n", "first"},
		{"two lines", "first\nsecond\n", "second"},
		{"no line break at the end", "first\nsecond", "second"},
		{"empty file", "", ""},
		{"a line longer than two blocks", "first\n" + longLine + "\n", longLine},
		{"only one long line", longLine + "\n", longLine},
		{"the line break before it is the first byte of a block", "first\n" + exactBlock + "\n", exactBlock},
	}
	for _, testCase := range testCases {
		for storeName, fileStore := range map[string]types.LastLineFileStore{"local": storage.NewLocalFileStore(t.TempDir()), "memory": storage.NewMemoryFileStore()} {
			t.Run(testCase.name+" "+storeName, func(t *testing.T) {
				if err := fileStore.WriteFile("log", []byte(testCase.content)); err != nil {
					t.Fatalf("could not write the file: %v", err)
				}

				lastLine, err := fileStore.ReadLastLine("log")

				if err != nil || string(lastLine) != testCase.expected {
					t.Errorf("expected %d bytes of the last line, got %d (%v)", len(testCase.expected), len(lastLine), err)
				}
			})
		}
	}
}

// Feature 012 slice 2: a missing file is fs.ErrNotExist, so a new project can start at number 1.
func TestReadLastLineOfAMissingFileIsNotExist(t *testing.T) {
	for storeName, fileStore := range map[string]types.LastLineFileStore{"local": storage.NewLocalFileStore(t.TempDir()), "memory": storage.NewMemoryFileStore()} {
		_, err := fileStore.ReadLastLine("missing")

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: expected fs.ErrNotExist, got %v", storeName, err)
		}
	}
}
