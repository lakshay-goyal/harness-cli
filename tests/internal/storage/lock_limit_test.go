//go:build unix

package storage_test

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
	"testing"
	"time"

	storage "harness_cli/internal/storage"
)

// D114 (N1): a lock that another process never gives back stops the wait after the limit, and the action does not run.
func TestWithLockGivesUpAfterTheLimit(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	isHeld, mayGo, isFree := make(chan struct{}), make(chan struct{}), make(chan error)
	go func() {
		isFree <- storage.NewLocalFileStore(folder).WithLock(func() error { close(isHeld); <-mayGo; return nil })
	}()
	<-isHeld
	startedAt := time.Now()
	actionRan := false

	err := storage.NewLocalFileStore(folder).WithLock(func() error { actionRan = true; return nil })

	waited := time.Since(startedAt)
	close(mayGo)
	if holderError := <-isFree; holderError != nil {
		t.Fatal(holderError)
	}
	if !errors.Is(err, storage.ErrLockTimeout) || actionRan {
		t.Errorf("expected ErrLockTimeout and no action, got %v and %v", err, actionRan)
	}
	if waited < storage.LockWaitLimit || waited > 2*storage.LockWaitLimit {
		t.Errorf("expected a wait of %s, got %s", storage.LockWaitLimit, waited)
	}
}

// D112 (2A-2): only these errors mean that the file system has no locks. Every other one is a real failure.
func TestMeansNoLocksHereKnowsTheErrorsOfAFileSystemWithoutLocks(t *testing.T) {
	for _, lockError := range []error{syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.ENOSYS, syscall.ENOLCK} {
		if !storage.MeansNoLocksHere(lockError) {
			t.Errorf("%v: expected that it means no locks", lockError)
		}
	}
	for _, lockError := range []error{syscall.EIO, syscall.EBADF, syscall.EACCES, syscall.EWOULDBLOCK} {
		if storage.MeansNoLocksHere(lockError) {
			t.Errorf("%v: expected a real failure", lockError)
		}
	}
}

// D114 (N4): a folder without the read right cannot be locked, so the action does not run.
func TestWithLockRefusesAFolderItMayNotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may read every folder")
	}
	folder := t.TempDir()
	if err := os.Chmod(folder, 0o311); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(folder, 0o700) }()
	actionRan := false

	err := storage.NewLocalFileStore(folder).WithLock(func() error { actionRan = true; return nil })

	if !errors.Is(err, fs.ErrPermission) || actionRan {
		t.Errorf("expected a permission error and no action, got %v and %v", err, actionRan)
	}
}
