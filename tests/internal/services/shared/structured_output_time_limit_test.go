package shared_test

import (
	"testing"
	"time"

	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// A design spec arrives whole at the end of the call, so the 45 s silence limit of an easy project cut off a
// working architect (hn-digest trial: "no answer within 45 s on task plan_design").
func TestStructuredOutputCallsGetAtLeastThreeMinutesWithoutText(t *testing.T) {
	structured := types.AgentRunRequest{OutputSchemaJSON: []byte(`{"type":"object"}`)}

	testCases := []struct {
		name    string
		request types.AgentRunRequest
		limit   time.Duration
		want    time.Duration
	}{
		{name: "structured output, short limit", request: structured, limit: 45 * time.Second, want: 180 * time.Second},
		{name: "structured output, longer limit kept", request: structured, limit: 240 * time.Second, want: 240 * time.Second},
		{name: "plain text call keeps its limit", request: types.AgentRunRequest{}, limit: 45 * time.Second, want: 45 * time.Second},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := shared.StructuredOutputTimeLimit(testCase.request, testCase.limit); got != testCase.want {
				t.Errorf("limit = %v, want %v", got, testCase.want)
			}
		})
	}
}
