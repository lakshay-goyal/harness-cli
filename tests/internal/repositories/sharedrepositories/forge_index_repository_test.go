package sharedrepositories_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The exact lines of the Forge block, written out here so the tests do not depend on the production constants.
const (
	testStartMarkerLine = "<!-- forge:index:start -->\n"
	testHeadingLine     = "## Index (kept by Forge)\n"
	testEndMarkerLine   = "<!-- forge:index:end -->\n"
	testEmptyBlock      = testStartMarkerLine + testHeadingLine + testEndMarkerLine
	testOnePointBlock   = testStartMarkerLine + testHeadingLine + "- `a.md`: first.\n" + testEndMarkerLine
)

// seedForgeIndexFile puts FORGE.md into a memory store and returns a repository on it.
func seedForgeIndexFile(t *testing.T, text string) (types.ForgeIndexRepository, *storage.MemoryFileStore) {
	t.Helper()

	memoryStore := storage.NewMemoryFileStore()
	if err := memoryStore.WriteFile("FORGE.md", []byte(text)); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	return sharedrepositories.NewForgeIndexRepository(memoryStore), memoryStore
}

// readSavedForgeIndexText returns FORGE.md from a store, failing the test when it cannot be read.
func readSavedForgeIndexText(t *testing.T, fileStore types.FileStore) string {
	t.Helper()

	data, err := fileStore.ReadFile("FORGE.md")
	if err != nil {
		t.Fatalf("could not read FORGE.md: %v", err)
	}
	return string(data)
}

// forgeIndexPaths lists the paths of the points, for short comparisons.
func forgeIndexPaths(points []sharedmodels.ForgeIndexPoint) []string {
	paths := []string{}
	for _, point := range points {
		paths = append(paths, point.Path)
	}
	return paths
}

// makeForgeIndexSymlink creates a symbolic link or skips the test, as the storage tests do.
func makeForgeIndexSymlink(t *testing.T, targetPath string, linkPath string) {
	t.Helper()

	if err := os.Symlink(targetPath, linkPath); err != nil {
		t.Skipf("symlinks are not supported here: %v", err)
	}
}

// writeForgeIndexTestFile writes a file on the real disk for a test arrangement.
func writeForgeIndexTestFile(t *testing.T, fullPath string, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := os.WriteFile(fullPath, []byte(text), 0o644); err != nil {
		t.Fatalf("arrange: %v", err)
	}
}

// existsFailingFileStore has no IsSymbolicLink, and its FileExists fails.
type existsFailingFileStore struct {
	types.FileStore
}

func (existsFailingFileStore) FileExists(string) (bool, error) { return false, testutil.ErrDiskFull }

// T04 (R04.3, E14): FORGE.md does not exist on an empty store and does after a save.
func TestForgeIndexRepositoryReportsWhetherFORGEmdExists(t *testing.T) {
	repository := sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore())

	existsBefore, errorBefore := repository.ForgeIndexExists()
	saveError := repository.SaveForgeIndex(sharedmodels.ForgeIndex{TextBeforeBlock: "hello\n"})
	existsAfter, errorAfter := repository.ForgeIndexExists()

	if errorBefore != nil || existsBefore {
		t.Errorf("expected false and no error before the save, got %v and %v", existsBefore, errorBefore)
	}
	if saveError != nil {
		t.Fatalf("save failed: %v", saveError)
	}
	if errorAfter != nil || !existsAfter {
		t.Errorf("expected true and no error after the save, got %v and %v", existsAfter, errorAfter)
	}
}

// T04b (R04.7, E23, E30): a FileExists failure comes back unchanged with false; the store has no IsSymbolicLink.
func TestForgeIndexRepositoryReturnsTheStoreExistsError(t *testing.T) {
	repository := sharedrepositories.NewForgeIndexRepository(existsFailingFileStore{FileStore: storage.NewMemoryFileStore()})

	exists, err := repository.ForgeIndexExists()

	if exists {
		t.Error("expected false")
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected ErrDiskFull, got %v", err)
	}
}

// T05 (R04.4, E14): a missing FORGE.md is an fs.ErrNotExist error from both finds, and FindForgeIndex gives nil.
func TestForgeIndexRepositoryFindTextOfAMissingFileIsNotExist(t *testing.T) {
	repository := sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore())

	text, textError := repository.FindForgeIndexText()
	index, indexError := repository.FindForgeIndex()

	if !errors.Is(textError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist from FindForgeIndexText, got %v", textError)
	}
	if text != "" {
		t.Errorf("expected empty text, got %q", text)
	}
	if !errors.Is(indexError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist from FindForgeIndex, got %v", indexError)
	}
	if index != nil {
		t.Errorf("expected nil index, got %v", index)
	}
}

// T06 (R04.4, E04, E10): the raw text comes back byte for byte.
func TestForgeIndexRepositoryFindTextReturnsTheBytesUnchanged(t *testing.T) {
	savedText := "# Zeta · 日本語 🚀\r\nline two\r\nno final newline"
	repository, _ := seedForgeIndexFile(t, savedText)

	text, err := repository.FindForgeIndexText()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if text != savedText {
		t.Errorf("expected %q, got %q", savedText, text)
	}
}

