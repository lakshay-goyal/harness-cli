package agent_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

func newAgentPhaseServiceWithNumber(t *testing.T, number int) types.PhaseService {
	t.Helper()
	store := storage.NewMemoryFileStore()
	repo := sharedrepositories.NewProjectRepository(store)
	state := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Goal: "post every hour",
		Phase: sharedmodels.PhaseIntake, Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{},
		Difficulty: &sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByForge},
	}
	if err := repo.SaveProjectState(state); err != nil {
		t.Fatalf("save state: %v", err)
	}
	phase := shared.NewPhaseService(repo, sharedrepositories.NewAuditRepository(store), testutil.DiscardLogger(), testutil.FixedClock())
	return shared.NewLockedPhaseService(phase, storage.AsLockingFileStore(store), testutil.DiscardLogger())
}

// T1/T4/T5: the chat agent sends the table effort for the saved number, writes one model_call, and never saves thinking text.
func TestChatAgentUsesTheNumberLevelEmitsModelCallAndDropsReasoningText(t *testing.T) {
	phaseService := newAgentPhaseServiceWithNumber(t, 4)
	answer := testutil.AssistantText("done")
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Deltas: []types.ChatDelta{{ReasoningText: "SECRET-THINKING-TEXT password"}}, Response: answer}}}
	sink := &testutil.RecordingEventSink{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	service := agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock(),
		PhaseService: phaseService, EventSink: sink, EventRunID: func() string { return "run-chat" },
	})
	session := service.NewSession("chat-model")
	if session.ReasoningEffort != "medium" {
		t.Errorf("number 4 chat effort = %q, want medium", session.ReasoningEffort)
	}
	if err := service.RunTurn(context.Background(), session, "hi", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if len(chatClient.Requests) != 1 || chatClient.Requests[0].ReasoningEffort != "medium" {
		t.Fatalf("expected one chat request with medium effort, got %+v", chatClient.Requests)
	}
	calls, _ := testutil.SplitModelCalls(t, sink.Events)
	if len(calls) != 1 || calls[0].Role != types.ModelRoleChat || calls[0].ThinkingLevel != "medium" {
		t.Fatalf("expected one chat model_call at medium, got %+v", calls)
	}
	for _, event := range sink.Events {
		if strings.Contains(string(event.Data), "SECRET-THINKING-TEXT") {
			t.Errorf("thinking text leaked into event data: %s", event.Data)
		}
	}
}

// T1/S09-089: /effort still overrides the number's level for chat.
func TestChatEffortOverrideStillWins(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("ok")}}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	service := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock(), PhaseService: newAgentPhaseServiceWithNumber(t, 1)})
	session := service.NewSession("m")
	if session.ReasoningEffort != "low" {
		t.Errorf("number 1 chat effort = %q, want low", session.ReasoningEffort)
	}
	session.ReasoningEffort = "high"
	if err := service.RunTurn(context.Background(), session, "hi", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if chatClient.Requests[0].ReasoningEffort != "high" {
		t.Errorf("user /effort high must win, got %q", chatClient.Requests[0].ReasoningEffort)
	}
	_ = openrouteradapters.ChatRoleUser
}

// T5: a secret sentence in the thinking text is in no saved file below the forge folder.
func TestThinkingTextIsNeverSavedToAFile(t *testing.T) {
	folder := t.TempDir()
	store := storage.NewLocalFileStore(folder)
	eventLog := shared.NewEventLogService(sharedrepositories.NewEventRepository(store), sharedrepositories.NewSessionRepository(store),
		&testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor(), sharedrepositories.NewEventTextRepository(store),
		testutil.DiscardLogger(), testutil.FixedClock())
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{
		Deltas:   []types.ChatDelta{{ReasoningText: "SECRET-SENTENCE-IN-THINKING-4711"}},
		Response: testutil.AssistantText("done"),
	}}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: folder})
	service := agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock(),
		EventSink: eventLog, EventRunID: func() string { return "run-chat" },
	})
	session := service.NewSession("m")
	if err := service.RunTurn(context.Background(), session, "hi", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil || entry.IsDir() {
			return walkError
		}
		data, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		if strings.Contains(string(data), "SECRET-SENTENCE-IN-THINKING-4711") {
			t.Errorf("thinking text was saved in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk files: %v", err)
	}
}

// S09 T8: a Go-read "use 4" saved during a turn changes the next chat call's effort and the active session.
func TestUseDifficultyUpdatesActiveChatSessionEffort(t *testing.T) {
	phaseService := newAgentPhaseServiceWithNumber(t, 2)
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("done")}}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	service := agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock(), PhaseService: phaseService,
	})
	session := service.NewSession("chat-model")
	if session.ReasoningEffort != "low" {
		t.Fatalf("number 2 chat effort = %q, want low", session.ReasoningEffort)
	}
	if err := intake.SetUserDifficulty(phaseService, 4); err != nil {
		t.Fatalf("SetUserDifficulty: %v", err)
	}

	if err := service.RunTurn(context.Background(), session, "hi", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	if len(chatClient.Requests) != 1 || chatClient.Requests[0].ReasoningEffort != "medium" {
		t.Fatalf("chat request effort = %+v, want medium after use 4", chatClient.Requests)
	}
	if session.ReasoningEffort != "medium" {
		t.Errorf("session effort = %q, want medium after use 4", session.ReasoningEffort)
	}
}

// An explicit /effort override is not replaced when the difficulty number changes.
func TestExplicitEffortOverrideSurvivesDifficultyChange(t *testing.T) {
	phaseService := newAgentPhaseServiceWithNumber(t, 2)
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("done")}}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	service := agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock(), PhaseService: phaseService,
	})
	session := service.NewSession("chat-model")
	session.ReasoningEffort = "high"
	session.ReasoningEffortSetByUser = true
	if err := intake.SetUserDifficulty(phaseService, 4); err != nil {
		t.Fatalf("SetUserDifficulty: %v", err)
	}

	if err := service.RunTurn(context.Background(), session, "hi", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	if len(chatClient.Requests) != 1 || chatClient.Requests[0].ReasoningEffort != "high" || session.ReasoningEffort != "high" {
		t.Errorf("request/session effort = %+v/%q, want the /effort override high", chatClient.Requests, session.ReasoningEffort)
	}
}
