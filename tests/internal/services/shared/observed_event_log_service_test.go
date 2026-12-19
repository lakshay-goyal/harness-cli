package shared_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
)

// recordingEventLog keeps the events written to it and fails every write with writeError.
type recordingEventLog struct {
	written    []types.Event
	writeError error
}

func (log *recordingEventLog) Emit(event types.Event) error {
	log.written = append(log.written, event)
	return log.writeError
}

func (log *recordingEventLog) ListEvents(string) ([]types.Event, error) {
	return log.written, nil
}

func (log *recordingEventLog) FindOpenPhases() []types.OpenPhase { return nil }

func (log *recordingEventLog) AppendEvent(types.Event) error { return nil }

func (log *recordingEventLog) FindSession(string) (*types.SessionRecord, error) {
	return nil, nil
}

func TestObservedEventLogWritesThenTellsTheListener(t *testing.T) {
	inner := &recordingEventLog{}
	observed := shared.NewObservedEventLogService(inner, shared.NewPassThroughEventRedactor())
	var heard []string
	observed.SetListener(func(event types.Event) { heard = append(heard, event.Type) })

	err := observed.Emit(types.Event{Type: eventadapters.EventTypeToolCall})

	if err != nil || len(inner.written) != 1 || len(heard) != 1 || heard[0] != eventadapters.EventTypeToolCall {
		t.Fatalf("err = %v, written = %d, heard = %v", err, len(inner.written), heard)
	}
}

func TestObservedEventLogStillTellsTheListenerWhenTheWriteFails(t *testing.T) {
	writeError := errors.New("disk full")
	observed := shared.NewObservedEventLogService(&recordingEventLog{writeError: writeError}, shared.NewPassThroughEventRedactor())
	heard := 0
	observed.SetListener(func(types.Event) { heard++ })

	err := observed.Emit(types.Event{Type: eventadapters.EventTypeError})

	if !errors.Is(err, writeError) || heard != 1 {
		t.Fatalf("err = %v, heard = %d; want the write error and the listener told", err, heard)
	}
}

func TestObservedEventLogWithoutAListenerOnlyWrites(t *testing.T) {
	inner := &recordingEventLog{}
	observed := shared.NewObservedEventLogService(inner, shared.NewPassThroughEventRedactor())
	observed.SetListener(func(types.Event) { t.Fatal("the removed listener was called") })
	observed.SetListener(nil)

	err := observed.Emit(types.Event{Type: eventadapters.EventTypeToolCall})

	if err != nil || len(inner.written) != 1 {
		t.Fatalf("err = %v, written = %d", err, len(inner.written))
	}
}

// keyRedactor replaces one fake key, the way the secret scanner replaces real ones.
type keyRedactor struct{}

func (keyRedactor) RedactText(text string) string {
	return strings.ReplaceAll(text, "sk-or-v1-leak", "[REDACTED]")
}

func TestObservedEventLogGivesTheListenerRedactedData(t *testing.T) {
	observed := shared.NewObservedEventLogService(&recordingEventLog{}, keyRedactor{})
	var heard types.Event
	observed.SetListener(func(event types.Event) { heard = event })

	err := observed.Emit(types.Event{Type: eventadapters.EventTypeToolCall, Data: json.RawMessage(`{"input":"curl -H 'Authorization: sk-or-v1-leak'"}`)})

	if err != nil || strings.Contains(string(heard.Data), "sk-or-v1-leak") || !strings.Contains(string(heard.Data), "[REDACTED]") {
		t.Fatalf("err = %v, listener data = %s; want the key redacted", err, heard.Data)
	}
}

func TestAddListenerKeepsTheExistingListener(t *testing.T) {
	inner := &recordingEventLog{}
	observed := shared.NewObservedEventLogService(inner, shared.NewPassThroughEventRedactor())
	first, second := 0, 0
	observed.SetListener(func(types.Event) { first++ })
	remove := observed.AddListener(func(types.Event) { second++ })
	if err := observed.Emit(types.Event{Type: eventadapters.EventTypeRunStarted}); err != nil {
		t.Fatal(err)
	}
	if first != 1 || second != 1 {
		t.Fatalf("expected both listeners to run once, got %d and %d", first, second)
	}
	remove()
	if err := observed.Emit(types.Event{Type: eventadapters.EventTypeRunStarted}); err != nil {
		t.Fatal(err)
	}
	if first != 2 || second != 1 {
		t.Fatalf("expected only the first listener after remove, got %d and %d", first, second)
	}
}
