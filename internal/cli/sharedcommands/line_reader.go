package sharedcommands

import (
	"context"
	"errors"

	"harness_cli/internal/apperrors/sharederrors"
)

// LineReader reads input that may block for ever, and stops waiting for it when the context ends. The questions of the
// terminal prompter, `forge login` and `forge -p -` read through it. Not safe for concurrent use.
type LineReader struct {
	readNextLine func() (string, error)
	finishedRead chan readLineResult // size 1, so a read that nobody waits for any more can still end
	isReading    bool                // a read was started and its result was not taken yet
}

// readLineResult is what one read returned. Input that ends without a line ending gives a line and io.EOF.
type readLineResult struct {
	line string
	err  error
}

// NewLineReader builds a reader around readNextLine, which blocks until the next line is there.
func NewLineReader(readNextLine func() (string, error)) *LineReader {
	return &LineReader{readNextLine: readNextLine, finishedRead: make(chan readLineResult, 1)}
}

// ReadLine returns the next line and the error of its read, or ErrPromptCancelled as soon as the context ends. A read
// that was still running then is kept, and the next call gets its line (ADR 0005).
func (reader *LineReader) ReadLine(ctx context.Context) (string, error) {
	if ctx.Err() != nil {
		return "", sharederrors.NewErrPromptCancelled()
	}
	if !reader.isReading {
		reader.isReading = true
		go func() {
			line, err := reader.readNextLine()
			reader.finishedRead <- readLineResult{line: line, err: err}
		}()
	}
	select {
	case result := <-reader.finishedRead:
		reader.isReading = false
		return result.line, result.err
	case <-ctx.Done():
		return "", sharederrors.NewErrPromptCancelled()
	}
}

// WrapInputError turns a failed read into ErrReadingPromptInput. A cancelled wait keeps its own error.
func WrapInputError(err error) error {
	var cancelledError *sharederrors.ErrPromptCancelled
	if errors.As(err, &cancelledError) {
		return err
	}
	return sharederrors.NewErrReadingPromptInput(err)
}
