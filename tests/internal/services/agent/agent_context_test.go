package agent_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// newMemoryAgent builds the agent on a fake model with the fixture's memory and a small context window.
func newMemoryAgent(t *testing.T, chatClient *testutil.FakeChatClient, fixture memoryFixture, contextWindowTokens int) agent.AgentService {
	t.Helper()
	toolbox := agent.NewToolbox(agent.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), MemoryService: fixture.service, Logger: testutil.DiscardLogger()},
		agent.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return agent.NewAgentService(agent.AgentDependencies{
		ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger(), Memory: fixture.service,
		ContextWindowTokens: contextWindowTokens, CurrentTime: testutil.FixedClock(),
	})
}

// toolExchange is one assistant tool call and its result.
func toolExchange(callID string, toolName string, result string) []openrouteradapters.ChatMessage {
	call := testutil.AssistantToolCall(callID, toolName, `{}`).Message
	return []openrouteradapters.ChatMessage{call, {Role: openrouteradapters.ChatRoleTool, ToolCallID: callID, Content: result}}
}

func TestNewSessionStartsWithTheSavedMemory(t *testing.T) {
	fixture := newMemoryFixture()
	if _, err := fixture.service.Remember(rememberRequest("global", "fact", "prefers-typescript", "TypeScript only")); err != nil {
		t.Fatal(err)
	}
	AgentService := newMemoryAgent(t, &testutil.FakeChatClient{}, fixture, 0)

	session := AgentService.NewSession("model")

	systemPrompt := session.Messages[0].Content
	if !strings.HasPrefix(systemPrompt, assets.AgentSystemPrompt) || !strings.Contains(systemPrompt, "- **prefers-typescript**: TypeScript only") {
		t.Errorf("system prompt does not end with the memory block:\n%s", systemPrompt[len(systemPrompt)-min(len(systemPrompt), 600):])
	}
	if session.ID == "" {
		t.Error("session has no id")
	}
}

func TestRunTurnSavesAnEpisodeWithTheToolsUsedAndTheAnswer(t *testing.T) {
	fixture := newMemoryFixture()
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Response: testutil.AssistantToolCall("call_1", "remember", `{"scope":"project","kind":"fact","name":"schedule","description":"every hour"}`)},
		{Response: testutil.AssistantText("Saved: it runs every hour.")},
	}}
	AgentService := newMemoryAgent(t, chatClient, fixture, 0)
	session := AgentService.NewSession("model")

	err := AgentService.RunTurn(context.Background(), session, "remember it should run every hour", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	episodes, _ := agentrepositories.NewMemoryRepository(fixture.projectStore).FindEpisodes()
	if len(episodes) != 1 {
		t.Fatalf("episodes = %+v, want one", episodes)
	}
	episode := episodes[0]
	if episode.Prompt != "remember it should run every hour" || episode.Outcome != "Saved: it runs every hour." ||
		len(episode.ToolsUsed) != 1 || episode.ToolsUsed[0] != "remember" || episode.SessionID != session.ID {
		t.Errorf("episode = %+v", episode)
	}
	if facts := readStoreFile(t, fixture.projectStore, "memory/facts.md"); !strings.Contains(facts, "every hour") {
		t.Errorf("remember did not save the fact: %q", facts)
	}
}

func TestRunTurnSavesAnEpisodeAlsoWhenTheModelFails(t *testing.T) {
	fixture := newMemoryFixture()
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: errors.New("provider down")}}}
	AgentService := newMemoryAgent(t, chatClient, fixture, 0)

	err := AgentService.RunTurn(context.Background(), AgentService.NewSession("model"), "build it", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err == nil {
		t.Fatal("RunTurn() error = nil, want the model error")
	}
	episodes, _ := agentrepositories.NewMemoryRepository(fixture.projectStore).FindEpisodes()
	if len(episodes) != 1 || !strings.HasPrefix(episodes[0].Outcome, agent.StoppedOutcomePrefix) {
		t.Errorf("episodes = %+v, want one stopped episode", episodes)
	}
}

