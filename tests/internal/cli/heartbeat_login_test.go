package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/app"
	cli "harness_cli/internal/cli"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// loginHeartbeatClock is a clock the test and the heartbeat goroutine can read safely.
type loginHeartbeatClock struct {
	mutex sync.Mutex
	now   time.Time
}

func (clock *loginHeartbeatClock) current() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}

func (clock *loginHeartbeatClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.now = clock.now.Add(duration)
}

// loginHeartbeatWriter records output while another goroutine runs the command.
type loginHeartbeatWriter struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

func (writer *loginHeartbeatWriter) Write(data []byte) (int, error) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.buffer.Write(data)
}

func (writer *loginHeartbeatWriter) String() string {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.buffer.String()
}

// M1: forge login waits for the user, so no heartbeat is printed while its prompt blocks.
func TestLoginDoesNotPrintAHeartbeatWhileWaitingForInput(t *testing.T) {
	clock := &loginHeartbeatClock{now: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	workingDirectory := t.TempDir()
	application, err := app.NewApplication(types.Config{ProjectDirectory: workingDirectory,
		ForgeDirectory: filepath.Join(workingDirectory, ".forge")}, storage.NewMemoryFileStore(),
		storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, clock.current)
	if err != nil {
		t.Fatalf("could not build the app: %v", err)
	}
	readEnd, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	originalStdin := os.Stdin
	os.Stdin = readEnd
	t.Cleanup(func() {
		os.Stdin = originalStdin
		_ = readEnd.Close()
		_ = writeEnd.Close()
	})
	standardOutput, errorOutput := &loginHeartbeatWriter{}, &loginHeartbeatWriter{}
	done := make(chan int, 1)
	go func() {
		done <- cli.RunWithApp(application, []string{"login"}, standardOutput, errorOutput)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(standardOutput.String(), sharedcommands.LoginPrompt) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(standardOutput.String(), sharedcommands.LoginPrompt) {
		t.Fatalf("expected the login prompt, got %q", standardOutput.String())
	}
	clock.advance(20 * time.Second)
	time.Sleep(1300 * time.Millisecond) // let the one-second heartbeat ticker ask
	_ = writeEnd.Close()                // end the input, so the blank key returns at once
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("expected forge login to return after stdin closed")
	}
	if strings.Contains(errorOutput.String(), shared.HeartbeatPhrase) {
		t.Errorf("expected no heartbeat while login waits for input, got stderr %q", errorOutput.String())
	}
}
