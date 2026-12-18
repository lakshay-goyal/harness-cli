package shared_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

type slice30Round2Core struct {
	requests []types.AgentRunRequest
	results  []types.AgentRunResult
	errors   []error
}

func (core *slice30Round2Core) Run(_ context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	var result types.AgentRunResult
	if len(core.results) > 0 {
		result = core.results[0]
		core.results = core.results[1:]
	} else {
		result = types.AgentRunResult{StopReason: coreadapters.StopReasonCompleted}
	}
	var err error
	if len(core.errors) > 0 {
		err = core.errors[0]
		core.errors = core.errors[1:]
	}
	return result, err
}

func (core *slice30Round2Core) Fork(context.Context, string) (string, error) { return "", nil }

// Round 2 major: SplitAnswer never cuts a long JSON answer in the middle.
func TestSlice30Round2SplitAnswerDoesNotCutJSON(t *testing.T) {
	text := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	parts := shared.SplitAnswer(text)
	if len(parts) != 1 || parts[0] != text {
		t.Fatalf("structured JSON must stay whole, got %d parts", len(parts))
	}
}

// Round 2 major: a too-long plain answer is actually split into result.AnswerParts, not only logged.
func TestSlice30Round2RunModelCallSplitsPlainAnswerIntoParts(t *testing.T) {
	text := strings.Repeat("line of answer text\n", 1200)
	core := &slice30Round2Core{results: []types.AgentRunResult{{
		FinalText: text, StopReason: coreadapters.StopReasonCompleted,
	}}}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	result, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-part", Model: "m"}, "design", "", &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, logger)
	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	if len(core.requests) != 1 {
		t.Errorf("plain answer split must not retry, got %d calls", len(core.requests))
	}
	if len(result.AnswerParts) < 2 || strings.Join(result.AnswerParts, "") != text {
		t.Errorf("AnswerParts = %d parts (joined equal %v), want split parts", len(result.AnswerParts), strings.Join(result.AnswerParts, "") == text)
	}
	if !strings.Contains(logBuffer.String(), "split into parts") {
		t.Errorf("expected split log, got %q", logBuffer.String())
	}
}

// Round 2 major: a too-long structured answer is retried once with the smaller task line and never cut.
func TestSlice30Round2RunModelCallRetriesStructuredLongAnswer(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	short := `{"text":"short"}`
	core := &slice30Round2Core{results: []types.AgentRunResult{
		{StructuredOutputJSON: []byte(long), StopReason: coreadapters.StopReasonCompleted},
		{StructuredOutputJSON: []byte(short), StopReason: coreadapters.StopReasonCompleted},
	}}
	result, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-json", Model: "m", Prompt: "write JSON"}, "build", "", &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	if len(core.requests) != 2 {
		t.Fatalf("expected one smaller retry, got %d calls", len(core.requests))
	}
	if !strings.Contains(core.requests[1].Prompt, shared.AnswerLimitPromptLine) || !strings.Contains(core.requests[1].Prompt, shared.SmallerTaskPromptLine) {
		t.Errorf("retry prompt missing answer limit lines: %q", core.requests[1].Prompt)
	}
	if string(result.StructuredOutputJSON) != short {
		t.Errorf("result = %s, want the retry answer %s", result.StructuredOutputJSON, short)
	}
}

// Round 2 major: a structured answer still too large after retry stays whole JSON (never cut) and is logged.
func TestSlice30Round2RunModelCallKeepsStructuredJSONWholeAfterRetry(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	core := &slice30Round2Core{results: []types.AgentRunResult{
		{StructuredOutputJSON: []byte(long), StopReason: coreadapters.StopReasonCompleted},
		{StructuredOutputJSON: []byte(long), StopReason: coreadapters.StopReasonCompleted},
	}}
	var logBuffer bytes.Buffer
	result, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-json2", Model: "m", Prompt: "write JSON"}, "build", "", &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, slog.New(slog.NewTextHandler(&logBuffer, nil)))
	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	if len(core.requests) != 2 {
		t.Errorf("expected exactly one retry, got %d calls", len(core.requests))
	}
	if string(result.StructuredOutputJSON) != long || len(result.AnswerParts) != 0 {
		t.Errorf("structured JSON must stay whole and not become AnswerParts, got %d bytes and %d parts", len(result.StructuredOutputJSON), len(result.AnswerParts))
	}
	if !strings.Contains(logBuffer.String(), "keeping it whole") {
		t.Errorf("expected whole-answer warning logged, got %q", logBuffer.String())
	}
}

