// Package logger creates the one logger the whole application shares.
//
// We use the standard library's log/slog so there is nothing extra to learn.
// Logs go to stderr so they never mix with command output on stdout.
package logger

import (
	"io"
	"log/slog"
	"os"
)

// New creates a text logger that writes to stderr at the given level.
func New(level string) *slog.Logger {
	return NewWithWriter(os.Stderr, level)
}

// NewWithWriter creates a text logger that writes to any writer (handy in tests).
func NewWithWriter(writer io.Writer, level string) *slog.Logger {
	handlerOptions := &slog.HandlerOptions{Level: parseLogLevel(level)}
	return slog.New(slog.NewTextHandler(writer, handlerOptions))
}

// parseLogLevel turns "debug", "info", "warn" or "error" into a slog level.
// Anything unknown falls back to warn.
func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "error":
		return slog.LevelError
	default:
		return slog.LevelWarn
	}
}
