package agent_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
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

func (observer *recordingObserver) ModelCallFinished(*agent.Session) {
	observer.events = append(observer.events, "model-call-finished")
}

func (observer *recordingObserver) ToolStarted(call agent.ToolCall) {
	observer.events = append(observer.events, "tool-started:"+call.Name)
}

func (observer *recordingObserver) ToolFinished(call agent.ToolCall, result agent.ToolResult) {
	status := "ok"
	if result.IsError {
		status = "error"
	}
	observer.events = append(observer.events, "tool-finished:"+call.Name+":"+status)
}

// newTestAgent builds the agent on a fake model with a toolbox rooted in projectDirectory. Only the tools that
// need no phase service (read_project_file, ask_user) are called in these tests.
func newTestAgent(chatClient *testutil.FakeChatClient, projectDirectory string) agent.AgentService {
	toolbox := agent.NewToolbox(agent.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), Logger: testutil.DiscardLogger()}, agent.ToolboxSettings{ProjectDirectory: projectDirectory})
	return agent.NewAgentService(agent.AgentDependencies{ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger()})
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
	AgentService := newTestAgent(chatClient, projectDirectory)
	session := AgentService.NewSession("claude-opus-5-5")

	err := AgentService.RunTurn(context.Background(), session, "when does the digest go out?", &testutil.FakeQuestionPrompter{}, observer)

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
	AgentService := newTestAgent(chatClient, t.TempDir())
	session := AgentService.NewSession("claude-opus-5-5")

	if err := AgentService.RunTurn(context.Background(), session, "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	request := chatClient.Requests[0]
	if request.Messages[0].Role != openrouteradapters.ChatRoleSystem || request.Messages[0].Content == "" {
		t.Fatalf("first message = %+v, want the system prompt", request.Messages[0])
	}
	if request.ReasoningEffort != agent.DefaultReasoningEffort || len(request.Tools) != len(AgentService.ToolNames()) {
		t.Fatalf("request effort = %q, tools = %d", request.ReasoningEffort, len(request.Tools))
	}
}

func TestRunTurnAddsUpUsageAcrossModelCalls(t *testing.T) {
	first := testutil.AssistantToolCall("call_1", "read_project_file", `{"path":"missing.md"}`)
	first.Usage = openrouteradapters.ChatUsage{PromptTokens: 100, CompletionTokens: 10, CostUSD: 0.5}
	second := testutil.AssistantText("ok")
	second.Usage = openrouteradapters.ChatUsage{PromptTokens: 200, CompletionTokens: 20, CostUSD: 0.25}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: first}, {Response: second}}}
	AgentService := newTestAgent(chatClient, t.TempDir())
	session := AgentService.NewSession("m")

	if err := AgentService.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	if session.Usage.PromptTokens != 300 || session.Usage.CompletionTokens != 30 || session.Usage.CostUSD != 0.75 {
		t.Fatalf("usage = %+v, want 300 in, 30 out, $0.75", session.Usage)
	}
}

