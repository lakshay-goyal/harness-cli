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
	reasoningDeltaMessage    struct{ text string }
	textDeltaMessage         struct{ text string }
	modelCallFinishedMessage struct{ usage agent.SessionUsage }
	toolStartedMessage       struct{ call agent.ToolCall }
	toolFinishedMessage      struct {
		call   agent.ToolCall
		result agent.ToolResult
	}
	subEventMessage struct{ line string }
	questionMessage struct {
		question sharedmodels.Question
		reply    chan questionReply
	}
	turnFinishedMessage  struct{ err error }
	loginFinishedMessage struct {
		maskedKey string
		model     string
		framework string
		err       error
	}
)

// messageSender delivers a message to the running program. Program.Send is safe from any goroutine.
type messageSender struct {
	program *tea.Program
}

// send delivers one message; before the program exists it does nothing.
func (sender *messageSender) send(message tea.Msg) {
	if sender.program != nil {
		sender.program.Send(message)
	}
}

// screenObserver forwards what the agent does to the screen.
type screenObserver struct {
	sender *messageSender
}

// ReasoningDelta forwards a piece of reasoning.
func (observer screenObserver) ReasoningDelta(text string) {
	observer.sender.send(reasoningDeltaMessage{text: text})
}

// TextDelta forwards a piece of the answer.
func (observer screenObserver) TextDelta(text string) {
	observer.sender.send(textDeltaMessage{text: text})
}

// ModelCallFinished forwards the session's usage so far. The usage is copied: the session stays the agent's.
func (observer screenObserver) ModelCallFinished(session *agent.Session) {
	observer.sender.send(modelCallFinishedMessage{usage: session.Usage})
}

// ToolStarted forwards the start of a tool call.
func (observer screenObserver) ToolStarted(call agent.ToolCall) {
	observer.sender.send(toolStartedMessage{call: call})
}

// ToolFinished forwards a tool's result.
func (observer screenObserver) ToolFinished(call agent.ToolCall, result agent.ToolResult) {
	observer.sender.send(toolFinishedMessage{call: call, result: result})
}

// forwardEvent turns an event of a phase service's own agent into a progress line on screen.
func (observer screenObserver) forwardEvent(event eventadapters.Event) {
	line := subEventLine(event)
	if line != "" {
		observer.sender.send(subEventMessage{line: line})
	}
}

// screenPrompter shows the phase services' questions on screen and waits for the answer. One prompter serves
// one turn; when the turn is interrupted it stops waiting.
type screenPrompter struct {
	sender    *messageSender
	turnEnded <-chan struct{}
}

// newScreenPrompter builds the prompter of one turn.
func newScreenPrompter(ctx context.Context, sender *messageSender) screenPrompter {
	return screenPrompter{sender: sender, turnEnded: ctx.Done()}
}

// Ask shows the question and waits for the user's answer or for the turn to end.
func (prompter screenPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	reply := make(chan questionReply, 1)
	prompter.sender.send(questionMessage{question: question, reply: reply})
	select {
	case answered := <-reply:
		return answered.answer, answered.err
	case <-prompter.turnEnded:
		return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed(question.ID)
	}
}
