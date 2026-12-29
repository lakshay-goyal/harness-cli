package agent_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/requests"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// modelWindows is a model list that knows only context windows, by model id.
type modelWindows struct {
	fakeSessionModelPrices
	tokensByModel map[string]int
}

func (windows *modelWindows) FindModelPrice(model string) (types.ModelListPrice, bool) {
	tokens, found := windows.tokensByModel[model]
	return types.ModelListPrice{Model: model, ContextWindowTokens: tokens}, found
}

// newAgentWithWindows builds an agent whose window setting and model list are given.
func newAgentWithWindows(chatClient *testutil.FakeChatClient, setting int, tokensByModel map[string]int) *agent.AgentServiceImpl {
	return agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: &recordingToolRunner{}, Logger: testutil.DiscardLogger(), Memory: newMemoryFixture().service,
		ContextWindowTokens: setting, CurrentTime: testutil.FixedClock(), ModelPrices: &modelWindows{tokensByModel: tokensByModel},
	}).(*agent.AgentServiceImpl)
}

// conversationWithOldResults is a conversation of the given size with old tool results that can be cleared.
func conversationWithOldResults(model string, promptTokens int) *types.Session {
	session := &types.Session{ID: "s", Model: model, Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}}
	for _, callID := range []string{"old_1", "old_2", "new_1", "new_2", "new_3", "new_4"} {
		session.Messages = append(session.Messages, toolExchange(callID, "show_spec", callID+strings.Repeat("x", 30000))...)
	}
	session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: "go on"})
	session.LastPromptTokens = promptTokens
	return session
}

// hasClearedResults reports whether an old tool result was cleared.
func hasClearedResults(session *types.Session) bool {
	return strings.HasPrefix(session.Messages[2].Content, agent.ClearedToolResultStart)
}

// 013 CO-3: the window is the smaller of the setting and the model's own window, up to a limit for very large models.
// An unknown window means the setting. The two old results are cleared at half of a window of 128,000 tokens or less, and at
// three quarters of a larger one, because they free too little of it.
func TestTheContextWindowFollowsTheModel(t *testing.T) {
	windows := map[string]int{"small": 100000, "small-free:free": 100000, "large": 1000000, "no-window": 0}
	testCases := []struct {
		name       string
		model      string
		setting    int
		usedTokens int
		wantClear  bool
	}{
		{"a small model below half", "small", 128000, 49000, false},
		{"a small model at half", "small", 128000, 50000, true},
		{"a routing suffix that the list does not name", "small:nitro", 128000, 50000, true},
		{"a listed variant", "small-free:free", 128000, 50000, true},
		{"a large model is bounded by the setting", "large", 128000, 63000, false},
		{"a large model at half of the setting", "large", 128000, 64000, true},
		{"the setting can be smaller than the model", "small", 64000, 45000, true},
		{"a very large model has an upper limit", "large", 1000000, agent.MaxContextWindowTokens * 3 / 4, true},
		{"below the upper limit", "large", 1000000, agent.MaxContextWindowTokens*3/4 - 1000, false},
		{"a listed model without a window", "no-window", 128000, 63000, false},
		{"an unknown model uses the setting", "unknown", 1000000, 740000, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newAgentWithWindows(&testutil.FakeChatClient{}, testCase.setting, windows)
			session := conversationWithOldResults(testCase.model, testCase.usedTokens)

			service.ManageContext(context.Background(), session, &types.TurnRecord{SummaryAttempted: true})

			if hasClearedResults(session) != testCase.wantClear {
				t.Errorf("old results cleared = %v, want %v", hasClearedResults(session), testCase.wantClear)
			}
		})
	}
}

// 013 CO-3: after /model the same conversation is measured with the new model's window.
func TestALargerModelLeavesTheSameConversationAlone(t *testing.T) {
	service := newAgentWithWindows(&testutil.FakeChatClient{}, 128000, map[string]int{"small": 32000, "large": 200000})
	session := conversationWithOldResults("large", 0) // about 45,000 tokens

	service.ManageContext(context.Background(), session, &types.TurnRecord{SummaryAttempted: true})
	clearedForTheLargeModel := hasClearedResults(session)
	session.Model = "small"
	service.ManageContext(context.Background(), session, &types.TurnRecord{SummaryAttempted: true})

	if clearedForTheLargeModel || !hasClearedResults(session) {
		t.Errorf("cleared for the large model = %v, for the small one = %v; want only the small one", clearedForTheLargeModel, hasClearedResults(session))
	}
}

