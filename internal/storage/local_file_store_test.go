package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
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

		err := appendWithoutPartialWrite(target, []byte("{\"kind\":\"new\"}\n"), int64(len(oldContent)))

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
		fileStore := NewLocalFileStore(rootDirectory)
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

		err := appendWithoutPartialWrite(target, []byte("new\n"), 4)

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

		err := appendWithoutPartialWrite(target, []byte("new\n"), 4)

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
	fileStore := NewLocalFileStore(rootDirectory)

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
	fileStore := NewLocalFileStore(rootDirectory)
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
	if errors.Is(err, ErrNotDirectory) {
		t.Errorf("expected the operating system error, got ErrNotDirectory")
	}
}

// Review F02: a symlink to a folder is listed as a file, so DeleteFile removes the link and keeps the target.
func TestLocalDeleteOfASymlinkToAFolderRemovesOnlyTheLink(t *testing.T) {
	rootDirectory := t.TempDir()
	fileStore := NewLocalFileStore(rootDirectory)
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
	_ SecretFileStore = (*LocalFileStore)(nil)
	_ SecretFileStore = (*MemoryFileStore)(nil)
)

func TestLocalWriteSecretFileCreatesAnOwnerOnlyFileWithTheData(t *testing.T) {
	rootDirectory := t.TempDir()
	store := NewLocalFileStore(rootDirectory)

	if err := store.WriteSecretFile("nested/credentials.json", []byte("secret")); err != nil {
		t.Fatalf("WriteSecretFile: %v", err)
	}

	assertSecretFile(t, filepath.Join(rootDirectory, "nested", "credentials.json"), "secret")
	assertNoTemporaryFilesLeft(t, filepath.Join(rootDirectory, "nested"))
}

func TestLocalWriteSecretFileTightensTheModeOfAnExistingWideFile(t *testing.T) {
	rootDirectory := t.TempDir()
	store := NewLocalFileStore(rootDirectory)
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
	store := NewLocalFileStore(rootDirectory)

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
	store := NewMemoryFileStore()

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
		if isTemporaryFileName(entry.Name()) {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}
}

func TestAsSecretFileStoreKeepsAStoreThatCanWriteSecrets(t *testing.T) {
	memoryStore := NewMemoryFileStore()

	secretStore := AsSecretFileStore(memoryStore)

	if secretStore != SecretFileStore(memoryStore) {
		t.Errorf("expected the same store back, got %T", secretStore)
	}
}

// plainFileStore is a FileStore that cannot write secret files.
type plainFileStore struct {
	FileStore
}

func TestAsSecretFileStoreRefusesSecretWritesOnAPlainStore(t *testing.T) {
	memoryStore := NewMemoryFileStore()
	secretStore := AsSecretFileStore(plainFileStore{FileStore: memoryStore})

	err := secretStore.WriteSecretFile("credentials.json", []byte("secret"))

	if !errors.Is(err, ErrSecretWritesNotSupported) {
		t.Errorf("expected ErrSecretWritesNotSupported, got %v", err)
	}
	if exists, _ := memoryStore.FileExists("credentials.json"); exists {
		t.Error("expected nothing to be written")
	}
}
