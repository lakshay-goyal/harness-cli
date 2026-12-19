package scriptedadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// legalResearchPrompt matches the researcher entry of core_pipeline.json.
const legalResearchPrompt = "Research facet: legal for the newsletter"

// sendEmailPrompt matches the builder failure entry of core_pipeline.json (entry 1).
const sendEmailPrompt = "Write node: send_email"

// promptExcerptRunes is how many runes of an unmatched prompt the error keeps.
const promptExcerptRunes = 80

// decodeEventData decodes an event's data into a payload struct.
func decodeEventData(t *testing.T, event types.Event, payload any) {
	t.Helper()
	if err := json.Unmarshal(event.Data, payload); err != nil {
		t.Fatalf("could not decode %s data %s: %v", event.Type, event.Data, err)
	}
}

// assertEventTypes checks the sink got exactly these event types in this order.
func assertEventTypes(t *testing.T, events []types.Event, expectedTypes []string) {
	t.Helper()
	actualTypes := eventTypesOf(events)
	if strings.Join(actualTypes, ",") != strings.Join(expectedTypes, ",") {
		t.Errorf("expected events %v, got %v", expectedTypes, actualTypes)
	}
}

// T08 (R06, R07): the matching entry replays its events between run_started, usage and run_finished.
func TestScriptedCoreReplaysTheMatchingEntry(t *testing.T) {
	core := loadCore(t, fixturePath("core_pipeline.json"))
	sink := &testutil.RecordingEventSink{}
	request := coreRequest("researcher", legalResearchPrompt)

	result, err := core.Run(context.Background(), request, sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertEventTypes(t, sink.Events, []string{"run_started", "assistant_text", "tool_call", "tool_result", "usage", "run_finished"})
	for _, event := range sink.Events {
		if event.RunID != "run-1" {
			t.Errorf("expected run id run-1 on %s, got %q", event.Type, event.RunID)
		}
		if !event.At.IsZero() {
			t.Errorf("expected a zero At on %s (the event log stamps it), got %v", event.Type, event.At)
		}
	}
	if len(sink.Events) != 6 {
		t.Fatalf("expected 6 events, got %d", len(sink.Events))
	}

	var runStarted types.RunStartedData
	decodeEventData(t, sink.Events[0], &runStarted)
	if runStarted.ProfileName != "researcher" || runStarted.Model != testModel || runStarted.ResumeSessionID != "" {
		t.Errorf("unexpected run_started data: %+v", runStarted)
	}
	var assistantText types.AssistantTextData
	decodeEventData(t, sink.Events[1], &assistantText)
	if assistantText.Text != "Checking anti-spam law" {
		t.Errorf("expected the scripted text, got %q", assistantText.Text)
	}
	var toolCall types.ToolCallData
	decodeEventData(t, sink.Events[2], &toolCall)
	if toolCall.ToolUseID != "t1" || toolCall.ToolName != "WebFetch" || compactJSON(t, toolCall.Input) != `{"url":"https://example.com/law"}` {
		t.Errorf("unexpected tool_call data: %+v", toolCall)
	}
	var usage types.UsageData
	decodeEventData(t, sink.Events[4], &usage)
	if usage.Usage.Model != testModel || usage.Usage.InputTokens != 1200 || usage.Usage.CostUSD != 0.0315 {
		t.Errorf("unexpected usage data: %+v", usage)
	}
	var runFinished types.RunFinishedData
	decodeEventData(t, sink.Events[5], &runFinished)
	if runFinished.ProfileName != "researcher" || runFinished.SessionID != "sess-legal-1" || runFinished.StopReason != coreadapters.StopReasonCompleted ||
		runFinished.NumTurns != 3 || runFinished.Usage.Model != testModel || runFinished.Usage.CostUSD != 0.0315 {
		t.Errorf("unexpected run_finished data: %+v", runFinished)
	}

	if result.SessionID != "sess-legal-1" || result.FinalText != "Found 2 claims" || result.StopReason != coreadapters.StopReasonCompleted || result.NumTurns != 3 {
		t.Errorf("unexpected result: %+v", result)
	}
	if compactJSON(t, result.StructuredOutputJSON) != `{"claims":[]}` {
		t.Errorf("expected the scripted structured output, got %s", result.StructuredOutputJSON)
	}
	expectedUsage := types.Usage{Model: testModel, InputTokens: 1200, OutputTokens: 300, CostUSD: 0.0315}
	if !reflect.DeepEqual(result.Usage, expectedUsage) {
		t.Errorf("expected usage %+v (blank model filled from the request), got %+v", expectedUsage, result.Usage)
	}
}

// scriptedCall is one call in a matching scenario; an empty expectedSessionID means "unmatched".
type scriptedCall struct {
	profileName       string
	prompt            string
	expectedSessionID string
}

// T09 (R06, edge cases E04, E05, E07, E08, E15): first entry in file order wins and max_uses is counted.
func TestScriptedCoreMatchesFirstEntryAndCountsUses(t *testing.T) {
	testCases := []struct {
		name          string
		fixtureName   string
		scriptContent string
		calls         []scriptedCall
	}{
		{
			name:          "two matching entries: the first wins every time (E04)",
			scriptContent: scriptWithCoreEntries(coreEntryJSON("builder", "node", 0, "sess-first"), coreEntryJSON("builder", "node", 0, "sess-second")),
			calls:         []scriptedCall{{"builder", "node: a", "sess-first"}, {"builder", "node: b", "sess-first"}},
		},
		{
			name:        "a used-up max_uses entry passes to the next match (E05)",
			fixtureName: "core_max_uses.json",
			calls: []scriptedCall{
				{"builder", "node: fetch", "sess-builder-first"},
				{"builder", "node: fetch", "sess-builder-second"},
				{"builder", "node: fetch", "sess-builder-second"},
			},
		},
		{
			name:          "a used-up max_uses entry with no other match is unmatched (E05)",
			scriptContent: scriptWithCoreEntries(coreEntryJSON("builder", "node", 1, "sess-only")),
			calls:         []scriptedCall{{"builder", "node: a", "sess-only"}, {"builder", "node: a", ""}},
		},
		{
			name:          "empty prompt_contains matches every prompt of the profile (E07)",
			scriptContent: scriptWithCoreEntries(coreEntryJSON("builder", "", 0, "sess-any")),
			calls:         []scriptedCall{{"builder", "anything at all", "sess-any"}, {"builder", "", "sess-any"}, {"researcher", "anything", ""}},
		},
		{
			name:          "profile matching is exact and case-sensitive (E08)",
			scriptContent: scriptWithCoreEntries(coreEntryJSON("builder", "", 0, "sess-any")),
			calls:         []scriptedCall{{"Builder", "node: a", ""}, {"builder ", "node: a", ""}},
		},
		{
			name:          "a blank request profile matches nothing (E15)",
			scriptContent: scriptWithCoreEntries(coreEntryJSON("builder", "", 0, "sess-any")),
			calls:         []scriptedCall{{"", "node: a", ""}},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			scriptPath := fixturePath(testCase.fixtureName)
			if testCase.scriptContent != "" {
				scriptPath = writeScriptFile(t, testCase.scriptContent)
			}
			core := loadCore(t, scriptPath)

			for callIndex, call := range testCase.calls {
				result, err := core.Run(context.Background(), coreRequest(call.profileName, call.prompt), &testutil.RecordingEventSink{})

				if call.expectedSessionID == "" {
					var unmatchedError *sharederrors.ErrScriptedCallUnmatched
					if !errors.As(err, &unmatchedError) {
						t.Errorf("call %d: expected ErrScriptedCallUnmatched, got %v", callIndex, err)
					}
					continue
				}
				if err != nil {
					t.Fatalf("call %d: expected no error, got %v", callIndex, err)
				}
				if result.SessionID != call.expectedSessionID {
					t.Errorf("call %d: expected session %q, got %q", callIndex, call.expectedSessionID, result.SessionID)
				}
			}
		})
	}
}

