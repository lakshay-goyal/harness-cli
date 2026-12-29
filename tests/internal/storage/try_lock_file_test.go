//go:build unix

package storage_test

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	storage "harness_cli/internal/storage"
	"harness_cli/internal/types"
)

const (
	workLockName = "phase.lock"
	// lockHolderFolderVariable tells the helper process below which folder it must lock.
	lockHolderFolderVariable = "FORGE_TEST_LOCK_HOLDER_FOLDER"
)

// SE-3 (feature 013): the second holder of a named lock is refused at once, and gets it after the first one is done.
// The lock is not the one of WithLock, so short changes still work while it is held.
func TestTryLockFileRefusesTheSecondHolder(t *testing.T) {
	folder := t.TempDir()
	memoryStore := storage.NewMemoryFileStore()
	for name, stores := range map[string][2]types.FileLockingStore{
		"local":  {storage.NewLocalFileStore(folder), storage.NewLocalFileStore(folder)},
		"memory": {memoryStore, memoryStore},
	} {
		t.Run(name, func(t *testing.T) {
			release, err := stores[0].TryLockFile(workLockName)
			if err != nil {
				t.Fatal(err)
			}

			_, secondError := stores[1].TryLockFile(workLockName)
			shortChangeError := stores[1].(types.LockingFileStore).WithLock(func() error { return nil })

			if !errors.Is(secondError, storage.ErrLockHeld) || shortChangeError != nil {
				t.Errorf("expected ErrLockHeld and a free WithLock, got %v and %v", secondError, shortChangeError)
			}
			if err := release(); err != nil {
				t.Fatal(err)
			}
			releaseAgain, err := stores[1].TryLockFile(workLockName)
			if err != nil {
				t.Fatalf("expected the lock after the release, got %v", err)
			}
			if err := releaseAgain(); err != nil {
				t.Error(err)
			}
		})
	}
}

// SE-3 (feature 013): a folder that does not exist yet has no project to protect, and the lock does not create it.
func TestTryLockFileDoesNotCreateAMissingFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "missing")

	release, err := storage.NewLocalFileStore(folder).TryLockFile(workLockName)

	if err != nil || release() != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("expected no folder, got %v", err)
	}
}

// SE-3 (feature 013): the system frees the lock of a killed process, so a crash never blocks the next session.
func TestTryLockFileIsFreeAfterTheHolderWasKilled(t *testing.T) {
	folder := t.TempDir()
	holder := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHelperHoldsTheLock$")
	holder.Env = append(os.Environ(), lockHolderFolderVariable+"="+folder)
	output, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.StdinPipe(); err != nil { // it stays open, so the holder waits until it is killed
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(output).ReadString('\n'); err != nil { // the holder has the lock now
		t.Fatal(err)
	}

	_, errorWhileHeld := storage.NewLocalFileStore(folder).TryLockFile(workLockName)
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := holder.Wait(); err == nil || err.Error() != "signal: killed" {
		t.Fatalf("expected a killed holder, got %v", err)
	}
	release, errorAfterKill := storage.NewLocalFileStore(folder).TryLockFile(workLockName)

	if !errors.Is(errorWhileHeld, storage.ErrLockHeld) || errorAfterKill != nil {
		t.Fatalf("expected ErrLockHeld and then none, got %v and %v", errorWhileHeld, errorAfterKill)
	}
	if err := release(); err != nil {
		t.Error(err)
	}
}

// TestHelperHoldsTheLock is no test: TestTryLockFileIsFreeAfterTheHolderWasKilled runs it as another process. It takes
// the lock, says so and waits until it is killed. It reads its open input to wait, because Go ends a process at once in
// which nothing can ever go on. The input also ends when the test itself dies.
func TestHelperHoldsTheLock(t *testing.T) {
	folder := os.Getenv(lockHolderFolderVariable)
	if folder == "" {
		t.Skip("only runs as the helper process of another test")
	}
	release, err := storage.NewLocalFileStore(folder).TryLockFile(workLockName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString("locked\n")
	_, _ = io.Copy(io.Discard, os.Stdin)
	_ = release() // also keeps the lock from being collected while this process waits
}
