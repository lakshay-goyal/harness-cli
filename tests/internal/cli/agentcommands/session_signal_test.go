//go:build unix

package agentcommands_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"
)

// signalRuns is how often the screen is stopped by a signal. The two handlers only blocked each other in about one of
// four runs, so one run proves nothing.
const signalRuns = 40

// A SIGTERM ends the screen every time: only the command's context listens for signals (TU-9).
func TestSIGTERMAlwaysEndsTheScreen(t *testing.T) {
	// Without this the signal would kill the test process between two runs.
	received := make(chan os.Signal, signalRuns)
	signal.Notify(received, syscall.SIGTERM)
	defer signal.Stop(received)

	for run := 1; run <= signalRuns; run++ {
		if !screenEndsAfterSIGTERM(t) {
			t.Fatalf("run %d: the screen still runs 2 seconds after SIGTERM", run)
		}
	}
}

// screenEndsAfterSIGTERM starts the screen on a pipe, sends this process a SIGTERM and reports whether the screen ended.
func screenEndsAfterSIGTERM(t *testing.T) bool {
	t.Helper()
	// An in-memory pipe, not os.Pipe: a stopped Bubble Tea closes a file while its own read loop still uses it, which
	// the race detector reports.
	input, inputWriter := io.Pipe()
	defer func() { _ = inputWriter.Close() }()
	signalContext, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stopSignals()
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	program := agentcommands.NewSessionProgram(signalContext, model, input, &bytes.Buffer{})
	screenEnded := make(chan struct{})
	go func() {
		defer close(screenEnded)
		_, _ = program.Run() // a stopped program returns "killed"; the test only asks whether it returns
	}()
	program.Send(types.SubEventMessage{}) // returns once the program reads its messages

	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case <-screenEnded:
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}
