package openrouteradapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/types"
)

// streamingServer answers every chat call with the given server-sent events and records the last request.
type streamingServer struct {
	events        []string
	status        int
	lastBody      map[string]any
	lastAuthValue string
}

func (server *streamingServer) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, _ := io.ReadAll(request.Body)
	_ = json.Unmarshal(body, &server.lastBody)
	server.lastAuthValue = request.Header.Get(openrouteradapters.AuthorizationHeader)
	if server.status != 0 && server.status != http.StatusOK {
		writer.WriteHeader(server.status)
		_, _ = io.WriteString(writer, `{"error":{"message":"no credits"}}`)
		return
	}
	writer.Header().Set("Content-Type", "text/event-stream")
	for _, event := range server.events {
		_, _ = io.WriteString(writer, event+"\n\n")
	}
}

// startStreamingServer starts the fake OpenRouter and returns a client pointed at it.
func startStreamingServer(t *testing.T, server *streamingServer) types.ChatClient {
	t.Helper()
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	return openrouteradapters.NewChatClient(httpServer.URL, func() (string, error) { return "sk-or-test", nil })
}

func TestStreamChatAssemblesTextReasoningToolCallsAndUsage(t *testing.T) {
	server := &streamingServer{events: []string{
		": OPENROUTER PROCESSING",
		`data: {"choices":[{"delta":{"reasoning":"Plan: ","reasoning_details":[{"type":"reasoning.text","text":"Plan: ","index":0,"format":"anthropic-claude-v1"}]}}]}`,
		`data: {"choices":[{"delta":{"reasoning":"check status.","reasoning_details":[{"type":"reasoning.text","text":"check status.","signature":"sig","index":0}]}}]}`,
		`data: {"choices":[{"delta":{"content":"Checking."}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"project_status","arguments":"{\"a\""}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":":1}"}}]}}]}`,
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":3,"cost":0.004}}`,
		"data: [DONE]",
	}}
	client := startStreamingServer(t, server)
	var streamed []types.ChatDelta

	response, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "claude-opus-5-5", ReasoningEffort: "high",
		Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleUser, Content: "hi"}}}, func(delta types.ChatDelta) { streamed = append(streamed, delta) })

	if err != nil {
		t.Fatalf("StreamChat() error = %v", err)
	}
	if response.Message.Content != "Checking." || response.FinishReason != "tool_calls" || response.Usage.CostUSD != 0.004 {
		t.Fatalf("response = %+v", response)
	}
	if len(response.Message.ToolCalls) != 1 || response.Message.ToolCalls[0].Function.Arguments != `{"a":1}` || response.Message.ToolCalls[0].ID != "call_1" {
		t.Fatalf("tool calls = %+v, want one call with joined arguments", response.Message.ToolCalls)
	}
	details := string(response.Message.ReasoningDetails)
	if !strings.Contains(details, `"text":"Plan: check status."`) || !strings.Contains(details, `"signature":"sig"`) {
		t.Fatalf("reasoning details = %s, want one merged block with its signature", details)
	}
	if len(streamed) != 5 || streamed[0].ReasoningText != "Plan: " || streamed[2].ContentText != "Checking." {
		t.Fatalf("streamed = %+v", streamed)
	}
	// The caller must know that a tool call began, because such a call may not be made again (013 AL-2).
	toolCallPiece := types.ChatDelta{HasToolCallPiece: true}
	if streamed[2].HasToolCallPiece || streamed[3] != toolCallPiece || streamed[4] != toolCallPiece {
		t.Fatalf("streamed = %+v, want the two pieces of the tool call at the end", streamed)
	}
	if server.lastAuthValue != "Bearer sk-or-test" || server.lastBody["model"] != "anthropic/claude-opus-5.5" || server.lastBody["stream"] != any(true) {
		t.Fatalf("request auth = %q, body = %v", server.lastAuthValue, server.lastBody)
	}
	if reasoning, _ := server.lastBody["reasoning"].(map[string]any); reasoning["effort"] != "high" {
		t.Fatalf("reasoning = %v, want effort high", server.lastBody["reasoning"])
	}
}

