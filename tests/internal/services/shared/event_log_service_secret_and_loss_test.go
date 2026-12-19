package shared_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// D102 point 4: the secret sits where the cause is cut. It is removed first, so no half of it is stored or shown.
func TestARepairCauseLosesItsSecretBeforeItIsCut(t *testing.T) {
	const secret = "sk-or-v1-leak"
	fileStore := storage.NewMemoryFileStore()
	eventLog := shared.NewEventLogService(sharedrepositories.NewEventRepository(fileStore), sharedrepositories.NewSessionRepository(fileStore),
		&testutil.RecordingBuildCostRecorder{}, keyRedactor{}, sharedrepositories.NewEventTextRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
	observed := shared.NewObservedEventLogService(eventLog, keyRedactor{})
	var heard types.Event
	observed.SetListener(func(event types.Event) { heard = event })

	eventadapters.EmitRepair(observed, testRunID, strings.Repeat("x", 195)+secret+strings.Repeat("y", 100), 2)

	events, err := observed.ListEvents(testRunID)
	if err != nil || len(events) != 1 {
		t.Fatalf("expected one event, got %+v (%v)", events, err)
	}
	for place, data := range map[string]json.RawMessage{"the log": events[0].Data, "the listener": heard.Data} {
		var repair types.RepairData
		if err := json.Unmarshal(data, &repair); err != nil {
			t.Fatal(err)
		}
		expectedCause := strings.Repeat("x", 195) + "[REDA…"
		if repair.Cause != expectedCause || repair.Attempt != 2 {
			t.Errorf("%s: expected the cause cut after 200 characters without the secret, got %+v", place, repair)
		}
	}
}

// D102 (m1): a short cause is stored as it is.
func TestAShortRepairCauseIsNotCut(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newClockedEventLogService(fileStore, testutil.FixedClock())

	eventadapters.EmitRepair(service, testRunID, strings.Repeat("é", 200), 1)

	events, err := service.ListEvents(testRunID)
	if err != nil || len(events) != 1 || !strings.Contains(string(events[0].Data), strings.Repeat("é", 200)+`"`) {
		t.Errorf("expected the whole cause, got %+v (%v)", events, err)
	}
}

// D102 point 6: the Codex call did happen, so it counts also when its event could not be written. The error still comes
// back.
func TestEmitCountsACodexCallWhoseEventCannotBeWritten(t *testing.T) {
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newEventLogServiceWithRecorder(noEventsFileStore{storage.NewMemoryFileStore()}, recorder)

	codexError := service.Emit(types.Event{RunID: testRunID, Type: eventadapters.EventTypeModelCall,
		Data: json.RawMessage(`{"role":"quote_verifier","provider":"codex","input_tokens":100,"output_tokens":20,"cost_usd":null}`)})
	coreError := service.Emit(types.Event{RunID: testRunID, Type: eventadapters.EventTypeRunFinished,
		Data: json.RawMessage(`{"session_id":"s","stop_reason":"completed","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cost_usd":0.5,"cost_source":"openrouter_cost"}}`)})

	var savingError *sharederrors.ErrSavingEvent
	if !errors.As(codexError, &savingError) || !errors.As(coreError, &savingError) {
		t.Errorf("expected ErrSavingEvent for both events, got %v and %v", codexError, coreError)
	}
	if !slices.Equal(recorder.CodexTokens, []int{120}) {
		t.Errorf("expected the Codex call to count, got %v", recorder.CodexTokens)
	}
	// The strict rule of D91 point 5 stays: a run whose event was not saved adds no cost.
	if len(recorder.AddedCostsUSD) != 0 {
		t.Errorf("expected no cost of the lost run_finished, got %v", recorder.AddedCostsUSD)
	}
}

// D102 point 5: after a half-written last line the numbers go on from the last readable event, in a new process too.
func TestEmitGoesOnAfterAHalfWrittenLine(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	firstProcess := newClockedEventLogService(fileStore, testutil.FixedClock())
	emitOfType(t, firstProcess, "run-a", eventadapters.EventTypeAssistantText, `{"text":"one"}`)
	emitOfType(t, firstProcess, "run-a", eventadapters.EventTypeAssistantText, `{"text":"two"}`)
	if err := fileStore.AppendFile("events.jsonl", []byte(`{"at":"2026-`)); err != nil {
		t.Fatal(err)
	}

	laterProcess := newClockedEventLogService(fileStore, testutil.FixedClock())
	emitOfType(t, laterProcess, "run-b", eventadapters.EventTypeAssistantText, `{"text":"three"}`)
	emitOfType(t, laterProcess, "run-b", eventadapters.EventTypeAssistantText, `{"text":"four"}`)

	events, _, err := sharedrepositories.NewEventRepository(fileStore).ListReadableEvents()
	if err != nil || len(events) != 4 || events[2].Seq != 3 || events[3].Seq != 4 {
		t.Errorf("expected the numbers 1 to 4, got %+v (%v)", events, err)
	}
}

// D112 (2A-3): the open phases are found next to a half-written line, and the log says how many lines were skipped.
func TestFindOpenPhasesSaysHowManyLinesItSkipped(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	emitOfType(t, newClockedEventLogService(fileStore, testutil.FixedClock()), "run-a", eventadapters.EventTypePhaseStarted, `{"phase":"intake"}`)
	if err := fileStore.AppendFile("events.jsonl", []byte(`{"at":"2026-`)); err != nil {
		t.Fatal(err)
	}
	var logText bytes.Buffer
	laterProcess := shared.NewEventLogService(sharedrepositories.NewEventRepository(fileStore), sharedrepositories.NewSessionRepository(fileStore),
		&testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor(), sharedrepositories.NewEventTextRepository(fileStore), slog.New(slog.NewTextHandler(&logText, nil)), testutil.FixedClock())

	openPhases := laterProcess.FindOpenPhases()

	if len(openPhases) != 1 || openPhases[0].Phase != "intake" {
		t.Errorf("expected the open phase intake, got %+v", openPhases)
	}
	if !strings.Contains(logText.String(), "skipped_lines=1") {
		t.Errorf("expected the number of skipped lines in the log, got %q", logText.String())
	}
}
