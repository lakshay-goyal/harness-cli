package storage_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	storage "harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// Fake failures for the append seam.
var (
	errFakeWriteFailed    = errors.New("fake write failed")
	errFakeTruncateFailed = errors.New("fake truncate failed")
)

// fakeAppendTarget stands in for *os.File. When writeError is set, it writes only
// half of the bytes and then fails, like a disk that fills up part-way.
type fakeAppendTarget struct {
	content         []byte
	writeError      error
	truncateError   error
	truncateCalled  bool
	truncatedToSize int64
}

func (target *fakeAppendTarget) Write(data []byte) (int, error) {
	if target.writeError == nil {
		target.content = append(target.content, data...)
		return len(data), nil
	}
	halfLength := len(data) / 2
	target.content = append(target.content, data[:halfLength]...)
	return halfLength, target.writeError
}

func (target *fakeAppendTarget) Truncate(size int64) error {
	target.truncateCalled = true
	target.truncatedToSize = size
	if target.truncateError != nil {
		return target.truncateError
	}
	target.content = target.content[:size]
	return nil
}

// skipWhenRunningAsRoot skips permission tests: root may write to read-only files and folders.
func skipWhenRunningAsRoot(t *testing.T) {
	t.Helper()

	if os.Geteuid() == 0 {
		t.Skip("running as root: file permissions are not enforced, so a read-only file cannot make a write fail")
	}
}

// restorePermissionAfterTest gives the path its normal permission back, so t.TempDir can remove it.
func restorePermissionAfterTest(t *testing.T, fullPath string, permission os.FileMode) {
	t.Helper()

	t.Cleanup(func() {
		if err := os.Chmod(fullPath, permission); err != nil {
			t.Errorf("could not restore permission of %s: %v", fullPath, err)
		}
	})
}

// T05 (R03, E09): a write that fails part-way is cut back to the size before the call.
func TestAppendThatFailsPartWayTruncatesBackToTheOldSize(t *testing.T) {
	t.Run("fake target fails half-way", func(t *testing.T) {
		oldContent := "old line\n"
		target := &fakeAppendTarget{content: []byte(oldContent), writeError: errFakeWriteFailed}

		err := storage.AppendWithoutPartialWrite(target, []byte("{\"kind\":\"new\"}\n"), int64(len(oldContent)))

		if !errors.Is(err, errFakeWriteFailed) {
			t.Fatalf("expected the write error, got %v", err)
		}
		if !target.truncateCalled || target.truncatedToSize != int64(len(oldContent)) {
			t.Errorf("expected Truncate(%d), got called=%v size=%d", len(oldContent), target.truncateCalled, target.truncatedToSize)
		}
		if string(target.content) != oldContent {
			t.Errorf("expected content %q, got %q", oldContent, string(target.content))
		}
	})

	t.Run("read-only file on disk", func(t *testing.T) {
		skipWhenRunningAsRoot(t)
		rootDirectory := t.TempDir()
		fileStore := storage.NewLocalFileStore(rootDirectory)
		if err := fileStore.WriteFile("events.jsonl", []byte("old line\n")); err != nil {
			t.Fatalf("write failed: %v", err)
		}
		readOnlyPath := filepath.Join(rootDirectory, "events.jsonl")
		if err := os.Chmod(readOnlyPath, 0o444); err != nil {
			t.Fatalf("chmod failed: %v", err)
		}
		restorePermissionAfterTest(t, readOnlyPath, 0o644)

		err := fileStore.AppendFile("events.jsonl", []byte("new line\n"))

		if err == nil {
			t.Fatal("expected an error for a read-only file, got nil")
		}
		data, readError := os.ReadFile(readOnlyPath)
		if readError != nil || string(data) != "old line\n" {
			t.Errorf("expected the file unchanged, got %q (read error %v)", string(data), readError)
		}
	})
}

// T44 (R03, edge case E20): a good write never truncates, and when the truncate also fails the write error wins.
func TestAppendWithoutPartialWriteKeepsTheWriteErrorAndOnlyTruncatesOnFailure(t *testing.T) {
	t.Run("write succeeds", func(t *testing.T) {
		target := &fakeAppendTarget{content: []byte("old\n")}

		err := storage.AppendWithoutPartialWrite(target, []byte("new\n"), 4)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if target.truncateCalled {
			t.Error("expected no truncate after a good write")
		}
		if string(target.content) != "old\nnew\n" {
			t.Errorf("expected %q, got %q", "old\nnew\n", string(target.content))
		}
	})

	t.Run("write and truncate both fail", func(t *testing.T) {
		target := &fakeAppendTarget{content: []byte("old\n"), writeError: errFakeWriteFailed, truncateError: errFakeTruncateFailed}

		err := storage.AppendWithoutPartialWrite(target, []byte("new\n"), 4)

		if !errors.Is(err, errFakeWriteFailed) {
			t.Errorf("expected the write error to be returned, got %v", err)
		}
		if !target.truncateCalled {
			t.Error("expected a truncate attempt after the failed write")
		}
	})
}