// T07 (R04.4, E15, E30): a read failure comes back unchanged from both finds; the store has no IsSymbolicLink.
func TestForgeIndexRepositoryReturnsTheStoreReadError(t *testing.T) {
	repository := sharedrepositories.NewForgeIndexRepository(testutil.FailingFileStore{})

	text, textError := repository.FindForgeIndexText()
	index, indexError := repository.FindForgeIndex()

	if !errors.Is(textError, testutil.ErrDiskFull) || text != "" {
		t.Errorf("expected \"\" and ErrDiskFull from FindForgeIndexText, got %q and %v", text, textError)
	}
	if !errors.Is(indexError, testutil.ErrDiskFull) || index != nil {
		t.Errorf("expected nil and ErrDiskFull from FindForgeIndex, got %v and %v", index, indexError)
	}
}

// T08 (R04.2, E16): a write failure comes back unchanged.
func TestForgeIndexRepositoryReturnsTheStoreWriteError(t *testing.T) {
	repository := sharedrepositories.NewForgeIndexRepository(testutil.FailingFileStore{})

	err := repository.SaveForgeIndex(sharedmodels.ForgeIndex{TextBeforeBlock: "hello\n"})

	if err != testutil.ErrDiskFull { //nolint:errorlint // R04.2: SaveForgeIndex must return the store's error value itself, not a wrap
		t.Errorf("expected ErrDiskFull unchanged, got %v", err)
	}
}

// T09 (R04.5): StorageLocation is the store root joined with FORGE.md.
func TestForgeIndexRepositoryStorageLocationNamesFORGEmd(t *testing.T) {
	rootDirectory := t.TempDir()
	repository := sharedrepositories.NewForgeIndexRepository(storage.NewLocalFileStore(rootDirectory))

	location := repository.StorageLocation()

	if location != filepath.Join(rootDirectory, "FORGE.md") {
		t.Errorf("expected %s, got %s", filepath.Join(rootDirectory, "FORGE.md"), location)
	}
}

// countingLocalFileStore counts the writes and appends that reach a real local store.
type countingLocalFileStore struct {
	*storage.LocalFileStore
	writeCount  int
	appendCount int
}

func (store *countingLocalFileStore) WriteFile(relativePath string, data []byte) error {
	store.writeCount++
	return store.LocalFileStore.WriteFile(relativePath, data)
}

func (store *countingLocalFileStore) AppendFile(relativePath string, data []byte) error {
	store.appendCount++
	return store.LocalFileStore.AppendFile(relativePath, data)
}

// T10 (R04.1, E17): a save in a folder with spaces writes FORGE.md with exactly one WriteFile, and no temp file stays.
func TestForgeIndexRepositoryWritesFORGEmdInAProjectFolderWithSpaces(t *testing.T) {
	rootDirectory := filepath.Join(t.TempDir(), "my project")
	countingStore := &countingLocalFileStore{LocalFileStore: storage.NewLocalFileStore(rootDirectory)}
	repository := sharedrepositories.NewForgeIndexRepository(countingStore)

	err := repository.SaveForgeIndex(sharedmodels.ForgeIndex{
		TextBeforeBlock: "Hello\n",
		HasForgeBlock:   false,
		Points:          []sharedmodels.ForgeIndexPoint{{Path: "a.md", Description: "first."}},
	})

	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	savedData, readError := os.ReadFile(filepath.Join(rootDirectory, "FORGE.md"))
	if readError != nil || string(savedData) != "Hello\n\n"+testOnePointBlock {
		t.Errorf("expected the rendered file, got %q (%v)", savedData, readError)
	}
	if countingStore.writeCount != 1 || countingStore.appendCount != 0 {
		t.Errorf("expected one WriteFile and no AppendFile, got %d and %d", countingStore.writeCount, countingStore.appendCount)
	}
	entries, readDirError := os.ReadDir(rootDirectory)
	if readDirError != nil || len(entries) != 1 || entries[0].Name() != "FORGE.md" {
		t.Errorf("expected only FORGE.md in the folder, got %v (%v)", entries, readDirError)
	}
}

// T11 (R06.1): the filled header and one point are the 15-line init file byte for byte.
func TestForgeIndexRepositorySavesTheFifteenLineInitFile(t *testing.T) {
	filledHeader := assets.ForgeIndexHeaderTemplate
	filledHeader = strings.ReplaceAll(filledHeader, "{{project_name}}", "demo")
	filledHeader = strings.ReplaceAll(filledHeader, "{{goal}}", "post to X")
	filledHeader = strings.ReplaceAll(filledHeader, "{{forge_folder}}", ".forge")
	expectedLines := []string{
		"# FORGE.md · demo",
		"",
		"Start here. Forge and its agents read this file first. It points to files; it does not copy them.",
		"Keep it under 100 lines. Edit anything outside the Forge block; Forge rewrites only that block.",
		"",
		"## Goal",
		"post to X",
		"",
		"## Where changes go",
		"- Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.",
		"",
		"<!-- forge:index:start -->",
		"## Index (kept by Forge)",
		"- `.forge/state.json`: phases and gates of this project.",
		"<!-- forge:index:end -->",
	}
	expectedText := strings.Join(expectedLines, "\n") + "\n"
	memoryStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewForgeIndexRepository(memoryStore)

	err := repository.SaveForgeIndex(sharedmodels.ForgeIndex{
		TextBeforeBlock: filledHeader,
		Points:          []sharedmodels.ForgeIndexPoint{{Path: ".forge/state.json", Description: "phases and gates of this project."}},
	})

	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	savedText := readSavedForgeIndexText(t, memoryStore)
	if savedText != expectedText {
		t.Errorf("expected the init file:\n%q\ngot:\n%q", expectedText, savedText)
	}
	if lineCount := strings.Count(savedText, "\n"); lineCount != 15 {
		t.Errorf("expected 15 lines, got %d", lineCount)
	}
}

