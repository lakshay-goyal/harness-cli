package sharedcommands_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// lockedBuffer is a writer a ticker goroutine and the test can use safely.
type lockedBuffer struct {
	mutex  sync.Mutex
	output string
}

func (buffer *lockedBuffer) Write(data []byte) (int, error) {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	buffer.output += string(data)
	return len(data), nil
}

func (buffer *lockedBuffer) String() string {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	return buffer.output
}

// T8: the heartbeat watcher prints after 15 silent seconds and not while waiting for the user.
func TestHeartbeatWatcherPrintsDueBeatsFromTicks(t *testing.T) {
	now := newTestClock(time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	clock := now.current
	heartbeat := shared.NewHeartbeat(clock)
	heartbeat.Start("working")
	heartbeat.NoteEvent(mustEvent(t, eventadapters.EventTypeProgress, types.ProgressData{Label: "reading pages", Done: 1, Total: 2}))
	ticks := make(chan time.Time, 4)
	output := &lockedBuffer{}
	printer := &sharedcommands.HeartbeatPrinter{Heartbeat: heartbeat, Output: output}
	stop := sharedcommands.WatchHeartbeat(context.Background(), heartbeat, ticks, printer.Print)
	defer stop()

	now.advance(14 * time.Second)
	ticks <- clock()
	// A second tick after 15 s waits until Due; give the watcher a moment to handle the first tick.
	time.Sleep(10 * time.Millisecond)
	if strings.Contains(output.String(), shared.HeartbeatPhrase) {
		t.Fatalf("expected no heartbeat at 14 s, got %q", output.String())
	}
	now.advance(time.Second)
	ticks <- clock()
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(output.String(), shared.HeartbeatPhrase) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(output.String(), "reading pages") || !strings.Contains(output.String(), "15 s") {
		t.Errorf("expected a heartbeat with the label and 15 s, got %q", output.String())
	}
}

func mustEvent(t *testing.T, eventType string, payload any) types.Event {
	t.Helper()
	event, err := eventadapters.NewEvent("run-heartbeat", eventType, payload)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

// testClock is a clock the ticker goroutine and the test can read and move safely.
type testClock struct {
	mutex sync.Mutex
	now   time.Time
}

func newTestClock(start time.Time) *testClock { return &testClock{now: start} }

func (clock *testClock) current() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}

func (clock *testClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.now = clock.now.Add(duration)
}