func TestClearOldToolResultsKeepsTheNewestAndMemoryResults(t *testing.T) {
	bigResult := strings.Repeat("x", agent.MinClearedToolResultLength)
	session := &agent.Session{Messages: []openrouteradapters.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}}
	session.Messages = append(session.Messages, toolExchange("old_read", "read_project_file", bigResult)...)
	session.Messages = append(session.Messages, toolExchange("old_memory", "remember", bigResult)...)
	session.Messages = append(session.Messages, toolExchange("old_small", "show_spec", "small")...)
	for _, callID := range []string{"new_1", "new_2", "new_3", "new_4"} {
		session.Messages = append(session.Messages, toolExchange(callID, "grep_project", bigResult)...)
	}

	clearedCount := agent.ClearOldToolResults(session)

	if clearedCount != 1 {
		t.Errorf("cleared %d results, want only the old read", clearedCount)
	}
	if !strings.HasPrefix(session.Messages[2].Content, agent.ClearedToolResultStart) || !strings.Contains(session.Messages[2].Content, "read_project_file") {
		t.Errorf("old read result = %q, want a cleared note", session.Messages[2].Content)
	}
	if session.Messages[4].Content != bigResult || session.Messages[len(session.Messages)-1].Content != bigResult {
		t.Error("a memory result or a recent result was cleared")
	}
	if agent.ClearOldToolResults(session) != 0 {
		t.Error("a cleared result was cleared again")
	}
}

func TestManageContextSummarizesOlderMessagesWithoutSplittingAToolCall(t *testing.T) {
	fixture := newMemoryFixture()
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("## Goal\nHN digest")}}}
	service := newMemoryAgent(t, chatClient, fixture, 8000).(*agent.AgentServiceImpl)
	session := &agent.Session{ID: "session-1", Model: "model", Messages: []openrouteradapters.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}}
	for index := 0; index < 12; index++ {
		session.Messages = append(session.Messages, openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: strings.Repeat("words ", 500)})
		session.Messages = append(session.Messages, toolExchange("call_"+string(rune('a'+index)), "remember", "saved")...)
	}
	messagesBefore := len(session.Messages)

	service.ManageContext(context.Background(), session, &agent.TurnRecord{})

	if len(chatClient.Requests) != 1 || len(chatClient.Requests[0].Tools) != 0 || chatClient.Requests[0].Messages[0].Content != assets.AgentCompactionPrompt {
		t.Fatalf("summary requests = %+v, want one call with the compaction prompt and no tools", chatClient.Requests)
	}
	if len(session.Messages) >= messagesBefore || session.Messages[0].Content != "system" || !strings.HasPrefix(session.Messages[1].Content, agent.SummaryMessageStart) {
		t.Fatalf("session after compaction starts %q / %q", session.Messages[0].Content, session.Messages[1].Content)
	}
	if session.Messages[2].Role == openrouteradapters.ChatRoleTool {
		t.Error("the kept part starts with a tool result whose call was summarized")
	}
	if agent.EstimateContextTokens(session) >= 8000*agent.SummarizeAtPercent/100 || session.CompactionCount != 1 {
		t.Errorf("after compaction: %d tokens, %d compactions", agent.EstimateContextTokens(session), session.CompactionCount)
	}
	episodes, _ := agentrepositories.NewMemoryRepository(fixture.projectStore).FindEpisodes()
	if len(episodes) != 1 || episodes[0].Kind != agentmodels.EpisodeKindSummary {
		t.Errorf("episodes = %+v, want the summary saved", episodes)
	}
}

func TestManageContextKeepsTheConversationWhenTheSummaryFails(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: errors.New("provider down")}}}
	service := newMemoryAgent(t, chatClient, newMemoryFixture(), 8000).(*agent.AgentServiceImpl)
	session := &agent.Session{Model: "model", Messages: []openrouteradapters.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}}
	for index := 0; index < 10; index++ {
		session.Messages = append(session.Messages, openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: strings.Repeat("words ", 500)})
	}
	messagesBefore := len(session.Messages)
	record := &agent.TurnRecord{}

	service.ManageContext(context.Background(), session, record)
	service.ManageContext(context.Background(), session, record)

	if len(chatClient.Requests) != 1 {
		t.Errorf("summary requests = %d, want exactly one attempt in the turn", len(chatClient.Requests))
	}
	if len(session.Messages) != messagesBefore {
		t.Errorf("messages = %d, want the conversation unchanged (%d)", len(session.Messages), messagesBefore)
	}
}

