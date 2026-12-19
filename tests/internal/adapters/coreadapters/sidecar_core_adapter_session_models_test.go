package coreadapters_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// sidecarCoreSessionModelsResultJSON is a wire result whose usage carries session_models.
const sidecarCoreSessionModelsResultJSON = `{"session_id":"sess-1","final_text":"done","usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.25,` +
	`"session_models":[{"model":"claude-opus-5-5","input_tokens":122014,"output_tokens":29965,"thinking_tokens":1000,"thinking_tokens_known":true,"cache_read_tokens":62208,"cache_write_tokens":7},` +
	`{"model":"helper/small","input_tokens":500,"output_tokens":20,"thinking_tokens":0,"thinking_tokens_known":true,"cache_read_tokens":0,"cache_write_tokens":0}]},"stop_reason":"completed"}`

// T4: session_models of the wire usage reach the result and the run_finished event.
func TestRunKeepsTheSessionModelsOfTheWireUsage(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: sidecarCoreSessionModelsResultJSON}
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	models := result.Usage.SessionModels
	if len(models) != 2 || models[0].InputTokens != 122014 || models[0].ThinkingTokens != 1000 || models[0].CacheWriteTokens != 7 || models[1].Model != "helper/small" {
		t.Errorf("expected both session models, got %+v", models)
	}
	if !result.Usage.ThinkingTokensKnown || result.Usage.ThinkingTokens != 1000 {
		t.Errorf("expected known thinking tokens 1000, got %+v", result.Usage)
	}
	finished := sidecarCoreLastRunFinished(t, sink.recordedEvents())
	if len(finished.Usage.SessionModels) != 2 {
		t.Errorf("expected the session models in run_finished, got %+v", finished.Usage)
	}
}

// T4: a result without session_models is still valid and has none.
func TestRunWithoutSessionModelsHasNone(t *testing.T) {
	fixture := newSidecarCoreFixture()

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

	if err != nil || len(result.Usage.SessionModels) != 0 {
		t.Errorf("expected no session models and no error, got %+v (%v)", result.Usage.SessionModels, err)
	}
}

// T4: an odd session_models entry (negative tokens, blank model) is a protocol violation naming usage.
func TestRunWithOddSessionModelsIsAProtocolViolation(t *testing.T) {
	testCases := []struct {
		name  string
		entry string
	}{
		{name: "negative input tokens", entry: `{"model":"m","input_tokens":-1,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"cache_write_tokens":0}`},
		{name: "negative thinking tokens", entry: `{"model":"m","input_tokens":1,"output_tokens":0,"thinking_tokens":-3,"cache_read_tokens":0,"cache_write_tokens":0}`},
		{name: "blank model", entry: `{"model":"","input_tokens":1,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"cache_write_tokens":0}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0,"session_models":[` +
				testCase.entry + `]},"stop_reason":"completed"}`}

			_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

			var violationError *sharederrors.ErrSidecarProtocolViolation
			if !errors.As(err, &violationError) || !strings.Contains(err.Error(), "usage") {
				t.Errorf("expected a protocol violation naming usage, got %v", err)
			}
		})
	}
}

// F2: thinking tokens are known only when every session model reported them, and a reported 0 is known.
func TestRunSetsThinkingTokensKnownOnlyWhenEverySessionModelReported(t *testing.T) {
	testCases := []struct {
		name        string
		sessionJSON string
		wantKnown   bool
		wantTokens  int
	}{
		{"reported zero and value", `{"model":"main","input_tokens":10,"output_tokens":20,"thinking_tokens":0,"thinking_tokens_known":true,"cache_read_tokens":0,"cache_write_tokens":0},{"model":"helper","input_tokens":1,"output_tokens":2,"thinking_tokens":5,"thinking_tokens_known":true,"cache_read_tokens":0,"cache_write_tokens":0}`, true, 5},
		{"missing flag is unknown", `{"model":"main","input_tokens":10,"output_tokens":20,"thinking_tokens":0,"cache_read_tokens":0,"cache_write_tokens":0}`, false, 0},
		{"one unknown model makes the total unknown", `{"model":"main","input_tokens":10,"output_tokens":20,"thinking_tokens":3,"thinking_tokens_known":true,"cache_read_tokens":0,"cache_write_tokens":0},{"model":"helper","input_tokens":1,"output_tokens":2,"thinking_tokens":0,"thinking_tokens_known":false,"cache_read_tokens":0,"cache_write_tokens":0}`, false, 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"done","usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.25,"session_models":[` + testCase.sessionJSON + `]},"stop_reason":"completed"}`}
			result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
			if err != nil {
				t.Fatalf("Run error: %v", err)
			}
			if result.Usage.ThinkingTokensKnown != testCase.wantKnown || result.Usage.ThinkingTokens != testCase.wantTokens {
				t.Errorf("thinking known=%v tokens=%d, want known=%v tokens=%d", result.Usage.ThinkingTokensKnown, result.Usage.ThinkingTokens, testCase.wantKnown, testCase.wantTokens)
			}
		})
	}
}