// T10 (R08, edge case E06): an unmatched call emits nothing and names the profile, an 80-rune excerpt and the path.
func TestScriptedCoreWithoutAMatchReturnsUnmatched(t *testing.T) {
	scriptPath := fixturePath("core_pipeline.json")
	core := loadCore(t, scriptPath)
	sink := &testutil.RecordingEventSink{}
	longJapanesePrompt := strings.Repeat("日本語", 100)

	_, err := core.Run(context.Background(), coreRequest("builder", longJapanesePrompt), sink)

	var unmatchedError *sharederrors.ErrScriptedCallUnmatched
	if !errors.As(err, &unmatchedError) {
		t.Fatalf("expected ErrScriptedCallUnmatched, got %v", err)
	}
	if len(sink.Events) != 0 {
		t.Errorf("expected no events, got %v", eventTypesOf(sink.Events))
	}
	if unmatchedError.Path != scriptPath || unmatchedError.Kind != "core" || unmatchedError.ProfileName != "builder" {
		t.Errorf("unexpected error fields: %+v", unmatchedError)
	}
	expectedExcerpt := string([]rune(longJapanesePrompt)[:promptExcerptRunes]) + "…"
	if unmatchedError.PromptExcerpt != expectedExcerpt {
		t.Errorf("expected excerpt %q, got %q", expectedExcerpt, unmatchedError.PromptExcerpt)
	}
	if !utf8.ValidString(unmatchedError.PromptExcerpt) || !utf8.ValidString(err.Error()) {
		t.Error("expected the excerpt and the message to be valid UTF-8")
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T38 (R08, edge cases E12, E13): only prompts longer than 80 runes are cut and marked with "…".
func TestScriptedCoreUnmatchedExcerptCutsOnlyLongPrompts(t *testing.T) {
	eightyRunes := strings.Repeat("é", promptExcerptRunes)
	testCases := []struct {
		name            string
		prompt          string
		expectedExcerpt string
	}{
		{name: "empty prompt", prompt: "", expectedExcerpt: ""},
		{name: "exactly 80 runes stays whole", prompt: eightyRunes, expectedExcerpt: eightyRunes},
		{name: "81 runes is cut to 80 plus an ellipsis", prompt: eightyRunes + "x", expectedExcerpt: eightyRunes + "…"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := loadCore(t, fixturePath("core_pipeline.json"))

			_, err := core.Run(context.Background(), coreRequest("nobody", testCase.prompt), &testutil.RecordingEventSink{})

			var unmatchedError *sharederrors.ErrScriptedCallUnmatched
			if !errors.As(err, &unmatchedError) {
				t.Fatalf("expected ErrScriptedCallUnmatched, got %v", err)
			}
			if unmatchedError.PromptExcerpt != testCase.expectedExcerpt {
				t.Errorf("expected excerpt %q, got %q", testCase.expectedExcerpt, unmatchedError.PromptExcerpt)
			}
		})
	}
}

// T11 (R09, D11, edge case E09): a request that asks for structured output never gets an invented one.
func TestScriptedCoreRefusesToInventStructuredOutput(t *testing.T) {
	scriptPath := writeScriptFile(t, scriptWithCoreEntries(coreEntryJSON("builder", "", 0, "sess-1")))
	core := loadCore(t, scriptPath)
	sink := &testutil.RecordingEventSink{}
	request := coreRequest("builder", "node: a")
	request.OutputSchemaJSON = json.RawMessage(`{"type":"object"}`)

	_, err := core.Run(context.Background(), request, sink)

	assertScriptInvalid(t, err, scriptPath, "core entry 0: request asks for structured output but the entry has none", false)
	if len(sink.Events) != 0 {
		t.Errorf("expected no events, got %v", eventTypesOf(sink.Events))
	}
}

// T39 (R09, edge cases E16, E17): any non-empty schema asks for output; a refusal spends no use; failures are not refused.
func TestScriptedCoreStructuredOutputCheckUsesAnyNonEmptySchemaAndSpendsNoUse(t *testing.T) {
	t.Run("an empty object schema still asks for structured output", func(t *testing.T) {
		scriptPath := writeScriptFile(t, scriptWithCoreEntries(coreEntryJSON("builder", "", 0, "sess-1")))
		core := loadCore(t, scriptPath)
		request := coreRequest("builder", "node: a")
		request.OutputSchemaJSON = json.RawMessage(`{}`)

		_, err := core.Run(context.Background(), request, &testutil.RecordingEventSink{})

		assertScriptInvalid(t, err, scriptPath, "core entry 0: request asks for structured output but the entry has none", false)
	})

	t.Run("a null structured output counts as none", func(t *testing.T) {
		entryWithNullOutput := `{"profile":"builder","result":{"session_id":"sess-1","stop_reason":"completed","structured_output":null}}`
		scriptPath := writeScriptFile(t, scriptWithCoreEntries(entryWithNullOutput))
		core := loadCore(t, scriptPath)
		request := coreRequest("builder", "node: a")
		request.OutputSchemaJSON = json.RawMessage(`{"type":"object"}`)

		_, err := core.Run(context.Background(), request, &testutil.RecordingEventSink{})

		assertScriptInvalid(t, err, scriptPath, "core entry 0: request asks for structured output but the entry has none", false)
	})

	t.Run("a refused call does not spend the entry's use", func(t *testing.T) {
		core := loadCore(t, writeScriptFile(t, scriptWithCoreEntries(coreEntryJSON("builder", "", 1, "sess-once"))))
		requestWithSchema := coreRequest("builder", "node: a")
		requestWithSchema.OutputSchemaJSON = json.RawMessage(`{"type":"object"}`)
		_, refusedError := core.Run(context.Background(), requestWithSchema, &testutil.RecordingEventSink{})

		result, err := core.Run(context.Background(), coreRequest("builder", "node: a"), &testutil.RecordingEventSink{})

		if refusedError == nil {
			t.Fatal("expected the first call to be refused")
		}
		if err != nil {
			t.Fatalf("expected the max_uses 1 entry to still serve, got %v", err)
		}
		if result.SessionID != "sess-once" {
			t.Errorf("expected session sess-once, got %q", result.SessionID)
		}
	})

	t.Run("a failure entry is not refused for a missing structured output", func(t *testing.T) {
		core := loadCore(t, fixturePath("core_pipeline.json"))
		request := coreRequest("builder", sendEmailPrompt)
		request.OutputSchemaJSON = json.RawMessage(`{"type":"object"}`)

		_, err := core.Run(context.Background(), request, &testutil.RecordingEventSink{})

		var upstreamError *sharederrors.ErrCoreUpstream
		if !errors.As(err, &upstreamError) {
			t.Fatalf("expected ErrCoreUpstream, got %v", err)
		}
	})
}

// T12 (R10, edge case E14): a failure entry emits run_started, error, usage, run_finished and returns ErrCoreUpstream.
func TestScriptedCoreFailureEntryEmitsErrorAndReturnsUpstream(t *testing.T) {
	core := loadCore(t, fixturePath("core_pipeline.json"))
	sink := &testutil.RecordingEventSink{}

	result, err := core.Run(context.Background(), coreRequest("builder", sendEmailPrompt), sink)

	var upstreamError *sharederrors.ErrCoreUpstream
	if !errors.As(err, &upstreamError) {
		t.Fatalf("expected ErrCoreUpstream, got %v", err)
	}
	if upstreamError.Message != "upstream overloaded" {
		t.Errorf("expected the failure message, got %q", upstreamError.Message)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
	}
	if result.StopReason != coreadapters.StopReasonError {
		t.Errorf("expected stop reason error, got %q", result.StopReason)
	}
	assertEventTypes(t, sink.Events, []string{"run_started", "error", "usage", "run_finished"})
	if len(sink.Events) == 4 {
		var runFinished types.RunFinishedData
		decodeEventData(t, sink.Events[3], &runFinished)
		if runFinished.StopReason != coreadapters.StopReasonError {
			t.Errorf("expected run_finished stop reason error, got %q", runFinished.StopReason)
		}
	}
}

// T44 (R10, §4.4, edge cases E24, E25): failure events carry the message, the session id rule and the failure usage.
func TestScriptedCoreFailureEventsCarryMessageSessionAndUsage(t *testing.T) {
	failureEntry := `{"profile":"builder","prompt_contains":"","failure":{"message":"rate limited",` +
		`"usage":{"model":"claude-opus-5-5","input_tokens":50,"output_tokens":0,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.02}}}`
	testCases := []struct {
		name              string
		resumeSessionID   string
		expectedSessionID string
	}{
		{name: "no resumed session uses scripted-failed-<index>", resumeSessionID: "", expectedSessionID: "scripted-failed-1"},
		{name: "a resumed session keeps its id", resumeSessionID: "sess-prev", expectedSessionID: "sess-prev"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			scriptPath := writeScriptFile(t, scriptWithCoreEntries(coreEntryJSON("researcher", "", 0, "sess-other"), failureEntry))
			core := loadCore(t, scriptPath)
			sink := &testutil.RecordingEventSink{}
			request := coreRequest("builder", "node: a")
			request.ResumeSessionID = testCase.resumeSessionID

			_, err := core.Run(context.Background(), request, sink)

			if err == nil {
				t.Fatal("expected ErrCoreUpstream, got nil")
			}
			if len(sink.Events) != 4 {
				t.Fatalf("expected 4 events, got %v", eventTypesOf(sink.Events))
			}
			var errorData types.ErrorData
			decodeEventData(t, sink.Events[1], &errorData)
			if errorData.Message != "rate limited" || errorData.Code != "upstream" {
				t.Errorf("unexpected error data: %+v", errorData)
			}
			var usageData types.UsageData
			decodeEventData(t, sink.Events[2], &usageData)
			if usageData.Usage.CostUSD != 0.02 || usageData.Usage.InputTokens != 50 {
				t.Errorf("expected the failure usage, got %+v", usageData.Usage)
			}
			var runFinished types.RunFinishedData
			decodeEventData(t, sink.Events[3], &runFinished)
			if runFinished.SessionID != testCase.expectedSessionID {
				t.Errorf("expected session id %q, got %q", testCase.expectedSessionID, runFinished.SessionID)
			}
			if runFinished.ResumedFromSessionID != testCase.resumeSessionID {
				t.Errorf("expected resumed_from %q, got %q", testCase.resumeSessionID, runFinished.ResumedFromSessionID)
			}
			if runFinished.Usage.CostUSD != 0.02 {
				t.Errorf("expected run_finished to carry the failure cost, got %v", runFinished.Usage.CostUSD)
			}
		})
	}
}

