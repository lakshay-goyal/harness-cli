package agentcommands

import (
	"context"
	"encoding/json"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// The messages the agent's goroutine sends to the screen. Bubble Tea delivers them to Update one at a time, so the
// screen's state is only ever changed by Update (ADR 0009).
type (
	textDeltaMessage struct{ Text string }
)

// MessageSender delivers a message to the running program. Program.Send is safe from any goroutine.
type MessageSender struct {
	program *tea.Program
}

// send delivers one message; before the program exists it does nothing.
func (sender *MessageSender) send(message tea.Msg) {
	if sender.program != nil {
		sender.program.Send(message)
	}
}

// ScreenObserver forwards what the agent does to the screen.
type ScreenObserver struct {
	Sender *MessageSender
}

// ReasoningDelta forwards a piece of reasoning.
func (observer ScreenObserver) ReasoningDelta(text string) {
	observer.Sender.send(types.ReasoningDeltaMessage{Text: text})
}

// TextDelta forwards a piece of the answer.
func (observer ScreenObserver) TextDelta(text string) {
	observer.Sender.send(textDeltaMessage{Text: text})
}

// ModelCallFinished forwards the session's usage so far. The usage is copied: the session stays the agent's.
func (observer ScreenObserver) ModelCallFinished(session *types.Session) {
	observer.Sender.send(types.ModelCallFinishedMessage{Usage: session.Usage})
}

// ToolStarted forwards the start of a tool call.
func (observer ScreenObserver) ToolStarted(call types.ToolCall) {
	observer.Sender.send(types.ToolStartedMessage{Call: call})
}

// ToolFinished forwards a tool's result.
func (observer ScreenObserver) ToolFinished(call types.ToolCall, result types.ToolResult) {
	observer.Sender.send(types.ToolFinishedMessage{Call: call, Result: result})
}

// forwardEvent turns an event of a phase service's own agent into a progress line on screen. A notice from Forge
// itself stays on screen. A Codex call is also counted for /cost, because the agent's own session does not know about it.
func (observer ScreenObserver) forwardEvent(event types.Event) {
	observer.Sender.send(types.AgentEventMessage{Event: event})
	if notice := noticeOfEvent(event); notice != "" {
		observer.Sender.send(types.NoticeMessage{Text: notice})
		return
	}
	tokens, isCodexCall := codexTokensOf(event)
	if isCodexCall {
		observer.Sender.send(types.CodexCallMessage{Tokens: tokens})
	}
	line := subEventLine(event)
	if line != "" {
		observer.Sender.send(types.SubEventMessage{Line: line})
	}
}

// codexTokensOf returns the tokens of a Codex call, and false for every other event.
func codexTokensOf(event types.Event) (int, bool) {
	if event.Type != eventadapters.EventTypeModelCall {
		return 0, false
	}
	var modelCall types.ModelCallData
	if json.Unmarshal(event.Data, &modelCall) != nil || modelCall.Provider != eventadapters.ModelProviderCodex {
		return 0, false
	}
	return modelCall.InputTokens + modelCall.OutputTokens, true
}

// ScreenPrompter shows the phase services' questions on screen and waits for the answer. One prompter serves
// one turn; when the turn is interrupted it stops waiting.
type ScreenPrompter struct {
	Sender    *MessageSender
	turnEnded <-chan struct{}
}

// NewScreenPrompter builds the prompter of one turn.
func NewScreenPrompter(ctx context.Context, sender *MessageSender) ScreenPrompter {
	return ScreenPrompter{Sender: sender, turnEnded: ctx.Done()}
}

// AsksPerson says that the person at the screen answers.
func (prompter ScreenPrompter) AsksPerson() bool { return true }

// Ask shows the question and waits for the user's answer or for the turn to end.
func (prompter ScreenPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	reply := make(chan types.QuestionReply, 1)
	prompter.Sender.send(types.QuestionMessage{Question: question, Reply: reply})
	select {
	case answered := <-reply:
		return answered.Answer, answered.Err
	case <-prompter.turnEnded:
		return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed(question.ID)
	}
}