// T12 (R06.2): each point is on its own line, in the given order.
func TestForgeIndexRepositoryRendersEachPointOnItsOwnLineInOrder(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewForgeIndexRepository(memoryStore)

	err := repository.SaveForgeIndex(sharedmodels.ForgeIndex{Points: []sharedmodels.ForgeIndexPoint{
		{Path: "z.md", Description: "last letter."},
		{Path: "a.md", Description: "first letter."},
		{Path: "m/n.md", Description: ""},
	}})

	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	expectedText := testStartMarkerLine + testHeadingLine + "- `z.md`: last letter.\n- `a.md`: first letter.\n- `m/n.md`: \n" + testEndMarkerLine
	if savedText := readSavedForgeIndexText(t, memoryStore); savedText != expectedText {
		t.Errorf("expected %q, got %q", expectedText, savedText)
	}
}

// T13 (R06.2, E19, X26): no points gives markers and the heading only, also for a nil Points slice.
func TestForgeIndexRepositoryWritesTheHeadingOnlyWhenThereAreNoPoints(t *testing.T) {
	testCases := []struct {
		name  string
		index sharedmodels.ForgeIndex
	}{
		{name: "empty points", index: sharedmodels.ForgeIndex{Points: []sharedmodels.ForgeIndexPoint{}}},
		{name: "HasForgeBlock true with nil points (X26)", index: sharedmodels.ForgeIndex{HasForgeBlock: true, Points: nil}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			repository := sharedrepositories.NewForgeIndexRepository(memoryStore)

			err := repository.SaveForgeIndex(testCase.index)

			if err != nil {
				t.Fatalf("save failed: %v", err)
			}
			if savedText := readSavedForgeIndexText(t, memoryStore); savedText != testEmptyBlock {
				t.Errorf("expected %q, got %q", testEmptyBlock, savedText)
			}
		})
	}
}

// T14 (R12.1): user text before and after the block is split from the points, which stay in order.
func TestForgeIndexRepositorySplitsUserTextAndTheForgeBlock(t *testing.T) {
	fileText := "# Title\n\nuser words\n" + testStartMarkerLine + testHeadingLine + "- `b.md`: second.\n- `a.md`: first.\n" + testEndMarkerLine + "after one\nafter two\n"
	repository, _ := seedForgeIndexFile(t, fileText)

	index, err := repository.FindForgeIndex()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !index.HasForgeBlock {
		t.Error("expected HasForgeBlock to be true")
	}
	if index.TextBeforeBlock != "# Title\n\nuser words\n" {
		t.Errorf("unexpected text before the block: %q", index.TextBeforeBlock)
	}
	expectedPoints := []sharedmodels.ForgeIndexPoint{{Path: "b.md", Description: "second."}, {Path: "a.md", Description: "first."}}
	if !reflect.DeepEqual(index.Points, expectedPoints) {
		t.Errorf("expected points %v, got %v", expectedPoints, index.Points)
	}
	if index.TextAfterBlock != "after one\nafter two\n" {
		t.Errorf("unexpected text after the block: %q", index.TextAfterBlock)
	}
}

// T15 (R12.3, E20, X24): find then save gives back the same bytes, and saving twice gives the same bytes.
func TestForgeIndexRepositoryRoundTripKeepsEveryByte(t *testing.T) {
	testCases := []struct {
		name       string
		textBefore string
		textAfter  string
	}{
		{name: "CRLF and unicode", textBefore: "# Zeta · 日本語 🚀\r\nsecond\r\n\r\n", textAfter: "tail\r\n"},
		{name: "invalid UTF-8 and a NUL byte (X24)", textBefore: "bad \xff byte\nnul \x00 byte\n\n", textAfter: "\xff\x00 end\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			originalText := testCase.textBefore + testOnePointBlock + testCase.textAfter
			repository, memoryStore := seedForgeIndexFile(t, originalText)
			index, findError := repository.FindForgeIndex()
			if findError != nil {
				t.Fatalf("find failed: %v", findError)
			}

			firstSaveError := repository.SaveForgeIndex(*index)
			firstText := readSavedForgeIndexText(t, memoryStore)
			secondSaveError := repository.SaveForgeIndex(*index)
			secondText := readSavedForgeIndexText(t, memoryStore)

			if firstSaveError != nil || secondSaveError != nil {
				t.Fatalf("save failed: %v, %v", firstSaveError, secondSaveError)
			}
			if firstText != originalText {
				t.Errorf("expected the same bytes back:\n%q\ngot:\n%q", originalText, firstText)
			}
			if secondText != firstText {
				t.Errorf("expected the same bytes on the second save, got %q", secondText)
			}
		})
	}
}

// T16 (R12.4, E01, E02): a file with no block is all user text, with a non-nil empty Points list.
func TestForgeIndexRepositoryWithoutABlockKeepsAllTextAsUserText(t *testing.T) {
	testCases := []struct {
		name     string
		fileText string
	}{
		{name: "empty", fileText: ""},
		{name: "whitespace only", fileText: "  \n"},
		{name: "plain text", fileText: "# Title\nsome words\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository, _ := seedForgeIndexFile(t, testCase.fileText)

			index, err := repository.FindForgeIndex()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if index.HasForgeBlock {
				t.Error("expected HasForgeBlock to be false")
			}
			if index.TextBeforeBlock != testCase.fileText {
				t.Errorf("expected the whole text %q, got %q", testCase.fileText, index.TextBeforeBlock)
			}
			if index.Points == nil || len(index.Points) != 0 {
				t.Errorf("expected a non-nil empty Points slice, got %#v", index.Points)
			}
			if index.TextAfterBlock != "" {
				t.Errorf("expected no text after the block, got %q", index.TextAfterBlock)
			}
		})
	}
}