// T43 (R02, edge case E19): appending a new file inside a read-only folder fails and creates nothing.
func TestLocalAppendIntoAReadOnlyFolderFailsAndCreatesNoFile(t *testing.T) {
	skipWhenRunningAsRoot(t)
	rootDirectory := t.TempDir()
	readOnlyFolder := filepath.Join(rootDirectory, "locked")
	if err := os.Mkdir(readOnlyFolder, 0o555); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	restorePermissionAfterTest(t, readOnlyFolder, 0o755)
	fileStore := storage.NewLocalFileStore(rootDirectory)

	err := fileStore.AppendFile("locked/events.jsonl", []byte("line\n"))

	if err == nil {
		t.Fatal("expected an error for a read-only folder, got nil")
	}
	if _, statError := os.Stat(filepath.Join(readOnlyFolder, "events.jsonl")); !errors.Is(statError, os.ErrNotExist) {
		t.Errorf("expected no file to be created, got stat error %v", statError)
	}
}

// T42 (R04, edge case E18): a folder that cannot be read returns the error, not an empty list.
func TestLocalListFilesOfAnUnreadableFolderReturnsTheError(t *testing.T) {
	skipWhenRunningAsRoot(t)
	rootDirectory := t.TempDir()
	fileStore := storage.NewLocalFileStore(rootDirectory)
	if err := fileStore.WriteFile("locked/claims.jsonl", []byte("line\n")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	lockedFolder := filepath.Join(rootDirectory, "locked")
	if err := os.Chmod(lockedFolder, 0o000); err != nil {
		t.Fatalf("chmod failed: %v", err)
	}
	restorePermissionAfterTest(t, lockedFolder, 0o755)

	files, err := fileStore.ListFiles("locked")

	if err == nil {
		t.Fatalf("expected an error for an unreadable folder, got files %q", files)
	}
	if errors.Is(err, storage.ErrNotDirectory) {
		t.Errorf("expected the operating system error, got ErrNotDirectory")
	}
}

// Review F02: a symlink to a folder is listed as a file, so DeleteFile removes the link and keeps the target.
func TestLocalDeleteOfASymlinkToAFolderRemovesOnlyTheLink(t *testing.T) {
	rootDirectory := t.TempDir()
	fileStore := storage.NewLocalFileStore(rootDirectory)
	if err := fileStore.WriteFile("target/claims.jsonl", []byte("line\n")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(rootDirectory, "research", "pages"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	linkPath := filepath.Join(rootDirectory, "research", "pages", "link")
	if err := os.Symlink(filepath.Join(rootDirectory, "target"), linkPath); err != nil {
		t.Skipf("symlinks are not supported here: %v", err)
	}

	files, listError := fileStore.ListFiles("research/pages")
	deleteError := fileStore.DeleteFile("research/pages/link")

	if listError != nil || len(files) != 1 || files[0] != "research/pages/link" {
		t.Fatalf("expected ListFiles to list the link as a file, got %q and %v", files, listError)
	}
	if deleteError != nil {
		t.Fatalf("expected no error, got %v", deleteError)
	}
	if _, statError := os.Lstat(linkPath); !errors.Is(statError, os.ErrNotExist) {
		t.Errorf("expected the link to be gone, got lstat error %v", statError)
	}
	exists, existsError := fileStore.FileExists("target/claims.jsonl")
	if existsError != nil || !exists {
		t.Errorf("expected the target folder's file to stay, got exists=%v err=%v", exists, existsError)
	}
}

// Both stores can write secret files.
var (
	_ types.SecretFileStore = (*storage.LocalFileStore)(nil)
	_ types.SecretFileStore = (*storage.MemoryFileStore)(nil)
)

func TestLocalWriteSecretFileCreatesAnOwnerOnlyFileWithTheData(t *testing.T) {
	rootDirectory := t.TempDir()
	store := storage.NewLocalFileStore(rootDirectory)

	if err := store.WriteSecretFile("nested/credentials.json", []byte("secret")); err != nil {
		t.Fatalf("WriteSecretFile: %v", err)
	}

	assertSecretFile(t, filepath.Join(rootDirectory, "nested", "credentials.json"), "secret")
	assertNoTemporaryFilesLeft(t, filepath.Join(rootDirectory, "nested"))
}

func TestLocalWriteSecretFileTightensTheModeOfAnExistingWideFile(t *testing.T) {
	rootDirectory := t.TempDir()
	store := storage.NewLocalFileStore(rootDirectory)
	if err := store.WriteFile("credentials.json", []byte("old")); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := store.WriteSecretFile("credentials.json", []byte("new")); err != nil {
		t.Fatalf("WriteSecretFile: %v", err)
	}

	assertSecretFile(t, filepath.Join(rootDirectory, "credentials.json"), "new")
}

func TestLocalWriteSecretFileIntoAReadOnlyFolderFailsAndLeavesNothing(t *testing.T) {
	rootDirectory := t.TempDir()
	if err := os.Chmod(rootDirectory, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(rootDirectory, 0o755) })
	store := storage.NewLocalFileStore(rootDirectory)

	if err := store.WriteSecretFile("credentials.json", []byte("secret")); err == nil {
		t.Fatal("expected an error writing into a read-only folder")
	}
	entries, err := os.ReadDir(rootDirectory)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected an empty folder, found %d entries", len(entries))
	}
}

func TestMemoryWriteSecretFileSavesTheData(t *testing.T) {
	store := storage.NewMemoryFileStore()

	if err := store.WriteSecretFile("credentials.json", []byte("secret")); err != nil {
		t.Fatalf("WriteSecretFile: %v", err)
	}

	data, err := store.ReadFile("credentials.json")
	if err != nil || string(data) != "secret" {
		t.Errorf("expected %q, got %q (%v)", "secret", data, err)
	}
}

// assertSecretFile checks the file has mode 0600 and the expected content.
func assertSecretFile(t *testing.T, fullPath string, expectedContent string) {
	t.Helper()
	fileInfo, err := os.Stat(fullPath)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fileInfo.Mode().Perm() != 0o600 {
		t.Errorf("expected mode 0600, got %o", fileInfo.Mode().Perm())
	}
	data, err := os.ReadFile(fullPath)
	if err != nil || string(data) != expectedContent {
		t.Errorf("expected %q, got %q (%v)", expectedContent, data, err)
	}
}

// assertNoTemporaryFilesLeft checks that no *.tmp file stayed behind in the folder.
func assertNoTemporaryFilesLeft(t *testing.T, folder string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		if storage.IsTemporaryFileName(entry.Name()) {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}
}

func TestAsSecretFileStoreKeepsAStoreThatCanWriteSecrets(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()

	secretStore := storage.AsSecretFileStore(memoryStore)

	if secretStore != types.SecretFileStore(memoryStore) {
		t.Errorf("expected the same store back, got %T", secretStore)
	}
}

// plainFileStore is a FileStore that cannot write secret files.
type plainFileStore struct {
	types.FileStore
}

func TestAsSecretFileStoreRefusesSecretWritesOnAPlainStore(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	secretStore := storage.AsSecretFileStore(plainFileStore{FileStore: memoryStore})

	err := secretStore.WriteSecretFile("credentials.json", []byte("secret"))

	if !errors.Is(err, storage.ErrSecretWritesNotSupported) {
		t.Errorf("expected ErrSecretWritesNotSupported, got %v", err)
	}
	if exists, _ := memoryStore.FileExists("credentials.json"); exists {
		t.Error("expected nothing to be written")
	}
}

// T32 (R04.13, R04.14, E35, E36): WriteFile never opens or writes through a link at the temporary path FORGE.md.tmp.
func TestLocalWriteFileNeverWritesThroughALinkAtTheTemporaryPath(t *testing.T) {
	testCases := []struct {
		name                  string
		targetText            string // text inside the link target; empty means the target is missing
		forgeFileAlreadyThere bool
	}{
		{name: "link to a file, FORGE.md missing", targetText: "keep\n"},
		{name: "link to a file, FORGE.md present", targetText: "keep\n", forgeFileAlreadyThere: true},
		{name: "dangling link", targetText: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rootDirectory := t.TempDir()
			outsideDirectory := t.TempDir()
			linkTargetPath := filepath.Join(outsideDirectory, "target.txt")
			if testCase.targetText != "" {
				writeTestFile(t, linkTargetPath, testCase.targetText)
			}
			linkPath := filepath.Join(rootDirectory, "FORGE.md.tmp")
			makeTestSymlink(t, linkTargetPath, linkPath)
			if testCase.forgeFileAlreadyThere {
				writeTestFile(t, filepath.Join(rootDirectory, "FORGE.md"), "old\n")
			}
			fileStore := storage.NewLocalFileStore(rootDirectory)
			newData := []byte("new text\n")

			err := fileStore.WriteFile("FORGE.md", newData)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			forgeInfo, lstatError := os.Lstat(filepath.Join(rootDirectory, "FORGE.md"))
			if lstatError != nil || !forgeInfo.Mode().IsRegular() {
				t.Fatalf("expected FORGE.md to be a regular file, got %v and %v", forgeInfo, lstatError)
			}
			savedData, readError := os.ReadFile(filepath.Join(rootDirectory, "FORGE.md"))
			if readError != nil || !bytes.Equal(savedData, newData) {
				t.Errorf("expected FORGE.md to hold %q, got %q (%v)", newData, savedData, readError)
			}
			assertLinkTargetUntouched(t, linkTargetPath, testCase.targetText)
			linkedPath, readlinkError := os.Readlink(linkPath)
			if readlinkError != nil || linkedPath != linkTargetPath {
				t.Errorf("expected FORGE.md.tmp to stay a link to %s, got %q (%v)", linkTargetPath, linkedPath, readlinkError)
			}
			assertFolderHoldsOnly(t, rootDirectory, []string{"FORGE.md", "FORGE.md.tmp"})
		})
	}
}

