package eventtexts_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T7, m1: the screen's listener sees the cut text made from the cleaned full text, never a half secret across the cut.
func TestTheListenerSeesTheCleanedCutTextNotAPartialSecret(t *testing.T) {
	fileStore := newRecordingStore()
	inner := newService(fileStore, testutil.ReplacingEventRedactor{Secret: secret})
	observed := shared.NewObservedEventLogService(inner, testutil.ReplacingEventRedactor{Secret: secret})
	var heard types.Event
	observed.SetListener(func(event types.Event) { heard = event })
	fullText := strings.Repeat("x", cutCharacters-5) + secret + strings.Repeat("y", 500)

	if err := observed.Emit(longEvent(t, eventadapters.EventTypeAssistantText, cutOf(fullText), fullText)); err != nil {
		t.Fatal(err)
	}

	var heardData map[string]any
	if err := json.Unmarshal(heard.Data, &heardData); err != nil {
		t.Fatalf("bad listener data %s: %v", heard.Data, err)
	}
	heardText, _ := heardData["text"].(string)
	if strings.Contains(heardText, "sk-te") || strings.Contains(heardText, secret) {
		t.Errorf("listener text leaked part of the secret: %q", heardText)
	}
	stored := storedEvents(t, fileStore)[0]
	if heardText != stored["text"] {
		t.Errorf("expected the listener text %q to equal the stored cut text %q", heardText, stored["text"])
	}
	if strings.Contains(string(heard.Data), "sk-te") {
		t.Errorf("listener data leaked a partial secret: %s", heard.Data)
	}
	if _, found := heardData["full_text"]; found {
		t.Error("expected no full_text in the listener data")
	}
}
