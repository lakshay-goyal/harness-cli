package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/testutil"
)

// recordingObserver records what the agent reports, in order.
type recordingObserver struct {
	events []string
}

func (observer *recordingObserver) ReasoningDelta(text string) {
	observer.events = append(observer.events, "reasoning:"+text)
}

func (observer *recordingObserver) TextDelta(text string) {
	observer.events = append(observer.events, "text:"+text)
}

func (observer *recordingObserver) ModelCallFinished(*Session) {
	observer.events = append(observer.events, "model-call-finished")
}

func (observer *recordingObserver) ToolStarted(call ToolCall) {
	observer.events = append(observer.events, "tool-started:"+call.Name)
}

func (observer *recordingObserver) ToolFinished(call ToolCall, result ToolResult) {
	status := "ok"
	if result.IsError {
		status = "error"
	}
	observer.events = append(observer.events, "tool-finished:"+call.Name+":"+status)
}

// newTestAgent builds the agent on a fake model with a toolbox rooted in projectDirectory. Only the tools that
// need no phase service (read_project_file, ask_user) are called in these tests.
func newTestAgent(chatClient *testutil.FakeChatClient, projectDirectory string) AgentService {
	toolbox := NewToolbox(ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), Logger: testutil.DiscardLogger()}, ToolboxSettings{ProjectDirectory: projectDirectory})
	return NewAgentService(AgentDependencies{ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger()})
}

func TestRunTurnRunsTheToolTheModelPicksAndFeedsTheResultBack(t *testing.T) {
	projectDirectory := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectDirectory, "notes.md"), []byte("digest at 7am"), 0o600); err != nil {
		t.Fatal(err)
	}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{
			Deltas:   []openrouteradapters.ChatDelta{{ReasoningText: "read the notes"}},
			Response: testutil.AssistantToolCall("call_1", "read_project_file", `{"path":"notes.md"}`),
		},
		{
			Deltas:   []openrouteradapters.ChatDelta{{ContentText: "The digest goes out at 7am."}},
			Response: testutil.AssistantText("The digest goes out at 7am."),
		},
	}}
	observer := &recordingObserver{}
	agentService := newTestAgent(chatClient, projectDirectory)
	session := agentService.NewSession("claude-opus-5-5")

	err := agentService.RunTurn(context.Background(), session, "when does the digest go out?", &testutil.FakeQuestionPrompter{}, observer)

	if err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(chatClient.Requests) != 2 {
		t.Fatalf("model calls = %d, want 2", len(chatClient.Requests))
	}
	toolMessage := chatClient.Requests[1].Messages[len(chatClient.Requests[1].Messages)-1]
	if toolMessage.Role != openrouteradapters.ChatRoleTool || toolMessage.ToolCallID != "call_1" || toolMessage.Content != "digest at 7am" {
		t.Fatalf("tool message = %+v, want the file content for call_1", toolMessage)
	}
	want := []string{"reasoning:read the notes", "model-call-finished", "tool-started:read_project_file",
		"tool-finished:read_project_file:ok", "text:The digest goes out at 7am.", "model-call-finished"}
	if strings.Join(observer.events, "|") != strings.Join(want, "|") {
		t.Fatalf("events = %v, want %v", observer.events, want)
	}
}

func TestRunTurnSendsTheSystemPromptToolsAndReasoningEffort(t *testing.T) {
	chatClient := &testutil.FakeChatClient{}
	agentService := newTestAgent(chatClient, t.TempDir())
	session := agentService.NewSession("claude-opus-5-5")

	if err := agentService.RunTurn(context.Background(), session, "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	request := chatClient.Requests[0]
	if request.Messages[0].Role != openrouteradapters.ChatRoleSystem || request.Messages[0].Content == "" {
		t.Fatalf("first message = %+v, want the system prompt", request.Messages[0])
	}
	if request.ReasoningEffort != DefaultReasoningEffort || len(request.Tools) != len(agentService.ToolNames()) {
		t.Fatalf("request effort = %q, tools = %d", request.ReasoningEffort, len(request.Tools))
	}
}

func TestRunTurnAddsUpUsageAcrossModelCalls(t *testing.T) {
	first := testutil.AssistantToolCall("call_1", "read_project_file", `{"path":"missing.md"}`)
	first.Usage = openrouteradapters.ChatUsage{PromptTokens: 100, CompletionTokens: 10, CostUSD: 0.5}
	second := testutil.AssistantText("ok")
	second.Usage = openrouteradapters.ChatUsage{PromptTokens: 200, CompletionTokens: 20, CostUSD: 0.25}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: first}, {Response: second}}}
	agentService := newTestAgent(chatClient, t.TempDir())
	session := agentService.NewSession("m")

	if err := agentService.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	if session.Usage.PromptTokens != 300 || session.Usage.CompletionTokens != 30 || session.Usage.CostUSD != 0.75 {
		t.Fatalf("usage = %+v, want 300 in, 30 out, $0.75", session.Usage)
	}
}

