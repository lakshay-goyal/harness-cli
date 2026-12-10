package coreadapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
)

// Test helpers copied from the scriptedadapters package tests, because a test can only use helpers of its own package.

// assertAborted checks a cancelled run returned stop reason aborted and the context's error.
func assertAborted(t *testing.T, result coreadapters.AgentRunResult, err error) {
	t.Helper()
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
	if result.StopReason != coreadapters.StopReasonAborted {
		t.Errorf("expected stop reason aborted, got %q", result.StopReason)
	}
}

// testModel is the model every scripted request asks for.
const testModel = "claude-opus-5-5"

// compactJSON removes the spaces from raw JSON so two encodings can be compared.
func compactJSON(t *testing.T, rawJSON []byte) string {
	t.Helper()
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, rawJSON); err != nil {
		t.Fatalf("could not compact %s: %v", rawJSON, err)
	}
	return compacted.String()
}

// eventTypesOf lists the types of the events in order.
func eventTypesOf(events []eventadapters.Event) []string {
	eventTypes := []string{}
	for _, event := range events {
		eventTypes = append(eventTypes, event.Type)
	}
	return eventTypes
}

// decodeEventData decodes an event's data into a payload struct.
func decodeEventData(t *testing.T, event eventadapters.Event, payload any) {
	t.Helper()
	if err := json.Unmarshal(event.Data, payload); err != nil {
		t.Fatalf("could not decode %s data %s: %v", event.Type, event.Data, err)
	}
}

// assertEventTypes checks the sink got exactly these event types in this order.
func assertEventTypes(t *testing.T, events []eventadapters.Event, expectedTypes []string) {
	t.Helper()
	actualTypes := eventTypesOf(events)
	if strings.Join(actualTypes, ",") != strings.Join(expectedTypes, ",") {
		t.Errorf("expected events %v, got %v", expectedTypes, actualTypes)
	}
}