func TestRunTurnRefusesABlankPromptWithoutCallingTheModel(t *testing.T) {
	chatClient := &testutil.FakeChatClient{}
	AgentService := newTestAgent(chatClient, t.TempDir())

	err := AgentService.RunTurn(context.Background(), AgentService.NewSession("m"), "   ", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || len(chatClient.Requests) != 0 {
		t.Fatalf("RunTurn() error = %v, model calls = %d; want ErrInvalidInput and no call", err, len(chatClient.Requests))
	}
}

func TestRunTurnStopsAtTheStepLimit(t *testing.T) {
	loop := testutil.ScriptedChatCall{Response: testutil.AssistantToolCall("call", "read_project_file", `{"path":"x"}`)}
	chatClient := &testutil.FakeChatClient{Fallback: &loop}
	AgentService := newTestAgent(chatClient, t.TempDir())

	err := AgentService.RunTurn(context.Background(), AgentService.NewSession("m"), "loop", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var tooManySteps *agenterrors.ErrTooManyAgentSteps
	if !errors.As(err, &tooManySteps) || len(chatClient.Requests) != agent.MaxAgentStepsPerTurn {
		t.Fatalf("RunTurn() error = %v after %d calls, want ErrTooManyAgentSteps after %d", err, len(chatClient.Requests), agent.MaxAgentStepsPerTurn)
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
	AgentService := newTestAgent(chatClient, t.TempDir())
	session := AgentService.NewSession("m")

	err := AgentService.RunTurn(turnContext, session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var cancelled *agenterrors.ErrAgentTurnCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("RunTurn() error = %v, want ErrAgentTurnCancelled", err)
	}
	toolMessages := 0
	for _, message := range session.Messages {
		if message.Role == openrouteradapters.ChatRoleTool && message.Content == agent.InterruptedToolResult {
			toolMessages++
		}
	}
	if toolMessages != 2 {
		t.Fatalf("interrupted tool results = %d, want 2 (one per call, so the next turn is valid)", toolMessages)
	}
}

func TestRunTurnWrapsAModelFailureInErrCallingModel(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: &openrouteradapters.ChatStatusError{StatusCode: 502, Body: "bad gateway"}}}}
	AgentService := newTestAgent(chatClient, t.TempDir())

	err := AgentService.RunTurn(context.Background(), AgentService.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var callingModel *agenterrors.ErrCallingModel
	if !errors.As(err, &callingModel) || callingModel.ExitCode() != sharederrors.ExitCodeDependencyUnavailable {
		t.Fatalf("RunTurn() error = %v, want ErrCallingModel", err)
	}
}

func TestRunTurnPassesTheNotLoggedInErrorThrough(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: sharederrors.NewErrNotLoggedIn("/project")}}}
	AgentService := newTestAgent(chatClient, t.TempDir())

	err := AgentService.RunTurn(context.Background(), AgentService.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var notLoggedIn *sharederrors.ErrNotLoggedIn
	if !errors.As(err, &notLoggedIn) {
		t.Fatalf("RunTurn() error = %v, want ErrNotLoggedIn unchanged", err)
	}
}

func TestRunTurnRetriesWithoutReasoningWhenTheProviderRefusesIt(t *testing.T) {
	refusal := &openrouteradapters.ChatStatusError{StatusCode: 400, Body: `{"error":{"message":"reasoning is not supported for this model"}}`}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: refusal}, {Response: testutil.AssistantText("ok")}}}
	AgentService := newTestAgent(chatClient, t.TempDir())
	session := AgentService.NewSession("m")

	if err := AgentService.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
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
	AgentService := newTestAgent(chatClient, t.TempDir())

	if err := AgentService.RunTurn(context.Background(), AgentService.NewSession("m"), "go", prompter, &recordingObserver{}); err != nil {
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

// newTestAgentWithLogger builds the test agent with a logger that writes text lines to logOutput.
func newTestAgentWithLogger(chatClient *testutil.FakeChatClient, projectDirectory string, logOutput *bytes.Buffer) agent.AgentService {
	logger := slog.New(slog.NewTextHandler(logOutput, nil))
	toolbox := agent.NewToolbox(agent.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), Logger: logger}, agent.ToolboxSettings{ProjectDirectory: projectDirectory})
	return agent.NewAgentService(agent.AgentDependencies{ChatClient: chatClient, Tools: toolbox, Logger: logger})
}

// toolCallAnswer is one scripted model answer that calls one tool.
func toolCallAnswer(callID string, toolName string, arguments string) testutil.ScriptedChatCall {
	return testutil.ScriptedChatCall{Response: testutil.AssistantToolCall(callID, toolName, arguments)}
}

// toolResultTexts lists the text of every tool message of the session, in order.
func toolResultTexts(session *agent.Session) []string {
	texts := []string{}
	for _, message := range session.Messages {
		if message.Role == openrouteradapters.ChatRoleTool {
			texts = append(texts, message.Content)
		}
	}
	return texts
}

func TestSystemPromptForbidsRerunningAStepThatHasResults(t *testing.T) {
	wantedPhrases := []string{
		"Never re-run a step that already produced results",
		"Never use `from_scratch` to recover from a failure",
		"Retry only",
		"When the person tells you to move on or to stop",
	}

	for _, phrase := range wantedPhrases {
		if !strings.Contains(assets.AgentSystemPrompt, phrase) {
			t.Errorf("system prompt does not hold %q", phrase)
		}
	}
	if strings.Contains(assets.AgentSystemPrompt, "calling an earlier phase again") {
		t.Errorf("system prompt still tells the agent to fix a failure by calling an earlier phase again")
	}
}