// T17 (R12.4, E01-E03, E24, X27): the separator before the block, and the text after the block written unchanged.
func TestForgeIndexRepositoryAppendsTheBlockAfterOneBlankLine(t *testing.T) {
	testCases := []struct {
		name         string
		index        sharedmodels.ForgeIndex
		expectedText string
	}{
		{name: "no final newline", index: sharedmodels.ForgeIndex{TextBeforeBlock: "a"}, expectedText: "a\n\n" + testOnePointBlock},
		{name: "one final newline", index: sharedmodels.ForgeIndex{TextBeforeBlock: "a\n"}, expectedText: "a\n\n" + testOnePointBlock},
		{name: "already blank", index: sharedmodels.ForgeIndex{TextBeforeBlock: "a\n\n"}, expectedText: "a\n\n" + testOnePointBlock},
		{name: "only a newline", index: sharedmodels.ForgeIndex{TextBeforeBlock: "\n"}, expectedText: "\n" + testOnePointBlock},
		{name: "CRLF blank line", index: sharedmodels.ForgeIndex{TextBeforeBlock: "a\r\n\r\n"}, expectedText: "a\r\n\r\n" + testOnePointBlock},
		{name: "whitespace-only last line is not blank", index: sharedmodels.ForgeIndex{TextBeforeBlock: "  \n"}, expectedText: "  \n\n" + testOnePointBlock},
		{name: "empty text", index: sharedmodels.ForgeIndex{TextBeforeBlock: ""}, expectedText: testOnePointBlock},
		{name: "with a block, a missing final newline is added", index: sharedmodels.ForgeIndex{TextBeforeBlock: "a", HasForgeBlock: true}, expectedText: "a\n" + testOnePointBlock},
		{name: "with a block, no blank line is added", index: sharedmodels.ForgeIndex{TextBeforeBlock: "a\n", HasForgeBlock: true}, expectedText: "a\n" + testOnePointBlock},
		{name: "text after the block is written unchanged (X27)", index: sharedmodels.ForgeIndex{TextBeforeBlock: "x", TextAfterBlock: "tail\r\nmore"}, expectedText: "x\n\n" + testOnePointBlock + "tail\r\nmore"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			repository := sharedrepositories.NewForgeIndexRepository(memoryStore)
			testCase.index.Points = []sharedmodels.ForgeIndexPoint{{Path: "a.md", Description: "first."}}

			err := repository.SaveForgeIndex(testCase.index)

			if err != nil {
				t.Fatalf("save failed: %v", err)
			}
			if savedText := readSavedForgeIndexText(t, memoryStore); savedText != testCase.expectedText {
				t.Errorf("expected %q, got %q", testCase.expectedText, savedText)
			}
		})
	}
}

// T18 (R12.2, E12, E21): lines that are not points are dropped on the next save, and a repeated path keeps the first.
func TestForgeIndexRepositoryDropsNonPointLinesAndDuplicatePaths(t *testing.T) {
	fileText := "intro\n" + testStartMarkerLine + "## My own heading\nfree text\n\n- `a.md`: first.\n- `b.md`: second.\n- `a.md`: duplicate.\n" + testEndMarkerLine
	repository, memoryStore := seedForgeIndexFile(t, fileText)

	index, findError := repository.FindForgeIndex()
	if findError != nil {
		t.Fatalf("find failed: %v", findError)
	}
	saveError := repository.SaveForgeIndex(*index)

	expectedPoints := []sharedmodels.ForgeIndexPoint{{Path: "a.md", Description: "first."}, {Path: "b.md", Description: "second."}}
	if !reflect.DeepEqual(index.Points, expectedPoints) {
		t.Errorf("expected points %v, got %v", expectedPoints, index.Points)
	}
	if saveError != nil {
		t.Fatalf("save failed: %v", saveError)
	}
	expectedText := "intro\n" + testStartMarkerLine + testHeadingLine + "- `a.md`: first.\n- `b.md`: second.\n" + testEndMarkerLine
	if savedText := readSavedForgeIndexText(t, memoryStore); savedText != expectedText {
		t.Errorf("expected %q, got %q", expectedText, savedText)
	}
}

