package eventtexts_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// T7: a sidecar whose text is above the limit sends text_too_long without full_text; the marker stays in the log.
func TestATooLongMarkerFromTheSidecarIsKeptWithoutFullText(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())
	data, err := json.Marshal(map[string]any{"text": "cut…[truncated]", "text_too_long": true})
	if err != nil {
		t.Fatal(err)
	}

	emit(t, service, types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText, Data: data})

	stored := storedEvents(t, fileStore)[0]
	if tooLong, _ := stored["text_too_long"].(bool); stored["text"] != "cut…[truncated]" || !tooLong {
		t.Errorf("expected the cut text and text_too_long: true, got %v", stored)
	}
	if _, found := stored["text_hash"]; found {
		t.Error("expected no text_hash")
	}
	if files := textFiles(t, fileStore); len(files) != 0 {
		t.Errorf("expected no file, got %v", files)
	}
}
