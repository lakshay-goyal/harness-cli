package sidecar

import (
	"bytes"
	"log/slog"
	"regexp"
	"strings"
	"unicode"
)

// hiddenSecretText replaces a secret of the sidecar's environment in the last output.
const hiddenSecretText = "[hidden]"

// fatalReasonStart begins the line in which Node says why it ends itself, for example because its memory is full.
const fatalReasonStart = "FATAL ERROR"

// nativeStackPattern matches the lines Node writes after that reason: the title of the native stack trace and its
// numbered frames ("12: 0x1066261f4 v8::internal…", on Windows without the 0x). They mean nothing to a user.
var nativeStackPattern = regexp.MustCompile(`^(-+ Native stack trace -+|[0-9]+: (0x)?[0-9A-Fa-f]{8,}( .*)?)$`)

// stderrWriter receives the sidecar's stderr from os/exec and logs it one line at a time at debug level
// (spec R14). It never parses stderr as protocol. Only os/exec's copying goroutine writes to it, and the
// reader goroutine calls flush after cmd.Wait, when that copying has finished.
type stderrWriter struct {
	logger       *slog.Logger
	language     string
	secretValues []string // never shown in the last output
	partialLine  []byte   // the start of a line whose "\n" has not arrived yet, at most maxStderrLineBytes
	fatalReason  string   // the last line that starts with fatalReasonStart, or ""
	lastLines    []string // the last lines that hold text, at most MaxLastStderrLines
}

// newStderrWriter creates a writer that logs on the logger with the sidecar's language.
func newStderrWriter(logger *slog.Logger, language string, secretValues []string) *stderrWriter {
	return &stderrWriter{logger: logger, language: language, secretValues: secretValues}
}

// secretValuesOf returns the values of the keys and tokens in "NAME=value" settings.
func secretValuesOf(environment []string) []string {
	secretValues := []string{}
	for _, setting := range environment {
		name, value, _ := strings.Cut(setting, "=")
		isSecretName := strings.Contains(name, "KEY") || strings.Contains(name, "TOKEN")
		if isSecretName && value != "" {
			secretValues = append(secretValues, value)
		}
	}
	return secretValues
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
	room := MaxStderrLineBytes - len(writer.partialLine)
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

// logPartialLine logs the current line at debug level, remembers it for a crash error and starts a new one.
func (writer *stderrWriter) logPartialLine() {
	line := bytes.TrimSuffix(writer.partialLine, []byte("\r"))
	writer.logger.Debug("sidecar stderr", "language", writer.language, "line", string(line))
	writer.rememberLine(string(line))
	writer.partialLine = writer.partialLine[:0]
}

// rememberLine keeps the line as one of the last lines. It hides secrets, drops characters that could steer the
// terminal and cuts a long line. A blank line and a native stack line are not kept.
func (writer *stderrWriter) rememberLine(line string) {
	for _, secretValue := range writer.secretValues {
		line = strings.ReplaceAll(line, secretValue, hiddenSecretText)
	}
	line = strings.TrimSpace(strings.Map(printableOrNothing, line))
	if line == "" || nativeStackPattern.MatchString(line) {
		return
	}
	characters := []rune(line)
	if len(characters) > maxLastStderrLineRunes {
		line = string(characters[:maxLastStderrLineRunes])
	}
	if strings.HasPrefix(line, fatalReasonStart) {
		writer.fatalReason = line
		writer.lastLines = nil // the lines before it are only statistics of the garbage collector
		return
	}
	writer.lastLines = append(writer.lastLines, line)
	if len(writer.lastLines) > MaxLastStderrLines {
		writer.lastLines = writer.lastLines[1:]
	}
}

// printableOrNothing keeps a printable character, turns a tab into a space and drops anything else.
func printableOrNothing(character rune) rune {
	if character == '\t' {
		return ' '
	}
	if !unicode.IsPrint(character) {
		return -1
	}
	return character
}

// lastOutput returns the last lines as one line of text, so it fits inside an error message. A fatal reason comes first,
// because a reader may keep only the start of the error. Like flush, it may only be called after cmd.Wait.
func (writer *stderrWriter) lastOutput() string {
	lines := writer.lastLines
	if writer.fatalReason != "" {
		lines = append([]string{writer.fatalReason}, lines...)
	}
	return strings.Join(lines, " | ")
}