// assertLinkTargetUntouched checks the link target still holds its text, or is still missing when text is empty.
func assertLinkTargetUntouched(t *testing.T, targetPath string, expectedText string) {
	t.Helper()

	targetData, err := os.ReadFile(targetPath)
	if expectedText == "" {
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected the missing link target to stay missing, got %q (%v)", targetData, err)
		}
		return
	}
	if err != nil || string(targetData) != expectedText {
		t.Errorf("expected the link target to keep %q, got %q (%v)", expectedText, targetData, err)
	}
}

// assertFolderHoldsOnly checks the folder holds exactly these entry names.
func assertFolderHoldsOnly(t *testing.T, folder string, expectedNames []string) {
	t.Helper()

	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	actualNames := []string{}
	for _, entry := range entries {
		actualNames = append(actualNames, entry.Name())
	}
	if !reflect.DeepEqual(actualNames, expectedNames) {
		t.Errorf("expected the folder to hold %v, got %v", expectedNames, actualNames)
	}
}

// T33 (R04.15): the written file has the mode of a file newly created with filePermission, whatever the old file or a stale temp file had.
func TestLocalWriteFileGivesTheFileTheStoreFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits are not POSIX on Windows")
	}
	testCases := []struct {
		name    string
		prepare func(t *testing.T, rootDirectory string)
	}{
		{name: "new file", prepare: func(*testing.T, string) {}},
		{name: "replacing a file with mode 0600", prepare: func(t *testing.T, rootDirectory string) {
			t.Helper()
			writeTestFileWithMode(t, filepath.Join(rootDirectory, "x.json"), "old", 0o600)
		}},
		{name: "replacing a file with mode 0444 (X07)", prepare: func(t *testing.T, rootDirectory string) {
			t.Helper()
			writeTestFileWithMode(t, filepath.Join(rootDirectory, "x.json"), "old", 0o444)
		}},
		{name: "stale temporary file with mode 0666 next to it", prepare: func(t *testing.T, rootDirectory string) {
			t.Helper()
			writeTestFileWithMode(t, filepath.Join(rootDirectory, "x.json.tmp"), "stale", 0o666)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			expectedMode := modeOfAFileCreatedWithFilePermission(t)
			rootDirectory := t.TempDir()
			testCase.prepare(t, rootDirectory)
			fileStore := storage.NewLocalFileStore(rootDirectory)

			err := fileStore.WriteFile("x.json", []byte("{}"))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			fileInfo, statError := os.Stat(filepath.Join(rootDirectory, "x.json"))
			if statError != nil {
				t.Fatalf("stat failed: %v", statError)
			}
			if fileInfo.Mode().Perm() != expectedMode {
				t.Errorf("expected mode %v, got %v", expectedMode, fileInfo.Mode().Perm())
			}
		})
	}
}