func TestSystemPromptSaysToStopAfterTheSameToolFailsTwice(t *testing.T) {
	prompt := assets.AgentSystemPrompt

	holdsStop := strings.Contains(prompt, "When the same tool fails twice in a row, stop calling tools")

	if !holdsStop {
		t.Fatalf("system prompt does not tell the agent to stop after the same tool fails twice in a row")
	}
}

func TestRunTurnRefusesAToolThatFailedTwiceInARow(t *testing.T) {
	missingFile := `{"path":"missing.md"}`
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		toolCallAnswer("call_1", "read_project_file", missingFile),
		toolCallAnswer("call_2", "read_project_file", missingFile),
		toolCallAnswer("call_3", "read_project_file", missingFile),
		toolCallAnswer("call_4", "read_project_file", missingFile),
		{Response: testutil.AssistantText("Reading the file failed twice: it does not exist.")},
	}}
	logOutput := &bytes.Buffer{}
	observer := &recordingObserver{}
	AgentService := newTestAgentWithLogger(chatClient, t.TempDir(), logOutput)
	session := AgentService.NewSession("m")

	err := AgentService.RunTurn(context.Background(), session, "read missing.md", &testutil.FakeQuestionPrompter{}, observer)

	if err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	results := toolResultTexts(session)
	if len(results) != 4 {
		t.Fatalf("tool results = %d, want 4 (one per call, refused ones included): %q", len(results), results)
	}
	for index, result := range results {
		if index < 2 && !strings.HasPrefix(result, "error:") {
			t.Errorf("tool result %d = %q, want the tool's own error (the handler ran)", index+1, result)
		}
		wantRefusal := "not run: read_project_file failed twice in a row in this turn; stop calling tools, explain both failures to the person and wait for their reply"
		if index >= 2 && result != wantRefusal {
			t.Errorf("tool result %d = %q, want the refusal %q", index+1, result, wantRefusal)
		}
	}
	toolEvents := []string{}
	for _, event := range observer.events {
		if strings.HasPrefix(event, "tool-") {
			toolEvents = append(toolEvents, event)
		}
	}
	wantPair := "tool-started:read_project_file|tool-finished:read_project_file:error"
	wantToolEvents := strings.Join([]string{wantPair, wantPair, wantPair, wantPair}, "|")
	if strings.Join(toolEvents, "|") != wantToolEvents {
		t.Errorf("tool events = %v, want 4 start-then-finish pairs, each finished as an error", toolEvents)
	}
	refusalLines := 0
	for _, line := range strings.Split(logOutput.String(), "\n") {
		if !strings.Contains(line, `msg="agent tool refused after repeated failures"`) {
			continue
		}
		refusalLines++
		if !strings.Contains(line, "tool=read_project_file failures=2") || !strings.Contains(line, "level=WARN") {
			t.Errorf("refusal log line = %q, want level=WARN tool=read_project_file failures=2", line)
		}
	}
	if refusalLines != 2 {
		t.Errorf("refusal log lines = %d, want 2:\n%s", refusalLines, logOutput.String())
	}
}