// cancellingEventSink keeps events and cancels the run's context on one call (1-based).
type cancellingEventSink struct {
	events       []types.Event
	cancelOnCall int
	cancel       context.CancelFunc
}

func (sink *cancellingEventSink) Emit(event types.Event) error {
	sink.events = append(sink.events, event)
	if len(sink.events) == sink.cancelOnCall {
		sink.cancel()
	}
	return nil
}

// assertAborted checks a cancelled run returned stop reason aborted and the context's error.
func assertAborted(t *testing.T, result types.AgentRunResult, err error) {
	t.Helper()
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
	if result.StopReason != coreadapters.StopReasonAborted {
		t.Errorf("expected stop reason aborted, got %q", result.StopReason)
	}
}

// T13 (R11, edge cases E10, E11): a cancelled context stops the run before the next event.
func TestScriptedCoreStopsWhenTheContextIsCancelled(t *testing.T) {
	t.Run("cancelled before Run emits nothing (E10)", func(t *testing.T) {
		core := loadCore(t, fixturePath("core_pipeline.json"))
		sink := &testutil.RecordingEventSink{}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		result, err := core.Run(ctx, coreRequest("researcher", legalResearchPrompt), sink)

		assertAborted(t, result, err)
		if len(sink.Events) != 0 {
			t.Errorf("expected no events, got %v", eventTypesOf(sink.Events))
		}
	})

	t.Run("cancelled after run_started emits only run_started (E11)", func(t *testing.T) {
		core := loadCore(t, fixturePath("core_pipeline.json"))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		sink := &cancellingEventSink{cancelOnCall: 1, cancel: cancel}

		result, err := core.Run(ctx, coreRequest("researcher", legalResearchPrompt), sink)

		assertAborted(t, result, err)
		assertEventTypes(t, sink.events, []string{"run_started"})
	})
}

