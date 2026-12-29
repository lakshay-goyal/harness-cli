package sidecar_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	sidecar "harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// brokenReporter is the method the core adapter uses to see that a client must be replaced.
type brokenReporter interface {
	Broken() bool
}

// requireBroken fails the test unless the client says whether it is broken, as expected.
func requireBroken(t *testing.T, client types.Client, expected bool) {
	t.Helper()
	reporter, canTell := client.(brokenReporter)
	if !canTell {
		t.Fatal("expected the client to have a Broken method")
	}
	if reporter.Broken() != expected {
		t.Errorf("expected Broken to be %t", expected)
	}
}

// RE-6 / PR-2: only a process that is gone or that broke the stream makes the client broken.
func TestBrokenIsTrueOnlyWhenNoLaterCallCanWork(t *testing.T) {
	t.Run("error answers, bad results and cancelled calls keep it healthy", func(t *testing.T) {
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
		requireBroken(t, client, false)
		cancelledContext, cancel := alreadyCancelledContext()
		defer cancel()
		var wrongShape []string

		callErrors := []error{
			client.Call(context.Background(), "test.reply_with", map[string]string{"members": `,"error":{"code":-32003,"message":"busy"}`}, nil),
			client.Call(context.Background(), "test.echo", map[string]string{"a": "b"}, &wrongShape),
			client.Call(cancelledContext, "test.echo", nil, nil),
		}

		for index, err := range callErrors {
			if err == nil {
				t.Errorf("expected call %d to fail", index+1)
			}
		}
		requireBroken(t, client, false)
	})
	t.Run("a crash", func(t *testing.T) {
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
		_ = client.Call(context.Background(), "test.crash", map[string]int{"exit_code": 3}, nil) // T21 checks the error
		requireBroken(t, client, true)
	})
	t.Run("a line over the limit", func(t *testing.T) {
		spec := newFakeProcessSpec(t)
		spec.MaxLineBytes = 4096
		client := startFakeSidecar(t, spec, types.Handlers{})
		_ = client.Call(context.Background(), "test.huge_line", map[string]int{"size": 8192}, nil) // T13 checks the error
		requireBroken(t, client, true)
	})
}

// RE-6 / PR-2: a run may still hold a dead client that another run already closed; it must learn of the crash.
func TestCrashStaysTheReasonAfterClose(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	crashError := client.Call(context.Background(), "test.crash", map[string]int{"exit_code": 3}, nil)
	closeClientAtTestEnd(t, client)

	laterError := client.Call(context.Background(), "test.echo", nil, nil)

	var crashedError *sharederrors.ErrSidecarCrashed
	if !errors.As(crashError, &crashedError) || !errors.Is(laterError, crashError) {
		t.Errorf("expected the crash error before and after Close, got %v / %v", crashError, laterError)
	}
}

// RE-6 / PR-2: a host that closed its stdout can never answer, so its calls must not wait forever.
func TestClosedStdoutFailsTheCallAndStopsTheProcess(t *testing.T) {
	pidFilePath := newPIDFilePath(t)
	spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath)
	spec.ShutdownGrace = 200 * time.Millisecond
	client := startFakeSidecar(t, spec, types.Handlers{})
	callContext, cancel := context.WithTimeout(context.Background(), processGoneTimeout)
	defer cancel()

	err := client.Call(callContext, "test.close_stdout", nil, nil)

	var crashedError *sharederrors.ErrSidecarCrashed
	if !errors.As(err, &crashedError) {
		t.Fatalf("expected ErrSidecarCrashed, got %v", err)
	}
	requireBroken(t, client, true)
	requireProcessGone(t, pidFilePath)
}

// RE-6 / PR-2: the programs a crashed host had started are stopped too, so restarts leave nothing behind.
func TestCrashAlsoStopsTheChildProcessesOfTheHost(t *testing.T) {
	childPIDFilePath := filepath.Join(t.TempDir(), "child.pid")
	client := startFakeSidecar(t, newFakeProcessSpec(t, fakeChildPIDFileEnvName+"="+childPIDFilePath, fakeQuietChildEnvName+"=1"), types.Handlers{})
	waitForPIDFile(t, childPIDFilePath)

	_ = client.Call(context.Background(), "test.crash", map[string]int{"exit_code": 3}, nil) // T21 checks the error

	requireProcessGone(t, childPIDFilePath)
}

