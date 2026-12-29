package testutil_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// userMessage is one message of the person.
func userMessage(text string) types.ChatMessage {
	return types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: text}
}

// assistantCalls is one assistant message that calls a tool once per id.
func assistantCalls(callIDs ...string) types.ChatMessage {
	message := types.ChatMessage{Role: openrouteradapters.ChatRoleAssistant}
	for _, callID := range callIDs {
		message.ToolCalls = append(message.ToolCalls, types.ChatToolCall{ID: callID, Type: "function"})
	}
	return message
}

// toolResult is the result of one tool call.
func toolResult(callID string) types.ChatMessage {
	return types.ChatMessage{Role: openrouteradapters.ChatRoleTool, ToolCallID: callID, Content: "ok"}
}

// sendToFake sends one conversation to a fake and returns its answer.
func sendToFake(client *testutil.FakeChatClient, messages []types.ChatMessage) (types.ChatResponse, error) {
	return client.StreamChat(context.Background(), types.ChatRequest{Messages: messages}, func(types.ChatDelta) {})
}

func TestFakeChatClientRefusesAConversationARealProviderWouldRefuse(t *testing.T) {
	testCases := []struct {
		name     string
		messages []types.ChatMessage
		wantText string
	}{
		{"a call without a result before the next user message",
			[]types.ChatMessage{userMessage("go"), assistantCalls("a", "b"), toolResult("a"), userMessage("next")},
			`messages[3]: tool call "b" has no result before this message`},
		{"a call without a result before the next assistant message",
			[]types.ChatMessage{userMessage("go"), assistantCalls("a"), assistantCalls("b"), toolResult("b")},
			`messages[2]: tool call "a" has no result before this message`},
		{"a call without a result at the end",
			[]types.ChatMessage{userMessage("go"), assistantCalls("a")},
			`messages[1]: tool call "a" has no result before the end of the conversation`},
		{"a result without a call",
			[]types.ChatMessage{userMessage("go"), toolResult("a")},
			`messages[1]: the tool result "a" answers no open tool call of the assistant message before it`},
		{"a result of an older call",
			[]types.ChatMessage{userMessage("go"), assistantCalls("a"), toolResult("a"), assistantCalls("b"), toolResult("a")},
			`messages[4]: the tool result "a" answers no open tool call of the assistant message before it`},
		{"two results for one call",
			[]types.ChatMessage{userMessage("go"), assistantCalls("a"), toolResult("a"), toolResult("a")},
			`messages[3]: the tool result "a" answers no open tool call of the assistant message before it`},
		{"a call id used again in a later answer",
			[]types.ChatMessage{userMessage("go"), assistantCalls("a"), toolResult("a"), assistantCalls("a"), toolResult("a")},
			`messages[3]: the tool call id "a" is used more than once`},
		{"a call id used twice in one answer",
			[]types.ChatMessage{userMessage("go"), assistantCalls("a", "a"), toolResult("a"), toolResult("a")},
			`messages[1]: the tool call id "a" is used more than once`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := &testutil.FakeChatClient{}

			_, err := sendToFake(client, testCase.messages)

			var statusError *openrouteradapters.ChatStatusError
			if !errors.As(err, &statusError) || statusError.StatusCode != http.StatusBadRequest {
				t.Fatalf("error = %v, want a ChatStatusError with HTTP 400", err)
			}
			if !strings.Contains(err.Error(), testCase.wantText) {
				t.Errorf("error = %q, want it to hold %q", err, testCase.wantText)
			}
			if len(client.Requests) != 1 {
				t.Errorf("recorded %d requests, want the refused one too", len(client.Requests))
			}
		})
	}
}

func TestFakeChatClientAnswersAConversationWithOneResultPerCall(t *testing.T) {
	client := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("hello")}}}

	// The results of one answer may come in any order.
	response, err := sendToFake(client, []types.ChatMessage{
		{Role: openrouteradapters.ChatRoleSystem, Content: "rules"}, userMessage("go"),
		assistantCalls("a", "b"), toolResult("b"), toolResult("a"),
		assistantCalls("c"), toolResult("c"), userMessage("next"),
	})

	if err != nil || response.Message.Content != "hello" {
		t.Errorf("answer = %q, %v; want the scripted answer", response.Message.Content, err)
	}
}

func TestFakeChatClientFailsWhenItsScriptIsEmpty(t *testing.T) {
	fallback := testutil.ScriptedChatCall{Response: testutil.AssistantText("again")}
	testCases := []struct {
		name     string
		fallback *testutil.ScriptedChatCall
		wantText string // "" when the call must succeed
	}{
		{"without a fallback", nil, "no answer for model call 2"},
		{"with a fallback", &fallback, ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("one")}}, Fallback: testCase.fallback}
			messages := []types.ChatMessage{userMessage("go")}

			_, firstError := sendToFake(client, messages)
			response, secondError := sendToFake(client, messages)

			if firstError != nil {
				t.Fatalf("first call: error = %v, want the scripted answer", firstError)
			}
			if testCase.wantText == "" {
				if secondError != nil || response.Message.Content != "again" {
					t.Errorf("answer = %q, %v; want the fallback", response.Message.Content, secondError)
				}
				return
			}
			if secondError == nil || !strings.Contains(secondError.Error(), testCase.wantText) {
				t.Errorf("error = %v, want it to hold %q", secondError, testCase.wantText)
			}
		})
	}
}