// T19 (R12.7, E13, X20): which lines inside the block are point lines, with their path and description.
func TestForgeIndexRepositoryParsesPointLineVariants(t *testing.T) {
	testCases := []struct {
		name                string
		line                string
		expectedIsPoint     bool
		expectedPath        string
		expectedDescription string
	}{
		{name: "plain", line: "- `a`: d", expectedIsPoint: true, expectedPath: "a", expectedDescription: "d"},
		{name: "indented", line: "   - `a`: d", expectedIsPoint: true, expectedPath: "a", expectedDescription: "d"},
		{name: "empty description", line: "- `a`:", expectedIsPoint: true, expectedPath: "a", expectedDescription: ""},
		{name: "no backtick-colon after the path", line: "- `a` d"},
		{name: "no backticks", line: "- a: d"},
		{name: "empty path", line: "- ``: d"},
		{name: "backtick inside the path (X20)", line: "- `a`b`: d", expectedIsPoint: true, expectedPath: "a`b", expectedDescription: "d"},
		{name: "description holds a backtick-colon (X20)", line: "- `a`: x `: y", expectedIsPoint: true, expectedPath: "a", expectedDescription: "x `: y"},
		{name: "star bullet is not a point (X20)", line: "* `a`: d"},
		{name: "tab after the dash is not a point (X20)", line: "-\t`a`: d"},
		{name: "no space after the colon (X20)", line: "- `a`:d", expectedIsPoint: true, expectedPath: "a", expectedDescription: "d"},
		{name: "trailing whitespace is trimmed (X20)", line: "- `a`: d \t ", expectedIsPoint: true, expectedPath: "a", expectedDescription: "d"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository, _ := seedForgeIndexFile(t, testStartMarkerLine+testCase.line+"\n"+testEndMarkerLine)

			index, err := repository.FindForgeIndex()

			if err != nil {
				t.Fatalf("find failed: %v", err)
			}
			if !testCase.expectedIsPoint {
				if len(index.Points) != 0 {
					t.Errorf("expected no point, got %v", index.Points)
				}
				return
			}
			expectedPoints := []sharedmodels.ForgeIndexPoint{{Path: testCase.expectedPath, Description: testCase.expectedDescription}}
			if !reflect.DeepEqual(index.Points, expectedPoints) {
				t.Errorf("expected %v, got %v", expectedPoints, index.Points)
			}
		})
	}
}

// T20 (R12.5, E05-E09, E22, X16-X19, X25): which marker lines make the Forge block.
func TestForgeIndexRepositoryPairsTheLastStartMarkerWithTheNextEndMarker(t *testing.T) {
	testCases := []struct {
		name              string
		fileText          string
		expectedHasBlock  bool
		expectedBefore    string
		expectedPaths     []string
		expectedAfter     string
		expectedWholeText bool // true when the whole file is user text before the block
		// true when Points must be an empty slice that is not nil
		expectedNonNilEmptyPoints bool
	}{
		{name: "dangling start", fileText: "intro\n" + testStartMarkerLine + "notes\n", expectedWholeText: true},
		{name: "dangling end", fileText: "intro\n" + testEndMarkerLine + "notes\n", expectedWholeText: true},
		{name: "end above start only", fileText: testEndMarkerLine + testStartMarkerLine, expectedWholeText: true},
		{
			name:             "two blocks: the last one is Forge's",
			fileText:         "A\n" + testStartMarkerLine + "- `a`: 1\n" + testEndMarkerLine + "mid\n" + testStartMarkerLine + "- `b`: 2\n" + testEndMarkerLine + "tail\n",
			expectedHasBlock: true,
			expectedBefore:   "A\n" + testStartMarkerLine + "- `a`: 1\n" + testEndMarkerLine + "mid\n",
			expectedPaths:    []string{"b"},
			expectedAfter:    "tail\n",
		},
		{
			name:             "a pair written below Forge's block becomes the block (E22)",
			fileText:         testOnePointBlock + "example:\n" + testStartMarkerLine + "- `x`: y\n" + testEndMarkerLine,
			expectedHasBlock: true,
			expectedBefore:   testOnePointBlock + "example:\n",
			expectedPaths:    []string{"x"},
		},
		{
			name:             "markers with spaces, tabs and CR",
			fileText:         "  <!-- forge:index:start -->\r\n- `a`: d\n\t<!-- forge:index:end -->  \r\nafter\n",
			expectedHasBlock: true,
			expectedPaths:    []string{"a"},
			expectedAfter:    "after\n",
		},
		{
			name:             "end marker is the last line with no line break (X16)",
			fileText:         "u\n" + testStartMarkerLine + "- `a`: d\n<!-- forge:index:end -->",
			expectedHasBlock: true,
			expectedBefore:   "u\n",
			expectedPaths:    []string{"a"},
		},
		{name: "start marker line with trailing text is user text (X17)", fileText: "<!-- forge:index:start --> note\n- `a`: d\n" + testEndMarkerLine, expectedWholeText: true},
		{name: "end marker line with trailing text is user text (X17)", fileText: testStartMarkerLine + "- `a`: d\n<!-- forge:index:end --> note\n", expectedWholeText: true},
		{name: "start right before end (X18)", fileText: "u\n" + testStartMarkerLine + testEndMarkerLine, expectedHasBlock: true, expectedBefore: "u\n", expectedPaths: []string{}, expectedNonNilEmptyPoints: true},
		{name: "start marker led by a vertical tab is not a marker (review F05)", fileText: "\v" + testStartMarkerLine + "- `a`: d\n" + testEndMarkerLine, expectedWholeText: true},
		{
			name:             "a later start with no end stays after an earlier pair (X19)",
			fileText:         "u\n" + testStartMarkerLine + "- `a`: 1\n" + testEndMarkerLine + "mid\n" + testStartMarkerLine + "tail\n",
			expectedHasBlock: true,
			expectedBefore:   "u\n",
			expectedPaths:    []string{"a"},
			expectedAfter:    "mid\n" + testStartMarkerLine + "tail\n",
		},
		{name: "a byte order mark before the marker is not a marker (X25)", fileText: "\xef\xbb\xbf" + testStartMarkerLine + "- `a`: d\n" + testEndMarkerLine, expectedWholeText: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository, _ := seedForgeIndexFile(t, testCase.fileText)
			expectedBefore := testCase.expectedBefore
			if testCase.expectedWholeText {
				expectedBefore = testCase.fileText
			}

			index, err := repository.FindForgeIndex()

			if err != nil {
				t.Fatalf("find failed: %v", err)
			}
			if index.HasForgeBlock != testCase.expectedHasBlock {
				t.Errorf("expected HasForgeBlock %v, got %v", testCase.expectedHasBlock, index.HasForgeBlock)
			}
			if index.TextBeforeBlock != expectedBefore {
				t.Errorf("expected text before %q, got %q", expectedBefore, index.TextBeforeBlock)
			}
			if actualPaths := forgeIndexPaths(index.Points); !reflect.DeepEqual(actualPaths, append([]string{}, testCase.expectedPaths...)) {
				t.Errorf("expected paths %v, got %v", testCase.expectedPaths, actualPaths)
			}
			if index.TextAfterBlock != testCase.expectedAfter {
				t.Errorf("expected text after %q, got %q", testCase.expectedAfter, index.TextAfterBlock)
			}
			if testCase.expectedNonNilEmptyPoints && (index.Points == nil || len(index.Points) != 0) {
				t.Errorf("expected an empty, non-nil Points slice, got %#v", index.Points)
			}
		})
	}
}

