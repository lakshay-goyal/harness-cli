package shared_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// 013 OB-2: the event of a failed model call says why it failed. The secret is removed before the text is cut, so no half
// of it is stored or shown.
func TestAFailedModelCallKeepsItsReasonShortAndWithoutTheSecret(t *testing.T) {
	const secret = "sk-or-v1-leak"
	testCases := []struct {
		name string
		text string
		want string
	}{
		{"short", "HTTP 429: slow down", "HTTP 429: slow down"},
		{"exactly 500 characters", strings.Repeat("é", 500), strings.Repeat("é", 500)},
		{"5000 characters with a key at the cut", strings.Repeat("x", 495) + secret + strings.Repeat("y", 4500), strings.Repeat("x", 495) + "[REDA…"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			eventLog := shared.NewEventLogService(sharedrepositories.NewEventRepository(fileStore), sharedrepositories.NewSessionRepository(fileStore),
				&testutil.RecordingBuildCostRecorder{}, keyRedactor{}, sharedrepositories.NewEventTextRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
			observed := shared.NewObservedEventLogService(eventLog, keyRedactor{})
			var heard types.Event
			observed.SetListener(func(event types.Event) { heard = event })

			eventadapters.EmitModelCall(observed, testRunID, eventadapters.ModelCall{Role: types.ModelRoleChat, Provider: eventadapters.ModelProviderOpenRouter,
				RequestedModel: "m", Usage: types.Usage{InputTokens: 12}, ThinkingLevel: "medium", FinishReason: "length", Err: errors.New(testCase.text)})

			events, err := observed.ListEvents(testRunID)
			if err != nil || len(events) != 1 {
				t.Fatalf("expected one event, got %+v (%v)", events, err)
			}
			for place, data := range map[string]json.RawMessage{"the log": events[0].Data, "the listener": heard.Data} {
				var modelCall types.ModelCallData
				if err := json.Unmarshal(data, &modelCall); err != nil {
					t.Fatal(err)
				}
				if modelCall.Error != testCase.want {
					t.Errorf("%s: error = %q, want %q", place, modelCall.Error, testCase.want)
				}
				if modelCall.InputTokens != 12 || modelCall.FinishReason != "length" || modelCall.Result != eventadapters.ModelCallResultError || modelCall.ThinkingTokens != any(types.MeasuredUnknown) {
					t.Errorf("%s: model call = %+v, want the other fields unchanged", place, modelCall)
				}
			}
		})
	}
}