// Round 2 minor: intake task rules block drops whole and is logged.
func TestSlice30Round2DropTaskRulesPlainBlock(t *testing.T) {
	prompt := `<rules name="task_rules">` + strings.Repeat("rule ", 2000) + `</rules>` + "\n" + strings.Repeat("fixed ", 40)
	fit := shared.DropNamedPromptBlocks(50, prompt, []string{"task_rules"}, testutil.DiscardLogger())
	if len(fit.Dropped) != 1 || fit.Dropped[0] != "task_rules" {
		t.Errorf("dropped = %v, want task_rules", fit.Dropped)
	}
	if strings.Contains(fit.Text, "rule rule") {
		t.Errorf("task_rules block was not removed whole: %q", fit.Text)
	}
}

// Review major: a structured retry sums both paying calls into usage and the model_call event cost.
func TestSlice30Round2StructuredRetryKeepsBothUsagesAndCost(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	short := `{"text":"short"}`
	core := &slice30Round2Core{results: []types.AgentRunResult{
		{StructuredOutputJSON: []byte(long), StopReason: coreadapters.StopReasonCompleted,
			Usage: types.Usage{Model: "m", InputTokens: 100, OutputTokens: 50, CostUSD: 0.25, CostSource: types.CostSourceOpenRouterCost}},
		{StructuredOutputJSON: []byte(short), StopReason: coreadapters.StopReasonCompleted,
			Usage: types.Usage{Model: "m", InputTokens: 10, OutputTokens: 5, CostUSD: 0.75, CostSource: types.CostSourceOpenRouterCost}},
	}}
	sink := &testutil.RecordingEventSink{}
	result, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-two-cost", Model: "m", Prompt: "write JSON"}, "build", "", sink, testutil.FixedClock(), nil, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	if result.Usage.CostUSD != 1.0 || result.Usage.InputTokens != 110 || result.Usage.OutputTokens != 55 {
		t.Errorf("summed usage = %+v, want cost 1.0 and 110/55 tokens", result.Usage)
	}
	modelCalls := 0
	for _, event := range sink.Events {
		if event.Type != "model_call" {
			continue
		}
		modelCalls++
		var data types.ModelCallData
		if json.Unmarshal(event.Data, &data) == nil {
			if data.CostUSD == nil || *data.CostUSD != 1.0 || data.InputTokens != 110 {
				t.Errorf("model_call = %+v, want cost 1.0 and 110 input tokens", data)
			}
		}
	}
	if modelCalls != 1 {
		t.Errorf("expected one model_call event with summed usage, got %d", modelCalls)
	}
}

// Review major: the structured retry's cancellation error is propagated, not swallowed.
func TestSlice30Round2StructuredRetryPropagatesCancel(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	core := &slice30Round2Core{
		results: []types.AgentRunResult{
			{StructuredOutputJSON: []byte(long), StopReason: coreadapters.StopReasonCompleted,
				Usage: types.Usage{Model: "m", InputTokens: 100, OutputTokens: 50, CostUSD: 0.25, CostSource: types.CostSourceOpenRouterCost}},
			{},
		},
		errors: []error{nil, context.Canceled},
	}
	sink := &testutil.RecordingEventSink{}
	_, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-retry-cancel", Model: "m", Prompt: "write JSON"}, "build", "", sink, testutil.FixedClock(), nil, testutil.DiscardLogger())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from the retry, got %T %v", err, err)
	}
	if len(core.requests) != 2 {
		t.Errorf("expected one smaller retry, got %d calls", len(core.requests))
	}
	for _, event := range sink.Events {
		if event.Type != "model_call" {
			continue
		}
		var data types.ModelCallData
		if json.Unmarshal(event.Data, &data) == nil {
			if data.Result != "error" {
				t.Errorf("model_call result = %q, want error", data.Result)
			}
			if data.CostUSD == nil || *data.CostUSD != 0.25 {
				t.Errorf("model_call cost = %v, want first call's 0.25", data.CostUSD)
			}
		}
	}
}

// Review major: the structured retry's thought-too-long error is propagated.
func TestSlice30Round2StructuredRetryPropagatesThoughtTooLong(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	core := &slice30Round2Core{results: []types.AgentRunResult{
		{StructuredOutputJSON: []byte(long), StopReason: coreadapters.StopReasonCompleted},
		{StopReason: coreadapters.StopReasonLength},
	}}
	_, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-retry-thought", Model: "m", Prompt: "write JSON"}, "build", "", &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, testutil.DiscardLogger())
	var limit *sharederrors.ErrThinkingLimitReached
	if !errors.As(err, &limit) || !limit.ThoughtTooLong {
		t.Fatalf("expected thought-too-long error from retry, got %T %v", err, err)
	}
}