// writeTestFileWithMode writes a file and sets its mode with Chmod, so the umask does not change it.
func writeTestFileWithMode(t *testing.T, fullPath string, text string, mode os.FileMode) {
	t.Helper()

	writeTestFile(t, fullPath, text)
	if err := os.Chmod(fullPath, mode); err != nil {
		t.Fatalf("arrange: chmod failed: %v", err)
	}
}

// modeOfAFileCreatedWithFilePermission creates a reference file the way WriteFile must, so the test holds under any umask.
func modeOfAFileCreatedWithFilePermission(t *testing.T) os.FileMode {
	t.Helper()

	referencePath := filepath.Join(t.TempDir(), "reference")
	referenceFile, err := os.OpenFile(referencePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, storage.FilePermission)
	if err != nil {
		t.Fatalf("arrange: could not create the reference file: %v", err)
	}
	if err := referenceFile.Close(); err != nil {
		t.Fatalf("arrange: could not close the reference file: %v", err)
	}
	referenceInfo, err := os.Stat(referencePath)
	if err != nil {
		t.Fatalf("arrange: stat failed: %v", err)
	}
	return referenceInfo.Mode().Perm()
}

// T34 (R04.14, E37-E39): stale temporary entries never block a write and are left exactly as they were.
func TestLocalWriteFileIsNotBlockedByStaleTemporaryFiles(t *testing.T) {
	testCases := []struct {
		name         string
		staleName    string
		staleIsADir  bool
		staleMode    os.FileMode
		staleContent string
	}{
		{name: "regular FORGE.md.tmp with mode 0444", staleName: "FORGE.md.tmp", staleMode: 0o444, staleContent: "stale"},
		{name: "folder FORGE.md.tmp holding a file", staleName: "FORGE.md.tmp", staleIsADir: true, staleMode: 0o755, staleContent: "inside"},
		{name: "regular .write-STALE.tmp", staleName: ".write-STALE.tmp", staleMode: 0o644, staleContent: "stale"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rootDirectory := t.TempDir()
			stalePath := filepath.Join(rootDirectory, testCase.staleName)
			staleFilePath := stalePath
			if testCase.staleIsADir {
				if err := os.Mkdir(stalePath, 0o755); err != nil {
					t.Fatalf("arrange: mkdir failed: %v", err)
				}
				staleFilePath = filepath.Join(stalePath, "inside.txt")
			}
			writeTestFileWithMode(t, staleFilePath, testCase.staleContent, testCase.staleMode)
			fileStore := storage.NewLocalFileStore(rootDirectory)

			err := fileStore.WriteFile("FORGE.md", []byte("data"))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			savedData, readError := os.ReadFile(filepath.Join(rootDirectory, "FORGE.md"))
			if readError != nil || string(savedData) != "data" {
				t.Errorf("expected FORGE.md to hold data, got %q (%v)", savedData, readError)
			}
			staleData, staleReadError := os.ReadFile(staleFilePath)
			if staleReadError != nil || string(staleData) != testCase.staleContent {
				t.Errorf("expected the stale entry to keep %q, got %q (%v)", testCase.staleContent, staleData, staleReadError)
			}
			staleInfo, staleStatError := os.Stat(staleFilePath)
			if staleStatError != nil || (runtime.GOOS != "windows" && staleInfo.Mode().Perm() != testCase.staleMode) {
				t.Errorf("expected the stale entry to keep mode %v, got %v (%v)", testCase.staleMode, staleInfo, staleStatError)
			}
			listedFiles, listError := fileStore.ListFiles(".")
			if listError != nil || !reflect.DeepEqual(listedFiles, []string{"FORGE.md"}) {
				t.Errorf("expected ListFiles to give [FORGE.md], got %v (%v)", listedFiles, listError)
			}
		})
	}
}

