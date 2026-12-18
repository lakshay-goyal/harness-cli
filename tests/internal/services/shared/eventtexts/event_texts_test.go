package eventtexts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"sync"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Feature 012, slice 2b, row T7 (S08-027, S08-028, S08-075). This package lives on its own because it needs names that
// do not exist yet:
//   - shared.NewEventLogService takes a types.EventTextRepository before the logger
//   - sharedrepositories.NewEventTextRepository and types.EventTextRepository (SaveEventText)
//   - shared.MaxFullTextBytes: the largest full text Forge saves
// The sidecar sends the full text as "full_text" in the data of an assistant_text or tool_result event, next to the
// cut "text". The event log removes the secrets, saves the full text, and stores "text_hash" instead of "full_text".

const (
	runID          = "run-texts"
	secret         = "sk-test-123"
	cutSuffix      = "…[truncated]"
	cutCharacters  = 8192
	textsFolderFmt = "runs/" + runID + "/texts"
)

// recordingStore is a memory store that remembers every path written to it and can fail writes under texts/.
type recordingStore struct {
	*storage.MemoryFileStore
	mutex          sync.Mutex
	writtenPaths   []string
	failTextWrites bool
}

func newRecordingStore() *recordingStore {
	return &recordingStore{MemoryFileStore: storage.NewMemoryFileStore()}
}

func (store *recordingStore) WriteFile(relativePath string, data []byte) error {
	store.mutex.Lock()
	store.writtenPaths = append(store.writtenPaths, relativePath)
	store.mutex.Unlock()
	if store.failTextWrites && strings.Contains(relativePath, "texts") {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// newService builds the real event log service with the text repository on the store.
func newService(fileStore types.FileStore, redactor types.EventRedactor) types.EventLogService {
	return shared.NewEventLogService(
		sharedrepositories.NewEventRepository(fileStore),
		sharedrepositories.NewSessionRepository(fileStore),
		&testutil.RecordingBuildCostRecorder{},
		redactor,
		sharedrepositories.NewEventTextRepository(fileStore),
		testutil.DiscardLogger(),
		testutil.FixedClock(),
	)
}

// longEvent builds an assistant_text event the way a sidecar sends it: the cut text and the full text.
func longEvent(t *testing.T, eventType string, cutText string, fullText string) types.Event {
	t.Helper()
	data, err := json.Marshal(map[string]any{"text": cutText, "full_text": fullText})
	if err != nil {
		t.Fatal(err)
	}
	return types.Event{RunID: runID, Type: eventType, Data: data}
}

// cutOf is what a sidecar sends as the cut text of a full text.
func cutOf(fullText string) string {
	return fullText[:cutCharacters] + cutSuffix
}

// storedEvents returns the data of every line of the event log.
func storedEvents(t *testing.T, fileStore types.FileStore) []map[string]any {
	t.Helper()
	content, err := fileStore.ReadFile("runs/" + runID + "/events.jsonl")
	if err != nil {
		t.Fatalf("expected an event log, got %v", err)
	}
	dataOfEvents := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		var event types.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
		decoded := map[string]any{}
		if err := json.Unmarshal(event.Data, &decoded); err != nil {
			t.Fatalf("bad data %s: %v", event.Data, err)
		}
		dataOfEvents = append(dataOfEvents, decoded)
	}
	return dataOfEvents
}

// textFiles returns the paths of the saved full texts of the run.
func textFiles(t *testing.T, fileStore types.FileStore) []string {
	t.Helper()
	paths, err := fileStore.ListFiles(textsFolderFmt)
	if err != nil {
		t.Fatalf("could not list the texts folder: %v", err)
	}
	return paths
}

func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func emit(t *testing.T, service types.EventLogService, event types.Event) {
	t.Helper()
	if err := service.Emit(event); err != nil {
		t.Fatalf("expected the event to be stored, got %v", err)
	}
}

// T7: a long text keeps its cut text in the event, gets a hash that fits the saved text, and the full text is saved once.
func TestLongTextIsSavedInFullAndTheEventKeepsTheCutAndAHash(t *testing.T) {
	for _, eventType := range []string{eventadapters.EventTypeAssistantText, eventadapters.EventTypeToolResult} {
		t.Run(eventType, func(t *testing.T) {
			fileStore := newRecordingStore()
			service := newService(fileStore, shared.NewPassThroughEventRedactor())
			fullText := strings.Repeat("word ", 5000)

			emit(t, service, longEvent(t, eventType, cutOf(fullText), fullText))

			data := storedEvents(t, fileStore)[0]
			if data["text"] != cutOf(fullText) {
				t.Errorf("expected the cut text to stay in the event, got %d characters", len(data["text"].(string)))
			}
			if _, found := data["full_text"]; found {
				t.Error("expected the full text to leave the event line")
			}
			if data["text_hash"] != hashOf(fullText) {
				t.Errorf("expected text_hash %s (SHA-256 in hex of the saved text), got %v", hashOf(fullText), data["text_hash"])
			}
			saved, err := fileStore.ReadFile(textsFolderFmt + "/" + hashOf(fullText) + ".txt")
			if err != nil || string(saved) != fullText {
				t.Errorf("expected the full text in %s/<hash>.txt, got %d bytes and error %v", textsFolderFmt, len(saved), err)
			}
		})
	}
}

// T7: the same text twice gives one file and two events with the same hash.
func TestTheSameLongTextTwiceGivesOneFile(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())
	fullText := strings.Repeat("same ", 5000)

	emit(t, service, longEvent(t, eventadapters.EventTypeAssistantText, cutOf(fullText), fullText))
	emit(t, service, longEvent(t, eventadapters.EventTypeAssistantText, cutOf(fullText), fullText))

	if files := textFiles(t, fileStore); len(files) != 1 {
		t.Errorf("expected one file, got %v", files)
	}
	events := storedEvents(t, fileStore)
	if len(events) != 2 || events[0]["text_hash"] != events[1]["text_hash"] || events[0]["text_hash"] == nil {
		t.Errorf("expected two events with the same hash, got %v", events)
	}
}

