package sidecar

import (
	"bytes"
	"log/slog"
)

// stderrWriter receives the sidecar's stderr from os/exec and logs it one line at a time at debug level
// (spec R14). It never parses stderr as protocol. Only os/exec's copying goroutine writes to it, and the
// reader goroutine calls flush after cmd.Wait, when that copying has finished.
type stderrWriter struct {
	logger      *slog.Logger
	language    string
	partialLine []byte // the start of a line whose "\n" has not arrived yet, at most maxStderrLineBytes
}

// newStderrWriter creates a writer that logs on the logger with the sidecar's language.
func newStderrWriter(logger *slog.Logger, language string) *stderrWriter {
	return &stderrWriter{logger: logger, language: language}
}

// Write splits the data into lines and logs every complete line. It never fails, so the sidecar is never
// blocked by its own logs.
func (writer *stderrWriter) Write(data []byte) (int, error) {
	remaining := data
	for len(remaining) > 0 {
		newlineIndex := bytes.IndexByte(remaining, '\n')
		if newlineIndex < 0 {
			writer.keep(remaining)
			break
		}
		writer.keep(remaining[:newlineIndex])
		writer.logPartialLine()
		remaining = remaining[newlineIndex+1:]
	}
	return len(data), nil
}

// keep adds text to the current line, dropping whatever goes past maxStderrLineBytes.
func (writer *stderrWriter) keep(text []byte) {
	room := maxStderrLineBytes - len(writer.partialLine)
	if room <= 0 {
		return
	}
	if len(text) > room {
		text = text[:room]
	}
	writer.partialLine = append(writer.partialLine, text...)
}

// flush logs a last line that ended without "\n".
func (writer *stderrWriter) flush() {
	if len(writer.partialLine) > 0 {
		writer.logPartialLine()
	}
}

// logPartialLine logs the current line at debug level and starts a new one.
func (writer *stderrWriter) logPartialLine() {
	line := bytes.TrimSuffix(writer.partialLine, []byte("\r"))
	writer.logger.Debug("sidecar stderr", slog.String("language", writer.language), slog.String("line", string(line)))
	writer.partialLine = writer.partialLine[:0]
}
