package sidecar_test

import (
	"context"
	"strings"
	"testing"

	sidecar "harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// T20 (R14, E25, E48): every stderr line is logged at debug with the language, cut to 4 KiB; the last
// line without "\n" is still logged; bad UTF-8 and a large volume neither crash nor block.
func TestStderrLinesAreLoggedAtDebug(t *testing.T) {
	bufferLogger, logBuffer := newBufferLogger()
	spec := newFakeProcessSpec(t)
	spec.Logger = bufferLogger
	client := startFakeSidecar(t, spec, types.Handlers{})
	longLine := strings.Repeat("a", 10*1024)
	stderrText := "first-stderr-line\n" +
		longLine + "\n" +
		"bad-bytes-line \xff\xfe end\n" +
		`{"jsonrpc":"2.0","id":2,"result":{"from":"stderr"}}` + "\n" +
		"last-partial-line"
	volumeText := strings.Repeat(strings.Repeat("v", 99)+"\n", 2000)

	stderrErr := client.Call(context.Background(), "test.stderr", map[string]string{"text": stderrText}, nil)
	volumeErr := client.Call(context.Background(), "test.stderr", map[string]string{"text": volumeText}, nil)
	closeErr := client.Close(context.Background())
	logText := logBuffer.String()

	if stderrErr != nil || volumeErr != nil || closeErr != nil {
		t.Fatalf("expected the calls and Close to work, got %v / %v / %v", stderrErr, volumeErr, closeErr)
	}
	for _, marker := range []string{"first-stderr-line", "bad-bytes-line", `\"from\":\"stderr\"`, "last-partial-line"} {
		matchingLines := logLinesContaining(logText, marker)
		if len(matchingLines) == 0 {
			t.Errorf("expected a log line with %q, got none in:\n%s", marker, logText)
			continue
		}
		if !strings.Contains(matchingLines[0], "level=DEBUG") || !strings.Contains(matchingLines[0], sidecar.LanguageTypeScript) {
			t.Errorf("expected %q at debug with the language, got %s", marker, matchingLines[0])
		}
	}
	if !strings.Contains(logText, strings.Repeat("a", sidecar.MaxStderrLineBytes)) {
		t.Error("expected the long line to be logged, cut to 4 KiB")
	}
	if strings.Contains(logText, strings.Repeat("a", sidecar.MaxStderrLineBytes+1)) {
		t.Error("expected no logged line longer than 4 KiB")
	}
}

// T37 (D12, E49): the client never logs params or results, and a nil Logger discards without panicking.
func TestClientNeverLogsParamsOrResultsAndAcceptsNilLogger(t *testing.T) {
	t.Run("params and results stay out of the log", func(t *testing.T) {
		bufferLogger, logBuffer := newBufferLogger()
		spec := newFakeProcessSpec(t)
		spec.Logger = bufferLogger
		client := startFakeSidecar(t, spec, types.Handlers{})
		secretMarker := "params-marker-7f3a9c"

		echoErr := client.Call(context.Background(), "test.echo", map[string]string{"secret": secretMarker}, nil)
		strayErr := client.Call(context.Background(), "test.write_stdout_then_reply", map[string]string{"stdout": "npm WARN stray\n"}, nil)
		closeErr := client.Close(context.Background())

		if echoErr != nil || strayErr != nil || closeErr != nil {
			t.Fatalf("expected the calls and Close to work, got %v / %v / %v", echoErr, strayErr, closeErr)
		}
		if strings.Contains(logBuffer.String(), secretMarker) {
			t.Errorf("expected params and results never to be logged, got:\n%s", logBuffer.String())
		}
	})

	t.Run("nil logger", func(t *testing.T) {
		spec := newFakeProcessSpec(t)
		spec.Logger = nil
		client := startFakeSidecar(t, spec, types.Handlers{})

		stderrErr := client.Call(context.Background(), "test.stderr", map[string]string{"text": "to nowhere\n"}, nil)
		strayErr := client.Call(context.Background(), "test.write_stdout_then_reply", map[string]string{"stdout": "npm WARN stray\n"}, nil)

		if stderrErr != nil || strayErr != nil {
			t.Errorf("expected the calls to work with a nil logger, got %v / %v", stderrErr, strayErr)
		}
	})
}
