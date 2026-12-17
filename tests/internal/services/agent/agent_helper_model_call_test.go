package agent_test

import (
	"context"
	"errors"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// newHelperCallAgent builds an agent whose helper calls are recorded in the sink.
func newHelperCallAgent(chatClient *testutil.FakeChatClient, sink types.EventSink) types.AgentService {
	return agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{}),
		Logger: testutil.DiscardLogger(), Memory: newMemoryFixture().service, CurrentTime: testutil.FixedClock(),
		EventSink: sink, EventRunID: func() string { return "run-chat" },
	})
}

// sessionWithTwoRequests is a conversation long enough to summarize.
func sessionWithTwoRequests() *types.Session {
	return &types.Session{ID: "s", Model: "chat-model", TurnCount: 1, Messages: []types.ChatMessage{
		{Role: openrouteradapters.ChatRoleSystem, Content: "system"},
		{Role: openrouteradapters.ChatRoleUser, Content: "the first request"},
		{Role: openrouteradapters.ChatRoleAssistant, Content: "the first answer"},
		{Role: openrouteradapters.ChatRoleUser, Content: "the latest request"},
	}}
}

// S08-018: the two helper calls of a chat session, the summary and the reflection, send one model_call each. The
// result is error when the call failed, and a cost OpenRouter did not send stays unknown.
func TestChatHelperCallsSendOneModelCallEach(t *testing.T) {
	answered := testutil.AssistantText(`{"session_summary": "done", "memory_operations": []}`)
	answered.Usage = types.ChatUsage{PromptTokens: 30, CompletionTokens: 4, CostUSD: 0.02}
	withoutCost := answered
	withoutCost.Usage = types.ChatUsage{PromptTokens: 30, CompletionTokens: 4, CostIsUnknown: true, UnknownCostTokens: 34}
	summarize := func(service types.AgentService) {
		_, _ = service.CompactSession(context.Background(), sessionWithTwoRequests(), requests.CompactConversationRequest{})
	}
	reflect := func(service types.AgentService) {
		_, _ = service.ReflectOnSession(context.Background(), sessionWithTwoRequests(), approveAll())
	}
	testCases := []struct {
		name          string
		role          string
		call          func(service types.AgentService)
		answer        testutil.ScriptedChatCall
		wantResult    string
		costIsUnknown bool
	}{
		{"summary", types.ModelRoleChatSummary, summarize, testutil.ScriptedChatCall{Response: answered}, eventadapters.ModelCallResultOK, false},
		{"summary without a cost", types.ModelRoleChatSummary, summarize, testutil.ScriptedChatCall{Response: withoutCost}, eventadapters.ModelCallResultOK, true},
		{"failed summary", types.ModelRoleChatSummary, summarize, testutil.ScriptedChatCall{Err: errors.New("provider down")}, eventadapters.ModelCallResultError, true},
		{"reflection", types.ModelRoleChatReflection, reflect, testutil.ScriptedChatCall{Response: answered}, eventadapters.ModelCallResultOK, false},
		{"failed reflection", types.ModelRoleChatReflection, reflect, testutil.ScriptedChatCall{Err: errors.New("provider down")}, eventadapters.ModelCallResultError, true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			sink := &testutil.RecordingEventSink{}
			service := newHelperCallAgent(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{testCase.answer}}, sink)

			testCase.call(service)

			modelCall := testutil.RequireOneModelCall(t, sink.Events, testCase.role, eventadapters.ModelProviderOpenRouter, testCase.wantResult)
			if modelCall.Model != "chat-model" || (modelCall.CostUSD == nil) != testCase.costIsUnknown {
				t.Errorf("expected chat-model and cost unknown = %v, got %+v", testCase.costIsUnknown, modelCall)
			}
			if testCase.wantResult == eventadapters.ModelCallResultOK && (modelCall.InputTokens != 30 || modelCall.OutputTokens != 4) {
				t.Errorf("expected 30 and 4 tokens, got %+v", modelCall)
			}
		})
	}
}