// T35 (R04.16, E40, E41, E46): a failed write leaves no temporary file and returns the step's error.
func TestLocalWriteFileLeavesNoTemporaryFileWhenItFails(t *testing.T) {
	t.Run("the target is a non-empty folder", func(t *testing.T) {
		rootDirectory := t.TempDir()
		writeTestFile(t, filepath.Join(rootDirectory, "FORGE.md.keep"), "unrelated")
		if err := os.Mkdir(filepath.Join(rootDirectory, "FORGE.md"), 0o755); err != nil {
			t.Fatalf("arrange: mkdir failed: %v", err)
		}
		writeTestFile(t, filepath.Join(rootDirectory, "FORGE.md", "inside.txt"), "inside")
		fileStore := storage.NewLocalFileStore(rootDirectory)

		err := fileStore.WriteFile("FORGE.md", []byte("data"))

		var linkError *os.LinkError
		if !errors.As(err, &linkError) {
			t.Errorf("expected the rename *os.LinkError, got %v", err)
		}
		insideData, readError := os.ReadFile(filepath.Join(rootDirectory, "FORGE.md", "inside.txt"))
		if readError != nil || string(insideData) != "inside" {
			t.Errorf("expected the folder's file unchanged, got %q (%v)", insideData, readError)
		}
		assertNoTemporaryFilesLeft(t, rootDirectory)
	})

	t.Run("the root folder is read-only", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("folder mode bits are not POSIX on Windows")
		}
		skipWhenRunningAsRoot(t)
		rootDirectory := t.TempDir()
		if err := os.Chmod(rootDirectory, 0o555); err != nil {
			t.Fatalf("arrange: chmod failed: %v", err)
		}
		restorePermissionAfterTest(t, rootDirectory, 0o755)
		fileStore := storage.NewLocalFileStore(rootDirectory)

		err := fileStore.WriteFile("FORGE.md", []byte("data"))

		if !errors.Is(err, fs.ErrPermission) {
			t.Errorf("expected fs.ErrPermission, got %v", err)
		}
		var pathError *fs.PathError
		if !errors.As(err, &pathError) || pathError.Op != "open" {
			t.Errorf("expected a *fs.PathError from open, got %v", err)
		}
		entries, readDirError := os.ReadDir(rootDirectory)
		if readDirError != nil || len(entries) != 0 {
			t.Errorf("expected the root to stay empty, got %v (%v)", entries, readDirError)
		}
	})

	t.Run("writeAndCloseFile on a closed file", func(t *testing.T) {
		closedFile, err := os.Create(filepath.Join(t.TempDir(), "closed.tmp"))
		if err != nil {
			t.Fatalf("arrange: create failed: %v", err)
		}
		if err := closedFile.Close(); err != nil {
			t.Fatalf("arrange: close failed: %v", err)
		}

		writeError := storage.WriteAndCloseFile(closedFile, []byte("data"))

		if !errors.Is(writeError, os.ErrClosed) {
			t.Errorf("expected os.ErrClosed, got %v", writeError)
		}
	})
}

