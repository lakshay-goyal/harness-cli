package sharedcommands_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	sharedcommands "harness_cli/internal/cli/sharedcommands"
)

// newPipeLineReader builds a line reader on a pipe the test writes to.
func newPipeLineReader() (*sharedcommands.LineReader, *io.PipeWriter) {
	input, inputWriter := io.Pipe()
	bufferedInput := bufio.NewReader(input)
	return sharedcommands.NewLineReader(func() (string, error) { return bufferedInput.ReadString('\n') }), inputWriter
}

// 013 HE-3: a cancelled wait keeps its read, so the next question gets the line and none is lost.
func TestLineReaderKeepsAPendingReadForTheNextCall(t *testing.T) {
	lineReader, inputWriter := newPipeLineReader()
	defer inputWriter.Close()
	shortContext, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, cancelledError := lineReader.ReadLine(shortContext)
	go func() { _, _ = io.WriteString(inputWriter, "one\ntwo\n") }()
	firstLine, firstError := lineReader.ReadLine(context.Background())
	secondLine, secondError := lineReader.ReadLine(context.Background())

	var cancelled *sharederrors.ErrPromptCancelled
	if !errors.As(cancelledError, &cancelled) {
		t.Fatalf("expected ErrPromptCancelled, got %v", cancelledError)
	}
	if firstError != nil || secondError != nil || firstLine != "one\n" || secondLine != "two\n" {
		t.Fatalf("lines = %q and %q, errors = %v and %v; want one, then two", firstLine, secondLine, firstError, secondError)
	}
}

// 013 HE-3: after a cancel no new read starts, so nothing is taken from the input.
func TestLineReaderReadsNothingAfterACancel(t *testing.T) {
	readCalls := 0
	lineReader := sharedcommands.NewLineReader(func() (string, error) { readCalls++; return "line", nil })
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := lineReader.ReadLine(cancelledContext)

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || readCalls != 0 {
		t.Fatalf("error = %v, reads = %d; want exit 10 and no read", err, readCalls)
	}
}