func TestRunTurnCountsFailuresPerToolUntilASuccess(t *testing.T) {
	missingFile := `{"path":"missing.md"}`
	existingFile := `{"path":"notes.md"}`
	askQuestion := `{"question":"Which inbox?","options":["work","home"]}`
	threeCallsOfOneTool := testutil.AssistantToolCall("call_1", "read_project_file", missingFile)
	for _, callID := range []string{"call_2", "call_3"} {
		threeCallsOfOneTool.Message.ToolCalls = append(threeCallsOfOneTool.Message.ToolCalls, testutil.AssistantToolCall(callID, "read_project_file", missingFile).Message.ToolCalls...)
	}
	testCases := []struct {
		name             string
		script           []testutil.ScriptedChatCall
		wantSecondResult string // empty: not checked
		wantLastResult   string
	}{
		{
			name: "another tool's success in between does not reset the count",
			script: []testutil.ScriptedChatCall{
				toolCallAnswer("call_1", "read_project_file", missingFile),
				toolCallAnswer("call_2", "ask_user", askQuestion),
				toolCallAnswer("call_3", "read_project_file", missingFile),
				toolCallAnswer("call_4", "read_project_file", missingFile),
			},
			wantSecondResult: "work",
			wantLastResult:   "not run: read_project_file failed twice in a row in this turn",
		},
		{
			name: "a success of the same tool resets the count",
			script: []testutil.ScriptedChatCall{
				toolCallAnswer("call_1", "read_project_file", missingFile),
				toolCallAnswer("call_2", "read_project_file", existingFile),
				toolCallAnswer("call_3", "read_project_file", missingFile),
				toolCallAnswer("call_4", "read_project_file", missingFile),
			},
			wantLastResult: "error:",
		},
		{
			name:           "the third call of one model answer is refused after the first two fail",
			script:         []testutil.ScriptedChatCall{{Response: threeCallsOfOneTool}},
			wantLastResult: "not run: read_project_file failed twice in a row in this turn",
		},
		{
			name: "bad arguments count as failures, so a third call with good arguments is refused",
			script: []testutil.ScriptedChatCall{
				toolCallAnswer("call_1", "read_project_file", `{"path":1}`),
				toolCallAnswer("call_2", "read_project_file", `{"path":1}`),
				toolCallAnswer("call_3", "read_project_file", existingFile),
			},
			wantLastResult: "not run: read_project_file failed twice in a row in this turn",
		},
		{
			name: "an unknown tool name that failed twice is refused the same way",
			script: []testutil.ScriptedChatCall{
				toolCallAnswer("call_1", "no_such_tool", "{}"),
				toolCallAnswer("call_2", "no_such_tool", "{}"),
				toolCallAnswer("call_3", "no_such_tool", "{}"),
			},
			wantLastResult: "not run: no_such_tool failed twice in a row in this turn",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectDirectory := t.TempDir()
			if err := os.WriteFile(filepath.Join(projectDirectory, "notes.md"), []byte("digest at 7am"), 0o600); err != nil {
				t.Fatal(err)
			}
			script := append(append([]testutil.ScriptedChatCall{}, testCase.script...), testutil.ScriptedChatCall{Response: testutil.AssistantText("done")})
			chatClient := &testutil.FakeChatClient{Script: script}
			AgentService := newTestAgent(chatClient, projectDirectory)
			session := AgentService.NewSession("m")
			prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"work"}}

			err := AgentService.RunTurn(context.Background(), session, "go", prompter, &recordingObserver{})

			if err != nil {
				t.Fatalf("RunTurn() error = %v", err)
			}
			results := toolResultTexts(session)
			scriptedCalls := 0
			for _, answer := range testCase.script {
				scriptedCalls += len(answer.Response.Message.ToolCalls)
			}
			if len(results) != scriptedCalls {
				t.Fatalf("tool results = %q, want one per call (%d)", results, scriptedCalls)
			}
			for _, result := range results {
				isKnownResult := result == "work" || result == "digest at 7am" ||
					strings.HasPrefix(result, "error:") || strings.HasPrefix(result, "not run:")
				if !isKnownResult {
					t.Fatalf("unexpected tool result %q (all: %q)", result, results)
				}
			}
			if testCase.wantSecondResult != "" && results[1] != testCase.wantSecondResult {
				t.Fatalf("second tool result = %q, want %q (the other tool succeeded)", results[1], testCase.wantSecondResult)
			}
			lastResult := results[len(results)-1]
			if !strings.HasPrefix(lastResult, testCase.wantLastResult) {
				t.Fatalf("last tool result = %q, want it to start with %q (all: %q)", lastResult, testCase.wantLastResult, results)
			}
		})
	}
}

func TestRunTurnStartsEachTurnWithNoToolFailures(t *testing.T) {
	missingFile := `{"path":"missing.md"}`
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		toolCallAnswer("call_1", "read_project_file", missingFile),
		toolCallAnswer("call_2", "read_project_file", missingFile),
		{Response: testutil.AssistantText("It failed twice.")},
		toolCallAnswer("call_3", "read_project_file", missingFile),
		{Response: testutil.AssistantText("Still missing.")},
	}}
	AgentService := newTestAgent(chatClient, t.TempDir())
	session := AgentService.NewSession("m")
	if err := AgentService.RunTurn(context.Background(), session, "read it", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("first RunTurn() error = %v", err)
	}

	err := AgentService.RunTurn(context.Background(), session, "try once more", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil {
		t.Fatalf("second RunTurn() error = %v", err)
	}
	results := toolResultTexts(session)
	if len(results) != 3 || !strings.HasPrefix(results[2], "error:") {
		t.Fatalf("tool results = %q, want the call of the new turn to run (start with error:)", results)
	}
}