// T36 (R04.17, E44): temporary names are new, beside the target, recognised and skipped by ListFiles.
func TestLocalWriteFileTemporaryNamesAreSkippedByListFiles(t *testing.T) {
	rootDirectory := t.TempDir()
	forgePath := filepath.Join(rootDirectory, "FORGE.md")

	firstPath := storage.TemporaryFilePath(forgePath)
	secondPath := storage.TemporaryFilePath(forgePath)

	if filepath.Dir(firstPath) != rootDirectory {
		t.Errorf("expected the temporary file in %s, got %s", rootDirectory, filepath.Dir(firstPath))
	}
	firstName := filepath.Base(firstPath)
	if !strings.HasPrefix(firstName, storage.TemporaryFilePrefix) || !strings.HasSuffix(firstName, ".tmp") {
		t.Errorf("expected %s prefix and .tmp suffix, got %s", storage.TemporaryFilePrefix, firstName)
	}
	if !storage.IsTemporaryFileName(firstName) {
		t.Errorf("expected %s to be recognised as a temporary name", firstName)
	}
	if firstPath == secondPath {
		t.Error("expected two calls to give different paths")
	}
	nestedPath := storage.TemporaryFilePath(filepath.Join(rootDirectory, "a", "state.json"))
	if filepath.Dir(nestedPath) != filepath.Join(rootDirectory, "a") {
		t.Errorf("expected the folder root/a, got %s", filepath.Dir(nestedPath))
	}
	longNamePath := storage.TemporaryFilePath(filepath.Join(rootDirectory, strings.Repeat("a", 250)))
	if len(filepath.Base(longNamePath)) > len(firstName) {
		t.Errorf("expected the temporary name not to grow with the target name, got %d bytes", len(filepath.Base(longNamePath)))
	}
	fileStore := storage.NewLocalFileStore(rootDirectory)
	if err := fileStore.WriteFile("FORGE.md", []byte("data")); err != nil {
		t.Fatalf("arrange: write failed: %v", err)
	}
	writeTestFile(t, firstPath, "left by a crash")
	listedFiles, listError := fileStore.ListFiles(".")
	if listError != nil || !reflect.DeepEqual(listedFiles, []string{"FORGE.md"}) {
		t.Errorf("expected ListFiles to give [FORGE.md], got %v (%v)", listedFiles, listError)
	}
}
