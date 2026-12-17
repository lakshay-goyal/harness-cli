package sharedcommands_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/cli/sharedcommands"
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

	stop := sharedcommands.StartCommandHeartbeat(context.Background(), clockFunc, observer, output)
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