// T20 (R12.5, E06): a dangling start marker saved and read again keeps every user line, and the new block is paired.
func TestForgeIndexRepositoryKeepsEveryUserLineAfterADanglingStartMarkerIsSaved(t *testing.T) {
	originalText := "intro\n" + testStartMarkerLine + "notes\nmore notes\n"
	repository, memoryStore := seedForgeIndexFile(t, originalText)
	index, findError := repository.FindForgeIndex()
	if findError != nil {
		t.Fatalf("find failed: %v", findError)
	}
	index.Points = []sharedmodels.ForgeIndexPoint{{Path: "a.md", Description: "first."}}

	saveError := repository.SaveForgeIndex(*index)
	reloadedIndex, reloadError := repository.FindForgeIndex()

	if saveError != nil || reloadError != nil {
		t.Fatalf("save or reload failed: %v, %v", saveError, reloadError)
	}
	if !reloadedIndex.HasForgeBlock || !reflect.DeepEqual(forgeIndexPaths(reloadedIndex.Points), []string{"a.md"}) {
		t.Errorf("expected the new block to be paired, got %+v", reloadedIndex)
	}
	savedText := readSavedForgeIndexText(t, memoryStore)
	for _, userLine := range []string{"intro\n", "notes\n", "more notes\n"} {
		if !strings.Contains(savedText, userLine) {
			t.Errorf("expected the user line %q to be kept in %q", userLine, savedText)
		}
	}
}

// T21 (R12.6, E18): line breaks inside a point are written as one space each, and the point count stays the same.
func TestForgeIndexRepositoryWritesLineBreaksInAPointAsSpaces(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewForgeIndexRepository(memoryStore)

	saveError := repository.SaveForgeIndex(sharedmodels.ForgeIndex{Points: []sharedmodels.ForgeIndexPoint{
		{Path: "a\nb\rc", Description: "x\r\ny\nz"},
	}})
	index, findError := repository.FindForgeIndex()

	if saveError != nil || findError != nil {
		t.Fatalf("save or find failed: %v, %v", saveError, findError)
	}
	expectedText := testStartMarkerLine + testHeadingLine + "- `a b c`: x  y z\n" + testEndMarkerLine
	if savedText := readSavedForgeIndexText(t, memoryStore); savedText != expectedText {
		t.Errorf("expected %q, got %q", expectedText, savedText)
	}
	if len(index.Points) != 1 {
		t.Errorf("expected one point after reading, got %v", index.Points)
	}
}

// T22 (R12.8, E11, X23): a 300-line file and a 1 MiB line are read and saved whole.
func TestForgeIndexRepositoryKeepsALongFileWhole(t *testing.T) {
	longLine := strings.Repeat("x", 1<<20) + "\n"
	testCases := []struct {
		name       string
		userText   string
		pointCount int
	}{
		{name: "300 lines", userText: strings.Repeat("a user line\n", 300), pointCount: 3},
		{name: "one line of 1 MiB (X23)", userText: longLine, pointCount: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			blockText := testStartMarkerLine + testHeadingLine
			for pointNumber := 0; pointNumber < testCase.pointCount; pointNumber++ {
				blockText += "- `p" + string(rune('a'+pointNumber)) + ".md`: described.\n"
			}
			originalText := testCase.userText + blockText + testEndMarkerLine
			repository, memoryStore := seedForgeIndexFile(t, originalText)

			index, findError := repository.FindForgeIndex()
			if findError != nil {
				t.Fatalf("find failed: %v", findError)
			}
			saveError := repository.SaveForgeIndex(*index)

			if len(index.Points) != testCase.pointCount {
				t.Errorf("expected %d points, got %d", testCase.pointCount, len(index.Points))
			}
			if index.TextBeforeBlock != testCase.userText {
				t.Error("expected all user text to be kept before the block")
			}
			if saveError != nil {
				t.Fatalf("save failed: %v", saveError)
			}
			if savedText := readSavedForgeIndexText(t, memoryStore); savedText != originalText {
				t.Errorf("expected the file to be saved whole (%d bytes), got %d bytes", len(originalText), len(savedText))
			}
		})
	}
}

