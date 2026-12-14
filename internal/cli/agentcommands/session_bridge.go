package agentcommands

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/agent"
)

// The messages the agent's goroutine sends to the screen. Bubble Tea delivers them to Update one at a time, so the
// screen's state is only ever changed by Update (ADR 0009).
type (
	// ReasoningDeltaMessage carries a piece of the model's reasoning.
	ReasoningDeltaMessage struct{ Text string }
	textDeltaMessage      struct{ Text string }
	// ModelCallFinishedMessage carries the session usage after a model call.
	ModelCallFinishedMessage struct{ Usage agent.SessionUsage }
	// ToolStartedMessage carries a tool call that started.
	ToolStartedMessage struct{ Call agent.ToolCall }
	// ToolFinishedMessage carries a tool call and its result.
	ToolFinishedMessage struct {
		Call   agent.ToolCall
		Result agent.ToolResult
	}
	// SubEventMessage carries one progress line from a phase service.
	SubEventMessage struct{ Line string }
	// QuestionMessage carries a question for the screen and its reply channel.
	QuestionMessage struct {
		Question sharedmodels.Question
		Reply    chan QuestionReply
	}
	// TurnFinishedMessage carries the error that ended a turn, if any.
	TurnFinishedMessage struct{ Err error }
	// LoginFinishedMessage carries the result of /login.
	LoginFinishedMessage struct {
		MaskedKey string
		Model     string
		Framework string
		Err       error
	}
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
	observer.Sender.send(ReasoningDeltaMessage{Text: text})
}

// TextDelta forwards a piece of the answer.
func (observer ScreenObserver) TextDelta(text string) {
	observer.Sender.send(textDeltaMessage{Text: text})
}

// ModelCallFinished forwards the session's usage so far. The usage is copied: the session stays the agent's.
func (observer ScreenObserver) ModelCallFinished(session *agent.Session) {
	observer.Sender.send(ModelCallFinishedMessage{Usage: session.Usage})
}

// ToolStarted forwards the start of a tool call.
func (observer ScreenObserver) ToolStarted(call agent.ToolCall) {
	observer.Sender.send(ToolStartedMessage{Call: call})
}

// ToolFinished forwards a tool's result.
func (observer ScreenObserver) ToolFinished(call agent.ToolCall, result agent.ToolResult) {
	observer.Sender.send(ToolFinishedMessage{Call: call, Result: result})
}

// forwardEvent turns an event of a phase service's own agent into a progress line on screen.
func (observer ScreenObserver) forwardEvent(event eventadapters.Event) {
	line := subEventLine(event)
	if line != "" {
		observer.Sender.send(SubEventMessage{Line: line})
	}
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

// Ask shows the question and waits for the user's answer or for the turn to end.
func (prompter ScreenPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	reply := make(chan QuestionReply, 1)
	prompter.Sender.send(QuestionMessage{Question: question, Reply: reply})
	select {
	case answered := <-reply:
		return answered.Answer, answered.Err
	case <-prompter.turnEnded:
		return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed(question.ID)
	}
}
