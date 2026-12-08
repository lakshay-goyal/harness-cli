// Package testutil holds small helpers shared by tests.
//
// Only test files may import this package.
package testutil

import (
	"errors"
	"io"
	"log/slog"
	"time"
)

// FixedTime is the "now" every test uses, so results never depend on the real clock.
var FixedTime = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

// FixedClock returns a clock function that always returns FixedTime.
func FixedClock() func() time.Time {
	return func() time.Time { return FixedTime }
}

// DiscardLogger returns a logger that writes nowhere.
func DiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// ErrDiskFull is a fake storage failure used by FailingFileStore.
var ErrDiskFull = errors.New("disk full")

// FailingFileStore is a FileStore whose writes always fail.
// Use it to test error paths.
type FailingFileStore struct{}

// RootDirectory returns a fake folder name.
func (FailingFileStore) RootDirectory() string { return "failing://" }

// ReadFile always fails.
func (FailingFileStore) ReadFile(string) ([]byte, error) { return nil, ErrDiskFull }

// WriteFile always fails.
func (FailingFileStore) WriteFile(string, []byte) error { return ErrDiskFull }

// FileExists says no file exists, so the code goes on to try a write.
func (FailingFileStore) FileExists(string) (bool, error) { return false, nil }

// AppendFile always fails.
func (FailingFileStore) AppendFile(string, []byte) error { return ErrDiskFull }

// ListFiles always fails.
func (FailingFileStore) ListFiles(string) ([]string, error) { return nil, ErrDiskFull }

// DeleteFile always fails.
func (FailingFileStore) DeleteFile(string) error { return ErrDiskFull }