// T41 (R11, edge case E18): cancelling late still stops before usage or run_finished, also for a failure entry.
func TestScriptedCoreStopsBeforeLaterEventsWhenCancelledLate(t *testing.T) {
	testCases := []struct {
		name           string
		profileName    string
		prompt         string
		cancelOnCall   int
		expectedEvents []string
	}{
		{name: "cancelled on the last script event: no usage", profileName: "researcher", prompt: legalResearchPrompt, cancelOnCall: 4,
			expectedEvents: []string{"run_started", "assistant_text", "tool_call", "tool_result"}},
		{name: "cancelled on usage: no run_finished", profileName: "researcher", prompt: legalResearchPrompt, cancelOnCall: 5,
			expectedEvents: []string{"run_started", "assistant_text", "tool_call", "tool_result", "usage"}},
		{name: "failure entry cancelled after run_started: aborted, not upstream", profileName: "builder", prompt: sendEmailPrompt, cancelOnCall: 1,
			expectedEvents: []string{"run_started"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := loadCore(t, fixturePath("core_pipeline.json"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			sink := &cancellingEventSink{cancelOnCall: testCase.cancelOnCall, cancel: cancel}

			result, err := core.Run(ctx, coreRequest(testCase.profileName, testCase.prompt), sink)

			assertAborted(t, result, err)
			assertEventTypes(t, sink.events, testCase.expectedEvents)
			var upstreamError *sharederrors.ErrCoreUpstream
			if errors.As(err, &upstreamError) {
				t.Errorf("expected only the context error, got ErrCoreUpstream too: %v", err)
			}
		})
	}
}

// T40 (R08, R09, R11, edge cases E19, E20): the context is checked before matching, and an early cancel spends no use.
func TestScriptedCoreChecksTheContextBeforeMatching(t *testing.T) {
	t.Run("cancelled and unmatched gives the context error", func(t *testing.T) {
		core := loadCore(t, fixturePath("core_pipeline.json"))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		result, err := core.Run(ctx, coreRequest("nobody", "nothing"), &testutil.RecordingEventSink{})

		assertAborted(t, result, err)
	})

	t.Run("cancelled with a missing structured output gives the context error", func(t *testing.T) {
		core := loadCore(t, writeScriptFile(t, scriptWithCoreEntries(coreEntryJSON("builder", "", 0, "sess-1"))))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		request := coreRequest("builder", "node: a")
		request.OutputSchemaJSON = json.RawMessage(`{"type":"object"}`)

		result, err := core.Run(ctx, request, &testutil.RecordingEventSink{})

		assertAborted(t, result, err)
	})

	t.Run("a call cancelled before Run does not spend the entry's use", func(t *testing.T) {
		core := loadCore(t, writeScriptFile(t, scriptWithCoreEntries(coreEntryJSON("builder", "", 1, "sess-once"))))
		cancelledContext, cancel := context.WithCancel(context.Background())
		cancel()
		_, _ = core.Run(cancelledContext, coreRequest("builder", "node: a"), &testutil.RecordingEventSink{})

		result, err := core.Run(context.Background(), coreRequest("builder", "node: a"), &testutil.RecordingEventSink{})

		if err != nil {
			t.Fatalf("expected the max_uses 1 entry to still serve, got %v", err)
		}
		if result.SessionID != "sess-once" {
			t.Errorf("expected session sess-once, got %q", result.SessionID)
		}
	})
}

// T14 (R12, edge case E12): a sink error stops the run and comes back unchanged.
func TestScriptedCoreStopsWhenTheSinkFails(t *testing.T) {
	core := loadCore(t, fixturePath("core_pipeline.json"))
	sink := &testutil.RecordingEventSink{FailOnCall: 2}

	_, err := core.Run(context.Background(), coreRequest("researcher", legalResearchPrompt), sink)

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected testutil.ErrDiskFull unchanged, got %v", err)
	}
	if len(sink.Events) != 1 {
		t.Errorf("expected 1 event, got %v", eventTypesOf(sink.Events))
	}
}

// T42 (R12, edge cases E21, E22): the sink error wins on any event, also over a failure entry's upstream error.
func TestScriptedCoreReturnsTheSinkErrorFromAnyEvent(t *testing.T) {
	testCases := []struct {
		name               string
		profileName        string
		prompt             string
		failOnCall         int
		expectedEventCount int
	}{
		{name: "fails on run_started", profileName: "researcher", prompt: legalResearchPrompt, failOnCall: 1, expectedEventCount: 0},
		{name: "fails on run_finished", profileName: "researcher", prompt: legalResearchPrompt, failOnCall: 6, expectedEventCount: 5},
		{name: "fails on a failure entry's error event", profileName: "builder", prompt: sendEmailPrompt, failOnCall: 2, expectedEventCount: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := loadCore(t, fixturePath("core_pipeline.json"))
			sink := &testutil.RecordingEventSink{FailOnCall: testCase.failOnCall}

			_, err := core.Run(context.Background(), coreRequest(testCase.profileName, testCase.prompt), sink)

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Fatalf("expected testutil.ErrDiskFull unchanged, got %v", err)
			}
			if len(sink.Events) != testCase.expectedEventCount {
				t.Errorf("expected %d events, got %v", testCase.expectedEventCount, eventTypesOf(sink.Events))
			}
		})
	}

	t.Run("the use spent before the sink failed stays spent", func(t *testing.T) {
		core := loadCore(t, writeScriptFile(t, scriptWithCoreEntries(coreEntryJSON("builder", "", 1, "sess-once"))))
		_, _ = core.Run(context.Background(), coreRequest("builder", "node: a"), &testutil.RecordingEventSink{FailOnCall: 2})

		_, err := core.Run(context.Background(), coreRequest("builder", "node: a"), &testutil.RecordingEventSink{})

		var unmatchedError *sharederrors.ErrScriptedCallUnmatched
		if !errors.As(err, &unmatchedError) {
			t.Errorf("expected ErrScriptedCallUnmatched, got %v", err)
		}
	})
}