// T26 (R04.8, E25-E27): FORGE.md as a link is never read; both finds return ErrSymbolicLink and no secret.
func TestForgeIndexRepositoryRefusesToReadFORGEmdThroughALink(t *testing.T) {
	const secretText = "sk-or-SECRET-VALUE"
	testCases := []struct {
		name           string
		makeLinkTarget func(t *testing.T, projectRoot string, outsideDirectory string) string
	}{
		{name: "link to the credentials file", makeLinkTarget: func(t *testing.T, projectRoot string, _ string) string {
			t.Helper()
			credentialsPath := filepath.Join(projectRoot, ".forge", "credentials.json")
			writeForgeIndexTestFile(t, credentialsPath, `{"key":"`+secretText+`"}`)
			return credentialsPath
		}},
		{name: "dangling link", makeLinkTarget: func(_ *testing.T, _ string, outsideDirectory string) string {
			return filepath.Join(outsideDirectory, "missing.md")
		}},
		{name: "link to a folder", makeLinkTarget: func(_ *testing.T, _ string, outsideDirectory string) string {
			return outsideDirectory
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectRoot := t.TempDir()
			outsideDirectory := t.TempDir()
			makeForgeIndexSymlink(t, testCase.makeLinkTarget(t, projectRoot, outsideDirectory), filepath.Join(projectRoot, "FORGE.md"))
			repository := sharedrepositories.NewForgeIndexRepository(storage.NewLocalFileStore(projectRoot))

			text, textError := repository.FindForgeIndexText()
			index, indexError := repository.FindForgeIndex()

			for _, err := range []error{textError, indexError} {
				if !errors.Is(err, storage.ErrSymbolicLink) {
					t.Errorf("expected storage.ErrSymbolicLink, got %v", err)
				}
				if errors.Is(err, fs.ErrNotExist) {
					t.Errorf("expected the error not to be fs.ErrNotExist, got %v", err)
				}
				if err != nil && strings.Contains(err.Error(), secretText) {
					t.Error("expected the secret not to appear in the error")
				}
			}
			if text != "" || index != nil {
				t.Errorf("expected \"\" and nil, got %q and %v", text, index)
			}
		})
	}
}

// linkCheckFakeFileStore is a memory store with its own IsSymbolicLink, and counters for the calls that must not happen.
type linkCheckFakeFileStore struct {
	types.FileStore
	isLink       bool
	linkError    error
	readCount    int
	existsCount  int
	linkCheckRun int
}

func (store *linkCheckFakeFileStore) IsSymbolicLink(string) (bool, error) {
	store.linkCheckRun++
	return store.isLink, store.linkError
}

func (store *linkCheckFakeFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.readCount++
	return store.FileStore.ReadFile(relativePath)
}

func (store *linkCheckFakeFileStore) FileExists(relativePath string) (bool, error) {
	store.existsCount++
	return store.FileStore.FileExists(relativePath)
}

// newLinkCheckFake builds the fake over a memory store that already holds FORGE.md.
func newLinkCheckFake(t *testing.T, isLink bool, linkError error) *linkCheckFakeFileStore {
	t.Helper()

	memoryStore := storage.NewMemoryFileStore()
	if err := memoryStore.WriteFile("FORGE.md", []byte("secret text\n")); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	return &linkCheckFakeFileStore{FileStore: memoryStore, isLink: isLink, linkError: linkError}
}

// T27 (R04.8, R04.12): the link check runs before every read, and the constructor keeps the store's own check.
func TestForgeIndexRepositoryChecksForALinkBeforeEveryRead(t *testing.T) {
	fakeStore := newLinkCheckFake(t, true, nil)
	repository := sharedrepositories.NewForgeIndexRepository(fakeStore)

	_, firstTextError := repository.FindForgeIndexText()
	_, secondTextError := repository.FindForgeIndexText()
	index, indexError := repository.FindForgeIndex()

	for _, err := range []error{firstTextError, secondTextError, indexError} {
		if !errors.Is(err, storage.ErrSymbolicLink) {
			t.Errorf("expected storage.ErrSymbolicLink, got %v", err)
		}
	}
	if index != nil {
		t.Errorf("expected nil index, got %v", index)
	}
	if fakeStore.readCount != 0 {
		t.Errorf("expected ReadFile never to be called, got %d calls", fakeStore.readCount)
	}
	if fakeStore.linkCheckRun != 3 {
		t.Errorf("expected the link check to run on every call (3), got %d", fakeStore.linkCheckRun)
	}
}

// T28 (R04.9, E26): a linked FORGE.md exists, also a dangling one, and FileExists is not called.
func TestForgeIndexRepositoryReportsALinkedFORGEmdAsExistingWithoutFollowingIt(t *testing.T) {
	t.Run("real disk", func(t *testing.T) {
		for _, targetKind := range []string{"dangling link", "link to a file"} {
			t.Run(targetKind, func(t *testing.T) {
				projectRoot := t.TempDir()
				outsideDirectory := t.TempDir()
				targetPath := filepath.Join(outsideDirectory, "target.md")
				if targetKind == "link to a file" {
					writeForgeIndexTestFile(t, targetPath, "text\n")
				}
				makeForgeIndexSymlink(t, targetPath, filepath.Join(projectRoot, "FORGE.md"))
				repository := sharedrepositories.NewForgeIndexRepository(storage.NewLocalFileStore(projectRoot))

				exists, err := repository.ForgeIndexExists()

				if err != nil || !exists {
					t.Errorf("expected true and no error, got %v and %v", exists, err)
				}
			})
		}
	})

	t.Run("fake store", func(t *testing.T) {
		fakeStore := newLinkCheckFake(t, true, nil)
		repository := sharedrepositories.NewForgeIndexRepository(fakeStore)

		exists, err := repository.ForgeIndexExists()

		if err != nil || !exists {
			t.Errorf("expected true and no error, got %v and %v", exists, err)
		}
		if fakeStore.existsCount != 0 {
			t.Errorf("expected FileExists never to be called, got %d calls", fakeStore.existsCount)
		}
	})
}

