package coreadapters_test

import (
	"context"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
)

// A retry runs on the host under its own run id, but its events are saved under the first try's run id: the host
// events (matched by the host's run id), Forge's own run_started and the closing events.
func TestSidecarCoreAdapterSavesEventsUnderEventRunID(t *testing.T) {
	fixture := newSidecarCoreFixture()
	hostRunID := sidecarCoreTestRunID + "-retry-smaller"
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{
			sidecarCoreNotifyStep(hostRunID, "tool_call", `{"tool_use_id":"t1","tool_name":"WebFetch","input":{}}`),
		},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	request := sidecarCoreRequestWithID(hostRunID)
	request.EventRunID = sidecarCoreTestRunID
	sink := &sidecarCoreRecordingSink{}

	if _, err := fixture.adapter.Run(context.Background(), request, sink); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	events := sink.recordedEvents()
	wantTypes := map[string]bool{eventadapters.EventTypeRunStarted: false, eventadapters.EventTypeToolCall: false, eventadapters.EventTypeRunFinished: false}
	for _, event := range events {
		if event.RunID != sidecarCoreTestRunID {
			t.Errorf("event %s saved under %q, want the event run id %q", event.Type, event.RunID, sidecarCoreTestRunID)
		}
		if _, wanted := wantTypes[event.Type]; wanted {
			wantTypes[event.Type] = true
		}
	}
	for eventType, seen := range wantTypes {
		if !seen {
			t.Errorf("no %s event was saved under the event run id", eventType)
		}
	}
}

// A blank EventRunID keeps events under the request's own run id, and the host run id is still the one that is matched.
func TestSidecarCoreAdapterBlankEventRunIDKeepsEventsUnderRunID(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps:      []sidecarCoreFakeStep{sidecarCoreNotifyStep(sidecarCoreTestRunID, "tool_call", `{"tool_use_id":"t1","tool_name":"WebFetch","input":{}}`)},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{}

	if _, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	for _, event := range sink.recordedEvents() {
		if event.RunID != sidecarCoreTestRunID {
			t.Errorf("event %s saved under %q, want %q", event.Type, event.RunID, sidecarCoreTestRunID)
		}
	}
}
