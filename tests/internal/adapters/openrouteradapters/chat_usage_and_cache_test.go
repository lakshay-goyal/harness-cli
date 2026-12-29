package openrouteradapters_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/types"
)

// 013 MS-4, OB-2: what a call used and its id are returned with an error too, and an answer without a cost has an
// unknown cost, not a cost of $0.
func TestStreamChatReturnsTheUsageAndTheIDOfEveryAnswerThatBegan(t *testing.T) {
	usageEvent := `data: {"id":"gen-1","choices":[],"usage":{"prompt_tokens":12,"completion_tokens":3,"cost":0.02}}`
	textEvent := `data: {"id":"gen-1","choices":[{"delta":{"content":"Half"}}]}`
	unknownCost := types.ChatUsage{CostIsUnknown: true}
	testCases := []struct {
		name      string
		events    []string
		wantError bool
		wantUsage types.ChatUsage
		wantID    string
	}{
		{name: "usage, then an error", events: []string{usageEvent, `data: {"error":{"code":502,"message":"provider died"}}`},
			wantError: true, wantUsage: types.ChatUsage{PromptTokens: 12, CompletionTokens: 3, CostUSD: 0.02}, wantID: "gen-1"},
		{name: "text, then an error", events: []string{textEvent, `data: {"error":{"code":502,"message":"provider died"}}`},
			wantError: true, wantUsage: unknownCost, wantID: "gen-1"},
		{name: "text, then the stream ends", events: []string{textEvent}, wantError: true, wantUsage: unknownCost, wantID: "gen-1"},
		{name: "a good answer without a usage", events: []string{textEvent, `data: {"id":"gen-1","choices":[{"delta":{},"finish_reason":"stop"}]}`, "data: [DONE]"},
			wantUsage: unknownCost, wantID: "gen-1"},
		{name: "a good answer with a usage", events: []string{textEvent, usageEvent, "data: [DONE]"},
			wantUsage: types.ChatUsage{PromptTokens: 12, CompletionTokens: 3, CostUSD: 0.02}, wantID: "gen-1"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := startStreamingServer(t, &streamingServer{events: testCase.events})

			response, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

			if (err != nil) != testCase.wantError {
				t.Fatalf("StreamChat() error = %v, want an error: %v", err, testCase.wantError)
			}
			if response.Usage != testCase.wantUsage || response.GenerationID != testCase.wantID {
				t.Errorf("usage = %+v, id = %q; want %+v and %q", response.Usage, response.GenerationID, testCase.wantUsage, testCase.wantID)
			}
		})
	}
}

// 013 MS-4: a refused call and a call that never connected cost nothing, so their usage stays empty.
func TestStreamChatReportsNoUsageForACallThatGotNoAnswer(t *testing.T) {
	refusing := startStreamingServer(t, &streamingServer{status: http.StatusTooManyRequests})
	unreachable := openrouteradapters.NewChatClient("http://127.0.0.1:1", func() (string, error) { return "sk-or-test", nil })
	for name, client := range map[string]types.ChatClient{"refused": refusing, "not connected": unreachable} {
		t.Run(name, func(t *testing.T) {
			response, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

			if err == nil || response.Usage != (types.ChatUsage{}) {
				t.Errorf("error = %v, usage = %+v; want an error and an empty usage", err, response.Usage)
			}
		})
	}
}

// 013 MS-4: a stopped answer and a silent one may be billed, so their cost is unknown.
func TestStreamChatMarksAStoppedAndASilentAnswerAsAnUnknownCost(t *testing.T) {
	httpServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, "data: {\"id\":\"gen-1\",\"choices\":[{\"delta\":{\"content\":\"Half\"}}]}\n\n")
		writer.(http.Flusher).Flush()
		<-request.Context().Done()
	}))
	t.Cleanup(httpServer.Close)
	readKey := func() (string, error) { return "sk-or-test", nil }

	stopContext, stop := context.WithCancel(context.Background())
	defer stop()
	stopped, stoppedError := openrouteradapters.NewChatClient(httpServer.URL, readKey).
		StreamChat(stopContext, types.ChatRequest{Model: "m"}, func(types.ChatDelta) { stop() })
	silent, silentError := openrouteradapters.NewChatClientWithIdleLimit(httpServer.URL, readKey, 50*time.Millisecond).
		StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	if stoppedError == nil || !stopped.Usage.CostIsUnknown || stopped.GenerationID != "gen-1" {
		t.Errorf("stopped: error = %v, response = %+v; want an unknown cost and the id", stoppedError, stopped)
	}
	if silentError == nil || !silent.Usage.CostIsUnknown || silent.GenerationID != "gen-1" {
		t.Errorf("silent: error = %v, response = %+v; want an unknown cost and the id", silentError, silent)
	}
}