func TestStreamChatLeavesReasoningOutWhenItIsOff(t *testing.T) {
	server := &streamingServer{events: []string{`data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "data: [DONE]"}}
	client := startStreamingServer(t, server)

	_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	if err != nil {
		t.Fatalf("StreamChat() error = %v", err)
	}
	if _, present := server.lastBody["reasoning"]; present {
		t.Fatalf("body = %v, want no reasoning field", server.lastBody)
	}
}

func TestStreamChatReturnsTheStatusErrorWithItsBody(t *testing.T) {
	client := startStreamingServer(t, &streamingServer{status: http.StatusPaymentRequired})

	_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	var statusError *openrouteradapters.ChatStatusError
	if !errors.As(err, &statusError) || statusError.StatusCode != http.StatusPaymentRequired || !strings.Contains(statusError.Body, "no credits") {
		t.Fatalf("StreamChat() error = %v, want ChatStatusError 402 with the body", err)
	}
}

func TestStreamChatReturnsAnErrorSentInsideTheStream(t *testing.T) {
	client := startStreamingServer(t, &streamingServer{events: []string{`data: {"error":{"message":"provider overloaded"}}`}})

	_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	var streamError *openrouteradapters.ChatStreamError
	if !errors.As(err, &streamError) || !strings.Contains(err.Error(), "provider overloaded") {
		t.Fatalf("StreamChat() error = %v, want ChatStreamError", err)
	}
}

func TestStreamChatStopsBeforeSendingWhenNoKeyIsSaved(t *testing.T) {
	notLoggedIn := errors.New("not logged in")
	client := openrouteradapters.NewChatClient("http://127.0.0.1:1", func() (string, error) { return "", notLoggedIn })

	_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	if !errors.Is(err, notLoggedIn) {
		t.Fatalf("StreamChat() error = %v, want the key error unchanged", err)
	}
}

func TestStreamChatRefusesAStreamCutOffBeforeTheEnd(t *testing.T) {
	client := startStreamingServer(t, &streamingServer{events: []string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"run_build","arguments":"{\"a"}}]}}]}`,
	}})

	_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	var streamError *openrouteradapters.ChatStreamError
	if !errors.As(err, &streamError) {
		t.Fatalf("StreamChat() error = %v, want ChatStreamError for a cut stream", err)
	}
}

func TestStreamChatGivesAnIdToAToolCallSentWithout(t *testing.T) {
	client := startStreamingServer(t, &streamingServer{events: []string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":2,"function":{"name":"run_build","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`,
		"data: [DONE]",
	}})

	response, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	if err != nil || len(response.Message.ToolCalls) != 1 || response.Message.ToolCalls[0].ID != "call_2" {
		t.Fatalf("err = %v, tool calls = %+v; want id call_2", err, response.Message.ToolCalls)
	}
}

func TestStreamChatNeverSendsTheKeyOverPlainHTTPToAnotherComputer(t *testing.T) {
	keyRead := false
	client := openrouteradapters.NewChatClient("http://example.com/api", func() (string, error) { keyRead = true; return "sk-or-test", nil })

	_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	var streamError *openrouteradapters.ChatStreamError
	if !errors.As(err, &streamError) || keyRead {
		t.Fatalf("StreamChat() error = %v, key read = %v; want a refusal before the key is read", err, keyRead)
	}
}

// 012 slice 1, T6: a usage without a cost has an unknown price, and a reported cost of 0 is really free.
func TestStreamChatKeepsAMissingCostApartFromAFreeCall(t *testing.T) {
	testCases := []struct {
		name            string
		usageJSON       string
		expectedUnknown int
	}{
		{name: "no cost", usageJSON: `{"prompt_tokens":12,"completion_tokens":3}`, expectedUnknown: 15},
		{name: "a free model", usageJSON: `{"prompt_tokens":12,"completion_tokens":3,"cost":0}`, expectedUnknown: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := startStreamingServer(t, &streamingServer{events: []string{
				`data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":` + testCase.usageJSON + `}`, "data: [DONE]"}})

			response, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

			if err != nil || response.Usage.UnknownCostTokens != testCase.expectedUnknown || response.Usage.CostUSD != 0 {
				t.Errorf("expected %d tokens without a price, got %+v (%v)", testCase.expectedUnknown, response.Usage, err)
			}
		})
	}
}

// NIT: provider reasoning tokens, top-level or nested, are mapped to thinking_tokens; absent stays unknown.
func TestStreamChatMapsReportedReasoningTokens(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		usage string
		want  int
		known bool
	}{
		{"nested completion_tokens_details", `{"prompt_tokens":10,"completion_tokens":20,"cost":0.01,"completion_tokens_details":{"reasoning_tokens":7}}`, 7, true},
		{"top-level reasoning_tokens", `{"prompt_tokens":10,"completion_tokens":20,"cost":0.01,"reasoning_tokens":9}`, 9, true},
		{"not reported", `{"prompt_tokens":10,"completion_tokens":20,"cost":0.01}`, 0, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			server := &streamingServer{events: []string{
				`data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":` + testCase.usage + `}`,
				"data: [DONE]",
			}}
			client := startStreamingServer(t, server)
			response, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})
			if err != nil {
				t.Fatalf("StreamChat error: %v", err)
			}
			if response.Usage.ThinkingTokens != testCase.want || response.Usage.ThinkingTokensKnown != testCase.known {
				t.Errorf("thinking tokens = %d known=%v, want %d known=%v", response.Usage.ThinkingTokens, response.Usage.ThinkingTokensKnown, testCase.want, testCase.known)
			}
		})
	}
}