// T7: a text that is not cut gives no file and no hash.
func TestAShortTextGivesNoFileAndNoHash(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())

	emit(t, service, types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText, Data: json.RawMessage(`{"text":"short answer"}`)})

	if _, found := storedEvents(t, fileStore)[0]["text_hash"]; found {
		t.Error("expected no text_hash on a text that is not cut")
	}
	if files := textFiles(t, fileStore); len(files) != 0 {
		t.Errorf("expected no file, got %v", files)
	}
}

// T7 (S08-028, S08-075): a secret is in neither the event nor the file, also when it lies across the place of the cut.
func TestASecretIsInNeitherTheEventNorTheFileAlsoAcrossTheCut(t *testing.T) {
	testCases := []struct {
		name      string
		fullText  string
		fragments []string // pieces of the secret that must not stay anywhere
	}{
		{name: "in the cut part", fullText: "start " + secret + " " + strings.Repeat("x", 9000), fragments: []string{secret}},
		{name: "after the cut", fullText: strings.Repeat("x", 9000) + secret, fragments: []string{secret}},
		// The secret starts 5 characters before the cut, so the cut text a sidecar sends holds only "sk-te".
		{name: "across the cut", fullText: strings.Repeat("x", cutCharacters-5) + secret + strings.Repeat("y", 500), fragments: []string{secret, "sk-te"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newRecordingStore()
			service := newService(fileStore, testutil.ReplacingEventRedactor{Secret: secret})

			emit(t, service, longEvent(t, eventadapters.EventTypeAssistantText, cutOf(testCase.fullText), testCase.fullText))

			eventLine, err := fileStore.ReadFile("runs/" + runID + "/events.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			files := textFiles(t, fileStore)
			if len(files) != 1 {
				t.Fatalf("expected one file, got %v", files)
			}
			fileContent, err := fileStore.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, fragment := range testCase.fragments {
				if strings.Contains(string(eventLine), fragment) {
					t.Errorf("expected %q to be absent from the event line", fragment)
				}
				if strings.Contains(string(fileContent), fragment) {
					t.Errorf("expected %q to be absent from the file", fragment)
				}
			}
			cleanedText := strings.ReplaceAll(testCase.fullText, secret, "[REDACTED]")
			if string(fileContent) != cleanedText {
				t.Errorf("expected the file to hold the cleaned full text")
			}
			if storedEvents(t, fileStore)[0]["text_hash"] != hashOf(cleanedText) {
				t.Errorf("expected the hash to fit the cleaned text, not the text with the secret")
			}
		})
	}
}

// T7: the cut text of the event is made from the cleaned text, so it still ends in the suffix and is not longer than before.
func TestTheCutTextOfTheEventStillEndsInTheSuffixAfterTheSecretWasRemoved(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, testutil.ReplacingEventRedactor{Secret: secret})
	fullText := strings.Repeat("x", cutCharacters-5) + secret + strings.Repeat("y", 500)

	emit(t, service, longEvent(t, eventadapters.EventTypeAssistantText, cutOf(fullText), fullText))

	cutText, _ := storedEvents(t, fileStore)[0]["text"].(string)
	if !strings.HasSuffix(cutText, cutSuffix) || len([]rune(cutText)) > cutCharacters+len([]rune(cutSuffix)) {
		t.Errorf("expected the cut text to end in %q and keep its length limit, got %d characters", cutSuffix, len([]rune(cutText)))
	}
}

