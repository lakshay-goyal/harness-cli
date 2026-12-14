package sharedcommands_test

import (
	"bytes"
	"errors"
	"testing"

	sharedcommands "harness_cli/internal/cli/sharedcommands"
)

// commandOutputFailingWriter fails every write, like a full disk or a closed pipe.
type commandOutputFailingWriter struct{}

// errCommandOutputWrite is the error every write returns.
var errCommandOutputWrite = errors.New("no space left on device")

// Write always fails.
func (commandOutputFailingWriter) Write(data []byte) (int, error) { return 0, errCommandOutputWrite }

// Branch review B20: every --json output is indented by two spaces and ends with one line break, and a failed
// write comes back as an error instead of exit 0 with truncated JSON.
func TestPrintIndentedJSONReturnsTheWriteError(t *testing.T) {
	t.Run("written", func(t *testing.T) {
		var output bytes.Buffer

		err := sharedcommands.PrintIndentedJSON(&output, map[string]int{"count": 1})

		if err != nil || output.String() != "{\n  \"count\": 1\n}\n" {
			t.Errorf("expected indented JSON and no error, got %q and %v", output.String(), err)
		}
	})

	t.Run("write fails", func(t *testing.T) {
		err := sharedcommands.PrintIndentedJSON(commandOutputFailingWriter{}, map[string]int{"count": 1})

		if !errors.Is(err, errCommandOutputWrite) {
			t.Errorf("expected the write error, got %v", err)
		}
	})
}