// RE-6 / PR-2: the crash error ends with the last lines the host wrote on stderr, cleaned and without the key.
func TestCrashErrorNamesTheLastStderrLines(t *testing.T) {
	const secretKey = "the-users-own-secret-key"
	client := startFakeSidecar(t, newFakeProcessSpec(t, "ANTHROPIC_AUTH_TOKEN="+secretKey), types.Handlers{})
	stderrText := "line-too-old\n" + strings.Repeat("filler\n\n", 18) +
		"\x1b[31mReached heap limit\x1b[0m " + secretKey + "\nlast words " + strings.Repeat("w", 5000)

	err := client.Call(context.Background(), "test.crash", map[string]any{"exit_code": 134, "text": stderrText}, nil)
	laterError := client.Call(context.Background(), "test.echo", nil, nil)

	if err == nil || laterError == nil || err.Error() != laterError.Error() {
		t.Fatalf("expected the same crash error for the pending and the later call, got %v / %v", err, laterError)
	}
	message := err.Error()
	for _, expected := range []string{"exit status 134", "Reached heap limit", "last words"} {
		if !strings.Contains(message, expected) {
			t.Errorf("expected %q in the error, got %q", expected, message)
		}
	}
	for _, unexpected := range []string{"line-too-old", secretKey, "\x1b", strings.Repeat("w", 400)} {
		if strings.Contains(message, unexpected) {
			t.Errorf("expected %q not to be in the error, got %q", unexpected, message)
		}
	}
}

// nodeOutOfMemoryStderr is what Node 26 writes when its heap is full: garbage collector lines, the reason and a long
// native stack trace.
func nodeOutOfMemoryStderr(reason string) string {
	collectorLine := "[95194:0x8c380c000]      104 ms: Mark-Compact (reduce) 28.5 (30.1) -> 28.5 (30.1) MB, pooled: 0.0 MB, 5.64 / 0.00 ms (average mu = 0.006, current mu = 0.002) last resort;\n"
	text := "\n<--- Last few GCs --->\n\n" + collectorLine + collectorLine + "\n" + reason + "\n----- Native stack trace -----\n\n"
	for frame := 1; frame <= 30; frame++ {
		text += fmt.Sprintf("%2d: 0x1066261f4 v8::internal::Heap::CollectAllAvailableGarbage() [/opt/node/libnode.147.dylib]\n", frame)
	}
	return text + "31: 0x117c8774c \n32: 00007FF6A1B2C3D4 node::Start+1234\n"
}

// RE-6 / PR-2: a helper that ran out of memory says so early in the error, because research keeps only the first 200
// characters. The native stack frames help no user and are left out.
func TestCrashErrorOfNodeOutOfMemoryStartsWithTheReason(t *testing.T) {
	const reason = "FATAL ERROR: Ineffective mark-compacts near heap limit Allocation failed - JavaScript heap out of memory"
	const charactersResearchKeeps = 200
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	stderrText := nodeOutOfMemoryStderr(reason) + strings.Repeat("a later line\n", sidecar.MaxLastStderrLines+1)

	err := client.Call(context.Background(), "test.crash", map[string]any{"text": stderrText, "kill_by_signal": true}, nil)

	if err == nil {
		t.Fatal("expected the crash error")
	}
	message := err.Error()
	if len(message) < charactersResearchKeeps || !strings.Contains(message[:charactersResearchKeeps], reason) {
		t.Errorf("expected the reason in the first %d characters, got %q", charactersResearchKeeps, message)
	}
	for _, unexpected := range []string{"v8::", "node::", "0x", "Mark-Compact", "stack trace"} {
		if strings.Contains(message, unexpected) {
			t.Errorf("expected %q not to be in the error, got %q", unexpected, message)
		}
	}
}

// RE-6 / PR-2: a host that dies while it starts says why.
func TestFailedStartNamesTheLastStderrLine(t *testing.T) {
	spec := newFakeProcessSpec(t, fakeBeforeHelloEnvName+"="+fakeExitOneBeforeHello, fakeStartStderrEnvName+"=Node >= 22.18.0 is required")

	_, err := sidecar.Start(context.Background(), spec, types.Handlers{})

	if err == nil || !strings.Contains(err.Error(), "Node >= 22.18.0 is required") || !strings.Contains(err.Error(), "exit status 1") {
		t.Errorf("expected the exit status and the last stderr line, got %v", err)
	}
}
