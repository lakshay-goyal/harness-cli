package eventtexts_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// R-1: a key escaped in the JSON such as "think\u0069ng" is still thinking text and must not be saved.
func TestAnEscapedThinkingKeyIsRemoved(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())

	emit(t, service, types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText,
		Data: json.RawMessage(`{"text":"answer","think\u0069ng":"PRIVATE-THOUGHT"}`)})

	eventLine, err := fileStore.ReadFile("runs/" + runID + "/events.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(eventLine), "PRIVATE-THOUGHT") {
		t.Errorf("expected the escaped thinking key to be removed, got %s", eventLine)
	}
	data := storedEvents(t, fileStore)[0]
	if _, found := data["thinking"]; found {
		t.Errorf("expected no thinking key, got %v", data)
	}
	if data["text"] != "answer" {
		t.Errorf("expected the text to stay, got %v", data["text"])
	}
}

// R-1: an ordinary text that only mentions reasoning keeps its data bytes, including number formatting.
func TestAnOrdinaryTextMentioningReasoningIsNotMarshalledAgain(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())

	emit(t, service, types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText,
		Data: json.RawMessage(`{"text":"reasoning","n":1.0}`)})

	data := storedEvents(t, fileStore)[0]
	if data["text"] != "reasoning" || data["n"] != 1.0 {
		t.Errorf("expected the text and number 1.0, got %v", data)
	}
	raw := string(storedEventsRawData(t, fileStore)[0])
	if !strings.Contains(raw, `"n":1.0`) {
		t.Errorf("expected the original number formatting to stay, got %s", raw)
	}
}

func storedEventsRawData(t *testing.T, fileStore types.FileStore) []json.RawMessage {
	t.Helper()
	content, err := fileStore.ReadFile("runs/" + runID + "/events.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	rawData := []json.RawMessage{}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		var event types.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		rawData = append(rawData, event.Data)
	}
	return rawData
}

// R-2: full_text: null is not a string and must not overwrite text or save an empty file.
func TestNullFullTextDoesNotOverwriteTextOrSaveAFile(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())

	emit(t, service, types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText,
		Data: json.RawMessage(`{"text":"real cut…[truncated]","full_text":null}`)})

	data := storedEvents(t, fileStore)[0]
	if data["text"] != "real cut…[truncated]" {
		t.Errorf("expected the original text to stay, got %v", data["text"])
	}
	if _, found := data["full_text"]; found {
		t.Errorf("expected full_text to be stripped, got %v", data)
	}
	if _, found := data["text_hash"]; found {
		t.Errorf("expected no text_hash, got %v", data)
	}
	if files := textFiles(t, fileStore); len(files) != 0 {
		t.Errorf("expected no text file, got %v", files)
	}
}

// R-2: the listener also leaves text alone for full_text: null.
func TestTheListenerLeavesTextAloneForNullFullText(t *testing.T) {
	fileStore := newRecordingStore()
	inner := newService(fileStore, shared.NewPassThroughEventRedactor())
	observed := shared.NewObservedEventLogService(inner, shared.NewPassThroughEventRedactor())
	var heard types.Event
	observed.SetListener(func(event types.Event) { heard = event })

	if err := observed.Emit(types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText,
		Data: json.RawMessage(`{"text":"keep me","full_text":null}`)}); err != nil {
		t.Fatal(err)
	}

	var heardData map[string]any
	if err := json.Unmarshal(heard.Data, &heardData); err != nil {
		t.Fatal(err)
	}
	if heardData["text"] != "keep me" {
		t.Errorf("expected the listener text to stay, got %v", heardData["text"])
	}
	if _, found := heardData["full_text"]; found {
		t.Errorf("expected no full_text in listener data, got %v", heardData)
	}
}