// 013 CO-3: what /compact keeps and what a summary call may hold follow the model too.
func TestCompactingForASmallModelFitsItsWindow(t *testing.T) {
	const window = 10000
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("the summary")}}}
	service := newAgentWithWindows(chatClient, 128000, map[string]int{"small": window})
	session := conversationWithOldResults("small", 0)
	session.Messages = append(session.Messages[:1], append([]types.ChatMessage{
		{Role: openrouteradapters.ChatRoleUser, Content: "THE FIRST REQUEST"},
		{Role: openrouteradapters.ChatRoleUser, Content: strings.Repeat("words ", 6000)},
		{Role: openrouteradapters.ChatRoleUser, Content: "THE LAST WORDS " + strings.Repeat("words ", 2000)}}, session.Messages[1:]...)...)

	_, err := service.CompactSession(context.Background(), session, requests.CompactConversationRequest{Focus: "THE FOCUS"})

	if err != nil || len(chatClient.Requests) != 1 {
		t.Fatalf("error = %v, model calls = %d; want one summary", err, len(chatClient.Requests))
	}
	sent := ""
	for _, message := range chatClient.Requests[0].Messages {
		sent += message.Content
	}
	if len(sent)/4 > window {
		t.Errorf("the summary call holds about %d tokens, want less than %d", len(sent)/4, window)
	}
	for _, kept := range []string{"THE FIRST REQUEST", agent.TranscriptCutNotice, "THE FOCUS"} {
		if !strings.Contains(sent, kept) {
			t.Errorf("the summary call does not hold %q", kept)
		}
	}
	// The newest tool result is larger than a tenth of the small window, so only the latest request stays.
	if len(session.Messages) != 3 || session.Messages[2].Content != "go on" {
		t.Errorf("messages after /compact = %d, want the system prompt, the summary and the latest request", len(session.Messages))
	}
}

// 013 CO-3: what an automatic summary keeps follows the model: 9,600 tokens here, not 38,400.
func TestAnAutomaticSummaryKeepsWhatFitsASmallModel(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("the summary")}}}
	service := newAgentWithWindows(chatClient, 128000, map[string]int{"small": 32000})
	session := conversationWithOldResults("small", 0)

	service.ManageContext(context.Background(), session, &types.TurnRecord{})

	if session.CompactionCount != 1 || len(session.Messages) != 5 || session.Messages[3].ToolCallID != "new_4" {
		t.Errorf("compactions = %d, messages = %d; want the system prompt, the summary, the newest tool call with its result and the latest request",
			session.CompactionCount, len(session.Messages))
	}
}

// 013 CO-3: the conversation sent to the reflection fits the small model too.
func TestTheReflectionFitsASmallModel(t *testing.T) {
	const window = 32000
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Response: testutil.AssistantText(`{"session_summary": "s", "memory_operations": []}`)}}}
	service := newAgentWithWindows(chatClient, 128000, map[string]int{"small": window})
	session := longConversation()
	session.Model = "small"
	session.TurnCount = 1

	_, err := service.ReflectOnSession(context.Background(), session, approveAll())

	if err != nil || len(chatClient.Requests) != 1 {
		t.Fatalf("error = %v, model calls = %d; want one reflection", err, len(chatClient.Requests))
	}
	if sent := chatClient.Requests[0].Messages[1].Content; len(sent)/4 > window || !strings.Contains(sent, agent.ReflectionTranscriptCutNotice) {
		t.Errorf("the reflection holds about %d tokens, want a cut conversation of less than %d", len(sent)/4, window)
	}
}

// tooLong is how a provider refuses a conversation that does not fit.
var tooLong = &openrouteradapters.ChatStatusError{StatusCode: 400, Body: `{"error":{"code":400,"message":"This endpoint's maximum context length is 32000 tokens. However, you requested about 39800 tokens."}}`}