// T7: thinking text is in neither the event nor a file. A thinking field of the data never reaches either of them.
func TestThinkingTextIsInNeitherTheEventNorTheFile(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())
	fullText := strings.Repeat("answer ", 3000)
	data, marshalError := json.Marshal(map[string]any{"text": cutOf(fullText), "full_text": fullText, "thinking": "PRIVATE-THOUGHT", "thinking_text": "PRIVATE-THOUGHT"})
	if marshalError != nil {
		t.Fatal(marshalError)
	}

	emit(t, service, types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText, Data: data})

	eventLine, _ := fileStore.ReadFile("runs/" + runID + "/events.jsonl")
	if strings.Contains(string(eventLine), "PRIVATE-THOUGHT") {
		t.Error("expected the thinking text to stay out of the event line")
	}
	for _, path := range textFiles(t, fileStore) {
		content, _ := fileStore.ReadFile(path)
		if strings.Contains(string(content), "PRIVATE-THOUGHT") {
			t.Error("expected the thinking text to stay out of the file")
		}
	}
}

// T7: a failed write of the text does not stop the run, and the event is saved with its cut text.
func TestAFailedWriteOfTheTextDoesNotStopTheRun(t *testing.T) {
	fileStore := newRecordingStore()
	fileStore.failTextWrites = true
	service := newService(fileStore, shared.NewPassThroughEventRedactor())
	fullText := strings.Repeat("word ", 5000)

	err := service.Emit(longEvent(t, eventadapters.EventTypeAssistantText, cutOf(fullText), fullText))

	if err != nil {
		t.Fatalf("expected no error, the text is only a copy, got %v", err)
	}
	data := storedEvents(t, fileStore)[0]
	if data["text"] != cutOf(fullText) {
		t.Errorf("expected the cut text in the saved event, got %v", data["text"])
	}
	if _, found := data["full_text"]; found {
		t.Error("expected the full text to stay out of the event line")
	}
}

// T7: a text above the limit is not saved. Forge says that it was too long and keeps the cut text.
func TestATextAboveTheLimitIsNotSavedAndTheEventSaysItWasTooLong(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())
	fullText := strings.Repeat("a", shared.MaxFullTextBytes+1)

	emit(t, service, longEvent(t, eventadapters.EventTypeAssistantText, cutOf(fullText), fullText))

	data := storedEvents(t, fileStore)[0]
	if tooLong, _ := data["text_too_long"].(bool); !tooLong {
		t.Errorf("expected text_too_long: true in the data, got %v", data)
	}
	if data["text"] != cutOf(fullText) {
		t.Error("expected the cut text to stay")
	}
	if _, found := data["text_hash"]; found {
		t.Error("expected no hash for a text that was not saved")
	}
	if _, found := data["truncated"]; found {
		t.Errorf("expected the cut text, not the marker of a data cap, got %v", data)
	}
	if files := textFiles(t, fileStore); len(files) != 0 {
		t.Errorf("expected no file, got %v", files)
	}
}

// T7: a text of exactly the limit is saved; a full text above the 64 KiB cap of event data does not turn the event into a marker.
func TestATextAtTheLimitIsSavedAndNeverTurnsTheEventIntoAMarker(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())
	fullText := strings.Repeat("a", shared.MaxFullTextBytes)

	emit(t, service, longEvent(t, eventadapters.EventTypeAssistantText, cutOf(fullText), fullText))

	data := storedEvents(t, fileStore)[0]
	if data["text_hash"] != hashOf(fullText) || data["text"] != cutOf(fullText) || data["truncated"] != nil {
		t.Errorf("expected the cut text and a hash, got %v", data)
	}
	if _, found := data["text_too_long"]; found {
		t.Error("expected no text_too_long at exactly the limit")
	}
}

