package coreadapters_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/types"
)

// Fix 3: thinking_token_limit reaches the sidecar agent.run params.
func TestSlice27ThinkingTokenLimitReachesSidecarParams(t *testing.T) {
	fixture := newSidecarCoreFixture()
	sink := &sidecarCoreRecordingSink{}
	request := sidecarCoreBuilderRequest()
	request.ThinkingLevel = "high"
	request.ThinkingTokenLimit = 8000

	if _, err := fixture.adapter.Run(context.Background(), request, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}

	params := sidecarCoreDecodeRunParams(t, fixture.client)
	var limit int
	if err := json.Unmarshal(params["thinking_token_limit"], &limit); err != nil || limit != 8000 {
		t.Errorf("thinking_token_limit = %s (%v), want 8000", params["thinking_token_limit"], err)
	}
	var level string
	if err := json.Unmarshal(params["thinking_level"], &level); err != nil || level != "high" {
		t.Errorf("thinking_level = %s, want high", params["thinking_level"])
	}
}

// Fix 5: stop reason length is accepted from the sidecar and reaches the thinking-too-long error.
func TestSlice27LengthStopReasonReachesGoResult(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0},"stop_reason":"length"}`}
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.StopReason != coreadapters.StopReasonLength || !strings.Contains(strings.Join(coreadapters.StopReasons, ","), "length") {
		t.Errorf("expected stop reason length and in StopReasons, got %q %v", result.StopReason, coreadapters.StopReasons)
	}
	_ = types.AgentRunRequest{}
}