// 013 RE-2: Forge makes the conversation shorter and asks once more: refusal, summary, answer.
func TestRunTurnCompactsOnceWhenTheConversationIsTooLong(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Err: tooLong}, {Response: testutil.AssistantText("the summary")}, {Response: testutil.AssistantText("done")}, {Response: testutil.AssistantText("the second summary")}, {Response: testutil.AssistantText("done again")}}}
	service := newAgentWithWindows(chatClient, 128000, nil)
	session := longConversation()

	err := service.RunTurn(context.Background(), session, "THE LATEST REQUEST", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || len(chatClient.Requests) != 3 {
		t.Fatalf("error = %v, model calls = %d; want the refusal, the summary and the answer", err, len(chatClient.Requests))
	}
	if chatClient.Requests[1].Messages[0].Content != assets.AgentCompactionPrompt || session.CompactionCount != 1 {
		t.Errorf("second call = %.60q, compactions = %d; want one summary", chatClient.Requests[1].Messages[0].Content, session.CompactionCount)
	}
	retried := chatClient.Requests[2].Messages
	if !strings.HasPrefix(retried[1].Content, agent.SummaryMessageStart) || !strings.Contains(retried[len(retried)-1].Content, "THE LATEST REQUEST") {
		t.Errorf("messages of the second try = %d, want the summary first and the request kept", len(retried))
	}

	// The model's smaller window is remembered: the same size is compacted before the next call, without a refusal.
	session = longConversation()
	_ = service.RunTurn(context.Background(), session, "go on", &testutil.FakeQuestionPrompter{}, &recordingObserver{})
	if session.CompactionCount != 1 || chatClient.Requests[3].Messages[0].Content != assets.AgentCompactionPrompt {
		t.Errorf("compactions = %d, want one before the model refuses again", session.CompactionCount)
	}
}

// longConversation is about 39,000 tokens of the person's words, well below the default window.
func longConversation() *types.Session {
	return conversationOfWords(2600)
}

// conversationOfWords is ten messages of the person. Every word is six characters, so 100 words each are 1,500 tokens.
func conversationOfWords(wordsPerMessage int) *types.Session {
	session := &types.Session{ID: "s", Model: "m", Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}}
	for range 10 {
		session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: strings.Repeat("words ", wordsPerMessage)})
	}
	return session
}

// bigResultRunner is a toolbox whose every result is large and different.
type bigResultRunner struct{ recordingToolRunner }

func (tools *bigResultRunner) Run(_ context.Context, call types.ToolCall, _ types.Prompter) types.ToolResult {
	return types.ToolResult{Text: call.ID + strings.Repeat("x", 30000)}
}

// 013 RE-2: in the first turn nothing can be summarized, so only moving or clearing old tool results can help.
func TestRunTurnShortensOldToolResultsWhenNothingCanBeSummarized(t *testing.T) {
	sixCalls := testutil.AssistantToolCall("call_1", "show_spec", `{}`)
	for _, callID := range []string{"call_2", "call_3", "call_4", "call_5", "call_6"} {
		sixCalls.Message.ToolCalls = append(sixCalls.Message.ToolCalls, testutil.AssistantToolCall(callID, "show_spec", `{}`).Message.ToolCalls...)
	}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: sixCalls}, {Err: tooLong}, {Response: testutil.AssistantText("done")}}}
	service := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: &bigResultRunner{}, Logger: testutil.DiscardLogger()})
	session := service.NewSession("m")

	err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || len(chatClient.Requests) != 3 || session.CompactionCount != 0 {
		t.Fatalf("error = %v, model calls = %d, summaries = %d; want the tool calls, the refusal and the answer", err, len(chatClient.Requests), session.CompactionCount)
	}
	for index, result := range toolResultTexts(session) {
		wasCleared := strings.HasPrefix(result, agent.ClearedToolResultStart)
		if isOld := index < 6-agent.RecentToolResultsKept; wasCleared != isOld {
			t.Errorf("result %d cleared = %v, want %v", index+1, wasCleared, isOld)
		}
	}
}

// 013 RE-2: the summary after a refusal is the only one of the turn, also when it leaves the conversation nearly full.
func TestRunTurnSummarizesOnlyOnceAfterARefusal(t *testing.T) {
	longSummary := testutil.AssistantText(strings.Repeat("summary ", 10000))
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Err: tooLong}, {Response: longSummary}, toolCallAnswer("call_1", "show_spec", `{}`), {Response: testutil.AssistantText("done")}}}
	service := newAgentWithWindows(chatClient, 128000, nil)
	session := longConversation()

	err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || len(chatClient.Requests) != 4 || session.CompactionCount != 1 {
		t.Errorf("error = %v, model calls = %d, summaries = %d; want 4 calls and one summary", err, len(chatClient.Requests), session.CompactionCount)
	}
}

