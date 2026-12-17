package sharedcommands_test

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

type silentEventLog struct{}

func (silentEventLog) Emit(types.Event) error                   { return nil }
func (silentEventLog) AppendEvent(types.Event) error            { return nil }
func (silentEventLog) FindOpenPhases() []types.OpenPhase        { return nil }
func (silentEventLog) ListEvents(string) ([]types.Event, error) { return nil, nil }
func (silentEventLog) FindSession(string) (*types.SessionRecord, error) {
	return nil, nil
}

// T8: a long internal command gets a heartbeat after 15 silent seconds, with the label of its last event.
func TestCommandHeartbeatPrintsAfterFifteenSilentSeconds(t *testing.T) {
	clock := newTestClock(time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	clockFunc := clock.current
	observer := shared.NewObservedEventLogService(silentEventLog{}, shared.NewPassThroughEventRedactor())
	output := &lockedBuffer{}

	_, stop := sharedcommands.StartCommandHeartbeat(context.Background(), clockFunc, observer, output)
	defer stop()
	progress, err := eventadapters.NewEvent("run-1", eventadapters.EventTypeProgress,
		types.ProgressData{Label: "verify layers", Done: 1, Total: 5})
	if err != nil {
		t.Fatal(err)
	}
	if err := observer.Emit(progress); err != nil {
		t.Fatal(err)
	}
	clock.advance(15 * time.Second)
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(output.String(), shared.HeartbeatPhrase) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(output.String(), "verify layers") || !strings.Contains(output.String(), "15 s") {
		t.Errorf("expected a heartbeat with the label and 15 s, got %q", output.String())
	}
}

// notifyingHeartbeatWriter tells the test when the prompter wrote its question.
type notifyingHeartbeatWriter struct {
	mutex   sync.Mutex
	output  string
	written chan struct{}
}

func (writer *notifyingHeartbeatWriter) Write(data []byte) (int, error) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	writer.output += string(data)
	select {
	case writer.written <- struct{}{}:
	default:
	}
	return len(data), nil
}

func (writer *notifyingHeartbeatWriter) String() string {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.output
}

// M1: a terminal prompt pauses the command heartbeat until the person answered.
func TestTerminalPrompterPausesTheCommandHeartbeat(t *testing.T) {
	clock := newTestClock(time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	clockFunc := clock.current
	observer := shared.NewObservedEventLogService(silentEventLog{}, shared.NewPassThroughEventRedactor())
	output := &notifyingHeartbeatWriter{written: make(chan struct{}, 1)}
	ctx, stop := sharedcommands.StartCommandHeartbeat(context.Background(), clockFunc, observer, output)
	defer stop()

	readEnd, writeEnd := io.Pipe()
	defer readEnd.Close()
	prompter := sharedcommands.NewTerminalPrompterWithContext(ctx, readEnd, output)
	done := make(chan error, 1)
	go func() {
		_, err := prompter.Ask(sharedmodels.Question{ID: "name", Text: "Name?", Kind: sharedmodels.QuestionKindFreeText})
		done <- err
	}()
	select {
	case <-output.written:
	case <-time.After(2 * time.Second):
		t.Fatal("expected the prompt to be written")
	}
	clock.advance(20 * time.Second)
	time.Sleep(1300 * time.Millisecond)
	if strings.Contains(output.String(), shared.HeartbeatPhrase) {
		t.Fatalf("expected no heartbeat while the prompt waits, got %q", output.String())
	}
	if _, err := writeEnd.Write([]byte("Alice\n")); err != nil {
		t.Fatal(err)
	}
	_ = writeEnd.Close()
	if err := <-done; err != nil {
		t.Fatalf("expected the question to be answered, got %v", err)
	}
	clock.advance(15 * time.Second)
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(output.String(), shared.HeartbeatPhrase) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(output.String(), "15 s") {
		t.Errorf("expected a heartbeat after the answer, got %q", output.String())
	}
}
