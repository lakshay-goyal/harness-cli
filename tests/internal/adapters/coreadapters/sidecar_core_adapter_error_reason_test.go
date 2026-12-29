package coreadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// 013 SR-1: the host's error_reason tells an answer in the wrong form apart from a provider that does not work. Data
// without it, or without anything readable, stays an ordinary upstream failure.
func TestRunMarksAnUpstreamFailureOfTheAnswerFormat(t *testing.T) {
	const usage = `"usage":{"model":"claude-opus-5-5","input_tokens":900,"output_tokens":100,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.4}`
	testCases := []struct {
		name           string
		data           json.RawMessage
		expectedFormat bool
	}{
		{name: "answer format", data: json.RawMessage(`{"session_id":"sess-9",` + usage + `,"stop_reason":"error","error_reason":"answer_format"}`), expectedFormat: true},
		{name: "no error reason", data: json.RawMessage(`{"session_id":"sess-9",` + usage + `,"stop_reason":"error"}`)},
		{name: "no data", data: nil},
		{name: "unreadable data", data: json.RawMessage(`"text"`)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentRun, "the SDK failed", testCase.data)}

			_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

			var upstreamError *sharederrors.ErrCoreUpstream
			if !errors.As(err, &upstreamError) {
				t.Fatalf("expected ErrCoreUpstream, got %v", err)
			}
			if upstreamError.AnswerFormatFailed != testCase.expectedFormat || upstreamError.Message != "the SDK failed" {
				t.Errorf("expected answer format failed %v with the host's message, got %+v", testCase.expectedFormat, upstreamError)
			}
		})
	}
}