// T7: the limit leaves room in one line of the sidecar protocol, also when every character has to be escaped (6 bytes).
func TestTheTextLimitFitsInOneProtocolLineEvenWhenEveryCharacterIsEscaped(t *testing.T) {
	const escapedBytesPerCharacter = 6
	const roomForTheRestOfTheMessage = 64 * 1024

	if shared.MaxFullTextBytes*escapedBytesPerCharacter+roomForTheRestOfTheMessage > sidecar.DefaultMaxLineBytes {
		t.Errorf("expected %d bytes of text to fit in %d bytes of line", shared.MaxFullTextBytes, sidecar.DefaultMaxLineBytes)
	}
	if shared.MaxFullTextBytes < 256*1024 {
		t.Errorf("expected a limit of at least 256 KiB, got %d", shared.MaxFullTextBytes)
	}
}

// T7: a hash that arrives from outside is never used as a file name. Only the hash Forge computed counts.
func TestAHashFromTheSidecarIsNeverTrusted(t *testing.T) {
	fileStore := newRecordingStore()
	service := newService(fileStore, shared.NewPassThroughEventRedactor())
	fullText := strings.Repeat("word ", 5000)
	data, marshalError := json.Marshal(map[string]any{"text": cutOf(fullText), "full_text": fullText, "text_hash": "../../../escape"})
	if marshalError != nil {
		t.Fatal(marshalError)
	}

	emit(t, service, types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText, Data: data})

	if storedEvents(t, fileStore)[0]["text_hash"] != hashOf(fullText) {
		t.Error("expected the hash Forge computed, not the one from the sidecar")
	}
	for _, path := range fileStore.writtenPaths {
		if strings.Contains(path, "..") {
			t.Errorf("a file was written to %q", path)
		}
	}
}

// T7: the text repository refuses a run id or a hash that could lead outside the texts folder, and writes nothing.
func TestTheTextRepositoryRefusesPathsOutsideTheTextsFolder(t *testing.T) {
	goodHash := hashOf("text")
	testCases := []struct {
		name  string
		runID string
		hash  string
	}{
		{name: "run id with dots", runID: "../other", hash: goodHash},
		{name: "run id that is two dots", runID: "..", hash: goodHash},
		{name: "run id with a slash", runID: "run/one", hash: goodHash},
		{name: "run id with a backslash", runID: `run\one`, hash: goodHash},
		{name: "empty run id", runID: "", hash: goodHash},
		{name: "absolute run id", runID: "/etc", hash: goodHash},
		{name: "hash with dots", runID: runID, hash: "../../state"},
		{name: "hash with a slash", runID: runID, hash: "ab/cd"},
		{name: "hash with a backslash", runID: runID, hash: `ab\cd`},
		{name: "empty hash", runID: runID, hash: ""},
		{name: "hash with a file ending", runID: runID, hash: "abcd.txt"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newRecordingStore()
			repository := sharedrepositories.NewEventTextRepository(fileStore)

			err := repository.SaveEventText(testCase.runID, testCase.hash, "text")

			if err == nil {
				t.Error("expected an error")
			}
			if len(fileStore.writtenPaths) != 0 {
				t.Errorf("expected nothing written, got %v", fileStore.writtenPaths)
			}
		})
	}
}

// T7: the text repository saves to runs/<run id>/texts/<hash>.txt and saving the same text again is not an error.
func TestTheTextRepositorySavesOneFilePerHash(t *testing.T) {
	fileStore := newRecordingStore()
	repository := sharedrepositories.NewEventTextRepository(fileStore)
	hash := hashOf("text")

	firstError := repository.SaveEventText(runID, hash, "text")
	secondError := repository.SaveEventText(runID, hash, "text")

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	content, err := fileStore.ReadFile(textsFolderFmt + "/" + hash + ".txt")
	if err != nil || string(content) != "text" {
		t.Errorf("expected the text in the file, got %q and %v", content, err)
	}
	if _, err := fileStore.ReadFile("runs/" + runID + "/events.jsonl"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected no event log to be touched, got %v", err)
	}
}