func TestRunTurnRefusesABlankPromptWithoutCallingTheModel(t *testing.T) {
	chatClient := &testutil.FakeChatClient{}
	agentService := newTestAgent(chatClient, t.TempDir())

	err := agentService.RunTurn(context.Background(), agentService.NewSession("m"), "   ", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || len(chatClient.Requests) != 0 {
		t.Fatalf("RunTurn() error = %v, model calls = %d; want ErrInvalidInput and no call", err, len(chatClient.Requests))
	}
}

func TestRunTurnStopsAtTheStepLimit(t *testing.T) {
	loop := testutil.ScriptedChatCall{Response: testutil.AssistantToolCall("call", "read_project_file", `{"path":"x"}`)}
	chatClient := &testutil.FakeChatClient{Fallback: &loop}
	agentService := newTestAgent(chatClient, t.TempDir())

	err := agentService.RunTurn(context.Background(), agentService.NewSession("m"), "loop", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var tooManySteps *agenterrors.ErrTooManyAgentSteps
	if !errors.As(err, &tooManySteps) || len(chatClient.Requests) != MaxAgentStepsPerTurn {
		t.Fatalf("RunTurn() error = %v after %d calls, want ErrTooManyAgentSteps after %d", err, len(chatClient.Requests), MaxAgentStepsPerTurn)
	}
}

func TestRunTurnCancelledMidTurnAnswersEveryToolCallAndReportsCancelled(t *testing.T) {
	turnContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	twoCalls := testutil.AssistantToolCall("call_1", "read_project_file", `{"path":"a"}`)
	twoCalls.Message.ToolCalls = append(twoCalls.Message.ToolCalls, testutil.AssistantToolCall("call_2", "read_project_file", `{"path":"b"}`).Message.ToolCalls...)
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: twoCalls}}}
	// The user presses Esc while the model answers.
	chatClient.BeforeAnswer = func(int) { cancel() }
	agentService := newTestAgent(chatClient, t.TempDir())
	session := agentService.NewSession("m")

	err := agentService.RunTurn(turnContext, session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var cancelled *agenterrors.ErrAgentTurnCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("RunTurn() error = %v, want ErrAgentTurnCancelled", err)
	}
	toolMessages := 0
	for _, message := range session.Messages {
		if message.Role == openrouteradapters.ChatRoleTool && message.Content == interruptedToolResult {
			toolMessages++
		}
	}
	if toolMessages != 2 {
		t.Fatalf("interrupted tool results = %d, want 2 (one per call, so the next turn is valid)", toolMessages)
	}
}

func TestRunTurnWrapsAModelFailureInErrCallingModel(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: &openrouteradapters.ChatStatusError{StatusCode: 502, Body: "bad gateway"}}}}
	agentService := newTestAgent(chatClient, t.TempDir())

	err := agentService.RunTurn(context.Background(), agentService.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var callingModel *agenterrors.ErrCallingModel
	if !errors.As(err, &callingModel) || callingModel.ExitCode() != sharederrors.ExitCodeDependencyUnavailable {
		t.Fatalf("RunTurn() error = %v, want ErrCallingModel", err)
	}
}

func TestRunTurnPassesTheNotLoggedInErrorThrough(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: sharederrors.NewErrNotLoggedIn("/project")}}}
	agentService := newTestAgent(chatClient, t.TempDir())

	err := agentService.RunTurn(context.Background(), agentService.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var notLoggedIn *sharederrors.ErrNotLoggedIn
	if !errors.As(err, &notLoggedIn) {
		t.Fatalf("RunTurn() error = %v, want ErrNotLoggedIn unchanged", err)
	}
}

func TestRunTurnRetriesWithoutReasoningWhenTheProviderRefusesIt(t *testing.T) {
	refusal := &openrouteradapters.ChatStatusError{StatusCode: 400, Body: `{"error":{"message":"reasoning is not supported for this model"}}`}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: refusal}, {Response: testutil.AssistantText("ok")}}}
	agentService := newTestAgent(chatClient, t.TempDir())
	session := agentService.NewSession("m")

	if err := agentService.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	if len(chatClient.Requests) != 2 || chatClient.Requests[1].ReasoningEffort != "" || session.ReasoningEffort != "" {
		t.Fatalf("retry effort = %q, session effort = %q; want reasoning turned off", chatClient.Requests[1].ReasoningEffort, session.ReasoningEffort)
	}
}

func TestAskUserToolAsksThroughThePrompterAndReturnsTheAnswer(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Response: testutil.AssistantToolCall("call_1", "ask_user", `{"question":"Which inbox?","options":["work","home"]}`)},
		{Response: testutil.AssistantText("ok")},
	}}
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"work"}}
	agentService := newTestAgent(chatClient, t.TempDir())

	if err := agentService.RunTurn(context.Background(), agentService.NewSession("m"), "go", prompter, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	if len(prompter.Questions) != 1 || len(prompter.Questions[0].Options) != 2 {
		t.Fatalf("questions = %+v, want one single-choice question with 2 options", prompter.Questions)
	}
	lastMessages := chatClient.Requests[1].Messages
	if lastMessages[len(lastMessages)-1].Content != "work" {
		t.Fatalf("tool result = %q, want the answer", lastMessages[len(lastMessages)-1].Content)
	}
}