// assertInvalidSessionIdentifier checks the error is ErrInvalidInput naming session_id.
func assertInvalidSessionIdentifier(t *testing.T, err error) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != "session_id" {
		t.Errorf("expected field session_id, got %q", invalidInputError.Field)
	}
}

// T15 (R13, edge case E13): Fork numbers forks from 1 and rejects a blank id.
func TestScriptedCoreForkNumbersForksAndRejectsBlankIds(t *testing.T) {
	core := loadCore(t, fixturePath("core_pipeline.json"))

	_, blankError := core.Fork(context.Background(), "")
	firstFork, firstError := core.Fork(context.Background(), "sess-1")
	secondFork, secondError := core.Fork(context.Background(), "sess-1")

	assertInvalidSessionIdentifier(t, blankError)
	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if firstFork != "sess-1-fork-1" || secondFork != "sess-1-fork-2" {
		t.Errorf("expected sess-1-fork-1 then sess-1-fork-2, got %q then %q", firstFork, secondFork)
	}
}

// T43 (R13, edge case E23): Fork rejects a spaces-only id, counts per adapter, skips refused forks and honours a cancelled context.
func TestScriptedCoreForkRejectsWhitespaceIdsAndCancelledContexts(t *testing.T) {
	t.Run("spaces-only id is blank", func(t *testing.T) {
		core := loadCore(t, fixturePath("core_pipeline.json"))

		_, err := core.Fork(context.Background(), "   ")

		assertInvalidSessionIdentifier(t, err)
	})

	t.Run("the count is per adapter, across ids, and a refused fork is not counted", func(t *testing.T) {
		core := loadCore(t, fixturePath("core_pipeline.json"))
		otherCore := loadCore(t, fixturePath("core_pipeline.json"))
		_, _ = core.Fork(context.Background(), "")

		firstFork, _ := core.Fork(context.Background(), "sess-a")
		secondFork, _ := core.Fork(context.Background(), "sess-b")
		otherFork, _ := otherCore.Fork(context.Background(), "sess-a")

		if firstFork != "sess-a-fork-1" || secondFork != "sess-b-fork-2" {
			t.Errorf("expected sess-a-fork-1 then sess-b-fork-2, got %q then %q", firstFork, secondFork)
		}
		if otherFork != "sess-a-fork-1" {
			t.Errorf("expected another adapter to start at 1, got %q", otherFork)
		}
	})

	t.Run("a cancelled context returns the context error", func(t *testing.T) {
		core := loadCore(t, fixturePath("core_pipeline.json"))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		forkID, err := core.Fork(ctx, "sess-1")

		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
		if forkID != "" {
			t.Errorf("expected no fork id, got %q", forkID)
		}
	})
}

