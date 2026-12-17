package shared_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// S01-074: framework_check is a valid event type. The list of valid types names it once (the closed list of events
// grows by exactly this type in slice 5), and the real event log saves such an event and reads it back unchanged.
func TestTheEventLogSavesAFrameworkCheckEvent(t *testing.T) {
	if eventadapters.EventTypeFrameworkCheck != "framework_check" {
		t.Errorf("EventTypeFrameworkCheck = %q, want framework_check", eventadapters.EventTypeFrameworkCheck)
	}
	if count := countOf(eventadapters.EventTypes, "framework_check"); count != 1 {
		t.Errorf("EventTypes lists framework_check %d times, want once", count)
	}
	fileStore := storage.NewMemoryFileStore()
	service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
	checked := types.FrameworkCheckData{Stage: "build", Moment: "end", Expected: "crewai", Found: "python", Source: "exports/crewai", Result: "mismatch"}
	event, err := eventadapters.NewEvent(testRunID, eventadapters.EventTypeFrameworkCheck, checked)
	if err != nil {
		t.Fatal(err)
	}

	if err := service.Emit(event); err != nil {
		t.Fatalf("the event log refused a framework_check event: %v", err)
	}

	saved, err := service.ListEvents(testRunID)
	if err != nil || len(saved) != 1 {
		t.Fatalf("events = %v (%v), want the one that was saved", saved, err)
	}
	var back types.FrameworkCheckData
	if err := json.Unmarshal(saved[0].Data, &back); err != nil || back != checked {
		t.Errorf("saved data = %+v (%v), want %+v", back, err, checked)
	}
}

// countOf counts how often a text is in the list.
func countOf(list []string, text string) int {
	count := 0
	for _, entry := range list {
		if entry == text {
			count++
		}
	}
	return count
}
