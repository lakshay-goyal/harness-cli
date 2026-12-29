package agentcommands

import (
	"context"
	"encoding/json"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// MessageSender delivers a message to the running program. Program.Send is safe from any goroutine. Bubble Tea gives the
// messages to Update one at a time, so the screen's state is only ever changed by Update (ADR 0009).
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
	observer.Sender.send(types.TextDeltaMessage{Text: text})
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

// forwardEvent sends an event of a phase service's own agent to the screen.
func (observer ScreenObserver) forwardEvent(event types.Event) {
	for _, message := range ScreenMessagesOf(event) {
		observer.Sender.send(message)
	}
}

// ScreenMessagesOf returns what the screen has to know about one event: the event itself, then a notice from Forge that
// stays on screen, or a cost for the total and a progress line. The agent's own session knows only the chat's calls, so
// the calls of the phases are counted here: a run of the agent core from its run_finished event, never also from its
// model_call event, and a Codex call from its model_call event.
func ScreenMessagesOf(event types.Event) []tea.Msg {
	messages := []tea.Msg{types.AgentEventMessage{Event: event}}
	if notice := noticeOfEvent(event); notice != "" {
		return append(messages, types.NoticeMessage{Text: notice})
	}
	if runCost, isFinishedRun := costOfFinishedRun(event); isFinishedRun {
		messages = append(messages, types.PhaseCostMessage{Cost: runCost})
	}
	if tokens, isCodexCall := codexTokensOf(event); isCodexCall {
		messages = append(messages, types.CodexCallMessage{Tokens: tokens})
	}
	if line := subEventLine(event); line != "" {
		messages = append(messages, types.SubEventMessage{Line: line})
	}
	return messages
}

// costOfFinishedRun returns the phase, the tokens and the cost of one agent run, and false for every event that ends no run.
func costOfFinishedRun(event types.Event) (types.PhaseCost, bool) {
	var finishedRun types.RunFinishedData
	if event.Type != eventadapters.EventTypeRunFinished || json.Unmarshal(event.Data, &finishedRun) != nil {
		return types.PhaseCost{}, false
	}
	usage := finishedRun.Usage
	quality := shared.CostQualityOf(usage)
	runCost := types.PhaseCost{Phase: event.Phase, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, CostUSD: usage.CostUSD,
		UnknownCostTokens: shared.UnknownCostTokensOf(usage), HasUnknownCost: quality.HasUnknownCost, CostIsEstimate: quality.CostIsEstimate}
	if quality.HasUnknownCost {
		runCost.CostUSD = 0
	}
	return runCost, true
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