// 013 RE-2: a refusal of a small conversation never leaves a window below 8,000 tokens. Three quarters of it, 6,000
// tokens, is where a summary starts.
func TestALoweredWindowIsNeverTooSmall(t *testing.T) {
	testCases := []struct {
		name            string
		wordsPerMessage int
		wantSummaries   int
	}{
		{"3,750 tokens fit", 250, 0},
		{"6,900 tokens do not", 460, 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: tooLong}}, Fallback: &testutil.ScriptedChatCall{Response: testutil.AssistantText("done")}}
			service := newAgentWithWindows(chatClient, 128000, nil)
			if err := service.RunTurn(context.Background(), conversationOfWords(200), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
				t.Fatalf("RunTurn() error = %v, want the shorter conversation answered", err)
			}
			session := conversationOfWords(testCase.wordsPerMessage)

			service.ManageContext(context.Background(), session, &types.TurnRecord{})

			if session.CompactionCount != testCase.wantSummaries {
				t.Errorf("summaries = %d, want %d", session.CompactionCount, testCase.wantSummaries)
			}
		})
	}
}

// 013 RE-2: the second refusal of a turn is an error that says what helps, also when it comes in a later step.
func TestRunTurnStopsWhenCompactingDoesNotHelp(t *testing.T) {
	testCases := []struct {
		name      string
		session   *types.Session
		script    []testutil.ScriptedChatCall
		wantCalls int
	}{
		{"refused again", longConversation(), []testutil.ScriptedChatCall{{Err: tooLong}, {Response: testutil.AssistantText("the summary")}, {Err: tooLong}}, 3},
		{"refused again after a tool call", longConversation(), []testutil.ScriptedChatCall{{Err: tooLong}, {Response: testutil.AssistantText("the summary")},
			toolCallAnswer("call_1", "show_spec", `{}`), {Err: tooLong}}, 4},
		{"nothing to shorten", &types.Session{Model: "m", Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}},
			[]testutil.ScriptedChatCall{{Err: tooLong}}, 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: testCase.script}
			service := newAgentWithWindows(chatClient, 128000, nil)

			err := service.RunTurn(context.Background(), testCase.session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			var conversationTooLong *agenterrors.ErrConversationTooLong
			if !errors.As(err, &conversationTooLong) || len(chatClient.Requests) != testCase.wantCalls {
				t.Fatalf("error = %v after %d calls, want ErrConversationTooLong after %d", err, len(chatClient.Requests), testCase.wantCalls)
			}
			if !strings.Contains(err.Error(), `type "continue"`) || !strings.Contains(err.Error(), "/model") || sharederrors.ExitCodeFor(err) != 9 {
				t.Errorf("error = %v with exit code %d, want both ways out and exit code 9", err, sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// The error says to type "continue", because that works also when the long part is the turn itself, where /compact cannot
// summarize anything: the new prompt is then the latest request, and the whole old turn can be summarized.
func TestContinueShortensATurnThatWasTooLong(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		toolCallAnswer("call_1", "show_spec", `{}`), {Err: tooLong},
		{Response: testutil.AssistantText("the summary")}, {Response: testutil.AssistantText("done")}}}
	service := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: &bigResultRunner{}, Logger: testutil.DiscardLogger()})
	session := &types.Session{ID: "s", Model: "m", Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}}

	firstError := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})
	secondError := service.RunTurn(context.Background(), session, "continue", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var conversationTooLong *agenterrors.ErrConversationTooLong
	if !errors.As(firstError, &conversationTooLong) || secondError != nil {
		t.Fatalf("errors = %v and %v, want the first turn too long and the second one answered", firstError, secondError)
	}
	if session.CompactionCount != 1 || agent.LastAssistantText(session) != "done" {
		t.Errorf("summaries = %d, last text = %q; want the old turn summarized once", session.CompactionCount, agent.LastAssistantText(session))
	}
}