func TestSummaryCutNeverFoldsTheCurrentRequestIntoTheSummary(t *testing.T) {
	messages := []openrouteradapters.ChatMessage{
		{Role: openrouteradapters.ChatRoleSystem, Content: "system"},
		{Role: openrouteradapters.ChatRoleUser, Content: "earlier request"},
		{Role: openrouteradapters.ChatRoleAssistant, Content: "earlier answer"},
		{Role: openrouteradapters.ChatRoleUser, Content: "the current request"},
	}
	messages = append(messages, toolExchange("call_1", "read_project_file", strings.Repeat("x", 40000))...)
	messages = append(messages, toolExchange("call_2", "read_project_file", "small")...)

	cutIndex := agent.FindSummaryCutIndex(messages, 100)

	if cutIndex != 3 {
		t.Errorf("cut index = %d, want 3 (the current request is kept)", cutIndex)
	}
	if agent.FindSummaryCutIndex(messages[:2], 100) != 0 {
		t.Error("a conversation with only the current request has something to summarize")
	}
}

func TestRecordEpisodeLeavesOutAPastedSecret(t *testing.T) {
	fixture := newMemoryFixture()

	fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindTurn,
		Prompt: "my key is " + fakeOpenRouterKey, Outcome: "ok"})

	episodes, _ := agentrepositories.NewMemoryRepository(fixture.projectStore).FindEpisodes()
	if len(episodes) != 1 || strings.Contains(episodes[0].Prompt, "sk-or") || episodes[0].Prompt != agent.SecretLeftOutNotice || episodes[0].Outcome != "ok" {
		t.Errorf("episodes = %+v, want the prompt left out", episodes)
	}
}

func TestManageContextDoesNothingWhileTheWindowIsMostlyEmpty(t *testing.T) {
	chatClient := &testutil.FakeChatClient{}
	service := newMemoryAgent(t, chatClient, newMemoryFixture(), 0).(*agent.AgentServiceImpl)
	session := &agent.Session{Messages: append([]openrouteradapters.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}},
		toolExchange("call_1", "read_project_file", strings.Repeat("x", 5000))...)}

	service.ManageContext(context.Background(), session, &agent.TurnRecord{})

	if len(chatClient.Requests) != 0 || strings.HasPrefix(session.Messages[2].Content, agent.ClearedToolResultStart) {
		t.Error("context was managed although the window is mostly empty")
	}
}

func TestEstimateContextTokensUsesTheProviderCountWhenItIsLarger(t *testing.T) {
	session := &agent.Session{Messages: []openrouteradapters.ChatMessage{{Content: strings.Repeat("x", 400)}}}
	if agent.EstimateContextTokens(session) != 100 {
		t.Errorf("estimate = %d, want 100", agent.EstimateContextTokens(session))
	}
	session.LastPromptTokens = 5000
	if agent.EstimateContextTokens(session) != 5000 {
		t.Errorf("estimate = %d, want the provider's 5000", agent.EstimateContextTokens(session))
	}
}

func TestMemoryToolsReportWhatChangedAndFailWithoutMemory(t *testing.T) {
	fixture := newMemoryFixture()
	toolbox := agent.NewToolbox(agent.ToolboxDependencies{MemoryService: fixture.service, Logger: testutil.DiscardLogger()}, agent.ToolboxSettings{ProjectDirectory: t.TempDir()})
	arguments := `{"scope":"global","kind":"fact","name":"tone","description":"short answers"}`

	saved := toolbox.Run(context.Background(), agent.ToolCall{Name: "remember", Arguments: arguments}, nil)
	updated := toolbox.Run(context.Background(), agent.ToolCall{Name: "remember", Arguments: arguments}, nil)
	forgotten := toolbox.Run(context.Background(), agent.ToolCall{Name: "forget_memory", Arguments: `{"scope":"global","kind":"fact","name":"tone"}`}, nil)
	withoutMemory := agent.NewToolbox(agent.ToolboxDependencies{Logger: testutil.DiscardLogger()}, agent.ToolboxSettings{}).Run(context.Background(), agent.ToolCall{Name: "remember", Arguments: arguments}, nil)

	if saved.IsError || !strings.HasPrefix(saved.Text, "saved") || updated.IsError || !strings.HasPrefix(updated.Text, "updated") {
		t.Errorf("remember results = %+v, %+v", saved, updated)
	}
	if forgotten.IsError || !strings.HasPrefix(forgotten.Text, "forgot") {
		t.Errorf("forget_memory result = %+v", forgotten)
	}
	if !withoutMemory.IsError {
		t.Errorf("remember without memory = %+v, want an error", withoutMemory)
	}
}

// rememberRequest is a shorter way to write a remember request in tests.
func rememberRequest(scope string, kind string, name string, description string) requests.RememberMemoryRequest {
	return requests.RememberMemoryRequest{Scope: scope, Kind: kind, Name: name, Description: description}
}