// concurrentRunLimit is how many runs share one scripted core in T16.
const concurrentRunLimit = 8

// concurrentRun is one worker's call; each worker has its own sink (S03 D23).
type concurrentRun struct {
	core      types.CoreAdapter
	sink      *testutil.RecordingEventSink
	sessionID string
}

func (run *concurrentRun) execute(ctx context.Context) error {
	result, err := run.core.Run(ctx, coreRequest("researcher", "facet: any"), run.sink)
	run.sessionID = result.SessionID
	return err
}

// T16 (R06, D20, edge case E37): concurrent runs through RunBounded serve each max_uses 1 entry exactly once (run with -race).
func TestScriptedCoreIsSafeUnderConcurrentRuns(t *testing.T) {
	entries := []string{}
	for entryIndex := 0; entryIndex < concurrentRunLimit; entryIndex++ {
		entries = append(entries, coreEntryJSON("researcher", "facet", 1, "sess-"+string(rune('a'+entryIndex))))
	}
	core := loadCore(t, writeScriptFile(t, scriptWithCoreEntries(entries...)))
	runs := []*concurrentRun{}
	tasks := []func(context.Context) error{}
	for runIndex := 0; runIndex < concurrentRunLimit; runIndex++ {
		run := &concurrentRun{core: core, sink: &testutil.RecordingEventSink{}}
		runs = append(runs, run)
		tasks = append(tasks, run.execute)
	}

	taskErrors := shared.RunBounded(context.Background(), tasks, concurrentRunLimit)

	servedSessions := map[string]bool{}
	for runIndex, run := range runs {
		if taskErrors[runIndex] != nil {
			t.Errorf("run %d: expected no error, got %v", runIndex, taskErrors[runIndex])
		}
		if servedSessions[run.sessionID] {
			t.Errorf("session %q was served twice", run.sessionID)
		}
		servedSessions[run.sessionID] = true
		assertEventTypes(t, run.sink.Events, []string{"run_started", "usage", "run_finished"})
	}
	if len(servedSessions) != concurrentRunLimit {
		t.Errorf("expected %d different sessions, got %d", concurrentRunLimit, len(servedSessions))
	}
	_, ninthError := core.Run(context.Background(), coreRequest("researcher", "facet: any"), &testutil.RecordingEventSink{})
	var unmatchedError *sharederrors.ErrScriptedCallUnmatched
	if !errors.As(ninthError, &unmatchedError) {
		t.Errorf("expected every entry to be used up, got %v", ninthError)
	}
}