// T29 (R04.8, R04.9, E29): a failing link check comes back unchanged from all three read paths, with no read.
func TestForgeIndexRepositoryReturnsTheLinkCheckError(t *testing.T) {
	fakeStore := newLinkCheckFake(t, false, testutil.ErrDiskFull)
	repository := sharedrepositories.NewForgeIndexRepository(fakeStore)

	exists, existsError := repository.ForgeIndexExists()
	text, textError := repository.FindForgeIndexText()
	index, indexError := repository.FindForgeIndex()

	if exists || !errors.Is(existsError, testutil.ErrDiskFull) {
		t.Errorf("expected false and ErrDiskFull from ForgeIndexExists, got %v and %v", exists, existsError)
	}
	if text != "" || !errors.Is(textError, testutil.ErrDiskFull) {
		t.Errorf("expected \"\" and ErrDiskFull from FindForgeIndexText, got %q and %v", text, textError)
	}
	if index != nil || !errors.Is(indexError, testutil.ErrDiskFull) {
		t.Errorf("expected nil and ErrDiskFull from FindForgeIndex, got %v and %v", index, indexError)
	}
	if fakeStore.readCount != 0 || fakeStore.existsCount != 0 {
		t.Errorf("expected no ReadFile and no FileExists call, got %d and %d", fakeStore.readCount, fakeStore.existsCount)
	}
}

// T30 (R04.10, E32): a save replaces a linked FORGE.md with a regular file and leaves the link target alone.
func TestForgeIndexRepositorySaveReplacesALinkAndKeepsItsTarget(t *testing.T) {
	projectRoot := t.TempDir()
	targetPath := filepath.Join(t.TempDir(), "target.md")
	writeForgeIndexTestFile(t, targetPath, "target bytes\n")
	forgePath := filepath.Join(projectRoot, "FORGE.md")
	makeForgeIndexSymlink(t, targetPath, forgePath)
	repository := sharedrepositories.NewForgeIndexRepository(storage.NewLocalFileStore(projectRoot))

	err := repository.SaveForgeIndex(sharedmodels.ForgeIndex{Points: []sharedmodels.ForgeIndexPoint{{Path: "a.md", Description: "first."}}})

	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	forgeInfo, lstatError := os.Lstat(forgePath)
	if lstatError != nil || !forgeInfo.Mode().IsRegular() {
		t.Fatalf("expected FORGE.md to be a regular file, got %v and %v", forgeInfo, lstatError)
	}
	savedData, savedReadError := os.ReadFile(forgePath)
	if savedReadError != nil {
		t.Fatalf("reading FORGE.md failed: %v", savedReadError)
	}
	if string(savedData) != testOnePointBlock {
		t.Errorf("expected the rendered text, got %q", savedData)
	}
	targetData, targetReadError := os.ReadFile(targetPath)
	if targetReadError != nil {
		t.Fatalf("reading the link target failed: %v", targetReadError)
	}
	if string(targetData) != "target bytes\n" {
		t.Errorf("expected the target to keep its bytes, got %q", targetData)
	}
}

// T37 (R04.4, X29, X30): a FORGE.md that cannot be read is a disk error from both finds, not "missing" and not a link.
func TestForgeIndexRepositoryReturnsTheDiskReadErrorForAnUnreadableFORGEmd(t *testing.T) {
	t.Run("FORGE.md is a folder", func(t *testing.T) {
		projectRoot := t.TempDir()
		if err := os.Mkdir(filepath.Join(projectRoot, "FORGE.md"), 0o755); err != nil {
			t.Fatalf("arrange: %v", err)
		}
		repository := sharedrepositories.NewForgeIndexRepository(storage.NewLocalFileStore(projectRoot))

		text, textError := repository.FindForgeIndexText()
		index, indexError := repository.FindForgeIndex()
		exists, existsError := repository.ForgeIndexExists()

		for _, err := range []error{textError, indexError} {
			if err == nil {
				t.Fatal("expected an error")
			}
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, storage.ErrSymbolicLink) {
				t.Errorf("expected a plain disk error, got %v", err)
			}
		}
		if text != "" || index != nil {
			t.Errorf("expected \"\" and nil, got %q and %v", text, index)
		}
		if existsError != nil || !exists {
			t.Errorf("expected true and no error from ForgeIndexExists, got %v and %v", exists, existsError)
		}
	})

	t.Run("FORGE.md has mode 0000", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("mode bits are not POSIX on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("running as root: file permissions are not enforced")
		}
		projectRoot := t.TempDir()
		forgePath := filepath.Join(projectRoot, "FORGE.md")
		writeForgeIndexTestFile(t, forgePath, "text\n")
		if err := os.Chmod(forgePath, 0o000); err != nil {
			t.Fatalf("arrange: %v", err)
		}
		t.Cleanup(func() {
			if restoreError := os.Chmod(forgePath, 0o644); restoreError != nil {
				t.Errorf("restoring FORGE.md permissions failed: %v", restoreError)
			}
		})
		repository := sharedrepositories.NewForgeIndexRepository(storage.NewLocalFileStore(projectRoot))

		_, textError := repository.FindForgeIndexText()
		_, indexError := repository.FindForgeIndex()

		for _, err := range []error{textError, indexError} {
			if !errors.Is(err, fs.ErrPermission) {
				t.Errorf("expected fs.ErrPermission, got %v", err)
			}
		}
	})
}