// A summary of a summary costs a model call, loses detail and frees nothing. Older messages after the summary are
// still worth a second one.
func TestARefusalRightAfterASummaryDoesNotSummarizeTheSummaryAgain(t *testing.T) {
	const firstSummary = "the detailed summary"
	oneLongTurn := []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"},
		{Role: openrouteradapters.ChatRoleUser, Content: strings.Repeat("words ", 70000)}, {Role: openrouteradapters.ChatRoleAssistant, Content: "short answer"}}
	testCases := []struct {
		name          string
		messages      []types.ChatMessage
		script        []testutil.ScriptedChatCall
		wantSummaries int
		wantTooLong   bool
	}{
		{name: "little is left to summarize", messages: oneLongTurn,
			script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText(firstSummary)}, {Err: tooLong}}, wantSummaries: 1, wantTooLong: true},
		{name: "long messages are left", messages: conversationOfWords(7000).Messages,
			script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText(firstSummary)}, {Err: tooLong},
				{Response: testutil.AssistantText("a second summary")}, {Response: testutil.AssistantText("done")}}, wantSummaries: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: testCase.script}
			service := newAgentWithWindows(chatClient, 128000, nil)
			session := &types.Session{ID: "s", Model: "m", Messages: testCase.messages}

			err := service.RunTurn(context.Background(), session, strings.Repeat("prompt ", 2500), &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			var conversationTooLong *agenterrors.ErrConversationTooLong
			if errors.As(err, &conversationTooLong) != testCase.wantTooLong || len(chatClient.Requests) != len(testCase.script) {
				t.Fatalf("error = %v after %d model calls, want ErrConversationTooLong: %v after %d", err, len(chatClient.Requests), testCase.wantTooLong, len(testCase.script))
			}
			if session.CompactionCount != testCase.wantSummaries {
				t.Errorf("summaries = %d, want %d", session.CompactionCount, testCase.wantSummaries)
			}
			if testCase.wantTooLong && session.Messages[1].Content != agent.SummaryMessageStart+firstSummary {
				t.Errorf("second message = %.200q, want the first summary kept", session.Messages[1].Content)
			}
		})
	}
}

// 013 RE-2: only a refusal because of the length counts, never a rate limit that talks about tokens.
func TestWhichRefusalsMeanThatTheConversationIsTooLong(t *testing.T) {
	testCases := []struct {
		name    string
		failure error
		want    bool
	}{
		{"413", &openrouteradapters.ChatStatusError{StatusCode: 413, Body: "Payload Too Large"}, true},
		{"400 of Anthropic", &openrouteradapters.ChatStatusError{StatusCode: 400, Body: "prompt is too long: 210000 tokens > 200000 maximum"}, true},
		{"400 with a code", &openrouteradapters.ChatStatusError{StatusCode: 400, Body: `{"error":{"code":"context_length_exceeded"}}`}, true},
		{"400 inside the stream", &openrouteradapters.ChatStreamError{Code: 400, Message: "Provider returned error", ProviderReason: "Your input exceeds the context window of this model"}, true},
		{"another 400", &openrouteradapters.ChatStatusError{StatusCode: 400, Body: "unknown parameter"}, false},
		{"429 about tokens", &openrouteradapters.ChatStatusError{StatusCode: 429, Body: "too many tokens per minute; maximum context length is 32000 tokens"}, false},
		{"a dead connection", errors.New("prompt is too long to send"), false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, _ := newAgentWithRecordedWaits(&testutil.FakeChatClient{Fallback: &testutil.ScriptedChatCall{Err: testCase.failure}}, nil)

			err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			var conversationTooLong *agenterrors.ErrConversationTooLong
			if errors.As(err, &conversationTooLong) != testCase.want {
				t.Errorf("error = %v, want ErrConversationTooLong: %v", err, testCase.want)
			}
		})
	}
}

// 013 RE-2: Esc during the summary ends the turn; it does not send the conversation again.
func TestEscWhileForgeShortensTheConversationEndsTheTurn(t *testing.T) {
	ctx, pressEsc := context.WithCancel(context.Background())
	defer pressEsc()
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: tooLong}, {Err: context.Canceled}}}
	chatClient.BeforeAnswer = func(callIndex int) {
		if callIndex == 1 {
			pressEsc()
		}
	}
	service := newAgentWithWindows(chatClient, 128000, nil)

	session := longConversation()

	err := service.RunTurn(ctx, session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var cancelled *agenterrors.ErrAgentTurnCancelled
	if !errors.As(err, &cancelled) || len(chatClient.Requests) != 2 {
		t.Errorf("error = %v after %d calls, want ErrAgentTurnCancelled after 2", err, len(chatClient.Requests))
	}
	if last := session.Messages[len(session.Messages)-1]; last.Content != agent.InterruptedTurnNote {
		t.Errorf("last message = %.80q, want the note about the stop", last.Content)
	}
}
