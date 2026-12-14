package agentcommands

import (
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/commands"
	"harness_cli/internal/types"
)

// What the screen does when a reflection finishes. The values match the command package's next values.
const (
	AfterReflectionNothing = commands.ReflectionNothing
	afterReflectionClear   = commands.ReflectionClear
	AfterReflectionQuit    = commands.ReflectionQuit
)

// Memory command notices the screen shares with callers.
const (
	RememberUsage   = commands.RememberUsage
	ForgetUsage     = commands.ForgetUsage
	MemoryOffNotice = commands.MemoryOffNotice
)

// reflectionIsDue reports whether leaving or /clear should reflect first: reflection is on, the person is logged in
// and sent a prompt since the last reflection.
func (model *SessionModel) reflectionIsDue() bool {
	return model.Dependencies.ReflectOnExit && model.LoggedIn && model.Session.TurnCount > model.Session.ReflectedTurnCount
}

// startReflection runs the reflection on its own goroutine, like a turn, so Esc or Ctrl-C can stop it.
func (model *SessionModel) startReflection(next int) tea.Cmd {
	reflectionContext, cancel := model.Dependencies.NewTurnContext()
	model.Busy = true
	model.turnStartedAt = time.Now()
	model.CancelTurn = cancel
	model.Print(renderNotice(model.styles, "Reviewing this conversation for memory changes… (esc to skip)"))
	agentService := model.Dependencies.AgentService
	session := model.Session
	prompter := NewScreenPrompter(reflectionContext, model.Sender)
	reflect := func() tea.Msg {
		outcome, err := agentService.ReflectOnSession(reflectionContext, session, prompter)
		return types.ReflectionFinishedMessage{Outcome: outcome, Err: err, Next: next}
	}
	return tea.Batch(reflect, spinnerTick())
}

// handleReflectionFinished reports what the reflection changed, then clears or quits when that was asked.
func (model *SessionModel) handleReflectionFinished(message types.ReflectionFinishedMessage) tea.Cmd {
	model.Busy = false
	model.closeQuestion()
	model.switchToPendingModel()
	if model.CancelTurn != nil {
		model.CancelTurn()
		model.CancelTurn = nil
	}
	model.Usage = model.Session.Usage
	model.printReflectionOutcome(message)
	switch message.Next {
	case afterReflectionClear:
		model.clearConversation()
	case AfterReflectionQuit:
		model.QuitAfterPrinted = true
	}
	return nil
}

// printReflectionOutcome prints one line about the reflection, plus one per refused change.
func (model *SessionModel) printReflectionOutcome(message types.ReflectionFinishedMessage) {
	var cancelledError *agenterrors.ErrAgentTurnCancelled
	if errors.As(message.Err, &cancelledError) {
		model.Print(renderNotice(model.styles, "Skipped saving to memory."))
		return
	}
	if message.Err != nil {
		model.Print(renderErrorLine(model.styles, message.Err.Error()))
		return
	}
	model.Print(renderNotice(model.styles, ReflectionSummary(message.Outcome)))
	for _, refused := range message.Outcome.Refused {
		model.Print(renderNotice(model.styles, "  not saved: "+refused))
	}
}

// ReflectionSummary says in one line what the reflection changed.
func ReflectionSummary(outcome types.ReflectionOutcome) string {
	return commands.ReflectionSummary(outcome)
}
