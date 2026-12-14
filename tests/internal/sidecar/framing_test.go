package sidecar_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	sidecar "harness_cli/internal/sidecar"

	"harness_cli/internal/apperrors/sharederrors"
)

// rawLineAnswer is what test.raw_line returns: the exact bytes the fake read, "\n" included.
type rawLineAnswer struct {
	Line string `json:"line"`
}

// callRawLine sends test.raw_line with the params and returns the exact line the fake read.
func callRawLine(t *testing.T, client sidecar.Client, params any) string {
	t.Helper()
	var answer rawLineAnswer
	if err := client.Call(context.Background(), "test.raw_line", params, &answer); err != nil {
		t.Fatalf("expected test.raw_line to work, got %v", err)
	}
	return answer.Line
}

// T10 (R06, E30, E56): each message is one compact JSON object followed by "\n"; Unicode and a
// newline inside a string become escapes or plain UTF-8, never a second line.
func TestCallWritesOneCompactLinePerMessage(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), sidecar.Handlers{})
	text := "héllo 世界 🚀\nsecond line\u2028third\r\ttab \"quoted\""

	line := callRawLine(t, client, map[string]string{"text": text, "broken_utf8": "bad \xff byte"})

	if !strings.HasSuffix(line, "\n") || strings.Count(line, "\n") != 1 {
		t.Fatalf("expected exactly one \"\\n\", at the end, got %q", line)
	}
	if !utf8.ValidString(line) {
		t.Errorf("expected the line to be valid UTF-8, got %q", line)
	}
	jsonText := strings.TrimSuffix(line, "\n")
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, []byte(jsonText)); err != nil || compacted.String() != jsonText {
		t.Errorf("expected compact JSON, got %q", jsonText)
	}
	var message struct {
		JSONRPC string            `json:"jsonrpc"`
		ID      json.RawMessage   `json:"id"`
		Method  string            `json:"method"`
		Params  map[string]string `json:"params"`
	}
	if err := json.Unmarshal([]byte(jsonText), &message); err != nil {
		t.Fatalf("expected the line to decode, got %v", err)
	}
	if message.JSONRPC != "2.0" || message.Method != "test.raw_line" || string(message.ID) != "2" {
		t.Errorf("expected jsonrpc 2.0, method test.raw_line, id 2, got %q %q %s", message.JSONRPC, message.Method, message.ID)
	}
	if message.Params["text"] != text {
		t.Errorf("expected the text to survive the trip, got %q", message.Params["text"])
	}
}

// T31 (E25): nil params are sent as {}; a nil result means the answer is discarded.
func TestCallWithNilParamsSendsEmptyObjectAndNilResultDiscards(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), sidecar.Handlers{})

	line := callRawLine(t, client, nil)
	discardErr := client.Call(context.Background(), "test.echo", map[string]int{"answer": 42}, nil)

	if !strings.Contains(line, `"params":{}`) {
		t.Errorf("expected \"params\":{} on the wire, got %q", line)
	}
	if discardErr != nil {
		t.Errorf("expected a nil result to be allowed, got %v", discardErr)
	}
}

// T29 (R06, R07, E21): a line of exactly MaxLineBytes (the JSON text without the line ending) is
// accepted in both directions; one byte more is too large.
func TestMaxLineBoundaryIsInclusive(t *testing.T) {
	t.Run("reading exactly the limit works", func(t *testing.T) {
		const readLimit = 1024
		spec := newFakeProcessSpec(t)
		spec.MaxLineBytes = readLimit
		client := startFakeSidecar(t, spec, sidecar.Handlers{})

		err := client.Call(context.Background(), "test.line_of_size", map[string]int{"size": readLimit}, nil)

		if err != nil {
			t.Errorf("expected a line of exactly %d bytes to be accepted, got %v", readLimit, err)
		}
	})

	t.Run("reading one byte more breaks the client", func(t *testing.T) {
		const readLimit = 1024
		spec := newFakeProcessSpec(t)
		spec.MaxLineBytes = readLimit
		client := startFakeSidecar(t, spec, sidecar.Handlers{})

		err := client.Call(context.Background(), "test.line_of_size", map[string]int{"size": readLimit + 1}, nil)

		var violationError *sharederrors.ErrSidecarProtocolViolation
		if !errors.As(err, &violationError) {
			t.Errorf("expected ErrSidecarProtocolViolation for %d bytes, got %v", readLimit+1, err)
		}
	})

	t.Run("writing exactly the limit works and one byte more is refused", func(t *testing.T) {
		const writeLimit = 4096
		spec := newFakeProcessSpec(t)
		spec.MaxLineBytes = writeLimit
		client := startFakeSidecar(t, spec, sidecar.Handlers{})
		envelopeSize := measureEchoEnvelopeSize(t, client, writeLimit)

		exactErr := client.Call(context.Background(), "test.echo", map[string]string{"text": strings.Repeat("x", writeLimit-envelopeSize)}, nil)
		overErr := client.Call(context.Background(), "test.echo", map[string]string{"text": strings.Repeat("x", writeLimit-envelopeSize+1)}, nil)

		if exactErr != nil {
			t.Errorf("expected a message of exactly %d bytes to be sent, got %v", writeLimit, exactErr)
		}
		var tooLargeError *sharederrors.ErrSidecarMessageTooLarge
		if !errors.As(overErr, &tooLargeError) || tooLargeError.Size != writeLimit+1 || tooLargeError.Limit != writeLimit {
			t.Errorf("expected ErrSidecarMessageTooLarge with size %d and limit %d, got %v", writeLimit+1, writeLimit, overErr)
		}
	})
}

// measureEchoEnvelopeSize learns how many bytes a test.echo request adds around its text, from
// the Size the client reports when it refuses a message that is clearly too large.
func measureEchoEnvelopeSize(t *testing.T, client sidecar.Client, limit int) int {
	t.Helper()
	textLength := limit + 100
	err := client.Call(context.Background(), "test.echo", map[string]string{"text": strings.Repeat("x", textLength)}, nil)
	var tooLargeError *sharederrors.ErrSidecarMessageTooLarge
	if !errors.As(err, &tooLargeError) {
		t.Fatalf("expected ErrSidecarMessageTooLarge to measure the envelope, got %v", err)
	}
	return tooLargeError.Size - textLength
}