// M6 regression: a refused scripted call emits only gate_decision and tool_limit, never tool_call/tool_result.
func TestScriptedRefusedToolCallHasNoToolCallOrResultEvent(t *testing.T) {
	script := `{"schema_version":1,"core":[{"profile":"researcher","prompt_contains":"facet","tool_calls":[` +
		`{"id":"t1","tool":"WebFetch","input":{"url":"https://example.com/a"},"result":"ok"},` +
		`{"id":"t2","tool":"WebFetch","input":{"url":"https://example.com/b"},"result":"never"}` +
		`],"result":{"session_id":"sess-1","final_text":"done","stop_reason":"completed","num_turns":1,` +
		`"usage":{"model":"","input_tokens":10,"output_tokens":5,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.01}}}]}`
	core := loadCore(t, writeScriptFile(t, script))
	sink := &testutil.RecordingEventSink{}
	request := coreRequest("researcher", "facet")
	request.AllowedTools = []string{"WebFetch"}
	request.ToolBudget = shared.NewToolBudget(shared.ToolBudgetOptions{Role: "researcher", MaxWebCalls: 1})

	_, err := core.Run(context.Background(), request, sink)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	toolCalls, toolResults, denied := 0, 0, 0
	for _, event := range sink.Events {
		switch event.Type {
		case "tool_call":
			toolCalls++
		case "tool_result":
			toolResults++
		case "gate_decision":
			var decision types.GateDecisionData
			decodeEventData(t, event, &decision)
			if decision.Decision == "deny" {
				denied++
			}
		}
	}
	if denied != 1 {
		t.Errorf("expected one denied gate decision, got %d", denied)
	}
	if toolCalls != 1 || toolResults != 1 {
		t.Errorf("expected tool_call and tool_result only for the allowed call, got %d and %d", toolCalls, toolResults)
	}
}

// A retry has its own run id but saves its events under the first try's id (EventRunIDOf), scripted tool and gate
// events included.
func TestScriptedCoreSavesEventsUnderEventRunID(t *testing.T) {
	core := loadCore(t, fixturePath("core_pipeline.json"))
	sink := &testutil.RecordingEventSink{}
	request := coreRequest("researcher", legalResearchPrompt)
	request.RunID = "run-1-retry-smaller"
	request.EventRunID = "run-1"

	if _, err := core.Run(context.Background(), request, sink); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if len(sink.Events) == 0 {
		t.Fatal("expected events")
	}
	for _, event := range sink.Events {
		if event.RunID != "run-1" {
			t.Errorf("event %s saved under %q, want the event run id run-1", event.Type, event.RunID)
		}
	}
}
