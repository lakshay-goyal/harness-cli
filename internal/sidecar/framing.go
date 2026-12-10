package sidecar

import (
	"bufio"
	"encoding/json"
	"io"

	"harness_cli/internal/apperrors/sharederrors"
)

// Sizes used to frame messages as lines.
const (
	// lineEndingBytes is room for "\r\n" after a line of exactly the limit.
	lineEndingBytes = 2
	// initialReadBufferBytes is where the read buffer starts; it grows up to the line limit when needed.
	initialReadBufferBytes = 64 * 1024
)

// encodeLine turns a message into one compact JSON line ending in "\n".
// The limit counts the JSON text without the "\n" and includes the limit itself.
func encodeLine(message wireMessage, method string, maxLineBytes int) ([]byte, error) {
	// json.Marshal writes compact JSON and escapes a newline inside a string as \n, so the text is one line.
	encodedMessage, err := json.Marshal(message)
	if err != nil {
		return nil, sharederrors.NewErrInvalidInput(paramsFieldName, "cannot be encoded as JSON: "+err.Error())
	}
	if len(encodedMessage) > maxLineBytes {
		return nil, sharederrors.NewErrSidecarMessageTooLarge(method, len(encodedMessage), maxLineBytes)
	}
	return append(encodedMessage, '\n'), nil
}

// newLineScanner reads the sidecar's stdout one line at a time. bufio.ScanLines drops the "\n" and a "\r"
// before it. A line longer than the limit makes Scan stop with bufio.ErrTooLong, or arrives a little
// longer than the limit; the reader checks the length of every line it gets.
func newLineScanner(stdout io.Reader, maxLineBytes int) *bufio.Scanner {
	scanner := bufio.NewScanner(stdout)
	largestLine := maxLineBytes + lineEndingBytes
	initialSize := initialReadBufferBytes
	if largestLine < initialSize {
		initialSize = largestLine
	}
	scanner.Buffer(make([]byte, 0, initialSize), largestLine)
	return scanner
}
