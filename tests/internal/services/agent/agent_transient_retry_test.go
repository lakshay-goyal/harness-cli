package agent_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/testutil"
)

// The trial run: "http2: timeout awaiting response headers" from OpenRouter ended the whole forge session. A
// moment's failure before anything streamed is now tried again; a lasting or non-transient failure still fails.
func TestRunTurnTriesAgainWhenTheModelCallFailsForAMoment(t *testing.T) {
	testCases := []struct {
		name      string
		failures  []error
		wantError bool
	}{
		{name: "one 503 then an answer", failures: []error{&openrouteradapters.ChatStatusError{StatusCode: 503, Body: "busy"}}},
		{name: "a header timeout then an answer", failures: []error{errors.New(`Post "https://openrouter.ai/api/v1/chat/completions": http2: timeout awaiting response headers`)}},
		{name: "a 400 is not tried again", failures: []error{&openrouteradapters.ChatStatusError{StatusCode: 400, Body: "bad request"}}, wantError: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			script := []testutil.ScriptedChatCall{}
			for _, failure := range testCase.failures {
				script = append(script, testutil.ScriptedChatCall{Err: failure})
			}
			script = append(script, testutil.ScriptedChatCall{Response: testutil.AssistantText("done")})
			chatClient := &testutil.FakeChatClient{Script: script}
			AgentService := newTestAgent(chatClient, t.TempDir())
			session := AgentService.NewSession("m")

			err := AgentService.RunTurn(context.Background(), session, "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if (err != nil) != testCase.wantError {
				t.Fatalf("RunTurn() error = %v, want error: %v", err, testCase.wantError)
			}
			if !testCase.wantError && len(chatClient.Requests) != 2 {
				t.Errorf("model calls = %d, want the failed call and one retry", len(chatClient.Requests))
			}
		})
	}
}
