package agentcommands_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/openrouteradapters"
	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

const lostConnectionLine = "The connection to the model was lost while it was thinking. Forge asks again in 1 s."

// newAgentThatLosesOneTry is the real agent on a model whose first try breaks off while it thinks. It does not wait.
func newAgentThatLosesOneTry(events types.EventSink) types.AgentService {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Deltas: []types.ChatDelta{{ReasoningText: "first thought"}}, Err: &openrouteradapters.ChatStreamError{EndedEarly: true}},
		{Deltas: []types.ChatDelta{{ReasoningText: "second thought"}, {ContentText: "All done."}}, Response: testutil.AssistantText("All done.")},
	}}
	return agent.NewAgentServiceWithRetryWait(types.AgentDependencies{
		ChatClient: chatClient, Tools: agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{}),
		Logger: testutil.DiscardLogger(), EventSink: events, EventRunID: func() string { return "run-chat" },
	}, func(context.Context, time.Duration) bool { return true })
}

// 013 AL-2: `forge -p` says that the connection was lost, on a line of its own between the two thoughts.
func TestPrintModeSaysThatAThinkingModelWasLost(t *testing.T) {
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())

	result := clitest.RunCommand(t, newSessionRoot(newAgentThatLosesOneTry(events), events), "", "-p", "go")

	want := "✻ Thinking…\nfirst thought\n" + lostConnectionLine + "\n✻ Thinking…\nsecond thought\n⏺ All done.\n"
	if result.ExitCode != 0 || !strings.Contains(result.Stdout, want) {
		t.Errorf("exit = %d, stdout = %q, want %q in it", result.ExitCode, result.Stdout, want)
	}
}

// screenRouter gives everything the agent reports to the screen model, like the running program does.
type screenRouter struct{ model *agentcommands.SessionModel }

func (router screenRouter) ReasoningDelta(text string) {
	router.model.Route(types.ReasoningDeltaMessage{Text: text})
}
func (router screenRouter) TextDelta(text string) {
	router.model.Route(types.TextDeltaMessage{Text: text})
}
func (router screenRouter) ModelCallFinished(session *types.Session) {
	router.model.Route(types.ModelCallFinishedMessage{Usage: session.Usage})
}
func (router screenRouter) ToolStarted(types.ToolCall)                    {}
func (router screenRouter) ToolFinished(types.ToolCall, types.ToolResult) {}
func (router screenRouter) forwardEvent(event types.Event) {
	for _, message := range agentcommands.ScreenMessagesOf(event) {
		router.model.Route(message)
	}
}

// 013 AL-2: on the screen the lost thought, the notice and the new thought are three blocks. No text is joined.
func TestTheScreenSaysThatAThinkingModelWasLost(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.PendingOutput = nil
	router := screenRouter{model: model}
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	events.SetListener(router.forwardEvent)
	service := newAgentThatLosesOneTry(events)

	err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, router)

	if err != nil || len(model.PendingOutput) != 4 {
		t.Fatalf("error = %v, printed %d blocks: %q; want 4", err, len(model.PendingOutput), model.PendingOutput)
	}
	for index, want := range []string{"first thought", lostConnectionLine, "second thought", "All done."} {
		if !strings.Contains(model.PendingOutput[index], want) {
			t.Errorf("block %d = %q, want %q in it", index, model.PendingOutput[index], want)
		}
	}
	if strings.Contains(model.PendingOutput[2], "first thought") {
		t.Errorf("the new thought = %q, want it without the lost one", model.PendingOutput[2])
	}
}