// markedPaths lists where a request body holds a cache mark: "system", "tool:<name>" or "message:<index>".
func markedPaths(t *testing.T, body map[string]any) []string {
	t.Helper()
	paths := []string{}
	tools, _ := body["tools"].([]any)
	for _, tool := range tools {
		fields := tool.(map[string]any)
		if fields["cache_control"] != nil {
			paths = append(paths, "tool:"+fields["function"].(map[string]any)["name"].(string))
		}
	}
	for index, message := range body["messages"].([]any) {
		parts, isMarked := message.(map[string]any)["content"].([]any)
		if !isMarked {
			continue
		}
		part := parts[0].(map[string]any)
		mark, _ := part["cache_control"].(map[string]any)
		if len(parts) != 1 || part["type"] != "text" || part["text"] == "" || mark["type"] != "ephemeral" {
			t.Errorf("message %d has the content %v, want one marked text part", index, parts)
		}
		paths = append(paths, "message:"+string(rune('0'+index)))
	}
	return paths
}

// 013 PC-1: Anthropic models read a repeated conversation at the lower cache price only when the request marks it.
func TestStreamChatAsksForCachingOnlyInAnthropicConversations(t *testing.T) {
	tools := []types.ToolDefinition{
		openrouteradapters.NewToolDefinition("show_spec", "shows", json.RawMessage(`{}`)),
		openrouteradapters.NewToolDefinition("run_build", "builds", json.RawMessage(`{}`)),
	}
	system := types.ChatMessage{Role: openrouteradapters.ChatRoleSystem, Content: "system"}
	user := types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: "hi"}
	toolCall := types.ChatMessage{Role: openrouteradapters.ChatRoleAssistant, ToolCalls: []types.ChatToolCall{{ID: "call_1", Type: "function"}}}
	toolResult := types.ChatMessage{Role: openrouteradapters.ChatRoleTool, ToolCallID: "call_1", Content: "4 nodes"}
	emptyResult := types.ChatMessage{Role: openrouteradapters.ChatRoleTool, ToolCallID: "call_1"}
	testCases := []struct {
		name     string
		model    string
		messages []types.ChatMessage
		tools    []types.ToolDefinition
		want     []string
	}{
		{"a Forge id of an Anthropic model", "claude-opus-5-5", []types.ChatMessage{system, user}, tools, []string{"tool:run_build", "message:0", "message:1"}},
		{"after a tool result", "anthropic/claude-sonnet-5.5", []types.ChatMessage{system, user, toolCall, toolResult}, tools, []string{"tool:run_build", "message:0", "message:3"}},
		{"an empty last message cannot hold a mark", "anthropic/claude-sonnet-5.5", []types.ChatMessage{system, user, toolCall, emptyResult}, tools, []string{"tool:run_build", "message:0", "message:1"}},
		{"another company's model", "deepseek/deepseek-v4.1-flash", []types.ChatMessage{system, user}, tools, []string{}},
		{"a summary has no tools", "claude-opus-5-5", []types.ChatMessage{system, user}, nil, []string{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server := &streamingServer{events: []string{`data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "data: [DONE]"}}
			client := startStreamingServer(t, server)
			lastMessage := testCase.messages[len(testCase.messages)-1]

			_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: testCase.model, Messages: testCase.messages, Tools: testCase.tools}, func(types.ChatDelta) {})

			if err != nil {
				t.Fatalf("StreamChat() error = %v", err)
			}
			if marks := markedPaths(t, server.lastBody); !slices.Equal(marks, testCase.want) {
				t.Errorf("marks = %q, want %q", marks, testCase.want)
			}
			sentMessages := server.lastBody["messages"].([]any)
			lastSent := sentMessages[len(sentMessages)-1].(map[string]any)
			if len(sentMessages) != len(testCase.messages) || lastSent["role"] != lastMessage.Role {
				t.Errorf("sent %d messages and the last one is %v, want all of them in order", len(sentMessages), lastSent)
			}
			if lastMessage.ToolCallID != "" && lastSent["tool_call_id"] != lastMessage.ToolCallID {
				t.Errorf("tool call id = %v, want %s", lastSent["tool_call_id"], lastMessage.ToolCallID)
			}
		})
	}
}
